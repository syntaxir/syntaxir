package codegentest

import (
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"syntaxir.dev/sxir/internal/backend/codegen/common"
	"syntaxir.dev/sxir/internal/testing/childexec"
	"syntaxir.dev/sxir/internal/testing/compiletest"
	"syntaxir.dev/sxir/pkg/grammar/ast"
)

// LimitEnding is a parse that ends early, by the run-time error of an action or by the nesting
// limit, after the events of a parse that a Compute limit may stop. The decision of the Compute limit
// is made by every check, and the check at the end of the parse comes before its outcome is returned
// (spec/runtime/parsing.md, Checks and Interruptions), also an outcome that ends the parse early: a
// parse of the input under a Compute limit ends with LimitCompute if and only if the total of the
// parse without the limit exceeds it, and otherwise ends as that parse does.
type LimitEnding struct {
	Name, Src, Input string
	// Depth is the nesting limit of every parse, 0 for the default.
	Depth int
	// Stream says that the start rule has a #stream repetition, so that a stream parse runs too.
	Stream bool
}

// LimitEndings are the cases of the end check: whole-rule actions that fail after the body's events,
// in node and typed rules, in a called rule after its caller's events, and in a stream element; and
// nestings past the nesting limit, of recursive rules and of an Operators Rule.
var LimitEndings = []LimitEnding{
	{Name: "whole-rule action", Src: "@start\nrule main = \"a\" \"b\" => 10 / 0\n", Input: "ab"},
	{Name: "action of a called rule", Src: "@start\nrule main = \"a\" \"b\" x \"d\"\nrule x = \"c\" [c-e]* => 1 / 0\n", Input: "abcccd"},
	{Name: "typed action", Src: "type R = { N int }\n@start\nrule main R = \"a\" n:[0-9]+ => R{N: len($n) / 0}\n", Input: "a123"},
	{Name: "stream element action", Src: "@start\nrule main = item* #stream !.\nrule item = [a-z] \";\" => 1 / 0\n", Input: "a;b;", Stream: true},
	{Name: "nesting limit", Src: "@start\nrule main = e $$\nrule e = \"(\" e \")\" / [a-z]+\n", Input: "((((x))))", Depth: 3},
	{Name: "Operators Rule nesting limit", Src: CalcOps, Input: "-(-(-(-(-1))))", Depth: 4},
}

// LimitEndingRun is one parse of a LimitEnding: by an entry point, under a Compute limit (0 for
// none), with the units it reported and its outcome: ok, syntax, action (the run-time error of an
// action), compute, depth, or the text of another error.
type LimitEndingRun struct {
	Entry   string
	Limit   uint64
	Units   uint64
	Outcome string
}

// String is the line of the run in a transcript.
func (r LimitEndingRun) String() string {
	return fmt.Sprintf("%s %d %d %s", r.Entry, r.Limit, r.Units, r.Outcome)
}

// ParseLimitEndingRuns reads a transcript of runs, one String line each.
func ParseLimitEndingRuns(t *testing.T, out string) []LimitEndingRun {
	t.Helper()
	var runs []LimitEndingRun
	for _, line := range strings.Split(strings.TrimSpace(out), "\n") {
		f := strings.SplitN(line, " ", 4)
		if len(f) != 4 {
			t.Fatalf("unexpected transcript line %q", line)
		}
		limit, err1 := strconv.ParseUint(f[1], 10, 64)
		units, err2 := strconv.ParseUint(f[2], 10, 64)
		if err1 != nil || err2 != nil {
			t.Fatalf("unexpected transcript line %q", line)
		}
		runs = append(runs, LimitEndingRun{Entry: f[0], Limit: limit, Units: units, Outcome: f[3]})
	}
	return runs
}

// LimitEndingProblems checks the runs of the case c: for each entry point, the parse without a limit
// (Limit 0) ends as the case says (an action error, or the nesting limit for a case with Depth), and
// the parse under each limit from 1 to one past its units ends with compute if and only if the limit
// is below them, and otherwise as the parse without a limit.
func LimitEndingProblems(c LimitEnding, runs []LimitEndingRun) []string {
	var bad []string
	free := map[string]LimitEndingRun{}
	for _, r := range runs {
		if r.Limit == 0 {
			free[r.Entry] = r
		}
	}
	if len(free) == 0 {
		return []string{c.Name + ": no parse without a limit"}
	}
	want := "action"
	if c.Depth != 0 {
		want = "depth"
	}
	for entry, r := range free {
		if r.Outcome != want {
			bad = append(bad, fmt.Sprintf("%s, %s without a limit: %s, want %s", c.Name, entry, r.Outcome, want))
		}
	}
	limited := map[string]int{}
	for _, r := range runs {
		f, ok := free[r.Entry]
		if r.Limit == 0 || !ok {
			continue
		}
		limited[r.Entry]++
		want := f.Outcome
		if r.Limit < f.Units {
			want = "compute"
		}
		if r.Outcome != want {
			bad = append(bad, fmt.Sprintf("%s, %s under Compute %d (%d units without a limit): %s, want %s", c.Name, r.Entry, r.Limit, f.Units, r.Outcome, want))
		}
	}
	for entry, f := range free {
		if limited[entry] != int(f.Units)+1 {
			bad = append(bad, fmt.Sprintf("%s, %s: %d parses under a limit, want %d", c.Name, entry, limited[entry], f.Units+1))
		}
	}
	return bad
}

