package checked

import (
	"testing"

	"syntaxir.dev/sxir/internal/frontend/parser"
)

// TestStrictProgramOnlyWithItsOwnCycles checks that the strict passes run the program of the
// grammar where the skips of the recoveries make left calls but close no left-recursion cycle, so
// that the grammar is compiled once, and a program of their own where a skip closes one: there s
// calls itself in its skip and becomes a leader beside a.
func TestStrictProgramOnlyWithItsOwnCycles(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		name, src string
		same      bool
	}{
		{"a left call in a skip", `@start
rule main = stmt* $$
rule stmt = ("let " "x" ";") #recover(skip="let "? expr ";")
rule expr = expr "+" "x" / "x"`, true},
		{"a cycle through a skip", `rule a = s "x" / a "w" / "a"
@start
rule s = "(" #recover(skip=s "z") / a`, false},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			g, err := parser.Parse(c.src)
			if err != nil {
				t.Fatal(err)
			}
			s, err := Compile(g, Options{}, nil)
			if err != nil {
				t.Fatal(err)
			}
			strict, err := s.Strict()
			if err != nil {
				t.Fatal(err)
			}
			if same := strict == s; same != c.same { // state.Source holds the *Source itself
				t.Errorf("the strict passes run the program of the grammar: %t, want %t (strict flags %v)", same, c.same, s.prog.StrictFlags)
			}
		})
	}
}
