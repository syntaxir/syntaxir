package libgo

import (
	"reflect"
	"slices"
	"testing"

	sxirinput "syntaxir.dev/sxir/pkg/runtime/input"
)

// guardState returns a parser over in at pos with the nesting depth and limit, which records
// expectations.
func guardState(in string, pos, depth, limit int) *Parser {
	t := &TParser{Parser: &Parser{unit: sxirinput.CodePoints, Expectations: true}}
	t.setSource(in, sxirinput.CodePoints)
	t.Pos, t.Depth, t.MaxDepth = pos, depth, limit
	return t.Parser
}

// sameRecord checks that two parsers hold the same expectations at the same farthest position.
func sameRecord(t *testing.T, name string, got, want *Parser) {
	t.Helper()
	if got.farthest != want.farthest || !slices.Equal(got.exp, want.exp) {
		t.Errorf("%s: farthest %d, expectations %v; the printed form has %d, %v", name, got.farthest, got.exp, want.farthest, want.exp)
	}
}

// TestGuardRunes checks GuardRunes against the guard that the generated code prints in full without
// the setting guard-helpers: the condition, the expectation at the position and the nesting limit.
func TestGuardRunes(t *testing.T) {
	for _, more := range []bool{false, true} {
		for _, ch := range []rune{'a', 'A', 'b', 0} {
			for _, depth := range []int{0, 1, 2} {
				for _, limit := range []int{0, 1, 2, 3} {
					for _, rec := range []int{0, 1} {
						got, want := guardState("xyz", 2, rec, limit), guardState("xyz", 2, rec, limit)
						failed := !(more && (ch == 'a' || ch == 'A')) && want.Depth+depth <= want.MaxDepth
						if failed {
							want.Expect(want.Pos, 7)
						}
						if r := got.GuardRunes(more, ch, 'a', 'A', depth, 7); r != failed {
							t.Errorf("GuardRunes(%v, %q, depth %d, limit %d, at %d) = %v, want %v", more, ch, depth, limit, rec, r, failed)
						}
						sameRecord(t, "GuardRunes", got, want)
					}
				}
			}
		}
	}
	// One character: a and b are equal.
	if !guardState("xyz", 1, 0, 9).GuardRunes(true, 'q', 'z', 'z', 0, 3) || guardState("xyz", 1, 0, 9).GuardRunes(true, 'z', 'z', 'z', 0, 3) {
		t.Error("a guard on one character")
	}
}

// TestRejectRunes checks RejectRunes against the printed test of a class of one or two characters.
func TestRejectRunes(t *testing.T) {
	for _, more := range []bool{false, true} {
		for _, ch := range []rune{'a', 'A', 'b', 0} {
			for _, negated := range []bool{false, true} {
				got, want := guardState("xyz", 1, 0, 9), guardState("xyz", 1, 0, 9)
				in := ch == 'a' || ch == 'A'
				rejected := !more || (!in) != negated
				if rejected {
					want.Expect(want.Pos, 5)
				}
				if r := got.RejectRunes(more, ch, 'a', 'A', negated, 5); r != rejected {
					t.Errorf("RejectRunes(%v, %q, negated %v) = %v, want %v", more, ch, negated, r, rejected)
				}
				sameRecord(t, "RejectRunes", got, want)
			}
		}
	}
}

// TestGuardCharOrdinary checks GuardCharOrdinary against HasCharOrdinary and the nesting limit, for an
// ASCII character, a folded one and a multi-byte one.
func TestGuardCharOrdinary(t *testing.T) {
	for _, in := range []string{"", "a", "A", "é", "b"} {
		for _, want := range []rune{'a', 'é'} {
			for _, fold := range []bool{false, true} {
				for _, limit := range []int{0, 1} {
					got, ref := guardState(in, 0, 0, limit), guardState(in, 0, 0, limit)
					failed := !ref.HasCharOrdinary(want, fold) && ref.Depth+1 <= ref.MaxDepth
					if failed {
						ref.Expect(ref.Pos, 9)
					}
					if r := got.GuardCharOrdinary(want, fold, 1, 9); r != failed {
						t.Errorf("GuardCharOrdinary(%q, %q, %v, limit %d) = %v, want %v", in, want, fold, limit, r, failed)
					}
					sameRecord(t, "GuardCharOrdinary", got, ref)
				}
			}
		}
	}
}

// constructionState returns a typed parser over in whose position is at.
func constructionState(in string, at int) *TParser {
	t := &TParser{Parser: &Parser{g: &grammar{}, unit: sxirinput.CodePoints}}
	t.setSource(in, sxirinput.CodePoints)
	t.Pos = at
	return t
}

