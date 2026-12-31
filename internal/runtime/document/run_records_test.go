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
// The value of the repetition is not used, so that it builds no list: the end of a repetition that builds one
// copies its values at once, as in every parse.
func TestDocumentRunWorkBetweenObservations(t *testing.T) {
	if state.FlatDocumentRuns {
		t.Skip("the reference build copies the array of the elements")
	}
	prog := mustCompile(t, `rule main = line* $$ => 1

rule line = [a-z] #repeat(2) #atomic "\n"`)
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
		if longFirst > first+level || longNext > next+level {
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
