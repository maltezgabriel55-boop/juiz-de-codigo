package queue

import (
	"context"
	"errors"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/maltezgabriel55-boop/juiz-de-codigo/internal/testdb"
)

const expired = -time.Second // um prazo que já nasce vencido

func open(t *testing.T, limit int) *Queue {
	t.Helper()
	q, err := Open(context.Background(), testdb.URL(t), limit)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(q.Close)
	return q
}

func add(t *testing.T, q *Queue) string {
	t.Helper()
	s, err := q.Add(context.Background(), "soma", "c", "x")
	if err != nil {
		t.Fatal(err)
	}
	return s.ID
}

func claim(t *testing.T, q *Queue, lease time.Duration) *Submission {
	t.Helper()
	s, err := q.Claim(context.Background(), "teste", lease)
	if err != nil {
		t.Fatal(err)
	}
	return s
}

func TestEachSubmissionGoesToOneWorker(t *testing.T) {
	q := open(t, 1000)
	const total = 200
	for range total {
		add(t, q)
	}
	var (
		mu   sync.Mutex
		seen = map[string]int{}
		wg   sync.WaitGroup
	)
	for range 8 {
		wg.Go(func() {
			for {
				s, err := q.Claim(context.Background(), "teste", time.Minute)
				if err != nil {
					t.Error(err)
					return
				}
				if s == nil {
					return
				}
				mu.Lock()
				seen[s.ID]++
				mu.Unlock()
			}
		})
	}
	wg.Wait()
	if len(seen) != total {
		t.Fatalf("%d envios entregues, esperava %d", len(seen), total)
	}
	for id, n := range seen {
		if n != 1 {
			t.Fatalf("%s entregue %d vezes", id, n)
		}
	}
}

func TestOldestFirst(t *testing.T) {
	q := open(t, 10)
	first, second := add(t, q), add(t, q)
	if a, b := claim(t, q, time.Minute), claim(t, q, time.Minute); a.ID != first || b.ID != second {
		t.Fatal("fora de ordem")
	}
}

// Um trabalhador lento volta depois de perder o envio: não pode mudar nada.
func TestLateWorkerIsIgnored(t *testing.T) {
	ctx := context.Background()
	q := open(t, 10)
	id := add(t, q)
	slow := claim(t, q, expired)
	fast := claim(t, q, time.Minute)
	if fast == nil || fast.ID != id || fast.Attempt != 2 {
		t.Fatalf("o envio não voltou: %+v", fast)
	}
	if ok, err := q.Renew(ctx, slow, time.Minute); ok || err != nil {
		t.Fatal("renovou sem ser dono", err)
	}
	if ok, err := q.Finish(ctx, slow, "atrasado"); ok || err != nil {
		t.Fatal("gravou sem ser dono", err)
	}
	if ok, err := q.Finish(ctx, fast, "certo"); !ok || err != nil {
		t.Fatal("o dono não gravou", err)
	}
	s, err := q.Get(ctx, id)
	if err != nil || s.State != Done || string(s.Result) != `"certo"` {
		t.Fatalf("%+v %v", s, err)
	}
}

func TestRenewKeepsSubmission(t *testing.T) {
	q := open(t, 10)
	add(t, q)
	s := claim(t, q, expired)
	if ok, err := q.Renew(context.Background(), s, time.Minute); !ok || err != nil {
		t.Fatal(ok, err)
	}
	if other := claim(t, q, time.Minute); other != nil {
		t.Fatal("outro trabalhador pegou um envio com prazo em dia")
	}
}

func TestGivesUpAfterMaxAttempts(t *testing.T) {
	ctx := context.Background()
	q := open(t, 10)
	id := add(t, q)
	for range MaxAttempts {
		if n, err := q.GiveUp(ctx, "falha"); n != 0 || err != nil {
			t.Fatal("desistiu cedo", n, err)
		}
		if claim(t, q, expired) == nil {
			t.Fatal("faltou uma tentativa")
		}
	}
	if claim(t, q, expired) != nil {
		t.Fatal("passou do máximo de tentativas")
	}
	if n, err := q.GiveUp(ctx, "falha"); n != 1 || err != nil {
		t.Fatal(n, err)
	}
	if s, err := q.Get(ctx, id); err != nil || s.State != Done {
		t.Fatalf("%+v %v", s, err)
	}
}

func TestFullQueue(t *testing.T) {
	q := open(t, 2)
	add(t, q)
	add(t, q)
	if _, err := q.Add(context.Background(), "soma", "c", "x"); !errors.Is(err, ErrFull) {
		t.Fatal(err)
	}
	claim(t, q, time.Minute)
	add(t, q)
}

func TestNotFound(t *testing.T) {
	q := open(t, 1)
	for _, id := range []string{"x", "00000000-0000-0000-0000-000000000000", strings.Repeat("a", 9999)} {
		if _, err := q.Get(context.Background(), id); !errors.Is(err, ErrNotFound) {
			t.Fatal(id, err)
		}
	}
}
