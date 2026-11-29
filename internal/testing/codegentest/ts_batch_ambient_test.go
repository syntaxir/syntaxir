package codegentest

import (
	"os"
	"path/filepath"
	"testing"

	"syntaxir.dev/sxir/internal/testing/tooltest"
)

// TestRunTSCCasesKeepsAmbientCasesApart checks that a case which fails alone is not passed by a batch
// with a neighbour that declares into the global scope. The declaring case is excluded from the batch,
// so the neighbour's declaration cannot reach the case that uses it.
func TestRunTSCCasesKeepsAmbientCasesApart(t *testing.T) {
	tsc := tooltest.RequireTSC(t)
	flags := []string{"--noEmit", "--strict", "--lib", "es2020"}
	write := func(src string) TSCCase {
		dir := t.TempDir()
		if err := os.WriteFile(filepath.Join(dir, "parser.ts"), []byte(src), 0o644); err != nil {
			t.Fatal(err)
		}
		return TSCCase{Dir: dir, Files: []string{"parser.ts"}}
	}
	declaring := write("export {};\ndeclare global {\n  type NeedsGlobal = number;\n}\n")
	user := write("export const v: NeedsGlobal = 1;\n")
	other := write("export const n: number = 2;\n")
	cases := []TSCCase{declaring, user, other}
	batch := RunTSCCases(tsc, flags, cases)
	for i, c := range cases {
		alone := RunTSCCases(tsc, flags, []TSCCase{c})[0]
		if (batch[i].Err == nil) != (alone.Err == nil) || string(batch[i].Out) != string(alone.Out) {
			t.Errorf("case %d: batch gave err=%v out=%q, alone gives err=%v out=%q", i, batch[i].Err, batch[i].Out, alone.Err, alone.Out)
		}
	}
	if batch[0].Err != nil || batch[1].Err == nil || batch[2].Err != nil {
		t.Errorf("verdicts = %v, %v, %v; want pass, fail, pass", batch[0].Err, batch[1].Err, batch[2].Err)
	}
}
