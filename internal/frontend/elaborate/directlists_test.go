package elaborate_test

import (
	"slices"
	"strings"
	"testing"

	"syntaxir.dev/sxir/internal/ir/core"
)

const directListRules = `
rule item = [a-z]
rule num int = [0-9] => 1
rule maybe = item?
rule joined = first:item rest:("," r:item)* => concat(list($first), map($rest, (e) => e.$r))
rule listed = a:item => list($a)
rule mapped = xs:item* => map($xs, (x) => x)
rule filtered = xs:item* => filter($xs, (x) => true)
rule nums = xs:num* => map($xs, (x) => x)
rule maybes = first:item rest:("," r:maybe)* => concat(list($first), map($rest, (e) => e.$r))
rule repeated = item*
rule passed = xs:item* => $xs
`

// slotNames returns the names of slots of the scope of r.
func slotNames(r *core.Rule, slots []int) []string {
	var names []string
	for _, s := range slots {
		names = append(names, r.Scope[s].Name)
	}
	return names
}

// TestHeldSlots checks each condition of a stack-held slot (design record 101, Direct List Building)
// on the rule main of a small grammar.
func TestHeldSlots(t *testing.T) {
	for _, c := range []struct {
		name, src string
		want      []string
	}{
		{"list of a projected map in a fused concat", `rule main = f:item xs:("," r:item)* $$ => concat(list($f), map($xs, (x) => x.$r))`, []string{"xs"}},
		{"list of another map in a fused concat", `rule main = " " xs:item* $$ => concat(map($xs, (x) => list(x)))`, []string{"xs"}},
		{"nested concat", `rule main = f:item xs:item* $$ => concat(list($f), concat(map($xs, (x) => x)))`, []string{"xs"}},
		{"two slots", `rule main = xs:item* ys:num* $$ => concat(map($ys, (y) => text("a")), map($xs, (x) => text(x)))`, []string{"xs", "ys"}},
		{"optional capture", `rule main = "!" (xs:item*)? $$ => concat(map($xs, (x) => x))`, []string{"xs"}},
		{"capture in each of two alternatives", `rule main = (xs:item* "!" / xs:item* "?") $$ => concat(map($xs, (x) => x))`, []string{"xs"}},
		{"concat in a call", `rule main = " " xs:item* $$ => len(concat(map($xs, (x) => x)))`, []string{"xs"}},
		{"no action", `rule main = xs:item* $$`, nil},
		{"concat that is not fused", `rule main = xs:item* ys:joined $$ => concat(map($xs, (x) => x), $ys)`, []string{"xs"}},
		{"map outside a concat", `rule main = " " xs:item* $$ => map($xs, (x) => x)`, []string{"xs"}},
		{"map in a tuple", `rule main = xs:item* "," ys:item* $$ => (map($xs, (x) => x), map($ys, (y) => text(y)))`, []string{"xs", "ys"}},
		{"map of the list of a map", `rule main = " " xs:item* $$ => map(map($xs, (x) => x), (x) => x)`, []string{"xs"}},
		{"filter", `rule main = " " xs:item* $$ => filter($xs, (x) => true)`, nil},
		{"direct argument of concat", `rule main = " " xs:item* $$ => concat($xs)`, nil},
		{"read twice", `rule main = " " xs:item* $$ => concat(map($xs, (x) => x), map($xs, (x) => x))`, nil},
		{"read again by another function", `rule main = " " xs:item* $$ => concat(list(len($xs)), map($xs, (x) => 1))`, nil},
		{"read in a lambda", `rule main = " " xs:item* ys:item* $$ => concat(map($ys, (y) => len(concat(map($xs, (x) => x)))))`, []string{"ys"}},
		{"read by a predicate", `rule main = " " xs:item* {len($xs) > 0} $$ => concat(map($xs, (x) => x))`, nil},
		{"read by a binding", "var n int\n" + `rule main = " " xs:item* {n := len($xs)} $$ => concat(map($xs, (x) => x))`, nil},
		{"predicate that reads a slot of an element", `rule main = xs:(r:item {text($r) != "z"} ",")* $$ => concat(map($xs, (x) => x.$r))`, []string{"xs"}},
		{"capture of a call", `rule main = " " xs:repeated $$ => concat(map($xs, (x) => x))`, nil},
		{"two captures on one path", `rule main = xs:item* "," xs:item* $$ => concat(map($xs, (x) => x))`, nil},
		{"capture in another capture", `rule main = a:("(" xs:item* ")") $$ => concat(map($xs, (x) => x), list($a))`, nil},
		{"capture in a lookahead", `rule main = &(xs:item* "!") item* "!" $$ => concat(map($xs, (x) => x))`, nil},
	} {
		t.Run(c.name, func(t *testing.T) {
			r := ruleNamed(t, elementWiseModule(t, c.src+directListRules), "main")
			if got := slotNames(r, core.HeldSlots(r)); !slices.Equal(got, c.want) {
				t.Errorf("held %q, want %q", got, c.want)
			}
		})
	}
}

