package complexity

import (
	"testing"

	"syntaxir.dev/sxir/internal/frontend/parser"
	"syntaxir.dev/sxir/internal/testing/starttest"
)

// TestOwnReads checks which actions on a recursion build a value whose size is linear in its match:
// of all the names around one call on the recursion, at most one is read, once, outside the lists
// and the lambdas of a map or a fold, except a map or a fold directly over a capture of a
// repetition. Reading more puts the value of the call into the value of each level twice, and a
// lambda over the value of the call adds to each of its elements on each level.
func TestOwnReads(t *testing.T) {
	const leaf = ` / (l:"b"* => $l)` + "\n"
	const strings = ` / (l:"b"* => map($l, (q) => text(q)))` + "\n"
	for _, c := range []struct {
		name, rules string
		own, once   bool
	}{
		{"both captures around a call", `rule r _ = ("(" x:(y:r ";") => list($x, $y))` + leaf, false, false},
		{"the text of one and the value of the other", `rule r _ = ("(" x:(y:r ";") => list(text($x), $y))` + leaf, false, false},
		{"one capture twice", `rule r _ = ("(" x:(y:r ";") => list($y, $y))` + leaf, false, false},
		{"only the outer capture", `rule r _ = ("(" x:(y:r ";") => list($x))` + leaf, true, true},
		{"only the inner capture", `rule r _ = ("(" x:(y:r ";") => list($y))` + leaf, true, true},
		{"captures around different calls", `rule r _ = ("(" x:r ";" y:r ")" => list($x, $y))` + leaf, true, true},
		{"nested members", `rule r _ = ("(" x:(b:(a:r ";"))* ")" => map($x, (i) => list(i.$a, i.$b)))` + leaf, false, false},
		{"the element and a member of it", `rule r _ = ("(" x:(a:r ";")* ")" => map($x, (i) => list(i, i.$a)))` + leaf, false, false},
		{"members side by side", `rule r _ = ("(" x:(a:r ";" b:r)* ")" => map($x, (i) => list(i.$a, i.$b)))` + leaf, true, true},
		{"the element alone", `rule r _ = ("(" x:(a:r ";")* ")" => map($x, (i) => list(i)))` + leaf, true, true},
		{"a map over a member", `rule r []_ = ("(" x:(a:r ";")* ")" => map($x, (i) => map(i.$a, (z) => list(z, "x"))))` + strings, false, false},
		{"a map over a member in a fold", `rule r []_ = ("(" x:(a:r ";")* ")" => foldl(list("s"), $x, (s, i) => concat(s, map(i.$a, (z) => list(z, "x")))))` + strings, false, false},
		{"a map over a member without a call", `rule r _ = ("(" x:(l:"c"* a:r ";")* ")" => map($x, (i) => list(map(i.$l, (z) => text(z)), i.$a)))` + leaf, true, true},
		{"a map over the accumulator", `rule r = l:"b"* => foldl(list("x"), $l, (a, e) => map(a, (z) => z + z))` + "\n", false, true},
		{"the accumulator once", `rule r = l:"b"* => foldl(list("x"), $l, (a, e) => concat(a, list("x")))` + "\n", true, true},
	} {
		t.Run(c.name, func(t *testing.T) {
			g, err := parser.Parse("@start\nrule main = v:r => $v\n" + c.rules)
			if err != nil {
				t.Fatal(err)
			}
			k, _, err := prepareClassifier(starttest.MarkAll(g), "", nil)
			if err != nil {
				t.Fatal(err)
			}
			// The classification finds the recursions, on which the reads depend.
			k.classify()
			own := k.ownRules()
			// The rule and the hidden rules of its inline actions.
			var rules []string
			allOwn := true
			for _, r := range k.rules {
				if r.Name != "main" {
					rules = append(rules, r.Name)
					allOwn = allOwn && own[r.Name]
				}
			}
			if allOwn != c.own {
				t.Errorf("own = %v, want %v", allOwn, c.own)
			}
			if got := k.recOnce(rules); got != c.once {
				t.Errorf("each call held at most once = %v, want %v", got, c.once)
			}
		})
	}
}
