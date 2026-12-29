package print_test

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	"syntaxir.dev/sxir/internal/backend/codegen/common"
	"syntaxir.dev/sxir/internal/frontend/check"
	"syntaxir.dev/sxir/internal/runtime/engine"
	"syntaxir.dev/sxir/internal/testing/codegentest"
	"syntaxir.dev/sxir/internal/testing/enginetest"
	"syntaxir.dev/sxir/pkg/grammar/ast"
	sxirruntime "syntaxir.dev/sxir/pkg/runtime"
	"syntaxir.dev/sxir/pkg/runtime/input"
	"syntaxir.dev/sxir/pkg/runtime/value"
)

// inputLimitScript parses each input under every Input limit below its length, in both units and two
// sizes of chunks, untyped and typed, and under every compute limit up to one past the units that the
// parse counts without one. It prints the units of the untyped parses without a compute limit, and the
// runs that do not end with the compute limit if and only if they counted more units.
const inputLimitScript = `import { Bytes, CodePoints, createStream, createStreamValue } from "./parser.ts";
const inputs: string[] = INPUTS;
const run = (create: typeof createStream | typeof createStreamValue, input: Uint8Array, unit: typeof Bytes | typeof CodePoints, chunk: number, k: number, compute: number) => {
  const report = { units: 0 };
  const { stream, error } = create({ unit, computeReport: report, limits: { input: k, compute } });
  if (stream === null) throw error;
  for (let i = 0; i < input.length; i += chunk) {
    const r = stream.feed(input.slice(i, i + chunk), i + chunk >= input.length);
    if (r.state !== "waiting") return { units: report.units, end: String((r.error as { kind?: string } | null)?.kind ?? r.error) };
  }
  throw new Error("the stream waits after its input");
};
for (const text of inputs) {
  const input = new TextEncoder().encode(text);
  for (const [unit, length] of [[CodePoints, [...text].length], [Bytes, input.length]] as const) {
    for (let k = 1; k < length; k++) {
      for (const chunk of [1, 64]) {
        for (const create of [createStream, createStreamValue]) {
          const name = JSON.stringify(text) + " bytes " + (unit === Bytes) + " Input " + k;
          const free = run(create, input, unit, chunk, k, Number.MAX_SAFE_INTEGER);
          if (create === createStream) console.log("total " + name + ": " + free.units + " units, " + free.end);
          for (let c = 1; c <= free.units + 1; c++) {
            const { end } = run(create, input, unit, chunk, k, c);
            if (end !== (free.units > c ? "compute-limit" : free.end)) console.log("broken " + name + " chunk " + chunk + " Compute " + c + " of " + free.units + " units: " + end);
          }
        }
      }
    }
  }
}
`

// inputLimitLines returns the lines of inputLimitScript for the case c, whose parser patch changes, and the
// lines that the engine gives for its parses without a compute limit.
func inputLimitLines(t *testing.T, c codegentest.Case, patch func(string) string) (got, want []string) {
	g, err := parseTest(c.Src)
	if err != nil {
		t.Fatal(err)
	}
	inputs, err := json.Marshal(c.Inputs)
	if err != nil {
		t.Fatal(err)
	}
	out := codegentest.RunTSGrammarScriptBundle(t, g, strings.Replace(inputLimitScript, "INPUTS", string(inputs), 1), common.GenOptions{Start: "main", Types: true}, func(g *ast.Grammar, opts common.GenOptions) ([]byte, error) {
		code, err := codegentest.GenerateTSStreamBundle(g, opts)
		return []byte(patch(string(code))), err
	})
	prog := enginetest.MustCompile(t, c.Src, check.Options{})
	for _, in := range c.Inputs {
		for _, bytes := range []bool{false, true} {
			o := engine.ParseOptions{Unit: input.CodePoints}
			n := len([]rune(in))
			if bytes {
				o.Unit, n = input.Bytes, len(in)
			}
			for k := 1; k < n; k++ {
				var units uint64
				o.ComputeReport, o.Limits = &units, sxirruntime.Limits{Input: uint64(k), Compute: sxirruntime.Unlimited}
				if err := prog.ParseStreamWith("main", strings.NewReader(in), func(value.Node) error { return nil }, o); err == nil {
					t.Fatalf("%s: %q has no error under Input %d", c.Name, in, k)
				}
				want = append(want, fmt.Sprintf("total %q bytes %v Input %d: %d units, input-limit", in, bytes, k, units))
			}
		}
	}
	return strings.Split(strings.TrimSpace(out), "\n"), want
}

// TestTSInputLimitAfterComputeLimit checks that a stream of a TypeScript parser that demands a unit past its Input
// limit ends with its compute limit if and only if it counted more units before that demand, and that
// it counts the units that the engine counts. A parser without the check must break it.
func TestTSInputLimitAfterComputeLimit(t *testing.T) {
	t.Parallel()
	codegentest.NeedsBudgetControls(t)
	for _, c := range codegentest.ReaderEndCases() {
		t.Run(c.Name, func(t *testing.T) {
			t.Parallel()
			got, want := inputLimitLines(t, c, func(code string) string { return code })
			known := map[string]bool{}
			for _, w := range want {
				known[w] = true
			}
			for _, l := range got {
				if !known[l] {
					t.Errorf("not in the engine: %s", l)
				}
			}
			if len(got) != 2*len(want) {
				t.Errorf("%d lines, want %d", len(got), 2*len(want))
			}
			const check = "      this.endUnits(false);\n      throw"
			mutant, _ := inputLimitLines(t, c, func(code string) string {
				if strings.Count(code, check) != 1 {
					t.Fatalf("the parser has %d checks before the Input limit, want 1", strings.Count(code, check))
				}
				return strings.Replace(code, check, "      throw", 1)
			})
			if !strings.Contains(strings.Join(mutant, "\n"), "broken ") {
				t.Error("a parser without the check before the Input limit breaks no run")
			}
		})
	}
}
