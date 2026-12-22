package engine

import (
	"fmt"
	"strings"
	"testing"

	"syntaxir.dev/sxir/internal/runtime/state"
	"syntaxir.dev/sxir/pkg/runtime/input"
)

// streamPrefixSource is a stream whose start rule builds a value before its #stream repetition, the
// text of its header, and streamNoPrefixSource the same stream whose header value copies nothing.
const (
	streamPrefixSource = `rule main = header item* #stream !.
rule header = h:[a-z]+ ":" => text($h)
rule item = k:[0-9]+ ";" {text($k) != ""}
`
	streamNoPrefixSource = `rule main = header item* #stream !.
rule header = h:[a-z]+ ":" => ""
rule item = k:[0-9]+ ";" {text($k) != ""}
`
)

// TestStreamPrefixValuesHeld checks on every backend that the values the start rule built before its
// #stream repetition stay counted for the whole stream (spec/runtime/streaming.md, Memory): the count
// of a stream whose prefix holds a text of n characters exceeds that of the same stream whose prefix
// copies nothing by the n bytes of the text after every commit, past the prunes that return what the
// elements let go of. The generators' tests check the same on generated streams.
func TestStreamPrefixValuesHeld(t *testing.T) {
	if !state.BudgetControlsEnabled {
		t.Skip("the memory count is unavailable in the reference build")
	}
	t.Parallel()
	const n = 20000
	prefix, none := mustCompile(t, streamPrefixSource), mustCompile(t, streamNoPrefixSource)
	for _, b := range []Backend{Closure, Bytecode, BytecodeIterative} {
		for _, unit := range []input.PositionUnit{input.CodePoints, input.Bytes} {
			t.Run(fmt.Sprintf("%s/%s", b, unit), func(t *testing.T) {
				t.Parallel()
				counts := func(prog *Program) []streamCommitState {
					o := ParseOptions{Backend: b, Unit: unit}
					states, err := streamCommitStates(t, prog, &lineReader{header: strings.Repeat("x", n) + ":", line: "12;", n: 3000}, o)
					if err != nil || len(states) != 3001 {
						t.Fatalf("%d commits, error %v", len(states), err)
					}
					return states
				}
				short, long := counts(none), counts(prefix)
				// The streams differ only in the prefix, which the start rule's call holds throughout.
				want := int64(long[1].mem) - int64(short[1].mem)
				if want != n {
					t.Fatalf("after the first commit the text prefix counts %d bytes more, want the %d of its text", want, n)
				}
				for i := 2; i < len(short); i++ {
					if d := int64(long[i].mem) - int64(short[i].mem); d != want {
						t.Fatalf("after commit %d the text prefix counts %d bytes more, %d after the first commit", i, d, want)
					}
				}
			})
		}
	}
}
