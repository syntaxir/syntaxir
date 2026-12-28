//go:build !sxir_budget_controls_reference

package document_test

import (
	"context"
	"errors"
	"testing"

	. "syntaxir.dev/sxir/internal/runtime/engine"
	"syntaxir.dev/sxir/internal/runtime/state"
	"syntaxir.dev/sxir/pkg/runtime"
	"syntaxir.dev/sxir/pkg/runtime/value"
)

func TestBudgetDocumentDiagnosticPublication(t *testing.T) {
	prog := mustCompile(t, `rule main = "a;" @error(message="original") #recover(skip="?;")`)
	budgetDocumentVariants(t, func(t *testing.T, base ParseOptions) {
		for _, mode := range []string{"budget", "cancel", "syntax-error", "syntax-errors", "panic"} {
			t.Run(mode, func(t *testing.T) {
				d, err := prog.NewDocumentWith("main", "?;", base)
				if err != nil {
					t.Fatal(err)
				}
				warm := base
				warm.Trace = func(e TraceEvent) {
					// The strict pass exits main without recovered errors; the
					// recovery pass's exit holds the one this test enlarges.
					if e.Kind == TraceExit && e.Rule == "main" && len(e.Recovered()) > 0 {
						// The large private diagnostic makes copying span poll
						// boundaries without making the warm memo hit expensive.
						private := e.Recovered()[0]
						private.Expected = make([]string, 2048)
						for i := range private.Expected {
							private.Expected[i] = "token"
						}
						private.Messages = []string{"original"}
					}
				}
				if _, err := d.ParseWith(warm); err == nil {
					t.Fatal("missing recovered error")
				}
				before := d.Memo()
				var observed *state.Parser
				var exitSteps uint64
				publicationPolled := false
				token := new(int)
				syntaxError := &value.SyntaxError{Messages: []string{"context error"}}
				syntaxErrors := value.SyntaxErrors{syntaxError}
				ctx := &budgetContextAccessorContext{Context: context.Background(), done: make(chan struct{})}
				ctx.fn = func() error {
					// Between the passes the parser of the strict pass, observed at its exit of main,
					// has no control.
					if observed == nil || observed.Control == nil || observed.Control.Used < exitSteps+2048 {
						return nil
					}
					publicationPolled = true
					switch mode {
					case "syntax-error":
						return syntaxError
					case "syntax-errors":
						return syntaxErrors
					case "panic":
						panic(token)
					default:
						return context.Canceled
					}
				}
				o := base
				o.Limits.Compute = 1 << 20
				if mode != "budget" {
					o.Context = ctx
				}
				o.Trace = func(e TraceEvent) {
					if e.Kind == TraceExit && e.Rule == "main" {
						observed, exitSteps = state.TraceParser(e), state.TraceParser(e).Control.Used
						if mode == "budget" {
							state.TraceParser(e).Control.Limits.Compute = exitSteps + 64
						}
					}
				}
				var result value.Node
				var caught any
				func() {
					defer func() { caught = recover() }()
					result, err = d.ParseWith(o)
				}()
				if mode == "budget" {
					// The copy of the diagnostics is work of the Document that no Compute limit counts: a
					// limit that leaves 64 units after the exit of main, for a copy of 2048, does not
					// interrupt it. Interruptions of the copy are those of the context, in the other modes.
					if caught != nil || errors.Is(err, runtime.ErrLimit) || observed == nil || d.Stats().Evaluated != 0 {
						t.Fatalf("budget: the copy of the diagnostics was stopped by the limit: error=%v panic=%v", err, caught)
					}
					return
				}
				if result.IsValid() || observed == nil || d.Stats().Evaluated != 0 {
					t.Fatalf("warm interrupted publication: result=%v observed=%v stats=%+v", result, observed, d.Stats())
				}
				switch mode {
				case "budget":
					if caught != nil || !errors.Is(err, runtime.ErrLimit) {
						t.Fatalf("budget: error=%v panic=%v", err, caught)
					}
				case "syntax-error":
					if caught != nil || err != syntaxError {
						t.Fatal("context SyntaxError identity changed")
					}
				case "syntax-errors":
					got, ok := err.(value.SyntaxErrors)
					if caught != nil || !ok || len(got) != 1 || &got[0] != &syntaxErrors[0] {
						t.Fatal("context SyntaxErrors identity changed")
					}
				case "panic":
					if caught != token {
						t.Fatalf("context panic changed: %v", caught)
					}
				default:
					if caught != nil || !errors.Is(err, context.Canceled) {
						t.Fatalf("cancel: error=%v panic=%v", err, caught)
					}
				}
				if mode != "budget" && !publicationPolled {
					t.Fatal("did not interrupt during diagnostic copying")
				}
				budgetDocumentAssertAborted(t, d)
				if before == d.Memo() || observed.Control != nil {
					t.Fatal("interruption retained memo or controller")
				}
				budgetDocumentAssertRetry(t, d)
			})
		}
	})
}

func TestBudgetDocumentFatalSyntaxErrorsRemainUnchanged(t *testing.T) {
	prog := mustCompile(t, `rule main = "a"`)
	budgetDocumentVariants(t, func(t *testing.T, base ParseOptions) {
		d, err := prog.NewDocumentWith("main", "a", base)
		if err != nil {
			t.Fatal(err)
		}
		original := value.SyntaxErrors{&value.SyntaxError{Messages: []string{"context failure"}}}
		ctx := &budgetContextAccessorContext{Context: context.Background(), done: make(chan struct{})}
		o := base
		o.Context = ctx
		o.Trace = func(e TraceEvent) {
			if e.Kind == TraceEnter && e.Rule == "main" {
				ctx.fn = func() error { return original }
				state.TraceParser(e).Control.Check()
			}
		}
		n, err := d.ParseWith(o)
		got, ok := err.(value.SyntaxErrors)
		if n.IsValid() || !ok || len(got) != 1 || &got[0] != &original[0] {
			t.Fatal("fatal context error was mistaken for parser diagnostics")
		}
		budgetDocumentAssertAborted(t, d)
		budgetDocumentAssertRetry(t, d)
	})
}
