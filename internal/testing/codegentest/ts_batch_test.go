package codegentest

import (
	"os"
	"path/filepath"
	"testing"

	"syntaxir.dev/sxir/internal/testing/tooltest"
)

// TestRunTSCCasesMatchesSeparateRuns checks that a batch of cases gives each case the verdict and the output
// of its own run: one good module, one bad module, and one global script (which is never batched).
func TestRunTSCCasesMatchesSeparateRuns(t *testing.T) {
	tsc := tooltest.RequireTSC(t)
	flags := []string{"--noEmit", "--strict"}
	write := func(src string) TSCCase {
		dir := t.TempDir()
		if err := os.WriteFile(filepath.Join(dir, "parser.ts"), []byte(src), 0o644); err != nil {
			t.Fatal(err)
		}
		return TSCCase{Dir: dir, Files: []string{"parser.ts"}}
	}
	cases := []TSCCase{
		write("export const n: number = 1;\n"),
		write("export const n: number = \"x\";\n"),
		write("const s: number = 1;\n"),
	}
	batch := RunTSCCases(tsc, flags, cases)
	if len(batch) != len(cases) {
		t.Fatalf("got %d runs for %d cases", len(batch), len(cases))
	}
	for i, c := range cases {
		alone := RunTSCCases(tsc, flags, []TSCCase{c})[0]
		if (batch[i].Err == nil) != (alone.Err == nil) || string(batch[i].Out) != string(alone.Out) {
			t.Errorf("case %d: batch gave err=%v out=%q, alone gives err=%v out=%q", i, batch[i].Err, batch[i].Out, alone.Err, alone.Out)
		}
	}
	if batch[0].Err != nil || batch[1].Err == nil || batch[2].Err != nil {
		t.Errorf("verdicts = %v, %v, %v; want pass, fail, pass", batch[0].Err, batch[1].Err, batch[2].Err)
	}
	if pass := RunTSCCases(tsc, flags, cases[:1]); pass[0].Err != nil {
		t.Errorf("good module alone: %v\n%s", pass[0].Err, pass[0].Out)
	}
	if pass := RunTSCCases(tsc, flags, []TSCCase{cases[0], write("export const m: string = \"y\";\n")}); pass[0].Err != nil || pass[1].Err != nil {
		t.Errorf("batch of two good modules: %v, %v", pass[0].Err, pass[1].Err)
	}
}
