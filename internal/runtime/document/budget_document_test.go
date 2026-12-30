//go:build !sxir_budget_controls_reference

package document_test

import (
	"context"
	"errors"
	"fmt"
	"reflect"
	"strings"
	"testing"

	"syntaxir.dev/sxir/internal/runtime/document"
	. "syntaxir.dev/sxir/internal/runtime/engine"
	"syntaxir.dev/sxir/internal/runtime/state"
	"syntaxir.dev/sxir/internal/runtime/vm"
	"syntaxir.dev/sxir/pkg/runtime"
	"syntaxir.dev/sxir/pkg/runtime/input"
	"syntaxir.dev/sxir/pkg/runtime/value"
)

func TestBudgetDocumentAdmittedAbortAndRetry(t *testing.T) {
	prog := mustCompile(t, `rule main = item+ $$

rule item = "a"`)
	budgetDocumentVariants(t, func(t *testing.T, base ParseOptions) {
		for _, phase := range []string{"setup", "steps", "enter", "exit"} {
			t.Run(phase, func(t *testing.T) {
				d, err := prog.NewDocumentWith("main", "aaa", base)
				if err != nil {
					t.Fatal(err)
				}
				before, err := d.Parse()
				if err != nil {
					t.Fatal(err)
				}
				clone := before.Clone()
				oldMemo := d.Memo()
				kept := *d
				ctx, cancel := context.WithCancel(context.Background())
				defer cancel()
				o := base
				o.Context = ctx
				var saved *state.Parser
				if phase == "setup" {
					cancel()
				}
				if phase == "steps" {
					// An unedited Document reuses its result for the unit of the call of main, which a
					// limit of 1 does not exceed. An edit that keeps the text makes the parse evaluate
					// the items again, which counts more.
					if err := d.Edit(1, 2, "a"); err != nil {
						t.Fatal(err)
					}
					o.Limits.Compute = 1
				}
				if phase == "enter" || phase == "exit" {
					o.Trace = func(e TraceEvent) {
						saved = state.TraceParser(e)
						if e.Rule == "main" && ((phase == "enter" && e.Kind == TraceEnter) || (phase == "exit" && e.Kind == TraceExit)) {
							cancel()
						}
					}
				}
				n, err := d.ParseWith(o)
				want := error(context.Canceled)
				if phase == "steps" {
					want = runtime.ErrLimit
				}
				if n.IsValid() || !errors.Is(err, want) {
					t.Fatalf("node=%v error=%v", n, err)
				}
				if phase == "setup" {
					budgetDocumentAssertPreserved(t, d, kept)
				} else {
					budgetDocumentAssertAborted(t, d)
					if d.Memo() == oldMemo {
						t.Fatal("execution abort did not replace memo")
					}
				}
				if d.Text() != "aaa" {
					t.Fatal("interruption changed text")
				}
				if saved != nil && (saved.Control != nil || saved.Tr != nil || saved.Prog != nil) {
					t.Fatal("saved trace retained parser references")
				}
				budgetDocumentAssertRetry(t, d)
				if got, want := resultJSON(clone, nil), resultJSON(before.Clone(), nil); got != want {
					t.Fatalf("historical clone changed: %s != %s", got, want)
				}
			})
		}
	})
}

func TestBudgetDocumentConstruction(t *testing.T) {
	prog := mustCompile(t, `rule main = .* $$`)
	budgetDocumentVariants(t, func(t *testing.T, base ParseOptions) {
		ctx, cancel := context.WithCancel(context.Background())
		cancel()
		canceled := base
		canceled.Context = ctx
		if d, err := prog.NewDocumentWith("main", "é💡abc", canceled); d != nil || !errors.Is(err, context.Canceled) {
			t.Fatalf("canceled: document=%v error=%v", d, err)
		}
		o := base
		o.Limits = runtime.Limits{Compute: 100000}
		d, err := prog.NewDocumentWith("main", "é💡abc", o)
		if err != nil || d == nil {
			t.Fatalf("fresh construction: %v", err)
		}
		if d.Input().Control != nil {
			t.Fatal("construction control retained")
		}
		var last *state.BudgetControl
		o.Trace = func(e TraceEvent) {
			if e.Kind == TraceEnter && e.Rule == "main" {
				if state.TraceParser(e).Control == nil || state.TraceParser(e).Control == last || state.TraceParser(e).Control.Used > 1 { // at most the entry of the rule
					t.Fatal("parse inherited construction or previous counters")
				}
				last = state.TraceParser(e).Control
			}
		}
		for i := 0; i < 2; i++ {
			if n, err := d.ParseWith(o); !n.IsValid() || err != nil {
				t.Fatalf("parse %d: %v", i, err)
			}
		}
	})
}

