package document_test

import (
	"math/rand"
	"strings"
	"testing"

	"syntaxir.dev/sxir/internal/runtime/document"
	. "syntaxir.dev/sxir/internal/runtime/engine"
	"syntaxir.dev/sxir/pkg/runtime"
	"syntaxir.dev/sxir/pkg/runtime/input"
)

const historyDropGrammar = `rule main = line* $$
rule line = x:[a-zé]+ #atomic "\n"`

// historyDropText returns lines of historyDropGrammar with n characters in all, one that is not ASCII in each.
func historyDropText(n int) string {
	return string([]rune(strings.Repeat("abcdéfg\n", n/8+1))[:n-1]) + "\n"
}

// TestDocumentHistoryDropsWithTheText makes random edits of all sizes, some between two parses, and checks that a
// Document drops its history at the edits that the rule names (spec/runtime/documents.md, Edits), which the test
// computes on its own from the lengths, and at no other; that each parse gives the result of a parse from scratch; and
// that the trees of earlier parses do not change.
func TestDocumentHistoryDropsWithTheText(t *testing.T) {
	prog := mustCompile(t, historyDropGrammar)
	for _, b := range []Backend{Closure, Bytecode, BytecodeIterative} {
		t.Run(b.String(), func(t *testing.T) {
			rng := rand.New(rand.NewSource(11))
			text := []rune(historyDropText(6000))
			d, err := prog.NewDocumentWith("main", string(text), ParseOptions{Backend: b})
			if err != nil {
				t.Fatal(err)
			}
			parse := func() (string, string) {
				n, err := d.Parse()
				got := dump(t, n, err)
				fn, ferr := prog.ParseWith("main", string(text), ParseOptions{Backend: b})
				if want := dump(t, fn, ferr); got != want {
					t.Fatalf("the parse of %d units differs from a parse from scratch", len(text))
				}
				if err != nil {
					return "", ""
				}
				return n.String(), string(text)
			}
			first, err := d.Parse()
			if err != nil {
				t.Fatal(err)
			}
			firstTree, firstText := first.String(), first.Text()
			longest, drops, kepts := len(text), 0, 0
			for i := range 300 {
				n := len(text)
				start, end, insert := 0, 0, 0
				switch rng.Intn(6) {
				case 0: // a large deletion
					start = rng.Intn(n/4 + 1)
					end = start + rng.Intn(n-start+1)
				case 1: // a paste
					start = rng.Intn(n + 1)
					end, insert = start, 1+rng.Intn(5000)
				case 2: // another text
					end, insert = n, 1+rng.Intn(8000)
				default:
					start = rng.Intn(n + 1)
					end = min(n, start+rng.Intn(9))
					insert = 1 + rng.Intn(9)
				}
				if n > 40000 {
					start, end, insert = 0, n-30000, 0
				}
				with := ""
				if insert > 0 {
					with = historyDropText(insert)
				}
				if err := d.Edit(start, end, with); err != nil {
					t.Fatal(err)
				}
				text = []rune(string(text[:start]) + with + string(text[end:]))
				longest = max(longest, len(text))
				want := longest >= 4096 && 4*(n-(end-start)) < longest
				if dropped := d.PendingEdits() == 0; dropped != want {
					t.Fatalf("edit %d: kept %d units of %d, longest %d: dropped the history: %t, want %t", i, n-(end-start), n, longest, dropped, want)
				}
				if want {
					if d.Memo().Len() != 0 || d.Runs() != nil {
						t.Fatalf("edit %d: a drop left %d memo entries", i, d.Memo().Len())
					}
					longest = len(text)
					drops++
				} else {
					kepts++
				}
				if rng.Intn(3) != 0 {
					parse()
				}
			}
			if drops < 20 || kepts < 100 {
				t.Fatalf("%d edits dropped the history and %d kept it: too few to tell", drops, kepts)
			}
			if first.String() != firstTree || first.Text() != firstText {
				t.Error("the tree of the first parse changed")
			}
		})
	}
}

// TestDocumentHistoryLengthStartsAgain checks that every drop of the history starts the longest text again at the
// current one: the edit after it keeps a third of the current text, which is less than a quarter of the longest one.
func TestDocumentHistoryLengthStartsAgain(t *testing.T) {
	prog := mustCompile(t, historyDropGrammar)
	for _, c := range []struct {
		name  string
		drop  func(t *testing.T, d *document.Document)
		drops bool
	}{
		{"no drop", func(*testing.T, *document.Document) {}, true},
		{"rejected edit", func(t *testing.T, d *document.Document) {
			if d.Edit(0, 1<<20, "") == nil {
				t.Fatal("an edit outside the text succeeded")
			}
		}, true},
		{"syntax error", func(t *testing.T, d *document.Document) {
			if err := d.Edit(0, 1, "?"); err != nil {
				t.Fatal(err)
			}
			if _, err := d.Parse(); err == nil {
				t.Fatal("the text parsed")
			}
		}, true},
		{"reset", func(_ *testing.T, d *document.Document) { d.ResetHistory() }, false},
		{"batch", func(t *testing.T, d *document.Document) {
			if err := d.EditBatch(d.Version(), input.TextEdit{Start: 0, End: 1, Text: "b"}); err != nil {
				t.Fatal(err)
			}
		}, false},
		{"interrupted parse", func(t *testing.T, d *document.Document) {
			if _, err := d.ParseWith(ParseOptions{Limits: runtime.Limits{Compute: 1}}); err == nil {
				t.Fatal("the parse was not interrupted")
			}
		}, false},
		{"memory limit", func(_ *testing.T, d *document.Document) {
			_, _ = d.ParseWith(ParseOptions{Limits: runtime.Limits{Memory: 1}})
		}, false},
	} {
		t.Run(c.name, func(t *testing.T) {
			d, err := prog.NewDocument("main", historyDropText(24000))
			if err != nil {
				t.Fatal(err)
			}
			if _, err := d.Parse(); err != nil {
				t.Fatal(err)
			}
			if err := d.Edit(0, 16000, ""); err != nil {
				t.Fatal(err)
			}
			c.drop(t, d)
			if err := d.Edit(0, 5336, ""); err != nil {
				t.Fatal(err)
			}
			if dropped := d.PendingEdits() == 0; dropped != c.drops {
				t.Fatalf("the edit dropped the history: %t, want %t", dropped, c.drops)
			}
		})
	}
}
