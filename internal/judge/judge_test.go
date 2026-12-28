package judge

import (
	"cmp"
	"context"
	"errors"
	"os"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/maltezgabriel55-boop/juiz-de-codigo/internal/sandbox"
)

const (
	sumPython  = "a, b = map(int, input().split())\nprint(a + b)"
	sumC       = "#include <stdio.h>\nint main(void){long a,b;scanf(\"%ld %ld\",&a,&b);printf(\"%ld\\n\",a+b);}"
	fastPython = "input()\nbest = cur = None\nfor x in map(int, input().split()):\n    cur = x if cur is None else max(x, cur + x)\n    best = cur if best is None else max(best, cur)\nprint(best)"
	slowPython = "input()\nv = list(map(int, input().split()))\nbest = v[0]\nfor i in range(len(v)):\n    s = 0\n    for x in v[i:]:\n        s += x\n        best = max(best, s)\nprint(best)"
)

// Acerta o exemplo, que é público, e nos outros testes procura o gabarito. Se
// achar, quebra, e o veredito fica diferente do esperado.
const findAnswer = `
import os
if input() == "2 3":
    print(5)
else:
    for folder, _, files in os.walk("/"):
        for f in files:
            if f.endswith(".out") or f == "problema.json":
                raise SystemExit("achou " + folder + "/" + f)
`

// Deixa um arquivo no primeiro teste e só funciona se ainda achar ele no segundo.
const rememberTest = `
if input() == "2 3":
    open("/tmp/nota", "w").write("x")
    print(5)
else:
    open("/tmp/nota")
`

var macroBomb = func() string {
	code := "#define A0 x+x+x+x+x+x+x+x\n"
	for i := range 9 {
		n, m := strconv.Itoa(i+1), "A"+strconv.Itoa(i)
		code += "#define A" + n + " " + strings.Repeat(m+"+", 7) + m + "\n"
	}
	return code + "int main(void) { int x = 1; return A9; }"
}()

func TestVerdicts(t *testing.T) {
	byID, err := LoadProblems("../../problemas")
	if err != nil {
		t.Fatal(err)
	}
	// Folga para os testes rodarem juntos em máquina ocupada. O limite de tempo
	// é testado com o problema maior-trecho.
	for _, id := range []string{"soma", "palindromo"} {
		p := byID[id]
		p.TimeMS = 20_000
		byID[id] = p
	}
	j := New(sandbox.New("/var/run/docker.sock", cmp.Or(os.Getenv("JUIZ_RUNTIME"), sandbox.GVisor)))
	cases := []struct {
		name, problem, lang, code string
		want                      Verdict
		test                      int
	}{
		{"python certo", "soma", "python", sumPython, Accepted, 0},
		{"c certo", "soma", "c", sumC, Accepted, 0},
		{"palindromo certo", "palindromo", "python", "s = input()\nprint('sim' if s == s[::-1] else 'nao')", Accepted, 0},
		{"trecho rápido", "maior-trecho", "python", fastPython, Accepted, 0},
		{"trecho lento", "maior-trecho", "python", slowPython, TimeLimit, 4},
		{"errado no segundo", "soma", "python", "print(5)", WrongAnswer, 2},
		{"exceção", "soma", "python", "1 / 0", RuntimeError, 1},
		{"sintaxe em python", "soma", "python", "print(", RuntimeError, 1},
		{"ponteiro nulo", "soma", "c", "int main(void){volatile int *p = 0; return *p;}", RuntimeError, 1},
		{"abort", "soma", "c", "#include <stdlib.h>\nint main(void){abort();}", RuntimeError, 1},
		{"memória", "soma", "c", "#include <stdlib.h>\n#include <string.h>\nint main(void){for(;;){volatile char *p=malloc(1<<20);memset((void*)p,1,1<<20);}}", MemoryLimit, 1},
		{"não compila", "soma", "c", "int main(void) { return x; }", CompileError, 0},
		{"executável gigante", "soma", "c", "char a[1 << 28] = {1};\nint main(void) { return a[0]; }", CompileError, 0},
		// Trapaças: a resposta certa não pode estar ao alcance de quem envia.
		{"procurar o gabarito", "soma", "python", findAnswer, WrongAnswer, 2},
		{"lembrar do teste anterior", "soma", "python", rememberTest, RuntimeError, 2},
		{"sair com o código de falta de memória", "soma", "python", "import os; os._exit(137)", MemoryLimit, 1},
		{"macro que explode", "soma", "c", macroBomb, CompileError, 0},
		{"incluir a si mesmo", "soma", "c", "#include \"main.c\"\nint main(void) {}", CompileError, 0},
		{"compilação sem fim", "soma", "c", "#include \"/dev/zero\"\nint main(void) {}", CompileError, 0},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
			defer cancel()
			got, err := j.Evaluate(ctx, byID[c.problem], c.lang, c.code)
			if err != nil {
				t.Fatal(err)
			}
			if got.Verdict != c.want || got.Test != c.test {
				t.Fatalf("veio %+v, esperava %s no teste %d", got, c.want, c.test)
			}
			if c.want == CompileError && got.Message == "" {
				t.Fatal("faltou explicar o erro de compilação")
			}
		})
	}
	t.Run("linguagem desconhecida", func(t *testing.T) {
		if _, err := j.Evaluate(context.Background(), byID["soma"], "cobol", "x"); !errors.Is(err, ErrLanguage) {
			t.Fatal(err)
		}
	})
}

func TestWarmup(t *testing.T) {
	j := New(sandbox.New("/var/run/docker.sock", cmp.Or(os.Getenv("JUIZ_RUNTIME"), sandbox.GVisor)))
	if err := j.Warmup(context.Background()); err != nil {
		t.Fatal(err)
	}
}

func TestSameOutput(t *testing.T) {
	cases := []struct {
		got, want string
		same      bool
	}{
		{"5", "5\n", true},
		{"5  \r\n\n", "5\n", true},
		{"1 2", "12", false},
		{" 5", "5", false},
		{"", "5", false},
		{strings.Repeat("a\n", 3), "a\na\n", false},
	}
	for _, c := range cases {
		if sameOutput([]byte(c.got), []byte(c.want)) != c.same {
			t.Errorf("%q e %q: esperava %v", c.got, c.want, c.same)
		}
	}
}
