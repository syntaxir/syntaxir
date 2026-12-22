package engine

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	"syntaxir.dev/sxir/internal/runtime/state"
	"syntaxir.dev/sxir/pkg/runtime"
	"syntaxir.dev/sxir/pkg/runtime/input"
)

// The grammars of the keys of threshold rules in Documents. The rule u is a threshold rule that reads
// the string s, so only a Document memoizes it at every call, under a key that holds the interned
// string of s.
//
// In thresholdEqualGrammar each alternative of a line binds s to a string of the same content, and
// calls u under it at the same position; thresholdSameGrammar binds s once, before the alternatives.
// In thresholdDifferentGrammar the first alternative binds another string, under which u fails, and
// the second the one under which u matches.
const (
	thresholdKeyRules = "rule head = \"a\"* #atomic\nrule u = { s == \"aax\" } (\"b\" @error(\"a b\"))*\n"

	thresholdEqualGrammar = "var s string\nrule main = line* $$\n" +
		"rule line = h:head { s := text($h) + \"x\" } u \"!\" / h:head { s := text($h) + \"x\" } u \"\\n\"\n" + thresholdKeyRules
	thresholdSameGrammar = "var s string\nrule main = line* $$\n" +
		"rule line = h:head { s := text($h) + \"x\" } (u \"!\" / u \"\\n\")\n" + thresholdKeyRules
	thresholdDifferentGrammar = "var s string\nrule main = line* $$\n" +
		"rule line = h:head { s := text($h) + \"y\" } u \"!\" / h:head { s := text($h) + \"x\" } u \"\\n\"\n" + thresholdKeyRules
)

// documentEvaluations parses text as a Document of the grammar src and returns the evaluations of
// rules that the parse counts and its tree as JSON.
func documentEvaluations(t *testing.T, src, text string, o ParseOptions) (int, string) {
	t.Helper()
	d, err := mustCompile(t, src).NewDocumentWith("main", text, o)
	if err != nil {
		t.Fatal(err)
	}
	n, err := d.ParseWith(o)
	if err != nil {
		t.Fatalf("Document parse: %.120v", err)
	}
	tree, _ := json.Marshal(n)
	return d.Stats().Evaluated, string(tree)
}

// TestThresholdDocumentKeysHoldValues checks the key of a threshold rule in a Document: a call under
// a string that equals the one of an entry finds the entry although another assignment bound it, so
// the parse evaluates what the parse of the grammar that binds the string once does; a call under a
// different string is a miss, so the rule is evaluated under it and the tree is that of a parse from
// scratch. A key that held the assignments (Tuning.InternMut) evaluates the rule once more for each
// line.
func TestThresholdDocumentKeysHoldValues(t *testing.T) {
	t.Parallel()
	const lines = 500
	text := strings.Repeat("aab\n", lines)
	for _, back := range engineBackends {
		t.Run(fmt.Sprint(back), func(t *testing.T) {
			t.Parallel()
			o := ParseOptions{Backend: back, Unit: input.Bytes}
			same, _ := documentEvaluations(t, thresholdSameGrammar, text, o)
			equal, equalTree := documentEvaluations(t, thresholdEqualGrammar, text, o)
			// The second alternative evaluates its head again, which the first one's entry answers,
			// so the evaluations are those of the grammar that binds the string once.
			if equal != same {
				t.Errorf("%d evaluations where each alternative binds an equal string, %d where one assignment binds it: want the same", equal, same)
			}
			scratch, err := mustCompile(t, thresholdEqualGrammar).ParseWith("main", text, o)
			if err != nil {
				t.Fatal(err)
			}
			if w, _ := json.Marshal(scratch); string(w) != equalTree {
				t.Errorf("the Document parse under equal strings returns a different tree than the parse from scratch")
			}
			mo := o
			mo.Tune = state.Tuning{InternMut: true}
			if mut, _ := documentEvaluations(t, thresholdEqualGrammar, text, mo); mut-equal < lines {
				t.Errorf("%d evaluations with keys that hold the assignments and %d with keys that hold the values: want at least %d more", mut, equal, lines)
			}
			different, differentTree := documentEvaluations(t, thresholdDifferentGrammar, text, o)
			if different-same < lines {
				t.Errorf("%d evaluations where the alternatives bind different strings and %d where one assignment binds the string: want at least %d more", different, same, lines)
			}
			want, err := mustCompile(t, thresholdDifferentGrammar).ParseWith("main", text, o)
			if err != nil {
				t.Fatal(err)
			}
			if w, _ := json.Marshal(want); string(w) != differentTree {
				t.Errorf("the Document parse under different strings returns a different tree than the parse from scratch")
			}
		})
	}
}

// thresholdTableGrammar binds a string that the text of each line gives to the variable named by its
// argument and calls the threshold rule u, which reads s.
func thresholdTableGrammar(bound string) string {
	return "var s string\nvar t string\nrule main = line* $$\n" +
		"rule line = h:head { " + bound + " := text($h) } \";\" u \"\\n\"\n" +
		"rule head = [a-z0-9]* #atomic\nrule u = { s != \"q\" || t != \"q\" } (\"b\" @error(\"a b\"))*\n"
}

// TestThresholdDocumentMemoryCountsInternedStrings checks that the Memory count holds the table of
// interned strings: a Document parse that binds distinct strings to a variable that a threshold rule
// reads counts their bytes once more than the parse of the same text that binds them to a variable
// that the rule reads too but under one string for each line; and the bytes stay in the count that
// the next parse of the Document starts with.
func TestThresholdDocumentMemoryCountsInternedStrings(t *testing.T) {
	t.Parallel()
	const lines, width = 200, 400
	var sb, same strings.Builder
	for i := range lines {
		fmt.Fprintf(&sb, "%s%04d;b\n", strings.Repeat("a", width-4), i)
		fmt.Fprintf(&same, "%s;b\n", strings.Repeat("a", width))
	}
	for _, back := range engineBackends {
		t.Run(fmt.Sprint(back), func(t *testing.T) {
			t.Parallel()
			used := func(text string) (first, second uint64) {
				o := ParseOptions{Backend: back, Unit: input.Bytes, Limits: runtime.Limits{Memory: 1 << 40}}
				d, err := mustCompile(t, thresholdTableGrammar("s")).NewDocumentWith("main", text, o)
				if err != nil {
					t.Fatal(err)
				}
				for _, at := range []*uint64{&first, &second} {
					od := o
					seen := false
					od.Trace = func(e TraceEvent) {
						if m := state.TraceParser(e).Control.MemoryUsed(); !seen || at == &first {
							*at, seen = m, true // the first event of the second parse, the last of the first
						}
					}
					if _, err := d.ParseWith(od); err != nil {
						t.Fatalf("Document parse: %.120v", err)
					}
				}
				return
			}
			distinct, distinctNext := used(sb.String())
			equal, equalNext := used(same.String())
			if table := uint64(lines-1) * width; distinct < equal+table {
				t.Errorf("Memory is %d with %d distinct strings of %d bytes and %d with one: want at least %d more", distinct, lines, width, equal, table)
			}
			if table := uint64(lines-1) * width; distinctNext < equalNext+table {
				t.Errorf("the next parse starts with Memory %d after %d distinct strings and %d after one: want at least %d more", distinctNext, lines, equalNext, table)
			}
		})
	}
}
