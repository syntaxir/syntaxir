package bench

import (
	"encoding/json"
	"math/rand/v2"
	"regexp"
	"runtime"
	"slices"
	"strings"
	"testing"

	"syntaxir.dev/sxir/internal/bench/inputs"
)

// jsonDocGrammar is JSON for the tests of the storage of Documents; it has no generated Document here.
var jsonDocGrammar = docGrammar{
	name: "JSON", grammar: "../testdata/grammars/json/json.sxir",
	input:  func(lines int) string { return inputs.JSONInput(lines * 140) },
	number: regexp.MustCompile(`"x": ([0-9]+),`),
}

// pasteTrace returns pairs of edits, each pair at a digit of its own: one inserts a number of
// pasteLen digits, and the next deletes all of them but the first.
func pasteTrace(g *docGrammar, input string, n int) []docEdit {
	const pasteLen = 4000
	at := numberDigits(g, input)
	r := rand.New(rand.NewPCG(3, 4))
	r.Shuffle(len(at), func(i, j int) { at[i], at[j] = at[j], at[i] })
	at = at[:min(n/2, len(at))]
	// From the last place to the first, so that no edit moves the places that follow it in the trace.
	slices.Sort(at)
	slices.Reverse(at)
	var trace []docEdit
	for _, p := range at {
		trace = append(trace, docEdit{p, p, strings.Repeat("7", pasteLen)}, docEdit{p + 1, p + pasteLen, ""})
	}
	return trace
}

// TestDocumentStorageStaysBounded edits many places of a Document and parses after each edit, and checks
// that the Document then keeps at most a small multiple of what it kept after its first parse, for Node
// trees and typed values and on every backend. Each edit leaves the values of its place in use while the
// next edit replaces the root and the lists above them, so a Document whose edits put the values of both
// into one allocation, or whose texts are parts of a text that an edit made, passes the limit after a few
// hundred edits. Results that the caller keeps meanwhile do not change. The control keeps the result of
// every parse and must pass the limit, so the measure sees storage that grows with the edits.
func TestDocumentStorageStaysBounded(t *testing.T) {
	const lines, edits = 400, 1200
	// grown reports the live heap that a Document holds after its first parse and after the trace, and
	// whether the second passes the limit.
	grown := func(t *testing.T, target docTarget, input string, trace []docEdit, keepAll bool) (first, last uint64, over bool) {
		base := liveHeap()
		held := func() uint64 { h := liveHeap(); return h - min(base, h) }
		doc, err := target.open(input)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := doc.parse(); err != nil {
			t.Fatal(err)
		}
		first = held()
		type result struct {
			v    any
			json string
		}
		var old []result
		var all []any
		for i, e := range trace {
			if err := doc.edit(e.start, e.end, e.text); err != nil {
				t.Fatalf("edit %d: %v", i, err)
			}
			v, err := doc.parse()
			if err != nil {
				t.Fatalf("edit %d: %v", i, err)
			}
			if i == 0 || i == 1 || i == len(trace)/2 {
				s, err := json.Marshal(v)
				if err != nil {
					t.Fatal(err)
				}
				old = append(old, result{v, string(s)})
			}
			if keepAll {
				all = append(all, v)
			}
		}
		for i, r := range old {
			if s, _ := json.Marshal(r.v); string(s) != r.json {
				t.Errorf("result %d kept by the caller changed", i)
			}
		}
		old = nil
		last = held()
		runtime.KeepAlive(doc)
		runtime.KeepAlive(all)
		return first, last, last > first+first/2+1<<20
	}
	for _, g := range []docGrammar{docGrammars[0], docGrammars[1], jsonDocGrammar} {
		input := g.input(lines)
		traces := []struct {
			name  string
			edits []docEdit
		}{
			{"same-length", documentTrace(&g, input, false, edits)},
			{"length-changing", documentTrace(&g, input, true, edits)},
			{"paste", pasteTrace(&g, input, edits)},
		}
		for _, target := range docTargets(t, &g) {
			for _, trace := range traces {
				t.Run(g.name+"/"+target.name+"/"+trace.name, func(t *testing.T) {
					first, last, over := grown(t, target, input, trace.edits, false)
					t.Logf("after the first parse: %d KB, after %d edits: %d KB", first>>10, len(trace.edits), last>>10)
					if over {
						t.Errorf("the Document keeps %d KB after %d edits, %d KB after its first parse", last>>10, len(trace.edits), first>>10)
					}
				})
			}
		}
	}
	t.Run("control", func(t *testing.T) {
		g := docGrammars[0]
		input := g.input(lines)
		first, last, over := grown(t, docTargets(t, &g)[0], input, documentTrace(&g, input, false, edits), true)
		if !over {
			t.Errorf("a caller that keeps every result holds %d KB, %d KB after the first parse: the measure sees no growth", last>>10, first>>10)
		}
	})
}
