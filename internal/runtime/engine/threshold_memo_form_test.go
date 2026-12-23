//go:build !sxir_budget_controls_reference

package engine

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	"syntaxir.dev/sxir/internal/runtime/state"
	"syntaxir.dev/sxir/pkg/runtime"
)

// The grammars of the forms of the memo. In both, w is a threshold rule, which stores at the start of
// each run of 16 a or more. memoEntryGrammar calls no other rule twice at a position, so its only
// entries are threshold entries and its memo stays kept by entry. In memoDenseGrammar the lines that
// end in "?" call the rule cell three times at their start, so the parse memoizes cell there, at a position
// that the start table does not mark, and the memo turns dense.
const (
	memoEntryGrammar = "rule main = line* $$\nrule line = w \"!\\n\" / w \".\\n\"\nrule w = (\"a\" @error(\"an a\"))*\n"
	memoDenseGrammar = "rule main = line* $$\nrule line = &\"b\" (cell \"!\\n\" / cell \".\\n\" / cell \"?\\n\")\nrule cell = \"b\" w\nrule w = (\"a\" @error(\"an a\"))*\n"
)

// memoFormLines returns n lines of the grammars of the forms, each a run of 20 a after the prefix
// and before its end: "." after no prefix, where a line calls w twice, and "!" after one, where a
// line calls cell once, except in the lines that mark names, which end in "?" and call cell three
// times.
func memoFormLines(n int, prefix string, mark func(i int) bool) string {
	end := ".\n"
	if prefix != "" {
		end = "!\n"
	}
	var b strings.Builder
	for i := range n {
		b.WriteString(prefix + strings.Repeat("a", 20))
		if mark != nil && mark(i) {
			b.WriteString("?\n")
		} else {
			b.WriteString(end)
		}
	}
	return b.String()
}

// memoForm parses in with parse under a memory limit and the statistics of the forms, and returns
// the smallest limit under which the parse succeeds with the forms that the memo of the parse took.
type memoForm struct {
	memory                   uint64
	stores, byEntry, toDense int64
}

func measureMemoForm(t *testing.T, parse func(o ParseOptions) error) memoForm {
	t.Helper()
	stats := new(state.HotStats)
	if err := parse(ParseOptions{Tune: state.Tuning{Stats: stats}}); err != nil {
		t.Fatal(err)
	}
	f := memoForm{stores: stats.ThresholdStores.Load(), byEntry: stats.MemoByEntry.Load(), toDense: stats.MemoTurnedDense.Load()}
	f.memory = minMemory(t, func(mem uint64) error {
		return parse(ParseOptions{Limits: runtime.Limits{Compute: runtime.Unlimited, Memory: mem}})
	})
	return f
}

// TestThresholdMemoForms checks the form that the memo of a parse takes and what it counts: a grammar
// whose only entries are threshold entries keeps its memo by entry, so that the count of the memo
// grows with the entries and not with the input between them, and the first store at a position
// without a mark turns the memo dense. The trees do not depend on the form, and a pooled parser
// counts what a fresh one does.
func TestThresholdMemoForms(t *testing.T) {
	t.Parallel()
	for _, b := range engineBackends {
		t.Run(b.String(), func(t *testing.T) {
			t.Parallel()
			measure := func(prog *Program, in string) memoForm {
				return measureMemoForm(t, func(o ParseOptions) error {
					o.Backend = b
					_, err := prog.ParseWith("main", in, o)
					return err
				})
			}
			sparse := mustCompile(t, memoEntryGrammar)
			in := memoFormLines(200, "", nil)
			got := measure(sparse, in)
			if got.stores != 200 || got.byEntry != 1 || got.toDense != 0 {
				t.Fatalf("threshold entries only: %+v, want 200 stores in a memo kept by entry", got)
			}
			// The same entries with short lines between them, where an evaluation of w is not long, and
			// the short lines alone, which store nothing.
			padded := strings.ReplaceAll(in, "\n", "\n"+strings.Repeat("aaaa.\n", 4))
			wide := measure(sparse, padded)
			if wide.stores != 200 || wide.byEntry != 1 || wide.toDense != 0 {
				t.Fatalf("threshold entries with short lines between: %+v", wide)
			}
			short := measure(sparse, strings.Repeat("aaaa.\n", 4*200))
			if short.stores != 0 || short.byEntry != 0 {
				t.Fatalf("short lines alone: %+v, want no entry", short)
			}
			if again := measure(sparse, in); again != got {
				t.Fatalf("a pooled parser counts %+v, a fresh one %+v", again, got)
			}

			dense := mustCompile(t, memoDenseGrammar)
			din := memoFormLines(200, "b", func(i int) bool { return i == 150 })
			d := measure(dense, din)
			if d.byEntry != 1 || d.toDense != 1 {
				t.Fatalf("a store at a position without a mark: %+v, want a memo that turns dense once", d)
			}
			all := measure(dense, memoFormLines(200, "b", nil))
			if all.byEntry != 1 || all.toDense != 0 {
				t.Fatalf("the same grammar without that store: %+v, want a memo kept by entry", all)
			}
			// The dense memo counts a slot of 8 bytes for each position up to its last entry, and the memo
			// kept by entry 16 bytes for each of its 200 entries instead.
			if more, slots := int64(d.memory)-int64(all.memory), int64(len(din)-23)*8-200*16; more < slots || more > slots+1024 {
				t.Fatalf("the dense memo counts %d bytes more than the memo kept by entry, want the %d of its slots and one entry", more, slots)
			}
		})
	}
}

