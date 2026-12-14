package types

import (
	"fmt"
	"math/rand/v2"
	"reflect"
	"slices"
	"testing"
)

// vjoinReference is Vjoin as it was written when duplicates were found by printing every type with
// fmt: the specification that the faster Vjoin must keep. A duplicate gives the capture types of its
// node types to the type it duplicates (mergeCapTypes). The empty list type []_|_ below another
// type is removed after the duplicates, by the same rule as in Vjoin.
func vjoinReference(ts ...Ty) Ty {
	var alts []Ty
	seen := map[string]int{}
	optional := false
	var add func(t Ty)
	add = func(t Ty) {
		switch u := t.(type) {
		case JoinTy:
			for _, a := range u.Alts {
				add(a)
			}
			return
		case OptTy:
			optional = true
			add(u.Elem)
			return
		case BasicTy:
			if u == TyNil {
				optional = true
				return
			}
		}
		if t == nil || t == TyBottom {
			return
		}
		key := fmt.Sprintf("%T %s", t, t)
		if i, ok := seen[key]; ok {
			alts[i] = mergeCapTypes(alts[i], t)
			return
		}
		seen[key] = len(alts)
		alts = append(alts, t)
	}
	for _, t := range ts {
		add(t)
	}
	if slices.Contains(alts, Ty(TyAny)) {
		return TyAny
	}
	if slices.Contains(alts, Ty(TyTop)) {
		return TyTop
	}
	if len(alts) > 1 {
		alts = dropEmptyBelow(alts)
	}
	if optional {
		if len(alts) == 0 {
			return TyNil // *_|_
		}
		return OptTy{vjoinReference(alts...)}
	}
	switch len(alts) {
	case 0:
		return TyBottom
	case 1:
		return alts[0]
	}
	return JoinTy{alts}
}

// randomTy returns a random type of at most the given depth. The types are drawn from a few names
// so that duplicates, and types that differ only where their text does not show it, are common.
func randomTy(r *rand.Rand, depth int) Ty {
	leaves := []Ty{TyString, TyTop, TyBottom, TyAny, TyNil, TyNode, TyErr, TyMissing,
		NamedTy{"P", 's'}, NamedTy{"Q", 's'}, RuleTy{"P"}, RuleTy{"Q"}, TyStringNode, nil}
	if depth == 0 || r.IntN(4) == 0 {
		return leaves[r.IntN(len(leaves))]
	}
	list := func(max int) []Ty {
		out := make([]Ty, r.IntN(max+1))
		for i := range out {
			out[i] = randomTy(r, depth-1)
		}
		return out
	}
	switch r.IntN(8) {
	case 0:
		return TupleTy{list(3)}
	case 1:
		var caps []CapIndex
		for i := range r.IntN(3) {
			caps = append(caps, CapIndex{Name: string(rune('a' + r.IntN(2))), Paths: [][]int{{i, r.IntN(2)}}, Side: r.IntN(2) == 0,
				T: randomTy(r, depth-1), Maybe: r.IntN(2) == 0})
		}
		n := NodeTy{Value: randomTy(r, depth-1), Caps: caps}
		if r.IntN(5) == 0 {
			n.Name = "N"
		}
		if n.Value == nil {
			n.Value = TyTop
		}
		return n
	case 2:
		return JoinTy{list(3)}
	case 3:
		return OptTy{randomTy(r, depth-1)}
	case 4:
		return ListTy{randomTy(r, depth-1)}
	case 5:
		return RecordTy{map[string]Ty{"x": TyString, "y": randomTy(r, depth-1)}}
	case 6:
		return NodeTy{Value: TupleTy{list(2)}}
	}
	return JoinTy{list(2)}
}

// safeString returns t.String(), or false if it panics (a nil part, which neither version prints).
func safeString(t Ty) (s string, ok bool) {
	defer func() { ok = recover() == nil }()
	return t.String(), true
}

func TestAppendTyTextIsString(t *testing.T) {
	r := rand.New(rand.NewPCG(1, 2))
	checked := 0
	for range 20000 {
		ty := randomTy(r, 4)
		if ty == nil {
			continue
		}
		want, ok := safeString(ty)
		if !ok {
			continue
		}
		if got := string(AppendText(nil, ty)); got != want {
			t.Fatalf("%T: AppendText %q, String %q", ty, got, want)
		}
		checked++
	}
	if checked < 5000 {
		t.Fatalf("only %d types checked", checked)
	}
}

