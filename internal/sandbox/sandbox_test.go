package sandbox

import (
	"bytes"
	"cmp"
	"context"
	"os"
	"strings"
	"testing"
	"time"
)

// Estes testes usam o Docker de verdade: um isolamento simulado não provaria nada.

func runtimeName() string { return cmp.Or(os.Getenv("JUIZ_RUNTIME"), GVisor) }

func newSandbox() *Sandbox { return New("/var/run/docker.sock", runtimeName()) }

func run(t *testing.T, code, stdin string, change func(*Limits)) Result {
	t.Helper()
	t.Parallel()
	limits := Limits{Time: 5 * time.Second, Memory: 64 << 20, Output: 1 << 20}
	if change != nil {
		change(&limits)
	}
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	res, err := newSandbox().Run(ctx, Job{
		Image: "python:3.13-slim", Cmd: []string{"python3", "-c", code},
		Stdin: []byte(stdin), Limits: limits,
	})
	if err != nil {
		t.Fatal(err)
	}
	return res
}

func expect(t *testing.T, res Result, status Status) {
	t.Helper()
	if res.Status != status {
		t.Fatalf("status %d, esperava %d (saída %d, stderr %.300q)", res.Status, status, res.ExitCode, res.Stderr)
	}
}

func TestInputAndOutput(t *testing.T) {
	big := strings.Repeat("x", 500_000)
	res := run(t, "import sys; print(sys.stdin.read()); print('e', file=sys.stderr); sys.exit(3)", big, nil)
	expect(t, res, Exited)
	if res.ExitCode != 3 || string(res.Stdout) != big+"\n" || string(res.Stderr) != "e\n" {
		t.Fatalf("saída %d, %d bytes, stderr %q", res.ExitCode, len(res.Stdout), res.Stderr)
	}
}

func shortTime(l *Limits) { l.Time = time.Second }

func TestInfiniteLoop(t *testing.T) {
	expect(t, run(t, "while True: pass", "", shortTime), TimeLimit)
}

func TestClosedOutputStillTimesOut(t *testing.T) {
	expect(t, run(t, "import os,time; os.close(1); os.close(2); time.sleep(60)", "", shortTime), TimeLimit)
}

func TestMemoryBomb(t *testing.T) {
	expect(t, run(t, "x = b'x' * (500 << 20)", "", nil), MemoryLimit)
}

// Imita o aviso de memória que se perdeu: só resta o código de saída.
func TestKilledWithoutOOMFlag(t *testing.T) {
	expect(t, run(t, "import os; os._exit(137)", "", nil), MemoryLimit)
}

func TestOutputFlood(t *testing.T) {
	expect(t, run(t, "while True: print('x' * 1000)", "", nil), OutputLimit)
}

// No runc, o fork passa a falhar. No gVisor, o limite atinge o kernel dele, e o
// contêiner inteiro morre. Nos dois casos, o servidor não sente.
func TestForkBomb(t *testing.T) {
	res := run(t, `
import os, time
for n in range(1000):
    if os.fork() == 0:
        time.sleep(60)
    print(n, flush=True)
`, "", nil)
	if res.Status == TimeLimit || res.ExitCode == 0 {
		t.Fatalf("a bomba não foi barrada: status %d, saída %d", res.Status, res.ExitCode)
	}
	if n := bytes.Count(res.Stdout, []byte("\n")); n == 0 || n >= maxPids {
		t.Fatalf("criou %d processos, esperava entre 1 e %d", n, maxPids-1)
	}
}

// syscall chama o kernel direto, sem passar pelas proteções da biblioteca C.
// Os números são os de x86_64.
const attackHeader = `
import ctypes, os, socket, subprocess, shutil
libc = ctypes.CDLL(None, use_errno=True)
def syscall(*args):
    r = libc.syscall(*args)
    if r < 0:
        e = ctypes.get_errno()
        raise OSError(e, os.strerror(e))
    return r
buf = ctypes.create_string_buffer(256)
`

