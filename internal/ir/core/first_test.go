package core

import (
	"strings"
	"testing"
)

// wanted marks n as building its value (Attrs.Want) and returns it.
func wanted[N Node](n N) N {
	n.Attrs().Want = true
	return n
}

// TestAnalyzeFirstTable pins the outcome of each kind of node, as the first set and failure summary
// of the body of rule 0 (FirstString, FailString), or "none" where the body has no First.
func TestAnalyzeFirstTable(t *testing.T) {
	ab := func() *Lit { return lit("ab") }
	cases := []struct {
		name  string
		rules []*Rule
		setup func(m *Module)
		want  string
	}{
		{"literal", []*Rule{rule(0, "r", ab())}, nil, `'a' fail="ab" calls=0 depth=0 lits="a"`},
		{"folded literal", []*Rule{rule(0, "r", &Lit{Text: "ab", Fold: true})}, nil, `'a'i fail="ab" calls=0 depth=0 lits="a"`},
		{"class", []*Rule{rule(0, "r", class('0', '9'))}, nil, `[0-9] fail=[0-9] calls=0 depth=0 decodes`},
		{"class run", []*Rule{rule(0, "r", &ClassRun{Classes: []*Class{{Ranges: []Range{{'a', 'b'}}}}})}, nil,
			`[a-b] fail=[a-b] calls=0 depth=0 decodes`},
		{"empty literal then literal", []*Rule{rule(0, "r", seq(lit(""), ab()))}, nil, `'a' fail="ab" calls=0 depth=0 lits="a"`},
		{"option then literal", []*Rule{rule(0, "r", seq(&Opt{Body: lit("x")}, ab()))}, nil,
			`[ax] fail="x" "ab" calls=0 depth=0 lits="ax"`},
		{"choice", []*Rule{rule(0, "r", choice(lit("x"), ab()))}, nil, `[ax] fail="x" "ab" calls=0 depth=0 lits="ax"`},
		{"choice that succeeds", []*Rule{rule(0, "r", choice(lit("x"), lit("")))}, nil, "none"},
		{"option", []*Rule{rule(0, "r", &Opt{Body: ab()})}, nil, "none"},
		{"repetition of one or more", []*Rule{rule(0, "r", &Repeat{Min: 1, Max: -1, Body: ab()})}, nil,
			`'a' fail="ab" calls=0 depth=0 lits="a"`},
		{"repetition of none", []*Rule{rule(0, "r", seq(&Repeat{Max: 0, Body: lit("x")}, ab()))}, nil,
			`'a' fail="ab" calls=0 depth=0 lits="a"`},
		{"repetition that can be empty", []*Rule{rule(0, "r", seq(&Repeat{Max: -1, Body: lit("x")}, ab()))}, nil,
			`[ax] fail="x" "ab" calls=0 depth=0 lits="ax"`},
		{"scan that can be empty", []*Rule{rule(0, "r", seq(&Scan{Max: -1, Class: &Class{Ranges: []Range{{'x', 'x'}}}}, ab()))}, nil,
			`[ax] fail=[x] "ab" calls=0 depth=0 decodes lits="a"`},
		{"any", []*Rule{rule(0, "r", seq(lit("q"), &Any{}))}, nil, `'q' fail="q" calls=0 depth=0 lits="q"`},
		{"discard and terminal region", []*Rule{rule(0, "r", &Drop{Body: &Terminal{Body: ab()}})}, nil,
			`'a' fail="ab" calls=0 depth=0 lits="a"`},
		{"capture of a failure", []*Rule{rule(0, "r", &Capture{Slot: 0, Name: "x", Body: ab()}, "x")}, nil,
			`'a' fail="ab" calls=0 depth=0 lits="a"`},
		{"call", []*Rule{rule(0, "r", &Call{Rule: 1}), rule(1, "s", ab())}, nil, `'a' fail=s("ab") calls=1 depth=0 lits="a"`},
		{"calls of one rule", []*Rule{rule(0, "r", seq(&Opt{Body: &Call{Rule: 1}}, &Call{Rule: 1})), rule(1, "s", ab())}, nil,
			`'a' fail=s("ab") s calls=2 depth=0 lits="a"`},
		{"memoized call", []*Rule{rule(0, "r", &Call{Rule: 1}), rule(1, "s", ab())},
			func(m *Module) { m.Rules[1].Policy.Memo = true }, `'a' fail=s("ab") calls=1 depth=0 memo docmemo lits="a"`},
		{"call memoized in Documents", []*Rule{rule(0, "r", &Call{Rule: 1}), rule(1, "s", ab())},
			func(m *Module) { m.Rules[1].Policy.Memo, m.Rules[1].Policy.Transient = true, true },
			`'a' fail=s("ab") calls=1 depth=0 docmemo lits="a"`},
		{"element frame", []*Rule{rule(0, "r", &Repeat{Min: 1, Max: -1, Scope: slots("x"), Body: &Capture{Slot: 0, Name: "x", Body: ab()}})}, nil,
			`'a' fail=frame(1) "ab" calls=0 depth=0 frames lits="a"`},
		{"fresh element frame", []*Rule{rule(0, "r", &Repeat{Min: 1, Max: -1, Scope: []Slot{}, FreshFrame: true, Body: ab()})}, nil,
			`'a' fail=frame(0 fresh) "ab" calls=0 depth=0 frames lits="a"`},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			m := module(c.rules...)
			if c.setup != nil {
				c.setup(m)
			}
			analyzed(t, m)
			got := "none"
			if f := m.Rules[0].Body.Attrs().First; f != nil {
				got = FirstString(m, f) + " fail=" + FailString(m, f.Fail)
			}
			if got != c.want {
				t.Errorf("got  %s\nwant %s", got, c.want)
			}
		})
	}
}

