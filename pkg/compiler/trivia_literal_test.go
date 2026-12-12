package compiler_test

import (
	"bytes"
	"strings"
	"testing"

	"syntaxir.dev/sxir/pkg/compiler"
	"syntaxir.dev/sxir/pkg/grammar"
)

// A rule whose body repeats a literal of one character, case-insensitive or not, is a scan rule, so
// the alternatives that begin with a call of it get a guard through leading trivia, as with the
// class of the characters the literal matches in its place.
func TestOneCharLiteralScanRuleGuardsTrivia(t *testing.T) {
	for _, ws := range []string{`"a"i*`, `("a" #ignorecase)*`, `" "*`, `[aA]*`} {
		g := grammar.FromString("trivia.sxir", "package t\n@start\nrule main string = (ws \"!\" / ws \"?\" / \"x\")* $$ => \"ok\"\nrule ws = "+ws+"\n")
		var out bytes.Buffer
		if _, err := compiler.Compile(g, compiler.WithDebug(compiler.Debug{PrintAfter: []string{"trivia-guards"}, Output: &out})); err != nil {
			t.Fatalf("%s: %v", ws, err)
		}
		if n := strings.Count(out.String(), " trivia("); n != 2 {
			t.Errorf("ws = %s: %d guards through trivia, want 2:\n%s", ws, n, out.String())
		}
	}
}
