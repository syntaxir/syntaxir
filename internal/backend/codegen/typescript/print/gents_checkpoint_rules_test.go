package print_test

import (
	"encoding/json"
	"fmt"
	"regexp"
	"strings"
	"testing"

	"syntaxir.dev/sxir/internal/backend/codegen/common"
	"syntaxir.dev/sxir/internal/frontend/check"
	"syntaxir.dev/sxir/internal/testing/codegentest"
	"syntaxir.dev/sxir/pkg/grammar/ast"
)

// checkpointItem is the element of the grammars of the checkpoint comparisons, as in checkpointGrammar:
// it recovers by insertion and by #recover.
const checkpointItem = `rule item = ("a" ";" #missing / "a" "x" / "b" ";" #missing / ("c" ";") #recover(skip=[^;]* ";")) #atomic
`

// checkpointRulesGrammar has, besides its default start rule, start rules with a #stream repetition whose
// parses may recover: parseRule of each keeps the checkpoints of its own repetition and resumes from the
// last one, as the engine's parse of the rule does.
const checkpointRulesGrammar = `@start(default)
rule main = "M" item $$
@start
rule other = item* #stream $$
@start
rule framed = "<" item* #stream ">" $$
` + checkpointItem

// checkpointRuleCases are the start rules and inputs of the comparison of checkpointRulesGrammar.
var checkpointRuleCases = [][2]string{
	{"main", "Mb"}, {"main", "Max"},
	{"other", "axb"}, {"other", "axq"}, {"other", "axcz;"}, {"other", "cz;b"}, {"other", "axax"},
	{"framed", "<axb>"}, {"framed", "<axcz;>"}, {"framed", "<axq>"}, {"framed", "<ax>"},
}

// tsRuleBatchScript prints, for each start rule and input of CASES, the batch parse of the rule
// (parseRuleWithOptions) as the JSON of its node, its errors and its compute units, inserting up to 8
// missing tokens.
const tsRuleBatchScript = `
import { parseRuleWithOptions, marshal, SyntaxError, SyntaxErrors } from "./parser.ts";

const cases: [string, string][] = JSON.parse(CASES);
function errorsOf(err: Error | null): string[] {
  const list = err instanceof SyntaxErrors ? err.errors : err instanceof SyntaxError ? [err] : [];
  const out = list.map((e) => JSON.stringify({ pos: e.pos, line: e.line, col: e.col, expected: e.expected, messages: e.messages }));
  if (err !== null && list.length === 0) out.push("error: " + err.message);
  return out;
}
const lines: string[] = [];
for (const [rule, input] of cases) {
  const report = { units: 0, strictUnits: 0, recoveryUnits: 0 };
  const r = parseRuleWithOptions(rule, input, { missingTokens: 8, expectations: true, computeReport: report });
  lines.push(JSON.stringify({ node: r.node === null ? "null" : marshal(r.node), errors: errorsOf(r.error), units: report.units }));
}
console.log(lines.join("\n"));
`

