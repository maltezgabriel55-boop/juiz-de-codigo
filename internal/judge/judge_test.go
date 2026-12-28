package judge

import (
	"context"
	"errors"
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

func TestVerdicts(t *testing.T) {
	problems, err := LoadProblems("../../problemas")
	if err != nil {
		t.Fatal(err)
	}
	byID := map[string]Problem{}
	for _, p := range problems {
		byID[p.ID] = p
	}
	j := New(sandbox.New("/var/run/docker.sock"), 2)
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
