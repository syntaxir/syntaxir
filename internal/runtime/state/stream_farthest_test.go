package state_test

import (
	"errors"
	"fmt"
	"io"
	"testing"

	"syntaxir.dev/sxir/internal/runtime/engine"
	"syntaxir.dev/sxir/internal/testing/codegentest"
	"syntaxir.dev/sxir/internal/testing/enginetest"
	sxirinput "syntaxir.dev/sxir/pkg/runtime/input"
	"syntaxir.dev/sxir/pkg/runtime/value"
)

// chunkedReader returns at most size bytes of s per read.
type chunkedReader struct {
	s    string
	size int
}

func (r *chunkedReader) Read(b []byte) (int, error) {
	if r.s == "" {
		return 0, io.EOF
	}
	n := copy(b[:min(len(b), r.size)], r.s)
	r.s = r.s[n:]
	return n, nil
}

// TestStreamErrorBeforeTheDiscardedInput checks that a stream whose syntax error lies at a farthest
// failure before the input it discarded reports the error of the batch parse: its position, line
// and column, on every backend, in both units and however the reader splits the input.
func TestStreamErrorBeforeTheDiscardedInput(t *testing.T) {
	t.Parallel()
	for gi, src := range codegentest.StreamFarthestGrammars {
		p := enginetest.MustCompile(t, src)
		for _, backend := range []engine.Backend{engine.Closure, engine.Bytecode, engine.BytecodeIterative} {
			for _, unit := range []sxirinput.PositionUnit{sxirinput.CodePoints, sxirinput.Bytes} {
				for ii, in := range codegentest.StreamFarthestInputs {
					o := engine.ParseOptions{Backend: backend, Unit: unit}
					_, batchErr := p.ParseWith("main", in, o)
					var want *value.SyntaxError
					if !errors.As(batchErr, &want) {
						t.Fatalf("grammar %d input %d: batch error %v", gi, ii, batchErr)
					}
					for _, size := range []int{1, 3, len(in)} {
						t.Run(fmt.Sprintf("%d/%s/%s/%d/%d", gi, backend, unit, ii, size), func(t *testing.T) {
							elements := 0
							err := p.ParseStreamWith("main", &chunkedReader{s: in, size: size}, func(value.Node) error {
								elements++
								return nil
							}, o)
							var got *value.SyntaxError
							if !errors.As(err, &got) {
								t.Fatalf("stream error %v, want %v", err, want)
							}
							if elements == 0 {
								t.Fatalf("no element delivered")
							}
							if got.Pos != want.Pos || got.Line != want.Line || got.Col != want.Col || got.Error() != want.Error() {
								t.Errorf("stream error at %d %v, batch at %d %v", got.Pos, got, want.Pos, want)
							}
						})
					}
				}
			}
		}
	}
}