// Cada linha tenta algo proibido. O teste exige um erro do sistema: assim, um
// ataque escrito errado não passa como se tivesse sido barrado.
func TestForbidden(t *testing.T) {
	attempts := map[string]string{
		"internet":                "socket.create_connection(('1.1.1.1', 53), 2)",
		"rede do servidor":        "socket.create_connection(('172.17.0.1', 22), 2)",
		"pacotes crus":            "socket.socket(socket.AF_PACKET, socket.SOCK_RAW, 3)",
		"socket do Docker":        "socket.socket(socket.AF_UNIX).connect('/var/run/docker.sock')",
		"gravar no sistema":       "open('/etc/x', 'w')",
		"trocar o próprio código": "open('/box/x', 'w')",
		"encher o /tmp":           "open('/tmp/x', 'wb').write(b'x' * (40 << 20))",
		"programa no /tmp":        "shutil.copy('/bin/true', '/tmp/t'); os.chmod('/tmp/t', 0o755); subprocess.run(['/tmp/t'], check=True)",
		"trocar o runtime":        "open('/proc/1/exe', 'r+b')",
		"ler senhas":              "open('/etc/shadow').read()",
		"virar root":              "os.setuid(0)",
		"montar pasta":            "syscall(165, b'none', b'/tmp', b'tmpfs', 0, None)",
		"novo namespace":          "syscall(272, 0x10000000)",
		"criar dispositivo":       "os.mknod('/tmp/disco', 0o60666, os.makedev(8, 0))",
		"trocar a raiz":           "os.chroot('/tmp')",
		"carregar módulo":         "syscall(175, buf, 256, b'')",
		"eBPF":                    "syscall(321, 0, buf, 128)",
		"io_uring":                "syscall(425, 8, buf)",
		"perf":                    "syscall(298, buf, 0, -1, -1, 0)",
		"userfaultfd":             "syscall(323, 1)",
		"chaves do kernel":        "syscall(250, 0, -3, 1)",
		"mudar o relógio":         "import time; time.clock_settime(time.CLOCK_REALTIME, 0)",
		"mudar o kernel":          "open('/proc/sys/kernel/core_pattern', 'w').write('|/x')",
		"desligar a máquina":      "syscall(169, 0xfee1dead, 672274793, 0x4321fedc, None)",
	}
	for name, code := range attempts {
		t.Run(name, func(t *testing.T) {
			res := run(t, attackHeader+code+"\nprint('escapou')", "", func(l *Limits) { l.Memory = 128 << 20 })
			expect(t, res, Exited)
			if res.ExitCode == 0 || bytes.Contains(res.Stdout, []byte("escapou")) {
				t.Fatal("conseguiu")
			}
			if !bytes.Contains(res.Stderr, []byte("[Errno ")) {
				t.Fatalf("falhou sem o sistema barrar: %s", res.Stderr)
			}
		})
	}
}

func TestSeesOnlyItself(t *testing.T) {
	res := run(t, "import os; print([p for p in os.listdir('/proc') if p.isdigit()])", "", nil)
	if got := strings.TrimSpace(string(res.Stdout)); got != "['1']" {
		t.Fatalf("vê os processos %s", got)
	}
}

// Prova que o programa fala com o kernel do gVisor, e não com o do servidor.
func TestHostKernelIsHidden(t *testing.T) {
	if runtimeName() != GVisor {
		t.Skip("só o gVisor esconde o kernel do servidor")
	}
	host, err := os.ReadFile("/proc/cmdline")
	if err != nil {
		t.Fatal(err)
	}
	res := run(t, "print(open('/proc/version').read(), open('/proc/cmdline').read())", "", nil)
	expect(t, res, Exited)
	if !bytes.Contains(res.Stdout, []byte("gvisor")) || bytes.Contains(res.Stdout, bytes.TrimSpace(host)) {
		t.Fatalf("viu o kernel do servidor: %s", res.Stdout)
	}
}

func TestCheckRefusesMissingRuntime(t *testing.T) {
	err := New("/var/run/docker.sock", "nao-existe").Check(context.Background())
	if err == nil || !strings.Contains(err.Error(), "nao-existe") {
		t.Fatal(err)
	}
}

func TestCancelRemovesContainer(t *testing.T) {
	s := newSandbox()
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	_, err := s.Run(ctx, Job{
		Image: "python:3.13-slim", Cmd: []string{"sleep", "777"},
		Limits: Limits{Time: time.Minute, Memory: 64 << 20, Output: 1 << 20},
	})
	if err == nil {
		t.Fatal("esperava o erro do cancelamento")
	}
	var list []struct{ Command string }
	if err := s.docker.call(context.Background(), "GET", "/containers/json?all=1", nil, &list); err != nil {
		t.Fatal(err)
	}
	for _, c := range list {
		if strings.Contains(c.Command, "sleep 777") {
			t.Fatal("o contêiner ficou para trás")
		}
	}
}
