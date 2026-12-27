package codegentest

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"syntaxir.dev/sxir/internal/backend/codegen/common"
	"syntaxir.dev/sxir/internal/testing/childexec"
	"syntaxir.dev/sxir/internal/testing/compiletest"
)

// GeneratedNestingRuns builds the Go parser of the grammar src once for each set of options of
// variants, all in one program, and returns for each the result, the expectations and the units of
// its parse and its recognition of every input of inputs(limit), under each depth limit of limits,
// one line each, in that order. A variant's Package, Start, Recognize and Lib are set here. A variant
// without limit controls (NoLimitControls) counts no units, and its lines end with "units=-". A
// TypedOnly variant parses with ParseValue, whose node is the JSON of the typed value, and a Stream
// variant with ParseStream, whose node is the list of the elements it passed on.
func GeneratedNestingRuns(t *testing.T, goBin, src string, variants []common.GenOptions, limits []int, inputs func(limit int) []string) []string {
	t.Helper()
	g, err := compiletest.Parse(src)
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
	write("go.mod", GoModAt("codegentest", LibCopy()))
	var imports, parsers strings.Builder
	for k, o := range variants {
		o.Package, o.Start, o.Recognize = fmt.Sprintf("v%d", k), "main", true
		switch {
		case o.NoLimitControls:
			// GenerateCode would give the parser the form of the fixtures; the variant asks for its own.
			// The types package of a typed parser stays apart, as generated.
			o.Lib, o.KeepComments = common.LibImport, true
			if o.Types {
				o.Module = "codegentest/" + o.Package
			}
			files, err := Generate(t, g, o)
			if err != nil {
				t.Fatalf("variant %d: %v", k, err)
			}
			if o.Types {
				for _, f := range files {
					write(o.Package+"/"+f.Path, string(f.Content))
				}
			} else {
				write(o.Package+"/parser.go", string(MergeGenerated(files)))
			}
		default:
			code, err := GenerateCode(t, g, o)
			if err != nil {
				t.Fatalf("variant %d: %v", k, err)
			}
			write(o.Package+"/parser.go", string(code))
		}
		fmt.Fprintf(&imports, "\t%s \"codegentest/%[1]s\"\n", o.Package)
		report := ", sxirruntime.WithComputeReport(&n)"
		if o.NoLimitControls {
			report = ""
		}
		parse := fmt.Sprintf("v, err := %s.Parse(s, opts...)", o.Package)
		switch {
		case o.TypedOnly:
			parse = fmt.Sprintf("v, err := %s.ParseValue(s, opts...)", o.Package)
		case o.Stream:
			parse = fmt.Sprintf("var v []sxirvalue.Node; err := %s.ParseStream(strings.NewReader(s), func(n sxirvalue.Node) error { v = append(v, n); return nil }, opts...)", o.Package)
		}
		fmt.Fprintf(&parsers, "\tfunc(s string, l uint64, recognize bool) (any, error, string) { var n sxirruntime.ComputeReport; opts := []sxirruntime.ParseOption{sxirruntime.WithLimits(sxirruntime.Limits{Depth: l})%[2]s}; units := func() string { if %[3]t { return \"-\" }; return fmt.Sprint(n.Units) }; if recognize { err := %[1]s.Recognize(s, opts...); return nil, err, units() }; %[4]s; return v, err, units() },\n", o.Package, report, o.NoLimitControls, parse)
	}
	type run struct {
		Limit  int
		Inputs []string
	}
	var runs []run
	for _, l := range limits {
		runs = append(runs, run{l, inputs(l)})
	}
	write("main.go", `package main

import (
	"encoding/json"
	"fmt"
	"os"
	"strings"

	sxirruntime "syntaxir.dev/sxir/pkg/runtime"
	sxirvalue "syntaxir.dev/sxir/pkg/runtime/value"
`+imports.String()+`)

var _ = strings.NewReader
var _ sxirvalue.Node

var parsers = []func(string, uint64, bool) (any, error, string){
`+parsers.String()+`}

func main() {
	var runs []struct {
		Limit  int
		Inputs []string
	}
	data, _ := os.ReadFile(os.Args[1])
	json.Unmarshal(data, &runs)
	for k, parse := range parsers {
		for _, r := range runs {
			for _, s := range r.Inputs {
				for _, recognize := range []bool{false, true} {
					n, err, units := parse(s, uint64(r.Limit), recognize)
					out := map[string]any{"node": n}
					if err != nil {
						out["err"] = err.Error()
					}
					b, _ := json.Marshal(out)
					fmt.Printf("%d\t%d %q recognize=%t: %s units=%s\n", k, r.Limit, s, recognize, b, units)
				}
			}
		}
	}
}
`)
	data, err := json.Marshal(runs)
	if err != nil {
		t.Fatal(err)
	}
	write("runs.json", string(data))
	cmd := childexec.Command(goBin, "run", ".", "runs.json")
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), GoFlagsEnv, "GOTOOLCHAIN=local")
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("go run: %v\n%s", err, out)
	}
	return splitVariantLines(t, string(out), len(variants))
}

