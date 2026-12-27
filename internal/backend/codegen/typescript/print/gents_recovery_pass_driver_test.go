package print_test

import (
	"testing"

	"syntaxir.dev/sxir/internal/backend/codegen/common"
	"syntaxir.dev/sxir/internal/testing/codegentest"
)

// The generated TypeScript parsers name the passes of their trace events and split their compute
// report by pass, in a batch parse and a Document parse of an invalid input.
func TestGeneratedTSRecoveryPasses(t *testing.T) {
	t.Parallel()
	g, err := parseTest("rule main = item+ $$\nrule item = (word \";\") #recover(skip=[^;]* \";\")\nrule word = [a-z]+")
	if err != nil {
		t.Fatal(err)
	}
	out := codegentest.RunTSGrammarScriptWith(t, g, `import * as p from "./parser.ts";
declare const process: { exit(code: number): never };
function fail(why: string): never { console.log(why); return process.exit(0); }
const input = "a;1;b;";
const entries: [string, (o: p.ParseOptions) => Error | null][] = [
  ["parse", o => p.parseWithOptions(input, o).error],
  ["document", o => p.createDocument(input).document!.parse(o).error],
];
for (const [name, run] of entries) {
  const passes: string[] = [];
  const report: p.ComputeReport = { units: 0, strictUnits: 0, recoveryUnits: 0 };
  const error = run({ computeReport: report, trace: e => { if (passes[passes.length - 1] !== e.pass) passes.push(e.pass); } });
  if (error === null) fail(name + " no error");
  if (passes.join(" ") !== "strict recovery") fail(name + " trace passes " + passes.join(" "));
  if (!(report.strictUnits > 0 && report.recoveryUnits > 0 && report.strictUnits + report.recoveryUnits === report.units)) fail(name + " report " + JSON.stringify(report));
}
console.log("ok");
`, common.GenOptions{Start: "main", Document: true, Observability: true})
	if out != "ok\n" {
		t.Fatalf("got %q", out)
	}
}