func TestBudgetDocumentModeRejectionPreservesState(t *testing.T) {
	prog := mustCompile(t, `rule main = "a" $$`)
	budgetDocumentVariants(t, func(t *testing.T, base ParseOptions) {
		d, err := prog.NewDocumentWith("main", "a", base)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := d.Parse(); err != nil {
			t.Fatal(err)
		}
		memo, stats := d.Memo(), d.Stats()
		for _, mode := range []string{"unit", "backend", "recognize"} {
			o := base
			o.Context = &budgetContextDonePanic{Context: context.Background(), token: &budgetContextPanicToken{phase: "must not consult"}}
			switch mode {
			case "unit":
				if o.Unit == input.Bytes {
					o.Unit = input.CodePoints
				} else {
					o.Unit = input.Bytes
				}
			case "backend":
				if o.Backend == Closure {
					o.Backend = Bytecode
				} else {
					o.Backend = Closure
				}
			case "recognize":
				o.Recognize = true
			}
			if n, err := d.ParseWith(o); n.IsValid() || err == nil {
				t.Fatalf("%s: node=%v error=%v", mode, n, err)
			}
			if d.Memo() != memo || d.Stats() != stats {
				t.Fatal("mode rejection changed state")
			}
		}
		if base.Backend == Closure {
			o := base
			o.Backend = Default
			if n, err := d.ParseWith(o); !n.IsValid() || err != nil {
				t.Fatalf("same effective backend: %v", err)
			}
		}
	})
}

func TestBudgetDocumentPreRunPreservesOversizedValues(t *testing.T) {
	for _, backend := range []Backend{Bytecode, BytecodeIterative} {
		for _, unit := range []input.PositionUnit{input.Bytes, input.CodePoints} {
			prog := mustCompile(t, `rule main = "a" $$`)
			d, err := prog.NewDocumentWith("main", "a", ParseOptions{Backend: backend, Unit: unit})
			if err != nil {
				t.Fatal(err)
			}
			if _, err := d.Parse(); err != nil {
				t.Fatal(err)
			}
			// A large parse followed by a short replacement can leave this
			// cleared storage for the next parse's capacity policy to trim.
			d.SetMachine(vm.NewMachine(2048))
			before := *d
			o := d.ParseDefaults()
			o.Context = newPollingContext(2) // admission succeeds; pre-run cancels
			n, err := d.ParseWith(o)
			if n.IsValid() || !errors.Is(err, context.Canceled) {
				t.Fatalf("node=%v error=%v", n, err)
			}
			budgetDocumentAssertPreserved(t, d, before)
			if n := documentVMValues(d).Held(); n != 0 {
				t.Fatalf("%d scratch slots changed", n)
			}
			budgetDocumentAssertRetry(t, d)
		}
	}
}

func budgetDocumentAssertAborted(t *testing.T, d *document.Document) {
	t.Helper()
	if d.Memo().Len() != 0 || d.Runs() != nil || d.Kids() != nil || d.Machine() != nil || d.Input().Control != nil {
		t.Fatal("interruption retained reusable state or invocation control")
	}
}

func budgetDocumentAssertPreserved(t *testing.T, d *document.Document, before document.Document) {
	t.Helper()
	if d.Memo() != before.Memo() || fmt.Sprintf("%p", d.Runs()) != fmt.Sprintf("%p", before.Runs()) ||
		fmt.Sprintf("%p", d.Kids()) != fmt.Sprintf("%p", before.Kids()) ||
		!sameVMValues(documentVMValues(d), documentVMValues(&before)) || !reflect.DeepEqual(*d, before) {
		t.Fatal("pre-execution interruption changed Document state or retained storage")
	}
}

