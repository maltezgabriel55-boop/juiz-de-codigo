package main

import (
	"cmp"
	"context"
	"encoding/json"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/maltezgabriel55-boop/juiz-de-codigo/internal/judge"
	"github.com/maltezgabriel55-boop/juiz-de-codigo/internal/queue"
	"github.com/maltezgabriel55-boop/juiz-de-codigo/internal/sandbox"
	"github.com/maltezgabriel55-boop/juiz-de-codigo/internal/testdb"
)

func openQueue(t *testing.T, url string, limit int) *queue.Queue {
	t.Helper()
	q, err := queue.Open(context.Background(), url, limit)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(q.Close)
	return q
}

func TestAPI(t *testing.T) {
	problems, err := judge.LoadProblems("problemas")
	if err != nil {
		t.Fatal(err)
	}
	h := newHandler(openQueue(t, testdb.URL(t), 1), problems)
	call := func(method, path, kind, body string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(method, path, strings.NewReader(body))
		req.Header.Set("Content-Type", kind)
		res := httptest.NewRecorder()
		h.ServeHTTP(res, req)
		return res
	}
	const jsonType = "application/json"
	const good = `{"problema":"soma","linguagem":"c","codigo":"x"}`
	cases := []struct {
		name, kind, body string
		status           int
		contains         string
	}{
		{"não é JSON", "text/plain", `{}`, 415, "JSON"},
		{"JSON quebrado", jsonType, `{`, 400, "inválido"},
		{"sem código", jsonType, `{"problema":"soma","linguagem":"c"}`, 400, "64 KB"},
		{"código grande", jsonType, `{"codigo":"` + strings.Repeat("x", maxCode+1) + `"}`, 400, "64 KB"},
		{"pedido gigante", jsonType, `{"codigo":"` + strings.Repeat("x", 5*maxCode) + `"}`, 400, "grande"},
		{"caractere nulo", jsonType, `{"problema":"soma","linguagem":"c","codigo":"a\u0000"}`, 400, "caractere"},
		{"problema errado", jsonType, `{"problema":"../soma","codigo":"x"}`, 404, "encontrado"},
		{"linguagem errada", jsonType, `{"problema":"soma","linguagem":"cobol","codigo":"x"}`, 400, "Linguagem"},
		{"certo", jsonType, good, 202, `"estado":"na_fila"`},
		{"fila cheia", jsonType, good, 503, "cheia"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			res := call("POST", "/api/envios", c.kind, c.body)
			if res.Code != c.status || !strings.Contains(res.Body.String(), c.contains) {
				t.Fatalf("%d %s", res.Code, res.Body)
			}
			if where := res.Header().Get("Location"); res.Code == 202 {
				if got := call("GET", where, "", ""); got.Code != 200 {
					t.Fatalf("%s: %d %s", where, got.Code, got.Body)
				}
			}
		})
	}
	if res := call("GET", "/api/envios/nada", "", ""); res.Code != 404 {
		t.Fatal(res.Code)
	}
}

// Derruba de verdade, com kill -9, o trabalhador que está no meio de um envio.
func TestKilledWorkerLosesNothing(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	bin := filepath.Join(t.TempDir(), "juiz")
	if out, err := exec.Command("go", "build", "-o", bin, ".").CombinedOutput(); err != nil {
		t.Fatalf("%v: %s", err, out)
	}
	url := testdb.URL(t)
	q := openQueue(t, url, 10)
	start := func() *exec.Cmd {
		cmd := exec.Command(bin, "trabalhador", "-prazo", "2s", "-paralelo", "1",
			"-runtime", cmp.Or(os.Getenv("JUIZ_RUNTIME"), sandbox.GVisor))
		cmd.Env = append(os.Environ(), "DATABASE_URL="+url)
		cmd.Stderr = os.Stderr
		if err := cmd.Start(); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = cmd.Process.Kill(); _ = cmd.Wait() })
		return cmd
	}

	victim := start()
	sent, err := q.Add(ctx, "soma", "python", "import time\ntime.sleep(0.5)\nprint(sum(map(int, input().split())))")
	if err != nil {
		t.Fatal(err)
	}
	waitFor(t, ctx, q, sent.ID, "avaliando")
	if err := victim.Process.Kill(); err != nil {
		t.Fatal(err)
	}
	start()
	done := waitFor(t, ctx, q, sent.ID, queue.Done)

	var report judge.Report
	if err := json.Unmarshal(done.Result, &report); err != nil || report.Verdict != judge.Accepted {
		t.Fatalf("%s %v", done.Result, err)
	}
	conn, err := pgx.Connect(ctx, url)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close(ctx)
	var attempts int
	if err := conn.QueryRow(ctx, "SELECT tentativas FROM envios WHERE id = $1", sent.ID).Scan(&attempts); err != nil {
		t.Fatal(err)
	}
	if attempts != 2 {
		t.Fatalf("%d tentativas, esperava 2: a queda não aconteceu no meio do envio", attempts)
	}
}

func waitFor(t *testing.T, ctx context.Context, q *queue.Queue, id, state string) queue.Status {
	t.Helper()
	for {
		s, err := q.Get(ctx, id)
		if err != nil {
			t.Fatal(err)
		}
		if s.State == state {
			return s
		}
		time.Sleep(20 * time.Millisecond)
	}
}

func TestFindCheating(t *testing.T) {
	var out strings.Builder
	if err := findCheating(&out, "internal/cola/testdata/python", 60); err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(out.String(), "100%  disfarcado.py (linhas 4 a 25)  e  original.py (linhas 1 a 16)\n") ||
		strings.Contains(out.String(), "independente") {
		t.Fatal(out.String())
	}
	if err := findCheating(&out, t.TempDir(), 60); err == nil {
		t.Fatal("aceitou uma pasta vazia")
	}
}
