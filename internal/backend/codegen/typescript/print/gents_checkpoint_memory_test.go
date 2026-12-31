package print_test

import (
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"testing"

	"syntaxir.dev/sxir/internal/backend/codegen/common"
	"syntaxir.dev/sxir/internal/testing/codegentest"
	"syntaxir.dev/sxir/pkg/grammar/ast"
)

// The checkpoint of a #stream start rule under a memory limit in the generated TypeScript parsers
// (spec/runtime/parsing.md, the memory limit): the strict pass counts it, releases it before it stops,
// and then leaves no recovery pass, and the recovery pass holds it until the parse ends.

// tsCheckpointMemoryScript prints, for the batch parse and the stream of each input of INPUTS, the
// outcome of a parse as the JSON of a tsMemoryOutcome:
//   - off is the least memory limit under which the strict-only parse does not stop for memory, and on
//     the least under which the parse with recovery enabled does not;
//   - end is the end of the parse with recovery enabled under the limit off: "ok", "recovered",
//     "syntax", or "memory" with the limit, the used and the requested bytes.
const tsCheckpointMemoryScript = `
import { parseWithOptions, createStream, ParseInterruptionError, SyntaxErrors } from "./parser.ts";

const inputs: string[] = JSON.parse(INPUTS);
const ways: Record<string, (input: string, options: any) => Error | null> = {
  batch: (input, options) => parseWithOptions(input, options).error,
  stream: (input, options) => {
    const { stream: s, error } = createStream(options);
    if (s === null) throw error;
    return s.feed(new TextEncoder().encode(input), true).error;
  },
};
const isMemory = (e: Error | null): e is ParseInterruptionError => e instanceof ParseInterruptionError && e.kind === "memory-limit";
const kind = (e: Error | null) => (e === null ? "ok" : e instanceof SyntaxErrors ? "recovered" : isMemory(e) ? "memory" : e.name === "SyntaxError" ? "syntax" : String(e));
function least(ok: (memory: number) => boolean): number {
  let lo = 1, hi = 1 << 26;
  while (lo < hi) {
    const m = Math.floor((lo + hi) / 2);
    if (ok(m)) hi = m;
    else lo = m + 1;
  }
  return lo;
}
for (const input of inputs) {
  for (const way of Object.keys(ways)) {
    const parse = (memory: number, withoutRecovery: boolean) => ways[way]!(input, withoutRecovery ? { withoutRecovery, limits: { memory } } : { missingTokens: 8, limits: { memory } });
    const off = least(m => !isMemory(parse(m, true)));
    const on = least(m => !isMemory(parse(m, false)));
    const e = parse(off, false);
    const free = parse(1 << 26, false);
    console.log(JSON.stringify({ way, off, on, end: kind(e), limit: isMemory(e) ? e.limit : 0, used: isMemory(e) ? e.used : 0, requested: isMemory(e) ? e.requested : 0, free: kind(free) }));
  }
}
`

// tsMemoryOutcome is a line of tsCheckpointMemoryScript.
type tsMemoryOutcome struct {
	Way       string `json:"way"`
	Off       int    `json:"off"`
	On        int    `json:"on"`
	End       string `json:"end"`
	Limit     int    `json:"limit"`
	Used      int    `json:"used"`
	Requested int    `json:"requested"`
	Free      string `json:"free"`
}

// tsCheckpointMemory runs tsCheckpointMemoryScript on the inputs with the generated parser of src,
// changed by mutate if not nil, and returns the outcomes: for each input that of the batch parse and that
// of the stream.
func tsCheckpointMemory(t *testing.T, src string, inputs []string, mutate func(string) string) []tsMemoryOutcome {
	t.Helper()
	data, _ := json.Marshal(inputs)
	quoted, _ := json.Marshal(string(data))
	script := strings.Replace(tsCheckpointMemoryScript, "INPUTS", string(quoted), 1)
	out := codegentest.RunTSGrammarScriptBundle(t, mustParse(src), script, common.GenOptions{Start: "main"}, func(g *ast.Grammar, opts common.GenOptions) ([]byte, error) {
		b, err := codegentest.GenerateTSStreamBundle(g, opts)
		if err != nil || mutate == nil {
			return b, err
		}
		mutated := mutate(string(b))
		if mutated == string(b) {
			return nil, fmt.Errorf("the mutation changes nothing")
		}
		return []byte(mutated), nil
	})
	var outcomes []tsMemoryOutcome
	for _, line := range strings.Split(strings.TrimSpace(out), "\n") {
		var o tsMemoryOutcome
		if err := json.Unmarshal([]byte(line), &o); err != nil {
			t.Fatalf("%v: %s", err, line)
		}
		outcomes = append(outcomes, o)
	}
	if len(outcomes) != 2*len(inputs) {
		t.Fatalf("%d outcomes for %d inputs:\n%s", len(outcomes), len(inputs), out)
	}
	return outcomes
}

