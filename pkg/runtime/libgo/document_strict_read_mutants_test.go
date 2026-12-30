package libgo_test

import (
	"strings"
	"testing"

	"syntaxir.dev/sxir/internal/testing/mutanttest"
)

// strictReadMutants change how the recovery pass of a Document reads the strict memo (strictLookup). A
// parse with the mutant returns the same result: values that are not found equal cost only reuse.
var strictReadMutants = []goMutant{
	{"each read gives a value of its own", "budget.go", "strictLookup", "if c, ok := p.strictAdvanced(s); ok {\n", `var own func(n *valueimpl.Node) *valueimpl.Node
				own = func(n *valueimpl.Node) *valueimpl.Node {
					if n == nil {
						return nil
					}
					x, d := valueimpl.Follow(n, 0)
					v := *D(x)
					if elems := p.AppendElemsOf(nil, x); len(elems) > 0 {
						for i, e := range elems {
							elems[i] = own(e)
						}
						v = v.WithElems(elems)
					}
					return p.shift(p.buildNode(v), d)
				}
				if c, ok := p.strictAdvanced(s); ok {
					if c != s {
						c.node = own(c.node)
					}
`},
}

// TestStrictReadMutants is the proof that TestStrictReadsReturnOneValue holds that the reads of one
// stored value give one value: with the source of each mutant, its comparison fails.
func TestStrictReadMutants(t *testing.T) {
	mutanttest.SkipUnlessChanged(t, mutanttest.Pipeline...)
	if testing.Short() {
		t.Skip("runs the test on mutated sources")
	}
	tests := checkedLibTests(t, "TestStrictReadsReturnOneValue")
	for _, m := range strictReadMutants {
		t.Run(m.name, func(t *testing.T) {
			t.Parallel()
			overlay := mutatedLib(t, m.file, "func (p *Parser) ", m.fn, m.old, m.new)
			out, err := tests.Mutated(t, overlay).CombinedOutput()
			if err == nil {
				t.Fatalf("the read test passes with the mutant %q:\n%s", m.name, out)
			}
			if !strings.Contains(string(out), "the reads that reach one node are not equal") {
				t.Fatalf("the mutant %q does not fail the comparison of the reads:\n%s", m.name, out)
			}
		})
	}
}
