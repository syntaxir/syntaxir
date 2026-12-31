package print_test

import (
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"testing"

	"syntaxir.dev/sxir/internal/backend/codegen/common"
	"syntaxir.dev/sxir/internal/runtime/engine"
	"syntaxir.dev/sxir/internal/testing/codegentest"
	sxirruntime "syntaxir.dev/sxir/pkg/runtime"
)

// What the two memos of a Document keep over its parses: the results that a resumed recovery pass stores
// under variables of the strict pass, and the drops of the recovery memo, with the strict memo and alone.

// tsResumeReachScript parses each of TEXTS twice in one Document, the second time after a drop of its
// history, and prints for each parse its result and that of a parse from scratch, its units, and the rule
// bodies that its recovery pass evaluated.
const tsResumeReachScript = `
import { createDocument, parseWithOptions } from "./parser.ts";

const texts: string[] = TEXTS;
const options = { missingTokens: 8, expectations: true };
const d = createDocument(texts[0]!, options).document!;
const show = (r: { node: unknown; error: unknown }) => JSON.stringify(r.node) + " " + String(r.error);
texts.forEach((text, i) => {
  if (i > 0) d.edit(0, texts[i - 1]!.length, text);
  for (let round = 0; round < 2; round++) {
    const report = { units: 0 };
    const got = show(d.parse({ computeReport: report }));
    console.log(JSON.stringify({ got, scratch: show(parseWithOptions(text, options)), units: report.units, recovery: d.stats().recovery.evaluated }));
    (d as any).memo.clear();
  }
});
`

// resumeReachParse is a line of tsResumeReachScript.
type resumeReachParse struct {
	Got, Scratch string
	Units        uint64
	Recovery     int
}

// TestGeneratedTSDocumentResumeReach checks that a recovery pass of a TypeScript Document which resumes
// with a string variable that the strict pass bound finds the results that it stores under it: both passes
// take the reach of assignments at the start of the parse (DocumentMemo.reach). The strict pass ends at the
// item without a digit behind it, so only the recovery pass evaluates word at the items after it, and a
// later call at the same place finds the result of the first. Each parse, after an edit and after a drop of
// the history, returns what a parse from scratch returns, and counts the units and evaluations of the
// engine's Document. The mutant that takes the reach at the start of each pass loses the results and
// evaluates word again.
func TestGeneratedTSDocumentResumeReach(t *testing.T) {
	t.Parallel()
	if testing.Short() {
		t.Skip("runs generated code")
	}
	const src = `var t string = ""
@start
rule main = h:[a-z] #atomic { t := text($h) } xs:item* #stream $$
rule item = word "1" / word "2" / word ";" #missing
rule word = w:[a-z] #atomic { t != text($w) }`
	const items = 5
	texts := []string{"ha1b" + strings.Repeat("c2", items), "ka1b" + strings.Repeat("c2", items), "ka1a1b" + strings.Repeat("c2", items+1)}
	list, err := json.Marshal(texts)
	if err != nil {
		t.Fatal(err)
	}
	run := func(mutate func(string) string) []resumeReachParse {
		lines := strictDocRun(t, src, strings.Replace(tsResumeReachScript, "TEXTS", string(list), 1), mutate)
		if len(lines) != 2*len(texts) {
			t.Fatalf("%d parses, want %d", len(lines), 2*len(texts))
		}
		parses := make([]resumeReachParse, len(lines))
		for i, l := range lines {
			if err := json.Unmarshal([]byte(l), &parses[i]); err != nil {
				t.Fatalf("%v: %s", err, l)
			}
		}
		return parses
	}
	parses := run(nil)
	perPass := run(replaceOnce("      d.reach = document.reach;\n", "      d.reach = document.assignments;\n"))

	var o engine.ParseOptions
	engine.Apply(&o, []sxirruntime.ParseOption{sxirruntime.WithMissingTokens(8), sxirruntime.WithExpectations()})
	d, err := mustCompile(t, src).NewDocumentWith("main", texts[0], o)
	if err != nil {
		t.Fatal(err)
	}
	for i, p := range parses {
		if i > 0 && i%2 == 0 {
			if err := d.Edit(0, len(texts[i/2-1]), texts[i/2]); err != nil {
				t.Fatal(err)
			}
		}
		var units uint64
		po := o
		po.ComputeReport = &units
		if _, err := d.ParseWith(po); err == nil {
			t.Fatalf("parse %d: the engine reports no error", i)
		}
		recovery := d.Stats().Recovery.Evaluated
		d.ResetHistory()
		if p.Got != p.Scratch {
			t.Errorf("parse %d:\n document     %s\n from scratch %s", i, p.Got, p.Scratch)
		}
		if p.Units != units || p.Recovery != recovery {
			t.Errorf("parse %d counts %d units and evaluates %d bodies in the recovery pass, the engine's Document %d and %d", i, p.Units, p.Recovery, units, recovery)
		}
		if m := perPass[i]; m.Recovery <= p.Recovery || m.Units <= p.Units {
			t.Errorf("parse %d: %d bodies and %d units with the reach per pass, %d and %d without; want more", i, m.Recovery, m.Units, p.Recovery, p.Units)
		}
	}
}

