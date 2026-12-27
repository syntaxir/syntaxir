package print_test

import (
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"strings"
	"testing"

	"syntaxir.dev/sxir/internal/backend/codegen/common"
	"syntaxir.dev/sxir/internal/frontend/check"
	"syntaxir.dev/sxir/internal/runtime/engine"
	"syntaxir.dev/sxir/internal/testing/codegentest"
	"syntaxir.dev/sxir/pkg/grammar/ast"
	"syntaxir.dev/sxir/pkg/runtime/input"
	"syntaxir.dev/sxir/pkg/runtime/value"
)

// checkpointGrammar has a start rule with a #stream repetition whose elements recover, by insertion
// and by #recover. A strict pass of "axb" matches "a" "x" and fails at "b"; a recovery pass that
// resumes after it inserts the ";" of "b", and one that restarts from the beginning of the input
// replaces "a" "x" with "a" and an inserted ";", and fails at "x".
const checkpointGrammar = `type Top = { Items []Item }
type Item = node[string]

@start
rule main Top = xs:item* #stream $$ => Top{Items: $xs.Value}
rule item Item = ("a" ";" #missing / "a" "x" / "b" ";" #missing / ("c" ";") #recover(skip=[^;]* ";")) #atomic
`

// checkpointInputs are the inputs of the comparison: a strict element before an insertion, before an
// error that nothing recovers, and before a #recover, and a #recover before the first element.
var checkpointInputs = []string{"axb", "axq", "axcz;", "cz;b"}

// checkpointResume is the line of the library that resumes the recovery pass at the last commit point
// of the strict pass (Parser.resumeAt), and checkpointRestart the mutant that restarts every recovery
// pass from the beginning of the input.
const (
	checkpointResume  = "    if (ck === null || ck.count === 0) return -1;\n"
	checkpointRestart = "    if (true) return -1;\n"
)

// tsCheckpointScript prints, for each input, the batch parse (parseWithOptions) as the JSON of its
// node, its errors and its compute units, and the items of the typed batch parse (parseValueWithOptions); with STREAM set,
// also the elements of the typed stream (createStreamValue). The parses insert up to 8 missing tokens.
const tsCheckpointScript = `
import { parseWithOptions, parseValueWithOptions, marshal, SyntaxError, SyntaxErrors } from "./parser.ts";
import * as P from "./parser.ts";

const inputs: string[] = JSON.parse(INPUTS);
const stream = STREAM;
const options = { missingTokens: 8, expectations: true };

function errorsOf(err: Error | null): string[] {
  const list = err instanceof SyntaxErrors ? err.errors : err instanceof SyntaxError ? [err] : [];
  const out = list.map((e) => JSON.stringify({ pos: e.pos, line: e.line, col: e.col, expected: e.expected, messages: e.messages }));
  if (err !== null && list.length === 0) out.push("error: " + err.message);
  return out;
}

const lines: string[] = [];
for (const input of inputs) {
  const report = { units: 0 };
  const r = parseWithOptions(input, { ...options, computeReport: report });
  const v = parseValueWithOptions(input, options);
  const typed = v.value === null ? null : v.value.Items.map((x) => JSON.stringify(x));
  let typedStream: string[] | null = null;
  if (stream) {
    const { stream: s, error } = (P as any).createStreamValue(options);
    if (s === null) throw error;
    const res = s.feed(new TextEncoder().encode(input), true);
    typedStream = res.elements.map((x: unknown) => JSON.stringify(x));
  }
  lines.push(JSON.stringify({ node: r.node === null ? "null" : marshal(r.node), errors: errorsOf(r.error), units: report.units, typed, typedErrors: errorsOf(v.error), typedStream }));
}
console.log(lines.join("\n"));
`

// tsCheckpointResult is a line of tsCheckpointScript.
type tsCheckpointResult struct {
	Node        string   `json:"node"`
	Errors      []string `json:"errors"`
	Units       uint64   `json:"units"`
	Typed       []string `json:"typed"`
	TypedErrors []string `json:"typedErrors"`
	TypedStream []string `json:"typedStream"`
}

// engineCheckpointBatch returns the JSON of the node of the engine's batch parse of in, its errors as
// tsCheckpointScript writes them, and its compute units.
func engineCheckpointBatch(t *testing.T, prog *engine.Program, in string) (string, []string, uint64) {
	t.Helper()
	return engineRuleBatch(t, prog, "main", in)
}

