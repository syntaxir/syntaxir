//go:build !sxir_budget_controls_reference

package engine

import (
	"strings"
	"testing"

	"syntaxir.dev/sxir/internal/runtime/state"
	"syntaxir.dev/sxir/pkg/runtime"
)

// deepMemoryNestings are the nestings of TestDeepHandoverMemory: both past the default threshold, the
// second by deepMemoryLevels levels more.
const (
	deepMemoryNesting = 200
	deepMemoryLevels  = 200
)

// deepMemoryChain is a grammar whose recursive rule s reaches its base through a chain of rules off
// every cycle of calls, each with a capture so that it keeps a call of its own: a level of its call
// stack holds deepMemoryChainCalls calls.
const (
	deepMemoryChain      = "rule main = s $$\nrule s = \"(\" v:s \")\" / a:t\nrule t = b:u\nrule u = c:v\nrule v = d:w\nrule w = \"x\"\n"
	deepMemoryChainCalls = 5
)

// TestDeepHandoverMemory checks that the memory limit counts the call stack by the levels of the
// deepest nesting, whatever runs them: on the recursive VM the count of a parse is the same with every
// call handed to the iterative VM (threshold 0), with the default threshold and with no call handed over,
// and the same as on the iterative VM; and on every backend each level of nesting adds at least the size
// of a level (state.CallLevelBytes), and a level of a grammar whose recursion goes through a chain of
// rules off every cycle at least a call for each rule of the chain; a level of a traced parse adds
// the trace frame of each of those calls to the level of an untraced one (state.TraceCallBytes).
func TestDeepHandoverMemory(t *testing.T) {
	t.Parallel()
	never := 1 << 30
	thresholds := []*int{nil, new(int), &never}
	cases := append(deepHandoverCases[:len(deepHandoverCases):len(deepHandoverCases)], struct {
		name, src string
		nest      func(n int) string
	}{"chain", deepMemoryChain, func(n int) string { return strings.Repeat("(", n) + "x" + strings.Repeat(")", n) }})
	for _, c := range cases {
		prog := mustCompile(t, c.src)
		countWith := func(b Backend, deepAt *int, n int, trace func(TraceEvent)) uint64 {
			in := c.nest(n)
			return minMemory(t, func(mem uint64) error {
				_, err := prog.ParseWith("main", in, ParseOptions{Backend: b, Tune: state.Tuning{DeepAt: deepAt}, Trace: trace,
					Limits: runtime.Limits{Compute: runtime.Unlimited, Memory: mem}})
				return err
			})
		}
		count := func(b Backend, deepAt *int, n int) uint64 { return countWith(b, deepAt, n, nil) }
		for _, n := range []int{deepMemoryNesting, deepMemoryNesting + deepMemoryLevels} {
			want := count(Bytecode, nil, n)
			for _, at := range thresholds[1:] {
				if got := count(Bytecode, at, n); got != want {
					t.Errorf("%s, nesting %d: the recursive VM counts %d with threshold %d, %d with the default one", c.name, n, got, *at, want)
				}
			}
			if got := count(BytecodeIterative, nil, n); got != want {
				t.Errorf("%s, nesting %d: the iterative VM counts %d, the recursive VM %d", c.name, n, got, want)
			}
		}
		// The case of an operand in parentheses nests two levels for each of its own.
		level := uint64(deepMemoryLevels / 2 * state.CallLevelBytes)
		if c.name == "chain" {
			level = deepMemoryLevels * deepMemoryChainCalls * state.CallLevelBytes
		}
		for _, b := range []Backend{Closure, Bytecode, BytecodeIterative} {
			lo, hi := count(b, nil, deepMemoryNesting), count(b, nil, deepMemoryNesting+deepMemoryLevels)
			if hi < lo+level {
				t.Errorf("%s, %s: %d levels more count %d bytes more, less than %d", c.name, b, deepMemoryLevels, hi-lo, level)
			}
			if c.name != "chain" {
				continue
			}
			// The levels of a traced parse each hold a trace frame for each call besides what the
			// untraced levels hold.
			frames := uint64(deepMemoryLevels * deepMemoryChainCalls * state.TraceCallBytes)
			trace := func(TraceEvent) {}
			tlo, thi := countWith(b, nil, deepMemoryNesting, trace), countWith(b, nil, deepMemoryNesting+deepMemoryLevels, trace)
			if thi-tlo < hi-lo+frames {
				t.Errorf("%s, %s, traced: %d levels more count %d bytes more, untraced %d; want at least %d more than untraced", c.name, b, deepMemoryLevels, thi-tlo, hi-lo, frames)
			}
		}
	}
}
