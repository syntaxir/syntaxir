package print_test

import (
	"slices"
	"strings"
	"sync/atomic"
	"testing"

	"syntaxir.dev/sxir/internal/backend/codegen/common"
	"syntaxir.dev/sxir/internal/driver"
	"syntaxir.dev/sxir/internal/pass"
	"syntaxir.dev/sxir/internal/testing/codegentest"
	"syntaxir.dev/sxir/internal/testing/tooltest"
)

// tsMode is a way to generate a TypeScript parser and to run it: with stream, the parser has a push stream,
// and the results are those of the stream.
type tsMode struct {
	name   string
	opts   common.GenOptions
	stream bool
}

// tsParseModes are the modes that parse whole inputs. The mode document also parses with a Document, before
// and after edits.
var tsParseModes = []tsMode{
	{name: "plain", opts: common.GenOptions{NoLimitControls: true}},
	{name: "types", opts: common.GenOptions{NoLimitControls: true, Types: true}},
	{name: "observability", opts: common.GenOptions{NoLimitControls: true, Observability: true}},
	{name: "limits", opts: common.GenOptions{}},
	{name: "document", opts: common.GenOptions{NoLimitControls: true, Document: true}},
}

// tsModes are the ways a TypeScript parser is generated, which take different routes: those that parse whole
// inputs and the stream, which has a grammar of its own (streamModeGrammar).
var tsModes = append(slices.Clone(tsParseModes), tsMode{name: "stream", stream: true})

// streamModeGrammar is the grammar of the mode stream: its elements hold captures, nodes of named node types
// that a rule converts, structs that an action builds, an action that fails, growths of left recursion, the
// applications of an Operators Rule, recovered errors and a run of a literal.
const streamModeGrammar = `type Word = node[string]
type Names = node[_]
type Let = { Name Word }
type Expr = node[_]
@start
rule main = stmt* #stream !.
rule stmt = (loop / let / calc / pick / list / sums) #recover(skip=(!";" .)* ";")
rule loop = "while" " " c:sum ";"
rule let = "let " n:word ";" {text($n) != "x"} => Let{Name: $n}
rule calc = "= " o:ops ";"
rule pick = "at " xs:[a-z]+ ";" => len($xs[1])
rule list Names = ws:("," word)+ ";"
rule sums = s:sum ";"
rule sum = l:sum "+" r:num / num
rule ops Expr = #operators {
    operand num
    level { infix left "*" }
    level { prefix "-" }
    level { postfix "!" }
}
rule num Expr = [0-9]+
rule word Word = [a-z]+ #atomic
`

var streamModeInputs = []string{"", "while 1+2;", "while 1+2;let a;= 1*-2!*3;,a,bc;", "let x;1+2+3;", "let a;?;7;", "at ab;1;", "at a;1;", "1+;,a;while 1;", "1", ",a,b,c;", strings.Repeat("while 1+2+3;let ab;= -4!;,c,de;", 40)}

// mismatches returns how the parsers of mode, generated with opts, the options of the mode and the settings
// to test, differ from the engine, with their code changed by mutate unless that is nil: in the mode with
// limit controls also in their units. A stream runs on streamModeGrammar, not on cases, with its units.
func (m tsMode) mismatches(t *testing.T, node string, cases []codegentest.Case, opts common.GenOptions, mutate func(string) string) []string {
	t.Helper()
	switch {
	case m.stream:
		return streamOracleMismatches(t, streamModeGrammar, streamModeInputs, streamOptions{gen: opts}, mutate)
	case opts.NoLimitControls:
		return codegentest.TSParsersMismatches(t, node, cases, opts, mutate)
	default:
		return codegentest.TSParsersUnitsMismatches(t, node, cases, opts, mutate)
	}
}

// tsExperiments turns on every experiment of the TypeScript printer: the settings that are off in
// every profile until their timed run decides them.
func tsExperiments() map[string]int {
	on := map[string]int{}
	for _, f := range pass.Flags() {
		if f.Experiment && f.Backends == pass.On(pass.BackendTypeScript) {
			on[f.Name] = 1
		}
	}
	return on
}