// TestAnalyzeFirstExclusions pins the nodes that end a First: each body has none.
func TestAnalyzeFirstExclusions(t *testing.T) {
	cls := &Class{Ranges: []Range{{'x', 'x'}}}
	cases := []struct {
		name  string
		rules []*Rule
		setup func(m *Module)
	}{
		{"repetition site", []*Rule{rule(0, "r", &Repeat{Min: 1, Max: -1, Site: 1, Body: lit("a")})}, nil},
		{"repetition run site", []*Rule{rule(0, "r", &Repeat{Min: 1, Max: -1, Run: 1, Body: lit("a")})}, nil},
		{"repetition scan site", []*Rule{rule(0, "r", &Repeat{Min: 1, Max: -1, ScanSite: 1, Body: class('a', 'a')})}, nil},
		{"scan site", []*Rule{rule(0, "r", &Scan{Min: 1, Max: -1, Site: 1, Class: cls})}, nil},
		{"call with a level", []*Rule{rule(0, "r", &Call{Rule: 1, Level: 1}), rule(1, "s", lit("a"))}, nil},
		{"call of a leader", []*Rule{rule(0, "r", &Call{Rule: 1}), rule(1, "s", lit("a"))},
			func(m *Module) { m.Rules[1].Policy.Leader = true }},
		{"inlined call", []*Rule{rule(0, "r", &Nest{Rule: 1, Body: lit("a")}), rule(1, "s", lit("a"))}, nil},
		{"option that cannot fail", []*Rule{rule(0, "r", seq(&Opt{Body: lit("")}, lit("a")))}, nil},
		// A success on the way that builds a value or writes a capture takes storage that the failure
		// does not give back.
		{"building empty literal", []*Rule{rule(0, "r", seq(wanted(lit("")), lit("a")))}, nil},
		{"building repetition of none", []*Rule{rule(0, "r", seq(wanted(&Repeat{Max: -1, Body: lit("x")}), lit("a")))}, nil},
		{"building sequence after its first item", []*Rule{rule(0, "r", wanted(seq(&Opt{Body: lit("x")}, lit("a"))))}, nil},
		{"capture of a success", []*Rule{rule(0, "r", seq(&Capture{Slot: 0, Name: "x", Body: &Opt{Body: lit("x")}}, lit("a")), "x")}, nil},
		{"building text of a success", []*Rule{rule(0, "r", seq(wanted(&Text{Body: &Opt{Body: lit("x")}}), lit("a")))}, nil},
		{"call of a storing body", []*Rule{rule(0, "r", &Call{Rule: 1}), rule(1, "s", seq(wanted(lit("")), lit("a")))}, nil},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			m := module(c.rules...)
			if c.setup != nil {
				c.setup(m)
			}
			analyzed(t, m)
			if f := m.Rules[0].Body.Attrs().First; f != nil {
				t.Errorf("first %s fail=%s, want none", FirstString(m, f), FailString(m, f.Fail))
			}
		})
	}
	// A building sequence whose first item fails takes nothing: backends take its storage once the
	// first item succeeds.
	m := analyzed(t, module(rule(0, "r", wanted(seq(lit("a"), lit("b"))))))
	if m.Rules[0].Body.Attrs().First == nil {
		t.Errorf("building sequence that fails at its first item: no first")
	}
}