// LimitEndingsGo runs the case c on the generated Go parser of its grammar, with types, Documents and,
// for a stream case, streams, and returns the transcript: for each entry point (parse, value,
// document, stream) the parse without a limit and the parses under each limit from 1 to one past its
// units. mutate, when not nil, changes the library's copy, for negative controls.
func LimitEndingsGo(t *testing.T, c LimitEnding, mutate func(path, src string) string) string {
	t.Helper()
	g, err := compiletest.Parse(c.Src)
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	write := func(name, content string) {
		path := filepath.Join(dir, name)
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	o := common.GenOptions{Package: "g", Module: "codegentest/g", Start: "main", Lib: common.LibEmbed, Types: true, Document: true, Stream: c.Stream}
	files, err := Generate(t, g, o)
	if err != nil {
		t.Fatal(err)
	}
	for _, f := range files {
		content := string(f.Content)
		if mutate != nil {
			content = mutate(f.Path, content)
		}
		write("g/"+f.Path, content)
	}
	write("go.mod", GoModAt("codegentest", LibCopy()))
	stream := ""
	if c.Stream {
		stream = `
	run("stream", func(opts ...g.ParseOption) error { return g.ParseStream(strings.NewReader(input), nil, opts...) })`
	}
	write("main.go", `package main

import (
	"errors"
	"fmt"
	"strings"

	"codegentest/g"
	sxirruntime "syntaxir.dev/sxir/pkg/runtime"
	sxirvalue "syntaxir.dev/sxir/pkg/runtime/value"
)

const input = `+strconv.Quote(c.Input)+`
const depth = `+strconv.Itoa(c.Depth)+`

func outcome(err error) string {
	var le *sxirruntime.LimitError
	var ses sxirvalue.SyntaxErrors
	var se *sxirvalue.SyntaxError
	switch {
	case err == nil:
		return "ok"
	case errors.As(err, &le) && le.Kind == sxirruntime.LimitCompute:
		return "compute"
	case errors.As(err, &le) && le.Kind == sxirruntime.LimitDepth:
		return "depth"
	case errors.As(err, &ses), errors.As(err, &se):
		return "syntax"
	case strings.HasPrefix(err.Error(), "action in "):
		return "action"
	}
	return "error: " + err.Error()
}

func run(entry string, parse func(...g.ParseOption) error) {
	once := func(limit uint64) uint64 {
		var units uint64
		compute := limit
		if limit == 0 {
			compute = sxirruntime.Unlimited
		}
		err := parse(g.WithLimits(g.Limits{Compute: compute, Depth: depth}), sxirruntime.WithComputeReport(&units))
		fmt.Println(entry, limit, units, outcome(err))
		return units
	}
	total := once(0)
	for l := uint64(1); l <= total+1; l++ {
		once(l)
	}
}

func main() {
	run("parse", func(opts ...g.ParseOption) error { _, err := g.Parse(input, opts...); return err })
	run("value", func(opts ...g.ParseOption) error { _, err := g.ParseValue(input, opts...); return err })
	run("document", func(opts ...g.ParseOption) error {
		d, err := g.NewDocument(input)
		if err != nil {
			return err
		}
		_, err = d.Parse(opts...)
		return err
	})`+stream+`
}
`)
	cmd := childexec.Command("go", "run", ".")
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), GoFlagsEnv, "GOTOOLCHAIN=local")
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("go run: %v\n%s", err, out)
	}
	return string(out)
}

// LimitEndingsTS is LimitEndingsGo for the generated TypeScript parser, whose entry points are
// parse, document and, for a stream case, stream. mutate, when not nil, changes the bundle.
func LimitEndingsTS(t *testing.T, c LimitEnding, mutate func(string) string) string {
	t.Helper()
	g, err := compiletest.Parse(c.Src)
	if err != nil {
		t.Fatal(err)
	}
	bundle := GenerateTSBundle
	if c.Stream {
		bundle = GenerateTSStreamBundle
	}
	if mutate != nil {
		gen := bundle
		bundle = func(g *ast.Grammar, o common.GenOptions) ([]byte, error) {
			b, err := gen(g, o)
			return []byte(mutate(string(b))), err
		}
	}
	stream := ""
	if c.Stream {
		stream = `
run("stream", (options) => {
  const { stream, error } = p.createStream(options);
  if (stream === null) return error;
  const r = stream.feed(new TextEncoder().encode(input), true);
  return r.state === "failed" ? r.error : null;
});`
	}
	script := `import * as p from "./parser.ts";
const input = ` + strconv.Quote(c.Input) + `;
const depth = ` + strconv.Itoa(c.Depth) + `;
const outcome = (e: unknown): string => {
  if (e === null || e === undefined) return "ok";
  if (e instanceof p.ParseInterruptionError && e.kind === "compute-limit") return "compute";
  if (e instanceof p.ParseInterruptionError && e.kind === "depth-limit") return "depth";
  if (e instanceof p.SyntaxError || e instanceof p.SyntaxErrors) return "syntax";
  const m = e instanceof Error ? e.message : String(e);
  return m.startsWith("action in ") ? "action" : "error: " + m;
};
const run = (entry: string, parse: (o: p.ParseOptions) => unknown) => {
  const once = (limit: number): number => {
    const used = { units: 0 };
    const limits: { compute: number; depth?: number } = { compute: limit === 0 ? Number.MAX_SAFE_INTEGER : limit };
    if (depth !== 0) limits.depth = depth;
    let e: unknown;
    try {
      e = parse({ limits, computeReport: used });
    } catch (x) {
      e = x;
    }
    console.log(entry, limit, used.units, outcome(e));
    return used.units;
  };
  const total = once(0);
  for (let l = 1; l <= total + 1; l++) once(l);
};
run("parse", (options) => p.parseWithOptions(input, options).error);
run("document", (options) => {
  const made = p.createDocument(input);
  if (made.error !== null) return made.error;
  return made.document!.parse(options).error;
});` + stream + "\n"
	return RunTSGrammarScriptBundle(t, g, script, common.GenOptions{Start: "main", Document: true}, bundle)
}
