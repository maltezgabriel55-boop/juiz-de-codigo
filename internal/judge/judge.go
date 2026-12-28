// Package judge compila um envio, roda os testes do problema e dá o veredito.
package judge

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"time"

	"github.com/maltezgabriel55-boop/juiz-de-codigo/internal/sandbox"
)

type Verdict string

const (
	Accepted     Verdict = "aceito"
	WrongAnswer  Verdict = "resposta_errada"
	TimeLimit    Verdict = "tempo_excedido"
	MemoryLimit  Verdict = "memoria_excedida"
	OutputLimit  Verdict = "saida_excedida"
	RuntimeError Verdict = "erro_de_execucao"
	CompileError Verdict = "erro_de_compilacao"
	JudgeFailure Verdict = "falha_do_juiz" // a culpa não é do envio
)

const (
	maxOutput        = 1 << 20
	maxBinary        = 16 << 20
	maxCompileErrors = 4 << 10
	compileTime      = 10 * time.Second

	leftoverAge = 10 * time.Minute
	dirPrefix   = "juiz-"
)

// Report é o resultado que a pessoa vê.
type Report struct {
	Verdict Verdict `json:"veredito"`
	Test    int     `json:"teste,omitempty"` // primeiro teste que falhou
	Tests   int     `json:"testes"`
	TimeMS  int64   `json:"tempo_ms"` // teste mais demorado
	Message string  `json:"mensagem,omitempty"`

	// Para a medição: quanto do tempo total foi compilar e quanto foi rodar o
	// programa. O que sobra é o custo de criar e apagar contêineres.
	CompileMS int64 `json:"compilacao_ms"`
	RunMS     int64 `json:"execucao_ms"`
}

type language struct {
	image  string
	source string
	// compile escreve o executável no stdout. Assim o contêiner não precisa de
	// nenhuma pasta gravável do servidor. nil quando não há compilação.
	compile []string
	run     []string
	hello   string // programa que escreve "ok", para o aquecimento
}

const binary = "programa"

var languages = map[string]language{
	"python": {
		image:  "python:3.13-slim",
		source: "main.py",
		run:    []string{"python3", "-I", "-B", "/box/main.py"},
		hello:  "print('ok')",
	},
	"c": {
		image:   "gcc:14",
		source:  "main.c",
		compile: []string{"sh", "-c", "gcc -std=c17 -O2 -static -fdiagnostics-color=never -o /tmp/p /box/main.c -lm && cat /tmp/p"},
		run:     []string{"/box/" + binary},
		hello:   "#include <stdio.h>\nint main(void) { puts(\"ok\"); }",
	},
}

// Images lista as imagens do Docker que o juiz usa.
func Images() []string {
	var images []string
	for _, l := range languages {
		images = append(images, l.image)
	}
	return images
}

var ErrLanguage = errors.New("linguagem desconhecida")

// HasLanguage diz se o juiz aceita a linguagem.
func HasLanguage(name string) bool {
	_, ok := languages[name]
	return ok
}

type Judge struct{ sandbox *sandbox.Sandbox }

func New(s *sandbox.Sandbox) *Judge { return &Judge{s} }

// Warmup roda um programa certo em cada linguagem, sem pressa. Com a máquina
// recém-ligada, a primeira execução lê tudo do disco, e um envio certo passaria
// do tempo. Também serve de autoteste: se algo estiver quebrado, dá erro aqui.
func (j *Judge) Warmup(ctx context.Context) error {
	p := Problem{TimeMS: 60_000, MemoryMB: 256, tests: []test{{want: []byte("ok")}}}
	for name, l := range languages {
		report, err := j.Evaluate(ctx, p, name, l.hello)
		if err != nil {
			return fmt.Errorf("aquecendo %s: %w", name, err)
		}
		if report.Verdict != Accepted {
			return fmt.Errorf("aquecendo %s: um programa certo deu %s: %s", name, report.Verdict, report.Message)
		}
	}
	return nil
}