// checkpointMemoryInputs are a valid input and one whose strict pass fails after its last commit point.
var checkpointMemoryInputs = []string{strings.Repeat("ax", 400), strings.Repeat("ax", 400) + "b"}

// releaseProblems describes what differs from the rule of the release in the outcomes of
// checkpointMemoryInputs.
func releaseProblems(outcomes []tsMemoryOutcome) []string {
	var problems []string
	for i, o := range outcomes {
		switch {
		case i < 2 && (o.Free != "ok" || o.On != o.Off || o.End != "ok"):
			problems = append(problems, fmt.Sprintf("a valid input, %s: %+v, want no other least limit than the strict-only parse has", o.Way, o))
		case i >= 2 && (o.Free != "recovered" || o.On <= o.Off || o.End != "memory" || o.Limit != o.Off || o.Used <= o.Limit || o.Requested <= 0 || o.Requested > o.Used):
			problems = append(problems, fmt.Sprintf("a syntax error, %s: %+v, want the memory stop of the release under the least limit of the strict-only parse", o.Way, o))
		}
	}
	return problems
}

// TestGeneratedTSCheckpointRelease checks that a strict pass that passes the memory limit with its
// checkpoint releases it and goes on: a valid input parses under every limit under which the strict-only
// parse does, and an input with a syntax error stops for memory with the bytes of the release, in a
// batch parse and in a stream. Each mutant differs in the forms that it names.
func TestGeneratedTSCheckpointRelease(t *testing.T) {
	t.Parallel()
	if testing.Short() {
		t.Skip("runs generated code")
	}
	for _, p := range releaseProblems(tsCheckpointMemory(t, checkpointGrammar, checkpointMemoryInputs, nil)) {
		t.Error(p)
	}
	const batchLost = "  const lost = control?.lost ?? null;\n  if (lost !== null) {\n"
	const streamLost = "          const lost = control?.lost ?? null;\n"
	for _, m := range []struct {
		name, from, to string
		ways           []string
	}{
		{"the checkpoint is never released", "    if (this.memControl !== null) this.memControl.dropCheckpoint = () => this.dropCheckpoint();\n", "", []string{"batch", "stream"}},
		{"the checkpoint is not counted", "      this.alloc(n - ck.bytes);\n", "", []string{"batch", "stream"}},
		{"a batch parse recovers without its checkpoint", batchLost, "  const lost: Error | null = null;\n  if (lost !== null) {\n", []string{"batch"}},
		{"a stream recovers without its checkpoint", streamLost, "          const lost: Error | null = null;\n", []string{"stream"}},
	} {
		problems := strings.Join(releaseProblems(tsCheckpointMemory(t, checkpointGrammar, checkpointMemoryInputs, replaceOnce(m.from, m.to))), "\n")
		for _, way := range m.ways {
			if !strings.Contains(problems, ", "+way+": ") {
				t.Errorf("mutant %q: the %s matched", m.name, way)
			}
		}
	}
}

// headStreamGrammar is checkpointGrammar with a value before the repetition, which the checkpoint of a
// stream keeps.
const headStreamGrammar = `@start
rule main = head item* #stream $$
rule head = ([h]+ ".") #atomic
rule item = ("a" ";" #missing / "a" "x" / "b" ";" #missing) #atomic
`

// TestGeneratedTSCheckpointMemory checks that a recovery pass that resumes from the checkpoint of its
// strict pass holds the checkpoint, and the values that it keeps, until the parse ends: under a memory
// limit they stay counted, in a batch parse and in a stream. The mutants that count less succeed under a
// lower limit.
func TestGeneratedTSCheckpointMemory(t *testing.T) {
	t.Parallel()
	if testing.Short() {
		t.Skip("runs generated code")
	}
	// The recovery pass parses more than the strict pass did, so its count decides the least limit. The
	// elements after the failure are no "ax", which no recovery pass matches: the choice of item takes the
	// first alternative that matches, the one that inserts (spec/language/pragmas.md#missing).
	rest := "ax" + strings.Repeat("ax", 100) + "b" + strings.Repeat("b;", 400)
	inputs := []string{strings.Repeat("h", 4000) + "." + rest}
	counted := tsCheckpointMemory(t, headStreamGrammar, inputs, nil)
	for _, m := range []struct{ name, from string }{
		{"the checkpoint", "    this.alloc(ck.bytes);\n"},
		{"the values of the checkpoint", "    if (ck.holdsValue()) this.alloc(p.checkpointValues(values));\n"},
	} {
		free := tsCheckpointMemory(t, headStreamGrammar, inputs, replaceOnce(m.from, ""))
		for i, o := range counted {
			if o.Free != "recovered" || free[i].On >= o.On {
				t.Errorf("a %s that does not count %s needs %d bytes, the parse %d (%s)", o.Way, m.name, free[i].On, o.On, o.Free)
			}
		}
	}
}

