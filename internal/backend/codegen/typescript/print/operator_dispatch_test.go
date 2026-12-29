package print_test

import (
	"encoding/base64"
	"encoding/json"
	"errors"
	"slices"
	"strconv"
	"strings"
	"testing"

	"syntaxir.dev/sxir/internal/backend/codegen/common"
	"syntaxir.dev/sxir/internal/middleend/corepass"
	"syntaxir.dev/sxir/internal/testing/codegentest"
	"syntaxir.dev/sxir/internal/testing/tooltest"
)

// TestOperatorDispatchTSUnits compares the TypeScript parsers with the engine of the default settings
// on the grammars at the edges of a dispatch table (codegentest.OperatorDispatchCases) and on the
// Operators Rules of design record 087 (codegentest.OperatorCases), generated with the setting
// operator-dispatch on and off: results, expectations and compute units.
func TestOperatorDispatchTSUnits(t *testing.T) {
	t.Parallel()
	node := tooltest.RequireNode(t)
	cases := append(codegentest.OperatorDispatchCases(), codegentest.OperatorCases()...)
	for _, v := range []struct {
		name string
		opts common.GenOptions
	}{{"on", common.GenOptions{}}, {"off", common.GenOptions{NoOpt: []string{corepass.PassOperatorDispatch}}}} {
		t.Run(v.name, func(t *testing.T) {
			t.Parallel()
			for _, m := range codegentest.TSParsersUnitsMismatches(t, node, cases, v.opts, nil) {
				t.Error(m)
			}
		})
	}
}

// tsDispatchDemand is the script that feeds each input, a byte at a time, to a stream in each position
// unit, at each compute limit from 1 to the first that no longer ends the stream, and without a limit.
// The last byte is the end of the input if FINAL, and otherwise the end never comes. The script prints a
// dispatchDemandRun for each stream. The units used that the error of a limit gives are left out,
// because they depend on where a backend checks.
const tsDispatchDemand = `
import { createStream, marshal, CodePoints, Bytes, ParseInterruptionError } from "./parser.ts";
const inputs: string[] = JSON.parse(INPUTS);
for (const b64 of inputs) {
  const bytes = new Uint8Array(Buffer.from(b64, "base64"));
  for (const unit of [CodePoints, Bytes]) {
    const run = (compute: number): boolean => {
      const { stream, error } = createStream({ unit, expectations: true, limits: { compute } });
      if (stream === null) throw error;
      const states: string[] = [], delivered: number[] = [], elements: string[] = [];
      let message = "", limited = false;
      for (let i = 0; i < bytes.length; i++) {
        const r = stream.feed(bytes.slice(i, i + 1), FINAL && i === bytes.length - 1);
        for (const e of r.elements) elements.push(e === null ? "null" : marshal(e));
        states.push(r.state);
        delivered.push(elements.length);
        if (r.error !== null) {
          limited = r.error instanceof ParseInterruptionError && r.error.kind === "compute-limit";
          message = limited ? "compute limit" : r.error.message;
        }
        if (r.state !== "waiting") break;
      }
      console.log(JSON.stringify({ input: b64, points: unit === CodePoints, compute, states, delivered, elements, message }));
      return limited;
    };
    run(0);
    for (let k = 1; run(k); k++);
  }
}
`

// dispatchDemandRun is what one stream of tsDispatchDemand makes: the state after each feed and the
// number of elements delivered up to it, and the elements and the error of the stream.
type dispatchDemandRun struct {
	Input     string
	Points    bool
	Compute   int
	States    []string
	Delivered []int
	Elements  []string
	Message   string
}

