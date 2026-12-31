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

// topCallGrammar has a recursive start rule: calls of it from its prefix walk the #stream repetition
// over the same input before the top call does, which turns the run site of the repetition hot.
// topCallNoSiteGrammar has an item that can insert, so that its repetition is no run site, and
// topCallPlainGrammar rules whose parses never recover.
const (
	topCallGrammar = `@start
rule main = ("a" main "!" #missing)? xs:item* #stream $$
rule item = "a" ";"? / ("b" ";") #recover(skip=[^;]* ";")
`
	topCallNoSiteGrammar = `@start
rule main = ("a" main "!")? xs:item* #stream $$
rule item = "a" ";"? / "b" ";" #missing
`
	topCallPlainGrammar = `@start
rule main = ("a" main "!")? xs:item* #stream $$
rule item = "a" ";"? / "b" ";"
`
	// topCallVariableGrammar is topCallGrammar with a repetition whose element reads a variable, which a
	// Document cannot resume.
	topCallVariableGrammar = `var k int = 0
@start
rule main = ("a" main "!" #missing)? xs:zero* #stream $$
rule zero = item {k == 0}
rule item = "a" ";"? / ("b" ";") #recover(skip=[^;]* ";")
`
)

// topCallInputs are the inputs of the comparisons, which every grammar accepts without recovery. Those
// at 3 and 4 measure the growth of the units (topCallProblems).
var topCallInputs = []string{"a", "aa", strings.Repeat("a", 8), strings.Repeat("a", 200), strings.Repeat("a", 400), strings.Repeat("a", 200) + ";aaa;b;aa"}

// tsTopCallScript prints, for the batch parse, the recognition, the stream or the Document, and each
// input, the compute units of the parse with each of OPTIONS.
const tsTopCallScript = `
import * as P from "./parser.ts";

const p = P as any;
const inputs: string[] = INPUTS;
const ways: Record<string, (input: string, options: any) => Error | null> = {
  batch: (input, options) => p.parseWithOptions(input, options).error,
  recognition: (input, options) => p.recognizeWithOptions(input, options),
};
if (p.createStream !== undefined) {
  ways["stream"] = (input, options) => {
    const { stream: s, error } = p.createStream(options);
    if (s === null) throw error;
    return s.feed(new TextEncoder().encode(input), true).error;
  };
}
if (p.createDocument !== undefined) {
  ways["document"] = (input, { computeReport, ...options }) => {
    const { document: d, error } = p.createDocument(input, options);
    if (d === null) throw error;
    return d.parse({ computeReport }).error;
  };
}
for (const way of Object.keys(ways)) {
  for (const input of inputs) {
    const units = OPTIONS.map((options: any) => {
      const report = { units: 0 };
      const error = ways[way]!(input, { ...options, computeReport: report });
      if (error !== null) throw error;
      return report.units;
    });
    console.log(way, input.length, units.join(" "));
  }
}
`