// TestVjoinKeepsTheDuplicatesItRemoved checks Vjoin against the version that printed every type
// with fmt, on random lists of types.
func TestVjoinKeepsTheDuplicatesItRemoved(t *testing.T) {
	r := rand.New(rand.NewPCG(3, 4))
	checked, joins := 0, 0
	for range 40000 {
		// Most lists are short; some are long enough for the map of dedupTys.
		ts := make([]Ty, r.IntN(6))
		if r.IntN(10) == 0 {
			ts = make([]Ty, 30+r.IntN(30))
		}
		for i := range ts {
			ts[i] = randomTy(r, 3)
			if _, ok := safeString(ts[i]); !ok && ts[i] != nil {
				ts[i] = TyString
			}
		}
		// Printing a type with a nil part panics in both versions; skip such lists.
		want, wantPanic := join(vjoinReference, ts)
		got, gotPanic := join(Vjoin, ts)
		if wantPanic != gotPanic {
			t.Fatalf("panics differ for %v", ts)
		}
		if wantPanic {
			continue
		}
		if !reflect.DeepEqual(got, want) {
			t.Fatalf("Vjoin(%v) = %#v, want %#v", ts, got, want)
		}
		checked++
		if _, ok := want.(JoinTy); ok {
			joins++
		}
	}
	if checked < 10000 || joins < 1000 {
		t.Fatalf("%d lists checked, %d joins: too few", checked, joins)
	}
}

func join(f func(...Ty) Ty, ts []Ty) (out Ty, panicked bool) {
	defer func() { panicked = recover() != nil }()
	return f(ts...), false
}

// TestVjoinDuplicates pins what counts as a duplicate: the same Go type with the same text. The text
// of a node type locates its captures without their types, so the first takes the capture types of
// the others: a join keeps every value of its arguments.
func TestVjoinDuplicates(t *testing.T) {
	a := NodeTy{Value: TyString, Caps: []CapIndex{{Name: "x", Paths: [][]int{{0}}, T: TyStringNode}}}
	b := NodeTy{Value: TyString, Caps: []CapIndex{{Name: "x", Paths: [][]int{{0}}, T: OptTy{TyInt}, Maybe: true, Set: TyInt}}} // the same text
	want := NodeTy{Value: TyString, Caps: []CapIndex{{Name: "x", Paths: [][]int{{0}}, T: OptTy{JoinTy{[]Ty{TyStringNode, TyInt}}}, Maybe: true, Set: JoinTy{[]Ty{TyStringNode, TyInt}}}}}
	for _, ts := range [][]Ty{{a, b}, {a, b, a, b, a, b, a, b, a, b, a, b, a, b, a, b, a, b, a, b, a, b, a, b, a, b, a, b, a, b, a, b, a, b}} {
		if got := Vjoin(ts...); !reflect.DeepEqual(got, want) {
			t.Errorf("Vjoin of %d node types that print alike = %#v, want %#v", len(ts), got, want)
		}
	}
	// A node type that holds []_|_ below another gives it its capture types as well.
	e := NodeTy{Value: ListTy{TyBottom}, Caps: []CapIndex{{Name: "x", Side: true, T: TyInt}}}
	l := NodeTy{Value: ListTy{TyStringNode}, Caps: []CapIndex{{Name: "x", Side: true, T: TyString}}}
	if got, want := Vjoin(e, l), (NodeTy{Value: ListTy{TyStringNode}, Caps: []CapIndex{{Name: "x", Side: true, T: JoinTy{[]Ty{TyString, TyInt}}}}}); !reflect.DeepEqual(got, want) {
		t.Errorf("Vjoin(%v, %v) = %#v, want %#v", e, l, got, want)
	}
	if !Identical(a, a) || Identical(a, b) || !Identical(Vjoin(a, b), want) {
		t.Errorf("Identical does not tell node types apart by their capture types")
	}
	if got := Vjoin(RuleTy{"P"}, NamedTy{"P", 's'}); !reflect.DeepEqual(got, JoinTy{[]Ty{RuleTy{"P"}, NamedTy{"P", 's'}}}) {
		t.Errorf("a rule and a type of one name are joined as one: %#v", got)
	}
}

// foldTypes returns the type of the values of an Operators Rule whose operand is node[string] and
// whose two infix lines without actions make tuple nodes, after the given number of rounds from the
// operand alone: each round joins the operand with a node of each line whose parts and lhs and rhs
// captures have the type of the previous round.
func foldTypes(rounds int) Ty {
	var self Ty = TyStringNode
	for range rounds {
		line := func() Ty {
			return NodeTy{Value: TupleTy{[]Ty{self, TyStringNode, self}}, Caps: []CapIndex{
				{Name: "lhs", Paths: [][]int{{0}}, T: self},
				{Name: "op", Paths: [][]int{{1}}, T: TyStringNode},
				{Name: "rhs", Paths: [][]int{{2}}, T: self},
			}}
		}
		self = Vjoin(TyStringNode, line(), line())
	}
	return self
}

