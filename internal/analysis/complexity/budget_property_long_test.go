//go:build sxir_long

package complexity_test

import (
	"context"
	"fmt"
	"math/rand/v2"
	"os"
	"strings"
	"testing"
	"unicode/utf8"

	"syntaxir.dev/sxir/internal/analysis/complexity"
	"syntaxir.dev/sxir/internal/bench/inputs"
	"syntaxir.dev/sxir/internal/runtime/engine"
	"syntaxir.dev/sxir/internal/runtime/state"
	"syntaxir.dev/sxir/internal/testing/enginetest"
	sxirruntime "syntaxir.dev/sxir/pkg/runtime"
	sxirinput "syntaxir.dev/sxir/pkg/runtime/input"
)

// budgetHolds parses each input of ins with the grammar src on the closure and the bytecode
// backends in both position units, and reports a parse whose compute units exceed the budget b.
// It returns the largest ratio of the units to the bound.
func budgetHolds(t *testing.T, name, src string, b *complexity.Budget, ins []string) float64 {
	t.Helper()
	return budgetCheck(t, name, src, b, ins, true)
}

// budgetCheck is budgetHolds, which reports a parse over the budget only when report is set.
func budgetCheck(t *testing.T, name, src string, b *complexity.Budget, ins []string, report bool) float64 {
	t.Helper()
	if !state.BudgetControlsEnabled {
		t.Skip("the reference build counts no compute units")
	}
	p, err := enginetest.CompileSource(src, "")
	if err != nil {
		t.Fatalf("%s: %v", name, err)
	}
	worst := 0.0
	for _, in := range ins {
		for _, unit := range []sxirinput.PositionUnit{sxirinput.Bytes, sxirinput.CodePoints} {
			n := uint64(len(in))
			if unit == sxirinput.CodePoints {
				n = uint64(utf8.RuneCountInString(in))
			}
			limit := b.PerUnit*n + b.Fixed
			for _, be := range []engine.Backend{engine.Closure, engine.Bytecode} {
				var units sxirruntime.ComputeReport
				p.Parse(in, engine.WithBackend(be), engine.Use(sxirruntime.WithUnit(unit), sxirruntime.WithComputeReport(&units),
					sxirruntime.WithLimits(sxirruntime.Limits{Compute: sxirruntime.Unlimited})))
				worst = max(worst, float64(units.Units)/float64(limit))
				if units.Units > limit && report {
					t.Errorf("%s: %d units over the budget %d*n+%d = %d on %d position units (%v, backend %v)\ngrammar:\n%s\ninput %.80q",
						name, units.Units, b.PerUnit, b.Fixed, limit, n, unit, be, src, in)
				}
			}
		}
	}
	return worst
}

// classifyBudget returns the classification of src, or nil when src does not compile.
func classifyBudget(src string) *complexity.Complexity {
	g, err := enginetest.ParseGrammar(src)
	if err != nil {
		return nil
	}
	if _, err := enginetest.CompileSource(src, ""); err != nil {
		return nil
	}
	c, err := complexity.ClassifyComplexity(context.Background(), g, "")
	if err != nil {
		return nil
	}
	return c
}

// TestBudgetPropertyCorpus checks the budget of the Linear grammars of the corpus against parses of
// valid, truncated and damaged inputs.
func TestBudgetPropertyCorpus(t *testing.T) {
	src, err := os.ReadFile("../../../testdata/grammars/json/json.sxir")
	if err != nil {
		t.Fatal(err)
	}
	c := classifyBudget(string(src))
	if c == nil || c.Budget == nil {
		t.Fatalf("JSON: no budget: %+v", c)
	}
	r := rand.New(rand.NewPCG(1, 2))
	var ins []string
	for _, n := range []int{1 << 4, 1 << 8, 1 << 12, 1 << 15} {
		in := inputs.JSONInput(n)
		ins = append(ins, in, in[:r.IntN(len(in))], damage(r, in))
	}
	worst := budgetHolds(t, "JSON", string(src), c.Budget, ins)
	t.Logf("JSON: budget %d*n+%d, largest units/bound %.4f", c.Budget.PerUnit, c.Budget.Fixed, worst)
}

