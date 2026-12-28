package main

import (
	"strings"
	"testing"
)

// The strict pass and the recovery pass report one missing literal each; the command names it once.
func TestParseNamesEachMistakeOnce(t *testing.T) {
	g := writeFile(t, "g.sxir", `@start
rule main = ws stmt* $$
rule stmt = "let" ws name:[a-z]+ ws "=" ws value:[0-9]+ ws ";" #missing ws
rule ws = [ \n]*
`)
	for _, c := range []struct {
		input string
		want  []string // the positions of the errors
	}{
		{"let a = 1\nlet b = 2;\n", []string{"2:1:"}},
		{"let a = 1\nlet b = 2\n", []string{"2:1:", "3:1:"}},
	} {
		for _, args := range [][]string{nil, {"-recognize"}} {
			_, err := runCLI(t, "", append([]string{"parse", "-g", g, "-i", c.input, "-missing-tokens", "4"}, args...)...)
			if err == nil {
				t.Fatalf("%q %v: no error", c.input, args)
			}
			lines := strings.Split(err.Error(), "\n")
			ok := len(lines) == len(c.want)
			for i := 0; ok && i < len(lines); i++ {
				ok = strings.HasPrefix(lines[i], c.want[i])
			}
			if !ok {
				t.Errorf("%q %v: errors %q, want one at each of %v", c.input, args, lines, c.want)
			}
		}
	}
}
