package print_test

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	"syntaxir.dev/sxir/internal/backend/codegen/common"
	"syntaxir.dev/sxir/internal/frontend/check"
	"syntaxir.dev/sxir/internal/testing/codegentest"
	"syntaxir.dev/sxir/internal/testing/compiletest"
	"syntaxir.dev/sxir/internal/testing/tooltest"
)

// TestOperatorsEmptyRecordEnds checks that the generated TypeScript parsers apply an operator that
// consumes no input in an expression that is no right operand, whatever an expression before it did
// (codegentest.EmptyRecordPair), with the carry an object and in the parser's fields, and that their
// results, typed values and units, those of recognitions too, are the engine's.
func TestOperatorsEmptyRecordEnds(t *testing.T) {
	t.Parallel()
	node := tooltest.RequireNode(t)
	cases := codegentest.EmptyRecordCases()
	for _, form := range carryForms {
		t.Run(form.name, func(t *testing.T) {
			t.Parallel()
			out := codegentest.TSParsersOutputs(t, node, cases, form.opts, nil)
			codegentest.CheckEmptyRecord(t, strings.Split(strings.TrimSuffix(out, "\n"), "\n"))
			for _, m := range codegentest.TSParsersUnitsMismatches(t, node, cases, form.opts, nil) {
				t.Error(m)
			}
			for _, m := range codegentest.TSTypedValuesMismatches(t, node, cases, form.opts, 0, nil) {
				t.Error(m)
			}
			for _, c := range cases {
				recognitionUnits(t, c, form.opts)
			}
		})
	}
}

// recognitionUnits compares the units of the recognitions of the inputs of c with the engine's.
func recognitionUnits(t *testing.T, c codegentest.Case, opts common.GenOptions) {
	t.Helper()
	g, err := compiletest.Parse(c.Src)
	if err != nil {
		t.Fatal(err)
	}
	inputs, _ := json.Marshal(c.Inputs)
	opts.Start, opts.Recognize = "main", true
	out := codegentest.RunTSGrammarScriptWith(t, g, `import { recognizeWithOptions } from "./parser.ts";
for (const s of `+string(inputs)+`) {
  const used = { units: 0 };
  recognizeWithOptions(s, { computeReport: used });
  console.log(used.units);
}
`, opts)
	reference := codegentest.Reference(t, c.Src, check.Options{})
	var want strings.Builder
	for _, in := range c.Inputs {
		var used uint64
		reference(in, false, true, 0, &used)
		fmt.Fprintln(&want, used)
	}
	if out != want.String() {
		t.Errorf("%s: units of the recognitions of %q:\n%s\nthe engine's:\n%s", c.Name, c.Inputs, out, want.String())
	}
}
