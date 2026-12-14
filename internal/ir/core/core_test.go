package core

import (
	"slices"
	"strconv"
	"strings"
	"testing"
)

func lit(s string) *Lit { return &Lit{Text: s} }

func class(lo, hi rune) *ClassNode {
	return &ClassNode{Class: &Class{Ranges: []Range{{lo, hi}}}}
}

func seq(items ...Node) *Seq { return &Seq{Items: items} }

func choice(bodies ...Node) *Choice {
	c := &Choice{}
	for _, b := range bodies {
		c.Alts = append(c.Alts, &Alt{Body: b})
	}
	return c
}

func slots(names ...string) []Slot {
	var s []Slot
	for _, n := range names {
		s = append(s, Slot{Name: n})
	}
	return s
}

func rule(id int, name string, body Node, scope ...string) *Rule {
	return &Rule{ID: id, Name: name, Body: body, Want: true, Scope: slots(scope...), Policy: Policy{Seen: -1}}
}

// module makes a module of the rules, as the builder does: it interns the expectations of the
// literals and labels and the classes, and sets the call graph. A label's expectation is
// "label".
func module(rules ...*Rule) *Module {
	m := &Module{Rules: rules}
	ids := map[string]ExpID{}
	exp := func(s string) ExpID {
		id, ok := ids[s]
		if !ok {
			id = ExpID(len(m.Exps))
			ids[s] = id
			m.Exps = append(m.Exps, s)
		}
		return id
	}
	seen := map[*Class]bool{}
	intern := func(c *Class) {
		if !seen[c] {
			seen[c] = true
			c.Exp = exp(ClassString(c))
			m.Classes = append(m.Classes, c)
		}
	}
	for _, r := range rules {
		if r == nil {
			continue
		}
		Walk(r.Body, func(n Node) {
			switch n := n.(type) {
			case *Lit:
				if n.Text != "" {
					n.Exp = exp(strconv.Quote(n.Text))
				}
			case *ClassNode:
				intern(n.Class)
			case *Label:
				n.Exp = exp("label")
			case *Scan:
				if n.Class != nil {
					intern(n.Class)
				}
			case *ClassRun:
				for _, c := range n.Classes {
					intern(c)
				}
			}
		})
	}
	CallGraph(m)
	for i, r := range m.Rules {
		if r != nil { // the rules on a cycle of calls count against the nesting limit
			r.Policy.Rec = m.Cyclic[m.SCC[i]]
		}
	}
	return m
}

// analyzed runs Analyze and Verify on m.
func analyzed(t *testing.T, m *Module) *Module {
	t.Helper()
	Analyze(m)
	if err := Verify(m); err != nil {
		t.Fatal(err)
	}
	return m
}

func TestAnalyzeNullableAndEffects(t *testing.T) {
	// a = x:b ("c" / #cut d)?;  b = [0-9]* ;  d = &"e" {v == 1}
	pred := &Pred{Action: &Binary{Op: "==", L: &VarRef{Name: "v"}, R: &Const{Value: 1}}}
	cut := &Cut{}
	opt := &Opt{Body: choice(lit("c"), seq(cut, &Call{Rule: 2}))}
	capt := &Capture{Slot: 0, Name: "x", Body: &Call{Rule: 1}}
	a := seq(capt, opt)
	m := analyzed(t, module(
		rule(0, "a", a, "x"),
		rule(1, "b", &Repeat{Min: 0, Max: -1, Body: class('0', '9')}),
		rule(2, "d", seq(&Look{Body: lit("e")}, pred)),
	))
	for _, c := range []struct {
		n        Node
		nullable bool
		has, not Effect
	}{
		{a, true, EffConsume | EffExpect | EffCapture | EffCall | EffRaise, EffFail | EffCut | EffBind},
		{capt, true, EffCapture | EffConsume | EffCall, EffFail},
		{opt, true, EffConsume | EffExpect | EffCall | EffRaise, EffFail | EffCut},
		{cut, true, EffCut, 0},
		{m.Rules[1].Body, true, EffConsume | EffExpect, EffFail | EffCapture},
		{m.Rules[2].Body, true, EffFail | EffRaise, EffConsume | EffExpect},
	} {
		at := c.n.Attrs()
		if at.Nullable != c.nullable || at.Eff.Set&c.has != c.has || at.Eff.Set&c.not != 0 {
			t.Errorf("%s: nullable=%v effects %s; want nullable=%v, has %s, not %s",
				strings.TrimSpace(PrintNode(m, c.n, false)), at.Nullable, effectString(at.Eff), c.nullable,
				effectString(Effects{Set: c.has}), effectString(Effects{Set: c.not}))
		}
	}
	if !slices.Equal(a.Attrs().Eff.Slots, []int{0}) {
		t.Errorf("slots %v, want [0]", a.Attrs().Eff.Slots)
	}
}

// TestAnalyzeFailureAfterCut checks that an option and a repetition without a minimum may fail
// when their body can fail after a cut that commits them, and that a recovery may fail when its
// body can: its skip then fails or consumes nothing.
func TestAnalyzeFailureAfterCut(t *testing.T) {
	loose := func() Node { return seq(lit("a"), &Cut{}, lit("b")) }
	opt := &Opt{Body: loose()}
	rep := &Repeat{Min: 0, Max: -1, Body: loose()}
	held := &Opt{Body: choice(loose(), lit("c"))}
	rec := &Recover{Body: lit("a"), Skip: &Repeat{Min: 0, Max: -1, Body: lit("b")}}
	sure := &Recover{Body: &Opt{Body: lit("a")}, Skip: lit("b")}
	analyzed(t, module(rule(0, "a", seq(opt, rep, held, rec, sure))))
	for _, c := range []struct {
		n    Node
		fail bool
	}{{opt, true}, {rep, true}, {held, false}, {rec, true}, {sure, false}} {
		if got := c.n.Attrs().Eff.Set&EffFail != 0; got != c.fail {
			t.Errorf("%s: may fail %v, want %v", strings.TrimSpace(PrintNode(nil, c.n, false)), got, c.fail)
		}
		if c.n.Attrs().Eff.Set&EffCut != 0 {
			t.Errorf("%s: a cut escapes", strings.TrimSpace(PrintNode(nil, c.n, false)))
		}
	}
}

