//go:build !sxir_budget_controls_reference

package engine

import (
	"io"
	"maps"
	"strings"
	"testing"

	"syntaxir.dev/sxir/internal/runtime/state"
	"syntaxir.dev/sxir/internal/testing/codegentest"
	"syntaxir.dev/sxir/pkg/runtime"
	sxirvalue "syntaxir.dev/sxir/pkg/runtime/value"
)

// TestStacksCountOneCallAsMany checks that every backend holds each working stack at the most it holds at
// once, with the cases that generated Go and TypeScript parsers check too
// (codegentest.StackSequenceCases): one call holds what its grammar gives, twenty that follow one another
// hold what one does, and a deeper call holds what its grammar gives.
func TestStacksCountOneCallAsMany(t *testing.T) {
	// Not parallel: the report of the peaks has one destination in the process.
	for _, c := range append(codegentest.StackSequenceCases(), codegentest.StackSameCases()...) {
		t.Run(c.Name, func(t *testing.T) {
			shallow := mustCompile(t, c.Shallow.Grammar)
			var deep *Program
			if c.Deep.Grammar != "" {
				deep = mustCompile(t, c.Deep.Grammar)
			}
			for _, b := range []Backend{Closure, Bytecode, BytecodeIterative} {
				peaks := func(p *Program, input string) map[string]int {
					var got map[string]int
					state.SetPeaksReport(&got)
					defer state.SetPeaksReport(nil)
					o := ParseOptions{Backend: b}
					if c.MissingTokens {
						o.MissingTokens = 100
					}
					// The errors of inserted tokens come with the result.
					if _, err := p.ParseWith("main", input, o); err != nil && !c.MissingTokens {
						t.Fatalf("%v: %v", b, err)
					}
					return got
				}
				one := peaks(shallow, c.Shallow.Unit)
				many := peaks(shallow, strings.Repeat(c.Shallow.Unit, 20))
				var more map[string]int
				if deep != nil {
					more = peaks(deep, c.Deep.Unit)
				}
				for _, s := range c.Stacks {
					if want := c.ShallowPeaks[s]; want == 0 || one[s] != want || many[s] != want || deep != nil && (c.DeepPeaks[s] <= want || more[s] != c.DeepPeaks[s]) {
						t.Errorf("%v: %s holds %d after one call, %d after twenty and %d after a deeper one, want %d and %d", b, s, one[s], many[s], more[s], c.ShallowPeaks[s], c.DeepPeaks[s])
					}
				}
			}
		})
	}
}

// chunkReader yields the text s in reads of n bytes, or all of it at once if n is 0.
type chunkReader struct {
	s string
	n int
}

func (r *chunkReader) Read(b []byte) (int, error) {
	if r.s == "" {
		return 0, io.EOF
	}
	n := len(r.s)
	if r.n != 0 {
		n = min(n, r.n)
	}
	n = copy(b, r.s[:n])
	r.s = r.s[n:]
	return n, nil
}

// TestStreamStacksDoNotDependOnChunks checks that a stream holds the same of each working stack however
// its input is cut into chunks, on every backend.
func TestStreamStacksDoNotDependOnChunks(t *testing.T) {
	// Not parallel: the report of the peaks has one destination in the process.
	prog := mustCompile(t, codegentest.StackStreamGrammar)
	input := strings.Repeat("1+1+1;", 300)
	for _, b := range []Backend{Closure, Bytecode, BytecodeIterative} {
		var first map[string]int
		for i, n := range codegentest.StackStreamChunks {
			var got map[string]int
			state.SetPeaksReport(&got)
			err := prog.ParseStreamWith("main", &chunkReader{input, n}, func(sxirvalue.Node) error { return nil },
				ParseOptions{Backend: b, Limits: runtime.Limits{Compute: runtime.Unlimited, Memory: 1 << 30}})
			state.SetPeaksReport(nil)
			if err != nil {
				t.Fatalf("%v: %v", b, err)
			}
			if i == 0 {
				first = got
				if first["gamma"] == 0 {
					t.Errorf("%v: the stream holds no growth: %v", b, first)
				}
			} else if !maps.Equal(got, first) {
				t.Errorf("%v: chunks of %d bytes hold %v, chunks of %d hold %v", b, n, got, codegentest.StackStreamChunks[0], first)
			}
		}
	}
}
