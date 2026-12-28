package main

import (
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"github.com/maltezgabriel55-boop/juiz-de-codigo/internal/cola"
)

// findCheating compara todos os programas de uma pasta, de preferência um
// arquivo por pessoa e todos do mesmo problema.
func findCheating(out io.Writer, dir string, minPercent int) error {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return err
	}
	var programs []cola.Program
	for _, e := range entries {
		ext := strings.ToLower(filepath.Ext(e.Name()))
		if !e.Type().IsRegular() || !cola.Supported(ext) {
			continue
		}
		code, err := os.ReadFile(filepath.Join(dir, e.Name()))
		if err != nil {
			return err
		}
		programs = append(programs, cola.Program{Name: e.Name(), Ext: ext, Code: string(code)})
	}
	if len(programs) < 2 {
		return fmt.Errorf("%s precisa ter pelo menos dois programas .py ou .c", dir)
	}

	pairs, skipped := cola.Compare(programs, minPercent)
	for _, p := range pairs {
		fmt.Fprintf(out, "%3d%%  %s (linhas %d a %d)  e  %s (linhas %d a %d)\n",
			p.Percent, p.A, p.LinesA[0], p.LinesA[1], p.B, p.LinesB[0], p.LinesB[1])
	}
	if len(pairs) == 0 {
		fmt.Fprintf(out, "Nenhum par com %d%% ou mais em comum.\n", minPercent)
	} else {
		fmt.Fprintln(out, "\nIsto é um indício, não uma prova. Leia os dois programas antes de concluir.")
	}
	if len(skipped) > 0 {
		fmt.Fprintf(out, "Pequenos demais para comparar: %s\n", strings.Join(skipped, ", "))
	}
	return nil
}