// TestAnalyzeScopedRepetition checks that a repetition element with captures of its own keeps
// its captures and lets its bindings through: a rule invocation is the only variable scope.
func TestAnalyzeScopedRepetition(t *testing.T) {
	bind := &BindNode{Var: "v", Action: &Const{Value: 1}}
	rep := &Repeat{Max: -1, Scope: slots("x"), Body: seq(&Capture{Slot: 0, Name: "x", Body: lit("a")}, bind)}
	analyzed(t, module(rule(0, "a", rep)))
	if e := rep.Attrs().Eff; e.Set&EffBind == 0 || e.Set&EffCapture != 0 || len(e.Slots) != 0 {
		t.Errorf("effects %s slots %v; want bind without captures", effectString(e), e.Slots)
	}
}

// TestAnalyzeScan checks that a scan records the expectation where it stops and fails only
// below its minimum.
func TestAnalyzeScan(t *testing.T) {
	for _, min := range []int{0, 1} {
		s := &Scan{Class: &Class{Ranges: []Range{{'a', 'z'}}}, Min: min, Max: -1}
		analyzed(t, module(rule(0, "a", s)))
		want := EffConsume | EffExpect
		if min > 0 {
			want |= EffFail
		}
		if s.Attrs().Eff.Set != want || s.Attrs().Nullable != (min == 0) {
			t.Errorf("min %d: effects %s nullable=%v, want %s", min, effectString(s.Attrs().Eff), s.Attrs().Nullable, effectString(Effects{Set: want}))
		}
	}
}

func TestAnalyzeRaises(t *testing.T) {
	x := &SlotRef{Slot: 0, Name: "x"}
	for _, c := range []struct {
		actionExpr ActionExpr
		want       bool
	}{
		{&Const{Value: 1}, false},
		{x, false},
		{&Convert{NodeType: "N", X: x, Proven: true}, false},
		{&Convert{NodeType: "N", X: x}, true},
		{&Convert{NodeType: "N", X: &Member{X: x, Name: "F"}, Proven: true}, true},
		{&Member{X: x, Name: "F"}, true},
	} {
		r := rule(0, "a", &Capture{Slot: 0, Name: "x", Body: lit("a")}, "x")
		r.Finish = Finish{Kind: FinishAction, Action: c.actionExpr}
		analyzed(t, module(r))
		if got := Raises(c.actionExpr); got != c.want {
			t.Errorf("%s: raises %v, want %v", ActionExprString(c.actionExpr), got, c.want)
		}
		if got := r.Body.Attrs().Eff.Set&EffRaise != 0; got {
			t.Errorf("%s: the body raises", ActionExprString(c.actionExpr))
		}
	}
}

// Calls of recursive rules can exceed the nesting limit, and a missing-token insertion the limit of
// insertions. A call of another rule and a Nest do not.
func TestAnalyzeLimitsRaise(t *testing.T) {
	call := &Call{Rule: 1}
	plain := &Call{Rule: 2}
	nest := &Nest{Rule: 2, Body: lit("c")}
	semi := lit(";")
	missing := &Missing{Lit: semi, Body: semi}
	analyzed(t, module(rule(0, "a", seq(call, plain, nest, missing)), rule(1, "b", choice(lit("b"), &Call{Rule: 1})), rule(2, "c", lit("c"))))
	for _, c := range []struct {
		n     Node
		raise bool
	}{{call, true}, {plain, false}, {nest, false}, {missing, true}} {
		if got := c.n.Attrs().Eff.Set&EffRaise != 0; got != c.raise {
			t.Errorf("%T: effects %s, raise %v, want %v", c.n, effectString(c.n.Attrs().Eff), got, c.raise)
		}
	}
}

func TestAnalyzeRuleFixedPoint(t *testing.T) {
	// a = b "x" / "y";  b = a? ;  c = d;  d = "z"?
	m := module(
		rule(0, "a", choice(seq(&Call{Rule: 1}, lit("x")), lit("y"))),
		rule(1, "b", &Opt{Body: &Call{Rule: 0}}),
		rule(2, "c", &Call{Rule: 3}),
		rule(3, "d", &Opt{Body: lit("z")}),
	)
	m.Rules[0].Policy.Leader = true
	analyzed(t, m)
	for id, want := range []bool{false, true, true, true} {
		if got := m.Rules[id].Body.Attrs().Nullable; got != want {
			t.Errorf("rule %s: nullable=%v, want %v", m.Rules[id].Name, got, want)
		}
	}
	if call := m.Rules[2].Body.Attrs(); call.Eff.Set&EffFail != 0 || call.Eff.Set&(EffConsume|EffCall) != EffConsume|EffCall {
		t.Errorf("call d: effects %s", effectString(call.Eff))
	}
}

