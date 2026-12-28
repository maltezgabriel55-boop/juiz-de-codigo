package main

import (
	"embed"
	"encoding/json"
	"errors"
	"io/fs"
	"log"
	"net/http"
	"slices"
	"strings"

	"github.com/maltezgabriel55-boop/juiz-de-codigo/internal/judge"
	"github.com/maltezgabriel55-boop/juiz-de-codigo/internal/queue"
)

//go:embed web
var webFiles embed.FS

const maxCode = 64 << 10

func newHandler(q *queue.Queue, problems map[string]judge.Problem) http.Handler {
	var list []judge.Problem
	for _, p := range problems {
		list = append(list, p)
	}
	slices.SortFunc(list, func(a, b judge.Problem) int { return strings.Compare(a.Title, b.Title) })
	web, err := fs.Sub(webFiles, "web")
	if err != nil {
		panic(err)
	}

	mux := http.NewServeMux()
	mux.Handle("GET /", http.FileServerFS(web))
	mux.HandleFunc("GET /api/problemas", func(w http.ResponseWriter, _ *http.Request) {
		reply(w, http.StatusOK, list)
	})
	mux.HandleFunc("GET /api/medidas", func(w http.ResponseWriter, r *http.Request) {
		stats, err := q.Stats(r.Context())
		if err != nil {
			internal(w, err)
			return
		}
		reply(w, http.StatusOK, stats)
	})
	mux.HandleFunc("GET /api/envios/{id}", func(w http.ResponseWriter, r *http.Request) {
		status, err := q.Get(r.Context(), r.PathValue("id"))
		switch {
		case errors.Is(err, queue.ErrNotFound):
			fail(w, http.StatusNotFound, "Envio não encontrado.")
		case err != nil:
			internal(w, err)
		default:
			reply(w, http.StatusOK, status)
		}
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
		if strings.ContainsRune(in.Code, 0) { // o PostgreSQL não guarda este caractere em texto
			fail(w, http.StatusBadRequest, "O código tem um caractere inválido.")
			return
		}
		if _, ok := problems[in.Problem]; !ok {
			fail(w, http.StatusNotFound, "Problema não encontrado.")
			return
		}
		if !judge.HasLanguage(in.Language) {
			fail(w, http.StatusBadRequest, "Linguagem não aceita. Use python ou c.")
			return
		}
		status, err := q.Add(r.Context(), in.Problem, in.Language, in.Code)
		switch {
		case errors.Is(err, queue.ErrFull):
			w.Header().Set("Retry-After", "10")
			fail(w, http.StatusServiceUnavailable, "A fila está cheia. Tente daqui a pouco.")
		case err != nil:
			internal(w, err)
		default:
			w.Header().Set("Location", "/api/envios/"+status.ID)
			reply(w, http.StatusAccepted, status)
		}
	})
	return mux
}

func internal(w http.ResponseWriter, err error) {
	log.Print(err)
	fail(w, http.StatusInternalServerError, "O juiz falhou. Tente de novo.")
}

func fail(w http.ResponseWriter, status int, message string) {
	reply(w, status, map[string]string{"erro": message})
}

func reply(w http.ResponseWriter, status int, body any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(body)
}
