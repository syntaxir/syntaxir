package print_test

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	"syntaxir.dev/sxir/internal/backend/codegen/common"
	"syntaxir.dev/sxir/internal/frontend/check"
	"syntaxir.dev/sxir/internal/runtime/engine"
	"syntaxir.dev/sxir/internal/testing/codegentest"
	"syntaxir.dev/sxir/pkg/runtime/input"
	"syntaxir.dev/sxir/pkg/runtime/value"
)

const (
	topCallStart = "@start\nrule main = (\"a\" main \"!\" #missing)? "
	topCallItem  = " #stream $$\nrule item = \"a\" \";\"? / (\"b\" \";\") #recover(skip=[^;]* \";\")\n"
)

// topCallFormGrammars are recursive start rules whose #stream repetition is a run site that the nested calls
// turn hot, where an element recovers; where one can insert a token, so that the repetition is no run site
// (spec/runtime/parsing.md#run-sites) and every call walks it alike; and where no parse recovers.
var topCallFormGrammars = []struct{ name, grammar string }{
	{"recover", topCallStart + "xs:item*" + topCallItem},
	{"no run site", topCallNoSiteGrammar},
	{"nothing recovers", topCallPlainGrammar},
}

// topCallFormInputs are the inputs of the comparison, of which the last is invalid in every grammar.
var topCallFormInputs = []string{"a", "aa", strings.Repeat("a", 200), "aaa;" + strings.Repeat("a", 200) + ";b;aa", strings.Repeat("a", 200) + "b" + strings.Repeat("a", 200)}

// topCallMode is the options of a parse of the comparison, for the generated parser and the engine.
type topCallMode struct {
	name, ts string
	opts     engine.ParseOptions
}

// topCallModes are the modes of the comparison, the last of which inserts tokens.
var topCallModes = []topCallMode{
	{"plain", "{}", engine.ParseOptions{}},
	{"recovery off", "{ withoutRecovery: true }", engine.ParseOptions{NoRecovery: true}},
	{"inserting", "{ missingTokens: 8 }", engine.ParseOptions{MissingTokens: 8}},
}

// topCallModesOf returns the modes of the comparison for the grammar: a generated parser rejects a limit of
// missing tokens for a grammar without #missing, which the engine takes.
func topCallModesOf(grammar string) []topCallMode {
	if strings.Contains(grammar, "#missing") {
		return topCallModes
	}
	return topCallModes[:len(topCallModes)-1]
}

// topCallForms are the forms of a parse of the comparison, with the engine's.
var topCallForms = []struct {
	name, ts string
	parse    func(*engine.Program, string, engine.ParseOptions) error
}{
	{"parse", "p.parseWithOptions(input, options).error", engineTopCallParse},
	{"parseRule", "p.parseRuleWithOptions(\"main\", input, options).error", engineTopCallParse},
	{"recognize", "p.recognizeWithOptions(input, options)", func(prog *engine.Program, in string, o engine.ParseOptions) error {
		o.Recognize = true
		return engineTopCallParse(prog, in, o)
	}},
	{"stream", "((s: any) => s.stream === null ? s.error : s.stream.feed(new TextEncoder().encode(input), true).error)(p.createStream(options))", func(prog *engine.Program, in string, o engine.ParseOptions) error {
		return prog.ParseStreamWith("main", strings.NewReader(in), func(value.Node) error { return nil }, o)
	}},
}

func engineTopCallParse(prog *engine.Program, in string, o engine.ParseOptions) error {
	_, err := prog.ParseWith("main", in, o)
	return err
}

// topCallOutcome is the end of a parse: its compute units and whether it returned an error.
type topCallOutcome struct {
	Units uint64
	Error bool
}

