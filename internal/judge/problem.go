package judge

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// Problem é um exercício. Os testes ficam fora do JSON para nunca saírem na API.
type Problem struct {
	ID        string `json:"id"`
	Title     string `json:"titulo"`
	Statement string `json:"enunciado"`
	Input     string `json:"exemplo_entrada"`
	Output    string `json:"exemplo_saida"`
	TimeMS    int    `json:"tempo_ms"`
	MemoryMB  int64  `json:"memoria_mb"`

	tests []test
}

type test struct{ in, want []byte }

func (p Problem) timeLimit() time.Duration { return time.Duration(p.TimeMS) * time.Millisecond }

// LoadProblems lê uma pasta por problema: problema.json e testes/N.in com N.out.
func LoadProblems(dir string) (map[string]Problem, error) {
	files, err := filepath.Glob(filepath.Join(dir, "*", "problema.json"))
	if err != nil {
		return nil, err
	}
	if len(files) == 0 {
		return nil, fmt.Errorf("nenhum problema em %q", dir)
	}
	problems := map[string]Problem{}
	for _, file := range files {
		p, err := loadProblem(filepath.Dir(file))
		if err != nil {
			return nil, fmt.Errorf("%s: %w", file, err)
		}
		problems[p.ID] = p
	}
	return problems, nil
}

func loadProblem(dir string) (Problem, error) {
	var p Problem
	data, err := os.ReadFile(filepath.Join(dir, "problema.json"))
	if err != nil {
		return p, err
	}
	if err := json.Unmarshal(data, &p); err != nil {
		return p, err
	}
	p.ID = filepath.Base(dir)
	if p.TimeMS <= 0 || p.TimeMS > 30_000 || p.MemoryMB <= 0 {
		return p, fmt.Errorf("o tempo precisa ficar entre 1 e 30000 ms, e a memória ser maior que zero")
	}
	inputs, err := filepath.Glob(filepath.Join(dir, "testes", "*.in"))
	if err != nil {
		return p, err
	}
	if len(inputs) == 0 {
		return p, fmt.Errorf("sem testes")
	}
	for _, input := range inputs {
		in, err := os.ReadFile(input)
		if err != nil {
			return p, err
		}
		want, err := os.ReadFile(strings.TrimSuffix(input, ".in") + ".out")
		if err != nil {
			return p, err
		}
		p.tests = append(p.tests, test{in, want})
	}
	return p, nil
}