// tsDropsScript makes each drop of the memos of a Document that recovered before and prints, for each, its
// name and what it left wrong, "ok" for nothing.
const tsDropsScript = `
import * as P from "./parser.ts";

const p = P as any;
const options = { missingTokens: 8 };
const lines = "ab;\n";
const text = lines.repeat(50) + "1\n" + lines.repeat(50);
const show = (r: any) => JSON.stringify(r.node) + " " + String(r.error);
const history = (input: string): any => {
  const d = p.createDocument(input, options).document;
  d.parse();
  return d;
};
const report = (name: string, check: () => string) => {
  let found: string;
  try {
    found = check();
  } catch (e) {
    found = "throws " + String(e);
  }
  console.log(name + ": " + (found || "ok"));
};
// left tells what a drop of both memos left behind.
const left = (d: any): string => {
  const m = d.memo;
  if (m.strict.entries !== 0 || m.strict.runs !== null) return "the strict memo stayed";
  if (m.recovery.entries !== 0 || m.recovery.slots.length !== 0 || m.recovery.runs !== null) return "the recovery memo stayed";
  if (m.edits.length !== 0) return "the edits stayed";
  return show(d.parse()) === show(p.parseWithOptions(d.text(), options)) ? "" : "the next parse differs from one from scratch";
};
const full = (d: any) => {
  if (d.memo.strict.entries === 0 || d.memo.recovery.entries === 0) throw new Error("a memo is empty before the drop");
};
report("full log", () => {
  const d = history(text);
  full(d);
  for (let i = 0; i <= 1 << 16; i++) d.edit(0, 1, "a");
  return left(d);
});
report("compute limit", () => {
  const d = history(text);
  full(d);
  d.edit(0, 1, "b");
  if (d.parse({ limits: { compute: 1 } }).error?.kind !== "compute-limit") return "no compute stop";
  return left(d);
});
// Each observation of the signal in turn finds it canceled: in the strict pass, between the passes and in
// the recovery pass.
report("cancellation", () => {
  // The strict pass counts what the parse of a Document without recovery and with the same history does.
  const strict = { units: 0 };
  const off = p.createDocument(text, { withoutRecovery: true }).document;
  off.parse();
  off.edit(0, 1, "b");
  off.parse({ computeReport: strict });
  let between = false;
  for (let k = 1; ; k++) {
    const d = history(text), units = { units: 0 };
    full(d);
    d.edit(0, 1, "b");
    let n = 0;
    const e = d.parse({ signal: { get aborted() { return ++n >= k; } }, computeReport: units }).error;
    if (e?.kind !== "canceled") return between ? "" : "no stop between the passes";
    between = between || units.units === strict.units;
    if (units.units === 0 && d.memo.strict.entries !== 0) { // no pass started, and none emptied a memo
      if (d.memo.recovery.entries === 0 || d.memo.edits.length !== 1) return "stop " + k + ": a part of the history stayed";
      if (show(d.parse()) !== show(p.parseWithOptions(d.text(), options))) return "stop " + k + ": the next parse differs from one from scratch";
      continue;
    }
    const found = left(d);
    if (found !== "") return "stop " + k + ": " + found;
  }
});
report("memory limit", () => {
  const d = history(text);
  full(d);
  d.parse({ limits: { memory: Math.floor(d.memo.retainedBytes() / 4) } });
  return left(d);
});
`

