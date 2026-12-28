package print_test

import (
	"slices"
	"strings"
	"testing"

	"syntaxir.dev/sxir/internal/driver/entry"
	irbuild "syntaxir.dev/sxir/internal/frontend/elaborate"
	"syntaxir.dev/sxir/internal/ir/core"
	"syntaxir.dev/sxir/internal/middleend/corepass"
	"syntaxir.dev/sxir/internal/middleend/flowlower"
	"syntaxir.dev/sxir/internal/pass"
	syntaxfmt "syntaxir.dev/sxir/internal/syntax/fmt"
	"syntaxir.dev/sxir/internal/testing/codegentest"
	"syntaxir.dev/sxir/internal/testing/enginetest"
)

// coreBreak is a negative control: a pass broken on purpose, which the comparison with the frozen
// decisions must catch in every module where it changes something.
type coreBreak struct {
	name string
	// pass is the pass after which the module is broken.
	pass string
	// aspects are the aspects of the differences it causes (compareCoreDecisions).
	aspects []string
	// apply breaks the module and reports whether it changed something.
	apply func(c *coreGenCase, m *core.Module) bool
}

// flowBreak is a negative control of a decision of the Flow passes: it changes the decisions recorded
// for a case (flowDecisions) as a broken pass would have made them.
type flowBreak struct {
	name    string
	aspects []string
	// apply changes the decisions of the case and reports whether it changed something.
	apply func(c *coreGenCase, d *flowDecisions) bool
}

// coreAspect is an aspect of the decisions of the Core IR (compareCoreDecisions) with its negative
// controls: breaks of the Core passes and changes of the decisions of the Flow passes (flows), each of
// which the comparison with the frozen decisions must catch.
type coreAspect struct {
	name   string
	breaks []coreBreak
	flows  []flowBreak
}

// coreAspects are the aspects whose negative controls TestCoreDecisions runs in the lean mode.
var coreAspects = []coreAspect{coreGuardAspect, coreTerminalAspect, coreClassRunAspect, coreScanAspect, coreScopeAspect}

// checkCoreAspectControls runs the negative controls of the aspect over the corpus in the mode, whose
// unbroken cases are cases: each break builds the Core IR of the corpus again with its pass broken,
// and each flow changes a copy of the Flow decisions of every case. The cases a control broke are
// dropped before the next control builds its own.
func checkCoreAspectControls(t *testing.T, a coreAspect, mode coreGenMode, cases []*coreGenCase) {
	t.Helper()
	for _, b := range a.breaks {
		broken, caught := 0, 0
		for _, c := range coreGenCases(t, mode, func(c *coreGenCase, pass string, m *core.Module) {
			if pass == b.pass && b.apply(c, m) {
				c.broken = true
			}
		}) {
			if !c.broken {
				continue
			}
			broken++
			if coreCaught(compareCoreDecisions(c, &coreDecisionCounts{}), b.aspects) {
				caught++
			} else {
				t.Errorf("%s: %s: not caught", b.name, c.name)
			}
		}
		if broken == 0 {
			t.Errorf("%s: no module to break", b.name)
		}
		t.Logf("%s: %d of %d broken modules caught", b.name, caught, broken)
	}
	for _, b := range a.flows {
		broken, caught := 0, 0
		for _, c := range cases {
			// The unbroken case stays as it is for the other controls: the flow changes a copy.
			cc := *c
			cc.flow, cc.lines = c.flow.clone(), nil
			if !b.apply(&cc, cc.flow) {
				continue
			}
			broken++
			if coreCaught(compareCoreDecisions(&cc, &coreDecisionCounts{}), b.aspects) {
				caught++
			} else {
				t.Errorf("%s: %s: not caught", b.name, c.name)
			}
		}
		if broken == 0 {
			t.Errorf("%s: no case to break", b.name)
		}
		t.Logf("%s: %d of %d broken cases caught", b.name, caught, broken)
	}
}

// coreCaught reports whether errs has a difference of one of the aspects.
func coreCaught(errs, aspects []string) bool {
	for _, a := range aspects {
		if len(coreAspectErrors(errs, a)) > 0 {
			return true
		}
	}
	return false
}

// firstKey returns a key of the set, the first in the order of its rule and of the expression's
// text, or false if it is empty.
func firstKey[V any](set map[flowKey]V) (flowKey, bool) {
	var keys []flowKey
	for k := range set {
		keys = append(keys, k)
	}
	if len(keys) == 0 {
		return flowKey{}, false
	}
	slices.SortFunc(keys, func(x, y flowKey) int {
		if x.rule != y.rule {
			return x.rule - y.rule
		}
		return strings.Compare(syntaxfmt.FormatExpr(x.e), syntaxfmt.FormatExpr(y.e))
	})
	return keys[0], true
}