// tsDispatchDemandRuns returns the streams of tsDispatchDemand of the TypeScript parsers of c, generated
// with the setting operator-dispatch on and off, one line for each stream.
func tsDispatchDemandRuns(t *testing.T, c codegentest.Case, final bool) (on, off []string) {
	t.Helper()
	g, err := parseTest(c.Src)
	if err != nil {
		t.Fatal(err)
	}
	var encoded []string
	for _, in := range c.Inputs {
		encoded = append(encoded, base64.StdEncoding.EncodeToString([]byte(in)))
	}
	data, _ := json.Marshal(encoded)
	quoted, _ := json.Marshal(string(data))
	script := strings.NewReplacer("INPUTS", string(quoted), "FINAL", strconv.FormatBool(final)).Replace(tsDispatchDemand)
	run := func(opts common.GenOptions) []string {
		opts.Start, opts.Expectations = "main", true
		return strings.Split(strings.TrimSpace(codegentest.RunTSGrammarScriptBundle(t, g, script, opts, codegentest.GenerateTSStreamBundle)), "\n")
	}
	on, off = run(common.GenOptions{}), run(common.GenOptions{NoOpt: []string{corepass.PassOperatorDispatch}})
	if len(on) != len(off) {
		t.Fatalf("with the tables the streams make %d runs up to the first compute limit that ends none, %d without them", len(on), len(off))
	}
	return on, off
}

// TestOperatorDispatchDemandTS checks where the streams of the TypeScript parsers demand their input,
// with the dispatch tables and without them. On the grammars of codegentest.OperatorDispatchDemandCases,
// whose operators begin with terminals of one character, a stream waits for more input, delivers its
// elements and ends at a compute limit after the same feed. A row read before an operator that calls a
// rule would wait for the character at the position where the units of the call pass the compute limit
// first.
//
// Literals of several units are the exception (codegentest.OperatorDispatchLiteralDemandCases): a stream
// waits for the length of a whole literal before it matches it, and for one unit where a table passes
// over the operator. With the tables it makes the same elements, error and limit decisions there, and
// delivers and ends after the same feed or an earlier one, never a later one.
func TestOperatorDispatchDemandTS(t *testing.T) {
	t.Parallel()
	for _, c := range codegentest.OperatorDispatchDemandCases() {
		t.Run(c.Name, func(t *testing.T) {
			t.Parallel()
			on, off := tsDispatchDemandRuns(t, c, false)
			for i := range on {
				if on[i] != off[i] {
					t.Fatalf("the streams differ\n with tables    %s\n without tables %s", on[i], off[i])
				}
			}
		})
	}
	for _, c := range codegentest.OperatorDispatchLiteralDemandCases() {
		t.Run(c.Name, func(t *testing.T) {
			t.Parallel()
			// The end of the input comes, so that the streams that wait longer end too.
			on, off := tsDispatchDemandRuns(t, c, true)
			earlier := 0
			for i := range on {
				var a, b dispatchDemandRun
				if err := errors.Join(json.Unmarshal([]byte(on[i]), &a), json.Unmarshal([]byte(off[i]), &b)); err != nil {
					t.Fatal(err)
				}
				early, why := dispatchDemandEarlier(a, b)
				if why != "" {
					t.Fatalf("%s\n with tables    %s\n without tables %s", why, on[i], off[i])
				}
				if early {
					earlier++
				}
			}
			if earlier == 0 {
				t.Error("no stream goes on after an earlier feed with the tables: the case does not reach the exception that it is for")
			}
		})
	}
}

// dispatchDemandEarlier compares the stream on, with the dispatch tables, with the stream off, without
// them, of one input and limit. It returns whether on delivers an element or ends after an earlier feed,
// and what is wrong if on makes anything else or anything later.
func dispatchDemandEarlier(on, off dispatchDemandRun) (earlier bool, wrong string) {
	if on.Input != off.Input || on.Points != off.Points || on.Compute != off.Compute {
		return false, "the streams have different inputs, units or limits"
	}
	if !slices.Equal(on.Elements, off.Elements) || on.Message != off.Message || on.States[len(on.States)-1] != off.States[len(off.States)-1] {
		return false, "the streams make different elements, errors or ends"
	}
	if len(on.States) > len(off.States) {
		return false, "the stream ends after a later feed with the tables"
	}
	earlier = len(on.States) < len(off.States)
	for i, n := range on.Delivered {
		if n < off.Delivered[i] {
			return false, "the stream delivers an element after a later feed with the tables"
		}
		earlier = earlier || n > off.Delivered[i]
	}
	return earlier, ""
}