func TestAnalyzeRepeatMinimum(t *testing.T) {
	for _, c := range []struct {
		min  int
		want bool
	}{{0, true}, {1, true}, {2, false}} {
		r := &Repeat{Min: c.min, Max: -1, Body: &Opt{Body: lit("a")}}
		analyzed(t, module(rule(0, "r", r)))
		if r.Attrs().Nullable != c.want {
			t.Errorf("minimum %d: nullable=%v", c.min, r.Attrs().Nullable)
		}
	}
}

func TestAnalyzeFirst(t *testing.T) {
	// a = x:@("ab" c);  b = c;  c = -[0-9] "q";  l = l "x" / "y" (leader);  o = d;  d = l
	digit := class('0', '9')
	m := module(
		rule(0, "a", &Capture{Slot: 0, Name: "x", Body: &Text{Body: seq(lit("ab"), &Call{Rule: 2})}}, "x"),
		rule(1, "b", &Call{Rule: 2}),
		rule(2, "c", seq(&Drop{Body: digit}, lit("q"))),
		rule(3, "l", choice(seq(&Call{Rule: 3}, lit("x")), lit("y"))),
		rule(4, "o", &Call{Rule: 5}),
		rule(5, "d", &Call{Rule: 3}),
		rule(6, "n", &Nest{Rule: 1, Body: &Nest{Rule: 2, Body: seq(&Drop{Body: &ClassNode{Class: digit.Class}}, lit("q"))}}),
	)
	m.Rules[3].Policy.Leader = true
	m.Rules[2].Policy.Rec = true // a call of a recursive rule counts a level, a Nest and a call of another rule none
	analyzed(t, m)
	for _, c := range []struct {
		rule       int
		first, exp string
	}{
		{0, "'a'", `"ab"`},
		{1, "[0-9]+1", "[0-9]"},
		{2, "[0-9]", "[0-9]"},
	} {
		f := m.Rules[c.rule].Body.Attrs().First
		if f == nil || FirstString(m, f) != c.first || expString(m, f.Exp) != c.exp {
			t.Errorf("rule %s: first %+v, want %s recording %s", m.Rules[c.rule].Name, f, c.first, c.exp)
		}
	}
	for _, id := range []int{3, 4, 5} {
		if f := m.Rules[id].Body.Attrs().First; f != nil {
			t.Errorf("rule %s: first %s, want none (behind a leader)", m.Rules[id].Name, FirstString(m, f))
		}
	}
	// An inlined call (a Nest) opens a scope whose events a failure summary does not describe, so a
	// skip cannot make them: the body behind it has no First.
	if f := m.Rules[6].Body.Attrs().First; f != nil {
		t.Errorf("rule n: first %s, want none (behind an inlined call)", FirstString(m, f))
	}
}

// A call met again after the first item of a rule that calls it gets the callee's First: the
// rule is not entered where its First is being computed.
func TestAnalyzeFirstThroughLaterItems(t *testing.T) {
	// p = "if" q;  q = p / "{"
	inner := &Call{Rule: 0}
	m := analyzed(t, module(
		rule(0, "p", seq(lit("if"), &Call{Rule: 1})),
		rule(1, "q", choice(inner, lit("{"))),
	))
	if f := inner.Attrs().First; f == nil || FirstString(m, f) != "'i'+1" {
		t.Errorf("call p in q: first %+v, want 'i'+1", f)
	}
}

func TestCallGraph(t *testing.T) {
	// a = b c;  b = a? ;  c = Nest(d, "x");  d = d?;  e = "e"
	m := module(
		rule(0, "a", seq(&Call{Rule: 1}, &Call{Rule: 2})),
		rule(1, "b", &Opt{Body: &Call{Rule: 0}}),
		rule(2, "c", &Nest{Rule: 3, Body: lit("x")}),
		rule(3, "d", &Opt{Body: &Call{Rule: 3}}),
		rule(4, "e", lit("e")),
	)
	if want := [][]int{{1, 2}, {0}, {3}, {3}, nil}; !slices.EqualFunc(m.Calls, want, slices.Equal) {
		t.Errorf("calls %v, want %v", m.Calls, want)
	}
	if m.SCC[0] != m.SCC[1] || m.SCC[2] == m.SCC[0] || m.SCC[3] == m.SCC[2] || m.SCC[4] == m.SCC[0] {
		t.Errorf("components %v", m.SCC)
	}
	for id, want := range []bool{true, true, false, true, false} {
		if got := m.Cyclic[m.SCC[id]]; got != want {
			t.Errorf("rule %s: cyclic %v, want %v", m.Rules[id].Name, got, want)
		}
	}
	analyzed(t, m)
}

