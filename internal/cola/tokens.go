package cola

import (
	"strings"
	"unicode"
)

// token é um pedaço do código já sem o que é fácil de trocar para disfarçar:
// todo nome vira "nome", todo número vira "0" e todo texto vira "texto".
type token struct {
	kind string
	line int
}

type syntax struct {
	keywords map[string]string // palavra → como ela conta; o resto é nome
	python   bool
}

func words(list string) map[string]string {
	m := map[string]string{}
	for _, w := range strings.Fields(list) {
		m[w] = w
	}
	return m
}

var syntaxes = map[string]syntax{
	".py": {python: true, keywords: words(`False None True and as assert break class continue def del elif else
		except finally for from global if import in is lambda nonlocal not or pass raise return try while with yield`)},
	".c": {keywords: func() map[string]string {
		m := words(`break case continue default do else enum for goto if return sizeof struct switch typedef union while`)
		// Trocar int por long não muda o programa.
		for t := range words(`char const double extern float inline int long register short signed static unsigned void volatile`) {
			m[t] = "tipo"
		}
		return m
	}()},
}

func tokenize(code string, s syntax) []token {
	src := []rune(strings.ReplaceAll(code, "\r\n", "\n"))
	var (
		out       []token
		line      = 1
		depth     int        // parênteses abertos: dentro deles a quebra de linha não conta
		indents   = []int{0} // recuos abertos, só em Python
		lineStart = true
	)
	at := func(i int) rune {
		if i < len(src) {
			return src[i]
		}
		return 0
	}
	add := func(kind string) {
		if kind == "tipo" && len(out) > 0 && out[len(out)-1].kind == "tipo" {
			return // "unsigned long int" conta como um tipo só
		}
		out = append(out, token{kind, line})
	}

	for i := 0; i < len(src); {
		c := src[i]
		if lineStart {
			lineStart = false
			if s.python && depth == 0 {
				width, j := 0, i
				for ; at(j) == ' ' || at(j) == '\t'; j++ {
					width++
				}
				if next := at(j); next != '\n' && next != '#' && next != 0 {
					if width > indents[len(indents)-1] {
						indents = append(indents, width)
						add("abre")
					}
					for width < indents[len(indents)-1] {
						indents = indents[:len(indents)-1]
						add("fecha")
					}
				}
				i = j
				continue
			}
		}
		switch {
		case c == '\n':
			line++
			i++
			lineStart = true
		case unicode.IsSpace(c):
			i++
		case s.python && c == '#', !s.python && c == '/' && at(i+1) == '/':
			for i < len(src) && src[i] != '\n' {
				i++
			}
		case !s.python && c == '#' && strings.HasPrefix(string(src[i:min(i+8, len(src))]), "#include"):
			for i < len(src) && src[i] != '\n' {
				i++
			}
		case !s.python && c == '/' && at(i+1) == '*':
			for i += 2; i < len(src) && !(src[i] == '*' && at(i+1) == '/'); i++ {
				if src[i] == '\n' {
					line++
				}
			}
			i += 2
		case c == '"' || c == '\'':
			start := line
			i, line = skipString(src, i, line, s.python)
			// Um texto sozinho na linha é comentário disfarçado, e não conta.
			if !s.python || !aloneInLine(src, i, out, start) {
				out = append(out, token{"texto", start})
			}
		case unicode.IsDigit(c):
			for i < len(src) && (unicode.IsLetter(src[i]) || unicode.IsDigit(src[i]) || src[i] == '.' || src[i] == '_') {
				i++
			}
			add("0")
		case unicode.IsLetter(c) || c == '_':
			start := i
			for i < len(src) && (unicode.IsLetter(src[i]) || unicode.IsDigit(src[i]) || src[i] == '_') {
				i++
			}
			word := string(src[start:i])
			if kind, ok := s.keywords[word]; ok {
				add(kind)
			} else {
				add("nome")
			}
		default:
			switch c {
			case '(', '[':
				depth++
			case ')', ']':
				depth = max(0, depth-1)
			}
			if s.python && (c == '{' || c == '}') {
				depth = max(0, depth+map[rune]int{'{': 1, '}': -1}[c])
			}
			if !(s.python && c == ';') {
				add(string(c))
			}
			i++
		}
	}
	return out
}

// skipString devolve a posição e a linha logo depois do texto que começa em i.
func skipString(src []rune, i, line int, python bool) (int, int) {
	quote := src[i]
	triple := python && i+2 < len(src) && src[i+1] == quote && src[i+2] == quote
	if triple {
		i += 3
	} else {
		i++
	}
	for i < len(src) {
		switch {
		case src[i] == '\\':
			if i+1 < len(src) && src[i+1] == '\n' {
				line++
			}
			i += 2
			continue
		case src[i] == '\n':
			if !triple {
				return i, line // texto sem fim: o programa nem compila
			}
			line++
		case src[i] == quote && !triple:
			return i + 1, line
		case src[i] == quote && i+2 < len(src) && src[i+1] == quote && src[i+2] == quote:
			return i + 3, line
		}
		i++
	}
	return len(src), line
}

func aloneInLine(src []rune, end int, before []token, line int) bool {
	if len(before) > 0 {
		last := before[len(before)-1]
		if last.line == line && last.kind != "abre" && last.kind != "fecha" {
			return false
		}
	}
	for ; end < len(src) && src[end] != '\n'; end++ {
		if src[end] == '#' {
			break
		}
		if !unicode.IsSpace(src[end]) {
			return false
		}
	}
	return true
}