// RemoveLeftovers apaga contêineres e pastas de avaliações interrompidas.
func (j *Judge) RemoveLeftovers(ctx context.Context) error {
	errs := []error{j.sandbox.RemoveLeftovers(ctx, leftoverAge)}
	dirs, err := filepath.Glob(filepath.Join(os.TempDir(), dirPrefix+"*"))
	errs = append(errs, err)
	for _, dir := range dirs {
		info, err := os.Stat(dir)
		if err == nil && info.IsDir() && time.Since(info.ModTime()) > leftoverAge {
			errs = append(errs, os.RemoveAll(dir))
		}
	}
	return errors.Join(errs...)
}

// Evaluate roda os testes em ordem e para no primeiro que falhar.
func (j *Judge) Evaluate(ctx context.Context, p Problem, lang, code string) (Report, error) {
	report := Report{Tests: len(p.tests)}
	l, ok := languages[lang]
	if !ok {
		return report, ErrLanguage
	}

	dir, err := os.MkdirTemp("", dirPrefix)
	if err != nil {
		return report, err
	}
	defer os.RemoveAll(dir)
	// O programa roda como outro usuário e precisa conseguir ler a pasta.
	if err := os.Chmod(dir, 0o755); err != nil {
		return report, err
	}
	if err := os.WriteFile(filepath.Join(dir, l.source), []byte(code), 0o644); err != nil {
		return report, err
	}

	if l.compile != nil {
		message, took, err := j.compile(ctx, l, dir)
		if err != nil {
			return report, err
		}
		report.CompileMS = took.Milliseconds()
		if message != "" {
			report.Verdict, report.Message = CompileError, message
			return report, nil
		}
	}

	for i, t := range p.tests {
		res, err := j.sandbox.Run(ctx, sandbox.Job{
			Image: l.image, Cmd: l.run, Dir: dir, Stdin: t.in,
			Limits: sandbox.Limits{Time: p.timeLimit(), Memory: p.MemoryMB << 20, Output: maxOutput},
		})
		if err != nil {
			return report, fmt.Errorf("teste %d: %w", i+1, err)
		}
		report.RunMS += res.Duration.Milliseconds()
		report.TimeMS = max(report.TimeMS, res.Duration.Milliseconds())
		if v := verdict(res, t.want); v != Accepted {
			report.Verdict, report.Test = v, i+1
			return report, nil
		}
	}
	report.Verdict = Accepted
	return report, nil
}

// compile devolve a mensagem para a pessoa quando o código não compila.
func (j *Judge) compile(ctx context.Context, l language, dir string) (string, time.Duration, error) {
	res, err := j.sandbox.Run(ctx, sandbox.Job{
		Image: l.image, Cmd: l.compile, Dir: dir,
		Limits: sandbox.Limits{Time: compileTime, Memory: 512 << 20, Output: maxBinary},
	})
	if err != nil {
		return "", 0, fmt.Errorf("compilando: %w", err)
	}
	switch {
	case res.Status != sandbox.Exited:
		return "A compilação gastou tempo, memória ou espaço demais.", res.Duration, nil
	case res.ExitCode != 0:
		message := res.Stderr[:min(len(res.Stderr), maxCompileErrors)]
		return "O código não compilou.\n" + string(bytes.ToValidUTF8(message, nil)), res.Duration, nil
	}
	path := filepath.Join(dir, binary)
	if err := os.WriteFile(path, res.Stdout, 0o755); err != nil {
		return "", 0, err
	}
	return "", res.Duration, nil
}

func verdict(res sandbox.Result, want []byte) Verdict {
	switch {
	case res.Status == sandbox.TimeLimit:
		return TimeLimit
	case res.Status == sandbox.MemoryLimit:
		return MemoryLimit
	case res.Status == sandbox.OutputLimit:
		return OutputLimit
	case res.ExitCode != 0:
		return RuntimeError
	case !sameOutput(res.Stdout, want):
		return WrongAnswer
	}
	return Accepted
}

// sameOutput ignora espaços no fim das linhas e linhas vazias no fim do texto.
func sameOutput(got, want []byte) bool {
	return bytes.Equal(normalize(got), normalize(want))
}

func normalize(text []byte) []byte {
	lines := bytes.Split(text, []byte("\n"))
	for i, line := range lines {
		lines[i] = bytes.TrimRight(line, " \t\r")
	}
	return bytes.TrimRight(bytes.Join(lines, []byte("\n")), "\n")
}