// firstNode returns the first node of the module for which f reports true, with an accessor of
// its place (eachSlot).
func firstNode(m *core.Module, f func(core.Node) bool) (core.Node, func(core.Node)) {
	for _, r := range m.Rules {
		var found core.Node
		var set func(core.Node)
		irbuild.EachSlot(r, func(at func() core.Node) {
			if found == nil && f(at()) {
				found = at()
				set = placeSetter(r, at)
			}
		})
		if found != nil {
			return found, set
		}
	}
	return nil, nil
}

// placeSetter returns a function that replaces the node at the place at of the rule r.
func placeSetter(r *core.Rule, at func() core.Node) func(core.Node) {
	old := at()
	return func(n core.Node) {
		replace := func(x core.Node) core.Node {
			if x == old {
				return n
			}
			return x
		}
		if r.Body == old {
			r.Body = n
			return
		}
		irbuild.EachSlot(r, func(p func() core.Node) {
			switch x := p().(type) {
			case *core.Seq:
				for i := range x.Items {
					x.Items[i] = replace(x.Items[i])
				}
			case *core.Choice:
				for _, a := range x.Alts {
					a.Body = replace(a.Body)
				}
			case *core.Opt:
				x.Body = replace(x.Body)
			case *core.Repeat:
				x.Body = replace(x.Body)
			case *core.Look:
				x.Body = replace(x.Body)
			case *core.Nest:
				x.Body = replace(x.Body)
			case *core.Text:
				x.Body = replace(x.Body)
			case *core.Drop:
				x.Body = replace(x.Body)
			case *core.Capture:
				x.Body = replace(x.Body)
			case *core.Label:
				x.Body = replace(x.Body)
			case *core.Recover:
				x.Body, x.Skip = replace(x.Body), replace(x.Skip)
			case *core.Terminal:
				x.Body = replace(x.Body)
			case *core.OperatorsRule:
				for _, l := range x.Lines() {
					l.Body = replace(l.Body)
				}
			}
		})
	}
}

// firstAlt returns the first alternative of a choice of the module that has an origin and for which f
// reports true.
func firstAlt(c *coreGenCase, m *core.Module, f func(*core.Alt) bool) *core.Alt {
	var found *core.Alt
	for _, r := range m.Rules {
		core.Walk(r.Body, func(n core.Node) {
			if ch, ok := n.(*core.Choice); ok && found == nil {
				for i, a := range ch.Alts {
					_, ok := c.altOrigin(ch, i)
					if found == nil && ok && f(a) {
						found = a
					}
				}
			}
		})
	}
	return found
}

// coreGuardAspect compares the guards and guarded classes of the Core passes with the frozen ones,
// and checks that a guard pass that drops a guard or a guarded class is caught.
var coreGuardAspect = coreAspect{name: "guard", breaks: []coreBreak{
	{"guard dropped", "guards", []string{"guard"}, func(c *coreGenCase, m *core.Module) bool {
		a := firstAlt(c, m, func(a *core.Alt) bool { return a.Guard != nil && !a.GuardedClass })
		if a == nil {
			return false
		}
		a.Guard = nil
		return true
	}},
	{"wrong guard expectation", "guards", []string{"guard"}, func(c *coreGenCase, m *core.Module) bool {
		// The literal that begins the alternative, and so its guard, record another
		// expectation: the module stays valid, with a guard of the wrong expectation.
		var lit *core.Lit
		a := firstAlt(c, m, func(a *core.Alt) bool {
			lit = nil
			if a.Guard != nil && a.Guard.Lit && a.Guard.Depth == 0 {
				lit = leadingLit(a.Body)
			}
			return lit != nil
		})
		if a == nil {
			return false
		}
		g := *a.Guard
		lit.Exp, g.Exp = 0, 0 // any character, which no literal records
		a.Guard = &g
		return true
	}},
}, flows: []flowBreak{{"guarded class dropped", []string{"guard"}, func(c *coreGenCase, d *flowDecisions) bool {
	k, ok := firstKey(d.guarded)
	delete(d.guarded, k)
	return ok
}}}}

// coreTerminalAspect compares the terminal regions that the Flow passes match as one program with
// the frozen ones, and checks that a pass that leaves one out or matches a spurious one is caught.
var coreTerminalAspect = coreAspect{name: "terminal", flows: []flowBreak{
	{"terminal left out", []string{"terminal"}, func(c *coreGenCase, d *flowDecisions) bool {
		k, ok := firstKey(d.terminals)
		delete(d.terminals, k)
		return ok
	}},
	{"spurious terminal", []string{"terminal"}, func(c *coreGenCase, d *flowDecisions) bool {
		for _, r := range c.m.Rules {
			if !flowlower.LocalRule(r) {
				continue
			}
			if seq := valueFreeSeq(r.Body, func(n core.Node) bool {
				_, ok := c.origin.Exprs[n.Attrs().ID]
				return ok
			}); seq != nil {
				d.terminals[flowKey{r.ID, c.origin.Of(seq.Items[0])}] = true
				return true
			}
		}
		return false
	}}}}