func budgetDocumentAssertRetry(t *testing.T, d *document.Document) {
	t.Helper()
	o := d.ParseDefaults()
	o.Context, o.Limits, o.Trace = nil, runtime.Limits{}, nil
	if got, want := resultJSON(d.ParseWith(o)), resultJSON(d.Runner().(*Program).ParseWith(d.Start(), d.Text(), o)); got != want {
		t.Fatalf("retry %s; fresh %s", got, want)
	}
}

func TestBudgetDocumentCallerPanicAtBoundaries(t *testing.T) {
	prog := mustCompile(t, `rule main = "a" $$`)
	budgetDocumentVariants(t, func(t *testing.T, base ParseOptions) {
		last := 3
		if prog.SelectBackend(base.Backend) == Closure {
			// The checks around the lazy controlled program and the one after the build of the
			// call-preserving closure family precede execution.
			last += 3
		}
		for at := 0; at <= last; at++ {
			t.Run(fmt.Sprint(at), func(t *testing.T) {
				d, err := prog.NewDocumentWith("main", "a", base)
				if err != nil {
					t.Fatal(err)
				}
				if _, err := d.Parse(); err != nil {
					t.Fatal(err)
				}
				kept := *d
				token := &budgetContextPanicToken{phase: fmt.Sprint(at)}
				o := base
				ctx := newBudgetContextErrPanic(token, at)
				ctx.armed = true
				o.Context = ctx
				if at == 0 {
					o.Context = &budgetContextDonePanic{Context: context.Background(), token: token}
				}
				var n value.Node
				got := budgetContextRecover(func() { n, err = d.ParseWith(o) })
				if got != token || n.IsValid() {
					t.Fatalf("panic=%v node=%v", got, n)
				}
				if at > 0 && ctx.calls != at {
					t.Fatalf("checkpoint calls=%d want %d", ctx.calls, at)
				}
				if at < last {
					budgetDocumentAssertPreserved(t, d, kept)
				} else {
					budgetDocumentAssertAborted(t, d)
				}
				budgetDocumentAssertRetry(t, d)
			})
		}
	})
}

func TestBudgetDocumentPreservesVMFaultAttribution(t *testing.T) {
	for _, backend := range []Backend{Bytecode, BytecodeIterative} {
		for _, unit := range []input.PositionUnit{input.Bytes, input.CodePoints} {
			prog := mustCompile(t, `rule main = "a" $$`)
			d, err := prog.NewDocumentWith("main", "a", ParseOptions{Backend: backend, Unit: unit})
			if err != nil {
				t.Fatal(err)
			}
			corruptVMLiteral(t, prog)
			n, err := d.Parse()
			if n.IsValid() || err == nil || !strings.HasPrefix(err.Error(), "invalid bytecode:") {
				t.Fatalf("%s/%s: node=%v error=%v", backend, unit, n, err)
			}
			budgetDocumentAssertAborted(t, d)
		}
	}
}

// sameVMValues reports whether a and b, views of the registers that Documents keep, are both
// missing or view the same storage.
func sameVMValues(a, b *vm.Registers) bool {
	if a == nil || b == nil {
		return a == b
	}
	return a.Same(b)
}

// turnsGrammar parses a text with stores that go in turn through three or more chunks of the memo's slots, in
// descending order in each: walk comes back from the end of the text, and at each step looks ahead to marks
// that lie more than a chunk and more than two chunks further on, at positions that no other rule stores at.
const turnsGrammar = `rule main = &walk .* #atomic $$
rule walk = &(step walk) &(. #repeat(2101) mark) &(. #repeat(4202) mark) &(. #repeat(6305) mark) step / step / mark
rule step = . #repeat(64) #atomic
rule mark = m:"a"`

