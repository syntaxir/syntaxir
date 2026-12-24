//go:build !sxir_budget_controls_reference

package engine

import (
	"errors"
	"strings"
	"testing"
	"testing/iotest"

	"syntaxir.dev/sxir/internal/runtime/limits"
	"syntaxir.dev/sxir/internal/testing/codegentest"
	"syntaxir.dev/sxir/pkg/runtime"
	"syntaxir.dev/sxir/pkg/runtime/value"
)

// doublingGrammar builds a value twice the size of the one it read for every unit of input: a
// linear number of evaluations and a value of 2^n units, which only the memory limit bounds once the
// compute limit is disabled.
const doublingGrammar = `@start
rule main = v:d $$ => $v
rule d = dbl / leaf
rule leaf = "b" => "x"
rule dbl = "a" r:d => $r + $r`

// doublingInput returns n units that make doublingGrammar build a string of 2^n bytes.
func doublingInput(n int) string { return strings.Repeat("a", n) + "b" }

// Under the default memory limit, a parse whose storage grows faster than its input fails with
// LimitMemory at the default of its length on every backend, also with Compute Unlimited: disabling
// the compute limit leaves the memory default, so the parse stays controlled.
func TestMemoryDefaultBoundsGrowth(t *testing.T) {
	prog := mustCompile(t, doublingGrammar)
	input := doublingInput(26)
	for _, b := range []Backend{Closure, Bytecode, BytecodeIterative} {
		_, err := prog.ParseWith("main", input, ParseOptions{Backend: b, Limits: runtime.Limits{Compute: runtime.Unlimited}})
		var le *runtime.LimitError
		if !errors.As(err, &le) || le.Kind != runtime.LimitMemory || le.Limit != limits.DefaultMemory(uint64(len(input))) {
			t.Fatalf("%s: %v (%+v), want LimitMemory at limit %d", b, err, le, limits.DefaultMemory(uint64(len(input))))
		}
		// A parse that stays within the default is not affected by it, and Unlimited disables it.
		for _, mem := range []uint64{0, runtime.Unlimited} {
			if _, err := prog.ParseWith("main", doublingInput(16), ParseOptions{Backend: b, Limits: runtime.Limits{Compute: runtime.Unlimited, Memory: mem}}); err != nil {
				t.Fatalf("%s: memory %d: %v", b, mem, err)
			}
		}
	}
}

// A stream under the default memory limit, which starts at the floor and follows the furthest
// position it demanded (state.TestDemand checks the growth), completes past the input
// length of the floor (2^26 / 1024 units) whatever the size of the reads, since its window stays small.
func TestMemoryDefaultStream(t *testing.T) {
	t.Parallel()
	prog := mustCompile(t, codegentest.Records)
	text := streamRecords(20000, recordLine)
	if len(text) <= limits.DefaultMemoryFloor/limits.DefaultMemoryPerUnit {
		t.Fatalf("stream of %d bytes does not pass the floor", len(text))
	}
	for _, b := range []Backend{Closure, Bytecode, BytecodeIterative} {
		for _, oneByte := range []bool{false, true} {
			r := strings.NewReader(text)
			reader := iotest.OneByteReader(r)
			if !oneByte {
				reader = r
			}
			elems := 0
			if err := prog.ParseStreamWith("main", reader, func(value.Node) error { elems++; return nil }, ParseOptions{Backend: b}); err != nil {
				t.Fatalf("%s, one-byte reads %t: %v", b, oneByte, err)
			}
			if elems != 20000 {
				t.Fatalf("%s, one-byte reads %t: %d elements", b, oneByte, elems)
			}
		}
	}
}