// TestOptimizationDisabledTSParity compares TypeScript parsers generated with an optimization off,
// or with the opt-in literal sharing or an experiment on (each alone and all together), with the engine of the default settings, in every mode of
// tsModes, and in the mode with limit controls also their units.
func TestOptimizationDisabledTSParity(t *testing.T) {
	t.Parallel()
	node := tooltest.RequireNode(t)
	var all []string
	for _, f := range pass.Flags() {
		if f.Kind != pass.KindStorage && !f.ChangesOutput {
			all = append(all, f.Name)
		}
	}
	sets := []struct {
		name  string
		noOpt []string
		set   map[string]int
	}{
		{"guards", []string{"guards"}, nil},
		{"scans", []string{"scans"}, nil},
		{"guarded-classes", []string{"guarded-classes"}, nil},
		{"inline-literals", []string{"inline-literals"}, nil},
		{"outline", []string{"outline"}, nil},
		{"plain-calls", []string{"plain-calls"}, nil},
		{"empty-scopes", []string{"empty-scopes"}, nil},
		{"direct-left-calls", []string{"direct-left-calls"}, nil},
		{"operator-terminals", []string{"operator-terminals"}, nil},
		{"concat-fusion", []string{"concat-fusion"}, nil},
		{"text-dispatch", []string{"text-dispatch"}, nil},
		{"method-sharing", []string{"method-sharing"}, nil},
		{"sparse-memo", []string{"sparse-memo"}, nil},
		{"ts-guarded-lengths", []string{"ts-guarded-lengths"}, nil},
		{"ts-lazy-fields", []string{"ts-lazy-fields"}, nil},
		{"ts-carry-fields", nil, map[string]int{"ts-carry-fields": 1}},
		{"ts-shared-empty-fields", []string{"ts-shared-empty-fields"}, nil},
		{"ts-frame-reuse", []string{"ts-frame-reuse"}, nil},
		{"ts-pop-shrinks", []string{"ts-pop-shrinks"}, nil},
		{"ts-deep-calls", []string{"ts-deep-calls"}, nil},
		{"ts-owned-conversion", []string{"ts-owned-conversion"}, nil},
		{"ts-packed-failures", []string{"ts-packed-failures"}, nil},
		{"ts-settled-limit", []string{"ts-settled-limit"}, nil},
		{"ts-growth-in-place", []string{"ts-growth-in-place"}, nil},
		{"all", all, nil},
		{"ts-literal-sharing", nil, map[string]int{"ts-literal-sharing": 1}},
		{"ts-experiments", nil, tsExperiments()},
	}
	// The grammars of design record 083 hold the shapes of its settings, which the parity cases lack.
	cases := append(codegentest.FlagParityCases(), codegentest.EqualUnitsCases()...)
	for _, mode := range tsModes {
		for _, s := range sets {
			t.Run(mode.name+"/"+s.name, func(t *testing.T) {
				t.Parallel()
				o := mode.opts
				o.NoOpt, o.Opt = s.noOpt, s.set
				// With limit controls, the units of each parse must be the engine's too: a setting
				// changes no units.
				for _, m := range mode.mismatches(t, node, cases, o, nil) {
					t.Error(m)
				}
			})
		}
	}
}

// TestProfilesTSParity compares TypeScript parsers generated with each profile other than speed with
// the engine, in every mode of tsModes. The profiles set no flag that acts on TypeScript output
// today, but a profile selects flag values for every target, so the parsers must agree with the
// engine whatever the values are.
func TestProfilesTSParity(t *testing.T) {
	t.Parallel()
	node := tooltest.RequireNode(t)
	for _, name := range driver.Profiles()[1:] {
		for _, mode := range tsModes {
			t.Run(name+"/"+mode.name, func(t *testing.T) {
				t.Parallel()
				o := mode.opts
				o.Optimize = name
				for _, m := range mode.mismatches(t, node, codegentest.FlagParityCases(), o, nil) {
					t.Error(m)
				}
			})
		}
	}
}

// TestOptimizationDisabledTSNegativeControl shows that the comparison of the test above, the one
// of TSParsersCorpus with the engine, notices a parser that is wrong: with the guards off and a
// literal of the grammar changed in the generated code, results differ from the engine's, and
// without the change they do not.
func TestOptimizationDisabledTSNegativeControl(t *testing.T) {
	t.Parallel()
	node := tooltest.RequireNode(t)
	for _, mode := range tsModes {
		t.Run(mode.name, func(t *testing.T) {
			t.Parallel()
			o := mode.opts
			o.NoOpt = []string{"guards"}
			cases := codegentest.FlagParityCases()
			if got := mode.mismatches(t, node, cases, o, nil); len(got) != 0 {
				t.Fatalf("the unchanged parsers differ from the engine's results:\n%s", got[0])
			}
			var changed atomic.Bool
			mutate := func(src string) string {
				out := strings.ReplaceAll(src, `"while"`, `"whilx"`)
				if out != src {
					changed.Store(true)
				}
				return out
			}
			got := mode.mismatches(t, node, cases, o, mutate)
			if !changed.Load() {
				t.Fatal(`the generated code has no literal "while" to change: the control proves nothing`)
			}
			if len(got) == 0 {
				t.Errorf("a parser with a changed literal gives the results of the engine")
			}
		})
	}
}

// TestDocumentModeDetectsMutants shows that the mode document compares the parses of Documents: with the library
// changed where only a Document runs it, the results differ from the engine's.
func TestDocumentModeDetectsMutants(t *testing.T) {
	t.Parallel()
	node := tooltest.RequireNode(t)
	mode := tsParseModes[slices.IndexFunc(tsParseModes, func(m tsMode) bool { return m.name == "document" })]
	var found atomic.Bool
	got := mode.mismatches(t, node, codegentest.FlagParityCases(), mode.opts, func(src string) string {
		out := strings.Replace(src, "      c.start += shift;\n", "", 1)
		if out != src {
			found.Store(true)
		}
		return out
	})
	if !found.Load() {
		t.Fatal("the library has no move of a node to change: the control proves nothing")
	}
	if len(got) == 0 {
		t.Error("a Document whose moved nodes keep their start gives the results of the engine")
	}
}