// TestSameLists checks which calls concat(x) have the value x where x has elements: those whose x is a
// list that the action of a called rule makes of nodes alone.
func TestSameLists(t *testing.T) {
	for _, c := range []struct {
		name, src string
		want      []string
	}{
		{"list made by concat", `rule main = "[" xs:joined "]" $$ => concat($xs)`, []string{"concat($0:xs)"}},
		{"list made by list", `rule main = "[" xs:listed "]" $$ => concat($xs)`, []string{"concat($0:xs)"}},
		{"list made by map", `rule main = "[" xs:mapped "]" $$ => concat($xs)`, []string{"concat($0:xs)"}},
		{"list made by filter", `rule main = "[" xs:filtered "]" $$ => concat($xs)`, []string{"concat($0:xs)"}},
		{"optional list", `rule main = "[" xs:joined? "]" $$ => concat($xs)`, []string{"concat($0:xs)"}},
		{"list of either rule", `rule main = "[" xs:(joined / mapped) $$ => concat($xs)`, []string{"concat($0:xs)"}},
		{"concat in a list", `rule main = "[" xs:joined "]" $$ => list(concat($xs))`, []string{"concat($0:xs)"}},
		{"int elements", `rule main = "[" xs:nums "]" $$ => concat($xs)`, nil},
		{"elements that may be nil", `rule main = "[" xs:maybes "]" $$ => concat($xs)`, nil},
		{"value of a repetition", `rule main = "[" xs:repeated "]" $$ => concat($xs)`, nil},
		{"captured repetition", `rule main = "[" xs:item* "]" $$ => concat($xs)`, nil},
		{"list that another expression made", `rule main = "[" xs:passed "]" $$ => concat($xs)`, nil},
		{"one of two captures", `rule main = (xs:joined "!" / xs:repeated "?") $$ => concat($xs)`, nil},
		{"two arguments", `rule main = xs:joined ys:joined $$ => concat($xs, $ys)`, nil},
	} {
		t.Run(c.name, func(t *testing.T) {
			m := elementWiseModule(t, c.src+directListRules)
			var got []string
			for _, b := range core.SameLists(m, ruleNamed(t, m, "main")) {
				got = append(got, core.ActionExprString(b))
			}
			if !slices.Equal(got, c.want) {
				t.Errorf("same %q, want %q", got, c.want)
			}
		})
	}
}

// TestSharedLists checks which calls concat(x) have a list of their own with the elements of x: every call
// of one argument that is not one of SameLists.
func TestSharedLists(t *testing.T) {
	for _, c := range []struct {
		name, src string
		want      []string
	}{
		{"list made by concat", `rule main = "[" xs:joined "]" $$ => concat($xs)`, nil},
		{"int elements", `rule main = "[" xs:nums "]" $$ => concat($xs)`, []string{"concat($0:xs)"}},
		{"value of a repetition", `rule main = "[" xs:repeated "]" $$ => concat($xs)`, []string{"concat($0:xs)"}},
		{"captured repetition", `rule main = "[" xs:item* "]" $$ => concat($xs)`, []string{"concat($0:xs)"}},
		{"in a concat of two", `rule main = xs:joined ys:repeated $$ => concat($xs, concat($ys))`, []string{"concat($1:ys)"}},
		{"in a concat of one", `rule main = "[" xs:repeated $$ => concat(concat($xs))`, []string{"concat(concat($0:xs))", "concat($0:xs)"}},
		{"in a lambda", `rule main = xs:item* ys:repeated $$ => map($xs, (x) => concat($ys))`, []string{"concat($1:ys)"}},
		{"two arguments", `rule main = xs:repeated ys:joined $$ => concat($xs, $ys)`, nil},
	} {
		t.Run(c.name, func(t *testing.T) {
			m := elementWiseModule(t, c.src+directListRules)
			var got []string
			for _, b := range core.SharedLists(m, ruleNamed(t, m, "main")) {
				got = append(got, core.ActionExprString(b))
			}
			if !slices.Equal(got, c.want) {
				t.Errorf("shared %q, want %q", got, c.want)
			}
		})
	}
}

