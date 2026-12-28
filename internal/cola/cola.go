// Package cola aponta programas parecidos demais, mesmo com nomes trocados.
//
// Usa o winnowing, a técnica do MOSS, de Stanford: cada sequência de k pedaços
// do código vira um número, e de cada janela de w números fica só o menor. Os
// que sobram são a impressão digital do programa. Qualquer trecho igual com
// pelo menos w+k-1 pedaços deixa ao menos um número em comum.
package cola

import (
	"cmp"
	"hash/fnv"
	"slices"
)

const (
	gram   = 7 // k: trechos menores que isso são comuns demais para indicar algo
	window = 4 // w

	// MinTokens é o tamanho mínimo para comparar. Programas menores saem iguais
	// sem ninguém copiar.
	MinTokens = 40
	// commonFrom é a partir de quantos programas o que é comum à maioria deixa
	// de contar: costuma ser o código inicial ou o jeito óbvio de ler a entrada.
	commonFrom = 6
	// minPrints evita acusar pelo acaso: com um número só de cada lado, uma
	// coincidência já daria 100%.
	minPrints = 5
)

// Program é um arquivo a comparar.
type Program struct {
	Name string
	Ext  string // .py ou .c
	Code string
}

// Pair é um par de programas parecidos.
type Pair struct {
	A, B       string
	Percent    int    // quanto do menor aparece no maior
	LinesA     [2]int // primeira e última linha em comum
	LinesB     [2]int
	fingerSize int
}

// Supported diz se a extensão pode ser comparada.
func Supported(ext string) bool {
	_, ok := syntaxes[ext]
	return ok
}

type prints map[uint64][2]int // número → linhas do trecho (a primeira vez que aparece)

func fingerprint(tokens []token) prints {
	result := prints{}
	var hashes []uint64
	for i := 0; i+gram <= len(tokens); i++ {
		h := fnv.New64a()
		for _, t := range tokens[i : i+gram] {
			h.Write([]byte(t.kind))
			h.Write([]byte{0})
		}
		hashes = append(hashes, h.Sum64())
	}
	for i := 0; i+window <= len(hashes); i++ {
		best := i
		for j := i + 1; j < i+window; j++ {
			if hashes[j] <= hashes[best] {
				best = j
			}
		}
		if _, seen := result[hashes[best]]; !seen {
			result[hashes[best]] = [2]int{tokens[best].line, tokens[best+gram-1].line}
		}
	}
	return result
}

// Compare devolve os pares com pelo menos minPercent em comum, do mais parecido
// para o menos, e os nomes dos programas pequenos demais para comparar.
func Compare(programs []Program, minPercent int) (pairs []Pair, skipped []string) {
	byExt := map[string][]Program{}
	for _, p := range programs {
		byExt[p.Ext] = append(byExt[p.Ext], p)
	}
	for ext, group := range byExt {
		var names []string
		var all []prints
		for _, p := range group {
			tokens := tokenize(p.Code, syntaxes[ext])
			if len(tokens) < MinTokens {
				skipped = append(skipped, p.Name)
				continue
			}
			names = append(names, p.Name)
			all = append(all, fingerprint(tokens))
		}
		dropCommon(all)
		for i := range all {
			for j := i + 1; j < len(all); j++ {
				if pair, ok := compare(all[i], all[j]); ok && pair.Percent >= minPercent {
					pair.A, pair.B = names[i], names[j]
					pairs = append(pairs, pair)
				}
			}
		}
	}
	slices.Sort(skipped)
	slices.SortFunc(pairs, func(x, y Pair) int {
		return cmp.Or(cmp.Compare(y.Percent, x.Percent), cmp.Compare(y.fingerSize, x.fingerSize),
			cmp.Compare(x.A, y.A), cmp.Compare(x.B, y.B))
	})
	return pairs, skipped
}

func dropCommon(all []prints) {
	if len(all) < commonFrom {
		return
	}
	count := map[uint64]int{}
	for _, p := range all {
		for h := range p {
			count[h]++
		}
	}
	for _, p := range all {
		for h := range p {
			if count[h]*2 > len(all) {
				delete(p, h)
			}
		}
	}
}

func compare(a, b prints) (Pair, bool) {
	smaller := min(len(a), len(b))
	var pair Pair
	if smaller < minPrints {
		return pair, false
	}
	for h, la := range a {
		lb, ok := b[h]
		if !ok {
			continue
		}
		pair.LinesA = join(pair.LinesA, la)
		pair.LinesB = join(pair.LinesB, lb)
		pair.fingerSize++
	}
	if pair.fingerSize == 0 {
		return pair, false
	}
	pair.Percent = 100 * pair.fingerSize / smaller
	return pair, true
}

func join(a, b [2]int) [2]int {
	if a == [2]int{} {
		return b
	}
	return [2]int{min(a[0], b[0]), max(a[1], b[1])}
}