// tsRuleBatchMismatches generates the TypeScript parser of src with the start rule start, with a stream
// if stream, changes its bundle with mutate if not nil, and describes each batch parse of a case of
// cases (rule, input) whose node, errors or compute units differ from the engine's parse of the rule.
func tsRuleBatchMismatches(t *testing.T, src, start string, cases [][2]string, stream bool, mutate func(string) string) []string {
	t.Helper()
	g, err := parseTest(src)
	if err != nil {
		t.Fatal(err)
	}
	prog := compileBare(t, src, check.Options{})
	data, _ := json.Marshal(cases)
	quoted, _ := json.Marshal(string(data))
	script := strings.Replace(tsRuleBatchScript, "CASES", string(quoted), 1)
	generate := codegentest.GenerateTSBundle
	if stream {
		generate = codegentest.GenerateTSStreamBundle
	}
	out := codegentest.RunTSGrammarScriptBundle(t, g, script, common.GenOptions{Start: start, Expectations: true}, func(g *ast.Grammar, opts common.GenOptions) ([]byte, error) {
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
	if len(lines) != len(cases) {
		t.Fatalf("%d lines of results for %d cases:\n%s", len(lines), len(cases), out)
	}
	var mismatches []string
	for i, c := range cases {
		var r tsCheckpointResult
		if err := json.Unmarshal([]byte(lines[i]), &r); err != nil {
			t.Fatalf("%v: %s", err, lines[i])
		}
		node, errs, units := engineRuleBatch(t, prog, c[0], c[1])
		for _, d := range []struct {
			what      string
			got, want any
		}{{"node", r.Node, node}, {"errors", r.Errors, errs}, {"compute units", r.Units, units}} {
			if g, w := fmt.Sprint(d.got), fmt.Sprint(d.want); g != w {
				mismatches = append(mismatches, fmt.Sprintf("stream %v, rule %s, %q: %s\n generated %s\n engine    %s", stream, c[0], c[1], d.what, g, w))
			}
		}
	}
	return mismatches
}

// setTopLine matches the link of the stream body of a rule in a generated parser (setTop of the library).
var setTopLine = regexp.MustCompile(`(?m)^setTop\([^\n]*\);\n`)

// TestGeneratedTSCheckpointStartRules checks that parseRule of every start rule of a generated TypeScript
// parser whose parse may recover resumes its recovery pass from the last commit point of its #stream
// repetition, as the engine's parse of the rule does, with the same node, errors and compute units, for a
// parser with a stream of its default start rule and for one without a stream, whatever the default start
// rule is. The mutant whose tables link no stream body, so that every recovery pass restarts, is caught.
func TestGeneratedTSCheckpointStartRules(t *testing.T) {
	t.Parallel()
	if testing.Short() {
		t.Skip("runs generated code")
	}
	for _, start := range []string{"main", "other"} {
		for _, stream := range []bool{false, true} {
			if stream && start == "main" {
				continue // a stream needs a #stream start rule
			}
			for _, m := range tsRuleBatchMismatches(t, checkpointRulesGrammar, start, checkpointRuleCases, stream, nil) {
				t.Errorf("start %s: %s", start, m)
			}
		}
	}
	noBodies := func(src string) string { return setTopLine.ReplaceAllString(src, "") }
	if len(tsRuleBatchMismatches(t, checkpointRulesGrammar, "main", checkpointRuleCases, false, noBodies)) == 0 {
		t.Error("a parser that links no stream body: every parse of a start rule matched the engine")
	}
}

// checkpointShapes are grammars whose start rule has a #stream repetition in the shapes that a resume
// must keep, with inputs that resume at their commit points:
//   - empty: the last element before the commit point matched the empty string, which ends the
//     repetition, so that the recovery pass goes on after it, not with another element;
//   - nested: the start rule calls itself inside an element, and only the top call keeps and resumes
//     the checkpoint;
//   - vars: the elements bind a variable that the rest of the start rule reads, so that the recovery
//     pass resumes with the variables of the commit point;
//   - bounded: the repetition has a maximum, which the elements before the commit point count toward.
var checkpointShapes = []struct {
	name, src string
	inputs    []string
}{
	{"empty", `@start
rule main = (item / "")* #stream $$
` + checkpointItem, []string{"axb", "axq", "axcz;b", "b"}},
	{"nested", `@start
rule main = (item / "[" main)* #stream $$
` + checkpointItem, []string{"ax[axb", "ax[axq", "axax[b", "[axb"}},
	{"vars", `var k int
@start
rule main = ({k := k + 1} item)* #stream {k >= 2} $$
` + checkpointItem, []string{"axb", "axaxb", "axq", "b"}},
	{"bounded", `@start
rule main = item #repeat(,2) #stream $$
` + checkpointItem, []string{"axb", "axaxb", "axcz;", "axax"}},
}

// checkpointShapeMismatches compares, for each grammar of checkpointShapes, the batch parses of the
// generated TypeScript parser with a stream and, unless streamOnly, without one, changed by mutate if
// not nil, with the engine's, and the stream with the engine's stream (streamOracleMismatches), and
// returns what differs. A mutant of the stream's own code sets streamOnly, since a parser without a
// stream does not have that code.
func checkpointShapeMismatches(t *testing.T, mutate func(string) string, streamOnly bool) []string {
	t.Helper()
	var all []string
	for _, s := range checkpointShapes {
		cases := make([][2]string, len(s.inputs))
		for i, in := range s.inputs {
			cases[i] = [2]string{"main", in}
		}
		for _, stream := range []bool{false, true} {
			if streamOnly && !stream {
				continue
			}
			for _, m := range tsRuleBatchMismatches(t, s.src, "main", cases, stream, mutate) {
				all = append(all, s.name+": "+m)
			}
		}
		for _, m := range streamOracleMismatches(t, s.src, s.inputs, streamOptions{Callback: true, Missing: 8}, mutate) {
			all = append(all, s.name+" stream: "+m)
		}
	}
	return all
}

// TestGeneratedTSCheckpointShapes checks the resume of a generated TypeScript parser against the
// engine on the shapes of checkpointShapes, in batch parses and in streams, and that each rule of the
// resume that the shapes pin catches its mutant: the empty last element, the depth of the top call,
// the variables of the commit point, the unit that a failed recovery pass of a stream does not count,
// and the strict pass's error as the first diagnostic of a stream.
func TestGeneratedTSCheckpointShapes(t *testing.T) {
	t.Parallel()
	if testing.Short() {
		t.Skip("runs generated code")
	}
	for _, m := range checkpointShapeMismatches(t, nil, false) {
		t.Error(m)
	}
	replace := func(from, to string) func(string) string {
		return func(src string) string {
			if !strings.Contains(src, from) {
				t.Fatalf("the library does not have %q", from)
			}
			return strings.Replace(src, from, to, 1)
		}
	}
	mutants := []struct {
		name       string
		mutate     func(string) string
		streamOnly bool
	}{
		{"no empty element", replace("    ck.empty = empty;\n", "    ck.empty = false;\n"), false},
		{"any depth", replace("    return this.ckStart === id && (!rec || this.depth === 1);\n", "    return this.ckStart === id;\n"), false},
		{"no variables", replace("    this.env = ck.env;\n", ""), false},
		{"stream recovery error unit", replace("    p.endUnits(!ok && p.strictError === null);\n", "    p.endUnits(!ok);\n"), true},
		{"no strict diagnostic", replace("      const err = this.reportError(this.strictError);\n      if (err !== null) return err;\n", ""), true},
	}
	for _, m := range mutants {
		if len(checkpointShapeMismatches(t, m.mutate, m.streamOnly)) == 0 {
			t.Errorf("mutant %q: every parse matched the engine", m.name)
		}
	}
}