// TestDocumentStopsBetweenStores checks that a parse that stops while its stores go through the chunks of the
// slots, by a limit, a canceled context or a panic, leaves an empty memo that counts no bytes, and that the
// next parse fills it as the first parse of another Document does, also when edits follow the stop at once.
func TestDocumentStopsBetweenStores(t *testing.T) {
	prog := mustCompile(t, turnsGrammar)
	text := strings.Repeat("a", 12_000)
	budgetDocumentVariants(t, func(t *testing.T, o ParseOptions) {
		o.Limits = runtime.Limits{Depth: 100_000}
		open := func() *document.Document {
			d, err := prog.NewDocumentWith("main", text, o)
			if err != nil {
				t.Fatal(err)
			}
			return d
		}
		var units uint64
		counted := o
		counted.ComputeReport = &units
		fresh := open()
		want := resultJSON(fresh.ParseWith(counted))
		slots, entries := fresh.Memo().SlotStorage(), fresh.Memo().Len()
		if fresh.Memo().Len() < 500 || units == 0 {
			t.Fatalf("%d entries, %d units: the grammar does not store", fresh.Memo().Len(), units)
		}
		d := open()
		after := func(when string) {
			t.Helper()
			if n, b := d.Memo().Len(), d.Memo().SlotStorage(); n != 0 || b != 0 {
				t.Fatalf("%s: the memo keeps %d entries and %d bytes of slots", when, n, b)
			}
			if got := resultJSON(d.ParseWith(o)); got != want {
				t.Fatalf("%s: the next parse gives another result", when)
			}
			if n, b := d.Memo().Len(), d.Memo().SlotStorage(); n != entries || b != slots {
				t.Fatalf("%s: after the next parse %d entries and %d bytes of slots, want %d and %d", when, n, b, entries, slots)
			}
			d.ResetHistory()
		}
		// edited edits the text right after a parse that stopped, at places where its chunks were open, and
		// again after a complete parse. Each parse gives what a new Document of the text gives, and the first
		// stores as much.
		edited := func(when string) {
			t.Helper()
			for _, ed := range []struct {
				start, end int
				text       string
			}{{11_900, 11_900, "a"}, {4_000, 9_000, "aba"}, {0, 1, ""}} {
				if err := d.Edit(ed.start, ed.end, ed.text); err != nil {
					t.Fatal(err)
				}
			}
			for _, step := range []string{"edits", "a parse and an edit"} {
				other, err := prog.NewDocumentWith("main", d.Text(), o)
				if err != nil {
					t.Fatal(err)
				}
				want := resultJSON(other.ParseWith(o))
				if got := resultJSON(d.ParseWith(o)); got != want {
					t.Fatalf("%s: the parse after %s gives another result than a new Document", when, step)
				}
				if step != "edits" {
					break
				}
				if n, b, m, c := d.Memo().Len(), d.Memo().SlotStorage(), other.Memo().Len(), other.Memo().SlotStorage(); n != m || b != c {
					t.Fatalf("%s: the parse after %s keeps %d entries and %d bytes of slots, want %d and %d", when, step, n, b, m, c)
				}
				if err := d.Edit(3_000, 3_001, "ba"); err != nil {
					t.Fatal(err)
				}
			}
			d = open()
		}
		// stopAt calls stop at the return of a mark, with the slots of its stores in the memo.
		stopAt := func(marks int, stop func()) func(TraceEvent) {
			return func(e TraceEvent) {
				if e.Kind != TraceExit || e.Rule != "mark" {
					return
				}
				if marks--; marks == 0 {
					if state.TraceParser(e).Memo.SlotStorage() == 0 {
						t.Error("the parse stops before its stores")
					}
					stop()
				}
			}
		}
		for _, share := range []uint64{1, 3} {
			for _, stop := range []struct {
				name string
				run  func()
			}{
				{fmt.Sprintf("stopped after %d of 4 parts of the units", share), func() {
					limited := o
					limited.Limits.Compute = units / 4 * share
					if _, err := d.ParseWith(limited); err == nil {
						t.Fatalf("a parse within %d of %d units did not stop", limited.Limits.Compute, units)
					}
				}},
				{fmt.Sprintf("canceled at mark %d", 100*share), func() {
					ctx, cancel := context.WithCancel(context.Background())
					defer cancel()
					canceled := o
					canceled.Context, canceled.Trace = ctx, stopAt(100*int(share), cancel)
					if _, err := d.ParseWith(canceled); !errors.Is(err, context.Canceled) {
						t.Fatalf("canceled parse: %v", err)
					}
				}},
				{fmt.Sprintf("panic at mark %d", 100*share), func() {
					defer func() {
						if x := recover(); x != "stop" {
							t.Fatalf("panic = %v", x)
						}
					}()
					panics := o
					panics.Trace = stopAt(100*int(share), func() { panic("stop") })
					_, _ = d.ParseWith(panics)
				}},
			} {
				stop.run()
				after(stop.name)
				stop.run()
				edited(stop.name)
			}
		}
	})
}
