package libgo

import (
	"testing"

	sxirruntime "syntaxir.dev/sxir/pkg/runtime"
	valueimpl "syntaxir.dev/sxir/pkg/runtime/value/impl"
)

// The conversion of a result runs after the parser went back to its pool. Its checks count what its own
// parse took, also while another parse holds that parser.
func TestConversionCountsItsOwnParse(t *testing.T) {
	const taken, other = 1 << 20, 5 << 20
	g := NewGrammar(100)
	rule := func(body func(p *Parser)) *Rule {
		r := &Rule{Name: "S", Body: func(p *Parser, _ int) (*StoredNode, bool) {
			body(p)
			return nil, true
		}}
		g.SetRules([]*Rule{r}, 0)
		return r
	}
	options := func() parseOptions {
		o, err := ResolveOptions(g, []sxirruntime.ParseOption{sxirruntime.WithLimits(sxirruntime.Limits{Compute: sxirruntime.Unlimited, Memory: 1 << 30})})
		if err != nil {
			t.Fatal(err)
		}
		return o
	}
	first := rule(func(p *Parser) { p.memUsed += taken })
	var control *BudgetControl
	var before, during uint64
	second := rule(func(p *Parser) {
		p.memUsed += other
		during = control.memoryUsed()
	})
	_, err := RunParseConverted(first, "", options(), func(_ *valueimpl.Node, c *BudgetControl, _ error) int {
		control, before = c, c.memoryUsed()
		if _, err := RunParse(second, "", nil); err != nil {
			t.Fatal(err)
		}
		// A parse on another goroutine, for the race detector.
		third := rule(func(p *Parser) { p.memUsed += other })
		done := make(chan error, 1)
		go func() {
			_, err := RunParse(third, "", nil)
			done <- err
		}()
		c.Check()
		if err := <-done; err != nil {
			t.Fatal(err)
		}
		return 0
	})
	if err != nil {
		t.Fatal(err)
	}
	if before < taken || during != before {
		t.Errorf("the conversion counts %d bytes, and %d while another parse runs; its parse took at least %d", before, during, taken)
	}
}
