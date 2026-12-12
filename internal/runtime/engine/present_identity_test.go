package engine

import (
	"fmt"
	"strings"
	"testing"

	checkpkg "syntaxir.dev/sxir/internal/frontend/check"
	"syntaxir.dev/sxir/internal/testing/codegentest"
	sxirinput "syntaxir.dev/sxir/pkg/runtime/input"
)

// TestPresentSetHoldsGrowthIdentities pins the present set of "Evaluations of Rules" in
// spec/runtime/parsing.md on the cases of codegentest.PresentIdentityCases, which the generated Go
// and TypeScript parsers compare with the engine: a memo entry answers a call in a context of growths
// only if it records the identity of every growth of that context, the binding level included. The
// first grammar of each triple parses every input as the third, which stores nothing in a lookahead,
// on every backend, in both units, with and without memoization.
func TestPresentSetHoldsGrowthIdentities(t *testing.T) {
	t.Parallel()
	cases := codegentest.PresentIdentityCases()
	check(t, cases[0].Src, ok("!?", `((lhs:""@e op:((lhs:""@e op:("!")@t)@e "?")@y)@e)@main`))
	for i := 0; i < len(cases); i += 3 {
		want := presentOutcomes(t, cases[i+2], checkpkg.Options{DisableMemo: true}, Closure, sxirinput.CodePoints)
		for _, c := range cases[i : i+3] {
			for _, o := range []checkpkg.Options{{}, {DisableMemo: true}} {
				for _, b := range []Backend{Closure, Bytecode, BytecodeIterative} {
					for _, u := range []sxirinput.PositionUnit{sxirinput.CodePoints, sxirinput.Bytes} {
						got := presentOutcomes(t, c, o, b, u)
						for k, in := range c.Inputs {
							if got[k] != want[k] {
								t.Errorf("%s (memo %v, %v, unit %v): input %q gives %s; %s gives %s", c.Name, !o.DisableMemo, b, u, in, got[k], cases[i+2].Name, want[k])
							}
						}
					}
				}
			}
		}
	}
}

// TestPresentSetOfCarriedEntries checks, on the cases of codegentest.PresentIdentityCases, that the
// entries that a Document carries across an edit keep the identities of the growths they record: a
// parse after an edit that adds the first or the last character of each input gives the result of a
// parse from scratch of the text, and the outcome of the grammar without lookaheads.
func TestPresentSetOfCarriedEntries(t *testing.T) {
	t.Parallel()
	cases := codegentest.PresentIdentityCases()
	for i := 0; i < len(cases); i += 3 {
		want := presentOutcomes(t, cases[i+2], checkpkg.Options{DisableMemo: true}, Closure, sxirinput.CodePoints)
		for _, c := range cases[i : i+2] {
			prog := mustCompile(t, c.Src)
			for _, b := range []Backend{Closure, Bytecode} {
				o := ParseOptions{Expectations: true, Backend: b}
				for k, in := range c.Inputs {
					if in == "" {
						continue
					}
					for _, e := range []struct {
						before      string
						start, end  int
						text, where string
					}{
						{in[1:], 0, 0, in[:1], "a prefix"},
						{in[:len(in)-1], len(in) - 1, len(in) - 1, in[len(in)-1:], "a suffix"},
					} {
						d, err := prog.NewDocumentWith("main", e.before, o)
						if err != nil {
							t.Fatal(err)
						}
						_, _ = d.Parse()
						if err := d.Edit(e.start, e.end, e.text); err != nil {
							t.Fatal(err)
						}
						n, err := d.Parse()
						fresh, ferr := prog.ParseWith("main", in, o)
						if got, w := codegentest.ResultJSON(n, err), codegentest.ResultJSON(fresh, ferr); got != w {
							t.Errorf("%s (%v): %q after %s edit gives %s; a parse from scratch gives %s", c.Name, b, in, e.where, got, w)
						}
						if got := presentOutcome(n, err); got != want[k] {
							t.Errorf("%s (%v): %q after %s edit gives %s; %s gives %s", c.Name, b, in, e.where, got, cases[i+2].Name, want[k])
						}
					}
				}
			}
		}
	}
}

