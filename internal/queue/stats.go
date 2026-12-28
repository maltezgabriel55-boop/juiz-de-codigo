package queue

import (
	"context"
	_ "embed"
	"encoding/json"
)

//go:embed stats.sql
var statsSQL string

// StatsMinutes é o período que as medidas cobrem.
const StatsMinutes = 15

// Stats resume os últimos StatsMinutes minutos, já em JSON. Tudo sai de uma
// consulta só, para os números serem do mesmo instante.
func (q *Queue) Stats(ctx context.Context) (json.RawMessage, error) {
	var stats json.RawMessage
	err := q.db.QueryRow(ctx, statsSQL, StatsMinutes).Scan(&stats)
	return stats, err
}
