package print_test

import (
	"fmt"
	"testing"

	"syntaxir.dev/sxir/internal/backend/codegen/common"
	"syntaxir.dev/sxir/internal/runtime/engine"
	"syntaxir.dev/sxir/internal/testing/codegentest"
	"syntaxir.dev/sxir/internal/testing/enginetest"
	"syntaxir.dev/sxir/pkg/runtime/input"
)

// TestTSTakeUnitsAgreeWithEngine holds the units of the parses of generated TypeScript whose walks take
// records (codegentest.TakeUnitsCases), a parse and a stream, to the engine's.
func TestTSTakeUnitsAgreeWithEngine(t *testing.T) {
	t.Parallel()
	codegentest.NeedsBudgetControls(t)
	for _, c := range codegentest.TakeUnitsCases {
		t.Run(c.Name, func(t *testing.T) {
			t.Parallel()
			g, err := parseTest(c.Grammar)
			if err != nil {
				t.Fatal(err)
			}
			var units uint64
			if _, err := enginetest.MustCompile(t, c.Grammar).ParseWith("main", c.Text, engine.ParseOptions{Unit: input.Bytes, ComputeReport: &units}); err != nil {
				t.Fatal(err)
			}
			out := codegentest.RunTSGrammarScriptWith(t, g, fmt.Sprintf(`import * as p from "./parser.ts";
const report: p.ComputeReport = { units: 0 };
const r = p.parseWithOptions(%q, { computeReport: report });
console.log(report.units + " " + r.error);
`, c.Text), common.GenOptions{Start: "main"})
			if want := fmt.Sprintf("%d null\n", units); out != want {
				t.Errorf("the generated parser reports %q, the engine %q", out, want)
			}
			for _, m := range streamOracleMismatches(t, c.Grammar, []string{c.Text}, streamOptions{}, nil) {
				t.Error(m)
			}
		})
	}
}
