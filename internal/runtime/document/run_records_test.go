//go:build !sxir_budget_controls_reference

package document_test

import (
	"context"
	"errors"
	"runtime"
	"strings"
	"testing"

	. "syntaxir.dev/sxir/internal/runtime/engine"
	"syntaxir.dev/sxir/internal/runtime/state"
)

// observingContext calls observe at each observation of the context.
type observingContext struct {
	context.Context
	observe func() error
}

func (c observingContext) Done() <-chan struct{} { return make(chan struct{}) }
func (c observingContext) Err() error            { return c.observe() }

// The work on the record of a run between two observations of the context does not grow with the run: not while
// a first parse gathers its elements, not at the end of the run, and not when the next parse takes the
// record over. The bytes that the parse allocates show it, since each such step copies what it reads: a copy of
// the run takes 64 bytes for each element, 3.5 MB more for the longer text, and one more level of the tree a few KB.
// The end of a repetition that builds a list copies its values at once in a first parse, as in every parse, so
// that only the next parse is held to the bound then, in which a copy of the values takes 8 bytes for each. A
// repetition whose value is not used builds none.
func TestDocumentRunWorkBetweenObservations(t *testing.T) {
	if state.FlatDocumentRuns {
		t.Skip("the reference build copies the array of the elements")
	}
	const line = `

rule line = [a-z] #repeat(2) #atomic "\n"`
	t.Run("no list", func(t *testing.T) { runStretches(t, "rule main = line* $$ => 1"+line, true) })
	t.Run("list", func(t *testing.T) { runStretches(t, "rule main = line* $$"+line, false) })
}

// runStretches checks the bytes that parses of the grammar src, a repetition of lines, allocate between two
// observations of the context: those of a first parse if holdFirst, and those of the parse after an edit.
func runStretches(t *testing.T, src string, holdFirst bool) {
	prog := mustCompile(t, src)
	budgetDocumentVariants(t, func(t *testing.T, base ParseOptions) {
		measure := func(n int) (first, next uint64) {
			d, err := prog.NewDocumentWith("main", strings.Repeat("ab\n", n), base)
			if err != nil {
				t.Fatal(err)
			}
			parse := func() uint64 {
				var m runtime.MemStats
				var last, most uint64
				observe := func() error {
					runtime.ReadMemStats(&m)
					if last != 0 {
						most = max(most, m.TotalAlloc-last)
					}
					runtime.ReadMemStats(&m)
					last = m.TotalAlloc
					return nil
				}
				o := base
				o.Context = observingContext{context.Background(), observe}
				if _, err := d.ParseWith(o); err != nil {
					t.Fatal(err)
				}
				_ = observe()
				return most
			}
			first = parse()
			at := n / 2 * 3
			if err := d.Edit(at, at+1, "x"); err != nil {
				t.Fatal(err)
			}
			next = parse()
			if s := d.Stats(); s.ResumedElements < n-3 {
				t.Fatalf("resumed %d of %d elements", s.ResumedElements, n)
			}
			return first, next
		}
		first, next := measure(8000)
		longFirst, longNext := measure(64000)
		t.Logf("bytes between two observations: %d and %d in a first parse, %d and %d in the next", first, longFirst, next, longNext)
		const level = 64 << 10
		if holdFirst && longFirst > first+level || longNext > next+level {
			t.Fatalf("bytes between two observations grow with the run: %d to %d in a first parse, %d to %d in the next", first, longFirst, next, longNext)
		}
	})
}

// A parse that is canceled after it took a run over keeps no record and no memo entry, so the next parse is
// one of a new Document.
func TestDocumentCanceledTakeOverKeepsNoRecord(t *testing.T) {
	prog := mustCompile(t, `rule main = line* $$

rule line = [a-z] #repeat(2) #atomic "\n"`)
	budgetDocumentVariants(t, func(t *testing.T, base ParseOptions) {
		d, err := prog.NewDocumentWith("main", strings.Repeat("ab\n", 5000), base)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := d.Parse(); err != nil {
			t.Fatal(err)
		}
		if err := d.Edit(7500, 7501, "x"); err != nil {
			t.Fatal(err)
		}
		var running *state.Parser
		reused := 0
		o := base
		o.Trace = func(e TraceEvent) {
			if e.Rule == "main" && e.Kind == TraceEnter {
				running = state.TraceParser(e)
			}
		}
		o.Context = observingContext{context.Background(), func() error {
			if running != nil && running.Resumed > 0 {
				reused = running.Resumed
				return context.Canceled
			}
			return nil
		}}
		if _, err := d.ParseWith(o); !errors.Is(err, context.Canceled) {
			t.Fatalf("canceled parse = %v", err)
		}
		if reused == 0 || len(d.Runs()) != 0 || d.Memo().Len() != 0 {
			t.Fatalf("a parse canceled after %d reused elements kept %d records and %d memo entries", reused, len(d.Runs()), d.Memo().Len())
		}
		got, err := d.Parse()
		if want, wantErr := prog.ParseWith("main", d.Text(), base); resultJSON(got, err) != resultJSON(want, wantErr) {
			t.Fatal("the parse after a cancellation differs from a parse from scratch")
		}
		if s := d.Stats(); s.ResumedElements != 0 {
			t.Fatalf("the parse after a cancellation resumed %d elements", s.ResumedElements)
		}
	})
}

// A Document keeps nothing of what edits removed: pasting a large element into a long list and deleting it again, at
// many places, leaves the heap as it was.
func TestDocumentKeepsNoRemovedValues(t *testing.T) {
	const n, big, rounds = 8000, 4000, 60
	prog := mustCompile(t, `rule main = item* $$

rule item = "a;" / "(" x* ")"

rule x = [a-z]`)
	budgetDocumentVariants(t, func(t *testing.T, base ParseOptions) {
		d, err := prog.NewDocumentWith("main", strings.Repeat("a;", n), base)
		if err != nil {
			t.Fatal(err)
		}
		parse := func() {
			if _, err := d.Parse(); err != nil {
				t.Fatal(err)
			}
		}
		heap := func() uint64 {
			var m runtime.MemStats
			runtime.GC()
			runtime.GC()
			runtime.ReadMemStats(&m)
			return m.HeapAlloc
		}
		parse()
		pasted := "(" + strings.Repeat("x", big) + ")"
		var with, before uint64
		for round := range rounds {
			at := 2 * ((round*37%(n/32))*32 + 16)
			for _, ed := range []struct {
				end  int
				text string
			}{{at, pasted}, {at + len(pasted), ""}} {
				if err := d.Edit(at, ed.end, ed.text); err != nil {
					t.Fatal(err)
				}
				parse()
				if s := d.Stats(); s.ResumedElements < n-3 {
					t.Fatalf("resumed %d of %d elements", s.ResumedElements, n)
				}
				if round == 0 && ed.text != "" {
					with = heap()
				}
			}
			if round == 0 {
				before = heap()
			}
		}
		after := heap()
		t.Logf("live heap: %d bytes with the element, %d after the first deletion, %d after the last", with, before, after)
		// The bound is far from what a pasted element takes each time: two of them for all the rounds.
		if with <= before || after > before+2*(with-before) {
			t.Fatalf("the live heap grows from %d to %d bytes over %d pastes and deletions of an element of %d", before, after, rounds, with-before)
		}
		runtime.KeepAlive(d)
	})
}
