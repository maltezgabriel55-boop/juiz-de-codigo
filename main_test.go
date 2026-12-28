package main

import (
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/maltezgabriel55-boop/juiz-de-codigo/internal/judge"
	"github.com/maltezgabriel55-boop/juiz-de-codigo/internal/sandbox"
)

func TestAPI(t *testing.T) {
	problems, err := judge.LoadProblems("problemas")
	if err != nil {
		t.Fatal(err)
	}
	h := newHandler(judge.New(sandbox.New("/var/run/docker.sock"), 1), problems)
	const json = "application/json"
	cases := []struct {
		name, kind, body string
		status           int
		contains         string
	}{
		{"certo", json, `{"problema":"soma","linguagem":"python","codigo":"print(sum(map(int, input().split())))"}`, 200, `"veredito":"aceito"`},
		{"não é JSON", "text/plain", `{}`, 415, "JSON"},
		{"JSON quebrado", json, `{`, 400, "inválido"},
		{"sem código", json, `{"problema":"soma","linguagem":"c"}`, 400, "64 KB"},
		{"código grande", json, `{"codigo":"` + strings.Repeat("x", maxCode+1) + `"}`, 400, "64 KB"},
		{"pedido gigante", json, `{"codigo":"` + strings.Repeat("x", 5*maxCode) + `"}`, 400, "grande"},
		{"problema errado", json, `{"problema":"../soma","codigo":"x"}`, 404, "encontrado"},
		{"linguagem errada", json, `{"problema":"soma","linguagem":"cobol","codigo":"x"}`, 400, "Linguagem"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			req := httptest.NewRequest("POST", "/api/envios", strings.NewReader(c.body))
			req.Header.Set("Content-Type", c.kind)
			res := httptest.NewRecorder()
			h.ServeHTTP(res, req)
			if res.Code != c.status || !strings.Contains(res.Body.String(), c.contains) {
				t.Fatalf("%d %s", res.Code, res.Body)
			}
		})
	}
}
