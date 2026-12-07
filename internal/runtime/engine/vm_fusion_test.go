package engine

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"unicode/utf8"

	"syntaxir.dev/sxir/internal/bench/inputs"
	"syntaxir.dev/sxir/internal/runtime/state"
	"syntaxir.dev/sxir/internal/runtime/vm"
)

// fusionCase is a grammar with the inputs that TestVMFusionPinned parses.
type fusionCase struct {
	name, src string
	inputs    []string
}

// TestVMFusionPinned pins the fused decode of the VMs (mechanism G270) to the decode with one VM
// instruction per Flow instruction. On the samples of the testdata grammars, inputs of the example
// grammars of the bench workloads, and prefixes of them, both VM models give the same tree, error
// with its expectations, and units with every fused instruction decoded back to the first
// instruction of its run (vm.Program.Unfuse) as without. Every kind of fused run (vm.FusionKinds)
// must be fused and run by some of the inputs that the test compares, which it finds by making the
// instructions of the kind traps in a program compiled alike (vm.Program.TrapFusion). The reference build fuses nothing, so
// there the test only checks that it unfuses nothing.
func TestVMFusionPinned(t *testing.T) {
	t.Parallel()
	paths, err := filepath.Glob("../../../testdata/grammars/*/*.sxir")
	if err != nil || len(paths) == 0 {
		t.Fatalf("no grammars: %v", err)
	}
	var cases []fusionCase
	for _, path := range paths {
		src, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		cases = append(cases, fusionCase{filepath.Base(filepath.Dir(path)), string(src), grammarCorpus(t, path)})
	}
	for _, e := range []struct{ path, input string }{
		{"../../../examples/minilang/minilang.sxir", inputs.MinilangInput(4, 0)},
		{"../../../examples/minilang/minilang.sxir", inputs.MinilangInput(4, 3)},
		{"../../../examples/calculator/calc_lr.sxir", inputs.ArithInput(40)},
	} {
		src, err := os.ReadFile(e.path)
		if err != nil {
			t.Fatal(err)
		}
		cases = append(cases, fusionCase{fmt.Sprintf("%s %d", filepath.Base(e.path), len(cases)), string(src), prefixes(e.input)})
	}
	var mu sync.Mutex
	fused, ran := map[string]int{}, map[string]bool{}
	t.Run("grammars", func(t *testing.T) {
		for _, c := range cases {
			t.Run(c.name, func(t *testing.T) {
				t.Parallel()
				counts, runs := pinFusion(t, c)
				mu.Lock()
				defer mu.Unlock()
				for k, n := range counts {
					fused[k] += n
				}
				for k := range runs {
					ran[k] = true
				}
			})
		}
	})
	if !fuseInVM {
		if len(fused) != 0 {
			t.Errorf("the reference build fused %v", fused)
		}
		return
	}
	for _, k := range vm.FusionKinds() {
		switch {
		case fused[k] == 0:
			t.Errorf("no grammar has a fused run of kind %s: the test compares none", k)
		case !ran[k]:
			t.Errorf("no parse runs a fused run of kind %s (%d fused): the test compares none", k, fused[k])
		}
		t.Logf("kind %s: %d instructions fused, run: %v", k, fused[k], ran[k])
	}
}

// pinFusion compares the parses of the inputs of c with and without fusion on both VM models, and
// returns the fused instructions of each kind in the programs and the kinds that the parses run.
func pinFusion(t *testing.T, c fusionCase) (counts map[string]int, runs map[string]bool) {
	// The parses that fault on traps run on a program of their own, so that no state that a faulted
	// parse leaves behind can reach the parses that the test compares.
	prog, trapProg := mustCompile(t, c.src), mustCompile(t, c.src)
	type outcome struct {
		tree, err string
		units     uint64
	}
	parse := func(prog *Program, in string, b Backend) (o outcome, trapped bool) {
		defer func() {
			if v := recover(); v != nil {
				if !strings.Contains(fmt.Sprint(v), "internal error: vm:") {
					panic(v)
				}
				trapped = true
			}
		}()
		n, msg, used := parseChargedOpts(t, prog, in, ParseOptions{Backend: b, Expectations: true})
		tree := "<nil>"
		if n.IsValid() {
			tree = n.String()
		}
		return outcome{tree, msg, used}, strings.Contains(msg, "internal error: vm:")
	}
	backends := []Backend{Bytecode, BytecodeIterative}
	type key struct {
		in int
		b  Backend
	}
	want := map[key]outcome{}
	for i, in := range c.inputs {
		for _, b := range backends {
			o, trapped := parse(prog, in, b)
			if trapped {
				t.Fatalf("%v, input of %d bytes: the fused decode faults: %s", b, len(in), o.err)
			}
			want[key{i, b}] = o
		}
	}
	vmsOf := func(prog *Program) []*vm.Program {
		var programs []*vm.Program
		for _, b := range backends {
			for _, f := range []state.Family{state.Inlined, state.CallPreserving} {
				v, err := prog.prepareVM(b, f)
				if err != nil {
					t.Fatal(err)
				}
				programs = append(programs, v)
			}
		}
		return programs
	}
	programs, traps := vmsOf(prog), vmsOf(trapProg)
	// Each kind that the programs fuse is run if a parse faults with its instructions as traps; the
	// two programs are compiled alike, so they fuse the same instructions.
	runs = map[string]bool{}
	for _, k := range vm.FusionKinds() {
		var restore []func()
		for _, v := range traps {
			restore = append(restore, v.TrapFusion(k))
		}
	inputs:
		for _, in := range c.inputs {
			for _, b := range backends {
				if _, trapped := parse(trapProg, in, b); trapped {
					runs[k] = true
					break inputs
				}
			}
		}
		for _, r := range restore {
			r()
		}
	}
	counts = map[string]int{}
	for _, v := range programs {
		refuse, n := v.Unfuse()
		t.Cleanup(refuse)
		for k, m := range n {
			counts[k] += m
		}
	}
	for k, w := range want {
		got, trapped := parse(prog, c.inputs[k.in], k.b)
		if trapped || got != w {
			t.Errorf("%v, input of %d bytes: fused err %s units %d; unfused err %s units %d; trees equal: %v",
				k.b, len(c.inputs[k.in]), w.err, w.units, got.err, got.units, got.tree == w.tree)
		}
	}
	return counts, runs
}

// prefixes returns in and prefixes of it, which end the input inside its constructs, as
// grammarCorpus takes them.
func prefixes(in string) []string {
	out := []string{in}
	for _, k := range []int{1, 2, 3, 5, 8} {
		if cut := len(in) * k / 9; cut > 0 && utf8.ValidString(in[:cut]) {
			out = append(out, in[:cut])
		}
	}
	return out
}