func TestVerifyRejects(t *testing.T) {
	cases := []struct {
		name string
		mod  func() *Module
		want string
	}{
		{"slot out of scope", func() *Module {
			return module(rule(0, "a", &Capture{Slot: 1, Name: "x", Body: lit("a")}, "x"))
		}, "slot 1 x"},
		{"slot name", func() *Module {
			return module(rule(0, "a", &Capture{Slot: 0, Name: "y", Body: lit("a")}, "x"))
		}, "slot 0 y"},
		{"action expression slot", func() *Module {
			r := rule(0, "a", lit("a"))
			r.Finish = Finish{Kind: FinishAction, Action: &SlotRef{Slot: 0, Name: "x"}}
			return module(r)
		}, "slot 0 x"},
		{"repeat scope", func() *Module {
			body := &Repeat{Max: -1, Scope: slots("y"), Body: &Capture{Slot: 0, Name: "x", Body: lit("a")}}
			return module(rule(0, "a", body, "x"))
		}, "slot 0 x"},
		{"capture in negative lookahead", func() *Module {
			return module(rule(0, "a", &Look{Neg: true, Body: &Capture{Slot: 0, Name: "x", Body: lit("a")}}, "x"))
		}, "inside negative lookahead"},
		{"capture in text", func() *Module {
			return module(rule(0, "a", &Text{Body: seq(lit("b"), &Capture{Slot: 0, Name: "x", Body: lit("a")})}, "x"))
		}, "inside text"},
		{"capture in recovery skip", func() *Module {
			return module(rule(0, "a", &Recover{Body: lit("b"), Skip: &Capture{Slot: 0, Name: "x", Body: lit("a")}}, "x"))
		}, "inside recovery skip"},
		{"value in text", func() *Module {
			body := lit("a")
			body.Attrs().Want = true
			return module(rule(0, "a", &Text{Body: body}))
		}, "the body of text wants a value"},
		{"value in drop", func() *Module {
			body := lit("a")
			body.Attrs().Want = true
			return module(rule(0, "a", &Drop{Body: body}))
		}, "the body of drop wants a value"},
		{"value in lookahead", func() *Module {
			body := lit("a")
			body.Attrs().Want = true
			return module(rule(0, "a", &Look{Body: body}))
		}, "lookahead without captures wants a value"},
		{"call", func() *Module {
			return module(rule(0, "a", &Call{Rule: 3}))
		}, "no rule 3"},
		{"nest cycle", func() *Module {
			return module(
				rule(0, "a", &Nest{Rule: 1, Body: &Nest{Rule: 0, Body: lit("a")}}),
				rule(1, "b", lit("b")),
			)
		}, "nest of a in a rule of its component"},
		{"nest cycle through a call", func() *Module {
			// a = b;  b = Nest(a, call b)
			return module(
				rule(0, "a", &Call{Rule: 1}),
				rule(1, "b", &Nest{Rule: 0, Body: &Call{Rule: 1}}),
			)
		}, "nest of a in a rule of its component"},
		{"nest inside a nest of its component", func() *Module {
			// c = d?;  d = c?;  x = Nest(c, Nest(d, "x"))
			return module(
				rule(0, "c", &Opt{Body: &Call{Rule: 1}}),
				rule(1, "d", &Opt{Body: &Call{Rule: 0}}),
				rule(2, "x", &Nest{Rule: 0, Body: &Nest{Rule: 1, Body: lit("x")}}),
			)
		}, "nest of d inside a nest of its component"},
		{"nest inside a nest of its rule", func() *Module {
			// a = "a";  x = Nest(a, Nest(a, "a"))
			return module(
				rule(0, "a", lit("a")),
				rule(1, "x", &Nest{Rule: 0, Body: &Nest{Rule: 0, Body: lit("a")}}),
			)
		}, "nest of a inside a nest of its component"},
		{"stale call graph", func() *Module {
			m := module(rule(0, "a", lit("a")), rule(1, "b", lit("b")))
			m.Rules[0].Body = &Call{Rule: 1}
			return m
		}, "calls [], body calls [1]"},
		{"stale components", func() *Module {
			m := module(rule(0, "a", &Call{Rule: 1}), rule(1, "b", &Opt{Body: &Call{Rule: 0}}))
			m.SCC[1]++
			return m
		}, "components"},
		{"operators rule inside", func() *Module {
			o := &OperatorsRule{Operands: []*OpLine{{Body: lit("a")}}}
			return module(rule(0, "a", seq(lit("b"), o)))
		}, "operators rule inside the body"},
		{"operator level", func() *Module {
			o := &OperatorsRule{Operands: []*OpLine{{Body: lit("a")}}, Ops: []*Operator{{ID: 0, Kind: "infix", Line: &OpLine{Body: lit("+")}}}}
			return module(rule(0, "a", o))
		}, "operator 0 at level 0"},
		{"guard", func() *Module {
			c := choice(lit("a"), lit("b"))
			c.Alts[1].Guard = &First{Lit: true, Rune: 'a'}
			return module(rule(0, "a", c))
		}, "not the first set"},
		{"guarded class", func() *Module {
			c := choice(lit("a"), lit("b"))
			m := module(rule(0, "a", c))
			c.Alts[1].Guard = litGuard('b', c.Alts[1].Body.(*Lit).Exp)
			c.Alts[1].GuardedClass = true
			return m
		}, "guarded class"},
		{"guard in a terminal", func() *Module {
			c := choice(lit("a"), lit("b"))
			m := module(rule(0, "a", &Terminal{Body: c}))
			c.Alts[1].Guard = &First{Lit: true, Rune: 'b', Exp: c.Alts[1].Body.(*Lit).Exp}
			return m
		}, "terminal: guarded alternative"},
		{"stream below the top", func() *Module {
			m := module(rule(0, "a", seq(lit("b"), &Opt{Body: &Stream{Repeat: &Repeat{Max: -1, Body: lit("a")}}})))
			m.Starts = []int{0}
			return m
		}, "stream not at the top of a rule body"},
		{"stream below a label below the top", func() *Module {
			m := module(rule(0, "a", &Label{Body: seq(lit("b"), &Opt{Body: &Stream{Repeat: &Repeat{Max: -1, Body: lit("a")}}})}))
			m.Starts = []int{0}
			return m
		}, "stream not at the top of a rule body"},
		{"terminal", func() *Module {
			return module(rule(0, "a", &Terminal{Body: seq(lit("a"), &Any{})}))
		}, "terminal: Any"},
		{"unknown expectation", func() *Module {
			m := module(rule(0, "a", lit("a")))
			m.Rules[0].Body.(*Lit).Exp = 5
			return m
		}, "no expectation 5"},
		{"class not interned", func() *Module {
			m := module(rule(0, "a", class('a', 'z')))
			m.Rules[0].Body.(*ClassNode).Class = &Class{Ranges: []Range{{'a', 'z'}}}
			return m
		}, "is not the module's"},
		{"class interned twice", func() *Module {
			m := module(rule(0, "a", class('a', 'z')))
			m.Classes = append(m.Classes, m.Classes[0])
			return m
		}, "interned twice"},
		{"twin", func() *Module {
			r := rule(0, "a", lit("a"))
			r.Twin = rule(1, "a", lit("a"))
			return module(r, r.Twin)
		}, "not value-free"},
		{"untyped rule", func() *Module {
			m := module(rule(0, "a", lit("a")))
			m.Typed = true
			return m
		}, "rule a: no value type"},
		{"untyped slot", func() *Module {
			r := rule(0, "a", &Capture{Slot: 0, Name: "x", Body: lit("a")}, "x")
			r.Type = "T"
			m := module(r)
			m.Typed = true
			return m
		}, "slot x has no type"},
		{"rule ID", func() *Module {
			return module(rule(1, "a", lit("a")))
		}, "ID 1 at index 0"},
		{"rule without body", func() *Module {
			return module(rule(0, "a", nil))
		}, "rule a: no body"},
		{"start rule", func() *Module {
			m := module(rule(0, "a", lit("a")))
			m.Starts = []int{3}
			return m
		}, "start: no rule 3"},
		{"nest of a missing rule", func() *Module {
			return module(rule(0, "a", &Nest{Rule: 3, Body: lit("a")}))
		}, "no rule 3"},
		{"action finish without action", func() *Module {
			r := rule(0, "a", lit("a"))
			r.Finish = Finish{Kind: FinishAction}
			return module(r)
		}, "action finish without action"},
		{"call graph size", func() *Module {
			m := module(rule(0, "a", lit("a")))
			m.SCC = nil
			return m
		}, "call graph of 1 and 0 rules for 1 rules"},
		{"cyclic flags", func() *Module {
			m := module(rule(0, "a", &Opt{Body: &Call{Rule: 0}}))
			m.Cyclic[0] = false
			return m
		}, "cyclic [false]"},
		{"missing without literal", func() *Module {
			return module(rule(0, "a", &Missing{Lit: &Lit{}}))
		}, "missing without literal"},
		{"fresh frame of a rule with slots", func() *Module {
			r := rule(0, "a", &Capture{Slot: 0, Name: "x", Body: lit("a")}, "x")
			r.FreshFrame = true
			return module(r)
		}, "scope [x] with slots marks its frames fresh"},
		{"fresh frame of a line with slots", func() *Module {
			o := &OperatorsRule{Operands: []*OpLine{{Body: &Capture{Slot: 0, Name: "x", Body: lit("a")}, Scope: slots("x"), FreshFrame: true}}}
			return module(rule(0, "a", o))
		}, "scope [x] with slots marks its frames fresh"},
		{"fresh frame of a skip", func() *Module {
			o := &OperatorsRule{Skip: &OpLine{Body: lit(" "), FreshFrame: true}, Operands: []*OpLine{{Body: lit("a")}}}
			return module(rule(0, "a", o))
		}, "the skip line, which opens no frame, marks its frames fresh"},
		{"fresh frame of a repetition without a scope", func() *Module {
			return module(rule(0, "a", &Repeat{Max: -1, Body: lit("a"), FreshFrame: true}))
		}, "repetition without a scope of its own marks its frames fresh"},
		{"fresh frame of a repetition with slots", func() *Module {
			body := &Repeat{Max: -1, Scope: slots("x"), Body: &Capture{Slot: 0, Name: "x", Body: lit("a")}, FreshFrame: true}
			return module(rule(0, "a", body))
		}, "scope [x] with slots marks its frames fresh"},
		{"slot of an operators rule line", func() *Module {
			// The rule has the slot, but the line's own scope does not.
			o := &OperatorsRule{Operands: []*OpLine{{Body: &Capture{Slot: 0, Name: "x", Body: lit("a")}}}}
			return module(rule(0, "a", o, "x"))
		}, "slot 0 x not in scope []"},
		{"slot of a nest", func() *Module {
			// The enclosing rule has the slot x, but the Nest has the scope of rule a, which has y.
			return module(
				rule(0, "a", lit("a"), "y"),
				rule(1, "b", &Nest{Rule: 0, Body: &Capture{Slot: 0, Name: "x", Body: lit("a")}}, "x"),
			)
		}, "slot 0 x not in scope [y]"},
		{"stream in a capture below the top", func() *Module {
			stream := &Stream{Repeat: &Repeat{Max: -1, Body: lit("a")}}
			m := module(rule(0, "a", seq(lit("b"), &Opt{Body: &Capture{Slot: 0, Name: "x", Body: stream}}), "x"))
			m.Starts = []int{0}
			return m
		}, "stream not at the top of a rule body"},
		{"class expectation", func() *Module {
			m := module(rule(0, "a", class('a', 'z')))
			m.Classes[0].Exp = 99
			return m
		}, "class [a-z]: no expectation 99"},
		{"label expectation", func() *Module {
			m := module(rule(0, "a", &Label{Body: lit("a")}))
			m.Rules[0].Body.(*Label).Exp = 99
			return m
		}, "label: no expectation 99"},
		{"guard expectation", func() *Module {
			// The alternative's literal has the unknown expectation, and the guard equals its first
			// terminal, so only the expectation is wrong.
			c := choice(lit("a"), lit("b"))
			m := module(rule(0, "a", c))
			c.Alts[1].Body.(*Lit).Exp = 99
			c.Alts[1].Guard = litGuard('b', 99)
			return m
		}, "alternative 1: no expectation 99"},
		{"guarded class behind a call", func() *Module {
			// The alternative begins with a class only through a call, so a guard that consumed it
			// would not have read the class itself.
			c := choice(lit("a"), &Call{Rule: 1})
			m := module(rule(0, "a", c), rule(1, "b", class('x', 'y')))
			m.Rules[1].Policy.Rec = true
			cl := m.Rules[1].Body.(*ClassNode).Class
			body := &Fail{Steps: []FailStep{{Exp: cl.Exp, Rule: -1}}, Exps: []ExpID{cl.Exp}, Decodes: true}
			c.Alts[1].Guard = &First{Class: cl, Exp: cl.Exp, Depth: 1, Chain: true, Fail: &Fail{
				Steps: []FailStep{{Rule: 1, Body: body}}, Exps: body.Exps, Calls: 1, Depth: 1, Decodes: true}}
			c.Alts[1].GuardedClass = true
			return m
		}, "guarded class: alternative does not begin with class"},
		{"repetition minimum", func() *Module {
			return module(rule(0, "a", &Repeat{Min: -1, Max: -1, Body: lit("a")}))
		}, "repetition bounds -1, -1"},
		{"repetition maximum", func() *Module {
			return module(rule(0, "a", &Repeat{Min: 2, Max: 1, Body: lit("a")}))
		}, "repetition bounds 2, 1"},
		{"scan minimum", func() *Module {
			return module(rule(0, "a", &Scan{Min: -1, Max: -1}))
		}, "scan bounds -1, -1"},
		{"scan maximum", func() *Module {
			return module(rule(0, "a", &Scan{Min: 2, Max: 1}))
		}, "scan bounds 2, 1"},
		{"scan class", func() *Module {
			m := module(rule(0, "a", &Scan{Class: class('a', 'z').Class, Min: 0, Max: -1}))
			m.Rules[0].Body.(*Scan).Class = &Class{Ranges: []Range{{'a', 'z'}}}
			return m
		}, "is not the module's"},
		{"scan wants a value", func() *Module {
			n := &Scan{Min: 0, Max: -1}
			n.Attrs().Want = true
			return module(rule(0, "a", n))
		}, "scan wants a value"},
		{"class run without classes", func() *Module {
			return module(rule(0, "a", &ClassRun{}))
		}, "class run of 0 classes"},
		{"class run wants a value", func() *Module {
			n := &ClassRun{Classes: []*Class{class('a', 'z').Class}}
			n.Attrs().Want = true
			return module(rule(0, "a", n))
		}, "class run of 1 classes, want true"},
		{"class run class", func() *Module {
			c := &ClassRun{Classes: []*Class{class('a', 'z').Class, class('0', '9').Class}}
			m := module(rule(0, "a", c))
			c.Classes[1] = &Class{Ranges: []Range{{'0', '9'}}}
			return m
		}, "is not the module's"},
		{"terminal wants a value", func() *Module {
			n := &Terminal{Body: lit("a")}
			n.Attrs().Want = true
			return module(rule(0, "a", n))
		}, "terminal wants a value"},
		{"value in negative lookahead", func() *Module {
			body := lit("a")
			body.Attrs().Want = true
			return module(rule(0, "a", &Look{Neg: true, Body: body}))
		}, "the body of negative lookahead wants a value"},
		{"value in recovery skip", func() *Module {
			skip := lit("a")
			skip.Attrs().Want = true
			return module(rule(0, "a", &Recover{Body: lit("b"), Skip: skip}))
		}, "the body of recovery skip wants a value"},
		{"capture in drop", func() *Module {
			return module(rule(0, "a", &Drop{Body: &Capture{Slot: 0, Name: "x", Body: lit("a")}}, "x"))
		}, "inside drop"},
		{"untyped action expression", func() *Module {
			r := rule(0, "a", lit("a"))
			r.Type = "T"
			r.Finish = Finish{Kind: FinishAction, Action: &Const{Value: 1}}
			m := module(r)
			m.Typed = true
			return m
		}, "action expression 1 has no type"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			m := c.mod()
			// Analyze requires valid rule references, rule IDs and class runs.
			if !strings.Contains(c.want, "no rule") && !strings.Contains(c.want, "at index") && !strings.Contains(c.want, "class run of 0") {
				Analyze(m)
			}
			err := Verify(m)
			if err == nil || !strings.Contains(err.Error(), c.want) {
				t.Fatalf("Verify: %v, want an error containing %q", err, c.want)
			}
		})
	}
}