// engineRuleBatch returns the JSON of the node of the engine's batch parse of in from the rule rule, its
// errors as tsCheckpointScript writes them, and its compute units, inserting up to 8 missing tokens.
func engineRuleBatch(t *testing.T, prog *engine.Program, rule, in string) (string, []string, uint64) {
	t.Helper()
	var units uint64
	n, err := prog.ParseWith(rule, in, engine.ParseOptions{Unit: input.CodePoints, Expectations: true, MissingTokens: 8, ComputeReport: &units})
	b, merr := json.Marshal(n)
	if merr != nil {
		t.Fatal(merr)
	}
	node := string(b)
	errs := []string{}
	var list value.SyntaxErrors
	var one *value.SyntaxError
	switch {
	case errors.As(err, &list):
		for _, e := range list {
			errs = append(errs, diagnosticJSON(e))
		}
	case errors.As(err, &one):
		errs = append(errs, diagnosticJSON(one))
	case err != nil:
		errs = append(errs, "error: "+err.Error())
	}
	return node, errs, units
}

// tsCheckpointMismatches generates the TypeScript parser of checkpointGrammar, with a stream if
// stream, changes its bundle with mutate if not nil, and describes by kind each result that differs:
// the batch parse against the engine's, and the items of the typed batch parse against the typed
// elements of the stream (of the parser with a stream, typedStream when stream is false), with the
// errors of the batch parse. It returns the typed elements of the stream as well.
func tsCheckpointMismatches(t *testing.T, stream bool, typedStream map[string][]string, mutate func(string) string) (map[string][]string, map[string][]string) {
	t.Helper()
	g, err := parseTest(checkpointGrammar)
	if err != nil {
		t.Fatal(err)
	}
	prog := compileBare(t, checkpointGrammar, check.Options{})
	data, _ := json.Marshal(checkpointInputs)
	quoted, _ := json.Marshal(string(data))
	script := strings.Replace(tsCheckpointScript, "INPUTS", string(quoted), 1)
	script = strings.Replace(script, "STREAM", fmt.Sprint(stream), 1)
	generate := codegentest.GenerateTSBundle
	if stream {
		generate = codegentest.GenerateTSStreamBundle
	}
	out := codegentest.RunTSGrammarScriptBundle(t, g, script, common.GenOptions{Start: "main", Expectations: true, Types: true}, func(g *ast.Grammar, opts common.GenOptions) ([]byte, error) {
		b, err := generate(g, opts)
		if err != nil || mutate == nil {
			return b, err
		}
		mutated := mutate(string(b))
		if mutated == string(b) {
			return nil, fmt.Errorf("the mutation changes nothing")
		}
		return []byte(mutated), nil
	})
	lines := strings.Split(strings.TrimSuffix(out, "\n"), "\n")
	if len(lines) != len(checkpointInputs) {
		t.Fatalf("%d lines of results for %d inputs:\n%s", len(lines), len(checkpointInputs), out)
	}
	kind := "batch"
	if !stream {
		kind = "batch without a stream"
	}
	mismatches := map[string][]string{}
	add := func(kind, in, what string, got, want any) {
		g, w := fmt.Sprint(got), fmt.Sprint(want)
		if g != w {
			mismatches[kind] = append(mismatches[kind], fmt.Sprintf("%s %q: %s\n generated %s\n want      %s", kind, in, what, g, w))
		}
	}
	streams := map[string][]string{}
	for i, in := range checkpointInputs {
		var r tsCheckpointResult
		if err := json.Unmarshal([]byte(lines[i]), &r); err != nil {
			t.Fatalf("%v: %s", err, lines[i])
		}
		node, errs, units := engineCheckpointBatch(t, prog, in)
		add(kind, in, "node", r.Node, node)
		add(kind, in, "errors", r.Errors, errs)
		add(kind, in, "compute units", r.Units, units)
		if stream {
			streams[in] = r.TypedStream
		}
		// A failed parse has no value, while the stream delivered the elements before the error.
		want := streams[in]
		if !stream {
			want = typedStream[in]
		}
		if node == "null" {
			want = nil
		}
		got, _ := json.Marshal(r.Typed)
		wantJSON, _ := json.Marshal(want)
		add("typed "+kind, in, "typed items against the typed stream", string(got), string(wantJSON))
		add("typed "+kind, in, "typed errors", r.TypedErrors, errs)
	}
	return mismatches, streams
}

