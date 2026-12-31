//go:build !sxir_budget_controls_reference

package engine

import (
	"errors"
	"fmt"
	"strings"
	"testing"

	"syntaxir.dev/sxir/internal/runtime/state"
	"syntaxir.dev/sxir/pkg/runtime"
	"syntaxir.dev/sxir/pkg/runtime/input"
	"syntaxir.dev/sxir/pkg/runtime/value"
)

// bindingModes parse an input under a grammar from its rule main in each mode and report the compute
// units: an ordinary parse, the first parse of a Document and a stream.
var bindingModes = []struct {
	name  string
	parse func(prog *Program, in string, o ParseOptions) error
}{
	{"parse", func(prog *Program, in string, o ParseOptions) error {
		_, err := prog.ParseWith("main", in, o)
		return err
	}},
	{"document", func(prog *Program, in string, o ParseOptions) error {
		d, err := prog.NewDocumentWith("main", in, o)
		if err != nil {
			return err
		}
		_, err = d.Parse()
		return err
	}},
	{"stream", func(prog *Program, in string, o ParseOptions) error {
		return prog.ParseStreamWith("main", strings.NewReader(in), func(value.Node) error { return nil }, o)
	}},
}

// bindingUnits returns the units that the parse of in counts.
func bindingUnits(t *testing.T, parse func(*Program, string, ParseOptions) error, prog *Program, in string, o ParseOptions) uint64 {
	t.Helper()
	var used uint64
	o.ComputeReport = &used
	if err := parse(prog, in, o); err != nil {
		t.Fatalf("%.40q: %v", in, err)
	}
	return used
}

// TestBindingUnits checks the units of a binding (spec/runtime/parsing.md, Compute Units): the bytes of
// the new string, whatever the variable holds, and nothing for a value of another type, on every backend
// and in ordinary, Document and stream parses. Each case parses two items with and without the part
// that it measures. The repetition tries a third item at the end of the input, where the actions run
// before "z" fails, so the units that the two parses differ by are three times those of the part.
func TestBindingUnits(t *testing.T) {
	for _, c := range []struct {
		name, before, part string
		units              uint64
	}{
		{"the variable holds its initial value", ``, `{s := "abc"}`, 3},
		{"the value held is shorter", `{s := "ab"}`, `{s := "abc"}`, 3},
		{"the value held is equal", `{s := "abc"}`, `{s := "abc"}`, 3},
		{"the value held is longer", `{s := "abcdef"}`, `{s := "abc"}`, 3},
		{"the first byte differs", `{s := "xbc"}`, `{s := "abc"}`, 3},
		{"the new value is empty", `{s := "abc"}`, `{s := ""}`, 0},
		{"characters of more bytes", ``, `{s := "é😀"}`, 6},
		{"the value of another variable", `{r := "abc"}`, `{s := r}`, 3},
		// The four bytes that the expression builds, and the four of the binding.
		{"a string that the expression builds", `{s := "abc"}`, `{s := s + "0"}`, 8},
		{"an integer", `{n := 1}`, `{n := 1234567}`, 0},
		{"a Boolean", `{b := false}`, `{b := true}`, 0},
		// Failing and taking the binding back counts no more than the binding.
		{"a binding that backtracking undoes", `{s := "abcdef"}`, `!({s := "abc"} "q")`, 3},
	} {
		t.Run(c.name, func(t *testing.T) {
			for _, mode := range bindingModes {
				list := "item*"
				if mode.name == "stream" {
					list = "item* #stream"
				}
				src := func(part string) string {
					return "var s string\nvar r string\nvar n int\nvar b bool\nrule main = " + list + " $$\nrule item = " + c.before + " " + part + " \"z\"\n"
				}
				base := src("")
				if strings.Contains(c.part, `"q"`) {
					base = src(`!("q")`)
				}
				with, without := mustCompile(t, src(c.part)), mustCompile(t, base)
				for _, backend := range []Backend{Closure, Bytecode, BytecodeIterative} {
					for _, unit := range []input.PositionUnit{input.CodePoints, input.Bytes} {
						o := ParseOptions{Backend: backend, Unit: unit}
						got := bindingUnits(t, mode.parse, with, "zz", o) - bindingUnits(t, mode.parse, without, "zz", o)
						if got != 3*c.units {
							t.Errorf("%s, %v, %v: three bindings count %d units, want %d", mode.name, backend, unit, got, 3*c.units)
						}
					}
				}
			}
		})
	}
}