// presentOutcomes returns the outcome of parsing each input of c (presentOutcome) with the grammar
// compiled with o, on the backend b in the unit u.
func presentOutcomes(t *testing.T, c codegentest.Case, o checkpkg.Options, b Backend, u sxirinput.PositionUnit) []string {
	t.Helper()
	prog := mustCompile(t, c.Src, o)
	out := make([]string, len(c.Inputs))
	for k, in := range c.Inputs {
		out[k] = presentOutcome(prog.ParseWith("main", in, ParseOptions{Expectations: true, Backend: b, Unit: u}))
	}
	return out
}

// presentOutcome is the value of a parse, or the position of its syntax error: the grammars of a
// triple of codegentest.PresentIdentityCases expect different tokens where they fail. The inputs are
// ASCII, so both units give the same positions.
func presentOutcome(n fmt.Stringer, err error) string {
	if err != nil {
		pos, _, _ := strings.Cut(err.Error(), " syntax error")
		return "error at " + pos
	}
	return n.String()
}

// presentLevelsOps is an Operators Rule whose operand r0 calls e at the level l1 as its left call, so
// that e grows at the levels 0, l0 and l1 at one position, and whose skip lets an edit remove a space
// between two operands.
const presentLevelsOps = `rule r0 = r0 / (level(e, l1))?
rule e = #operators {
    skip " "*
    operand r0
    operand "("
    level l0 {
        infix none _ e
    }
    level l1 {
        infix left "*"
    }
}
`

// TestPresentSetLevelsOfOneLeader pins, from scratch, the present set of a call made while one
// leader grows at three binding levels at a position: the start rule calls e at l0 and then at l1,
// and on "a(" both alternatives fail at the third column, on every backend and without
// memoization. A memo that recorded only the leader would answer a call in the growth of e at l1
// from an entry stored in the growth at l0. Each input gives, on every backend, the result of the
// reference that neither memoizes nor reuses results in contexts.
func TestPresentSetLevelsOfOneLeader(t *testing.T) {
	t.Parallel()
	src := `rule main = "a" (level(e, l0) "!" / level(e, l1)) $$
` + presentLevelsOps
	check(t, src,
		fails("a(", `1:3: syntax error: expected "!", "(", "*"`),
	)
	prog := mustCompile(t, src)
	ref := mustCompile(t, src, checkpkg.Options{DisableMemo: true})
	for _, b := range []Backend{Closure, Bytecode, BytecodeIterative} {
		for _, in := range []string{"a(", "ac", "a", "a(!"} {
			n, err := prog.ParseWith("main", in, ParseOptions{Expectations: true, Backend: b})
			rn, rerr := ref.ParseWith("main", in, ParseOptions{Expectations: true, Backend: b, ContextMemoOff: true})
			if got, want := codegentest.ResultJSON(n, err), codegentest.ResultJSON(rn, rerr); got != want {
				t.Errorf("%v: %q gives %s; the reference gives %s", b, in, got, want)
			}
		}
	}
}

// TestPresentSetLevelsAfterAnEdit checks that a Document that parsed "a c", whose skip consumed the
// space, gives after the space is deleted the result of a parse from scratch of "ac", which fails
// at the second column: the entries that the edit keeps record the binding levels of the growths of
// e that they were stored in.
func TestPresentSetLevelsAfterAnEdit(t *testing.T) {
	t.Parallel()
	prog := mustCompile(t, `rule main = "a" level(e, l1) $$
`+presentLevelsOps)
	for _, b := range []Backend{Closure, Bytecode} {
		o := ParseOptions{Expectations: true, Backend: b}
		d, err := prog.NewDocumentWith("main", "a c", o)
		if err != nil {
			t.Fatal(err)
		}
		_, _ = d.Parse()
		if err := d.Edit(1, 2, ""); err != nil {
			t.Fatal(err)
		}
		n, err := d.Parse()
		fresh, ferr := prog.ParseWith("main", "ac", o)
		if got, want := codegentest.ResultJSON(n, err), codegentest.ResultJSON(fresh, ferr); got != want {
			t.Errorf("%v: \"ac\" after the space is deleted gives %s; a parse from scratch gives %s", b, got, want)
		}
		if ferr == nil || ferr.Error() != `1:2: syntax error: expected end of input, "*"` {
			t.Errorf("%v: a parse from scratch of \"ac\" gives %v", b, ferr)
		}
	}
}
