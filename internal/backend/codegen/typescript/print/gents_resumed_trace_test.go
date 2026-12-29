package print_test

import (
	"encoding/json"
	"fmt"
	"slices"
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

// resumedTraceGrammars are start rules with a #stream repetition whose recovery passes resume at a commit
// point: one with captures, whose call takes a frame, and one without, which has no typed parse.
var resumedTraceGrammars = []struct {
	name, src string
	typed     bool
}{
	{"frame", checkpointGrammar, true},
	{"no frame", "@start\nrule main = item* #stream $$\n" + checkpointItem, false},
}

// resumedTraceInputs are inputs whose recovery pass resumes and matches, resumes and fails, and starts at
// the beginning, and one that the strict pass matches.
var resumedTraceInputs = []string{"axb", "axcz;", "axq", "cz;", "axax"}

// tsResumedTraceScript prints, for each form of a parse of the parser and each input of INPUTS, the events
// of the calls at depth 1 and the numbers of parses and of calls of main that a profile counts.
const tsResumedTraceScript = `
import * as P from "./parser.ts";

const p = P as any;
const missingTokens = 8;
const ways: Record<string, (input: string, observers: any) => unknown> = {
  parse: (input, o) => p.parseWithOptions(input, { missingTokens, ...o }),
  recognize: (input, o) => p.recognizeWithOptions(input, { missingTokens, ...o }),
};
if (p.parseValueWithOptions !== undefined) {
  ways["value"] = (input, o) => p.parseValueWithOptions(input, { missingTokens, ...o });
}
if (p.createStream !== undefined) {
  ways["stream"] = (input, o) => p.createStream({ missingTokens, ...o }).stream.feed(new TextEncoder().encode(input), true);
}
if (p.createDocument !== undefined) {
  ways["document"] = (input, o) => p.createDocument(input, { missingTokens }).document.parse(o);
}
for (const way of Object.keys(ways)) {
  for (const input of INPUTS) {
    const events: string[] = [];
    const profile = new p.Profile();
    const trace = (e: any) => {
      if (e.depth === 1) events.push(JSON.stringify([e.kind, e.pass, e.rule, e.level, e.pos, e.matched, e.end, e.memo, e.evals, e.examined]));
    };
    ways[way]!(input, { trace, profile });
    const s = profile.snapshot();
    console.log(JSON.stringify({ way, input, events, parses: s.parses, calls: s.rules.find((r: any) => r.rule === "main").calls, byPass: s.passes.map((x: any) => x.rules.find((r: any) => r.rule === "main")?.calls ?? 0) }));
  }
}
`

// resumedTraceLine is a line of tsResumedTraceScript.
type resumedTraceLine struct {
	Way, Input    string
	Events        []string
	Parses, Calls int
	ByPass        []int // the calls of main in the profile of the strict pass and of the recovery pass
}

// engineTopEvents returns the events of the calls at depth 1 of the engine's batch parse of in or, with
// stream set, of its stream parse, as tsResumedTraceScript prints them.
func engineTopEvents(t *testing.T, prog *engine.Program, in string, stream bool) []string {
	t.Helper()
	var events []string
	o := engine.ParseOptions{Unit: input.CodePoints, MissingTokens: 8, Trace: func(e engine.TraceEvent) {
		if e.Depth != 1 {
			return
		}
		b, err := json.Marshal([]any{e.Kind, e.Pass, e.Rule, e.Level, e.Pos, e.Matched, e.End, e.Memo, e.Evals, e.Examined})
		if err != nil {
			t.Fatal(err)
		}
		events = append(events, string(b))
	}}
	// The error of an invalid input is no concern of the events.
	if stream {
		_ = prog.ParseStreamWith("main", strings.NewReader(in), func(value.Node) error { return nil }, o)
	} else {
		_, _ = prog.ParseWith("main", in, o)
	}
	return events
}

// resumedTraceMismatches describes, by the form of the parse, the parses of the generated parsers of src,
// one with a stream and one with Documents, with typed parses if typed, changed by mutate if not nil, whose events of the top calls
// differ from the engine's or whose profile counts another number of passes. The first parse of a Document
// is a parse from scratch, whose events are those of the batch parse.
func resumedTraceMismatches(t *testing.T, src string, typed bool, mutate func(string) string) map[string][]string {
	t.Helper()
	prog := compileBare(t, src, check.Options{})
	inputs, _ := json.Marshal(resumedTraceInputs)
	script := strings.Replace(tsResumedTraceScript, "INPUTS", string(inputs), 1)
	found := map[string][]string{}
	for _, document := range []bool{false, true} {
		generate := codegentest.GenerateTSStreamBundle
		if document {
			generate = codegentest.GenerateTSBundle
		}
		opts := common.GenOptions{Start: "main", Recognize: true, Types: typed, Observability: true, Document: document}
		out := codegentest.RunTSGrammarScriptBundle(t, mustParse(src), script, opts, func(g *ast.Grammar, opts common.GenOptions) ([]byte, error) {
			b, err := generate(g, opts)
			if err != nil || mutate == nil {
				return b, err
			}
			return []byte(mutate(string(b))), nil
		})
		lines := strings.Split(strings.TrimSpace(out), "\n")
		ways := 3 // parse, recognize and the stream or the Document
		if typed {
			ways++
		}
		if want := ways * len(resumedTraceInputs); len(lines) != want {
			t.Fatalf("%d parses, want %d:\n%s", len(lines), want, out)
		}
		for _, line := range lines {
			var got resumedTraceLine
			if err := json.Unmarshal([]byte(line), &got); err != nil {
				t.Fatalf("%v: %s", err, line)
			}
			want := engineTopEvents(t, prog, got.Input, got.Way == "stream")
			passes := len(want) / 2
			if !slices.Equal(got.Events, want) {
				found[got.Way] = append(found[got.Way], fmt.Sprintf("%s of %q: events\n generated %v\n engine    %v", got.Way, got.Input, got.Events, want))
			}
			if byPass := []int{1, passes - 1}; !slices.Equal(got.ByPass, byPass) {
				found[got.Way] = append(found[got.Way], fmt.Sprintf("%s of %q: the profile counts %v calls of main by pass, want %v", got.Way, got.Input, got.ByPass, byPass))
			}
			if got.Parses != passes || got.Calls != passes {
				found[got.Way] = append(found[got.Way], fmt.Sprintf("%s of %q: the profile counts %d parses and %d calls of main, want %d", got.Way, got.Input, got.Parses, got.Calls, passes))
			}
		}
	}
	return found
}

// TestGeneratedTSResumedTopCallTrace checks that a trace and a profile of a generated TypeScript parse see
// one call of the start rule at depth 1 in each pass, also in a recovery pass that resumes at the last
// commit point (spec/runtime/observability.md#engine-tracing), with the fields of the engine's events, in
// every form of a parse. The mutants, which do not report the call of a pass that resumes in a batch parse,
// in a stream and in a Document, and the one that does not name the recovery pass, are caught in the forms
// that they change.
func TestGeneratedTSResumedTopCallTrace(t *testing.T) {
	t.Parallel()
	if testing.Short() {
		t.Skip("runs generated code")
	}
	const (
		batch    = "    override resumeTop(r: Rule): R {\n      const o = this.observation!;\n"
		stream   = "    override *resumeTopGen(r: Rule): Generator<number, R, void> {\n      const o = this.observation!;\n"
		document = "  override resumeTop(r: Rule): R {\n    const o = this.observation;\n    if (o === null) return"
	)
	mutants := []struct {
		name, from, to string
		ways           []string
	}{
		{"batch", batch, "    override resumeTop(r: Rule): R {\n      if (r !== null) return super.resumeTop(r);\n      const o = this.observation!;\n", []string{"parse", "recognize", "value"}},
		{"stream", stream, "    override *resumeTopGen(r: Rule): Generator<number, R, void> {\n      if (r !== null) return yield* super.resumeTopGen(r);\n      const o = this.observation!;\n", []string{"stream"}},
		{"Document", document, "  override resumeTop(r: Rule): R {\n    const o = this.observation;\n    if (r !== null) return", []string{"document"}},
		// The events and the counts of the recovery pass then name the strict pass.
		{"pass", "    this.observation?.startRecoveryPass();\n", "", []string{"parse", "recognize", "value", "stream", "document"}},
	}
	for _, g := range resumedTraceGrammars {
		for _, ms := range resumedTraceMismatches(t, g.src, g.typed, nil) {
			for _, m := range ms {
				t.Errorf("%s: %s", g.name, m)
			}
		}
		for _, m := range mutants {
			applied := false
			found := resumedTraceMismatches(t, g.src, g.typed, func(src string) string {
				applied = applied || strings.Contains(src, m.from)
				return strings.Replace(src, m.from, m.to, 1)
			})
			if !applied {
				t.Fatalf("no parser has %q", m.from)
			}
			for _, way := range m.ways {
				if len(found[way]) == 0 && (g.typed || way != "value") {
					t.Errorf("%s: the %s mutant: every %s parse matched", g.name, m.name, way)
				}
			}
		}
	}
}
