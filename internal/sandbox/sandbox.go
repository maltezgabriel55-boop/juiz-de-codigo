// Package sandbox executa um programa desconhecido dentro de um contêiner
// descartável, sem rede, sem disco gravável e com limites de recursos.
package sandbox

import (
	"context"
	"errors"
	"fmt"
	"io"
	"time"
)

const (
	label       = "juiz-de-codigo"
	nobody      = "65534:65534"
	maxPids     = 64
	cleanupTime = 10 * time.Second

	// O Docker às vezes avisa o fim do programa antes de marcar OOMKilled. Mas
	// nada dentro do contêiner consegue matar o processo principal com SIGKILL:
	// se não foi o juiz, foi o kernel, por falta de memória. O preço é que um
	// programa que termina com este código de propósito recebe o mesmo veredito.
	killedExitCode = 128 + 9
)

// Limits diz o quanto o programa pode gastar.
type Limits struct {
	Time   time.Duration
	Memory int64 // bytes
	Output int64 // bytes, somando stdout e stderr
}

// Job é uma execução.
type Job struct {
	Image  string
	Cmd    []string
	Dir    string // pasta do servidor que aparece em /box, só para leitura
	Stdin  []byte
	Limits Limits
}

// Status diz como a execução terminou.
type Status int

const (
	Exited Status = iota // terminou sozinho; ver ExitCode
	TimeLimit
	MemoryLimit
	OutputLimit
)

// Result é o que sobrou da execução.
type Result struct {
	Status   Status
	ExitCode int
	Stdout   []byte
	Stderr   []byte
	Duration time.Duration
}

// Sandbox cria os contêineres.
type Sandbox struct {
	docker  *docker
	runtime string
}

// GVisor é o runtime que põe um kernel próprio, escrito em Go, entre o programa
// e o kernel do servidor. Shared é o padrão do Docker, que divide o kernel.
const (
	GVisor = "runsc"
	Shared = "runc"
)

// New usa o Docker que atende no socket informado, com um dos runtimes acima.
func New(socket, runtime string) *Sandbox { return &Sandbox{newDocker(socket), runtime} }

// Check confirma que o Docker responde e que o runtime e as imagens estão instalados.
func (s *Sandbox) Check(ctx context.Context, images ...string) error {
	var info struct{ Runtimes map[string]any }
	if err := s.docker.call(ctx, "GET", "/info", nil, &info); err != nil {
		return err
	}
	if _, ok := info.Runtimes[s.runtime]; !ok {
		return fmt.Errorf("o Docker não tem o runtime %q", s.runtime)
	}
	for _, image := range images {
		if err := s.docker.call(ctx, "GET", "/images/"+image+"/json", nil, nil); err != nil {
			return err
		}
	}
	return nil
}

// RemoveLeftovers apaga contêineres que uma queda do juiz deixou para trás.
// Outros trabalhadores podem usar o mesmo Docker, então só os mais velhos que
// minAge saem: nenhuma execução normal dura tanto.
func (s *Sandbox) RemoveLeftovers(ctx context.Context, minAge time.Duration) error {
	var list []struct {
		Id      string
		Created int64
	}
	filter := query("all", "1", "filters", `{"label":["`+label+`"]}`)
	if err := s.docker.call(ctx, "GET", "/containers/json"+filter, nil, &list); err != nil {
		return err
	}
	var errs []error
	for _, c := range list {
		if time.Since(time.Unix(c.Created, 0)) > minAge {
			errs = append(errs, s.remove(c.Id))
		}
	}
	return errors.Join(errs...)
}

func (s *Sandbox) remove(id string) error {
	// Contexto próprio: a limpeza acontece mesmo se quem pediu já desistiu.
	ctx, cancel := context.WithTimeout(context.Background(), cleanupTime)
	defer cancel()
	return s.docker.call(ctx, "DELETE", "/containers/"+id+query("force", "1", "v", "1"), nil, nil)
}

func (s *Sandbox) containerConfig(job Job) map[string]any {
	host := map[string]any{
		"Runtime":        s.runtime,
		"NetworkMode":    "none",
		"IpcMode":        "none",
		"ReadonlyRootfs": true,
		"Tmpfs":          map[string]string{"/tmp": "rw,noexec,nosuid,nodev,size=32m"},
		"CapDrop":        []string{"ALL"},
		"SecurityOpt":    []string{"no-new-privileges"},
		"Memory":         job.Limits.Memory,
		"MemorySwap":     job.Limits.Memory, // igual a Memory: sem swap
		"NanoCpus":       1_000_000_000,
		"PidsLimit":      maxPids,
		"Ulimits": []map[string]any{
			{"Name": "core", "Soft": 0, "Hard": 0},
			{"Name": "nofile", "Soft": 128, "Hard": 128},
		},
		// Sem isto, o Docker gravaria toda a saída do programa no disco.
		"LogConfig": map[string]any{"Type": "none"},
	}
	if job.Dir != "" {
		host["Mounts"] = []map[string]any{
			{"Type": "bind", "Source": job.Dir, "Target": "/box", "ReadOnly": true},
		}
	}
	return map[string]any{
		"Image":           job.Image,
		"Cmd":             job.Cmd,
		"User":            nobody,
		"WorkingDir":      "/tmp",
		"Labels":          map[string]string{label: "1"},
		"OpenStdin":       true,
		"StdinOnce":       true,
		"AttachStdin":     true,
		"AttachStdout":    true,
		"AttachStderr":    true,
		"NetworkDisabled": true,
		"HostConfig":      host,
	}
}

