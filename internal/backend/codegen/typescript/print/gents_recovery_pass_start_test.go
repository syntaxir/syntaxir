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

// The state that the recovery pass of a parse takes from the strict pass at its start: the count of
// compute units, which a parse that stops there reports, and the environment of the variables.

// passStartGrammar has a #stream repetition whose elements recover by insertion and by #recover, so that a
// parse that inserts tokens runs another table in its recovery pass than in its strict pass.
const passStartGrammar = `@start
rule main = xs:item* #stream $$
rule item = "a" ";" #missing / "a" "x" / "b" ";" #missing / ("c" ";") #recover(skip=[^;]* ";")
`

// tsPassStartScript prints, for each form of a parse of the input, the units of its strict pass and of the
// whole parse, the units that the parse reports when each observation of its cancellation signal in turn
// finds it canceled, and those of a parse of the input LONG that a memory limit stops, one byte below the
// least limit it needs, with the units of its strict pass.
const tsPassStartScript = `
import * as P from "./parser.ts";

const p = P as any;
const ways: Record<string, (input: string, options: any) => Error | null> = {
  batch: (input, options) => p.parseWithOptions(input, options).error,
};
if (p.createStream !== undefined) {
  ways["stream"] = (input, options) => {
    const { stream: s, error } = p.createStream(options);
    if (s === null) throw error;
    return s.feed(new TextEncoder().encode(input), true).error;
  };
}
if (p.createDocument !== undefined) {
  ways["document"] = (input, { missingTokens, withoutRecovery, ...options }) => {
    const { document: d, error } = p.createDocument(input, withoutRecovery ? { withoutRecovery } : { missingTokens });
    if (d === null) throw error;
    return d.parse(options).error;
  };
}
const interrupted = (e: any, kind: string) => e instanceof p.ParseInterruptionError && e.kind === kind;
for (const way of Object.keys(ways)) {
  const run = (input: string, options: any): [Error | null, number] => {
    const report = { units: 0, strictUnits: 0, recoveryUnits: 0 };
    const error = ways[way]!(input, { ...options, computeReport: report });
    return [error, report.units];
  };
  const strictOf = (input: string) => run(input, { withoutRecovery: true })[1];
  const [error, total] = run(INPUT, { missingTokens: 8 });
  if (!(error instanceof p.SyntaxErrors)) throw new Error(way + ": the parse does not recover: " + error);
  const stops: number[] = [];
  for (let k = 1; ; k++) {
    let n = 0;
    const [e, units] = run(INPUT, { missingTokens: 8, signal: { get aborted() { return ++n >= k; } } });
    if (!interrupted(e, "canceled")) break;
    stops.push(units);
  }
  let lo = 1, hi = 1 << 26;
  while (lo < hi) {
    const m = Math.floor((lo + hi) / 2);
    if (interrupted(run(LONG, { missingTokens: 8, limits: { memory: m } })[0], "memory-limit")) lo = m + 1;
    else hi = m;
  }
  const memory = run(LONG, { missingTokens: 8, limits: { memory: lo - 1 } });
  if (!interrupted(memory[0], "memory-limit")) throw new Error(way + ": no memory stop: " + memory[0]);
  console.log(JSON.stringify({ way, strict: strictOf(INPUT), total, stops, memory: memory[1], memoryStrict: strictOf(LONG) }));
}
`

// passStart is a line of tsPassStartScript.
type passStart struct {
	Way          string
	Strict       uint64
	Total        uint64
	Stops        []uint64
	Memory       uint64
	MemoryStrict uint64
}

// passStartProblems runs tsPassStartScript on the parser that generate makes, changed by mutate if not nil,
// and describes, by the form of the parse, the reports that leave out units of the strict pass.
func passStartProblems(t *testing.T, generate func(*ast.Grammar, common.GenOptions) ([]byte, error), document bool, mutate func(string) string) map[string][]string {
	t.Helper()
	// The recovery pass of the first input counts fewer units than its strict pass, so a count that starts
	// again shows, and that of the second needs more memory than its strict pass.
	short := strings.Repeat("ax", 600) + "b" + strings.Repeat("a;", 20)
	long := strings.Repeat("ax", 100) + "b" + strings.Repeat("a;", 1000)
	script := strings.NewReplacer("INPUT", fmt.Sprintf("%q", short), "LONG", fmt.Sprintf("%q", long)).Replace(tsPassStartScript)
	out := codegentest.RunTSGrammarScriptBundle(t, mustParse(passStartGrammar), script, common.GenOptions{Start: "main", Document: document}, mutatedBundle(generate, mutate))
	problems := map[string][]string{}
	for _, line := range strings.Split(strings.TrimSpace(out), "\n") {
		var s passStart
		if err := json.Unmarshal([]byte(line), &s); err != nil {
			t.Fatalf("%v: %s", err, line)
		}
		problems[s.Way] = []string{}
		add := func(format string, args ...any) {
			problems[s.Way] = append(problems[s.Way], s.Way+": "+fmt.Sprintf(format, args...))
		}
		if s.Total <= s.Strict || !slices.Contains(s.Stops, s.Strict) {
			add("%d units, %d of them in the strict pass, at whose end one of the stops at %v must be", s.Total, s.Strict, s.Stops)
		}
		if !slices.IsSorted(s.Stops) {
			add("a later stop reports fewer units: %v", s.Stops)
		}
		if s.Memory < s.MemoryStrict {
			add("the memory stop in the recovery pass reports %d units, the strict pass counts %d", s.Memory, s.MemoryStrict)
		}
	}
	return problems
}