// TestGeneratedTSCheckpointsMatchEngine checks that the recovery pass of a generated TypeScript parser
// resumes the top call of a start rule with a #stream repetition from the last commit point of its
// strict pass, in every parse of the rule: the batch parse equals the engine's, with its compute units,
// for a parser with a stream and for one without it, whose batch parses resume as well; the stream
// delivers the engine's elements, diagnostics, errors and compute units in every chunking; and the typed batch parse has the elements of the
// typed stream, with the errors of the batch parse. With a library whose recovery pass restarts from
// the beginning of the input, each kind of parse must differ.
func TestGeneratedTSCheckpointsMatchEngine(t *testing.T) {
	t.Parallel()
	if testing.Short() {
		t.Skip("runs generated code")
	}
	compare := func(mutate func(string) string) map[string][]string {
		all := map[string][]string{}
		withStream, streams := tsCheckpointMismatches(t, true, nil, mutate)
		without, _ := tsCheckpointMismatches(t, false, streams, mutate)
		for _, m := range []map[string][]string{withStream, without} {
			for k, v := range m {
				all[k] = append(all[k], v...)
			}
		}
		all["stream"] = streamOracleMismatches(t, checkpointGrammar, checkpointInputs, streamOptions{Callback: true, Missing: 8}, mutate)
		return all
	}
	for _, ms := range compare(nil) {
		for _, m := range ms {
			t.Error(m)
		}
	}
	restart := func(src string) string {
		if !strings.Contains(src, checkpointResume) {
			t.Fatalf("the library does not have %q", checkpointResume)
		}
		return strings.Replace(src, checkpointResume, checkpointRestart, 1)
	}
	mutant := compare(restart)
	for _, kind := range []string{"batch", "batch without a stream", "typed batch", "typed batch without a stream", "stream"} {
		if len(mutant[kind]) == 0 {
			t.Errorf("a recovery pass that restarts: every %s parse matched", kind)
		}
	}
}

// checkpointDocumentEdits are the texts of the Documents of checkpointGrammar and the text that an edit at
// the end of each makes. The first parse of each fails in the strict pass after its run of "ax" and
// recovers; the strict pass after the edit fails there again, with the run of "ax" reused from the record
// of the first parse when it is long enough to be recorded.
var checkpointDocumentEdits = [][2]string{
	{"axcz;", "b"},
	{strings.Repeat("ax", 40) + "cz;", "b"},
	{strings.Repeat("ax", 40) + "b", "b"},
}

// reusedCheckpoint matches the checkpoint that a parse records for an element of the #stream repetition
// that a Document parse reuses, in the printed body of the start rule, with what precedes it as $1.
var reusedCheckpoint = regexp.MustCompile(`(= p\.resumeNext\(\w+\)[^\n]*\n(?:[^\n]*\n){3}\s*)if \(\w+\) p\.checkpoint\([^\n]*\);`)

// tsCheckpointDocumentScript prints, for each text and edit of EDITS, whether the parse of a Document
// after the edit returns what a parse of its text from scratch returns, with up to 8 missing tokens.
const tsCheckpointDocumentScript = `
import { parseWithOptions, createDocument, marshal } from "./parser.ts";

const edits: [string, string][] = JSON.parse(EDITS);
const options = { missingTokens: 8, expectations: true };
const show = (r: { node: unknown; error: Error | null }) => (r.node === null ? "null" : marshal(r.node as never)) + " " + (r.error === null ? "ok" : r.error.message);
for (const [text, added] of edits) {
  const { document: d, error } = createDocument(text, options);
  if (d === null) throw error;
  const first = show(d.parse()) === show(parseWithOptions(text, options));
  d.edit(text.length, text.length, added);
  const edited = show(d.parse()) === show(parseWithOptions(text + added, options));
  console.log(first && edited ? "same" : "differs", JSON.stringify(text + added));
}
`

// tsCheckpointDocumentDiffs returns the texts of checkpointDocumentEdits whose parses by a Document of the
// generated TypeScript parser, changed by mutate if not nil, differ from a parse from scratch.
func tsCheckpointDocumentDiffs(t *testing.T, mutate func(string) string) []string {
	t.Helper()
	g, err := parseTest(checkpointGrammar)
	if err != nil {
		t.Fatal(err)
	}
	data, _ := json.Marshal(checkpointDocumentEdits)
	quoted, _ := json.Marshal(string(data))
	script := strings.Replace(tsCheckpointDocumentScript, "EDITS", string(quoted), 1)
	out := codegentest.RunTSGrammarScriptBundle(t, g, script, common.GenOptions{Start: "main", Document: true, Expectations: true}, func(g *ast.Grammar, opts common.GenOptions) ([]byte, error) {
		b, err := codegentest.GenerateTSBundle(g, opts)
		if err != nil || mutate == nil {
			return b, err
		}
		mutated := mutate(string(b))
		if mutated == string(b) {
			return nil, fmt.Errorf("the mutation changes nothing")
		}
		return []byte(mutated), nil
	})
	var diffs []string
	for _, l := range strings.Split(strings.TrimSpace(out), "\n") {
		if !strings.HasPrefix(l, "same ") {
			diffs = append(diffs, l)
		}
	}
	return diffs
}

