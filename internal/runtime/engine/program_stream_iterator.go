package engine

import (
	"errors"
	"fmt"
	"io"

	"syntaxir.dev/sxir/internal/runtime/state"
	"syntaxir.dev/sxir/pkg/runtime"
	"syntaxir.dev/sxir/pkg/runtime/value"
)

var errIteratorStop = errors.New("stream iterator stopped")

// Iterate validates the entry point before returning a lazy iterator. Reader
// access starts with Next. Parser lookahead and buffering may read ahead.
func (prog *Program) Iterate(start string, r io.Reader, o ParseOptions) (it *runtime.StreamIterator, err error) {
	defer func() {
		if x := recover(); x != nil {
			if f, ok := x.(state.Fatal); ok {
				it, err = nil, f.Err
			} else if cp, ok := x.(state.ContextPanic); ok {
				panic(cp.Value)
			} else {
				panic(x)
			}
		}
	}()
	if err := state.ValidateStreamDiagnostics(o, true); err != nil {
		return nil, err
	}
	if o.Recognize {
		return nil, fmt.Errorf("recognition is not supported for stream parsing")
	}
	start = prog.ResolveStart(start) // an empty name selects the default start rule
	if err := prog.checkMode(o, false); err != nil {
		return nil, err
	}
	if err = prog.admitPasses(start, o); err != nil {
		return nil, err
	}
	if _, _, _, err = prog.admitFirst(start, o, prog.planPasses(start, o), optionsFamily(o), true, chunkSource()); err != nil {
		return nil, err
	}
	return runtime.NewStreamIterator(func(yield func(value.Node) bool) error {
		return prog.ParseStreamWith(start, r, func(n value.Node) error {
			if !yield(n) {
				return errIteratorStop
			}
			return nil
		}, o)
	}), nil
}