// leadingLit returns the literal that n is or that begins the sequence n.
func leadingLit(n core.Node) *core.Lit {
	if s, ok := n.(*core.Seq); ok && len(s.Items) > 0 {
		n = s.Items[0]
	}
	l, _ := n.(*core.Lit)
	return l
}

// valueFreeSeq returns the first value-free sequence of n that begins with a literal for which
// written reports true.
func valueFreeSeq(n core.Node, written func(core.Node) bool) *core.Seq {
	if s, ok := n.(*core.Seq); ok && !s.Attrs().Want && len(s.Items) > 0 {
		if _, ok := s.Items[0].(*core.Lit); ok && written(s.Items[0]) {
			return s
		}
	}
	for _, c := range core.Children(n) {
		if s := valueFreeSeq(c, written); s != nil {
			return s
		}
	}
	return nil
}

// coreClassRunAspect compares the class runs that the Flow passes make with the frozen ones, and
// checks that a pass that leaves one out is caught.
var coreClassRunAspect = coreAspect{name: "class runs", flows: []flowBreak{
	{"class run left out", []string{"class runs"}, func(c *coreGenCase, d *flowDecisions) bool {
		k, ok := firstKey(d.runs)
		delete(d.runs, k)
		return ok
	}}}}

// coreScanAspect compares the scans of the Core passes with the frozen ones, and checks that a scan
// pass that leaves one out is caught.
var coreScanAspect = coreAspect{name: "scan", breaks: []coreBreak{
	{"scan left out", "scans", []string{"scan"}, func(c *coreGenCase, m *core.Module) bool {
		n, set := firstNode(m, func(n core.Node) bool { _, ok := n.(*core.Scan); return ok })
		if n == nil {
			return false
		}
		s := n.(*core.Scan)
		var body core.Node = &core.Any{}
		if s.Class != nil {
			body = &core.ClassNode{Class: s.Class}
		}
		rep := &core.Repeat{Min: s.Min, Max: s.Max, Body: body}
		rep.Attrs().ID = s.Attrs().ID
		set(rep)
		return true
	}},
}}

// coreScopeAspect compares the scopes of repetition elements and Operators Rule lines with the
// frozen ones, and checks that a scope with a slot too many is caught.
var coreScopeAspect = coreAspect{name: "scope", breaks: []coreBreak{
	{"element slot added", "elaborate", []string{"scope"}, func(c *coreGenCase, m *core.Module) bool {
		n, _ := firstNode(m, func(n core.Node) bool { r, ok := n.(*core.Repeat); return ok && r.Scope != nil })
		if n == nil {
			return false
		}
		r := n.(*core.Repeat)
		r.Scope = append(r.Scope, core.Slot{Name: "extra", Type: "extra"})
		return true
	}},
	{"line slot added", "elaborate", []string{"scope"}, func(c *coreGenCase, m *core.Module) bool {
		n, _ := firstNode(m, func(n core.Node) bool { _, ok := n.(*core.OperatorsRule); return ok })
		if n == nil {
			return false
		}
		l := n.(*core.OperatorsRule).Lines()[0]
		l.Scope = append(l.Scope, core.Slot{Name: "extra", Type: "extra"})
		return true
	}},
}}

func TestCoreScans(t *testing.T) {
	t.Parallel()
	src := `rule main = [a-z]* "-"#repeat(2) .#repeat(1, 3) x:[0-9]* $$ => $x
`
	prog, ok := enginetest.CorpusProgram(t, codegentest.Case{Src: src})
	if !ok {
		t.Fatal("does not compile")
	}
	m, err := typedCoreOf(entry.Checked(prog), pass.Settings{}, corepass.RunOptions{})
	if err != nil {
		t.Fatal(err)
	}
	got := core.PrintNode(m, m.Rules[0].Body, false)
	// Every repetition that meets the conditions of spec/runtime/documents.md (Reuse Model, Runs) is
	// numbered, scans included: the counted scan .#repeat(1, 3) has no capture, predicate or rule
	// reference, and no skip site, so it gets resume=3.
	want := `seq
  scan [a-z] 0 -1 scan-site=1 resume=1 shiftable
  repeat 2 2 resume=2 shiftable
    lit "-"
  scan any 1 3 resume=3 shiftable
  capture 0 x
    repeat 0 -1 scan-site=3 resume=4 shiftable
      class [0-9]
  anchor end-input
`
	if got != want {
		t.Errorf("got:\n%s\nwant:\n%s", got, want)
	}
}
