package print_test

import (
	"encoding/json"
	"strconv"
	"strings"
	"testing"

	"syntaxir.dev/sxir/internal/backend/codegen/common"
	"syntaxir.dev/sxir/internal/testing/codegentest"
	"syntaxir.dev/sxir/pkg/grammar/ast"
)

// tsStreamPrefixCounts feeds INPUT to a stream under a memory limit and prints its memory count after
// each delivery of an element, which commits it.
const tsStreamPrefixCounts = `
import { createStream } from "./parser.ts";

const { stream, error } = createStream({ limits: { memory: 1 << 30 } });
if (stream === null) throw error;
const p = (stream as any).p;
const emit = p.streamEmit.bind(p);
const counts: number[] = [];
p.streamEmit = (v: any, end: number) => {
  emit(v, end);
  counts.push(p.control.mem);
};
const r = stream.feed(new TextEncoder().encode(INPUT), true);
if (r.state !== "done") throw new Error(r.state);
console.log(counts.join(" "));
`

// TestStreamPrefixValuesHeldTS checks on generated TypeScript streams, as TestStreamPrefixValuesHeld
// does on the engine's, that the values the start rule built before its #stream repetition stay
// counted for the whole stream (spec/runtime/streaming.md, Memory): after every commit, the count of a
// stream whose prefix holds a text of n characters exceeds that of the same stream whose prefix copies
// nothing by the size of the text, sliceBytes(n).
func TestStreamPrefixValuesHeldTS(t *testing.T) {
	t.Parallel()
	if bad := streamPrefixTS(t, nil); bad != "" {
		t.Error(bad)
	}
}

// TestStreamPrefixValuesHeldTSMutant is the negative control of TestStreamPrefixValuesHeldTS: a
// library that lets the prefix values go at the first commit fails it.
func TestStreamPrefixValuesHeldTSMutant(t *testing.T) {
	t.Parallel()
	const old = "  streamStart(): void {\n    this.values = 0;\n"
	bad := streamPrefixTS(t, func(src string) string {
		if n := strings.Count(src, old); n != 1 {
			t.Fatalf("the bundle has %d copies of %q, want 1", n, old)
		}
		return strings.Replace(src, old, "  streamStart(): void {\n", 1)
	})
	if bad == "" {
		t.Fatal("the mutant passes")
	}
	t.Log(bad)
}

// streamPrefixTS runs tsStreamPrefixCounts on both streams, with their bundles changed by mutate if not
// nil, and returns the first commit after which the difference of the counts is not the size of the
// text, or "".
func streamPrefixTS(t *testing.T, mutate func(string) string) string {
	t.Helper()
	if testing.Short() {
		t.Skip("runs generated TypeScript")
	}
	const n = 20000
	// The size that the TypeScript library counts for a string of n characters (budget.ts, sliceBytes).
	const want = 32
	gen := codegentest.GenerateTSStreamBundle
	if mutate != nil {
		gen = func(g *ast.Grammar, o common.GenOptions) ([]byte, error) {
			b, err := codegentest.GenerateTSStreamBundle(g, o)
			return []byte(mutate(string(b))), err
		}
	}
	quoted, _ := json.Marshal(strings.Repeat("x", n) + ":" + strings.Repeat("12;", 3000))
	script := strings.Replace(tsStreamPrefixCounts, "INPUT", string(quoted), 1)
	var counts [2][]string
	for i, value := range []string{"text($h)", `""`} {
		g, err := parseTest("@start\nrule main = header item* #stream !.\nrule header = h:[a-z]+ \":\" => " + value + "\nrule item = k:[0-9]+ \";\" {text($k) != \"\"}\n")
		if err != nil {
			t.Fatal(err)
		}
		counts[i] = strings.Fields(codegentest.RunTSGrammarScriptBundle(t, g, script, common.GenOptions{Start: "main"}, gen))
	}
	if len(counts[0]) != len(counts[1]) || len(counts[0]) < 3000 {
		t.Fatalf("%d and %d commits", len(counts[0]), len(counts[1]))
	}
	for i := range counts[0] {
		a, err1 := strconv.Atoi(counts[0][i])
		b, err2 := strconv.Atoi(counts[1][i])
		if err1 != nil || err2 != nil {
			t.Fatalf("counts %q and %q", counts[0][i], counts[1][i])
		}
		if a-b != want {
			return "after commit " + strconv.Itoa(i+1) + " the text prefix counts " + strconv.Itoa(a-b) + " bytes more, want the " + strconv.Itoa(want) + " of its text"
		}
	}
	return ""
}
