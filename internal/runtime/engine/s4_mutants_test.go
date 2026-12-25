//go:build sxir_s4 && !sxir_budget_controls_reference

package engine

import (
	"fmt"
	"testing"

	"syntaxir.dev/sxir/internal/runtime/vm"
	sxirruntime "syntaxir.dev/sxir/pkg/runtime"
)

// s4Case is a grammar and inputs on which a mutant of the S4 engine's call kinds or save sets
// parses otherwise than the closure backend.
type s4Case struct {
	mutant, grammar string
	inputs          []string
	limits          sxirruntime.Limits
	missing         int
}

var s4MutantCases = []s4Case{
	// p records the error that r recovers and then fails: its call drops the error.
	{"rec", "rule main = p / \"x;\" \"b\"\nrule p = r \"z\"\nrule r = (\"a\" \";\") #recover(skip=[^;]* \";\")", []string{"x;b", "a;z"}, sxirruntime.Limits{}, 0},
	{"rec", "rule main = (p / q) $$\nrule p = r r \"z\"\nrule q = r \"y\"\nrule r = (\"a\" \";\") #recover(skip=[^;]* \";\")", []string{"x;y", "x;x;z", "x;x;y"}, sxirruntime.Limits{}, 0},
	// e is on a cycle: its frames count toward the nesting limit.
	{"depth", "rule main = e $$\nrule e = \"(\" e \")\" / \"x\"", []string{"((((x))))", "x"}, sxirruntime.Limits{Depth: 3}, 0},
	// The third call of item reuses the result that the second stored.
	{"seen", "rule main = &item &item &item \"ab!\"\nrule item = a \"b\"\nrule a = \"a\"", []string{"ab!"}, sxirruntime.Limits{}, 0},
	// A plain rule that fails after an insertion gives the insertion back.
	{"missing", "rule main = (p / q) $$\nrule p = \"a\" \"b\" \"c\"\nrule q = \"a\" \"d\"", []string{"ac", "ad", "a"}, sxirruntime.Limits{}, 3},
	// p inserts the missing ";" and then fails: its call gives the insertion back, so that q may
	// insert within the limit of one.
	{"missing", "rule main = (p / q) $$\nrule p = \"a\" \";\" #missing \"b\"\nrule q = \"a\" \";\" #missing \"c\"", []string{"ac", "ab", "a;c"}, sxirruntime.Limits{}, 1},
	// The cut of item ends the choice of item only. These cases check the engine against the
	// closure backend; see s4MutantsWithoutCarrier for the mutant.
	{"cut", "rule main = item \"c\" / \"a\" \"d\"\nrule item = \"a\" ^ \"b\" / \"a\"", []string{"ad", "abc", "ac"}, sxirruntime.Limits{}, 0},
	{"cut", "rule main = (\"q\" item / \"q\" \"a\" \"d\") $$\nrule item = \"a\" ^ \"b\" / \"a\" \"c\"", []string{"qad", "qab", "qac"}, sxirruntime.Limits{}, 0},
	// Code mutants. p fails after it matched "a": its call leaves the position at the start, where
	// the caller goes on without a mark of its own.
	{"keep-pos", "rule main = p? \"ab\"\nrule p = \"a\" \"c\"", []string{"ab", "ac", "acab"}, sxirruntime.Limits{}, 0},
	{"keep-pos", "rule main = (p / \"ab\") $$\nrule p = \"a\" \"c\"", []string{"ab", "ac"}, sxirruntime.Limits{}, 0},
	// Each call of e leaves the depth it entered: four calls in a row stay within a limit of 3.
	{"depth-leave", "rule main = e e e e $$\nrule e = \"(\" e \")\" / \"x\"", []string{"xxxx", "(x)x(x)x"}, sxirruntime.Limits{Depth: 3}, 0},
	// The first call of item charges its key as every later one does.
	{"no-charge-key", "rule main = &item &item &item \"ab!\"\nrule item = a \"b\"\nrule a = \"a\"", []string{"ab!", "ab"}, sxirruntime.Limits{}, 0},
	// p inserts the missing ";" and succeeds: its call keeps the insertion.
	{"drop-ok-missing", "rule main = p $$\nrule p = \"a\" \";\" #missing \"b\"", []string{"ab", "a;b"}, sxirruntime.Limits{}, 1},
	// item binds s for its own body only.
	{"env", "var s string\nrule main = item { s == \"\" } \"b\"\nrule item = { s := \"x\" } \"a\"", []string{"ab"}, sxirruntime.Limits{}, 0},
	{"env", "var n int\nrule main = item item { n == 0 } $$\nrule item = { n := 1 } \"a\"", []string{"aa"}, sxirruntime.Limits{}, 0},
}