// TestVerifyAcceptsStreamInLabeledSequence checks that a stream in a sequence that a label wraps, or in
// a sequence nested in a label, or in captures and labels at such a place, is at the top of a rule
// body, as in the grammar, whether or not the rule is a start rule. Only in a start rule does the stream have the Commit effect.
func TestVerifyAcceptsStreamInLabeledSequence(t *testing.T) {
	stream := func() *Stream { return &Stream{Repeat: &Repeat{Max: -1, Body: lit("a")}} }
	for name, body := range map[string]func() Node{
		"stream":                    func() Node { return stream() },
		"label around the sequence": func() Node { return &Label{Body: seq(stream(), lit("!"))} },
		"label around the stream":   func() Node { return seq(&Label{Body: stream()}, lit("!")) },
		"nested labeled sequence":   func() Node { return seq(&Label{Body: seq(lit("b"), stream())}, lit("!")) },
		"capture as the body":       func() Node { return &Capture{Slot: 0, Name: "x", Body: stream()} },
		"capture of a capture": func() Node {
			return seq(&Capture{Slot: 0, Name: "x", Body: &Capture{Slot: 1, Name: "y", Body: stream()}})
		},
		"label in a capture": func() Node { return seq(&Capture{Slot: 0, Name: "x", Body: &Label{Body: stream()}}, lit("!")) },
	} {
		for _, start := range []bool{true, false} {
			m := module(rule(0, "a", body(), "x", "y"))
			if start {
				m.Starts = []int{0}
			}
			Analyze(m)
			if err := Verify(m); err != nil {
				t.Errorf("%s, start %v: %v", name, start, err)
			}
			if got := m.Rules[0].Body.Attrs().Eff.Set&EffCommit != 0; got != start {
				t.Errorf("%s, start %v: commit %v", name, start, got)
			}
		}
	}
}

