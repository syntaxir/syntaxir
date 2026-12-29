package codegentest

import (
	"fmt"
	"slices"
	"strconv"
	"strings"
	"testing"

	"syntaxir.dev/sxir/internal/backend/codegen/common"
)

// EarlyStop is a predicate that reads the elements of $t, the walk of the rest of a keyed run, and ends at the first of
// them by an error of the action, which fails the predicate.
type EarlyStop struct {
	// Name names the predicate in test output.
	Name string
	// Expr is the condition of the predicate.
	Expr string
}

// EarlyStops are the reads that can end before the last element: the loops of the iterating built-in functions and the
// check of the element types by a cast.
var EarlyStops = []EarlyStop{
	{Name: "foldl", Expr: "foldl(true, $t, (a, x) => x.(node[(_, _)]) == nil)"},
	{Name: "foldr", Expr: "foldr(true, $t, (a, x) => x.(node[(_, _)]) == nil)"},
	{Name: "filter", Expr: "len(filter($t, (x) => x.(node[(_, _)]) == nil)) == 0"},
	{Name: "map", Expr: "len(map($t, (x) => x.(node[(_, _)]))) == 0"},
	{Name: "cast", Expr: "$t.(node[[]node[(_, _)]]) == nil"},
}

// EarlyStopBase is the number of the alternative of EarlyStopGrammar whose predicate fails without reading an element,
// after len of the walk: what a parse allocates there is the walks and not a read.
var EarlyStopBase = len(EarlyStops)

// EarlyStopGrammar is the grammar of the early stops: the input "k:" followed by n copies of "a" takes alternative k of
// main, whose items each evaluate EarlyStops[k] over the walk of the rest of the run and match without it when it fails.
// Alternative EarlyStopBase reads no element.
func EarlyStopGrammar() string {
	stops := append(slices.Clone(EarlyStops), EarlyStop{Name: "len", Expr: "len($t) < 0"})
	var b strings.Builder
	b.WriteString("@start\nrule main = ")
	for k := range stops {
		if k > 0 {
			b.WriteString(" / ")
		}
		fmt.Fprintf(&b, "(%q xs:item%d* $$ => $xs)", strconv.Itoa(k)+":", k)
	}
	b.WriteString("\n")
	for k, p := range stops {
		fmt.Fprintf(&b, "rule item%d = &(t:tail) {%s} e / e\n", k, p.Expr)
	}
	b.WriteString("rule tail = e*\nrule e = \"a\" / \"b\" \"b\"\n")
	return b.String()
}

// EarlyStopSizes are the n of the early stops.
var EarlyStopSizes = []int{500, 1000, 2000}

// earlyStopTest counts the elements that the parse of every early stop copies out of a shared list, and requires at most
// a constant for each item of the run. A read that gathered the elements before it began would copy the rest of the run
// at every item. The run must share its lists, which the test sees by the copy that a read of all the elements makes.
const earlyStopTest = `package earlystops

import (
	"fmt"
	"strconv"
	"strings"
	"testing"

	sxirrt "syntaxir.dev/sxir/pkg/runtime/libgo"
)

func TestEarlyStopsCopyNothing(t *testing.T) {
	var count int
	sxirrt.X_kidsMaterialized = func(n int) { count += n }
	sxirrt.X_elemsCopied = func(n int) { count += n }
	defer func() { sxirrt.X_kidsMaterialized, sxirrt.X_elemsCopied = nil, nil }()
	for k, name := range []string{NAMES} {
		for _, n := range []int{SIZES} {
			input := strconv.Itoa(k) + ":" + strings.Repeat("a", n)
			count = 0
			PARSE
			if count > 4*n {
				t.Errorf("early stop %s n=%d: %d elements copied (most %d)", name, n, count, 4*n)
			}
			fmt.Printf("early stops %s n=%d copied=%d\n", name, n, count)
		}
	}
}
`

// EarlyStopCheck runs the early stops on a generated parser of the library (PatchedLib; see libraryCheck), the typed one
// if typed, and reports whether none copied the lists that it read.
func EarlyStopCheck(t *testing.T, typed bool) (passed bool, out string) {
	t.Helper()
	parse := "if _, err := Parse(input); err != nil {\n\t\t\t\tt.Fatalf(\"%s n=%d: %v\", name, n, err)\n\t\t\t}"
	if typed {
		parse = strings.Replace(parse, "Parse(", "ParseValue(", 1)
	}
	var names []string
	for _, p := range EarlyStops {
		names = append(names, strconv.Quote(p.Name))
	}
	src := strings.NewReplacer("NAMES", strings.Join(names, ", "), "PARSE", parse).Replace(earlyStopTest)
	return libraryCheck(t, "earlystops", EarlyStopGrammar(), src, EarlyStopSizes, common.GenOptions{Types: typed})
}
