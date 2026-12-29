package bench

import (
	"encoding/json"
	"math/rand/v2"
	"regexp"
	"runtime"
	"slices"
	"strings"
	"testing"
	"unicode/utf8"

	"syntaxir.dev/sxir/internal/bench/inputs"
	"syntaxir.dev/sxir/internal/runtime/engine"
)

// jsonDocGrammar is JSON for the tests of the storage of Documents; it has no generated Document here.
var jsonDocGrammar = docGrammar{
	name: "JSON", grammar: "../testdata/grammars/json/json.sxir",
	input:  func(lines int) string { return inputs.JSONInput(lines * 140) },
	number: regexp.MustCompile(`"x": ([0-9]+),`),
}

// docLines are the lines of the input of a grammar, by its name, whose copy next to the line keeps the text
// valid: a record of CSV, a statement of Minilang and an element of JSON.
var docLines = map[string]*regexp.Regexp{
	"CSV":      regexp.MustCompile(`(?m)^[0-9]+,[^"\n]*\n`),
	"Minilang": regexp.MustCompile(`(?m)^ *let [^\n]*\n`),
	"JSON":     regexp.MustCompile(`(?m)^  \{[^\n]*\},\n`),
}

// lineTrace returns n edits (n even) in pairs, each at a random line of docLines: one inserts a copy of the
// line before it, and the next deletes the copy. They begin where rows, statements and elements begin.
func lineTrace(g *docGrammar, input string, n int) []docEdit {
	at := docLines[g.name].FindAllStringIndex(input, -1)
	r := rand.New(rand.NewPCG(5, 6))
	var trace []docEdit
	for len(trace) < n {
		l := at[r.IntN(len(at))]
		line := input[l[0]:l[1]]
		p := utf8.RuneCountInString(input[:l[0]])
		trace = append(trace, docEdit{p, p, line}, docEdit{p, p + utf8.RuneCountInString(line), ""})
	}
	return trace
}

// nestedMinilang returns funcs functions of depth blocks, each with a statement and the next block in it. Only
// the statement of the innermost block has a number that the edits of docGrammars change.
func nestedMinilang(funcs, depth int) string {
	return strings.Repeat("fn f(a) {\n"+strings.Repeat("let v = a + 1;\n{\n", depth)+"let x = a * 25 + 3;\n"+
		strings.Repeat("}\n", depth)+"}\n", funcs)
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
// hundred edits. The edits change digits and whole lines, and one document nests its values, which the
// edits change at the innermost level. Results that the caller keeps meanwhile do not change.
//
// Two controls must pass the limit. In one the caller keeps the result of every parse, so the measure sees
// storage that grows with the edits. In the other the parses take their values from shared chunks and their
// texts from the text (Tuning.ShareChunks), so the limit is one that a Document passes when neither has
// storage of its own. It switches both at once, so it does not tell which of them passes the limit, and it
// covers the engine only: generated parsers have no such setting.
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
		encode := func(v any) ([]byte, error) {
			if target.plain != nil {
				v = target.plain(v)
			}
			return json.Marshal(v)
		}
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
				s, err := encode(v)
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
			if s, _ := encode(r.v); string(s) != r.json {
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
			{"lines", lineTrace(&g, input, edits)},
		}
		inputOf := map[string]string{}
		if g.name == "Minilang" {
			nested := nestedMinilang(40, 25)
			inputOf["nested"] = nested
			traces = append(traces, struct {
				name  string
				edits []docEdit
			}{"nested", documentTrace(&g, nested, true, edits)})
		}
		for _, target := range docTargets(t, &g) {
			for _, trace := range traces {
				t.Run(g.name+"/"+target.name+"/"+trace.name, func(t *testing.T) {
					text := input
					if s, ok := inputOf[trace.name]; ok {
						text = s
					}
					first, last, over := grown(t, target, text, trace.edits, false)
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
	t.Run("control/shared chunks", func(t *testing.T) {
		g := docGrammars[0]
		input := g.input(lines)
		p := load(t, g.grammar)
		for _, be := range backends {
			target := docTarget{name: be.name, open: func(input string) (docSession, error) {
				doc, err := p.NewDocument(input, engine.WithBackend(be.b), func(o *engine.ParseOptions) { o.Tune.ShareChunks = true })
				if err != nil {
					return docSession{}, err
				}
				return docSession{doc.Edit, func() (any, error) { return doc.Parse() }, doc.ResetHistory}, nil
			}}
			first, last, over := grown(t, target, input, documentTrace(&g, input, false, edits), false)
			t.Logf("%s: after the first parse: %d KB, after %d edits: %d KB", be.name, first>>10, edits, last>>10)
			if !over {
				t.Errorf("%s: a Document whose values share chunks holds %d KB, %d KB after its first parse: the limit does not see them", be.name, last>>10, first>>10)
			}
		}
	})
}

// TestDocumentResetReleasesText deletes most of a large text, which drops the history by itself, with a call of
// ResetHistory after it and without one, and checks that the Document then holds little more than a Document that
// began with the text that is left: neither the buffer of the longer text nor the text as given.
func TestDocumentResetReleasesText(t *testing.T) {
	const lines, large, slack = 100, 4 << 20, 1 << 20
	for _, g := range []docGrammar{docGrammars[0], docGrammars[1], jsonDocGrammar} {
		// The offsets of a prefix and a suffix are at characters: the texts first differ in ASCII.
		small := g.input(lines)
		// The edit replaces what the two texts do not share at their ends.
		text := small
		for n := lines * (large/len(small) + 1); len(text) < large; n += n / 8 {
			text = g.input(n)
		}
		pre, suf := 0, 0
		for pre < len(small) && small[pre] == text[pre] {
			pre++
		}
		for suf < len(small)-pre && small[len(small)-1-suf] == text[len(text)-1-suf] {
			suf++
		}
		if pre < len(small)/2 {
			t.Fatalf("%s: the texts share only their first %d bytes", g.name, pre)
		}
		for _, target := range docTargets(t, &g) {
			t.Run(g.name+"/"+target.name, func(t *testing.T) {
				held := func(initial string, edit, reset bool) uint64 {
					initial = strings.Clone(initial)
					base := liveHeap()
					doc, err := target.open(initial)
					if err != nil {
						t.Fatal(err)
					}
					if edit {
						start := utf8.RuneCountInString(text[:pre])
						end := start + utf8.RuneCountInString(text[pre:len(text)-suf])
						if err := doc.edit(start, end, small[pre:len(small)-suf]); err != nil {
							t.Fatal(err)
						}
						if reset {
							doc.reset()
						}
						base -= min(base, uint64(len(initial))) // the Document was the last to hold it
					}
					if _, err := doc.parse(); err != nil {
						t.Fatal(err)
					}
					h := liveHeap()
					runtime.KeepAlive(doc)
					return h - min(base, h)
				}
				fresh := held(small, false, false)
				for _, reset := range []bool{false, true} {
					after := held(text, true, reset)
					t.Logf("a Document of %d bytes holds %d KB, one reduced to them from %d bytes %d KB (reset %t)", len(small), fresh>>10, len(text), after>>10, reset)
					if after > fresh+slack {
						t.Errorf("the Document holds %d KB after the drop (reset %t), one that began with the text %d KB", after>>10, reset, fresh>>10)
					}
				}
			})
		}
	}
}
