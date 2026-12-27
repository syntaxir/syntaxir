//go:build !sxir_budget_controls_reference

package engine

import (
	"errors"
	"strings"
	"testing"

	"syntaxir.dev/sxir/internal/runtime/state"
	"syntaxir.dev/sxir/pkg/runtime"
	"syntaxir.dev/sxir/pkg/runtime/input"
)

// TestRecoveryPassesReaderMemory checks that the strict pass of a reader parse with recovery
// enabled counts the memory that the parse with recovery off counts: the input that its watermark
// drops and that it keeps aside for a recovery pass is no part of its count. Under the least memory
// limit at which the reader parse of a valid input with recovery off ends, the parse with recovery
// enabled ends too, in its strict pass, and its mutant that holds the whole input in the window
// stops at the limit. An invalid input then parses as the string parse does, with the recovery pass
// reading the input that the strict pass let go.
func TestRecoveryPassesReaderMemory(t *testing.T) {
	t.Parallel()
	prog, _ := compileReaderCommits(t, "rule main = xs:stmt* $$\nrule stmt = name \";\" #missing \"\\n\"?\nrule name = [a-z] [0-9]", 1)
	valid := strings.Repeat("a1;\n", 4000)
	for _, b := range []Backend{Bytecode, BytecodeIterative} {
		for _, u := range []input.PositionUnit{input.Bytes, input.CodePoints} {
			t.Run(b.String()+"/"+u.String(), func(t *testing.T) {
				o := ParseOptions{Backend: b, Unit: u, MissingTokens: 8}
				parse := func(o ParseOptions, limit uint64, in string) error {
					o.Limits.Memory = limit
					_, err := prog.parseShape(readerShapes[2], in, o)
					return err
				}
				off := o
				off.NoRecovery = true
				lo, hi := uint64(1), uint64(1<<30)
				if err := parse(off, hi, valid); err != nil {
					t.Fatal(err)
				}
				for lo < hi { // the least limit at which the parse with recovery off ends
					if mid := lo + (hi-lo)/2; parse(off, mid, valid) == nil {
						hi = mid
					} else {
						lo = mid + 1
					}
				}
				if hi >= uint64(len(valid)) {
					t.Fatalf("the parse with recovery off needs %d bytes: it holds the whole input", hi)
				}
				if err := parse(o, hi, valid); err != nil {
					t.Errorf("recovery enabled, limit %d: %v", hi, err)
				}
				mut := o
				mut.Tune.PassMut = state.PassRereadCounted
				var le *runtime.LimitError
				if err := parse(mut, hi, valid); !errors.As(err, &le) || le.Kind != runtime.LimitMemory {
					t.Errorf("mutant: %v, want a memory stop", err)
				}
				invalid := valid + "a1\nb2" + valid
				checkReaderMatchesString(t, prog, invalid, o)
			})
		}
	}
}
