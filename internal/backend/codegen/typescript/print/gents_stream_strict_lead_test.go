package print_test

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	"syntaxir.dev/sxir/internal/backend/codegen/common"
	"syntaxir.dev/sxir/internal/testing/codegentest"
	"syntaxir.dev/sxir/pkg/grammar/ast"
)

// strictLeadGrammar has a memoized stream start rule, which stmt calls, so the top call of its
// recovery pass marks the record of recovered errors and lists the errors since the mark when it
// returns, after commits that forgot the record under a diagnostic limit.
const strictLeadGrammar = `@start
rule main = stmt* #stream fin
rule stmt = "(" main ")" / ([a-z]+ "=" [0-9]+ ";") #recover(skip=[^;!()]* ";")
rule fin = "!" #recover(skip=[^!()]* "!") / ""
`

// strictLeadInputs fail the strict pass and recover in the elements, inside nested calls of the
// start rule, and after the last element.
var strictLeadInputs = []string{"a;(b;(c=1;d;)e;)f;", "(a=1;b;)", "x;(y;!z!)!", "a;b=1;c;", "a=1;b;c=2;d;!e!"}

// tsStrictLeadScript feeds each input of INPUTS with each diagnostic limit and records each mark of
// the record of recovered errors that is past its end when a call lists the errors since it
// (StreamParser.recSince), with the diagnostics and the recovered errors of the result.
const tsStrictLeadScript = `
import { createStream, StreamParser, SyntaxError, SyntaxErrors } from "./parser.ts";

const inputs: string[] = JSON.parse(INPUTS);
const bad: string[] = [];
const recSince = StreamParser.prototype.recSince;
let current = "";
StreamParser.prototype.recSince = function (this: StreamParser, rec: number) {
  if (rec > this.recovered.length) bad.push(current + ": mark " + rec + " past a record of " + this.recovered.length);
  return recSince.call(this, rec);
};
const show = (e: { pos: number; expected: readonly string[] }) => e.pos + ":" + e.expected.join("|");
for (const limit of [0, 1, 2, 100]) {
  for (const s of inputs) {
    current = JSON.stringify(s) + " limit " + limit;
    const diagnostics: string[] = [];
    const { stream, error } = createStream({ expectations: true, diagnosticLimit: limit, diagnostic: (e) => { diagnostics.push(show(e)); return null; } });
    if (stream === null) throw error;
    const r = stream.feed(new TextEncoder().encode(s), true);
    const errors = r.error instanceof SyntaxErrors ? r.error.errors.map(show) : r.error instanceof SyntaxError ? [show(r.error)] : [String(r.error)];
    console.log(JSON.stringify({ name: current, diagnostics, errors }));
  }
}
console.log(JSON.stringify({ bad }));
`

// strictLeadRun runs tsStrictLeadScript on the stream parser of strictLeadGrammar, changed by mutate
// if not nil, and returns the marks past the end of the record and, per run, the diagnostics and the
// errors of the result.
func strictLeadRun(t *testing.T, mutate func(string) string) (bad []string, runs []string) {
	t.Helper()
	g, err := parseTest(strictLeadGrammar)
	if err != nil {
		t.Fatal(err)
	}
	data, _ := json.Marshal(strictLeadInputs)
	quoted, _ := json.Marshal(string(data))
	script := strings.Replace(tsStrictLeadScript, "INPUTS", string(quoted), 1)
	out := codegentest.RunTSGrammarScriptBundle(t, g, script, common.GenOptions{Start: "main", Expectations: true}, func(g *ast.Grammar, opts common.GenOptions) ([]byte, error) {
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
	lines := strings.Split(strings.TrimSuffix(out, "\n"), "\n")
	var last struct{ Bad []string }
	if err := json.Unmarshal([]byte(lines[len(lines)-1]), &last); err != nil {
		t.Fatalf("%v: %s", err, out)
	}
	return last.Bad, lines[:len(lines)-1]
}

// TestGeneratedTSStreamStrictLead checks that the strict pass's error leads the diagnostics and the
// recovered errors of a stream's recovery pass without being an entry of the record of recovered
// errors: the top call of a memoized start rule marks the record, a commit under a diagnostic limit
// forgets it, and the mark must not then lie past its end. The mutant that puts the strict error in
// the record before the top call, as the recovery pass once did, leaves such a mark.
func TestGeneratedTSStreamStrictLead(t *testing.T) {
	t.Parallel()
	if testing.Short() {
		t.Skip("runs generated code")
	}
	bad, runs := strictLeadRun(t, nil)
	for _, b := range bad {
		t.Error(b)
	}
	if len(runs) != 4*len(strictLeadInputs) {
		t.Fatalf("%d runs, want %d", len(runs), 4*len(strictLeadInputs))
	}
	// Each run of limit 0 keeps every recovered error, led by the strict pass's error, or fails with it; each run, under
	// any limit, reports that error first, and a run that keeps every error reports what it returns.
	lead := map[string]string{}
	for i, line := range runs {
		var r struct {
			Name        string
			Diagnostics []string
			Errors      []string
		}
		if err := json.Unmarshal([]byte(line), &r); err != nil {
			t.Fatalf("%v: %s", err, line)
		}
		in := strictLeadInputs[i%len(strictLeadInputs)]
		if i < len(strictLeadInputs) {
			lead[in] = r.Errors[0]
		}
		if len(r.Diagnostics) == 0 || r.Diagnostics[0] != lead[in] {
			t.Errorf("%s: diagnostics %v do not begin with the strict error %s", r.Name, r.Diagnostics, lead[in])
		}
		if (strings.HasSuffix(r.Name, " limit 0") || strings.HasSuffix(r.Name, " limit 100")) && fmt.Sprint(r.Diagnostics) != fmt.Sprint(r.Errors) {
			t.Errorf("%s: diagnostics %v, errors %v", r.Name, r.Diagnostics, r.Errors)
		}
	}
	seed := "    q.strictError = strictError;\n"
	mutant := func(src string) string {
		if strings.Count(src, seed) != 1 {
			t.Fatalf("the library has %d of %q, want 1", strings.Count(src, seed), seed)
		}
		return strings.Replace(src, seed, seed+"    q.recovered.push(strictError);\n    q.strictReported = true;\n", 1)
	}
	if bad, _ := strictLeadRun(t, mutant); len(bad) == 0 {
		t.Error("the mutant that seeds the record with the strict error leaves no mark past the record")
	}
}
