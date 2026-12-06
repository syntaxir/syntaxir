package print_test

import (
	"fmt"
	"slices"
	"sort"
	"strings"
	"sync"
	"testing"

	"syntaxir.dev/sxir/internal/backend/codegen/common"
	"syntaxir.dev/sxir/internal/backend/codegen/golang/print"
	"syntaxir.dev/sxir/internal/testing/codegentest"
)

// cellRecorder collects, for the rules of one generation, whether the printer builds string cells without
// a range (V) and whether the range demand analysis says that the rule keeps ranges.
type cellRecorder struct {
	mu     sync.Mutex
	v      map[string]bool // the rule builds cells without a range
	keeps  map[string]bool // the analysis says the rule keeps ranges
	forceV string          // a mutation: this rule is forced to cells without a range
}

func (c *cellRecorder) probe(r *common.Rule, v, keeps bool) bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	if r.Name == c.forceV {
		v = true
	}
	c.v[r.Name] = c.v[r.Name] || v
	c.keeps[r.Name] = keeps
	return v
}

// violations lists the rules whose cells have no range although the analysis says an action may read their
// range, and the rules that keep one although nothing reads it (the cells are the analysis's, no more, no less).
func (c *cellRecorder) violations() []string {
	var out []string
	for name, v := range c.v {
		if v && c.keeps[name] {
			out = append(out, name+": cells without a range, but an action may read the range")
		}
		if !v && !c.keeps[name] {
			out = append(out, name+": cells keep a range that no action reads")
		}
	}
	sort.Strings(out)
	return out
}

func (c *cellRecorder) vRules() []string {
	var out []string
	for name, v := range c.v {
		if v {
			out = append(out, name)
		}
	}
	sort.Strings(out)
	return out
}

func recordCells(t *testing.T, grammar, forceV string) *cellRecorder {
	t.Helper()
	c := &cellRecorder{v: map[string]bool{}, keeps: map[string]bool{}, forceV: forceV}
	print.SetCellsVProbe(c.probe)
	defer func() { print.SetCellsVProbe(nil) }()
	g, err := parseTest(grammar)
	if err != nil {
		t.Fatal(err)
	}
	opts := common.GenOptions{Opt: map[string]int{"spanless-values": 1}, Package: "p", Start: "main", Types: true, Document: true}
	if _, err := codegentest.GenerateCode(t, g, opts); err != nil {
		t.Fatal(err)
	}
	return c
}

// In a parser with Ranged hooks, the nodes of a rule that builds cells without a range are published with an
// empty range (a view for the layout). That is sound only for a rule whose nodes no action reads: every such rule
// must be one that the range demand analysis marks as keeping no range. The test generates the cases of
// TestSpanlessValues, compares each rule's cells with the analysis, and checks which rules have cells without a
// range in the cases with both kinds.
func TestSpanlessCellsFollowDemand(t *testing.T) {
	codegentest.NeedsBudgetControls(t)
	want := map[string][]string{
		// vRules: the rules of the case whose string cells have no range.
		// The hidden rules _g_1 and _item_1 are the first alternatives (the struct S, whose value uses only the text
		// of its node or none); the second alternative returns the node, which a read of the grammar may reach.
		"mixed":    {"val"},
		"joinread": {"_g_1"},
		"lambda":   {"_item_1"},
	}
	for _, c := range spanlessCases {
		t.Run(c.name, func(t *testing.T) {
			rec := recordCells(t, c.grammar, "")
			if v := rec.violations(); len(v) != 0 {
				t.Errorf("the printer's cells differ from the range demand: %s", strings.Join(v, "; "))
			}
			if rules, ok := want[c.name]; ok && !slices.Equal(rules, rec.vRules()) {
				t.Errorf("rules with cells without a range = %v, want %v", rec.vRules(), rules)
			}
			if c.cells == "V" && len(rec.vRules()) == 0 {
				t.Errorf("a case of cells %q has no rule without a range", c.cells)
			}
		})
	}
}

// Mutation: forcing a rule whose range an action reads to cells without a range must be caught.
func TestSpanlessCellsMutation(t *testing.T) {
	codegentest.NeedsBudgetControls(t)
	var mixed string
	for _, c := range spanlessCases {
		if c.name == "mixed" {
			mixed = c.grammar
		}
	}
	rec := recordCells(t, mixed, "key")
	got := rec.violations()
	if len(got) != 1 || !strings.HasPrefix(got[0], "key: cells without a range") {
		t.Errorf("forcing the rule key to cells without a range gives violations %v", fmt.Sprint(got))
	}
}