// TestThresholdMemoFormsReadSizes checks that the form of the memo and the bytes that it counts do
// not depend on the sizes of the reads of a reader parse: every reader stores the entries that the
// string parse stores and takes the same form, and every reader of chunks succeeds from the same
// memory limit on as every other.
func TestThresholdMemoFormsReadSizes(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct{ name, src, in string }{
		{"by entry", memoEntryGrammar, memoFormLines(300, "", nil)},
		{"turns dense", memoDenseGrammar, memoFormLines(300, "b", func(i int) bool { return i == 200 })},
	} {
		for _, b := range engineBackends {
			t.Run(fmt.Sprintf("%s/%s", tc.name, b), func(t *testing.T) {
				t.Parallel()
				prog := mustCompile(t, tc.src)
				want := measureMemoForm(t, func(o ParseOptions) error {
					o.Backend = b
					_, err := prog.ParseWith("main", tc.in, o)
					return err
				})
				var chunked *memoForm
				for _, sh := range readerShapes {
					got := measureMemoForm(t, func(o ParseOptions) error {
						o.Backend = b
						_, err := prog.parseShape(sh, tc.in, o)
						return err
					})
					if got.stores != want.stores || got.byEntry != want.byEntry || got.toDense != want.toDense {
						t.Fatalf("%s: %+v, the string parse %+v", sh.name, got, want)
					}
					if sh.chunks == nil {
						continue // a source with a size holds its input as no reader of chunks does
					}
					if chunked == nil {
						chunked = &got
					} else if got.memory != chunked.memory {
						t.Fatalf("%s: succeeds from %d bytes on, another reader of chunks from %d", sh.name, got.memory, chunked.memory)
					}
				}
			})
		}
	}
}

// TestThresholdMemoFormsDocument checks that a Document, which keeps no threshold entry and marks no
// start, never keeps its memo by entry: its first parse, and its parse after an edit that adds the
// line whose calls the parse of a string memoizes at a position without a mark, give the tree of
// the parse of the text as a string and take the dense form from their first store.
func TestThresholdMemoFormsDocument(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct{ name, src, prefix string }{
		{"by entry", memoEntryGrammar, ""},
		{"turns dense", memoDenseGrammar, "b"},
	} {
		for _, b := range engineBackends {
			t.Run(fmt.Sprintf("%s/%s", tc.name, b), func(t *testing.T) {
				t.Parallel()
				prog := mustCompile(t, tc.src)
				stats := new(state.HotStats)
				o := ParseOptions{Backend: b, Tune: state.Tuning{Stats: stats}}
				text := memoFormLines(60, tc.prefix, nil)
				d, err := prog.NewDocumentWith("main", text, o)
				if err != nil {
					t.Fatal(err)
				}
				check := func(when, text string) {
					t.Helper()
					n, err := d.ParseWith(o)
					if err != nil {
						t.Fatalf("%s: %v", when, err)
					}
					want, err := prog.ParseWith("main", text, ParseOptions{Backend: b})
					if err != nil {
						t.Fatalf("%s: the parse of the string: %v", when, err)
					}
					got, _ := json.Marshal(n)
					wantJSON, _ := json.Marshal(want)
					if string(got) != string(wantJSON) {
						t.Fatalf("%s: the Document's tree differs from that of the string", when)
					}
					if stats.ThresholdStores.Load() != 0 || stats.MemoByEntry.Load() != 0 || stats.MemoTurnedDense.Load() != 0 {
						t.Fatalf("%s: the Document stored %d threshold entries and kept %d memos by entry", when, stats.ThresholdStores.Load(), stats.MemoByEntry.Load())
					}
				}
				check("first parse", text)
				// The edit ends a line in the middle with the third alternative's end, or for the grammar
				// without it makes the line fail over to its second call of w.
				line := len(tc.prefix) + 22
				at := 30*line + line - 2
				end := "?"
				if tc.prefix == "" {
					end = "!"
				}
				if err := d.Edit(at, at+1, end); err != nil {
					t.Fatal(err)
				}
				edited := text[:at] + end + text[at+1:]
				check("after the edit", edited)
				// The limit that the parse of the edited text from scratch needs is enough for the
				// Document that reparses it, and one byte less fails both alike or neither.
				scratch := func(mem uint64) error {
					fresh, err := prog.NewDocumentWith("main", edited, ParseOptions{Backend: b})
					if err != nil {
						return err
					}
					_, err = fresh.ParseWith(ParseOptions{Backend: b, Limits: runtime.Limits{Compute: runtime.Unlimited, Memory: mem}})
					return err
				}
				m := minMemory(t, scratch)
				checkMemoryThreshold(t, m, scratch)
			})
		}
	}
}