// The depth of a failure is the peak of the nesting of calls of recursive rules, not their sum.
func TestAnalyzeFirstDepthPeak(t *testing.T) {
	// r = s? t;  s = "x" / s "y" (recursive);  t = "a" / t "b" (recursive)
	m := module(
		rule(0, "r", seq(&Opt{Body: &Call{Rule: 1}}, &Call{Rule: 2})),
		rule(1, "s", lit("x")),
		rule(2, "t", lit("a")),
	)
	m.Rules[1].Policy.Rec, m.Rules[2].Policy.Rec = true, true
	analyzed(t, m)
	f := m.Rules[0].Body.Attrs().First
	if f == nil || f.Fail.Depth != 1 || f.Depth != 1 {
		t.Fatalf("first %+v, want depth 1", f)
	}
	// Nested: u = r, a recursive rule around r, nests one more.
	m = module(
		rule(0, "u", &Call{Rule: 1}),
		rule(1, "r", seq(&Opt{Body: &Call{Rule: 2}}, &Call{Rule: 3})),
		rule(2, "s", lit("x")),
		rule(3, "t", lit("a")),
	)
	m.Rules[1].Policy.Rec, m.Rules[2].Policy.Rec, m.Rules[3].Policy.Rec = true, true, true
	analyzed(t, m)
	if f := m.Rules[0].Body.Attrs().First; f == nil || f.Fail.Depth != 2 {
		t.Fatalf("nested: first %+v, want depth 2", f)
	}
}

// The calls of a failure can grow exponentially with the rules; past maxCalls the failure has no
// First instead of an overflowing count.
func TestAnalyzeFirstCallsBound(t *testing.T) {
	// r_i = r_{i+1}? r_{i+1}, and the last rule "x": a call of r_i makes 2^(n-i+1)-1 calls.
	chain := func(n int) *Module {
		var rules []*Rule
		for i := range n {
			rules = append(rules, rule(i, "r"+strings.Repeat("'", i), seq(&Opt{Body: &Call{Rule: i + 1}}, &Call{Rule: i + 1})))
		}
		rules = append(rules, rule(n, "x", lit("x")))
		return analyzed(t, module(rules...))
	}
	m := chain(4)
	if f := m.Rules[0].Body.Attrs().First; f == nil || f.Fail.Calls != 30 {
		t.Fatalf("4 levels: first %+v, want 30 calls", f)
	}
	m = chain(40)
	if f := m.Rules[0].Body.Attrs().First; f != nil {
		t.Errorf("40 levels: first with %d calls, want none", f.Fail.Calls)
	}
}

// sameFail compares the bodies of the calls, not only the rules they call.
func TestSameFailComparesBodies(t *testing.T) {
	body := func(e ExpID) *Fail { return &Fail{Steps: []FailStep{{Exp: e, Rule: -1}}, Exps: []ExpID{e}} }
	outer := func(e ExpID) *Fail {
		return &Fail{Steps: []FailStep{{Rule: 3, Body: body(e)}}, Exps: []ExpID{e}, Calls: 1}
	}
	if !sameFail(outer(1), outer(1)) {
		t.Errorf("equal failures differ")
	}
	x, y := outer(1), outer(1)
	y.Steps[0].Body.Steps[0].Exp = 2
	if sameFail(x, y) {
		t.Errorf("failures whose call bodies differ compare equal")
	}
}

// The verifier recomputes First from the module: a First left stale by a change to the module, or
// changed by hand, is rejected.
func TestCheckAttributesRejectsStaleFirst(t *testing.T) {
	rep := &Repeat{Min: 1, Max: -1, Body: lit("a")}
	m := analyzed(t, module(rule(0, "r", rep)))
	rep.Site = 1 // a site numbered after the analysis
	if err := CheckAttributes(m); err == nil || !strings.Contains(err.Error(), "first") {
		t.Errorf("site numbered after Analyze: %v, want a stale first", err)
	}
	m = analyzed(t, module(rule(0, "r", &Call{Rule: 1}), rule(1, "s", lit("a"))))
	m.Rules[0].Body.Attrs().First.Fail.Steps[0].Body.Exps = []ExpID{7}
	if err := CheckAttributes(m); err == nil || !strings.Contains(err.Error(), "first") {
		t.Errorf("summary changed in a call's body: %v, want a stale first", err)
	}
}