func TestVerifyAccepts(t *testing.T) {
	c := choice(seq(class('a', 'z'), lit("x")), lit("1"))
	stream := &Stream{Repeat: &Repeat{Max: -1, Body: &Call{Rule: 0}}}
	m := module(rule(0, "a", c), rule(1, "s", seq(lit("s"), &Capture{Slot: 0, Name: "x", Body: stream}), "x"))
	m.Starts = []int{1}
	Analyze(m)
	for _, a := range c.Alts {
		a.Guard = a.Body.Attrs().First
	}
	c.Alts[0].GuardedClass = true
	if err := Verify(m); err != nil {
		t.Fatal(err)
	}
	// Scopes without slots may have frames of their own: a rule's, an Operators Rule line's and a
	// repetition element's.
	o := &OperatorsRule{Operands: []*OpLine{{Body: lit("a"), FreshFrame: true}}}
	fresh := module(rule(0, "a", o), rule(1, "b", &Repeat{Max: -1, Scope: []Slot{}, Body: lit("b"), FreshFrame: true}))
	fresh.Rules[1].FreshFrame = true
	Analyze(fresh)
	if err := Verify(fresh); err != nil {
		t.Fatalf("fresh frames: %v", err)
	}
	// The same module, typed.
	m.Typed = true
	for _, r := range m.Rules {
		r.Type = "T"
		for i := range r.Scope {
			r.Scope[i].Type = "T"
		}
	}
	if err := Verify(m); err != nil {
		t.Fatal(err)
	}
}

