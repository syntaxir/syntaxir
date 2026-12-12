package corepass_test

import (
	"testing"

	"syntaxir.dev/sxir/internal/frontend/check"
	"syntaxir.dev/sxir/internal/frontend/elaborate"
	"syntaxir.dev/sxir/internal/ir/core"
	"syntaxir.dev/sxir/internal/middleend/corepass"
	"syntaxir.dev/sxir/internal/testing/compiletest"
)

// insertionCycleSrc has a rule l that always succeeds without token insertion but is on a
// left-recursion cycle with m only when "(" can be inserted. So l is proven to succeed in a parse
// without insertion and not in one with it, and the binding of k in m runs before the second
// left call of l only with insertion: the first alternative l of the choice may fail there.
const insertionCycleSrc = "var k int\n@start\nrule s = l $$\nrule l = \"(\" #missing m / \"\"\nrule m = (l / {k := 1}) l {k == 0} \"z\""

// coreModule compiles src with the binding check off and returns its Core IR module and facts.
func coreModule(t *testing.T, src string) (*core.Module, *corepass.Facts) {
	t.Helper()
	g, err := compiletest.Parse(src)
	if err != nil {
		t.Fatal(err)
	}
	prog, err := compiletest.Compile(g, check.Options{LeftRecursionBindings: true})
	if err != nil {
		t.Fatal(err)
	}
	m, err := elaborate.CoreFrom(prog, true)
	if err != nil {
		t.Fatal(err)
	}
	return m, corepass.Compute(m, nil)
}

func ruleNamed(t *testing.T, m *core.Module, name string) *core.Rule {
	t.Helper()
	for _, r := range m.Rules {
		if r != nil && r.Name == name {
			return r
		}
	}
	t.Fatalf("no rule %s", name)
	return nil
}

// TestSucceedsPerInsertionMode pins the proofs of success of each mode: Succeeds holds for l
// without insertion, SucceedsIns does not, since l is on a cycle with insertion, and a node that
// relies on a call of l is proven in neither mode by a query that needs both.
func TestSucceedsPerInsertionMode(t *testing.T) {
	t.Parallel()
	m, f := coreModule(t, insertionCycleSrc)
	l, mr := ruleNamed(t, m, "l"), ruleNamed(t, m, "m")
	fl := f.Rules[l.ID]
	if !fl.Succeeds || fl.SucceedsIns || fl.Cyclic() || fl.CycleIns == 0 {
		t.Fatalf("rule l: Succeeds %v, SucceedsIns %v, Cycle %d, CycleIns %d; want true, false, 0, nonzero",
			fl.Succeeds, fl.SucceedsIns, fl.Cycle, fl.CycleIns)
	}
	// The body of l always succeeds in both modes, by its alternative "": only the rule is on a
	// cycle with insertion, so only a call of it loses the proof there.
	if !f.SucceedsEveryMode(l.Body) {
		t.Errorf("body of l: SucceedsEveryMode false; want true")
	}
	choice := mr.Body.(*core.Seq).Items[0]
	for _, n := range []core.Node{choice, &core.Call{Rule: l.ID}} {
		if !f.Succeeds(n) || f.SucceedsIns(n) || f.SucceedsEveryMode(n) {
			t.Errorf("%s: Succeeds %v, SucceedsIns %v, SucceedsEveryMode %v; want true, false, false",
				core.PrintNode(m, n, false), f.Succeeds(n), f.SucceedsIns(n), f.SucceedsEveryMode(n))
		}
	}
}

// TestBindingErrorsReadInsertionProofs pins that the binding check of the cycles with insertion
// reads the proofs of success with insertion: with those without, the alternative l of the choice
// in m would hide the binding of k after it.
func TestBindingErrorsReadInsertionProofs(t *testing.T) {
	t.Parallel()
	m, f := coreModule(t, insertionCycleSrc)
	errs := f.BindingErrors(m)
	want := "rule m binds variable k before its left-recursive call of l; the left recursion reads k"
	if len(errs) != 1 || errs[0].Msg != want {
		t.Fatalf("binding errors %v, want one: %s", errs, want)
	}
}

// TestBindingErrorsCutChoicesInEveryParse pins the control of TestBindingErrorsReadInsertionProofs:
// the rule b succeeds with insertion as without, so in both checks the choice in m ends at b and the
// binding of k after it is no binding before the call of l.
func TestBindingErrorsCutChoicesInEveryParse(t *testing.T) {
	t.Parallel()
	m, f := coreModule(t, "var k int\n@start\nrule s = l $$\nrule l = \"(\" #missing m / \"\"\nrule m = (b / {k := 1}) l {k == 0} \"z\"\nrule b = \"\"")
	if errs := f.BindingErrors(m); len(errs) != 0 {
		t.Fatalf("binding errors %v, want none", errs)
	}
}
