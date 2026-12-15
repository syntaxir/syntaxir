package engine

import (
	"errors"
	"fmt"
	"io"
	"testing"

	"syntaxir.dev/sxir/internal/runtime/state"
	"syntaxir.dev/sxir/internal/testing/codegentest"
	"syntaxir.dev/sxir/pkg/runtime/input"
	"syntaxir.dev/sxir/pkg/runtime/value"
)

// TestStreamKeptLineStarts checks the line starts that a stream keeps below its base for a syntax
// error at a farthest failure there (spec/runtime/streaming.md#memory): their number is that of
// StreamFarthestCases, the same on every backend and however the reader splits the input, and the
// error is that of the batch parse. The generators' tests check the same numbers on generated streams.
func TestStreamKeptLineStarts(t *testing.T) {
	if !state.BudgetControlsEnabled {
		t.Skip("the memory count is unavailable in the reference build")
	}
	t.Parallel()
	for ci, c := range codegentest.StreamFarthestCases {
		prog := mustCompile(t, c.Src)
		for ii, in := range c.Inputs {
			for _, unit := range []input.PositionUnit{input.CodePoints, input.Bytes} {
				want := c.Kept[ii][keptIndex(unit)]
				for _, backend := range []Backend{Closure, Bytecode, BytecodeIterative} {
					o := ParseOptions{Backend: backend, Unit: unit}
					_, batchErr := prog.ParseWith("main", in, o)
					var batch *value.SyntaxError
					if !errors.As(batchErr, &batch) {
						t.Fatalf("%s input %d: batch error %v", c.Name, ii, batchErr)
					}
					for _, size := range []int{1, 3, len(in)} {
						t.Run(fmt.Sprintf("%d/%d/%s/%s/%d", ci, ii, unit, backend, size), func(t *testing.T) {
							states, err := streamCommitStates(t, prog, &keptChunkReader{in, size}, o)
							var got *value.SyntaxError
							if !errors.As(err, &got) {
								t.Fatalf("stream error %v, want %v", err, batch)
							}
							if got.Pos != batch.Pos || got.Line != batch.Line || got.Col != batch.Col {
								t.Errorf("stream error at %d:%d:%d, batch at %d:%d:%d", got.Pos, got.Line, got.Col, batch.Pos, batch.Line, batch.Col)
							}
							if kept := states[len(states)-1].kept; kept != want {
								t.Errorf("the stream keeps %d line starts below its base, want %d", kept, want)
							}
						})
					}
				}
			}
		}
	}
}

// keptChunkReader returns at most size bytes of s per read.
type keptChunkReader struct {
	s    string
	size int
}

func (r *keptChunkReader) Read(b []byte) (int, error) {
	if r.s == "" {
		return 0, io.EOF
	}
	n := copy(b[:min(len(b), r.size)], r.s)
	r.s = r.s[n:]
	return n, nil
}

// keptIndex returns the index of the unit in StreamFarthestCase.Kept.
func keptIndex(u input.PositionUnit) int {
	if u == input.Bytes {
		return 1
	}
	return 0
}