// TestGeneratedTSDocumentRecoveryDropsTogether checks that whatever empties the strict memo of a
// TypeScript Document drops its recovery memo and its edit log too (spec/runtime/documents.md#recovery): a
// full edit log, a compute limit, a cancellation in either pass and between them, and a memory limit below
// the strict memo. The next parse returns what one from scratch returns. The mutant that leaves the recovery
// memo in place is caught where no memory limit releases that memo first.
func TestGeneratedTSDocumentRecoveryDropsTogether(t *testing.T) {
	t.Parallel()
	if testing.Short() {
		t.Skip("runs generated code")
	}
	const src = "rule main = line* $$\nrule line = (word \";\" #missing \"\\n\") #recover(skip=[^\\n]* \"\\n\")\nrule word = [a-z]+"
	names := []string{"full log", "compute limit", "cancellation", "memory limit"}
	want := make([]string, len(names))
	for i, n := range names {
		want[i] = n + ": ok"
	}
	if got := strictDocRun(t, src, tsDropsScript, nil); !slices.Equal(got, want) {
		t.Errorf("got %q, want %q", got, want)
	}
	keeps := strictDocRun(t, src, tsDropsScript, replaceOnce("    this.strict.clear();\n    this.recovery.clear();\n", "    this.strict.clear();\n"))
	if len(keeps) != len(want) {
		t.Fatalf("got %q", keeps)
	}
	for i, name := range names[:2] {
		if keeps[i] == want[i] {
			t.Errorf("%s: the mutant whose drop keeps the recovery memo is not caught", name)
		}
	}
}

// tsDropAloneScript parses TEXT in a Document that recovers, makes the drop of the recovery memo alone that
// DROP describes with edits pending, and prints whether the recovery memo is gone, whether the parse of the valid text
// that follows returns what one from scratch returns, and the statistics of its strict pass.
const tsDropAloneScript = `
import * as P from "./parser.ts";

const p = P as any;
const options = OPTIONS;
const show = (r: any) => JSON.stringify(r.node) + " " + String(r.error);
const d: any = p.createDocument(TEXT, options).document;
d.parse();
let limits = {};
DROP
let got: string;
try {
  got = show(d.parse({ limits }));
} catch (e) {
  got = "throws " + String(e);
}
const s = d.stats().strict;
console.log(d.memo.recovery.entries === 0, got === show(p.parseWithOptions(d.text(), options)), s.evaluated, s.reused);
`