// TestBindingUnitsLimit checks that the units of a binding count toward the compute limit: a parse that
// binds a string of 1,000 bytes stops at every limit below its units, and ends within them.
func TestBindingUnitsLimit(t *testing.T) {
	prog := mustCompile(t, "var s string\nrule main = {s := \""+strings.Repeat("a", 1000)+"\"} \"z\" $$\n")
	for _, backend := range []Backend{Closure, Bytecode, BytecodeIterative} {
		used := bindingUnits(t, bindingModes[0].parse, prog, "z", ParseOptions{Backend: backend})
		if used < 1000 {
			t.Fatalf("%v: %d units, want 1000 for the binding", backend, used)
		}
		for _, limit := range []uint64{1, 10, 999, used - 1, used} {
			_, err := prog.ParseWith("main", "z", ParseOptions{Backend: backend, Limits: runtime.Limits{Compute: limit}})
			var le *runtime.LimitError
			if stopped := errors.As(err, &le); stopped != (limit < used) || !stopped && err != nil {
				t.Errorf("%v: limit %d of %d units: %v", backend, limit, used, err)
			}
		}
	}
}

// TestBindingUnitsGrowth checks that the units bound the work of bindings that compare long equal
// strings of different storage: each of the n iterations binds the texts of two captures of n equal
// letters to one variable in turn, which compares 2 * n bytes, so the bindings count 2 * n * n units.
func TestBindingUnitsGrowth(t *testing.T) {
	const head = "var p string\nvar q string\nvar v string\n" +
		"rule main = x:[a-z]* \";\" y:[a-z]* {p := text($x)} {q := text($y)} "
	with, without := mustCompile(t, head+"(\",\" {v := p} {v := q})* $$\n"), mustCompile(t, head+"(\",\")* $$\n")
	for _, backend := range []Backend{Closure, Bytecode, BytecodeIterative} {
		for _, n := range []int{25, 100, 400} {
			in := strings.Repeat("a", n) + ";" + strings.Repeat("a", n) + strings.Repeat(",", n)
			o := ParseOptions{Backend: backend}
			got := bindingUnits(t, bindingModes[0].parse, with, in, o) - bindingUnits(t, bindingModes[0].parse, without, in, o)
			if want := uint64(2 * n * n); got != want {
				t.Errorf("%v, n = %d: the bindings count %d units, want %d", backend, n, got, want)
			}
		}
	}
}

// TestRunSiteRecordCountsNoBinding checks that a walk of a run site that takes a record sets the
// variables to the recorded values without counting them (spec/runtime/parsing.md, Compute Units). The
// first k characters of the input each begin a walk of r. From the third walk on, a walk evaluates one
// iteration, which binds the string, and takes the record at the next position. The string counts twice
// in it: for the binding, and in the key of the lookup there; the key at the start of the walk holds the
// empty string. A walk that counted the variables that it sets would count the string a third time.
func TestRunSiteRecordCountsNoBinding(t *testing.T) {
	const length = 100
	units := func(b Backend, k, size int) uint64 {
		prog := mustCompile(t, fmt.Sprintf("var v string\nrule main = (r \"!\" / \"x\")#repeat(%d) \"x\"* $$\nrule r = (\"x\" {v := %q})*\n",
			k, strings.Repeat("a", size)))
		if prog.NumRunSites == 0 {
			t.Fatal("the grammar has no run site")
		}
		return bindingUnits(t, bindingModes[0].parse, prog, strings.Repeat("x", length),
			ParseOptions{Backend: b, Tune: state.Tuning{RunHot: 1, ScanHot: 1}})
	}
	for _, b := range []Backend{Closure, Bytecode, BytecodeIterative} {
		// The units of ten more walks, and what ten more bytes in the string add to them.
		walks := func(size int) uint64 { return units(b, 20, size) - units(b, 10, size) }
		if got, want := walks(13)-walks(3), uint64(10*10*2); got != want {
			t.Errorf("%v: ten bytes more in the string add %d units to ten walks, want %d", b, got, want)
		}
	}
}