// tsTopCallForms returns the outcomes of the generated parser of the grammar, changed by mutate if not nil,
// in the order of topCallForms, topCallFormInputs and topCallModesOf.
func tsTopCallForms(t *testing.T, grammar string, mutate func(string) string) []topCallOutcome {
	t.Helper()
	var ways, modes []string
	for _, f := range topCallForms {
		ways = append(ways, "(input: string, options: any) => "+f.ts)
	}
	for _, m := range topCallModesOf(grammar) {
		modes = append(modes, m.ts)
	}
	inputs, _ := json.Marshal(topCallFormInputs)
	script := fmt.Sprintf(`
import * as P from "./parser.ts";

const p = P as any;
const out: { Units: number; Error: boolean }[] = [];
for (const way of [%s]) {
  for (const input of %s) {
    for (const options of [%s]) {
      const report = { units: 0 };
      const error = way(input, { ...options, expectations: true, computeReport: report });
      out.push({ Units: report.units, Error: error !== null });
    }
  }
}
console.log(JSON.stringify(out));
`, strings.Join(ways, ", "), inputs, strings.Join(modes, ", "))
	text := codegentest.RunTSGrammarScriptBundle(t, mustParse(grammar), script, common.GenOptions{Start: "main", Recognize: true, Expectations: true}, mutatedBundle(codegentest.GenerateTSStreamBundle, mutate))
	var out []topCallOutcome
	if err := json.Unmarshal([]byte(text), &out); err != nil {
		t.Fatalf("%v: %s", err, text)
	}
	if want := len(topCallForms) * len(topCallFormInputs) * len(topCallModesOf(grammar)); len(out) != want {
		t.Fatalf("%d outcomes, want %d", len(out), want)
	}
	return out
}

// TestGeneratedTSTopCallForms checks that a generated TypeScript parse counts the units of the engine's where
// the call of a recursive start rule could walk its #stream repetition as a run site, in every entry point,
// with recovery on and off, on valid and invalid inputs. The mutant walks the repetition as a run site in
// the passes that keep no checkpoint.
func TestGeneratedTSTopCallForms(t *testing.T) {
	t.Parallel()
	if testing.Short() {
		t.Skip("runs generated code")
	}
	mismatches := func(grammar string, mutate func(string) string) []string {
		prog := compileBare(t, grammar, check.Options{})
		got := tsTopCallForms(t, grammar, mutate)
		var out []string
		for _, f := range topCallForms {
			for i, in := range topCallFormInputs {
				for _, m := range topCallModesOf(grammar) {
					var want topCallOutcome
					o := m.opts
					o.Unit, o.Expectations, o.ComputeReport = input.CodePoints, true, &want.Units
					want.Error = f.parse(prog, in, o) != nil
					if got[0] != want {
						out = append(out, fmt.Sprintf("%s, input %d, %s: %+v, the engine's %+v", f.name, i, m.name, got[0], want))
					}
					got = got[1:]
				}
			}
		}
		return out
	}
	for _, g := range topCallFormGrammars {
		for _, m := range mismatches(g.grammar, nil) {
			t.Errorf("%s: %s", g.name, m)
		}
	}
	site := replaceOnce("    return this.call(top, 0);\n", "    return this.call(r, 0);\n")
	for _, g := range topCallFormGrammars {
		if caught := len(mismatches(g.grammar, site)) > 0; caught != (g.name != "no run site") {
			t.Errorf("%s: the mutant that walks the run site with recovery off is caught: %v", g.name, caught)
		}
	}
}

// documentTopCallGrammars are recursive start rules with a #stream repetition whose run a Document
// resumes, and those whose run it cannot resume, as the element reads a variable: there the call of the
// start rule walks the repetition outside its run site, which the nested calls turn hot. In the last one
// the element can insert a token, so the repetition is no run site either.
var documentTopCallGrammars = []struct{ name, grammar string }{
	{"resumable", topCallStart + "xs:item*" + topCallItem},
	{"predicate in the element", "var k int = 0\n" + topCallStart + "xs:(item {k == 0})*" + topCallItem},
	{"variable read by the element", "var k int = 0\n" + topCallStart + "xs:zero*" + topCallItem + "rule zero = item {k == 0}\n"},
	{"no run site", "var k int = 0\n" + topCallStart + "xs:(item {k == 0})* #stream $$\nrule item = \"a\" \";\"? / \"b\" \";\" #missing\n"},
}

// documentTopCallTexts are valid texts, each of which an edit appends an element to.
var documentTopCallTexts = topCallFormInputs[:4]