// strictPruneGrammar is a grammar whose strict pass reads a group that it does not finish, with a strict
// entry of num at each number, and whose recovery pass commits the numbers of that group one by one.
const strictPruneGrammar = `@start
rule main = elem* #stream $$
rule elem = group / open / unit
rule group = "<:" (num ":" / num ";")+ ">"
rule open = "<" ("!" #recover(skip=":"))
rule unit = num ";"
rule num = [0-9] idc?
rule idc = [a-z]
`

// TestGeneratedTSStrictMemoPrune checks that the recovery pass of a stream drops the strict entries before
// each commit point (spec/runtime/streaming.md, Memory): after the numbers of the group that the strict
// pass did not finish, it reads a longer group, while the strict entry at the start of that group is
// still ahead. Under the least memory limit of the pass, one that drops the strict entries only together
// stops for memory.
func TestGeneratedTSStrictMemoPrune(t *testing.T) {
	t.Parallel()
	if testing.Short() {
		t.Skip("runs generated code")
	}
	inputs := []string{"<:" + strings.Repeat("3;", 4000) + "<:" + strings.Repeat("3;", 8000) + ">"}
	stream := func(mutate func(string) string) tsMemoryOutcome {
		outcomes := tsCheckpointMemory(t, strictPruneGrammar, inputs, mutate)
		i := slices.IndexFunc(outcomes, func(o tsMemoryOutcome) bool { return o.Way == "stream" })
		if o := outcomes[i]; o.Free != "recovered" {
			t.Fatalf("the stream does not recover: %+v", o)
		}
		return outcomes[i]
	}
	pruned := stream(nil)
	for _, m := range []struct{ name, from, to string }{
		{"drops the strict entries only together", "  if (end <= m.low) return 0;\n", "  if (end < m.slots.length) return 0;\n"},
		{"does not return their bytes", "      if (c !== null) c.mem -= pruned;\n", "      void pruned;\n"},
	} {
		if kept := stream(replaceOnce(m.from, m.to)); kept.On <= pruned.On {
			t.Errorf("a stream that %s needs %d bytes, the stream %d", m.name, kept.On, pruned.On)
		}
	}
}

// tsDocumentLostScript parses, under the least memory limit of the same Document with recovery off, the
// text that an edit makes of one that recovered. The strict pass starts with the recovery memo of the
// parse before and releases it and the checkpoint. It prints whether the recovery memo was counted at the
// start, the end of the parse, whether the used bytes are those of a Document that had no recovery memo,
// whether both memos are empty after the parse, and whether the next parse, without a limit, is that of
// the text from scratch.
const tsDocumentLostScript = `
import { createDocument, parse, marshal, ParseInterruptionError } from "./parser.ts";

const history = (n: number, withoutRecovery: boolean) => {
  const { document: d, error } = createDocument("cz;", { withoutRecovery });
  if (d === null) throw error;
  d.parse();
  d.edit(0, 0, "ax".repeat(n));
  return d;
};
const run = (d: any, memory: number) => d.parse({ limits: { memory } }).error;
const isMemory = (e: unknown): e is ParseInterruptionError => e instanceof ParseInterruptionError && e.kind === "memory-limit";
const show = (r: any) => (r.node === null ? "null" : marshal(r.node)) + " " + (r.error === null ? "ok" : r.error.message);
// At some of the lengths the count grows by more than the memo between the last two checks, so that the
// last check releases both; at others an earlier check has released the memo.
for (let n = 400; n < 500; n += 20) {
  let lo = 1, hi = 1 << 26;
  while (lo < hi) {
    const m = Math.floor((lo + hi) / 2);
    if (!isMemory(run(history(n, true), m))) hi = m;
    else lo = m + 1;
  }
  const d = history(n, false) as any;
  const memo = d.memo;
  const start = memo.strictBytes() + memo.recovery.retainedBytes();
  console.log("held", memo.recovery.retainedBytes() > 0, start <= lo);
  const e = run(d, lo);
  let same = true, stops = 0;
  for (let m = lo; ; m += 64) {
    const bare = history(n, false) as any;
    bare.memo.recovery.clear();
    const b = run(bare, m), h = run(history(n, false), m);
    if (!isMemory(b) && !isMemory(h)) break;
    stops++;
    same = same && isMemory(b) && isMemory(h) && b.used === h.used;
  }
  console.log("end", isMemory(e) && e.requested > 0 && e.used > e.limit, same && stops > 0);
  console.log("memos", memo.strict.slots.length, memo.recovery.slots.length);
  console.log("next", show(d.parse()) === show(parse("ax".repeat(n) + "cz;")));
}
`

