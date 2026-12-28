package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"time"

	"github.com/maltezgabriel55-boop/juiz-de-codigo/internal/judge"
	"github.com/maltezgabriel55-boop/juiz-de-codigo/internal/queue"
)

// Metade dos envios em cada linguagem. Todos estão certos, para rodarem todos os testes.
var loadCases = []map[string]string{
	{"problema": "soma", "linguagem": "python", "codigo": "print(sum(map(int, input().split())))"},
	{"problema": "soma", "linguagem": "c", "codigo": "#include <stdio.h>\nint main(void) { long a, b; scanf(\"%ld %ld\", &a, &b); printf(\"%ld\", a + b); }"},
}

// load enche a fila de uma vez e mede quanto o sistema leva para esvaziar.
func load(ctx context.Context, api string, total int) error {
	if total < 1 {
		return errors.New("-envios precisa ser pelo menos 1")
	}
	start := time.Now()
	ids := make([]string, total)
	for i := range ids {
		var s queue.Status
		if err := request(ctx, "POST", api+"/api/envios", loadCases[i%len(loadCases)], &s); err != nil {
			return err
		}
		ids[i] = s.ID
	}
	for _, id := range ids {
		var s queue.Status
		for s.State != queue.Done {
			if err := request(ctx, "GET", api+"/api/envios/"+id, nil, &s); err != nil {
				return err
			}
			if s.State != queue.Done {
				time.Sleep(50 * time.Millisecond)
			}
		}
		var report judge.Report
		if err := json.Unmarshal(s.Result, &report); err != nil {
			return err
		}
		if report.Verdict != judge.Accepted {
			return fmt.Errorf("o envio %s deveria ser aceito, e deu %s", id, report.Verdict)
		}
	}
	took := time.Since(start)
	fmt.Printf("%d envios em %.1f s: %.0f por minuto\n", total, took.Seconds(), float64(total)/took.Minutes())
	return nil
}

func request(ctx context.Context, method, url string, in, out any) error {
	data, err := json.Marshal(in)
	if err != nil {
		return err
	}
	req, err := http.NewRequestWithContext(ctx, method, url, bytes.NewReader(data))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		return err
	}
	defer res.Body.Close()
	if res.StatusCode >= 300 {
		return fmt.Errorf("%s %s: %s", method, url, res.Status)
	}
	return json.NewDecoder(res.Body).Decode(out)
}