// TSNestingRuns is GeneratedNestingRuns for the TypeScript parsers of src, which the Node executable
// node runs, in the form of its lines: the result's JSON object has no err without an error, and the
// err before the node, which is the JSON value of the result, as ResultJSON writes it. A thrown error (a
// limit's) stands where the result's error does, its message prefixed with "thrown: ", and a variant
// without limit controls ends its lines with "units=-". A Stream variant is printed as with -stream and
// parses with createStream, fed the whole input at once, whose node is the list of the elements it passed
// on.
func TSNestingRuns(t *testing.T, node, src string, variants []common.GenOptions, limits []int, inputs func(limit int) []string) []string {
	t.Helper()
	g, err := compiletest.Parse(src)
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	write := func(name, content string) {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write("package.json", `{"type": "module"}`+"\n")
	var controlled, stream []bool
	for k, o := range variants {
		controlled = append(controlled, !o.NoLimitControls)
		stream = append(stream, o.Stream)
		o.Start, o.Recognize = "main", true
		generate := GenerateTSBundle
		if o.Stream {
			o.Stream, generate = false, GenerateTSStreamBundle
		}
		b, err := generate(g, o)
		if err != nil {
			t.Fatalf("variant %d: %v", k, err)
		}
		write(fmt.Sprintf("v%d.ts", k), string(b))
	}
	type run struct {
		Limit  int      `json:"limit"`
		Inputs []string `json:"inputs"`
	}
	var runs []run
	for _, l := range limits {
		runs = append(runs, run{l, inputs(l)})
	}
	data, err := json.Marshal(runs)
	if err != nil {
		t.Fatal(err)
	}
	write("runs.json", string(data))
	ctl, err := json.Marshal(controlled)
	if err != nil {
		t.Fatal(err)
	}
	str, err := json.Marshal(stream)
	if err != nil {
		t.Fatal(err)
	}
	write("nesting.mjs", fmt.Sprintf(`import { readFileSync } from "node:fs";
const runs = JSON.parse(readFileSync(process.argv[2], "utf8"));
const controlled = %s;
const stream = %s;
const lines = [];
for (let k = 0; k < %d; k++) {
  const m = await import("./v" + k + ".ts");
  for (const r of runs) {
    for (const s of r.inputs) {
      for (const recognize of [false, true]) {
        const used = { units: "-", strictUnits: 0, recoveryUnits: 0 };
        const opts = { unit: m.CodePoints, limits: { depth: r.limit } };
        if (controlled[k]) {
          used.units = 0;
          opts.computeReport = used;
        }
        let node = null, err = null;
        try {
          if (recognize) {
            const e = m.recognizeWithOptions(s, opts);
            err = e === null ? null : e.message;
          } else if (stream[k]) {
            const { stream: st, error } = m.createStream(opts);
            if (st === null) throw error;
            const r = st.feed(new TextEncoder().encode(s), true);
            node = r.elements.map((e) => JSON.parse(m.marshal(e)));
            err = r.error === null ? null : r.error.message;
          } else {
            const res = m.parseWithOptions(s, opts);
            node = JSON.parse(m.marshal(res.node));
            err = res.error === null ? null : res.error.message;
          }
        } catch (e) {
          err = "thrown: " + e.message;
        }
        lines.push(k + "\t" + r.limit + " " + JSON.stringify(s) + " recognize=" + recognize + ": " + JSON.stringify(err === null ? { node } : { err, node }) + " units=" + used.units);
      }
    }
  }
}
console.log(lines.join("\n"));
`, ctl, str, len(variants)))
	ctx, cancel := ChildContext(t, 0)
	defer cancel()
	cmd := childexec.CommandContext(ctx, node, "nesting.mjs", "runs.json")
	cmd.Dir = dir
	cmd.WaitDelay = ChildWaitDelay
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("node: %v\n%s", err, out)
	}
	return splitVariantLines(t, string(out), len(variants))
}

