//go:build sxir_long

package engine

import (
	"os"
	"path/filepath"
	"testing"

	"syntaxir.dev/sxir/internal/runtime/program"
	"syntaxir.dev/sxir/internal/testing/codegentest"
	"syntaxir.dev/sxir/pkg/bytecode"
	sxirinput "syntaxir.dev/sxir/pkg/runtime/input"
)

// TestReaderCommitsCorpus checks the compiler's commit points on the testdata grammars: with
// reader-commits on, each module passes the validation of a loaded module, whose load rule rejects a
// reset to a state that no held anchor keeps across a commit and an UNANCHOR of a register that no
// ANCHOR wrote, and a reader parse of each sample, and of prefixes of it, on both VMs and in both
// units gives what the string parse gives.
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
						var want, got uint64
						o.ComputeReport = &want
						n, err := prog.ParseWith("", in, o)
						ws := codegentest.ResultJSON(n, err)
						o.ComputeReport = &got
						n, err = prog.ParseReaderWith("", &budgetStreamReader{chunks: chunks(in, 7)}, o)
						if gs := codegentest.ResultJSON(n, err); gs != ws || got != want {
							t.Errorf("%s/%s, input of %d bytes: the reader parse differs from the string parse (%d and %d units)\n string %.300s\n reader %.300s", b, u, len(in), want, got, ws, gs)
						}
					}
				}
			}
		})
	}
}