// tsDocumentTopCallScript prints, for each text of TEXTS, with recovery on and off, the parse of a Document
// of the text and that after an edit: its compute units and its difference from a parse from scratch.
const tsDocumentTopCallScript = `
import { createDocument, parseWithOptions, marshal } from "./parser.ts";

const texts: string[] = TEXTS;
const show = (r: any) => (r.node === null ? "null" : marshal(r.node)) + " " + (r.error === null ? "" : r.error.message);
const out: { Units: number; Diff: string }[] = [];
for (const text of texts) {
  for (const options of [{}, { withoutRecovery: true }]) {
    const { document: d, error } = createDocument(text, options);
    if (d === null) throw error;
    const check = (now: string) => {
      const report = { units: 0 };
      const got = show(d.parse({ computeReport: report }));
      const want = show(parseWithOptions(now, options));
      out.push({ Units: report.units, Diff: got === want ? "" : "document " + got + "; from scratch " + want });
    };
    check(text);
    d.edit(text.length, text.length, "a;");
    check(text + "a;");
  }
}
console.log(JSON.stringify(out));
`

// TestGeneratedTSDocumentTopCallUnits checks that a generated TypeScript Document of a valid text counts the
// units of the engine's Document, with recovery on and off, in its first parse and after an edit, where the
// nested calls of a recursive start rule turn the run site of its #stream repetition hot: a parse of a valid
// text is the strict pass alone, so recovery changes no unit of it. The mutant runs the rule's own body in a
// pass that keeps no checkpoint.
func TestGeneratedTSDocumentTopCallUnits(t *testing.T) {
	t.Parallel()
	if testing.Short() {
		t.Skip("runs generated code")
	}
	texts, _ := json.Marshal(documentTopCallTexts)
	script := strings.Replace(tsDocumentTopCallScript, "TEXTS", string(texts), 1)
	mismatches := func(mutate func(string) string) []string {
		var out []string
		for _, c := range documentTopCallGrammars {
			text := codegentest.RunTSGrammarScriptBundle(t, mustParse(c.grammar), script, common.GenOptions{Start: "main", Document: true}, mutatedBundle(codegentest.GenerateTSBundle, mutate))
			var got []struct {
				Units uint64
				Diff  string
			}
			if err := json.Unmarshal([]byte(text), &got); err != nil {
				t.Fatalf("%v: %s", err, text)
			}
			if want := 4 * len(documentTopCallTexts); len(got) != want {
				t.Fatalf("%s: %d parses, want %d", c.name, len(got), want)
			}
			for i, p := range got {
				in := documentTopCallTexts[i/4]
				want := engineDocumentTopCallUnits(t, c.grammar, in)
				at := fmt.Sprintf("%s, %d bytes, recovery %v, parse %d", c.name, len(in), i/2%2 == 0, i%2+1)
				if p.Diff != "" {
					out = append(out, at+": "+p.Diff)
				}
				if p.Units != want[i%2] {
					out = append(out, fmt.Sprintf("%s: %d units, want %d", at, p.Units, want[i%2]))
				}
			}
		}
		return out
	}
	for _, m := range mismatches(nil) {
		t.Error(m)
	}
	if len(mismatches(replaceOnce("    return this.call(top, 0);\n", "    return this.call(r, 0);\n"))) == 0 {
		t.Error("the mutant that runs the rule's own body with recovery off is not caught")
	}
}

// engineDocumentTopCallUnits returns the units of the engine's Document of text with recovery on, in its
// first parse and after the edit of tsDocumentTopCallScript.
func engineDocumentTopCallUnits(t *testing.T, grammar, text string) []uint64 {
	t.Helper()
	var units uint64
	d, err := compileBare(t, grammar, check.Options{}).NewDocumentWith("main", text, engine.ParseOptions{Unit: input.CodePoints, ComputeReport: &units})
	if err != nil {
		t.Fatal(err)
	}
	var out []uint64
	for range 2 {
		if _, err := d.Parse(); err != nil {
			t.Fatalf("%q: %v", codegentest.Clip(d.Text(), 0), err)
		}
		out = append(out, units)
		if err := d.Edit(len(text), len(text), "a;"); err != nil {
			t.Fatal(err)
		}
	}
	return out
}
