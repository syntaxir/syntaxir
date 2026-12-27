package print_test

import (
	"strings"
	"sync/atomic"
	"testing"

	"syntaxir.dev/sxir/internal/backend/codegen/common"
	"syntaxir.dev/sxir/internal/backend/codegen/typescript/print"
	"syntaxir.dev/sxir/internal/testing/codegentest"
	"syntaxir.dev/sxir/internal/testing/tooltest"
	"syntaxir.dev/sxir/pkg/grammar/ast"
)

// tsStretchHead begins the stretch of a scan loop (scan_stretch.go), and tsPeekInPlace the read in place of
// the library's peek: the printer and the library have them with direct-reads on.
const (
	tsStretchHead = "const at = p.inPlace, from = p.pos;"
	tsPeekInPlace = "      this.psize = 1;\n      return at[this.pos]!;"
)

// directReadsGrammar has the forms of scan loops: a run of a class with a minimum, whose characters
// include some outside ASCII and outside the Basic Multilingual Plane, a run of a negated class between
// literals, and a repetition that a nest walks again from the same position, which is a scan site.
const directReadsGrammar = `@start
rule main = item* e? $$
rule item = w:word " " / str
rule word = [a-z\u{e9}\u{1d11e}]+
rule str = "\"" [^"\\]* "\""
rule e = "(" e? (ws ")")?
rule ws = [ ]*
`

// directReadsInputs end a run at the end of the input, at a character that the class leaves out, at a
// character that only the class of another run has, and on both sides of the hot span of a scan site.
var directReadsInputs = []string{
	"", "ab", "ab ", "a\u00e9\U0001d11e b \"x\u00e9 y\"", "\"\"", "\"ab\\", "\"ab",
	"((" + strings.Repeat(" ", 14) + ")", "((" + strings.Repeat(" ", 15) + ")", "((" + strings.Repeat(" ", 16) + ")",
	"(((((" + strings.Repeat(" ", 17), "(((((" + strings.Repeat(" ", 40) + ")",
	strings.Repeat("ab", 20) + "?",
}

// TestDirectReadsTSPrinted checks that direct-reads prints the stretch of each scan loop and the reads in
// place of the library, and that neither stays with the setting off.
func TestDirectReadsTSPrinted(t *testing.T) {
	t.Parallel()
	g, err := parseTest(directReadsGrammar)
	if err != nil {
		t.Fatal(err)
	}
	for _, off := range []bool{false, true} {
		opts := common.GenOptions{Start: "main"}
		if off {
			opts.NoOpt = []string{common.DirectReads}
		}
		code, err := codegentest.GenerateTSBundle(g, opts)
		if err != nil {
			t.Fatal(err)
		}
		if got := strings.Contains(string(code), tsStretchHead); got == off {
			t.Errorf("off %t: the parser has a stretch: %t", off, got)
		}
		if got := strings.Contains(string(code), tsPeekInPlace); got == off {
			t.Errorf("off %t: the library reads in place: %t", off, got)
		}
	}
}

// directReadsScript prints what a parse of each input gives under every compute limit up to the units it
// needs: the tree, the error with its counts, the units and the number of polls, which the signal counts.
// The last input is longer than the interval of the polls.
const directReadsScript = `import * as p from "./parser.ts";
const inputs: string[] = INPUTS;
function run(input: string, unit: p.Unit, compute: number): { text: string; ok: boolean } {
  let polls = 0;
  const signal = { get aborted() { polls++; return false; } };
  const computeReport: p.ComputeReport = { units: -1 };
  const r = p.parseWithOptions(input, compute === 0 ? { unit, signal, computeReport } : { unit, signal, computeReport, limits: { compute } });
  const e = r.error as (Error & { kind?: string; used?: number }) | null;
  const tree = e === null ? p.marshal(r.node) : "";
  return { text: [compute, computeReport.units, polls, tree, e === null ? "" : e.message, e?.kind, e?.used].join("|"), ok: e?.kind !== "compute-limit" };
}
for (const unit of [p.CodePoints, p.Bytes]) {
  for (const input of inputs) {
    console.log(JSON.stringify(input) + " " + unit + " " + run(input, unit, 0).text);
    for (let limit = 1; ; limit++) {
      const r = run(input, unit, limit);
      console.log(r.text);
      if (r.ok) break;
    }
  }
  const long = "ab".repeat(700) + " \"" + "x y".repeat(500) + "\"";
  for (const limit of [0, 255, 256, 257, 600, 1500]) console.log(run(long, unit, limit).text);
}
`

