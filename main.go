// O juiz recebe código de desconhecidos, roda isolado e diz se está certo.
package main

import (
	"context"
	"embed"
	"encoding/json"
	"errors"
	"flag"
	"io/fs"
	"log"
	"net/http"
	"os"
	"os/signal"
	"runtime"
	"strings"
	"syscall"
	"time"

	"github.com/maltezgabriel55-boop/juiz-de-codigo/internal/judge"
	"github.com/maltezgabriel55-boop/juiz-de-codigo/internal/sandbox"
)

//go:embed web
var webFiles embed.FS

const maxCode = 64 << 10

func main() {
	addr := flag.String("addr", "127.0.0.1:8080", "endereço do servidor")
	dir := flag.String("problemas", "problemas", "pasta dos problemas")
	socket := flag.String("docker", "/var/run/docker.sock", "socket do Docker")
	parallel := flag.Int("paralelo", max(1, runtime.NumCPU()/2), "envios avaliados ao mesmo tempo")
	flag.Parse()
	if *parallel < 1 {
		log.Fatal("-paralelo precisa ser pelo menos 1")
	}

	problems, err := judge.LoadProblems(*dir)
	if err != nil {
		log.Fatal(err)
	}
	box := sandbox.New(*socket)
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	if err := box.CheckImages(ctx, judge.Images()...); err != nil {
		log.Fatalf("Docker desligado ou imagem faltando (%s): %v", strings.Join(judge.Images(), ", "), err)
	}
	if err := box.RemoveLeftovers(ctx); err != nil {
		log.Fatal(err)
	}

	server := &http.Server{
		Addr:              *addr,
		Handler:           newHandler(judge.New(box, *parallel), problems),
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       10 * time.Second,
	}
	go func() {
		<-ctx.Done()
		_ = server.Close()
	}()
	log.Printf("Juiz no ar em http://%s", *addr)
	if err := server.ListenAndServe(); !errors.Is(err, http.ErrServerClosed) {
		log.Fatal(err)
	}
}

func newHandler(j *judge.Judge, problems []judge.Problem) http.Handler {
	byID := map[string]judge.Problem{}
	for _, p := range problems {
		byID[p.ID] = p
	}
	web, err := fs.Sub(webFiles, "web")
	if err != nil {
		panic(err)
	}

	mux := http.NewServeMux()
	mux.Handle("GET /", http.FileServerFS(web))
	mux.HandleFunc("GET /api/problemas", func(w http.ResponseWriter, _ *http.Request) {
		reply(w, http.StatusOK, problems)
	})
	mux.HandleFunc("POST /api/envios", func(w http.ResponseWriter, r *http.Request) {
		// Exigir JSON impede que outro site mande envios pelo navegador da pessoa.
		if r.Header.Get("Content-Type") != "application/json" {
			fail(w, http.StatusUnsupportedMediaType, "Envie JSON.")
			return
		}
		var in struct {
			Problem  string `json:"problema"`
			Language string `json:"linguagem"`
			Code     string `json:"codigo"`
		}
		// O JSON pode ocupar mais que o código, por causa dos escapes.
		if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4*maxCode)).Decode(&in); err != nil {
			fail(w, http.StatusBadRequest, "Pedido inválido ou grande demais.")
			return
		}
		if in.Code == "" || len(in.Code) > maxCode {
			fail(w, http.StatusBadRequest, "O código precisa ter entre 1 byte e 64 KB.")
			return
		}
		problem, ok := byID[in.Problem]
		if !ok {
			fail(w, http.StatusNotFound, "Problema não encontrado.")
			return
		}
		report, err := j.Evaluate(r.Context(), problem, in.Language, in.Code)
		switch {
		case errors.Is(err, judge.ErrLanguage):
			fail(w, http.StatusBadRequest, "Linguagem não aceita. Use python ou c.")
		case r.Context().Err() != nil: // a pessoa foi embora
		case err != nil:
			log.Printf("envio para %s: %v", in.Problem, err)
			fail(w, http.StatusInternalServerError, "O juiz falhou. Tente de novo.")
		default:
			reply(w, http.StatusOK, report)
		}
	})
	return mux
}

func fail(w http.ResponseWriter, status int, message string) {
	reply(w, status, map[string]string{"erro": message})
}

func reply(w http.ResponseWriter, status int, body any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(body)
}