func TestPrint(t *testing.T) {
	r := rule(0, "a", seq(&Capture{Slot: 0, Name: "x", Body: lit("a")}, &Opt{Body: &Cut{}}), "x")
	r.Finish = Finish{Kind: FinishAction, Action: &Builtin{Func: "text", Args: []ActionExpr{&SlotRef{Slot: 0, Name: "x"}}}}
	m := analyzed(t, module(r))
	got := Print(m, true)
	want := `rule 0 a want scope=[x] => text($0:x)
  seq [first='a' consume,fail,expect,capture[0]]
    capture 0 x [first='a' consume,fail,expect,capture[0]]
      lit "a" [first='a' consume,fail,expect]
    opt [nullable]
      cut [nullable cut]
`
	if got != want {
		t.Errorf("Print:\n%s\nwant:\n%s", got, want)
	}
}

// TestCheckAttributes checks that CheckAttributes accepts the attributes that Analyze computes,
// rejects each attribute that differs from them, naming the rule, and never writes the module: for a
// module that was never numbered, one that was (the nodes are found by ID), and one in which two
// nodes have one ID.
func TestCheckAttributes(t *testing.T) {
	for _, number := range []struct {
		name string
		f    func(m *Module)
	}{
		{"unnumbered", func(*Module) {}},
		{"numbered", Number},
		{"shared ID", func(m *Module) {
			Number(m)
			m.Rules[2].Body.(*Seq).Items[1].Attrs().ID = m.Rules[0].Body.Attrs().ID
		}},
	} {
		t.Run(number.name, func(t *testing.T) { checkAttributes(t, number.f) })
	}
}

func checkAttributes(t *testing.T, number func(m *Module)) {
	digit := class('0', '9')
	capture := &Capture{Slot: 0, Name: "x", Body: &Text{Body: seq(lit("ab"), &Call{Rule: 2})}}
	m := module(
		rule(0, "a", capture, "x"),
		rule(1, "b", &Opt{Body: &Call{Rule: 2}}),
		rule(2, "c", seq(&Drop{Body: digit}, lit("q"))),
		rule(3, "l", choice(seq(&Call{Rule: 3}, lit("x")), lit("y"))),
	)
	m.Rules[3].Policy.Leader = true
	number(m)
	attrs := func() []Attrs {
		var as []Attrs
		for _, r := range m.Rules {
			Walk(r.Body, func(n Node) {
				a := *n.Attrs()
				if a.First != nil {
					f := *a.First
					a.First = &f
				}
				as = append(as, a)
			})
		}
		return as
	}
	same := func(x, y []Attrs) bool {
		return slices.EqualFunc(x, y, func(a, b Attrs) bool {
			return a.Nullable == b.Nullable && a.NullableIns == b.NullableIns && sameEffects(a.Eff, b.Eff) && sameFirst(a.First, b.First)
		})
	}

	before := attrs()
	if err := CheckAttributes(m); err == nil {
		t.Error("CheckAttributes accepted a module whose attributes were never computed")
	}
	if !same(before, attrs()) {
		t.Error("CheckAttributes wrote the attributes of the module")
	}
	analyzed(t, m)
	if err := CheckAttributes(m); err != nil {
		t.Fatalf("CheckAttributes after Analyze: %v", err)
	}
	analyzedAttrs := attrs()
	if err := CheckAttributes(m); err != nil || !same(analyzedAttrs, attrs()) {
		t.Errorf("CheckAttributes changed an analyzed module or rejected it: %v", err)
	}

	for _, c := range []struct {
		name   string
		node   Node
		change func(a *Attrs)
		want   string
	}{
		{"nullable", m.Rules[1].Body, func(a *Attrs) { a.Nullable = !a.Nullable }, "rule b: "},
		{"nullable-ins", m.Rules[1].Body, func(a *Attrs) { a.NullableIns = !a.NullableIns }, "rule b: "},
		{"effects", m.Rules[2].Body, func(a *Attrs) { a.Eff.Set ^= EffRaise }, "rule c: "},
		{"slots", capture, func(a *Attrs) { a.Eff.Slots = append([]int{1}, a.Eff.Slots...) }, "rule a: "},
		{"first", m.Rules[2].Body, func(a *Attrs) { a.First = nil }, "rule c: node"},
		{"first depth", m.Rules[0].Body, func(a *Attrs) { f := *a.First; f.Depth++; a.First = &f }, "rule a: node"},
	} {
		at := c.node.Attrs()
		saved := *at
		c.change(at)
		err := CheckAttributes(m)
		*at = saved
		if err == nil || !strings.HasPrefix(err.Error(), c.want) {
			t.Errorf("%s changed: CheckAttributes = %v, want an error starting %q", c.name, err, c.want)
		}
	}
	if err := CheckAttributes(m); err != nil {
		t.Errorf("CheckAttributes after the changes were undone: %v", err)
	}
}