// TestGeneratedTSDocumentCheckpointRelease checks that a check of a Document's strict pass releases the
// recovery memo of the parse before and the checkpoint together, that the memory stop which then
// replaces a syntax error does not count the memo, and that the stop clears both memos. The mutants that
// count the memo and that keep the memos are caught.
func TestGeneratedTSDocumentCheckpointRelease(t *testing.T) {
	t.Parallel()
	if testing.Short() {
		t.Skip("runs generated code")
	}
	want := slices.Repeat([]string{"held true true", "end true true", "memos 0 0", "next true"}, 5)
	if got := strictDocRun(t, checkpointGrammar, tsDocumentLostScript, nil); !slices.Equal(got, want) {
		t.Errorf("got %q, want %q", got, want)
	}
	for name, mutate := range map[string]func(string) string{
		"the memo is counted": replaceOnce("this.memory, used, found - this.left)", "this.memory, found, found - this.left)"),
		"the memos stay":      replaceOnce("    // cannot run: the parse stops for memory there.\n    document?.clear();\n", ""),
	} {
		if got := strictDocRun(t, checkpointGrammar, tsDocumentLostScript, mutate); slices.Equal(got, want) {
			t.Errorf("mutant %q: not caught", name)
		}
	}
}

// tsDocumentWorkingScript prints the least memory limit under which the first parse of a Document of a
// long text with an error at its end recovers.
const tsDocumentWorkingScript = `
import { createDocument, SyntaxErrors } from "./parser.ts";

const recovers = (memory: number) => {
  const { document: d, error } = createDocument("ax".repeat(4000) + "cz;");
  if (d === null) throw error;
  return d.parse({ limits: { memory } }).error instanceof SyntaxErrors;
};
let lo = 1, hi = 1 << 26;
if (!recovers(hi)) throw new Error("the parse does not recover");
while (lo < hi) {
  const m = Math.floor((lo + hi) / 2);
  if (recovers(m)) hi = m;
  else lo = m + 1;
}
console.log(lo);
`

// TestGeneratedTSDocumentWorkingRelease checks that the recovery pass of a Document counts the text, which
// it reads in place as the strict pass did, and the rule tables once: the mutant that keeps those of the
// strict pass counted needs a higher limit.
func TestGeneratedTSDocumentWorkingRelease(t *testing.T) {
	t.Parallel()
	if testing.Short() {
		t.Skip("runs generated code")
	}
	least := func(mutate func(string) string) (n int) {
		t.Helper()
		out := strictDocRun(t, checkpointGrammar, tsDocumentWorkingScript, mutate)
		if _, err := fmt.Sscan(out[0], &n); err != nil {
			t.Fatalf("%v: %q", err, out)
		}
		return n
	}
	once := least(nil)
	twice := least(replaceOnce("control?.releaseWorking(strict.p.inputBytes)", "control?.releaseWorking(0)"))
	if twice <= once {
		t.Errorf("a parse that counts the text twice needs %d bytes, the parse %d", twice, once)
	}
}

// tsDocumentReleaseCountScript parses the valid text of 600 lines that an edit makes of 300 with an error in
// the last: the pass resumes the run of the lines before it and evaluates the new ones, which count more than
// the recovery memo holds and take many memory checks. It parses with recovery on and off, under limits from
// the size of the strict caches upwards, and prints each limit at which the outcome, the used bytes, the units
// or the strict statistics differ, and at the end whether the recovery memo was held, some parses stopped
// after they counted units, and some ended.
const tsDocumentReleaseCountScript = `
import { createDocument, ParseInterruptionError } from "./parser.ts";

const valid = "ab\n".repeat(300);
let running = 0, parsed = 0, held = true;
const run = (withoutRecovery: boolean, limit: (retained: number) => number): [string, number] => {
  const { document: d, error } = createDocument(valid.slice(0, 897) + "1" + valid.slice(898), { withoutRecovery });
  if (d === null) throw error;
  if (d.parse().error === null) throw new Error("the invalid text parsed");
  d.edit(897, 898, "ab\n".repeat(300) + "a");
  const memo = (d as any).memo, retained = memo.retainedBytes(), report = { units: 0 };
  if (!withoutRecovery) held = held && memo.recovery.retainedBytes() > 0;
  const e = d.parse({ limits: { memory: limit(retained) }, computeReport: report }).error;
  if (e !== null && !(e instanceof ParseInterruptionError && e.kind === "memory-limit")) throw e;
  if (e === null) parsed++;
  else if (report.units > 0) running++;
  return [(e === null ? "ok" : "memory " + (e as ParseInterruptionError).used) + " " + report.units + " " + JSON.stringify(d.stats().strict), retained];
};
for (let more = 0; more <= 1 << 20; more += 8 << 10) {
  const [want, alone] = run(true, retained => retained + more);
  const [got] = run(false, () => alone + more);
  if (got !== want) console.log("differ", more, got, "without recovery", want);
}
console.log("end", held, running > 0, parsed > 0);
`

