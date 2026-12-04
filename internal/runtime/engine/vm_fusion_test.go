package engine

import (
	"os"
	"path/filepath"
	"testing"

	"syntaxir.dev/sxir/internal/runtime/state"
)

// TestVMFusionPinned pins the fused decode of the VMs (mechanism G270) to the decode with one VM
// instruction per Flow instruction: on the samples of the testdata grammars and prefixes of them,
// both VM models give the same tree, error with its expectations, and units with every fused
// instruction decoded back to the first instruction of its run (vm.Program.Unfuse) as without. The
// reference build fuses nothing, so there the test only checks that it unfuses nothing.
func TestVMFusionPinned(t *testing.T) {
	t.Parallel()
	paths, err := filepath.Glob("../../../testdata/grammars/*/*.sxir")
	if err != nil || len(paths) == 0 {
		t.Fatalf("no grammars: %v", err)
	}
	for _, path := range paths {
		t.Run(filepath.Base(filepath.Dir(path)), func(t *testing.T) {
			t.Parallel()
			src, err := os.ReadFile(path)
			if err != nil {
				t.Fatal(err)
			}
			prog := mustCompile(t, string(src))
			inputs := grammarCorpus(t, path)
			type outcome struct {
				tree, err string
				units     uint64
			}
			parse := func() map[[2]int]outcome {
				out := map[[2]int]outcome{}
				for i, in := range inputs {
					for _, b := range []Backend{Bytecode, BytecodeIterative} {
						n, msg, used := parseChargedOpts(t, prog, in, ParseOptions{Backend: b, Expectations: true})
						tree := "<nil>"
						if n != nil {
							tree = n.String()
						}
						out[[2]int{i, int(b)}] = outcome{tree, msg, used}
					}
				}
				return out
			}
			fused := parse()
			changed := 0
			for _, b := range []Backend{Bytecode, BytecodeIterative} {
				for _, f := range []state.Family{state.Inlined, state.CallPreserving} {
					v, err := prog.prepareVM(b, f)
					if err != nil {
						t.Fatal(err)
					}
					refuse, n := v.Unfuse()
					defer refuse()
					changed += n
				}
			}
			if changed == 0 && fuseInVM {
				t.Fatal("the VMs fused no instruction of the grammar: the test compares nothing")
			}
			for k, want := range parse() {
				if got := fused[k]; got != want {
					t.Errorf("%v, input of %d bytes: fused err %s units %d; unfused err %s units %d; trees equal: %v",
						Backend(k[1]), len(inputs[k[0]]), got.err, got.units, want.err, want.units, got.tree == want.tree)
				}
			}
		})
	}
}
