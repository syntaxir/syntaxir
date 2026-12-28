package engine

import (
	"fmt"
	"slices"
	"testing"

	"syntaxir.dev/sxir/internal/runtime/nodes"
	"syntaxir.dev/sxir/internal/runtime/state"
	"syntaxir.dev/sxir/pkg/runtime/instrument"
	"syntaxir.dev/sxir/pkg/runtime/value"
)

// TestStructLayoutsOfTwoGrammars checks that two grammars in one process that declare a struct of
// the same name with its fields written in different orders, parsed alternately, each build their
// own: the field layout is part of the kind's identity, interned once for the process, so a layout
// that one grammar wrote is never read as the other's. Each struct lists its fields in the order its
// literal wrote them, on every backend, and the struct's type is the same name for both. Each stays
// held as values in its own layout: a struct whose literal wrote another kind's layout would be
// converted to pairs (valueimpl.Data.SetField), with the same fields but without a layout.
func TestStructLayoutsOfTwoGrammars(t *testing.T) {
	t.Parallel()
	const types = "type S = { A node[string]; B node[string] }\ntype N = node[string]\n"
	ab := mustCompile(t, types+`rule main S = a:"a" b:"b" => S{A: N{$a}, B: N{$b}}`)
	ba := mustCompile(t, types+`rule main S = a:"a" b:"b" => S{B: N{$b}, A: N{$a}}`)
	check := func(prog *Program, b Backend, want string, layout ...string) {
		t.Helper()
		n, err := prog.ParseWith("main", "ab", ParseOptions{Backend: b})
		if err != nil {
			t.Fatal(err)
		}
		if n.Type() != "S" || n.Kind() != value.KindStruct {
			t.Fatalf("%v: a struct of type %q, kind %v", b, n.Type(), n.Kind())
		}
		got := ""
		for name, v := range n.Fields() {
			got += fmt.Sprintf("%s=%s ", name, v.Text())
		}
		if got != want {
			t.Errorf("%v: fields %q, want %q", b, got, want)
		}
		if got := nodes.D(nodes.Stored(n)).Kind().Layout(); !slices.Equal(got, layout) {
			t.Errorf("%v: fields %q held in the layout %q, want %q", b, want, got, layout)
		}
	}
	for range 3 {
		for _, b := range []Backend{Closure, Bytecode, BytecodeIterative} {
			check(ab, b, "A=a B=b ", "A", "B")
			check(ba, b, "B=b A=a ", "B", "A")
		}
	}
}

// structContextCases are grammars whose leaders' results are struct values, and whose growths at
// one position are evaluated again in the contexts of other leaders' seeds: a lookahead that grows
// the other leader within each step, and three leaders that read each other's seeds through
// lookaheads. A growth step finds an earlier result equal to its own by comparing the values, the
// structs included (canonicalSeed). evals and hits are the evaluations and memo answers of a parse
// without and with the examined ranges recorded as a Document records them (ContextMemoExamined),
// the same on every backend. Both compare growth steps by value, so recording the ranges changes
// neither count; without it they are those of the revision before struct fields were held as
// values in their layout's order.
var structContextCases = []struct {
	name, src, input string
	evals, hits      [2]int
}{
	{"lookahead regrowth", `rule main = S $$
rule S T = (&R q:S "q" => T{A: N{$q.A}, B: $q.B + 1}) / (y:"y" => T{A: N{$y}, B: 0})
rule R T = (r:R ("q" / "r") => T{A: N{$r.A}, B: $r.B + 1}) / (s:S "t" => T{A: N{$s.A}, B: 7}) / (y:"y" => T{A: N{$y}, B: 0})`,
		"yqqqqqq", [2]int{95, 95}, [2]int{46, 46}},
	{"three leaders", `rule main = S $$
rule S T = (&R s:S "q" => T{A: N{$s.A}, B: $s.B + 1}) / (y:"y" => T{A: N{$y}, B: 0})
rule R T = (&T2 r:R "q" => T{A: N{$r.A}, B: $r.B + 1}) / (y:"y" => T{A: N{$y}, B: 0})
rule T2 T = (t:T2 "q" => T{A: N{$t.A}, B: $t.B + 1}) / (s:S "z" => T{A: N{$s.A}, B: 9}) / (y:"y" => T{A: N{$y}, B: 0})`,
		"yqqqqqq", [2]int{134, 134}, [2]int{68, 68}},
}

// TestStructContextMemoHits checks that a struct value held as values in its layout's order is the
// same value for the dependency memo as before (structContextCases), on every backend, and that the
// VMs answer as many calls with their structs built as name and value pairs: the struct literals
// build pairs when their kinds carry no layout. A memo that gives equal growth steps different
// identities evaluates more calls, the control that the counts depend on the comparison finding the
// structs equal.
func TestStructContextMemoHits(t *testing.T) {
	t.Parallel()
	const types = "type T = { A node[string]; B int }\ntype N = node[string]\n"
	run := func(prog *Program, b Backend, in string, examined bool, tune state.Tuning) instrument.ProfileSnapshot {
		t.Helper()
		var pr instrument.Profile
		tune.ContextMemoExamined = examined
		o := ParseOptions{Backend: b, Profiles: []*instrument.Profile{&pr}, Tune: tune}
		if _, err := prog.ParseWith("main", in, o); err != nil {
			t.Fatalf("%v %q: %v", b, in, err)
		}
		return pr.Snapshot()
	}
	for _, c := range structContextCases {
		values, pairs := mustCompile(t, types+c.src), mustCompile(t, types+c.src)
		for _, f := range []state.Family{state.Inlined, state.CallPreserving} {
			_, actions, err := pairs.moduleActions(f)
			if err != nil {
				t.Fatal(err)
			}
			for _, a := range actions {
				for i := range a.Structs {
					a.Structs[i].Kind = a.Structs[i].Kind.Plain()
				}
			}
		}
		// The leader S's value on "y" is a struct with a layout in the values program and without
		// one in the pairs program.
		for _, b := range []Backend{Bytecode, BytecodeIterative} {
			for name, prog := range map[string]*Program{"values": values, "pairs": pairs} {
				n, err := prog.ParseWith("S", "y", ParseOptions{Backend: b})
				if err != nil {
					t.Fatal(err)
				}
				if layout := nodes.D(nodes.Stored(n)).Kind().Layout(); (name == "values") != (len(layout) == 2) {
					t.Fatalf("%s %v %s: a struct of layout %q", c.name, b, name, layout)
				}
			}
		}
		for _, b := range []Backend{Closure, Bytecode, BytecodeIterative} {
			progs := map[string]*Program{"values": values}
			if b != Closure {
				progs["pairs"] = pairs
			}
			for name, prog := range progs {
				for i, examined := range []bool{false, true} {
					if s := run(prog, b, c.input, examined, state.Tuning{}); s.Evals != c.evals[i] || s.MemoHits != c.hits[i] {
						t.Errorf("%s %v %s examined=%v: %d evaluations and %d memo answers, want %d and %d",
							c.name, b, name, examined, s.Evals, s.MemoHits, c.evals[i], c.hits[i])
					}
				}
			}
		}
		if s := run(values, Bytecode, c.input, true, state.Tuning{MemoMut: state.CtxNoShare}); s.Evals <= c.evals[1] {
			t.Errorf("%s: %d evaluations without sharing equal growth steps, want more than %d", c.name, s.Evals, c.evals[1])
		}
	}
}
