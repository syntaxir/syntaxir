package codegentest

import "strings"

// SharedListPath is an action expression over $t, the list of a walk that shares its elements with the walks of the
// other items of a keyed run.
type SharedListPath struct {
	Name, Expr string
	// PerElem is the units that Expr counts for each element of the list (spec/runtime/parsing.md, Compute Units): one
	// for each element that a built-in function visits or a cast examines, and one for each element of a list that it
	// builds. How the backend stores the list does not change them.
	PerElem uint64
}

// SharedListPaths are the operators and built-in functions that take a list. The first counts nothing for an element
// and is the baseline of the others.
var SharedListPaths = []SharedListPath{
	{"len", "len($t)", 0},
	{"index", "$t[0]", 0},
	{"foldl", "foldl(true, $t, (a, x) => a)", 1},
	{"foldr", "foldr(true, $t, (a, x) => a)", 1},
	{"filter", "len(filter($t, (x) => false))", 1},
	{"map", "len(map($t, (x) => x))", 2},
	{"concat", "len(concat($t))", 1},
	{"concat after an element", "len(concat(list($t[0]), $t))", 1},
	{"cast", "$t.(node[[]node[_]]) == nil", 1},
	{"cast that takes every element", "$t.(node[[]_]) == nil", 0},
}

// SharedListSource is the grammar whose items each apply the expression of p to the walk of the rest of the run. The
// walk of an item is the suffix of the one before it, so on a run of n elements the expression takes n(n+1)/2 of them.
func SharedListSource(p SharedListPath) string {
	return "@start\nrule main = xs:item* $$ => $xs\nrule item = &(t:tail) e => " + p.Expr + "\nrule tail = e*\nrule e = c:\"a\"\n"
}

// SharedListInput is the run of n elements.
func SharedListInput(n int) string { return strings.Repeat("a", n) }

// SharedListCases returns the cases of SharedListPaths, on runs long enough that their walks share records.
func SharedListCases() []Case {
	var cases []Case
	for _, p := range SharedListPaths {
		cases = append(cases, Case{Name: "shared lists/" + p.Name, Src: SharedListSource(p), Inputs: []string{"", "a", SharedListInput(40), SharedListInput(300)}})
	}
	return cases
}