// damage returns in with a few bytes replaced by others of the grammar's alphabet.
func damage(r *rand.Rand, in string) string {
	b := []byte(in)
	for range 1 + len(b)/200 {
		b[r.IntN(len(b))] = "{}[],:\"a1 "[r.IntN(10)]
	}
	return string(b)
}

// actionGen builds random action expressions over the captures of a rule.
type actionGen struct {
	r *rand.Rand
	// strs are string expressions of the scope, lists are expressions of lists, each with the
	// string expression of a field of its element (as the parameter e).
	strs  []string
	lists [][2]string
}

func (g *actionGen) str(depth int) string {
	if depth <= 0 || g.r.IntN(3) == 0 {
		switch g.r.IntN(4) {
		case 0:
			return `"` + strings.Repeat("z", g.r.IntN(3)) + `"`
		default:
			return g.strs[g.r.IntN(len(g.strs))]
		}
	}
	return "(" + g.str(depth-1) + " + " + g.str(depth-1) + ")"
}

func (g *actionGen) boolean(depth int) string {
	if g.r.IntN(2) == 0 {
		return g.str(depth) + " == " + g.str(depth)
	}
	return "len(" + g.str(depth) + ") < " + fmt.Sprint(g.r.IntN(5))
}

func (g *actionGen) list(depth int) string {
	if len(g.lists) == 0 || g.r.IntN(4) == 0 {
		n := 1 + g.r.IntN(3)
		var xs []string
		for range n {
			xs = append(xs, g.str(depth-1))
		}
		return "list(" + strings.Join(xs, ", ") + ")"
	}
	l := g.lists[g.r.IntN(len(g.lists))]
	inner := &actionGen{r: g.r, strs: []string{l[1]}}
	switch g.r.IntN(5) {
	case 0:
		return "map(" + l[0] + ", (e) => " + inner.str(depth-1) + ")"
	case 1:
		return "filter(" + l[0] + ", (e) => " + inner.boolean(depth-1) + ")"
	case 2:
		return "concat(" + g.list(depth-1) + ", " + g.list(depth-1) + ")"
	case 3:
		return "map(" + l[0] + ", (e) => list(" + inner.str(depth-1) + ", " + inner.str(depth-1) + "))"
	}
	return "concat(" + l[0] + ")"
}

func (g *actionGen) value(depth int) string {
	switch g.r.IntN(6) {
	case 0, 1:
		return g.str(depth)
	case 2, 3:
		return g.list(depth)
	case 4:
		if len(g.lists) > 0 {
			l := g.lists[g.r.IntN(len(g.lists))]
			return "foldl(0, " + l[0] + ", (acc, e) => acc + len(" + (&actionGen{r: g.r, strs: []string{l[1]}}).str(depth-1) + "))"
		}
	}
	return "(" + g.str(depth) + ", " + g.list(depth) + ", " + g.boolean(depth) + ")"
}

// randomFlat returns a grammar of a list of words with random actions, and an input generator.
func randomFlat(r *rand.Rand) (string, func(n int) string) {
	return randomFlatDepth(r, 3)
}

// randomFlatDepth is randomFlat with string expressions of at most depth levels of joins.
func randomFlatDepth(r *rand.Rand, depth int) (string, func(n int) string) {
	item := &actionGen{r: r, strs: []string{"text($a)", "text($b)"}}
	main := &actionGen{r: r, strs: []string{`""`}, lists: [][2]string{{"$xs", "text(e.$x)"}}}
	src := "@start\nrule main = xs:(x:item)* $$ => " + main.value(depth) + "\n" +
		"rule item = a:word b:([0-9]*) \",\"? => " + item.str(depth) + "\n" +
		"rule word = [a-zé]+\n"
	return src, func(n int) string {
		var b strings.Builder
		for b.Len() < n {
			for range 1 + r.IntN(6) {
				b.WriteString([]string{"a", "q", "é"}[r.IntN(3)])
			}
			b.WriteString(strings.Repeat("7", r.IntN(3)))
			b.WriteString(",")
		}
		return b.String()
	}
}

