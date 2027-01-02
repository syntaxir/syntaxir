package engine

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	"syntaxir.dev/sxir/internal/runtime/state"
	"syntaxir.dev/sxir/internal/testing/codegentest"
	"syntaxir.dev/sxir/pkg/runtime"
	"syntaxir.dev/sxir/pkg/runtime/input"
)

// The grammars of the keys of threshold rules in Documents. The rule u is a threshold rule that reads
// the string s, so only a Document memoizes it at every call, under a key that holds the assignment
// that bound s.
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

// TestThresholdDocumentKeysHoldAssignments checks the key of a threshold rule in a Document, which is
// that of every rule that only a Document memoizes: a call under a string that another assignment
// bound is a miss, whether the string equals the one of an entry or not, so the parse evaluates the
// rule once more for each line than the parse of the grammar that binds the string once, and the tree
// is that of a parse from scratch.
func TestThresholdDocumentKeysHoldAssignments(t *testing.T) {
	t.Parallel()
	const lines = 500
	text := strings.Repeat("aab\n", lines)
	for _, back := range engineBackends {
		t.Run(fmt.Sprint(back), func(t *testing.T) {
			t.Parallel()
			o := ParseOptions{Backend: back, Unit: input.Bytes}
			same, _ := documentEvaluations(t, thresholdSameGrammar, text, o)
			equal, equalTree := documentEvaluations(t, thresholdEqualGrammar, text, o)
			// The first alternative's entry answers the head of the second, so the evaluations beyond
			// those of the grammar that binds the string once are those of u.
			if equal-same < lines {
				t.Errorf("%d evaluations where each alternative binds an equal string and %d where one assignment binds it: want at least %d more", equal, same, lines)
			}
			scratch, err := mustCompile(t, thresholdEqualGrammar).ParseWith("main", text, o)
			if err != nil {
				t.Fatal(err)
			}
			if w, _ := json.Marshal(scratch); string(w) != equalTree {
				t.Errorf("the Document parse under equal strings returns a different tree than the parse from scratch")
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

// TestThresholdDocumentMemoryHoldsNoStrings checks that a Document keeps no strings of its own for the
// keys of a threshold rule: a parse that binds distinct strings to a variable that the rule reads
// does not count their bytes beyond the parse of a text of the same length that binds one string at
// every line, and neither does the count that the next parse of the Document starts with.
func TestThresholdDocumentMemoryHoldsNoStrings(t *testing.T) {
	if !state.BudgetControlsEnabled {
		t.Skip("the reference build has no limit controls")
	}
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
			if table := uint64(lines-1) * width; distinct >= equal+table {
				t.Errorf("Memory is %d with %d distinct strings of %d bytes and %d with one: want less than %d more", distinct, lines, width, equal, table)
			}
			if table := uint64(lines-1) * width; distinctNext >= equalNext+table {
				t.Errorf("the next parse starts with Memory %d after %d distinct strings and %d after one: want less than %d more", distinctNext, lines, equalNext, table)
			}
		})
	}
}

// TestThresholdDocumentCrowdedPosition checks that a Document finds the entry of a threshold rule behind
// those of more rules at the same position than a lookup walks before it uses an index: every level of
// the nest calls the rule there, and the first parse and each later one evaluate it once. The parse from
// scratch of the same text stores a threshold entry, so the rule is one.
func TestThresholdDocumentCrowdedPosition(t *testing.T) {
	t.Parallel()
	prog := mustCompile(t, codegentest.CrowdedThresholdGrammar())
	for _, back := range engineBackends {
		for _, limits := range []runtime.Limits{{}, {Memory: 1 << 40}} {
			if limits.Memory != 0 && !state.BudgetControlsEnabled {
				continue
			}
			t.Run(fmt.Sprintf("%s/memory=%d", back, limits.Memory), func(t *testing.T) {
				t.Parallel()
				for _, n := range []int{100, 200} {
					text := codegentest.CrowdedPositionText(n)
					if _, _, _, stores := thresholdParse(t, prog, text, back, input.Bytes); stores == 0 {
						t.Fatalf("n = %d: the parse from scratch stores no threshold entry", n)
					}
					d, err := prog.NewDocumentWith("main", text, ParseOptions{Backend: back, Unit: input.Bytes, Limits: limits})
					if err != nil {
						t.Fatal(err)
					}
					for i, last := range []string{"", "y", "z"} {
						if last != "" {
							if err := d.Edit(len(text)-1, len(text), last); err != nil {
								t.Fatal(err)
							}
						}
						if _, err := d.Parse(); err == nil {
							t.Fatal("the text matches")
						}
						// At most main, e at n+1 positions, w once and the 40 other rules once.
						if got, most := d.Stats().Evaluated, n+43; got < n || got > most {
							t.Errorf("n = %d, parse %d: %d evaluations, want at least %d and at most %d", n, i, got, n, most)
						}
					}
				}
			})
		}
	}
}
