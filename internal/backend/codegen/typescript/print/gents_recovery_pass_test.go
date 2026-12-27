package print_test

import (
	"testing"

	"syntaxir.dev/sxir/internal/backend/codegen/common"
	"syntaxir.dev/sxir/internal/testing/codegentest"
)

// The TypeScript library keeps what a parser shows of its passes as the engine does: the hook that
// starts the recovery pass labels the events and splits the compute report at the count it holds, a
// profile counts the calls of each pass apart, and an interruption of the recovery pass says so. The
// calls are fed to the library here; the driver of the passes of a generated parser calls the hook.
func TestTSLibraryRecoveryPasses(t *testing.T) {
	t.Parallel()
	g, err := parseTest(`rule main = "a"+ !.`)
	if err != nil {
		t.Fatal(err)
	}
	out := codegentest.RunTSGrammarScriptWith(t, g, `import * as p from "./parser.ts";
declare const process: { exit(code: number): never };
function fail(why: string): never { console.log(why); return process.exit(0); }
const lib = p as any;

// The hook of the parser.
let observed = 0;
const control = new lib.BudgetControl({ signal: null, budget: 0, memory: 0, profiles: [] });
const parser = { pass: "strict", units: 10, control, observation: { startRecoveryPass() { observed++; } } };
lib.Parser.prototype.startRecoveryPass.call(parser);
if (parser.pass !== "recovery" || control.pass !== "recovery" || observed !== 1) fail("hook: " + parser.pass + " " + control.pass + " " + observed);
const report: p.ComputeReport = { units: -1, strictUnits: -1, recoveryUnits: -1 };
control.report(report, 30);
if (report.units !== 30 || report.strictUnits !== 10 || report.recoveryUnits !== 20) fail("report " + JSON.stringify(report));

// A profile of one parse that runs both passes: main matches in the recovery pass only.
const profile = new p.Profile();
let time = 0;
const recorder = new lib.ProfileRecorder(profile, () => time++, {});
const event = (kind: string, pass: string, matched: boolean) => ({
  kind, pass, rule: "main", level: 0, depth: 1, pos: 0, lookahead: false, matched, end: matched ? 1 : 0, memo: false,
  evals: kind === "exit" ? 1 : 0, reusedElements: 0, examined: 1, skipReason: "",
});
for (const [pass, matched] of [["strict", false], ["recovery", true]] as const) {
  recorder.record(event("enter", pass, false));
  recorder.record(event("exit", pass, matched));
}
const s = profile.snapshot();
if (s.parses !== 1 || s.calls !== 2 || s.rules[0]!.repeats !== 0) fail("totals " + JSON.stringify(s));
const passes = s.passes!.map(x => [x.pass, x.parses, x.calls, x.rules[0]!.matched, x.rules[0]!.failed].join(" "));
if (passes.join(";") !== "strict 1 1 0 1;recovery 1 1 1 0") fail("passes " + passes.join(";"));

const stop = new p.ParseInterruptionError("compute-limit", 1, 2, 1, undefined, "", "recovery");
if (stop.pass !== "recovery" || !stop.message.endsWith(", in the recovery pass")) fail("stop " + stop.message);
console.log("ok");
`, common.GenOptions{Start: "main"})
	if out != "ok\n" {
		t.Fatalf("got %q", out)
	}
}