// Run executa o programa e só volta depois de apagar o contêiner. O erro indica
// falha do juiz; falha do programa vem em Result.
func (s *Sandbox) Run(ctx context.Context, job Job) (res Result, err error) {
	var created struct{ Id string }
	if err := s.docker.call(ctx, "POST", "/containers/create", s.containerConfig(job), &created); err != nil {
		return res, err
	}
	id := created.Id
	defer func() { err = errors.Join(err, s.remove(id)) }()

	stream, err := s.docker.attach(ctx, id)
	if err != nil {
		return res, err
	}
	defer stream.conn.Close()

	if err := s.docker.call(ctx, "POST", "/containers/"+id+"/start", nil, nil); err != nil {
		return res, err
	}
	// O relógio só começa com o programa no ar: criar o contêiner não conta.
	runCtx, cancel := context.WithTimeout(ctx, job.Limits.Time)
	defer cancel()

	go func() {
		// Falhar aqui é normal: o programa pode terminar sem ler a entrada.
		_, _ = stream.conn.Write(job.Stdin)
		_ = stream.conn.CloseWrite()
	}()

	type output struct {
		stdout, stderr []byte
		err            error
	}
	outputs := make(chan output, 1)
	go func() {
		stdout, stderr, err := readOutput(stream.r, job.Limits.Output)
		if err != nil {
			cancel() // saída demais: não vale a pena esperar o resto
		}
		outputs <- output{stdout, stderr, err}
		// Continua lendo e jogando fora: com a conexão cheia, o Docker trava e
		// não consegue nem derrubar o contêiner.
		_, _ = io.Copy(io.Discard, stream.r)
	}()

	// Espera o processo, e não o fim da saída: um programa pode fechar a
	// própria saída e continuar rodando.
	waitErr := s.docker.call(runCtx, "POST", "/containers/"+id+"/wait", nil, &struct{}{})
	timedOut := errors.Is(runCtx.Err(), context.DeadlineExceeded)
	if waitErr != nil {
		if ctx.Err() != nil {
			return res, ctx.Err()
		}
		if runCtx.Err() == nil {
			return res, waitErr
		}
		if err := s.kill(id); err != nil {
			return res, err
		}
	}

	var out output
	select {
	case out = <-outputs:
	case <-time.After(cleanupTime):
		return res, errors.New("a saída do contêiner não fechou")
	}
	if out.err != nil && !errors.Is(out.err, errOutputLimit) {
		return res, fmt.Errorf("lendo a saída: %w", out.err)
	}

	var info struct {
		State struct {
			OOMKilled             bool
			ExitCode              int
			StartedAt, FinishedAt time.Time
		}
	}
	if err := s.docker.call(ctx, "GET", "/containers/"+id+"/json", nil, &info); err != nil {
		return res, err
	}
	res = Result{
		ExitCode: info.State.ExitCode,
		Stdout:   out.stdout,
		Stderr:   out.stderr,
		Duration: info.State.FinishedAt.Sub(info.State.StartedAt),
	}
	switch {
	case out.err != nil:
		res.Status = OutputLimit
	case info.State.OOMKilled, waitErr == nil && info.State.ExitCode == killedExitCode:
		res.Status = MemoryLimit
	case waitErr != nil && timedOut:
		res.Status = TimeLimit
	}
	return res, nil
}

// kill derruba o contêiner e espera ele parar de fato.
func (s *Sandbox) kill(id string) error {
	ctx, cancel := context.WithTimeout(context.Background(), cleanupTime)
	defer cancel()
	// O programa pode ter terminado neste instante, e aí o kill falha sem
	// problema. Quem decide é o wait.
	killErr := s.docker.call(ctx, "POST", "/containers/"+id+"/kill", nil, nil)
	if err := s.docker.call(ctx, "POST", "/containers/"+id+"/wait", nil, &struct{}{}); err != nil {
		return errors.Join(killErr, err)
	}
	return nil
}
