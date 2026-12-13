package vm

import (
	"testing"

	"syntaxir.dev/sxir/internal/runtime/state"
	"syntaxir.dev/sxir/pkg/runtime/input"
)

// TestGuardsRecordTheSkippedNesting checks that the guard of a class and of a literal that fails
// records the nesting that the evaluation it skips would reach as the deepest of the parse
// (state.Parser.SkipNesting), so that the memory count of the call stack is the same whether the
// guard skips the alternative or the parse evaluates it; and that a guard that would let the
// alternative nest past the limit does not skip it and records nothing. The compiler keeps only the
// guards whose skip makes no call, of depth 0, but a module may carry a guard of any depth.
func TestGuardsRecordTheSkippedNesting(t *testing.T) {
	guards := []struct {
		name  string
		fails func(p *state.Parser, depth int) bool
	}{
		// At the end of the input no character begins the alternative, so the guard reads no class.
		{"class", func(p *state.Parser, depth int) bool { return (&Program{}).guardFails(p, 0, depth, 0, false) }},
		{"literal", func(p *state.Parser, depth int) bool { return litGuardFails(p, 'a', false, depth) }},
	}
	for _, g := range guards {
		p := &state.Parser{Input: state.NewInput("b", input.Bytes)}
		p.Depth, p.MaxDepth, p.DepthPeak = 4, 10, 5
		if skips := g.fails(p, 3); !skips || p.DepthPeak != 7 {
			t.Errorf("%s: a guard of depth 3 at depth 4 skips %v and leaves the deepest nesting %d; want true and 7", g.name, skips, p.DepthPeak)
		}
		if skips := g.fails(p, 1); !skips || p.DepthPeak != 7 {
			t.Errorf("%s: a guard of depth 1 skips %v and leaves the deepest nesting %d; want true and 7", g.name, skips, p.DepthPeak)
		}
		if skips := g.fails(p, 7); skips || p.DepthPeak != 7 {
			t.Errorf("%s: a guard past the limit skips %v and leaves the deepest nesting %d; want false and 7", g.name, skips, p.DepthPeak)
		}
	}
}