// splitVariantLines returns the lines of out, each the index of a variant, a tab and the text,
// gathered by variant.
func splitVariantLines(t *testing.T, out string, variants int) []string {
	t.Helper()
	got := make([]string, variants)
	for _, line := range strings.Split(strings.TrimSuffix(out, "\n"), "\n") {
		i := strings.IndexByte(line, '\t')
		var k int
		if i < 0 {
			t.Fatalf("unexpected output line %q", line)
		}
		if _, err := fmt.Sscan(line[:i], &k); err != nil || k < 0 || k >= variants {
			t.Fatalf("unexpected output line %q", line)
		}
		got[k] += line[i+1:] + "\n"
	}
	return got
}

// SkipStoreSrc is a grammar where whether a guard's skip stores the failures of the calls it passes
// over decides the nesting limit. On x((((y, pre matches "((((" and skips the call of the memoized
// rule a at y, whose guard rejects y; the evaluation that the skip replaces stores the failure of a
// there. r then nests four calls of itself and calls a at y, which that entry answers without
// entering a, so under the depth limit 5 the parse succeeds; a skip that stored nothing would enter
// a one call deeper and stop at the limit.
const SkipStoreSrc = `@start
rule main = (a "!" / a "?" / "x") (pre / r) $$
rule pre = "((((" (a / "y") "z"
rule r = "(" r / a / "y"
rule a = "x" a?
`

// SkipStoreLimits are the depth limits that SkipStoreSrc is parsed under: below, at and above the
// one that the stored failure decides.
var SkipStoreLimits = []int{4, 5, 6}

// SkipStoreInputs returns the inputs of SkipStoreSrc: the nesting that the stored failure decides and
// those around it, for every limit.
func SkipStoreInputs(int) []string {
	return []string{"x((((y", "x(((y", "x(((((y", "x((((x", "x((((yz"}
}

// A NestingCase is a grammar whose guards skip alternatives that call rules before their first
// terminal, where what the skip leaves decides the nesting limit, with the depth limits it is parsed
// under and the inputs of each.
type NestingCase struct {
	Name   string
	Src    string
	Limits []int
	Inputs func(limit int) []string
}

// NestingUnits matches the units at the end of a line of GeneratedNestingRuns, NestingRunsTS and the
// engine's runs of a NestingCase (enginetest.NestingRuns).
var NestingUnits = regexp.MustCompile(`(?m) units=[0-9-]+$`)

// NestingNodes matches the node of a line of the nesting runs, up to the units, which
// NestingOutcome removes so that parses whose values differ in form compare by their outcome.
var NestingNodes = regexp.MustCompile(`(?m)"node":.*\} units=`)

// NestingOutcome returns the lines of nesting runs without their nodes.
func NestingOutcome(lines string) string {
	return NestingNodes.ReplaceAllString(lines, "} units=")
}

// SkipStoreStreamSrc is SkipStoreSrc as the element of a #stream repetition, one call deeper: the
// stored failure decides x((((y; under the depth limit 6.
const SkipStoreStreamSrc = `@start
rule main = (s ";")* #stream $$
rule s = (a "!" / a "?" / "x") (pre / r)
rule pre = "((((" (a / "y") "z"
rule r = "(" r / a / "y"
rule a = "x" a?
`

