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
	sxirinput "syntaxir.dev/sxir/pkg/runtime/input"
	"syntaxir.dev/sxir/pkg/runtime/value"
)

// doublingGrammar builds a value twice the size of the one it read for every unit of input: a
// linear number of evaluations and a value of 2^n units, which only the memory limit bounds once the
// compute limit is disabled. A run of "é" after it lengthens the input without adding to the value.
const doublingGrammar = `@start
rule main = v:d "é"* $$ => $v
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
		if _, err := prog.ParseWith("main", input, ParseOptions{Backend: b, Limits: runtime.Limits{Compute: runtime.Unlimited, Memory: runtime.Unlimited}}); err != nil {
			t.Fatalf("%s: Unlimited does not disable the default: %v", b, err)
		}
	}
}

// The default memory limit of an input in code points is that of its length, also while a lower
// bound of the length stands in for it (a quarter of its bytes, until a limit passes it): a parse
// that counts more than the default of the lower bound and less than that of the length completes,
// and one that counts more fails with the default of the length. The doubling of 26 units counts
// about 134 MB, and each "é" is two bytes, so the default of the length is about twice that of the
// lower bound.
func TestMemoryDefaultLazyMultibyte(t *testing.T) {
	prog := mustCompile(t, doublingGrammar)
	head := doublingInput(26)
	for _, b := range []Backend{Closure, Bytecode, BytecodeIterative} {
		opts := ParseOptions{Backend: b, Unit: sxirinput.CodePoints, Limits: runtime.Limits{Compute: runtime.Unlimited}}
		// 150027 code points: a default of 153.6 MB, and a lower bound of 75007 (76.8 MB).
		pass := head + strings.Repeat("é", 150000)
		if _, err := prog.ParseWith("main", pass, opts); err != nil {
			t.Fatalf("%s: %v", b, err)
		}
		below := opts
		below.Limits.Memory = limits.DefaultMemory(uint64((len(pass) + 3) / 4))
		if _, err := prog.ParseWith("main", pass, below); !isMemoryLimit(err) {
			t.Fatalf("%s: the default of the lower bound does not stop the parse (%v): the test proves nothing", b, err)
		}
		// 100027 code points: a default of 102.4 MB, under the count; the lower bound's is the floor.
		fail := head + strings.Repeat("é", 100000)
		n := uint64(len(head) + 100000)
		_, err := prog.ParseWith("main", fail, opts)
		var le *runtime.LimitError
		if !errors.As(err, &le) || le.Kind != runtime.LimitMemory || le.Limit != limits.DefaultMemory(n) {
			t.Fatalf("%s: %v (%+v), want LimitMemory at limit %d", b, err, le, limits.DefaultMemory(n))
		}
	}
}

func isMemoryLimit(err error) bool {
	var le *runtime.LimitError
	return errors.As(err, &le) && le.Kind == runtime.LimitMemory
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