// TestGeneratedTSDocumentRecoveryDropsAlone checks that a drop of the recovery memo alone keeps the strict
// memo with its entries and the edit log, where the missing-token limit stops a recovery pass and where the
// memory limit needs the room, before a parse and in its strict pass. When the recovery memo goes, no pass has
// taken the pending edits into account for the kept entries, or only for some of them. The strict pass reuses
// the entries and returns what a parse from scratch returns. The mutant that clears the edit log with the
// recovery memo is caught.
func TestGeneratedTSDocumentRecoveryDropsAlone(t *testing.T) {
	t.Parallel()
	if testing.Short() {
		t.Skip("runs generated code")
	}
	for _, c := range []struct{ name, grammar, options, text, drop string }{
		// The strict pass of the second parse fails in the first line, so it moves none of the entries after the
		// lines that the edit inserts. Its ten insertions pass the limit of 8.
		{"missing-token limit", "rule main = line* $$\nrule line = word \";\" #missing \"\\n\"\nrule word = [a-z]+", "{ missingTokens: 8 }",
			strings.Repeat("ab;\n", 300) + "ab\n", `
d.edit(1200, 1203, "");
d.edit(0, 0, "abcd\n".repeat(10));
const e = d.parse().error;
if (!(e instanceof p.SyntaxError)) throw new Error("got " + String(e) + "; want the error of the strict pass");
d.edit(0, 50, "abcd;\n".repeat(10));`},
		{"memory limit before the parse", "rule main = line* $$\nrule line = word #recover(skip=[^\\n]* \"\\n\")\nrule word = [a-z]+ \"\\n\"", "{}",
			strings.Repeat("ab\n", 299) + "1b\n", `
d.edit(897, 898, "a");
limits = { memory: d.memo.retainedBytes() - 1 };`},
		// The least limit under which the strict pass ends once the recovery memo is gone: the pass passes it
		// while it holds the recovery memo, whose release leaves the entries of the last lines to move. The reuse
		// of a line counts few units, so the text has the lines for several memory checks.
		{"memory limit in the strict pass", "rule main = line* $$\nrule line = word #recover(skip=[^\\n]* \"\\n\")\nrule word = [a-z]+ \"\\n\"", "{}",
			strings.Repeat("ab\n", 2999) + "1b\n", `
const change = (x: any): any => {
  x.edit(8997, 8998, "a");
  x.edit(0, 0, "abc\n");
  return x;
};
const ends = (memory: number): boolean => {
  const x = p.createDocument(TEXT, options).document;
  x.parse();
  change(x).memo.recovery.clear();
  return x.parse({ limits: { memory } }).error === null;
};
let lo = 1, hi = 1 << 26;
while (lo < hi) {
  const m = Math.floor((lo + hi) / 2);
  if (ends(m)) hi = m;
  else lo = m + 1;
}
change(d);
if (d.memo.retainedBytes() >= lo) throw new Error("the recovery memo goes before the parse");
limits = { memory: lo };`},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			script := strings.NewReplacer("OPTIONS", c.options, "TEXT", fmt.Sprintf("%q", c.text)).Replace(strings.Replace(tsDropAloneScript, "DROP", c.drop, 1))
			run := func(mutate func(string) string) (dropped, same bool, evaluated, reused int) {
				lines := strictDocRun(t, c.grammar, script, mutate)
				if _, err := fmt.Sscan(lines[0], &dropped, &same, &evaluated, &reused); err != nil {
					t.Fatalf("%q: %v", lines, err)
				}
				return
			}
			if dropped, same, evaluated, reused := run(nil); !dropped || !same || evaluated >= 100 || reused == 0 {
				t.Errorf("recovery memo dropped %v, result of a parse from scratch %v, %d results evaluated and %d reused; want the entries reused", dropped, same, evaluated, reused)
			}
			clears := replaceOnce("  dropRecovery(): void {\n", "  dropRecovery(): void {\n    this.edits = [];\n")
			if _, same, evaluated, _ := run(clears); same && evaluated < 100 {
				t.Error("the mutant that clears the edit log is not caught")
			}
		})
	}
}

// tsGatherScript changes one line in each round, lets the missing-token limit stop a recovery pass, which
// drops the recovery memo alone, and then completes one. It prints the bytes of the live heap that a Document
// holds once each line has been changed and after as many rounds again, and those that a new Document of its
// text holds after one parse.
const tsGatherScript = `
import * as P from "./parser.ts";
import { setFlagsFromString } from "node:v8";
import { runInNewContext } from "node:vm";

const p = P as any;
setFlagsFromString("--expose-gc");
const gc = runInNewContext("gc") as () => void;
const live = (): number => {
  gc();
  gc();
  return process.memoryUsage().heapUsed;
};
const lines = 500, rounds = 1000, line = "abcdef;\n";
const end = line.length * lines;
const open = (text: string): any => p.createDocument(text, { missingTokens: 8 }).document;
const recovers = (d: any): boolean => d.parse().error instanceof p.SyntaxErrors;
// Compiled code and caches of the engine are not of a Document.
for (let i = 0; i < 20; i++) recovers(open(line.repeat(lines) + "ab\n"));
let base = live();
let d = open(line.repeat(lines) + "ab\n");
let first = 0;
for (let i = 0; i < rounds; i++) {
  const at = line.length * (i * 7 % lines);
  d.edit(at, at + 1, "z");
  d.edit(end, end + 3, "ab\n".repeat(10));
  const e = d.parse().error;
  if (!(e instanceof p.SyntaxError)) throw new Error("round " + i + ": got " + String(e) + "; want the error of the strict pass");
  d.edit(end, end + 30, "ab\n");
  if (!recovers(d)) throw new Error("round " + i + ": no recovered error");
  if (i > 0 && d.stats().strict.evaluated >= lines) throw new Error("round " + i + ": the strict memo is gone");
  if (i === lines - 1) first = live() - base;
}
const last = live() - base;
const text = d.text();
d = null;
base = live();
d = open(text);
recovers(d);
const fresh = live() - base;
console.log(first, last, fresh, d.text().length);
`