// SkipStoreStreamInputs returns the inputs of SkipStoreStreamSrc, for every limit.
func SkipStoreStreamInputs(int) []string {
	return []string{"x((((y;", "x(((y;x((((y;", "x(((((y;", "x((((x;", ""}
}

// NestingCases are the grammars whose guard skips the nesting tests compare across the backends:
//
//   - "stored failure", SkipStoreSrc: the failure that a skipped call of a memoized rule stores
//     answers a later call without nesting.
//   - "memoized recursive callee": the guards of the alternatives r1 "x" and r1 "y" of n pass over the
//     call of r1, a memoized rule on a cycle, so each skip needs one more level and makes the effects
//     of the memo; on b the second skip is the second call of r1 there. Where the nesting limit does
//     not allow the call, the alternative is evaluated, and its call ends the parse at the limit, as
//     with ((b)) under the limit 3, which the last alternative would match after a skip.
//   - "recursive callees": as "memoized recursive callee" with the calls of rules on the cycle of n
//     that no parse from scratch memoizes, since only n calls them, which every backend that keeps
//     guards with calls skips: rec, whose guard is a literal's, and rc, whose guard is a class's.
//   - "class guard first": the guard of the class of rc "?" is the first guard of n over a call, so
//     where the nesting limit does not allow the call of rc it decides alone that the alternative is
//     evaluated; in "recursive callees" the guard of rec "!" decides that before it.
//   - "literal guard first": as "class guard first" for the literal of rec "?", which is not ASCII, so
//     that a generated Go parser tests it through the library and not in place.
//   - "skipped calls answer a deeper call": on y the guards of a "z" and a "w" pass over two calls of a
//     at 0, the second of which stores a's failure, and a? in x2, at nesting 3, takes it from the memo,
//     so the parse succeeds under the limit 2; a skip that made no effect of the memo would leave the
//     call to nest to 3 and end the parse at the limit.
var NestingCases = []NestingCase{
	{Name: "stored failure", Src: SkipStoreSrc, Limits: SkipStoreLimits, Inputs: SkipStoreInputs},
	{Name: "memoized recursive callee", Src: `@start
rule main = n $$
rule n = "(" n ")" / r1 "x" / r1 "y" / "b"
rule r1 = "a" r1?
`, Limits: []int{2, 3, 4}, Inputs: func(int) []string {
		return []string{"b", "(b)", "((b))", "ax", "(ay)", "((aay))", "c", "(c)"}
	}},
	{Name: "recursive callees", Src: `@start
rule main = n $$
rule n = "(" n ")" / rec "!" / rc "?" / "y"
rule rec = "a" n
rule rc = [b-c] n
`, Limits: []int{2, 3, 4, 5}, Inputs: func(int) []string {
		return []string{"y", "(y)", "((y))", "ay!", "(ay!)", "a(y)!", "(by?)", "((cy?))", "z", "(z)"}
	}},
	{Name: "class guard first", Src: `@start
rule main = n $$
rule n = "(" n ")" / rc "?" / "y"
rule rc = [b-c] n
`, Limits: []int{2, 3, 4, 5}, Inputs: func(int) []string {
		return []string{"y", "(y)", "((y))", "by?", "(by?)", "b(y)?", "z", "(z)", "((z))"}
	}},
	{Name: "literal guard first", Src: `@start
rule main = n $$
rule n = "(" n ")" / rec "?" / "y"
rule rec = "é" n
`, Limits: []int{2, 3, 4, 5}, Inputs: func(int) []string {
		return []string{"y", "(y)", "((y))", "éy?", "(éy?)", "é(y)?", "z", "(z)", "((z))"}
	}},
	{Name: "skipped calls answer a deeper call", Src: `@start
rule main = (a "z" / a "w" / x1) !.
rule a = "x" b
rule b = a?
rule x1 = "(" x1 ")" / x2
rule x2 = "[" x2 "]" / a? "y"
`, Limits: []int{2, 3}, Inputs: func(int) []string {
		return []string{"y", "(y)", "[y]", "xz", "xxw", "x"}
	}},
}
