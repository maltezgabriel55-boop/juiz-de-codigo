package cola

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func load(t *testing.T, dir string) []Program {
	t.Helper()
	files, err := filepath.Glob(filepath.Join("testdata", dir, "*"))
	if err != nil || len(files) == 0 {
		t.Fatal(files, err)
	}
	var programs []Program
	for _, f := range files {
		code, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		programs = append(programs, Program{filepath.Base(f), filepath.Ext(f), string(code)})
	}
	return programs
}

// Cópias precisam passar com folga dos 60% do padrão, e soluções próprias
// precisam ficar bem longe dele.
func TestCopiesAndOriginals(t *testing.T) {
	for _, dir := range []string{"python", "c"} {
		pairs, skipped := Compare(load(t, dir), 1)
		if len(skipped) > 0 {
			t.Fatal("deixou de comparar", skipped)
		}
		copies := 0
		for _, p := range pairs {
			own := strings.HasPrefix(p.A, "independente") || strings.HasPrefix(p.B, "independente")
			if own && p.Percent > 30 {
				t.Errorf("acusou solução própria: %+v", p)
			}
			if !own {
				copies++
				if p.Percent < 75 {
					t.Errorf("cópia passou: %+v", p)
				}
			}
		}
		if want := map[string]int{"python": 3, "c": 1}[dir]; copies != want {
			t.Errorf("%s: %d cópias, esperava %d", dir, copies, want)
		}
	}
}

func TestSmallProgramsAreSkipped(t *testing.T) {
	code := "a, b = map(int, input().split())\nprint(a + b)\n"
	pairs, skipped := Compare([]Program{{"b.py", ".py", code}, {"a.py", ".py", code}}, 1)
	if len(pairs) != 0 || !slices.Equal(skipped, []string{"a.py", "b.py"}) {
		t.Fatal(pairs, skipped)
	}
}

// Seis pessoas usam o mesmo código inicial, sem copiar mais nada.
func TestSharedStarterDoesNotCount(t *testing.T) {
	starter := "def ler():\n    n = int(input())\n    return [int(x) for x in input().split()][:n]\n\n" +
		"def mostrar(x):\n    for i, v in enumerate(x):\n        print(i, v, sep=':', end='\\n')\n\n"
	var programs []Program
	for i, own := range []string{
		"print(sum(ler()))", "mostrar(sorted(ler()))", "x = ler()\nwhile x:\n    print(x.pop())",
		"print(max(ler()) - min(ler()))", "print({v: 1 for v in ler()})", "assert ler(), 'vazio'",
	} {
		programs = append(programs, Program{string(rune('a'+i)) + ".py", ".py", starter + own})
	}
	if pairs, skipped := Compare(programs, 60); len(pairs) != 0 || len(skipped) != 0 {
		t.Fatal(pairs, skipped)
	}
}

func TestTokenize(t *testing.T) {
	cases := []struct{ ext, code, want string }{
		{".py", "if x:\n    y = 1.5  # nota\n\nz", "if nome : abre nome = 0 fecha nome"},
		{".py", "\"\"\"doc\nlonga\"\"\"\nx = 'a\\'b'", "nome = texto"},
		{".py", "f(a,\n   b)\nc", "nome ( nome , nome ) nome"},
		{".c", "#include <x.h>\nunsigned long n = 0x1F; // a\n/* b\n*/ char c = '\"';", "tipo nome = 0 ; tipo nome = texto ;"},
	}
	for _, c := range cases {
		var got []string
		for _, tok := range tokenize(c.code, syntaxes[c.ext]) {
			got = append(got, tok.kind)
		}
		if strings.Join(got, " ") != c.want {
			t.Errorf("%q\n veio     %s\n esperava %s", c.code, strings.Join(got, " "), c.want)
		}
	}
}

// Arquivo quebrado ou estranho não pode derrubar nem prender o detector.
func FuzzTokenize(f *testing.F) {
	for _, s := range []string{"'", "\"\"\"", "/*", "x = '\\", "((", "\t\n }", "#include", "é\x00\xff"} {
		f.Add(s)
	}
	f.Fuzz(func(t *testing.T, code string) {
		lines := strings.Count(code, "\n") + 1
		for ext, s := range syntaxes {
			for _, tok := range tokenize(code, s) {
				if tok.line < 1 || tok.line > lines {
					t.Fatalf("%s: linha %d de %d", ext, tok.line, lines)
				}
			}
		}
	})
}