// TestUseCtxFrom checks UseCtxFrom against the composite literal that the generated code prints in full
// without the setting construction-helpers, which UseCtx places: the same context, in the parser.
func TestUseCtxFrom(t *testing.T) {
	for _, created := range []int{0, 2} {
		got, want := constructionState("abcdef", 4), constructionState("abcdef", 4)
		got.Created, want.Created = make([]TVal, created), make([]TVal, created)
		c := got.UseCtxFrom(1)
		w := want.UseCtx(TActCtx{P: want, Start: 1, End: want.Pos, Cbase: len(want.Created)})
		if c != &got.ac || c.Start != w.Start || c.End != w.End || c.Cbase != w.Cbase || c.P != got || c.F != w.F || c.conv != w.conv {
			t.Errorf("UseCtxFrom with %d created = %+v, want %+v", created, *c, *w)
		}
		if c.Start != 1 || c.End != 4 || c.Cbase != created {
			t.Errorf("UseCtxFrom = start %d end %d base %d, want 1, 4, %d", c.Start, c.End, c.Cbase, created)
		}
	}
}

// TestNewMatchText checks each form of NewMatchText against the NewMatch form it replaces, given the
// text of the input up to the position.
func TestNewMatchText(t *testing.T) {
	for _, in := range []string{"abcdef", "añb日c"} {
		for _, start := range []int{0, 1, 3} {
			got, want := constructionState(in, 4), constructionState(in, 4)
			text := want.Text(start, want.Pos)
			a, b := got.NewMatchText(start), want.NewMatch(start, want.Pos, text, true)
			if *a != *b {
				t.Errorf("NewMatchText(%d) over %q = %+v, want %+v", start, in, *a, *b)
			}
			a, b = got.NewMatchOrdinaryText(start), want.NewMatchOrdinary(start, want.Pos, text, true)
			if *a != *b {
				t.Errorf("NewMatchOrdinaryText(%d) over %q = %+v, want %+v", start, in, *a, *b)
			}
			av, bv := got.NewMatchTextV(start), want.NewMatchV(start, want.Pos, text, true)
			if *av != *bv {
				t.Errorf("NewMatchTextV(%d) over %q = %+v, want %+v", start, in, *av, *bv)
			}
			av, bv = got.NewMatchOrdinaryTextV(start), want.NewMatchOrdinaryV(start, want.Pos, text, true)
			if *av != *bv {
				t.Errorf("NewMatchOrdinaryTextV(%d) over %q = %+v, want %+v", start, in, *av, *bv)
			}
		}
	}
}

// TestRuleValue checks RuleValue against the two steps that the generated code prints in full without
// the setting construction-helpers: the value is that of ScopeValue, and a node is no longer fresh.
func TestRuleValue(t *testing.T) {
	fresh := func(p *TParser) TVal { return p.NewMatch(1, 4, "bcd", true) }
	for _, tc := range []struct {
		name string
		s    Shaper
		v    func(p *TParser) any
		node bool
	}{
		{"one element", Shaper{K: 1}, func(p *TParser) any { return fresh(p) }, true},
		{"the element of a tuple", Shaper{Elems: true, K: 1}, func(p *TParser) any { return p.NewNode("tuple", 1, 4, []any{fresh(p)}) }, true},
		{"a tuple", Shaper{Tuple: true, Elems: true, K: 2}, func(p *TParser) any { return p.NewNode("tuple", 1, 4, []any{fresh(p), fresh(p)}) }, true},
		{"no value", Shaper{K: 1}, func(*TParser) any { return nil }, false},
		{"no node", Shaper{K: 1}, func(*TParser) any { return 7 }, false},
	} {
		got, want := constructionState("abcdef", 4), constructionState("abcdef", 4)
		g, w := got.RuleValue(tc.s, tc.v(got), 1), want.ScopeValue(tc.s, tc.v(want), 1)
		n := AsTval(w)
		if (n != nil) != tc.node {
			t.Fatalf("%s: ScopeValue = %v", tc.name, w)
		}
		if n != nil {
			if !n.TFresh() {
				t.Fatalf("%s: the value is not fresh before the rule ends, so the case shows nothing", tc.name)
			}
			n.TSetFresh(false)
		}
		if !reflect.DeepEqual(g, w) {
			t.Errorf("%s: RuleValue = %#v, want %#v", tc.name, g, w)
		}
	}
}
