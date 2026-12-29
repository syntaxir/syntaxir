package print_test

import (
	"encoding/json"
	"strings"
	"testing"

	"syntaxir.dev/sxir/internal/backend/codegen/common"
	"syntaxir.dev/sxir/internal/testing/codegentest"
)

const guardDemandsScript = `import { createStream, createStreamValue } from "./parser.ts";
const inputs: string[] = INPUTS;
for (const text of inputs) for (const [name, create] of [["createStream", createStream], ["createStreamValue", createStreamValue]] as const) {
  const input = new TextEncoder().encode(text);
  const run = (k: number, compute: number) => {
    const report = { units: 0 };
    const { stream, error } = create({ computeReport: report, limits: { input: k, compute } });
    if (stream === null) throw error;
    for (let i = 0; i < input.length; i++) {
      const r = stream.feed(input.slice(i, i + 1), i + 1 === input.length);
      if (r.state !== "waiting") return { units: report.units, end: String((r.error as { kind?: string } | null)?.kind ?? r.error) };
    }
    throw new Error("the stream waits after its input");
  };
  for (let k = 1; k < input.length; k++) {
    const free = run(k, Number.MAX_SAFE_INTEGER);
    let least = 1;
    while (least < 1000 && run(k, least).end !== free.end) least++;
    console.log(name + ": " + JSON.stringify(text) + " under Input " + k + ": " + free.end + " at " + free.units + " units, needs Compute " + least);
  }
}
`

// TestTSGuardDemands checks that a stream that its Input limit ends counts the units that the plain
// evaluation counts before the demand, where a guard skips alternatives, as a parser without guards does.
func TestTSGuardDemands(t *testing.T) {
	t.Parallel()
	codegentest.NeedsBudgetControls(t)
	for _, c := range codegentest.GuardDemandCases() {
		t.Run(c.Name, func(t *testing.T) {
			t.Parallel()
			g, err := parseTest(c.Src)
			if err != nil {
				t.Fatal(err)
			}
			inputs, err := json.Marshal(c.Inputs)
			if err != nil {
				t.Fatal(err)
			}
			lines := func(off []string) []string {
				out := codegentest.RunTSGrammarScriptBundle(t, g, strings.Replace(guardDemandsScript, "INPUTS", string(inputs), 1),
					common.GenOptions{Start: "main", Types: true, NoOpt: off}, codegentest.GenerateTSStreamBundle)
				return strings.Split(strings.TrimSpace(out), "\n")
			}
			want, got := lines(codegentest.NoGuards), lines(nil)
			if len(want) != len(got) {
				t.Fatalf("%d runs with guards, %d without", len(got), len(want))
			}
			for i := range want {
				if got[i] != want[i] {
					t.Errorf("%s\n  without guards %s", got[i], want[i])
				}
			}
		})
	}
}