// TestVjoinNestedCaptures checks that Vjoin merges the capture types of nested node types whose
// parts and captures share their types without walking a shared type once per path to it: two more
// rounds of an Operators Rule fold allocate about four times as much, as printing the types does, not
// the sixteen times as much of a walk of every path.
func TestVjoinNestedCaptures(t *testing.T) {
	allocs := func(rounds int) float64 {
		return testing.AllocsPerRun(1, func() { foldTypes(rounds) })
	}
	small, large := allocs(6), allocs(8)
	if large > 8*small {
		t.Errorf("Vjoin over 8 rounds of a fold allocates %v times, over 6 rounds %v times", large, small)
	}
}

// TestAdmitsScalar checks which types admit an int, a string, a bool or nil, the values with no range of their own.
func TestAdmitsScalar(t *testing.T) {
	node := NodeTy{Value: TyString}
	for _, c := range []struct {
		name string
		ty   Ty
		want bool
	}{
		{"int", TyInt, true},
		{"string", TyString, true},
		{"bool", TyBool, true},
		{"nil", TyNil, true},
		{"top", TyTop, true},
		{"unknown", TyAny, true},
		{"no value", TyNever, false},
		{"any node", TyNode, false},
		{"optional int", OptTy{Elem: TyInt}, true},
		{"optional node", OptTy{Elem: node}, true},
		{"node", node, false},
		{"named node", NamedTy{Name: "Foo", Kind: 's'}, false},
		{"list", ListTy{Elem: TyInt}, false},
		{"tuple", TupleTy{Elems: []Ty{TyInt}}, false},
		{"record", RecordTy{Fields: map[string]Ty{"a": TyInt}}, false},
		{"rule not expanded", RuleTy{Name: "r"}, true},
		{"join of nodes", JoinTy{Alts: []Ty{node, NamedTy{Name: "Foo", Kind: 's'}, ListTy{Elem: TyInt}}}, false},
		{"join with an int", JoinTy{Alts: []Ty{node, TyInt}}, true},
		{"join with a nil", JoinTy{Alts: []Ty{node, TyNil}}, true},
		{"join with an unknown", JoinTy{Alts: []Ty{node, TyAny}}, true},
		{"join in a join", JoinTy{Alts: []Ty{node, JoinTy{Alts: []Ty{node, TyBool}}}}, true},
	} {
		if got := AdmitsScalar(c.ty); got != c.want {
			t.Errorf("%s: AdmitsScalar(%s) = %v, want %v", c.name, c.ty, got, c.want)
		}
	}
}

// nestedInCaptures returns a node type nested n deep in node types whose value is a tuple of the
// inner node type and whose capture l holds it as well, so that 2^n paths lead to leaf: through a
// capture one level shallower than through the value, as in the types the checker infers.
func nestedInCaptures(n int, leaf Ty) Ty {
	t := Ty(NodeTy{Value: leaf})
	for range n {
		t = NodeTy{Value: TupleTy{Elems: []Ty{t}}, Caps: []CapIndex{{Name: "l", Paths: [][]int{{0}}, T: t}}}
	}
	return t
}

// TestIdenticalNestedCaptures checks that Identical compares the capture types of nested node
// types without following every path to their parts: a nesting 15 deep instead of 8, with 2^7
// times as many paths to the innermost parts, takes at most 16 times as many comparisons.
func TestIdenticalNestedCaptures(t *testing.T) {
	compared := func(n int) int {
		a, b, c := nestedInCaptures(n, TyString), nestedInCaptures(n, TyString), nestedInCaptures(n, TyInt)
		if Identical(a, c) {
			t.Fatalf("depth %d: node types of strings and of ints are identical", n)
		}
		known := &identicalPairs{known: map[[2]*CapIndex]bool{}}
		if !identical(a, b, known) {
			t.Fatalf("depth %d: equal node types are not identical", n)
		}
		return known.compared
	}
	c8, c15 := compared(8), compared(15)
	t.Logf("comparisons: %d and %d", c8, c15)
	if c15 > 16*c8 {
		t.Errorf("comparisons grow from depth 8 to 15 as a walk of every path does: %d to %d", c8, c15)
	}
}