// TestGeneratedTSDocumentReleaseKeepsStrictCount checks that a strict pass which releases the recovery
// memo counts its own caches as a Document without recovery does, also after it took the record of the
// run of lines that it resumes: under every limit the two Documents stop with the same count and units,
// or both parse the valid text. The mutant whose release counts the strict caches anew, without that
// record, is caught.
func TestGeneratedTSDocumentReleaseKeepsStrictCount(t *testing.T) {
	t.Parallel()
	if testing.Short() {
		t.Skip("runs generated code")
	}
	const src = "rule main = line* $$\nrule line = word #recover(skip=[^\\n]* \"\\n\")\nrule word = [a-z]+ \"\\n\""
	want := []string{"end true true true"}
	if got := strictDocRun(t, src, tsDocumentReleaseCountScript, nil); !slices.Equal(got, want) {
		t.Errorf("got %q, want %q", got, want)
	}
	recounts := replaceOnce(`      control.releasable = () => {
        this.dropRecovery();
        return held;
`, `      const start = this.strictBytes();
      control.releasable = () => {
        this.dropRecovery();
        return held + start - this.strictBytes();
`)
	if got := strictDocRun(t, src, tsDocumentReleaseCountScript, recounts); len(got) < 2 {
		t.Errorf("the mutant whose release counts the strict caches anew is not caught: %q", got)
	}
}

// recoveryParts are texts of the library that only a parser whose grammar recovers has: of the passes
// of a parse, of the strict results that a recovery pass takes, and of the checkpoints. documentParts
// and streamParts are those of the parsers of a Document and of a stream.
var (
	recoveryParts = []string{"function runPasses(", "this.handStrictMemo(p, r, from)", "new StreamCheckpoint(", "p.keepCheckpoints(r, recovers)", "p.resumeAt(from)", "p.continueUnits(from)", "  callCheckpointed("}
	documentParts = []string{"return this.docStrict(r, pos, min, env)", "d.strictSlots = document.strict", "this.passEntry(", "new StoredCopies(", "places: new WeakMap()"}
	streamParts   = []string{"q.continueUnits(p)", "q.takeInput(p, ", "pruneStrict(this.strictMemo, pos)"}
)

// TestGeneratedTSWithoutRecoveryHasNoPasses checks that a parser whose grammar neither recovers nor
// inserts has no code of the recovery pass in its copy of the library: the parts that the parser of
// checkpointGrammar has.
func TestGeneratedTSWithoutRecoveryHasNoPasses(t *testing.T) {
	t.Parallel()
	const plain = `@start
rule main = item* #stream $$
rule item = ("a" "x" / "b" ";") #atomic
`
	for _, c := range []struct {
		name     string
		generate func(*ast.Grammar, common.GenOptions) ([]byte, error)
		opts     common.GenOptions
		parts    []string
	}{
		{"batch", codegentest.GenerateTSBundle, common.GenOptions{Start: "main"}, recoveryParts},
		{"document", codegentest.GenerateTSBundle, common.GenOptions{Start: "main", Document: true}, slices.Concat(recoveryParts, documentParts)},
		{"stream", codegentest.GenerateTSStreamBundle, common.GenOptions{Start: "main"}, slices.Concat(recoveryParts, streamParts)},
	} {
		for _, g := range []struct {
			src  string
			want bool
		}{{checkpointGrammar, true}, {plain, false}} {
			b, err := c.generate(mustParse(g.src), c.opts)
			if err != nil {
				t.Fatal(err)
			}
			for _, part := range c.parts {
				if got := strings.Contains(string(b), part); got != g.want {
					t.Errorf("%s: the parser of a grammar that recovers (%v) has %q: %v", c.name, g.want, part, got)
				}
			}
		}
	}
}
