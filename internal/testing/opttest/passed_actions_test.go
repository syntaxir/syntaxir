package opttest

import (
	"regexp"
	"testing"

	"syntaxir.dev/sxir/internal/middleend/corepass"
	"syntaxir.dev/sxir/internal/pass"
	"syntaxir.dev/sxir/internal/testing/codegentest"
)

// tracedEvents matches the count of trace events in the results of engineRuns.
var tracedEvents = regexp.MustCompile(` events=\d+`)

// TestPassedActionsSettings checks that no setting of the engines lets a parse pass over an action
// that it can observe: on random grammars whose rules have actions that fail or count units
// (codegentest.PassedActionCases), the closure engine and both VMs return, with each setting turned
// off, or on where it is off by default, the results, the errors, the units and the Document
// statistics of the default build.
func TestPassedActionsSettings(t *testing.T) {
	t.Parallel()
	n := 40
	if codegentest.Long() {
		n = 600
	}
	cases := codegentest.PassedActionCases(1, n)
	defaults := make([]string, len(cases))
	for i, c := range cases {
		defaults[i] = engineRuns(t, c, pass.Settings{})
	}
	for _, f := range pass.Flags() {
		if f.Backends&pass.On(pass.BackendClosure, pass.BackendRecursiveVM, pass.BackendIterativeVM) == 0 {
			continue
		}
		t.Run(f.Name, func(t *testing.T) {
			t.Parallel()
			value := 0
			if f.Default == 0 {
				value = 1
			}
			s, err := pass.Settings{}.With(f.Name, value)
			if err != nil {
				t.Fatal(err)
			}
			for i, c := range cases {
				got, want := engineRuns(t, c, s), defaults[i]
				if f.Name == corepass.PassGuards {
					// A traced parse reports the alternatives that the guards skip.
					got, want = tracedEvents.ReplaceAllString(got, ""), tracedEvents.ReplaceAllString(want, "")
				}
				if got != want {
					t.Errorf("%s: with %s=%d the engines differ from the default build\n%s\n default %s\n set     %s", c.Name, f.Name, value, c.Src, want, got)
				}
			}
		})
	}
}