// TestGeneratedTSStartOfPassUnits checks the compute report of a parse that stops at the start of its
// recovery pass or later in it: it holds the units of the strict pass, in a batch parse, a stream and a
// Document, whether a cancellation or the memory limit stops the parse. The mutants whose recovery pass
// counts from zero are caught.
func TestGeneratedTSStartOfPassUnits(t *testing.T) {
	t.Parallel()
	if testing.Short() {
		t.Skip("runs generated code")
	}
	forms := 0
	for _, document := range []bool{false, true} {
		generate := codegentest.GenerateTSStreamBundle
		if document {
			generate = codegentest.GenerateTSBundle
		}
		problems := passStartProblems(t, generate, document, nil)
		forms += len(problems)
		for _, ps := range problems {
			for _, p := range ps {
				t.Error(p)
			}
		}
		mutants := map[string]string{"batch": "      p.continueUnits(from);\n"}
		if document {
			mutants["document"] = mutants["batch"]
		} else {
			mutants["stream"] = "      q.continueUnits(p);\n"
		}
		for way, from := range mutants {
			if len(passStartProblems(t, generate, document, replaceOnce(from, ""))[way]) == 0 {
				t.Errorf("%s: the mutant whose recovery pass counts from zero is not caught", way)
			}
		}
	}
	if forms != 4 {
		t.Errorf("%d forms of a parse, want 4", forms)
	}
}

// tsPassEnvScript prints, for the batch parse and the stream or the Document, how often a pass resumed from
// a checkpoint (Parser.resumeStream), and how often it then ran in another environment than the initial one
// of its grammar, on an input that rebinds no variable.
const tsPassEnvScript = `
import * as P from "./parser.ts";

const p = P as any;
let resumed = 0, foreign = 0;
const resume = p.Parser.prototype.resumeStream;
p.Parser.prototype.resumeStream = function (this: any, max: number) {
  const n = resume.call(this, max);
  resumed++;
  if (this.env === null || this.env !== this.g.initEnv) foreign++;
  return n;
};
const show = (way: string, error: Error | null) => {
  if (!(error instanceof p.SyntaxErrors)) throw new Error(way + ": the parse does not recover: " + error);
  console.log(way, resumed, foreign);
  resumed = foreign = 0;
};
const input = "axaxb;axba;";
const options = { missingTokens: 8 };
show("batch", p.parseWithOptions(input, options).error);
if (p.createStream !== undefined) show("stream", p.createStream(options).stream.feed(new TextEncoder().encode(input), true).error);
if (p.createDocument !== undefined) show("document", p.createDocument(input, options).document.parse().error);
`

// TestGeneratedTSRecoveryPassEnvironment checks that a recovery pass that resumes at a commit point where no
// variable was rebound runs in the initial environment of its own grammar, although it runs the insertion
// table and the strict pass another one: the passes and tables of a parser share one Grammar, which holds
// the environment. So a variable that is never rebound adds nothing to the memory count of a batch parse or
// a stream (spec/runtime/parsing.md#memory-limit): the least memory limit at which the parse recovers is
// that of the grammar without the variable. The mutant whose resumed pass has an environment of its own
// fails the first check, and the one whose passes do, which the checkpoint then counts, the second.
func TestGeneratedTSRecoveryPassEnvironment(t *testing.T) {
	t.Parallel()
	if testing.Short() {
		t.Skip("runs generated code")
	}
	const own = "newEnv(this.g.initialVars.map(([, val]) => val), this.g.envDepth)"
	run := func(document bool, mutate func(string) string) string {
		generate := codegentest.GenerateTSStreamBundle
		if document {
			generate = codegentest.GenerateTSBundle
		}
		return codegentest.RunTSGrammarScriptBundle(t, mustParse("var v string\n"+passStartGrammar), tsPassEnvScript, common.GenOptions{Start: "main", Document: document}, mutatedBundle(generate, mutate))
	}
	foreign := replaceOnce("    this.env = ck.env;\n", "    this.env = "+own+";\n")
	for document, way := range map[bool]string{false: "stream", true: "document"} {
		if got, want := run(document, nil), fmt.Sprintf("batch 1 0\n%s 1 0\n", way); got != want {
			t.Errorf("resumed passes and those in a foreign environment: got\n%swant\n%s", got, want)
		}
		if got, want := run(document, foreign), fmt.Sprintf("batch 1 1\n%s 1 1\n", way); got != want {
			t.Errorf("a resumed pass with an environment of its own: got\n%swant\n%s", got, want)
		}
	}
	// The recovery pass needs more memory than the strict pass, as it holds the longer rest.
	inputs := []string{strings.Repeat("ax", 100) + "b" + strings.Repeat("a;", 1000)}
	with := tsCheckpointMemory(t, "var v string\n"+passStartGrammar, inputs, nil)
	without := tsCheckpointMemory(t, passStartGrammar, inputs, nil)
	counted := tsCheckpointMemory(t, "var v string\n"+passStartGrammar, inputs, replaceOnce("    this.env = g.initEnv;\n", "    this.env = "+own+";\n"))
	for i, o := range with {
		if o.Free != "recovered" || o.On != without[i].On {
			t.Errorf("%s: least memory %d with a variable that is never rebound (%s), %d without it", o.Way, o.On, o.Free, without[i].On)
		}
		if counted[i].On <= o.On {
			t.Errorf("%s: the mutant that counts the initial environment is not caught: least memory %d, want more than %d", o.Way, counted[i].On, o.On)
		}
	}
}