// TestGeneratedTSDocumentRecoveryDropsGatherNothing checks that recovery passes of a TypeScript Document
// which start from an empty recovery memo beside a strict memo that stays keep no storage of one another
// (spec/runtime/documents.md#retained-storage). Once each line has been changed, the live heap stays where it
// is over as many rounds again, but for the edit log, and the Document holds at most a few times what a new
// Document of its text holds after one parse. The control, a Document that keeps the parser of each pass
// that the limit stops, passes both limits.
func TestGeneratedTSDocumentRecoveryDropsGatherNothing(t *testing.T) {
	t.Parallel()
	if testing.Short() {
		t.Skip("runs generated code")
	}
	const src = "rule main = line* $$\nrule line = word \";\" #missing \"\\n\"\nrule word = [a-z]+ #atomic"
	const slack = 1 << 20 // the edit log, and what the garbage collector leaves
	run := func(mutate func(string) string) (first, last, fresh int64) {
		lines := strictDocRun(t, src, tsGatherScript, mutate)
		if _, err := fmt.Sscan(lines[0], &first, &last, &fresh); err != nil {
			t.Fatalf("%q: %v", lines, err)
		}
		t.Logf("%d KB once each line has changed, %d KB after as many rounds again, %d KB in a new Document", first>>10, last>>10, fresh>>10)
		return
	}
	first, last, fresh := run(nil)
	if last > first+slack {
		t.Errorf("the live heap grows from %d KB to %d KB", first>>10, last>>10)
	}
	if last > 3*fresh+slack {
		t.Errorf("the Document holds %d KB, a new one of the same text %d KB; want at most 3 times that", last>>10, fresh>>10)
	}
	_, control, _ := run(replaceOnce("      document.dropRecovery();\n", "      document.dropRecovery();\n      ((document as any).dropped ??= []).push(p);\n"))
	if control <= last+slack || control <= 3*fresh+slack {
		t.Errorf("the control holds %d KB, the Document %d KB, a new Document %d KB; want more than both limits", control>>10, last>>10, fresh>>10)
	}
}

