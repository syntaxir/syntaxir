//go:build sxir_long && !sxir_budget_controls_reference

package engine

import (
	"os"
	"path/filepath"
	"slices"
	"testing"

	"syntaxir.dev/sxir/internal/runtime/program"
	"syntaxir.dev/sxir/internal/testing/codegentest"
	"syntaxir.dev/sxir/pkg/bytecode"
	sxirruntime "syntaxir.dev/sxir/pkg/runtime"
	sxirinput "syntaxir.dev/sxir/pkg/runtime/input"
)

// TestReaderCommitsCorpus checks the compiler's commit points on the testdata grammars: with
// reader-commits on, each module passes the validation of a loaded module, whose load rule rejects a
// reset to a state that no held anchor keeps across a commit and an UNANCHOR of a register that no
// ANCHOR wrote, and a reader parse of each sample, and of prefixes of it, on both VMs and in both
// units gives what the string parse gives, and marks the commit points that it marks with each fused
// instruction composed of the instructions it stands for.
func TestReaderCommitsCorpus(t *testing.T) {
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
			prog, m := compileReaderCommits(t, string(src), 1)
			plain, _ := composedReaderCommits(t, string(src))
			if err := program.ValidateModule(m); err != nil {
				t.Fatalf("the compiler's module fails validation: %v", err)
			}
			if ops := moduleOps(m); ops[bytecode.FlowCommit]+ops[bytecode.FlowCommitIf] == 0 {
				t.Errorf("the module has no commit point")
			}
			for _, in := range grammarCorpus(t, path) {
				for _, b := range []Backend{Bytecode, BytecodeIterative} {
					for _, u := range []sxirinput.PositionUnit{sxirinput.Bytes, sxirinput.CodePoints} {
						o := ParseOptions{Backend: b, Unit: u}
						var want, got sxirruntime.ComputeReport
						o.ComputeReport = &want
						n, err := prog.ParseWith("", in, o)
						ws := codegentest.ResultJSON(n, err)
						o.ComputeReport, o.Tune.PoisonDropped = &got, true
						n, err = prog.ParseReaderWith("", &budgetStreamReader{chunks: chunks(in, 7)}, o)
						if gs := codegentest.ResultJSON(n, err); gs != ws || got.Units != want.Units {
							t.Errorf("%s/%s, input of %d bytes: the reader parse differs from the string parse (%d and %d units)\n string %.300s\n reader %.300s", b, u, len(in), want.Units, got.Units, ws, gs)
						}
						fused, ferr := scanCommitTrace(t, prog, in, ParseOptions{Backend: b, Unit: u})
						composed, cerr := scanCommitTrace(t, plain, in, ParseOptions{Backend: b, Unit: u})
						if !slices.Equal(fused, composed) || (ferr == nil) != (cerr == nil) {
							t.Errorf("%s/%s, input of %d bytes: commit points %v (%v), composed %v (%v)", b, u, len(in), fused, ferr, composed, cerr)
						}
					}
				}
			}
		})
	}
}