// TestDirectListsOfOperatorsRule checks that an Operators Rule has no stack-held slot, and that the
// actions of its lines have the calls of SameLists, each read in the scope of its line.
func TestDirectListsOfOperatorsRule(t *testing.T) {
	m := elementWiseModule(t, `rule main = e:expr $$ => $e
rule expr = #operators {
    operand "[" a:joined? "]" => list(concat($a))
    operand "<" a:item* ">" => concat(map($a, (x) => x))
    level { postfix "(" b:repeated ")" => list(concat($b)) }
}
`+directListRules)
	r := ruleNamed(t, m, "expr")
	if held := core.HeldSlots(r); len(held) != 0 {
		t.Errorf("held %v, want none", held)
	}
	if same := core.SameLists(m, r); len(same) != 1 || core.ActionExprString(same[0]) != "concat($0:a)" {
		t.Errorf("%d calls, want concat($0:a) alone", len(same))
	}
	// The concat of the map, which a target fuses, and that of the value of a repetition.
	if shared := core.SharedLists(m, r); len(shared) != 2 {
		t.Errorf("%d calls have the elements of their argument, want 2", len(shared))
	}
}

// TestVerifyDirectLists checks that Verify accepts the direct lists that the analysis gives a rule, or
// fewer, in a module and in its clone, and rejects every other, and that the Core print shows them.
func TestVerifyDirectLists(t *testing.T) {
	const src = `rule main = f:item xs:item* "[" ys:joined "]" zs:repeated $$ => list(concat(map($xs, (x) => x)), concat($ys), concat($zs), list($f))`
	concat := func(r *core.Rule, i int) *core.Builtin {
		return r.Finish.Action.(*core.Builtin).Args[i].(*core.Builtin)
	}
	for _, c := range []struct {
		name string
		set  func(m *core.Module, r *core.Rule)
		want string
	}{
		{"none", func(*core.Module, *core.Rule) {}, ""},
		{"all", func(m *core.Module, r *core.Rule) {
			r.Direct = core.DirectLists{Held: core.HeldSlots(r), Same: core.SameLists(m, r), Shared: core.SharedLists(m, r)}
		}, ""},
		{"slot that is not held", func(_ *core.Module, r *core.Rule) { r.Direct.Held = []int{0} }, "recorded as stack-held"},
		{"slot out of range", func(_ *core.Module, r *core.Rule) { r.Direct.Held = []int{9} }, "recorded as stack-held"},
		{"slot twice", func(_ *core.Module, r *core.Rule) { r.Direct.Held = []int{1, 1} }, "recorded as stack-held"},
		{"concat of a repetition's list", func(_ *core.Module, r *core.Rule) { r.Direct.Same = []*core.Builtin{concat(r, 2)} }, "recorded as its argument"},
		{"concat that is its argument", func(_ *core.Module, r *core.Rule) { r.Direct.Shared = []*core.Builtin{concat(r, 1)} }, "recorded as a list of the elements"},
		{"list of its own", func(_ *core.Module, r *core.Rule) { r.Direct.Shared = []*core.Builtin{concat(r, 3)} }, "recorded as a list of the elements"},
	} {
		t.Run(c.name, func(t *testing.T) {
			m := elementWiseModule(t, src+directListRules)
			r := ruleNamed(t, m, "main")
			c.set(m, r)
			for _, m := range []*core.Module{m, m.Clone()} {
				err := core.Verify(m)
				if c.want == "" && err != nil || c.want != "" && (err == nil || !strings.Contains(err.Error(), c.want)) {
					t.Errorf("Verify = %v, want an error with %q", err, c.want)
				}
			}
			if text := core.Print(m, false); c.name == "all" && !strings.Contains(text, " direct=[held xs, same concat($2:ys), shared concat(") {
				t.Errorf("Print does not show the direct lists:\n%s", text)
			}
		})
	}
}