// tsPassStateScript leaves on the parser of each strict pass what a pass can leave where it ends inside an
// Operators Rule and between the walks of a run site: a carried outcome, the walks of the run, scan and skip
// sites, the walks in progress, and frames in use. It prints, for each form of a parse, how many recovery
// passes started and what they found.
const tsPassStateScript = `
import * as P from "./parser.ts";

const p = P as any;
let passes = 0, found: string[] = [];
const stale = (q: any): void => {
  q.carryA = {};
  q.carryPos = 0;
  q.cutFailed = q.afterEmpty = true;
  q.nudBound = 1;
  q.runCold = [{ end: 100, hot: true }];
  q.scanCold = [{ end: 100, hot: true }];
  q.skipTables = [{}];
  q.scanTables = [new Map()];
  q.skipN = 1;
  q.frameTop = q.pk.walks = q.pk.frames = 100;
  q.depth = 1;
};
const state = (q: any): string[] => {
  const out: string[] = [];
  if (q.carryA || (q.carryPos ?? -1) !== -1 || q.cutFailed || q.afterEmpty || q.nudBound) out.push("a carried outcome");
  for (const f of ["runCold", "scanCold", "skipTables", "scanTables", "skips", "gamma", "looks", "popped", "trail", "recovered"]) {
    if ((q[f]?.length ?? 0) !== 0) out.push(f);
  }
  if (q.skipN || q.frameTop || q.pk.walks || q.pk.frames || q.depth || q.silent) out.push("a working stack");
  return out;
};
const started = (q: any): void => {
  if (q.strict) return;
  passes++;
  found.push(...state(q));
};
const callTop = p.Parser.prototype.callTop;
p.Parser.prototype.callTop = function (this: any, r: any) {
  started(this);
  const v = callTop.call(this, r);
  if (this.strict) stale(this);
  return v;
};
if (p.StreamParser !== undefined) {
  const callTopGen = p.StreamParser.prototype.callTopGen;
  p.StreamParser.prototype.callTopGen = function* (this: any, r: any) {
    started(this);
    const v = yield* callTopGen.call(this, r);
    if (this.strict) stale(this);
    return v;
  };
}
const show = (way: string, error: unknown) => {
  if (!(error instanceof p.SyntaxErrors)) throw new Error(way + ": the parse does not recover: " + error);
  console.log((way + " " + passes + " " + found.join(", ")).trim());
  passes = 0;
  found = [];
};
const input = "1+2;1+;3*2;", options = {};
show("batch", p.parseWithOptions(input, options).error);
if (p.createStream !== undefined) show("stream", p.createStream(options).stream.feed(new TextEncoder().encode(input), true).error);
if (p.createDocument !== undefined) {
  const d = p.createDocument(input, options).document;
  show("document", d.parse().error);
  d.edit(0, 1, "4");
  show("document", d.parse().error);
}
`

// TestGeneratedTSRecoveryPassStartsWithoutPassState checks that the recovery pass of each form of a
// TypeScript parse starts without the carried outcome of an Operators Rule, the walks of the run, scan and
// skip sites and the working stacks that its strict pass left (spec/runtime/parsing.md#strict-first-recovery).
// A pass has a parser of its own, so the mutants hand the walks over.
func TestGeneratedTSRecoveryPassStartsWithoutPassState(t *testing.T) {
	t.Parallel()
	if testing.Short() {
		t.Skip("runs generated code")
	}
	const src = `@start
rule main = xs:item* #stream $$
rule item = (e ";") #recover(skip=[^;]* ";")
rule e = #operators {
  operand number
  level add { infix left "+" }
  level mul { infix left "*" }
}
rule number = digit+
rule digit = [0-9]
`
	run := func(document bool, mutate func(string) string) []string {
		generate := codegentest.GenerateTSStreamBundle
		if document {
			generate = codegentest.GenerateTSBundle
		}
		out := codegentest.RunTSGrammarScriptBundle(t, mustParse(src), tsPassStateScript, common.GenOptions{Start: "main", Document: document}, mutatedBundle(generate, mutate))
		return strings.Split(strings.TrimSuffix(out, "\n"), "\n")
	}
	if got, want := run(false, nil), []string{"batch 1", "stream 1"}; !slices.Equal(got, want) {
		t.Errorf("got %q, want %q", got, want)
	}
	if got, want := run(true, nil), []string{"batch 1", "document 1", "document 1"}; !slices.Equal(got, want) {
		t.Errorf("got %q, want %q", got, want)
	}
	for _, c := range []struct {
		document bool
		from     string
	}{{false, "      p.continueUnits(from);\n"}, {false, "      q.continueUnits(p);\n"}, {true, "      p.continueUnits(from);\n"}} {
		hands := strings.Replace(strings.TrimSuffix(c.from, "\n"), ".continueUnits(", ".runCold = (", 1)
		hands = strings.Replace(hands, ");", ").runCold;", 1)
		got := strings.Join(run(c.document, replaceOnce(c.from, c.from+hands+"\n")), "\n")
		if !strings.Contains(got, "runCold") {
			t.Errorf("document %v: the mutant that hands the walks over at %q is not caught: %q", c.document, strings.TrimSpace(c.from), got)
		}
	}
}