// randomTree returns a grammar of nested parentheses with random actions over the lists of the
// nesting, and an input generator. The value of a node is a list; a level holds the lists of the
// level below as elements, or measures them.
func randomTree(r *rand.Rand) (string, func(n int) string) {
	node := &actionGen{r: r, strs: []string{"text($t)"}, lists: [][2]string{{"$rest", "text(e.$s)"}}}
	leaf := &actionGen{r: r, strs: []string{"text($a)"}}
	act := node.list(3)
	switch r.IntN(3) {
	case 0:
		act = "map($rest, (e) => e.$m)"
	case 1:
		act = "concat(" + act + ", map($rest, (e) => " + node.str(1) + "), filter($rest, (e) => len(e.$m) < 2))"
	}
	src := "@start\nrule main = v:node $$ => $v\n" +
		"rule node = (\"(\" t:[a-z]* rest:(s:\",\"? m:node)* \")\" => " + act + ") / (a:[a-z]+ => list(" + leaf.str(2) + "))\n"
	return src, func(n int) string {
		var b strings.Builder
		var gen func(depth int)
		gen = func(depth int) {
			if depth > 12 || r.IntN(3) == 0 {
				b.WriteString(strings.Repeat("k", 1+r.IntN(4)))
				return
			}
			b.WriteString("(" + strings.Repeat("t", r.IntN(3)))
			for range r.IntN(4) {
				if r.IntN(2) == 0 {
					b.WriteString(",")
				}
				gen(depth + 1)
			}
			b.WriteString(")")
		}
		b.WriteString("(")
		for b.Len() < n {
			gen(1)
			b.WriteString(",")
		}
		b.WriteString("k)")
		return b.String()
	}
}

// TestBudgetPropertyRandom checks the budget of random Linear grammars with actions against parses
// of random inputs of several sizes, valid and truncated.
func TestBudgetPropertyRandom(t *testing.T) {
	r := rand.New(rand.NewPCG(7, 11))
	checked, noBudget, other := 0, 0, 0
	worst := 0.0
	for i := range 300 {
		gen := randomFlat
		switch i % 3 {
		case 1:
			gen = randomTree
		case 2:
			gen = func(r *rand.Rand) (string, func(int) string) { return randomFlatDepth(r, 7) }
		}
		src, input := gen(r)
		c := classifyBudget(src)
		switch {
		case c == nil || c.Class != complexity.ClassLinear:
			other++
			continue
		case c.Budget == nil:
			noBudget++
			t.Logf("no budget: %s\n%s", c.NoBudget, src)
			continue
		}
		checked++
		var ins []string
		for _, n := range []int{8, 64, 512, 4096} {
			in := input(n)
			ins = append(ins, in, in[:r.IntN(len(in)+1)])
		}
		worst = max(worst, budgetHolds(t, fmt.Sprintf("grammar %d", i), src, c.Budget, ins))
	}
	t.Logf("%d grammars checked, %d Linear without a budget, %d not Linear or not compiled; largest units/bound %.4f", checked, noBudget, other, worst)
	if checked < 100 {
		t.Errorf("only %d grammars checked", checked)
	}
}

// TestBudgetPropertyMutant checks that the random grammars tell a budget that charges 1 for each
// action: with deep joins, some parse exceeds it.
func TestBudgetPropertyMutant(t *testing.T) {
	defer complexity.SetActionCharges(false)()
	r := rand.New(rand.NewPCG(3, 5))
	over := 0
	for i := range 50 {
		src, input := randomFlatDepth(r, 7)
		c := classifyBudget(src)
		if c == nil || c.Budget == nil {
			continue
		}
		var ins []string
		for _, n := range []int{512, 4096} {
			ins = append(ins, input(n))
		}
		if budgetCheck(t, fmt.Sprintf("grammar %d", i), src, c.Budget, ins, false) > 1 {
			over++
		}
	}
	t.Logf("%d of 50 grammars exceed the budget of the mutant", over)
	if over == 0 {
		t.Error("no grammar exceeds the budget of the mutant that charges 1 for each action")
	}
}
