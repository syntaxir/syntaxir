package print_test

import (
	"os"
	"path/filepath"
	"testing"

	"syntaxir.dev/sxir/internal/backend/codegen/common"
	"syntaxir.dev/sxir/internal/testing/childexec"
	"syntaxir.dev/sxir/internal/testing/codegentest"
)

// The generated Go parsers name the passes of their trace events and split their compute report by
// pass, in a batch parse, a Document parse and a stream of an invalid input.
func TestGeneratedRecoveryPasses(t *testing.T) {
	t.Parallel()
	codegentest.NeedsBudgetControls(t)
	if testing.Short() {
		t.Skip("builds a generated parser")
	}
	g, err := parseTest("rule main = item+ #stream $$\nrule item = (word \";\") #recover(skip=[^;]* \";\")\nrule word = [a-z]+")
	if err != nil {
		t.Fatal(err)
	}
	code, err := codegentest.GenerateCode(t, g, common.GenOptions{Package: "passes", Start: "main", Observability: true, Document: true, Stream: true})
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	for name, data := range map[string][]byte{"go.mod": []byte(codegentest.GoMod("passes")), "parser.go": code, "passes_test.go": []byte(generatedRecoveryPassConsumer)} {
		if err := os.WriteFile(filepath.Join(dir, name), data, 0644); err != nil {
			t.Fatal(err)
		}
	}
	cmd := childexec.Command("go", "test", "-count=1", "./...")
	cmd.Dir = dir
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("generated passes: %v\n%s", err, out)
	}
}

const generatedRecoveryPassConsumer = `package passes

import (
	"slices"
	"strings"
	"testing"

	sxirruntime "syntaxir.dev/sxir/pkg/runtime"
	sxirinstrument "syntaxir.dev/sxir/pkg/runtime/instrument"
)

func TestPasses(t *testing.T) {
	const input = "a;1;b;"
	for name, parse := range map[string]func(...ParseOption) error{
		"batch": func(opts ...ParseOption) error { _, err := Parse(input, opts...); return err },
		"document": func(opts ...ParseOption) error {
			d, err := NewDocument(input)
			if err != nil {
				return err
			}
			_, err = d.Parse(opts...)
			return err
		},
		"stream": func(opts ...ParseOption) error {
			return ParseStream(strings.NewReader(input), func(Node) error { return nil }, opts...)
		},
	} {
		var passes []sxirinstrument.Pass
		var report sxirruntime.ComputeReport
		err := parse(sxirruntime.WithComputeReport(&report), sxirruntime.WithTrace(func(e sxirinstrument.TraceEvent) { passes = append(passes, e.Pass) }))
		if err == nil {
			t.Fatal(name, "no error")
		}
		if got := slices.Compact(passes); !slices.Equal(got, []sxirinstrument.Pass{sxirinstrument.PassStrict, sxirinstrument.PassRecovery}) {
			t.Error(name, "trace passes", got, err)
		}
		if report.StrictUnits == 0 || report.RecoveryUnits == 0 || report.StrictUnits+report.RecoveryUnits != report.Units {
			t.Error(name, "report", report)
		}
	}
}
`
