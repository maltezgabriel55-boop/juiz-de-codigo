// O juiz recebe código de desconhecidos, roda isolado e diz se está certo.
//
//	juiz api          recebe os envios e mostra a página
//	juiz trabalhador  avalia os envios; pode haver vários, em várias máquinas
//	juiz carga        manda muitos envios de uma vez e mede quantos por minuto
//	juiz cola PASTA   aponta programas parecidos demais
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"log"
	"net/http"
	"os"
	"os/signal"
	"runtime"
	"syscall"
	"time"

	"github.com/maltezgabriel55-boop/juiz-de-codigo/internal/judge"
	"github.com/maltezgabriel55-boop/juiz-de-codigo/internal/queue"
	"github.com/maltezgabriel55-boop/juiz-de-codigo/internal/sandbox"
	"github.com/maltezgabriel55-boop/juiz-de-codigo/internal/worker"
)

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	if err := run(ctx, os.Args[1:]); err != nil {
		log.Fatal(err)
	}
}

func run(ctx context.Context, args []string) error {
	if len(args) == 0 {
		return errors.New("use: juiz api, trabalhador, carga ou cola")
	}
	flags := flag.NewFlagSet(args[0], flag.ExitOnError)
	if args[0] == "carga" {
		api := flags.String("api", "http://127.0.0.1:8080", "endereço da API")
		total := flags.Int("envios", 100, "quantos envios mandar")
		_ = flags.Parse(args[1:])
		return load(ctx, *api, *total)
	}
	if args[0] == "cola" {
		percent := flags.Int("minimo", 60, "mostrar pares a partir desta porcentagem")
		_ = flags.Parse(args[1:])
		if flags.NArg() != 1 || *percent < 1 || *percent > 100 {
			return errors.New("use: juiz cola [-minimo 1 a 100] PASTA")
		}
		return findCheating(os.Stdout, flags.Arg(0), *percent)
	}
	dir := flags.String("problemas", "problemas", "pasta dos problemas")

	switch args[0] {
	case "api":
		addr := flags.String("addr", "127.0.0.1:8080", "endereço do servidor")
		limit := flags.Int("limite", 1000, "máximo de envios em espera")
		_ = flags.Parse(args[1:])
		return withQueue(ctx, *dir, *limit, func(q *queue.Queue, problems map[string]judge.Problem) error {
			return serve(ctx, *addr, newHandler(q, problems))
		})
	case "trabalhador":
		socket := flags.String("docker", "/var/run/docker.sock", "socket do Docker")
		runtimeName := flags.String("runtime", sandbox.GVisor, "runsc (gVisor) ou runc (comum, só para desenvolver)")
		// Usar todos os núcleos faria um envio atrasar o relógio do outro.
		parallel := flags.Int("paralelo", max(1, runtime.NumCPU()/2), "envios avaliados ao mesmo tempo")
		lease := flags.Duration("prazo", 15*time.Second, "tempo sem sinal até outro trabalhador assumir o envio")
		_ = flags.Parse(args[1:])
		if *parallel < 1 || *lease < time.Second {
			return errors.New("-paralelo precisa ser pelo menos 1, e -prazo pelo menos 1s")
		}
		if *runtimeName == sandbox.Shared {
			log.Print("ATENÇÃO: sem o gVisor, os envios dividem o kernel com este servidor. Não aceite código de desconhecidos.")
		}
		box := sandbox.New(*socket, *runtimeName)
		if err := box.Check(ctx, judge.Images()...); err != nil {
			return fmt.Errorf("preparando o Docker (veja \"Rodar\" no README): %w", err)
		}
		j := judge.New(box)
		if err := j.Warmup(ctx); err != nil {
			return err
		}
		host, err := os.Hostname()
		if err != nil {
			return err
		}
		return withQueue(ctx, *dir, 0, func(q *queue.Queue, problems map[string]judge.Problem) error {
			w := worker.Worker{
				Name: fmt.Sprintf("%s-%d", host, os.Getpid()), Queue: q, Judge: j,
				Problems: problems, Lease: *lease, Parallel: *parallel,
			}
			log.Printf("trabalhador %s pronto, %d envios por vez", w.Name, w.Parallel)
			w.Run(ctx)
			return nil
		})
	}
	return fmt.Errorf("comando %q desconhecido: use api, trabalhador, carga ou cola", args[0])
}

func withQueue(ctx context.Context, dir string, limit int, do func(*queue.Queue, map[string]judge.Problem) error) error {
	problems, err := judge.LoadProblems(dir)
	if err != nil {
		return err
	}
	url := os.Getenv("DATABASE_URL")
	if url == "" {
		return errors.New("falta a variável DATABASE_URL")
	}
	q, err := queue.Open(ctx, url, limit)
	if err != nil {
		return fmt.Errorf("abrindo o banco: %w", err)
	}
	defer q.Close()
	return do(q, problems)
}

func serve(ctx context.Context, addr string, handler http.Handler) error {
	server := &http.Server{
		Addr:              addr,
		Handler:           handler,
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       10 * time.Second,
		WriteTimeout:      20 * time.Second,
	}
	failed := make(chan error, 1)
	go func() { failed <- server.ListenAndServe() }()
	log.Printf("Juiz no ar em http://%s", addr)
	select {
	case err := <-failed:
		return err
	case <-ctx.Done():
	}
	stopCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	return server.Shutdown(stopCtx)
}