// directReadsRun returns the output of directReadsScript on the inputs for the parser of the grammar src with
// the options opts, whose bundle mutate changes if it is not nil.
func directReadsRun(t *testing.T, src string, inputs []string, opts common.GenOptions, mutate func(string) string) string {
	t.Helper()
	g, err := parseTest(src)
	if err != nil {
		t.Fatal(err)
	}
	quoted := make([]string, len(inputs))
	for i, in := range inputs {
		quoted[i] = print.TsString(in)
	}
	opts.Start = "main"
	script := strings.Replace(directReadsScript, "INPUTS", "["+strings.Join(quoted, ", ")+"]", 1)
	return codegentest.RunTSGrammarScriptBundle(t, g, script, opts, func(g *ast.Grammar, opts common.GenOptions) ([]byte, error) {
		code, err := codegentest.GenerateTSBundle(g, opts)
		if err == nil && mutate != nil {
			code = []byte(mutate(string(code)))
		}
		return code, err
	})
}

// directReadsMutants change the bounds of the stretch, each in one way that a result, a count of units or a
// poll of a limit shows.
var directReadsMutants = []struct{ name, old, new string }{
	{"the stretch passes a poll", "(left | 0) + 1;", "(left | 0) + 2;"},
	{"the stretch passes the hot span of a scan site", "? 15 - ", "? 16 - "},
	{"the stretch ignores a count past the limit", "n = left < 0 ? 0 : (left | 0) + 1;", "n = (left < 0 ? 0 : (left | 0)) + 1;"},
	{"the stretch counts no units", "p.units += i - from;\n", ""},
}

// TestDirectReadsTSLimits checks that a parser that reads in place gives, under every compute limit, the
// tree, the error, the units and the polls of one that reads each character with the library's peek, in both
// units, and that a parser with a wrong bound of the stretch does not.
func TestDirectReadsTSLimits(t *testing.T) {
	t.Parallel()
	off := common.GenOptions{NoOpt: []string{common.DirectReads}}
	want := directReadsRun(t, directReadsGrammar, directReadsInputs, off, nil)
	if got := directReadsRun(t, directReadsGrammar, directReadsInputs, common.GenOptions{}, nil); got != want {
		at := codegentest.DiffAt(got, want)
		t.Fatalf("the parser that reads in place differs:\n got  %s\n want %s", codegentest.Clip(got, at), codegentest.Clip(want, at))
	}
	for _, m := range directReadsMutants {
		t.Run(m.name, func(t *testing.T) {
			t.Parallel()
			got := directReadsRun(t, directReadsGrammar, directReadsInputs, common.GenOptions{}, func(src string) string {
				if !strings.Contains(src, m.old) {
					t.Errorf("the parser has no text %q to change", m.old)
				}
				return strings.ReplaceAll(src, m.old, m.new)
			})
			if got == want {
				t.Error("the changed parser gives the same output")
			}
		})
	}
}

// TestDirectReadsTSMatchEngine checks the parsers with the setting on and off against the engine, in both
// units, with a Document before and after edits, and that a Document whose parses read in place, and so do
// not record what they examine, reuses wrong results.
func TestDirectReadsTSMatchEngine(t *testing.T) {
	t.Parallel()
	if testing.Short() {
		t.Skip("runs generated TypeScript")
	}
	node := tooltest.RequireNode(t)
	cases := append([]codegentest.Case{{Name: "scan loops", Src: directReadsGrammar, Inputs: directReadsInputs}}, codegentest.ScanSiteCases(20)...)
	for _, noOpt := range [][]string{nil, {common.DirectReads}} {
		for _, m := range codegentest.TSParsersUnitsMismatches(t, node, cases, common.GenOptions{NoOpt: noOpt}, nil) {
			t.Errorf("without %q: %s", noOpt, m)
		}
		codegentest.TSParsersCorpus(t, node, cases, common.GenOptions{NoOpt: noOpt, Document: true})
	}
	const tracked = "    override inPlaceUnits(): Int32Array {\n      return new Int32Array(0);\n    }\n"
	var found atomic.Bool
	got := codegentest.TSParsersMismatches(t, node, cases[:1], common.GenOptions{Document: true}, func(src string) string {
		if strings.Contains(src, tracked) {
			found.Store(true)
		}
		return strings.Replace(src, tracked, "", 1)
	})
	if !found.Load() {
		t.Fatal("the library has no layer that reads nothing in place: the control proves nothing")
	}
	if len(got) == 0 {
		t.Error("a Document that records no examined input reuses only right results")
	}
}
