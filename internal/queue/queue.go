// Package queue guarda os envios no PostgreSQL e os distribui aos trabalhadores.
//
// Quem pega um envio ganha um prazo e precisa renová-lo enquanto trabalha. Se a
// máquina cair, o prazo vence e outro trabalhador pega o mesmo envio. Todos os
// prazos usam o relógio do banco, porque o das máquinas pode estar diferente.
package queue

import (
	"context"
	_ "embed"
	"encoding/json"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"
)

//go:embed schema.sql
var schema string

const (
	Waiting = "na_fila"
	Done    = "pronto"

	// MaxAttempts evita que um envio que derruba o trabalhador rode para sempre.
	MaxAttempts = 3
	// schemaLock é um número qualquer, igual em todos os processos.
	schemaLock = 7203
)

var (
	ErrFull     = errors.New("fila cheia")
	ErrNotFound = errors.New("envio não encontrado")
)

// Submission é um envio. Attempt identifica quem está com ele: só a tentativa
// mais recente pode renovar o prazo ou gravar o resultado.
type Submission struct {
	ID       string
	Problem  string
	Language string
	Code     string
	Attempt  int
}

// Status é o que a pessoa que enviou acompanha.
type Status struct {
	ID     string          `json:"id"`
	State  string          `json:"estado"`
	Result json.RawMessage `json:"resultado,omitempty"`
}

type Queue struct {
	db    *pgxpool.Pool
	limit int
}

// Open conecta e cria a tabela, se faltar. limit é o máximo de envios em espera.
func Open(ctx context.Context, url string, limit int) (*Queue, error) {
	db, err := pgxpool.New(ctx, url)
	if err != nil {
		return nil, err
	}
	err = pgx.BeginFunc(ctx, db, func(tx pgx.Tx) error {
		// Vários processos sobem juntos, e um precisa esperar o outro criar a tabela.
		if _, err := tx.Exec(ctx, "SELECT pg_advisory_xact_lock($1)", schemaLock); err != nil {
			return err
		}
		_, err := tx.Exec(ctx, schema)
		return err
	})
	if err != nil {
		db.Close()
		return nil, err
	}
	return &Queue{db, limit}, nil
}

func (q *Queue) Close() { q.db.Close() }

// Add põe um envio na fila. O limite é aproximado: dois pedidos no mesmo
// instante podem passar juntos, o que não faz diferença aqui.
func (q *Queue) Add(ctx context.Context, problem, language, code string) (Status, error) {
	s := Status{State: Waiting}
	err := q.db.QueryRow(ctx, `
		INSERT INTO envios (problema, linguagem, codigo)
		SELECT $1, $2, $3
		WHERE (SELECT count(*) FROM envios WHERE estado = 'na_fila') < $4
		RETURNING id::text`, problem, language, code, q.limit).Scan(&s.ID)
	if errors.Is(err, pgx.ErrNoRows) {
		return s, ErrFull
	}
	return s, err
}

func (q *Queue) Get(ctx context.Context, id string) (Status, error) {
	var s Status
	var key pgtype.UUID
	if key.Scan(id) != nil {
		return s, ErrNotFound
	}
	err := q.db.QueryRow(ctx, "SELECT id::text, estado, resultado FROM envios WHERE id = $1", key).
		Scan(&s.ID, &s.State, &s.Result)
	if errors.Is(err, pgx.ErrNoRows) {
		return s, ErrNotFound
	}
	return s, err
}

// Claim entrega o envio mais antigo que está livre ou com o prazo vencido.
// Devolve nil quando não há nada. SKIP LOCKED faz cada trabalhador pular a
// linha que outro está pegando, em vez de esperar por ela.
func (q *Queue) Claim(ctx context.Context, worker string, lease time.Duration) (*Submission, error) {
	var s Submission
	err := q.db.QueryRow(ctx, `
		UPDATE envios
		SET estado = 'avaliando', tentativas = tentativas + 1, trabalhador = $1,
		    iniciado_em = now(), prazo = now() + $2::interval
		WHERE id = (
			SELECT id FROM envios
			WHERE estado = 'na_fila'
			   OR (estado = 'avaliando' AND prazo < now() AND tentativas < $3)
			ORDER BY criado_em
			LIMIT 1
			FOR UPDATE SKIP LOCKED
		)
		RETURNING id::text, problema, linguagem, codigo, tentativas`, worker, lease, MaxAttempts).
		Scan(&s.ID, &s.Problem, &s.Language, &s.Code, &s.Attempt)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &s, nil
}

// Renew estende o prazo. false quer dizer que o envio já é de outro trabalhador.
func (q *Queue) Renew(ctx context.Context, s *Submission, lease time.Duration) (bool, error) {
	tag, err := q.db.Exec(ctx, `
		UPDATE envios SET prazo = now() + $3::interval
		WHERE id = $1 AND tentativas = $2 AND estado = 'avaliando'`, s.ID, s.Attempt, lease)
	return tag.RowsAffected() == 1, err
}

// Finish grava o resultado. false quer dizer que o envio já era de outro
// trabalhador, e este resultado foi descartado.
func (q *Queue) Finish(ctx context.Context, s *Submission, result any) (bool, error) {
	data, err := json.Marshal(result)
	if err != nil {
		return false, err
	}
	tag, err := q.db.Exec(ctx, `
		UPDATE envios SET estado = 'pronto', resultado = $3, prazo = NULL, terminado_em = now()
		WHERE id = $1 AND tentativas = $2 AND estado = 'avaliando'`, s.ID, s.Attempt, data)
	return tag.RowsAffected() == 1, err
}

// GiveUp encerra com result os envios que gastaram todas as tentativas.
func (q *Queue) GiveUp(ctx context.Context, result any) (int64, error) {
	data, err := json.Marshal(result)
	if err != nil {
		return 0, err
	}
	tag, err := q.db.Exec(ctx, `
		UPDATE envios SET estado = 'pronto', resultado = $1, prazo = NULL, terminado_em = now()
		WHERE estado = 'avaliando' AND prazo < now() AND tentativas >= $2`, data, MaxAttempts)
	return tag.RowsAffected(), err
}
