package print_test

import (
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"testing"

	"syntaxir.dev/sxir/internal/backend/codegen/common"
	"syntaxir.dev/sxir/internal/testing/childexec"
	"syntaxir.dev/sxir/internal/testing/codegentest"
)

// TestGeneratedMemoJoin checks that a store in a generated Go parser never narrows the calls that
// the entry of a key answers, as in the engine: Parse, ParseValue and Recognize, without and with
// limit controls, evaluate the rule k of each run of codegentest.MemoJoinCases as often as the
// engine does.
func TestGeneratedMemoJoin(t *testing.T) {
	t.Parallel()
	codegentest.EachMode(t, testGeneratedMemoJoin)
}

func testGeneratedMemoJoin(t *testing.T) {
	if testing.Short() {
		t.Skip("builds generated code")
	}
	goBin := filepath.Join(runtime.GOROOT(), "bin", "go")
	if _, err := os.Stat(goBin); err != nil {
		t.Skip("go command not found")
	}
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "go.mod"), []byte(codegentest.GoMod("codegentest")), 0o644); err != nil {
		t.Fatal(err)
	}
	type run struct {
		c   codegentest.MemoJoinCase
		run codegentest.MemoJoinRun
	}
	var runs []run
	var imports, calls strings.Builder
	for _, c := range codegentest.MemoJoinCases() {
		for _, r := range c.Runs {
			i := len(runs)
			runs = append(runs, run{c, r})
			in := strconv.Quote(r.Input)
			// g has no limit controls; l has them, under the default limits.
			for _, pkg := range []string{fmt.Sprintf("g%d", i), fmt.Sprintf("l%d", i)} {
				codegentest.GeneratePackage(t, dir, pkg, mustParse(r.Src), common.GenOptions{Start: "s", Types: true, Recognize: true, Observability: true, NoLimitControls: pkg[0] != 'l'})
				fmt.Fprintf(&imports, "\t%q\n", "codegentest/"+pkg)
				for _, op := range []string{"_, _ = %s.Parse(%s, sxirruntime.WithProfile(&p))", "_, _ = %s.ParseValue(%s, sxirruntime.WithProfile(&p))", "_ = %s.Recognize(%s, sxirruntime.WithProfile(&p))"} {
					fmt.Fprintf(&calls, "\t{ var p sxirinstrument.Profile; "+op+"; fmt.Print(evals(p), \" \") }\n", pkg, in)
				}
			}
			calls.WriteString("\tfmt.Println()\n")
		}
	}
	main := `package main

import (
	"fmt"

	sxirruntime "syntaxir.dev/sxir/pkg/runtime"
	sxirinstrument "syntaxir.dev/sxir/pkg/runtime/instrument"
` + imports.String() + `)

func evals(p sxirinstrument.Profile) int {
	for _, r := range p.Snapshot().Rules {
		if r.Rule == "k" {
			return r.Evals
		}
	}
	return -1
}

func main() {
` + calls.String() + `}
`
	if err := os.WriteFile(filepath.Join(dir, "main.go"), []byte(main), 0o644); err != nil {
		t.Fatal(err)
	}
	cmd := childexec.Command(goBin, "run", ".")
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), codegentest.GoFlagsEnv, "GOTOOLCHAIN=local")
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("go run: %v\n%s", err, out)
	}
	lines := strings.Split(strings.TrimSuffix(string(out), "\n"), "\n")
	if len(lines) != len(runs) {
		t.Fatalf("got %d lines, want %d\n%s", len(lines), len(runs), out)
	}
	for i, r := range runs {
		got := strings.Fields(lines[i])
		want := strings.Fields(strings.Repeat(fmt.Sprintf("%d %d %d ", r.c.Evals, r.c.Evals, r.c.Recognized), 2))
		if strings.Join(got, " ") != strings.Join(want, " ") {
			t.Errorf("%s (%d units of input): k evaluated %v times (Parse, ParseValue, Recognize; then with limit controls), want %v", r.c.Name, len(r.run.Input), got, want)
		}
	}
}
