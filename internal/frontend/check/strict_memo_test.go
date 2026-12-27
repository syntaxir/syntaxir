package check

import (
	"slices"
	"testing"

	"syntaxir.dev/sxir/internal/frontend/parser"
)

// TestStrictProgramMemoizesLeaders checks that the strict program memoizes every rule that the
// program of the grammar memoizes. Its leaders are those of the strict analysis, in which a skip
// makes no left call, so a leader of the grammar can be no leader there. Such a rule is memoized
// all the same (Options.StrictPass), however many places call it, as the grammar's program
// memoizes its leaders. The program built with the strict flags alone, the mutant, leaves a rule
// called from one place transient.
func TestStrictProgramMemoizesLeaders(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name, src string
		leaders   []string // the leaders of the grammar that the strict analysis does not make leaders
		mutant    []string // the transient ones among them without StrictPass
	}{
		// The example of the strict-first proof where a left call in a skip is on a cycle: the skip
		// makes s a second leader of the cycle {a, s}, of which it is a member in the strict
		// analysis. It is called from two places, so it is memoized either way.
		{"proof", "@start\nrule a = s \"x\" / a \"w\" / \"a\"\nrule s = \"(\" #recover(skip=s \"z\") / a\n", []string{"s"}, nil},
		// s leads the cycle {s, t, u}, which its skip closes; without the skip t leads {t, u}. The
		// start rule s is called from one place, t, which is called from two.
		{"one caller", "@start\nrule s = \"(\" #recover(skip=t \"z\") / \"b\"\nrule t = s \"y\" / u\nrule u = t \"q\"\n", []string{"s"}, []string{"s"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			compile := func(o Options, flags []RuleFlags) *Model {
				t.Helper()
				g, err := parser.Parse(tc.src)
				if err != nil {
					t.Fatal(err)
				}
				m, err := compileStatic(g, o, flags)
				if err != nil {
					t.Fatal(err)
				}
				return m
			}
			prog := compile(Options{}, nil)
			flags := prog.StrictFlags
			if flags == nil {
				flags = prog.Flags()
			}
			strict, mutant := compile(Options{StrictPass: true}, flags), compile(Options{}, flags)
			var leaders, lost, mutantLost []string
			for i, r := range prog.RuleList {
				memoized := func(m *Model) bool { x := m.RuleList[i]; return x.Leader || x.Memo && !x.Transient }
				if r.Leader && !strict.RuleList[i].Leader {
					leaders = append(leaders, r.Name)
				}
				if memoized(prog) && !memoized(strict) {
					lost = append(lost, r.Name)
				}
				if r.Leader && !mutant.RuleList[i].Leader && !memoized(mutant) {
					mutantLost = append(mutantLost, r.Name)
				}
			}
			if !slices.Equal(leaders, tc.leaders) || lost != nil || !slices.Equal(mutantLost, tc.mutant) {
				t.Errorf("leaders off the strict analysis %v, want %v; rules not memoized in the strict program %v, want none; in the mutant %v, want %v", leaders, tc.leaders, lost, mutantLost, tc.mutant)
			}
		})
	}
}
