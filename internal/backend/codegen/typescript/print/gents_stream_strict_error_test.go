package print_test

import (
	"encoding/json"
	"errors"
	"fmt"
	"reflect"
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

// strictLimitGrammar has a #stream repetition whose elements recover. The strict pass fails at a bad
// element: before its word, where it also expects the end of the input, so that no recovered error equals
// its error, or after it, where the first recovered error does and is left out.
const strictLimitGrammar = `@start
rule main = xs:item* #stream $$
rule item = ([a-z] ";") #recover(skip=[^;]* ";")
`

// strictLimitInputs are the inputs of the comparison, with the number of diagnostics of each: bad
// elements that begin with no word and with one, good elements between them, one bad element, none, and
// an error after bad elements that nothing recovers, for which the parse returns the strict pass's error
// alone.
var strictLimitInputs = []struct {
	in          string
	diagnostics int
}{
	{"a;1;2;b;3;4;c;", 5}, {"a;b1;2;c;3;4;", 4}, {"a;1;b;", 2}, {"a1;", 1}, {"a;b;", 0}, {"a;1;2;3", 1},
}

// strictLimitMax is the largest diagnostic limit of the comparison, above the number of diagnostics of
// every input.
const strictLimitMax = 7

// strictLimitResult is the outcome of a stream under a diagnostic limit: its errors, whether they are a
// list (SyntaxErrors) and a truncated one with its counts, and the errors that the callback received.
type strictLimitResult struct {
	Errors         []string
	List           bool
	Truncated      bool
	Total, Dropped uint64
	Calls          []string
}

// tsStrictLimitScript prints, for createStream and createStreamValue, each input of INPUTS and each limit
// up to MAX, the strictLimitResult of the stream, which reads the input in one chunk.
const tsStrictLimitScript = `
import { createStream, createStreamValue, SyntaxError, SyntaxErrors, TruncatedSyntaxErrors } from "./parser.ts";

const inputs: string[] = INPUTS;
for (const create of [createStream, createStreamValue] as any[]) {
  for (const input of inputs) {
    for (let limit = 0; limit <= MAX; limit++) {
      const calls: string[] = [];
      const { stream, error } = create({ expectations: true, diagnosticLimit: limit, diagnostic: (e: SyntaxError) => { calls.push(e.message); return null; } });
      if (stream === null) throw error;
      const e = stream.feed(new TextEncoder().encode(input), true).error;
      const list = e instanceof SyntaxErrors;
      const truncated = e instanceof TruncatedSyntaxErrors;
      if (truncated && e.countsSaturated) throw new Error("saturated counts");
      console.log(JSON.stringify({
        Errors: list ? e.errors.map((x) => x.message) : e === null ? [] : [e.message],
        List: list, Truncated: truncated, Total: truncated ? e.total : 0, Dropped: truncated ? e.dropped : 0, Calls: calls,
      }));
    }
  }
}
`

// tsStrictLimitResults returns the results of the generated createStream and createStreamValue, changed by
// mutate if not nil, by form, by input and by limit.
func tsStrictLimitResults(t *testing.T, mutate func(string) string) [2][][]strictLimitResult {
	t.Helper()
	inputs := make([]string, len(strictLimitInputs))
	for i, c := range strictLimitInputs {
		inputs[i] = c.in
	}
	data, _ := json.Marshal(inputs)
	script := strings.NewReplacer("INPUTS", string(data), "MAX", fmt.Sprint(strictLimitMax)).Replace(tsStrictLimitScript)
	out := codegentest.RunTSGrammarScriptBundle(t, mustParse(strictLimitGrammar), script, common.GenOptions{Start: "main", Expectations: true, Types: true}, mutatedBundle(codegentest.GenerateTSStreamBundle, mutate))
	lines := strings.Split(strings.TrimSpace(out), "\n")
	if want := 2 * len(inputs) * (strictLimitMax + 1); len(lines) != want {
		t.Fatalf("%d results, want %d:\n%s", len(lines), want, out)
	}
	var got [2][][]strictLimitResult
	for k, line := range lines {
		var r strictLimitResult
		if err := json.Unmarshal([]byte(line), &r); err != nil {
			t.Fatalf("%v: %s", err, line)
		}
		form, i := k/(len(lines)/2), k/(strictLimitMax+1)%len(inputs)
		if k%(strictLimitMax+1) == 0 {
			got[form] = append(got[form], nil)
		}
		got[form][i] = append(got[form][i], r)
	}
	return got
}

// mutatedBundle returns generate with its output changed by mutate, which must change it, or generate
// itself if mutate is nil.
func mutatedBundle(generate func(*ast.Grammar, common.GenOptions) ([]byte, error), mutate func(string) string) func(*ast.Grammar, common.GenOptions) ([]byte, error) {
	if mutate == nil {
		return generate
	}
	return func(g *ast.Grammar, opts common.GenOptions) ([]byte, error) {
		b, err := generate(g, opts)
		if err != nil {
			return nil, err
		}
		mutated := mutate(string(b))
		if mutated == string(b) {
			return nil, errors.New("the mutation changes nothing")
		}
		return []byte(mutated), nil
	}
}

// engineStrictLimitResults returns the results of the engine's ParseStream by input and by limit.
func engineStrictLimitResults(t *testing.T) [][]strictLimitResult {
	t.Helper()
	prog := compileBare(t, strictLimitGrammar, check.Options{})
	out := make([][]strictLimitResult, len(strictLimitInputs))
	for i, c := range strictLimitInputs {
		for limit := range strictLimitMax + 1 {
			r := strictLimitResult{Errors: []string{}, Calls: []string{}}
			err := prog.ParseStreamWith("main", strings.NewReader(c.in), func(value.Node) error { return nil }, engine.ParseOptions{
				Expectations: true, Unit: input.CodePoints, DiagnosticLimit: limit, DiagnosticLimitSet: true,
				DiagnosticCallback: func(e *value.SyntaxError) error { r.Calls = append(r.Calls, e.Error()); return nil },
			})
			var list value.SyntaxErrors
			var truncated *value.TruncatedSyntaxErrors
			if errors.As(err, &list) {
				r.List = true
				for _, e := range list {
					r.Errors = append(r.Errors, e.Error())
				}
			} else if err != nil {
				r.Errors = append(r.Errors, err.Error())
			}
			if errors.As(err, &truncated) {
				r.Truncated, r.Total, r.Dropped = true, truncated.Total, truncated.Dropped
			}
			out[i] = append(out[i], r)
		}
	}
	return out
}

// TestGeneratedTSStreamStrictErrorLimit checks that a generated createStream and createStreamValue with a
// diagnostic limit of n retain the syntax error of the strict pass, first in the list, with the latest
// n - 1 of the other diagnostics, count it in total, and report every diagnostic to the callback
// (spec/runtime/streaming.md#recovered-errors), as the engine's ParseStream does. With a library that keeps
// the strict pass's error among the latest ones only, the streams must differ.
func TestGeneratedTSStreamStrictErrorLimit(t *testing.T) {
	t.Parallel()
	if testing.Short() {
		t.Skip("runs generated code")
	}
	want := engineStrictLimitResults(t)
	for i, c := range strictLimitInputs {
		if n := len(want[i][0].Errors); n != c.diagnostics {
			t.Fatalf("%q: %d diagnostics without a limit, want %d", c.in, n, c.diagnostics)
		}
	}
	mismatches := func(mutate func(string) string) []string {
		var out []string
		got := tsStrictLimitResults(t, mutate)
		for form, name := range []string{"createStream", "createStreamValue"} {
			for i, c := range strictLimitInputs {
				for limit := range strictLimitMax + 1 {
					if g := got[form][i][limit]; !reflect.DeepEqual(g, want[i][limit]) {
						out = append(out, fmt.Sprintf("%s %q, limit %d: %+v, want %+v", name, c.in, limit, g, want[i][limit]))
					}
				}
			}
		}
		return out
	}
	for _, m := range mismatches(nil) {
		t.Error(m)
	}
	latest := replaceOnce("      if (e === this.strictError) tail.addStrict(e);\n      else dropped = tail.add(e);\n", "      dropped = tail.add(e);\n")
	if len(mismatches(latest)) == 0 {
		t.Error("the mutant that retains the strict pass's error among the latest ones only is not caught")
	}
}