// s4MutantsWithoutCarrier are the mutants of save-set rows that no rule called as a frame
// carries, with the reason. The engine keeps the row for the save sets that the loader computes,
// and the checker build checks it at every frame return.
var s4MutantsWithoutCarrier = map[string]string{
	"cut":           "only the lines of Operators Rules write the cut flag, and they run in the generic protocol",
	"no-charge-key": "a rule whose memo key has variables runs in the generic protocol, so the key of a frame charges nothing",
}

// s4MutantsCheckerOnly are the mutants of a restored state that no outcome shows, with the reason:
// only the build that checks every frame's saved states at its return (s4Checker) detects them.
var s4MutantsCheckerOnly = map[string]string{
	"rec":             "the caller's choice restores the recovered errors from its own mark",
	"missing":         "no outcome of its cases differs from the reference",
	"keep-pos":        "the caller resets the position from its own mark after a failed call",
	"drop-ok-missing": "no outcome of its cases differs from the reference",
}

// s4Outcome parses in with prog on the backend b and returns its value or error and its units.
// Under sxir_vm_save_check a mutant can stop the parse in the checker, whose panic it returns.
func s4Outcome(prog *Program, b Backend, c s4Case, in string) (out string) {
	defer func() {
		if r := recover(); r != nil {
			out = fmt.Sprintf("panic: %v", r)
		}
	}()
	var units uint64
	o := ParseOptions{Backend: b, Expectations: true, Limits: c.limits, ComputeReport: &units, MissingTokens: c.missing}
	v, err := prog.ParseWith("", in, o)
	return fmt.Sprintf("%v | %v | %d units", v, err, units)
}

// TestS4MutantsDetected checks that the comparison of the S4 engine against the closure backend
// detects each mutant of its call kinds and save sets, and that the engine without a mutant agrees.
func TestS4MutantsDetected(t *testing.T) {
	detected := map[string]bool{}
	for _, c := range s4MutantCases {
		// The VM program of a backend is prepared at its first parse, which loads the mutant.
		prog := mustCompile(t, c.grammar)
		s4Outcome(prog, Bytecode, c, "")
		vm.S4Mutant = c.mutant
		mutant := mustCompile(t, c.grammar)
		s4Outcome(mutant, Bytecode, c, "")
		vm.S4Mutant = ""
		for _, in := range c.inputs {
			ref := s4Outcome(prog, Closure, c, in)
			if got := s4Outcome(prog, Bytecode, c, in); got != ref {
				t.Errorf("%s: %q: S4 %s, closure %s", c.mutant, in, got, ref)
			}
			if got := s4Outcome(mutant, Bytecode, c, in); got != ref {
				detected[c.mutant] = true
			}
		}
	}
	for _, c := range s4MutantCases {
		if why, ok := s4MutantsWithoutCarrier[c.mutant]; ok {
			if detected[c.mutant] {
				t.Errorf("mutant %s: detected, but s4MutantsWithoutCarrier says %s", c.mutant, why)
			}
			continue
		}
		if why, ok := s4MutantsCheckerOnly[c.mutant]; ok && !s4Checker {
			t.Logf("mutant %s: left to the checker build, as %s", c.mutant, why)
			continue
		}
		if !detected[c.mutant] {
			t.Errorf("mutant %s: no case detects it", c.mutant)
			detected[c.mutant] = true // once
		}
	}
}