// TestGeneratedTSDocumentCheckpoints checks that the recovery pass of a Document parse of a start rule with
// a #stream repetition resumes from the last commit point of its strict pass after an edit as a parse from
// scratch does: the strict pass evaluates the top call that the memo holds a failure of, and records the
// checkpoints of the elements of the repetition that it reuses from the run of the parse before. The mutants
// that reuse the failure and that record no checkpoint for a reused element are caught.
func TestGeneratedTSDocumentCheckpoints(t *testing.T) {
	t.Parallel()
	if testing.Short() {
		t.Skip("runs generated code")
	}
	for _, d := range tsCheckpointDocumentDiffs(t, nil) {
		t.Error(d)
	}
	reuseFailure := "    if (top) return e !== null && (e.vgen === log.length || this.memoAdvance(e, log)) && e.ok && e.end === this.n ? e : null;\n"
	mutants := map[string]func(string) string{
		"reuse the top failure": func(src string) string {
			if !strings.Contains(src, reuseFailure) {
				t.Fatalf("the library does not have %q", reuseFailure)
			}
			return strings.Replace(src, reuseFailure, "", 1)
		},
		// The checkpoint of a reused element follows its count, after resumeNext.
		"no checkpoint for a reused element": func(src string) string {
			return reusedCheckpoint.ReplaceAllString(src, "$1")
		},
	}
	for name, mutate := range mutants {
		if len(tsCheckpointDocumentDiffs(t, mutate)) == 0 {
			t.Errorf("mutant %q: every Document parse matched", name)
		}
	}
}

// tsCheckpointMemoryScript prints the least memory limit under which a batch parse and a stream of an
// input that resumes after 200 elements succeed, by bisection.
const tsCheckpointMemoryScript = `
import { parseWithOptions, createStream } from "./parser.ts";

const input = "ax".repeat(200) + "b";
const batch = (memory: number) => parseWithOptions(input, { missingTokens: 8, limits: { memory } }).node !== null;
function stream(memory: number): boolean {
  const { stream: s, error } = createStream({ missingTokens: 8, limits: { memory } });
  if (s === null) throw error;
  return s.feed(new TextEncoder().encode(input), true).state === "done";
}
function least(ok: (memory: number) => boolean): number {
  let lo = 1, hi = 1 << 26;
  while (lo < hi) {
    const m = Math.floor((lo + hi) / 2);
    if (ok(m)) hi = m;
    else lo = m + 1;
  }
  return lo;
}
console.log(least(batch), least(stream));
`

// tsCheckpointLeast returns the least memory limits of tsCheckpointMemoryScript for the batch parse and
// the stream of the generated parser of checkpointGrammar, changed by mutate if not nil.
func tsCheckpointLeast(t *testing.T, mutate func(string) string) (batch, stream int) {
	t.Helper()
	g, err := parseTest(checkpointGrammar)
	if err != nil {
		t.Fatal(err)
	}
	out := codegentest.RunTSGrammarScriptBundle(t, g, tsCheckpointMemoryScript, common.GenOptions{Start: "main"}, func(g *ast.Grammar, opts common.GenOptions) ([]byte, error) {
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
	if _, err := fmt.Sscan(out, &batch, &stream); err != nil {
		t.Fatalf("%v: %q", err, out)
	}
	return batch, stream
}

// TestGeneratedTSCheckpointMemory checks that a recovery pass that resumes from the checkpoint of its
// strict pass keeps the strict pass's storage counted under a memory limit, in a batch parse and in a
// stream: the checkpoint holds the strict pass's values until the parse ends. The mutants that release
// the strict pass's storage before such a recovery pass succeed under a lower limit.
func TestGeneratedTSCheckpointMemory(t *testing.T) {
	t.Parallel()
	if testing.Short() {
		t.Skip("runs generated code")
	}
	batch, stream := tsCheckpointLeast(t, nil)
	release := func(from, to string) func(string) string {
		return func(src string) string { return strings.Replace(src, from, to, 1) }
	}
	mb, _ := tsCheckpointLeast(t, release("  if (document === null && !(strict.p?.resumable() ?? false)) control?.releasePass();\n", "  if (document === null) control?.releasePass();\n"))
	if mb >= batch {
		t.Errorf("a batch parse that releases the strict storage needs %d bytes, the parse %d", mb, batch)
	}
	_, ms := tsCheckpointLeast(t, release("    if (!p.resumable()) control?.releasePass();\n", "    control?.releasePass();\n"))
	if ms >= stream {
		t.Errorf("a stream that releases the strict storage needs %d bytes, the stream %d", ms, stream)
	}
}
