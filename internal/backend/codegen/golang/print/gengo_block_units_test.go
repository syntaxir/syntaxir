package print_test

import (
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"syntaxir.dev/sxir/internal/backend/codegen/common"
	"syntaxir.dev/sxir/internal/backend/codegen/golang/print"
	"syntaxir.dev/sxir/internal/testing/childexec"
	"syntaxir.dev/sxir/internal/testing/codegentest"
)

// blockCheckConsumer parses a long input with each parser under a small compute limit and prints the
// units that the limit error reports.
const blockCheckConsumer = `package main

import (
	"errors"
	"fmt"
	"strings"

	sxirruntime "syntaxir.dev/sxir/pkg/runtime"
	"blockcheck/good"
	"blockcheck/bad"
)

func used(err error) uint64 {
	var le *sxirruntime.LimitError
	if !errors.As(err, &le) {
		panic(fmt.Sprintf("no limit error: %v", err))
	}
	return le.Used
}

func main() {
	in := strings.Repeat("ab;", LINES)
	o := sxirruntime.WithLimits(sxirruntime.Limits{Compute: LIMIT})
	_, err := good.Parse(in, o)
	fmt.Println(used(err))
	_, err = bad.Parse(in, o)
	fmt.Println(used(err))
}
`

// TestBlockUnitsCheckBound checks the check that a parser generated with block units prints: it reads
// the counter with the input in the position, so a parse past the compute limit stops within the
// overshoot of the limit (Checks and Interruptions, spec/runtime/parsing.md). Its mutant, a check
// that reads only the base of the counter, sees none of the input that the loop's terminals advance
// over (the loop makes no call and no fold until its last iteration fails), so the parse runs on to
// the check at its end.
func TestBlockUnitsCheckBound(t *testing.T) {
	t.Parallel()
	goBin := skipRunsGoBin(t)
	codegentest.NeedsBudgetControls(t)
	g, err := parseTest("@start\nrule main = ([a-z] [a-z] \";\")* $$\n")
	if err != nil {
		t.Fatal(err)
	}
	const (
		lines = 20000 // the parse counts 3 units for each
		limit = 1000
		// bound is the limit with its overshoot, K + B (Checks and Interruptions): K is 4096 for this
		// grammar, and B, the most units between two checks in its loop, is well below the rest.
		bound = limit + 4096 + 64
	)
	dir := t.TempDir()
	opts := common.GenOptions{Start: "main", Opt: map[string]int{print.BlockUnits: 1}}
	parser := codegentest.GeneratePackageIn(t, dir, "blockcheck", "good", g, opts)
	check := ".Units+uint64(p.Pos-p.Adj) > p.UnitsCheck"
	if !strings.Contains(parser, check) {
		t.Fatalf("the parser prints no check of the counter %q", check)
	}
	codegentest.GeneratePackageIn(t, dir, "blockcheck", "bad", g, opts)
	path := filepath.Join(dir, "bad", "parser.go")
	src, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	bad := strings.ReplaceAll(string(src), check, ".Units > p.UnitsCheck")
	main := strings.NewReplacer("LINES", strconv.Itoa(lines), "LIMIT", strconv.Itoa(limit)).Replace(blockCheckConsumer)
	for name, content := range map[string]string{
		"go.mod":        codegentest.GoModAt("blockcheck", codegentest.LibCopy()),
		"main.go":       main,
		"bad/parser.go": bad,
	} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	cmd := childexec.Command(goBin, "run", ".")
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), codegentest.GoFlagsEnv, "GOTOOLCHAIN=local")
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("go run: %v\n%s", err, out)
	}
	f := strings.Fields(string(out))
	if len(f) != 2 {
		t.Fatalf("output %q", out)
	}
	good, _ := strconv.ParseUint(f[0], 10, 64)
	broken, _ := strconv.ParseUint(f[1], 10, 64)
	if good <= limit || good > bound {
		t.Errorf("the parse stopped at %d units, want past the limit %d and within %d", good, limit, bound)
	}
	if broken <= bound {
		t.Errorf("the mutant whose check reads only the base stopped at %d units, within the bound %d: the test does not see the check", broken, bound)
	}
}

// TestBlockUnitsSetting is the test of the block-units setting away from its default, which
// TestOptimizationDisabledParity cannot be: its parsers have no limit controls, and a parser without them
// counts no units, so the setting prints nothing different there. Here the parsers have limit controls:
// turning the setting on changes the code of the parity cases, and the parsers generated with it parse
// as the engine does and count the units the engine counts, which block units must keep (Compute Units,
// spec/runtime/parsing.md).
func TestBlockUnitsSetting(t *testing.T) {
	t.Parallel()
	goBin := skipRunsGoBin(t)
	codegentest.NeedsBudgetControls(t)
	cases := append(codegentest.FlagParityCases(), codegentest.EqualUnitsCases()...)
	on := common.GenOptions{Opt: map[string]int{print.BlockUnits: 1}}
	changed := false
	for _, c := range cases {
		g, err := parseTest(c.Src)
		if err != nil {
			t.Fatal(err)
		}
		plain, err := codegentest.GenerateCode(t, g, common.GenOptions{Types: true})
		if err != nil {
			t.Fatal(err)
		}
		block, err := codegentest.GenerateCode(t, g, common.GenOptions{Types: true, Opt: on.Opt})
		if err != nil {
			t.Fatal(err)
		}
		changed = changed || string(plain) != string(block)
	}
	if !changed {
		t.Fatal("the block-units setting changes no parser of the cases with limit controls")
	}
	for _, m := range codegentest.GeneratedParsersUnitsMismatches(t, goBin, cases, on, nil) {
		t.Error(m)
	}
}
