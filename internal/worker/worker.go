// Package worker tira envios da fila e os entrega ao juiz.
package worker

import (
	"context"
	"fmt"
	"log"
	"sync"
	"time"

	"github.com/maltezgabriel55-boop/juiz-de-codigo/internal/judge"
	"github.com/maltezgabriel55-boop/juiz-de-codigo/internal/queue"
)

const (
	pollEvery     = 300 * time.Millisecond
	cleanEvery    = 30 * time.Second
	dbTimeout     = 5 * time.Second
	maxEvaluation = 5 * time.Minute // só para o caso de o Docker travar
)

type Worker struct {
	Name     string
	Queue    *queue.Queue
	Judge    *judge.Judge
	Problems map[string]judge.Problem
	Lease    time.Duration
	Parallel int
}

// Run trabalha até ctx acabar. Ao parar, termina o que já começou.
func (w *Worker) Run(ctx context.Context) {
	var wg sync.WaitGroup
	for range w.Parallel {
		wg.Go(func() { w.loop(ctx) })
	}
	wg.Go(func() { w.clean(ctx) })
	wg.Wait()
}

func (w *Worker) loop(ctx context.Context) {
	for ctx.Err() == nil {
		s, err := w.Queue.Claim(ctx, w.Name, w.Lease)
		switch {
		case ctx.Err() != nil:
		case err != nil:
			log.Printf("buscando envio: %v", err)
			sleep(ctx, w.Lease/3)
		case s == nil:
			sleep(ctx, pollEvery)
		default:
			if err := w.process(context.WithoutCancel(ctx), s); err != nil {
				log.Printf("envio %s, tentativa %d: %v", s.ID, s.Attempt, err)
				// O envio volta à fila quando o prazo vencer. A pausa evita que
				// uma máquina com defeito gaste as tentativas dos outros envios.
				sleep(ctx, 2*w.Lease)
			}
		}
	}
}

func (w *Worker) process(ctx context.Context, s *queue.Submission) error {
	problem, ok := w.Problems[s.Problem]
	if !ok {
		return fmt.Errorf("problema %q não existe neste trabalhador", s.Problem)
	}
	evalCtx, cancel := context.WithTimeout(ctx, maxEvaluation)
	defer cancel()
	go w.keepLease(evalCtx, cancel, s)

	report, err := w.Judge.Evaluate(evalCtx, problem, s.Language, s.Code)
	if err != nil {
		return err
	}
	dbCtx, cancelDB := context.WithTimeout(ctx, dbTimeout)
	defer cancelDB()
	saved, err := w.Queue.Finish(dbCtx, s, report)
	if err == nil && !saved {
		log.Printf("envio %s, tentativa %d: resultado descartado, outro trabalhador assumiu", s.ID, s.Attempt)
	}
	return err
}

// keepLease renova o prazo e cancela a avaliação se o envio passou para outro.
func (w *Worker) keepLease(ctx context.Context, cancel func(), s *queue.Submission) {
	for sleep(ctx, w.Lease/3) {
		mine, err := w.Queue.Renew(ctx, s, w.Lease)
		if ctx.Err() != nil {
			return
		}
		if err != nil {
			log.Printf("renovando o prazo de %s: %v", s.ID, err)
		} else if !mine {
			cancel()
			return
		}
	}
}

func (w *Worker) clean(ctx context.Context) {
	for {
		n, err := w.Queue.GiveUp(ctx, judge.Report{Verdict: judge.JudgeFailure})
		if err != nil && ctx.Err() == nil {
			log.Printf("encerrando envios sem tentativas: %v", err)
		} else if n > 0 {
			log.Printf("%d envios encerrados depois de %d tentativas", n, queue.MaxAttempts)
		}
		if err := w.Judge.RemoveLeftovers(ctx); err != nil && ctx.Err() == nil {
			log.Printf("limpando sobras: %v", err)
		}
		if !sleep(ctx, min(cleanEvery, w.Lease)) {
			return
		}
	}
}

// sleep devolve false se ctx acabou antes do tempo.
func sleep(ctx context.Context, d time.Duration) bool {
	select {
	case <-time.After(d):
		return true
	case <-ctx.Done():
		return false
	}
}