// tsTopCallUnits runs tsTopCallScript with the options on the parser of src that generate makes, changed by
// mutate if not nil, and returns the units by the form of the parse, in the order of the inputs and then
// of the options.
func tsTopCallUnits(t *testing.T, src, options string, generate func(*ast.Grammar, common.GenOptions) ([]byte, error), document bool, mutate func(string) string) map[string][][]uint64 {
	t.Helper()
	inputs, err := json.Marshal(topCallInputs)
	if err != nil {
		t.Fatal(err)
	}
	script := strings.Replace(tsTopCallScript, "OPTIONS", options, 1)
	script = strings.Replace(script, "INPUTS", string(inputs), 1)
	out := codegentest.RunTSGrammarScriptBundle(t, mustParse(src), script, common.GenOptions{Start: "main", Recognize: true, Document: document}, func(g *ast.Grammar, opts common.GenOptions) ([]byte, error) {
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
	units := map[string][][]uint64{}
	for _, line := range strings.Split(strings.TrimSpace(out), "\n") {
		f := strings.Fields(line)
		row := make([]uint64, len(f)-2)
		for i := range row {
			if _, err := fmt.Sscan(f[i+2], &row[i]); err != nil {
				t.Fatalf("%q: %v", line, err)
			}
		}
		units[f[0]] = append(units[f[0]], row)
	}
	return units
}

// engineTopCallUnits returns the units of the engine's batch parse, recognition, stream parse and Document
// parse of src, in the order of tsTopCallUnits, with each of opts.
func engineTopCallUnits(t *testing.T, src string, opts []engine.ParseOptions) map[string][][]uint64 {
	t.Helper()
	prog := compileBare(t, src, check.Options{})
	ways := map[string]func(string, engine.ParseOptions) error{
		"batch": func(in string, o engine.ParseOptions) error {
			_, err := prog.ParseWith("main", in, o)
			return err
		},
		"recognition": func(in string, o engine.ParseOptions) error {
			o.Recognize = true
			_, err := prog.ParseWith("main", in, o)
			return err
		},
		"stream": func(in string, o engine.ParseOptions) error {
			return prog.ParseStreamWith("main", strings.NewReader(in), func(value.Node) error { return nil }, o)
		},
		"document": func(in string, o engine.ParseOptions) error {
			d, err := prog.NewDocumentWith("main", in, o)
			if err != nil {
				return err
			}
			_, err = d.Parse()
			return err
		},
	}
	units := map[string][][]uint64{}
	for way, parse := range ways {
		for _, in := range topCallInputs {
			row := make([]uint64, len(opts))
			for i, o := range opts {
				o.Unit, o.ComputeReport = input.CodePoints, &row[i]
				if err := parse(in, o); err != nil {
					t.Fatalf("engine, %s of %q: %v", way, codegentest.Clip(in, 0), err)
				}
			}
			units[way] = append(units[way], row)
		}
	}
	return units
}

// topCallProblems describes, by the form of the parse, the inputs whose units differ between the options,
// and a recognition whose units grow faster than the input from 200 to 400 characters. The forms that build
// lists count the copies of their suffixes too, which a parse does not bound.
func topCallProblems(units map[string][][]uint64) map[string][]string {
	problems := map[string][]string{}
	for way, rows := range units {
		for i, row := range rows {
			if len(slices.Compact(slices.Clone(row))) != 1 {
				problems[way] = append(problems[way], fmt.Sprintf("%s, input %d: units %v", way, i, row))
			}
		}
		if u, v := rows[3][0], rows[4][0]; way == "recognition" && v > 3*u {
			problems[way] = append(problems[way], fmt.Sprintf("%s: %d units for 200 characters, %d for 400: the nested walks keep no records", way, u, v))
		}
	}
	return problems
}

// TestGeneratedTSStreamTopCallUnits checks that the top call of a recursive start rule walks its #stream
// repetition outside the run site in every form of a parse of a generated TypeScript parser, with
// recovery enabled or not and with a grammar that cannot recover, so that a valid input counts the same
// units in each (spec/runtime/parsing.md#run-sites), and that every other call walks it as the run site,
// so that the units grow in proportion to the input. The units of every form equal the engine's with
// every option. The mutants whose strict-only top call walks the
// site and whose nested calls of a stream do not are caught.
func TestGeneratedTSStreamTopCallUnits(t *testing.T) {
	t.Parallel()
	if testing.Short() {
		t.Skip("runs generated code")
	}
	const options = "[{ withoutRecovery: true }, {}, { missingTokens: 8 }]"
	stream := tsTopCallUnits(t, topCallGrammar, options, codegentest.GenerateTSStreamBundle, false, nil)
	document := tsTopCallUnits(t, topCallGrammar, options, codegentest.GenerateTSBundle, true, nil)
	if len(stream) != 3 || len(document) != 3 {
		t.Fatalf("the parsers have %d and %d forms of a parse, want 3", len(stream), len(document))
	}
	for _, units := range []map[string][][]uint64{stream, document} {
		for _, ps := range topCallProblems(units) {
			for _, p := range ps {
				t.Error(p)
			}
		}
	}
	want := engineTopCallUnits(t, topCallGrammar, []engine.ParseOptions{{NoRecovery: true}, {}, {MissingTokens: 8}})
	for name, units := range map[string]map[string][][]uint64{"a stream": stream, "Documents": document} {
		for way, got := range units {
			if fmt.Sprint(got) != fmt.Sprint(want[way]) {
				t.Errorf("%s of the parser with %s: units %v, the engine's %v", way, name, got, want[way])
			}
		}
	}
	// The grammar without #missing has no "b" without ";", which the last input has none of.
	for i, units := range []map[string][][]uint64{
		tsTopCallUnits(t, topCallPlainGrammar, "[{}]", codegentest.GenerateTSStreamBundle, false, nil),
		tsTopCallUnits(t, topCallPlainGrammar, "[{}]", codegentest.GenerateTSBundle, true, nil),
	} {
		recovering := []map[string][][]uint64{stream, document}[i]
		for way, rows := range units {
			for k, row := range rows {
				if row[0] != recovering[way][k][0] {
					t.Errorf("%s, input %d: %d units, %d with a grammar that recovers", way, k, row[0], recovering[way][k][0])
				}
			}
		}
	}
	// Without a checkpoint the top call runs the rule's own body, as a strict-only parse once did.
	ownBody := replaceOnce("    return this.call(top, 0);\n", "    return this.call(r, 0);\n")
	if m := topCallProblems(tsTopCallUnits(t, topCallGrammar, options, codegentest.GenerateTSStreamBundle, false, ownBody)); len(m["batch"]) == 0 || len(m["recognition"]) == 0 {
		t.Errorf("the strict-only top call walks the run site: mutant not caught: %v", m)
	}
	// The nested calls of a stream run the stream body.
	nested := replaceOnce("return r === this.topRule ? r.streamGen :", "return r.streamGen !== null ? r.streamGen :")
	if m := tsTopCallUnits(t, topCallGrammar, options, codegentest.GenerateTSStreamBundle, false, nested); fmt.Sprint(m["stream"]) == fmt.Sprint(want["stream"]) {
		t.Errorf("the nested calls of a stream walk outside the run site: mutant not caught: %v", m["stream"])
	}
}

// TestGeneratedTSDocumentTopCallVariable checks that the start call of a Document walks a #stream
// repetition that the Document cannot resume outside its run site, with recovery enabled or not: the
// units of every form of a parse are the engine's with every option.
func TestGeneratedTSDocumentTopCallVariable(t *testing.T) {
	t.Parallel()
	if testing.Short() {
		t.Skip("runs generated code")
	}
	got := tsTopCallUnits(t, topCallVariableGrammar, "[{ withoutRecovery: true }, {}, { missingTokens: 8 }]", codegentest.GenerateTSBundle, true, nil)
	if len(got["document"]) != len(topCallInputs) {
		t.Fatalf("%d Documents, want %d", len(got["document"]), len(topCallInputs))
	}
	want := engineTopCallUnits(t, topCallVariableGrammar, []engine.ParseOptions{{NoRecovery: true}, {}, {MissingTokens: 8}})
	for way, units := range got {
		if fmt.Sprint(units) != fmt.Sprint(want[way]) {
			t.Errorf("%s: units %v, the engine's %v", way, units, want[way])
		}
	}
}
