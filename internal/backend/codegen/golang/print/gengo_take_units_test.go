package print_test

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"syntaxir.dev/sxir/internal/backend/codegen/common"
	"syntaxir.dev/sxir/internal/runtime/engine"
	"syntaxir.dev/sxir/internal/testing/childexec"
	"syntaxir.dev/sxir/internal/testing/codegentest"
	"syntaxir.dev/sxir/internal/testing/enginetest"
	"syntaxir.dev/sxir/pkg/runtime/input"
	"syntaxir.dev/sxir/pkg/runtime/value"
)

// TestGeneratedTakeUnitsAgreeWithEngine holds the units of the parses of generated Go whose walks take
// records (codegentest.TakeUnitsCases), a Node parse, a typed one and a stream, to the engine's.
func TestGeneratedTakeUnitsAgreeWithEngine(t *testing.T) {
	t.Parallel()
	goBin := skipRunsGoBin(t)
	codegentest.NeedsBudgetControls(t)
	dir := t.TempDir()
	var imports, runs strings.Builder
	var want []string
	for i, c := range codegentest.TakeUnitsCases {
		g, err := parseTest(c.Grammar)
		if err != nil {
			t.Fatal(err)
		}
		codegentest.GeneratePackageIn(t, dir, "takeunits", fmt.Sprintf("g%d", i), g, common.GenOptions{Start: "main", Lib: common.LibImport, Types: true, Stream: true})
		fmt.Fprintf(&imports, "\tg%d \"takeunits/g%d\"\n", i, i)
		fmt.Fprintf(&runs, `	report("node", func(n *uint64) error { _, err := g%[1]d.Parse(%[2]q, sxirruntime.WithComputeReport(n)); return err })
	report("typed", func(n *uint64) error { _, err := g%[1]d.ParseValue(%[2]q, sxirruntime.WithComputeReport(n)); return err })
	report("stream", func(n *uint64) error {
		return g%[1]d.ParseStream(strings.NewReader(%[2]q), func(g%[1]d.Node) error { return nil }, sxirruntime.WithComputeReport(n))
	})
`, i, c.Text)
		prog := enginetest.MustCompile(t, c.Grammar)
		var batch, stream uint64
		if _, err := prog.ParseWith("main", c.Text, engine.ParseOptions{Unit: input.Bytes, ComputeReport: &batch}); err != nil {
			t.Fatal(err)
		}
		if err := prog.ParseStreamWith("main", strings.NewReader(c.Text), func(value.Node) error { return nil }, engine.ParseOptions{Unit: input.Bytes, ComputeReport: &stream}); err != nil {
			t.Fatal(err)
		}
		want = append(want, fmt.Sprintf("node %d <nil>", batch), fmt.Sprintf("typed %d <nil>", batch), fmt.Sprintf("stream %d <nil>", stream))
	}
	for name, content := range map[string]string{
		"go.mod": codegentest.GoModAt("takeunits", codegentest.PatchedLib(t)),
		"main.go": "package main\n\nimport (\n\t\"fmt\"\n\t\"strings\"\n\n" + imports.String() +
			"\tsxirruntime \"syntaxir.dev/sxir/pkg/runtime\"\n)\n\n" +
			"func report(kind string, parse func(*uint64) error) {\n\tvar n uint64\n\terr := parse(&n)\n\tfmt.Println(kind, n, err)\n}\n\n" +
			"func main() {\n" + runs.String() + "}\n",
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
	if got, w := strings.TrimSpace(string(out)), strings.Join(want, "\n"); got != w {
		t.Errorf("the generated parsers count\n%s\nthe engine\n%s", got, w)
	}
}
