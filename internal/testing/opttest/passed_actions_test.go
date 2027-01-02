package opttest

import (
	"regexp"
	"slices"
	"strings"
	"testing"

	"syntaxir.dev/sxir/internal/frontend/elaborate"
	"syntaxir.dev/sxir/internal/middleend/corepass"
	"syntaxir.dev/sxir/internal/pass"
	"syntaxir.dev/sxir/internal/runtime/engine"
	"syntaxir.dev/sxir/internal/testing/codegentest"
)

// computeUnits matches the count of compute units in the results of engineRuns.
var computeUnits = regexp.MustCompile(` units=\d+`)

// tracedEvents matches the count of trace events in the results of engineRuns.
var tracedEvents = regexp.MustCompile(` events=\d+`)

// TestPassedActionsSettings checks that no setting of the engines lets a parse pass over an action
// that it can observe: on random grammars whose rules have actions that fail or count units
// (codegentest.PassedActionCases), the closure engine and both VMs return, with each setting turned
// off, or on where it is off by default, the results, the errors, the units and the Document
// statistics of the default build, and that the three engines return the same as each other in the
// default build, so that a defect of one engine under every setting is seen too. The control
// threshold-store-all changes the units on purpose: its results are compared without them, and its
// units among the engines.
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
		enginesAgree(t, c, pass.Settings{})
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
				if f.Name == elaborate.ThresholdStoreAll {
					got, want = computeUnits.ReplaceAllString(got, ""), computeUnits.ReplaceAllString(want, "")
					enginesAgree(t, c, s)
				}
				if got != want {
					t.Errorf("%s: with %s=%d the engines differ from the default build\n%s\n default %s\n set     %s", c.Name, f.Name, value, c.Src, want, got)
				}
			}
		})
	}
}

// enginesAgree checks that the engines return the same results, errors, units and Document
// statistics on every input of the case, compiled with the settings s. The number of trace
// events is left out: an engine need not report a call that cannot match at its next character.
func enginesAgree(t *testing.T, c codegentest.Case, s pass.Settings) {
	t.Helper()
	prog := compileCase(t, c, s)
	for _, in := range c.Inputs {
		run := func(b engine.Backend) string {
			return tracedEvents.ReplaceAllString(strings.Join(engineRun(prog, in, b), "\n  "), "")
		}
		want := run(enginesRun[0])
		for _, b := range enginesRun[1:] {
			if got := run(b); got != want {
				t.Errorf("%s: on %q %v differs from %v\n%s\n %v\n  %s\n %v\n  %s", c.Name, in, b, enginesRun[0], c.Src, enginesRun[0], want, b, got)
			}
		}
	}
}

// TestTriviaActionCasesReachTheirActions checks that the inputs of the units corpus reach each action of
// its trivia rules: an action that fails ends the parse, so it hides the alternatives after it.
func TestTriviaActionCasesReachTheirActions(t *testing.T) {
	t.Parallel()
	// An input, a rule that its parse evaluates, and whether an action ends the parse with an error.
	type reach struct {
		in    string
		rule  string
		fails bool
	}
	want := map[string][]reach{
		"failing action of a trivia rule": {{"x", "fail", true}, {"a", "fail", true}, {" b", "fail", true}, {"z", "fail", true}, {"", "fail", true}},
		"trivia rules with actions": {{"x", "count", false}, {"c", "count", false}, {" d", "constant", false}, {"e  e", "ws", false},
			{"f", "way", true}, {"y", "fail", true}, {"xy a", "fail", true}},
	}
	for _, c := range codegentest.EqualUnitsCases() {
		reaches, ok := want[c.Name]
		if !ok {
			continue
		}
		delete(want, c.Name)
		prog := compileCase(t, c, pass.Settings{})
		for _, r := range reaches {
			if !slices.Contains(c.Inputs, r.in) {
				t.Errorf("%s: no input %q", c.Name, r.in)
			}
			for _, b := range enginesRun {
				made := false
				_, err := prog.ParseWith("", r.in, engine.ParseOptions{Backend: b, Trace: func(e engine.TraceEvent) { made = made || e.Rule == r.rule }})
				if !made {
					t.Errorf("%s: %v evaluates no %s on %q", c.Name, b, r.rule, r.in)
				}
				if fails := err != nil && strings.Contains(err.Error(), "division by zero"); fails != r.fails || !r.fails && err != nil {
					t.Errorf("%s: %v on %q: %v, want an action that fails: %t", c.Name, b, r.in, err, r.fails)
				}
			}
		}
	}
	for name := range want {
		t.Errorf("the units corpus has no case %q", name)
	}
}
