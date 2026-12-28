package sandbox

import (
	"bytes"
	"context"
	"strings"
	"testing"
	"time"
)

// Estes testes usam o Docker de verdade: um isolamento simulado não provaria nada.

func run(t *testing.T, code, stdin string, change func(*Limits)) Result {
	t.Helper()
	t.Parallel()
	limits := Limits{Time: 5 * time.Second, Memory: 64 << 20, Output: 1 << 20}
	if change != nil {
		change(&limits)
	}
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	res, err := New("/var/run/docker.sock").Run(ctx, Job{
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

func TestForkBomb(t *testing.T) {
	res := run(t, `
import os, time
n = 0
try:
    while n < 1000:
        if os.fork() == 0:
            time.sleep(60)
        n += 1
except OSError:
    print(n)
`, "", nil)
	expect(t, res, Exited)
	if n := strings.TrimSpace(string(res.Stdout)); n != "63" {
		t.Fatalf("criou %q processos, esperava parar em 63 filhos", n)
	}
}

// Cada linha tenta algo proibido e só escreve "escapou" se conseguir.
func TestForbidden(t *testing.T) {
	attempts := map[string]string{
		"rede":             "import socket; socket.create_connection(('1.1.1.1', 53), 2)",
		"rede do servidor": "import socket; socket.create_connection(('172.17.0.1', 22), 2)",
		"gravar no disco":  "open('/etc/x', 'w')",
		"virar root":       "import os; os.setuid(0)",
		"ler senhas":       "open('/etc/shadow').read()",
		"socket do Docker": "import os; os.stat('/var/run/docker.sock')",
		"montar pasta":     "import ctypes; assert ctypes.CDLL(None).mount(b'none', b'/tmp', b'tmpfs', 0, None) == 0",
		"encher o /tmp":    "open('/tmp/x', 'wb').write(b'x' * (40 << 20))",
		"programa no /tmp": "import os, shutil; shutil.copy('/bin/true', '/tmp/t'); os.chmod('/tmp/t', 0o755); assert os.spawnv(os.P_WAIT, '/tmp/t', ['t']) == 0",
	}
	for name, code := range attempts {
		t.Run(name, func(t *testing.T) {
			res := run(t, code+"\nprint('escapou')", "", func(l *Limits) { l.Memory = 128 << 20 })
			expect(t, res, Exited)
			if res.ExitCode == 0 || bytes.Contains(res.Stdout, []byte("escapou")) {
				t.Fatalf("conseguiu: %s", res.Stdout)
			}
		})
	}
}

func TestCancelRemovesContainer(t *testing.T) {
	s := New("/var/run/docker.sock")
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
