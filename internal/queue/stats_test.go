package queue

import (
	"context"
	"encoding/json"
	"testing"
)

func TestStats(t *testing.T) {
	ctx := context.Background()
	q := open(t, 10)
	type stats struct {
		Waiting   int   `json:"na_fila"`
		Running   int   `json:"avaliando"`
		Done      int   `json:"prontos"`
		Retried   int   `json:"refeitos"`
		PerMinute []int `json:"por_minuto"`
		Wait      struct {
			Half *float64 `json:"metade"`
		} `json:"espera_ms"`
		Stages struct {
			Compile *float64 `json:"compilacao"`
			Run     *float64 `json:"execucao"`
			Prepare *float64 `json:"preparo"`
		} `json:"etapas_ms"`
	}
	read := func() (s stats) {
		t.Helper()
		data, err := q.Stats(ctx)
		if err != nil {
			t.Fatal(err)
		}
		if err := json.Unmarshal(data, &s); err != nil {
			t.Fatal(err)
		}
		return s
	}

	if s := read(); s.Done != 0 || len(s.PerMinute) != StatsMinutes || s.Wait.Half != nil {
		t.Fatalf("vazio: %+v", s)
	}

	// Um na fila, um avaliando, dois prontos (há 0 e 2 minutos) e um velho demais.
	if _, err := q.db.Exec(ctx, `
		INSERT INTO envios (problema, linguagem, codigo, estado, tentativas, trabalhador, criado_em, iniciado_em, terminado_em, resultado)
		SELECT 'soma', 'c', 'x', estado, tentativas, 'a', coalesce(fim, now()) - interval '3 s', fim - interval '1 s', fim,
		       '{"veredito": "aceito", "compilacao_ms": 200, "execucao_ms": 300}'
		FROM (VALUES ('na_fila', 0, NULL), ('avaliando', 1, NULL), ('pronto', 1, now()),
		             ('pronto', 2, now() - interval '150 s'), ('pronto', 1, now() - interval '1 hour'))
		     v(estado, tentativas, fim)`); err != nil {
		t.Fatal(err)
	}
	s := read()
	if s.Waiting != 1 || s.Running != 1 || s.Done != 2 || s.Retried != 1 {
		t.Fatalf("%+v", s)
	}
	last := len(s.PerMinute) - 1
	if s.PerMinute[last] != 1 || s.PerMinute[last-1] != 0 || s.PerMinute[last-2] != 1 {
		t.Fatalf("por minuto: %v", s.PerMinute)
	}
	if *s.Wait.Half != 2000 || *s.Stages.Compile != 200 || *s.Stages.Run != 300 || *s.Stages.Prepare != 500 {
		t.Fatalf("espera %v, etapas %v %v %v", *s.Wait.Half, *s.Stages.Compile, *s.Stages.Run, *s.Stages.Prepare)
	}
}