// litGuard returns the First of an alternative that is the literal of one ASCII character r
// recording exp: the guard that Analyze gives it.
func litGuard(r rune, exp ExpID) *First {
	return &First{Lit: true, Rune: r, Exp: exp, Chain: true,
		Fail: &Fail{Steps: []FailStep{{Exp: exp, Rule: -1}}, Exps: []ExpID{exp}, Lits: []rune{r}}}
}

// The failure summary records what its terminals examine at the position: the first characters of
// literals that compare bytes, or that a terminal decodes the character (record 095).
func TestAnalyzeFirstExamined(t *testing.T) {
	m := analyzed(t, module(
		rule(0, "lits", choice(lit("ab"), lit("éx"), lit("a"))),
		rule(1, "class", choice(lit("a"), class('x', 'y'))),
		rule(2, "call", seq(&Call{Rule: 0}, lit("z"))),
		rule(3, "replacement", lit("�a")),
		rule(4, "any", choice(lit("q"), &Any{})),
	))
	for _, c := range []struct {
		rule    int
		decodes bool
		lits    []rune
	}{
		{0, false, []rune{'a', 'é'}},
		{1, true, []rune{'a'}},
		{2, false, []rune{'a', 'é'}},
		{3, true, nil},
		{4, true, []rune{'q'}},
	} {
		f := m.Rules[c.rule].Body.Attrs().First
		if f == nil {
			t.Errorf("rule %s: no first", m.Rules[c.rule].Name)
			continue
		}
		if f.Fail.Decodes != c.decodes || !slices.Equal(f.Fail.Lits, c.lits) {
			t.Errorf("rule %s: decodes=%v lits=%q, want %v %q", m.Rules[c.rule].Name, f.Fail.Decodes, f.Fail.Lits, c.decodes, c.lits)
		}
	}
	// A call's body carries the summary of its own terminals.
	f := m.Rules[2].Body.Attrs().First
	if body := f.Fail.Steps[0].Body; f.Fail.Steps[0].Rule != 0 || body.Decodes || !slices.Equal(body.Lits, []rune{'a', 'é'}) {
		t.Errorf("rule call: step %+v", f.Fail.Steps[0])
	}
}

// A summary takes the capture frames that the evaluation takes on its fixed path: the element frame of
// a repetition with a scope of its own, before the element's events, and the body frame of a rule with
// a scope, which marks the failure as taking frames.
func TestAnalyzeFirstFrames(t *testing.T) {
	// elems = (x:"a")* "b" (each element has the scope [x]);  scoped = x:"c" (scope [x]);
	// calls = scoped;  plain = "d" "e"
	elems := &Repeat{Max: -1, Scope: slots("x"), Body: &Capture{Slot: 0, Name: "x", Body: lit("a")}}
	m := analyzed(t, module(
		rule(0, "elems", seq(elems, lit("b"))),
		rule(1, "scoped", &Capture{Slot: 0, Name: "x", Body: lit("c")}, "x"),
		rule(2, "calls", &Call{Rule: 1}),
		rule(3, "plain", seq(lit("d"), lit("e"))),
	))
	f := m.Rules[0].Body.Attrs().First
	if f == nil || !f.Fail.Frames || len(f.Fail.Steps) != 3 || f.Fail.Steps[0].Frame == nil ||
		*f.Fail.Steps[0].Frame != (FrameTake{Slots: 1}) || f.Fail.Steps[1].Frame != nil || f.Fail.Steps[2].Frame != nil {
		t.Fatalf("elems: first %+v", f)
	}
	if f.Chain {
		t.Errorf("elems: a failure that takes a frame first is no chain")
	}
	if f := m.Rules[2].Body.Attrs().First; f == nil || !f.Fail.Frames || len(f.Fail.Steps) != 1 || f.Fail.Steps[0].Rule != 1 {
		t.Errorf("calls: first %+v, want the call of a rule with a scope, taking frames", f)
	}
	if f := m.Rules[3].Body.Attrs().First; f == nil || f.Fail.Frames {
		t.Errorf("plain: first %+v, want no frames", f)
	}
}
