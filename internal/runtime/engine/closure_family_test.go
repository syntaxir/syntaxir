//go:build !sxir_budget_controls_reference

package engine

import (
	"context"
	"errors"
	"fmt"
	"io"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"
	"weak"

	"syntaxir.dev/sxir/internal/backend/closure"
	"syntaxir.dev/sxir/internal/driver/checked"
	"syntaxir.dev/sxir/internal/frontend"
	checkpkg "syntaxir.dev/sxir/internal/frontend/check"
	"syntaxir.dev/sxir/internal/ir/code"
	ir "syntaxir.dev/sxir/internal/ir/core"
	"syntaxir.dev/sxir/internal/pass"
	"syntaxir.dev/sxir/internal/runtime/state"
	"syntaxir.dev/sxir/internal/testing/codegentest"
	sxirruntime "syntaxir.dev/sxir/pkg/runtime"
	sxirinput "syntaxir.dev/sxir/pkg/runtime/input"
	"syntaxir.dev/sxir/pkg/runtime/value"
)

// parseInFamily parses input with the start rule main of prog on the backend b in the family f,
// with no tracer, and returns the result as ResultJSON and the parse statistics.
func parseInFamily(prog *Program, b Backend, input string, unit sxirinput.PositionUnit, f state.Family) (string, sxirruntime.ParseStats) {
	p := state.AcquirePooledParser(&prog.sharedProgram)
	defer p.ReleaseBatchScratch()
	p.Input = state.NewControlledTextInput(input, unit, true, p.Scratch, nil)
	p.MaxDepth = DefaultMaxDepth
	p.Expectations = true
	p.DeferMemo = true
	p.NoPlain = f == state.CallPreserving
	n, err := prog.Run(p, b, "main")
	return codegentest.ResultJSON(value.NodeOf(n, p.Input.Positions()), err), p.ReportedStats()
}

// TestClosureFamiliesMatchOnCorpus checks that the two closure families give the same results,
// errors, expectations, recovered errors, positions and statistics on every grammar and input of
// the corpus, when no tracer observes the calls, but for evaluations, of which the inlined family
// may make fewer (fewerEvaluations).
func TestClosureFamiliesMatchOnCorpus(t *testing.T) {
	t.Parallel()
	for _, c := range codegentest.GenCorpus(t) {
		t.Run(c.Name, func(t *testing.T) {
			for _, o := range []checkpkg.Options{{}, {DisableMemo: true}} {
				prog := mustCompile(t, c.Src, o)
				for _, in := range c.Inputs {
					for _, u := range []sxirinput.PositionUnit{sxirinput.CodePoints, sxirinput.Bytes} {
						a, as := parseInFamily(prog, Closure, in, u, state.Inlined)
						b, bs := parseInFamily(prog, Closure, in, u, state.CallPreserving)
						if a != b || !fewerEvaluations(as, bs) {
							t.Errorf("memo off=%t input %q (%v): families differ\n inlined         %s %+v\n call-preserving %s %+v", o.DisableMemo, in, u, a, as, b, bs)
						}
					}
				}
			}
		})
	}
}

// TestClosureFamiliesBuiltOnFirstUse checks that a program builds each closure family only when a
// parse first runs it: ordinary parses the inlined one, traced and Document parses the
// call-preserving one, and that the families run distinct rules.
func TestClosureFamiliesBuiltOnFirstUse(t *testing.T) {
	t.Parallel()
	const src = "rule main = item* $$\nrule item = \"a\""
	// A parse under budget limits (the default ones too) runs the metered program that the program
	// builds for them (prepareControlledProgram), so a family counts as built in either.
	built := func(prog *Program) [2]bool {
		var got [2]bool
		for _, q := range []*Program{prog, prog.budgetProgram} {
			if q != nil {
				got[0] = got[0] || q.families[state.Inlined].rules != nil
				got[1] = got[1] || q.families[state.CallPreserving].rules != nil
			}
		}
		return got
	}
	prog := mustCompile(t, src)
	if got := built(prog); got != [2]bool{} {
		t.Fatalf("after Compile: built %v, want none", got)
	}
	if _, err := prog.Parse("main", "aa"); err != nil {
		t.Fatal(err)
	}
	if got := built(prog); got != [2]bool{true, false} {
		t.Fatalf("after a parse: built %v, want the inlined family", got)
	}
	if _, err := prog.ParseWith("main", "aa", ParseOptions{Trace: func(TraceEvent) {}}); err != nil {
		t.Fatal(err)
	}
	if got := built(prog); got != [2]bool{true, true} {
		t.Fatalf("after a traced parse: built %v, want both families", got)
	}
	a, err := prog.rule(Closure, "item", state.Inlined, nil)
	if err != nil {
		t.Fatal(err)
	}
	b, err := prog.rule(Closure, "item", state.CallPreserving, nil)
	if err != nil {
		t.Fatal(err)
	}
	if a == b || a.ID != b.ID {
		t.Fatalf("item: inlined %p (ID %d), call-preserving %p (ID %d)", a, a.ID, b, b.ID)
	}

	doc := mustCompile(t, src)
	d, err := doc.NewDocument("main", "aa")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := d.Parse(); err != nil {
		t.Fatal(err)
	}
	if got := built(doc); got != [2]bool{false, true} {
		t.Fatalf("after a Document parse: built %v, want the call-preserving family", got)
	}

	stream := mustCompile(t, codegentest.Records)
	if err := stream.ParseStreamWith("main", strings.NewReader("#records\na=1\n"), func(value.Node) error { return nil }, ParseOptions{Trace: func(TraceEvent) {}}); err != nil && err != io.EOF {
		t.Fatal(err)
	}
	if got := built(stream); got != [2]bool{false, true} {
		t.Fatalf("after a traced stream parse: built %v, want the call-preserving family", got)
	}
}

// TestClosureFamiliesLeaveModuleUnchanged checks that building the closures of both families only
// reads the Core IR and Action modules that they share: the modules print the same, the Core module
// with its attributes, before and after the builds of every grammar of the corpus.
func TestClosureFamiliesLeaveModuleUnchanged(t *testing.T) {
	t.Parallel()
	for _, c := range codegentest.GenCorpus(t) {
		t.Run(c.Name, func(t *testing.T) {
			sp := mustCompile(t, c.Src).Static()
			m, err := buildClosureCore(sp)
			if err != nil {
				t.Fatal(err)
			}
			print := func() string { return ir.Print(m.Core, true) + code.String(m.Actions.Module()) }
			before := print()
			for _, f := range []state.Family{state.Inlined, state.CallPreserving} {
				if _, err := closure.Build(sp.Runtime(), sp.Checker(), m, f); err != nil {
					t.Fatal(err)
				}
				if after := print(); after != before {
					t.Fatalf("family %d: the build changed the module:\n%s\nbefore:\n%s", f, after, before)
				}
			}
		})
	}
}

// TestClosureFamiliesBuildConcurrently builds both families of each corpus grammar from one module
// at once, as two parses of different families may. Build only reads the module; under the race
// detector a write to it, also to a part that Print does not show, fails this test.
func TestClosureFamiliesBuildConcurrently(t *testing.T) {
	t.Parallel()
	for _, c := range codegentest.GenCorpus(t) {
		t.Run(c.Name, func(t *testing.T) {
			sp := mustCompile(t, c.Src).Static()
			m, err := buildClosureCore(sp)
			if err != nil {
				t.Fatal(err)
			}
			var wg sync.WaitGroup
			errs := make([]error, 4)
			for i := range errs {
				wg.Go(func() {
					_, errs[i] = closure.Build(sp.Runtime(), sp.Checker(), m, state.Family(i/2))
				})
			}
			wg.Wait()
			for i, err := range errs {
				if err != nil {
					t.Errorf("build %d: %v", i, err)
				}
			}
		})
	}
}

// TestClosureFamilyBuildPanicIsAnError checks that a family whose build panicked reports an error
// on later use instead of running no rules.
func TestClosureFamilyBuildPanicIsAnError(t *testing.T) {
	t.Parallel()
	prog := mustCompile(t, `rule main = "a" $$`)
	prog.src = panickingFamily{prog.src}
	func() {
		defer func() {
			if recover() == nil {
				t.Fatal("the first use did not panic")
			}
		}()
		_, _ = prog.familyRules(state.Inlined, nil)
	}()
	if _, err := prog.familyRules(state.Inlined, nil); err == nil || !strings.Contains(err.Error(), "was not built") {
		t.Fatalf("err = %v, want the family not built", err)
	}
	if r, err := prog.rule(Closure, "main", state.Inlined, nil); err == nil {
		t.Fatalf("the start rule %v of a family that was not built", r)
	}
}

// TestClosureFamiliesReleaseTheCoreIR checks that a program builds its Core IR with the first
// closure family, keeps it until both families are built, and that nothing retains the module
// after that.
func TestClosureFamiliesReleaseTheCoreIR(t *testing.T) {
	prog := mustCompile(t, `rule main = item+ $$
rule item = "a" / "b"`)
	if prog.core.m != nil {
		t.Fatal("Compile built the Core IR before a family needed it")
	}
	if _, err := prog.familyRules(state.Inlined, nil); err != nil {
		t.Fatal(err)
	}
	if prog.core.m == nil {
		t.Fatal("the first family did not build the Core IR")
	}
	module := weak.Make(prog.core.m.(*closure.Module))
	if prog.core.m == nil {
		t.Fatal("the Core IR was dropped while the call-preserving family was not built")
	}
	if _, err := prog.familyRules(state.CallPreserving, nil); err != nil {
		t.Fatal(err)
	}
	if prog.core.m != nil {
		t.Fatal("the Core IR is kept after both families were built")
	}
	runtime.GC()
	if module.Value() != nil {
		t.Fatal("the Core IR is still reachable after both families were built")
	}
	for _, f := range []state.Family{state.Inlined, state.CallPreserving} {
		if _, err := prog.rule(Closure, "main", f, nil); err != nil {
			t.Errorf("family %d after the release: %v", f, err)
		}
	}
	runtime.KeepAlive(prog)
}

// TestMeteredProgramSharesTheCoreIR checks that the metered program of a program runs the same
// static program and builds its closure families from the same Core IR, which stays until the
// families of both programs are built, and that a metered program made after the release builds
// the Core IR again.
func TestMeteredProgramSharesTheCoreIR(t *testing.T) {
	if !state.BudgetControlsEnabled {
		t.Skip("budget controls are unavailable in the reference build")
	}
	const src = "rule main = item+ $$\nrule item = \"a\" / \"b\""
	prog := mustCompile(t, src)
	metered := prog.meteredProgram()
	if metered.Static() != prog.Static() || metered.core != prog.core {
		t.Fatal("the metered program does not share the static program and the Core IR")
	}
	var m *closure.Module
	for _, q := range []*Program{prog, metered} {
		for _, f := range []state.Family{state.Inlined, state.CallPreserving} {
			if m == nil {
				if _, err := q.familyRules(f, nil); err != nil {
					t.Fatal(err)
				}
				m = prog.core.m.(*closure.Module)
				continue
			}
			if q == metered && f == state.CallPreserving {
				if prog.core.m != m {
					t.Fatal("the Core IR was dropped or built again while a family was not built")
				}
			}
			if _, err := q.familyRules(f, nil); err != nil {
				t.Fatal(err)
			}
		}
	}
	if prog.core.m != nil {
		t.Fatal("the Core IR is kept after the families of both programs were built")
	}
	if a, b := prog.families[state.Inlined].rules, metered.families[state.Inlined].rules; len(a) == 0 || &a[0] == &b[0] {
		t.Fatal("the metered program runs the rules of the plain one")
	}

	late := mustCompile(t, src)
	for _, f := range []state.Family{state.Inlined, state.CallPreserving} {
		if _, err := late.familyRules(f, nil); err != nil {
			t.Fatal(err)
		}
	}
	lateMetered := late.meteredProgram()
	if _, err := lateMetered.familyRules(state.Inlined, nil); err != nil {
		t.Fatal(err)
	}
	if late.core.m == nil {
		t.Fatal("the metered program made after the release did not build the Core IR again")
	}
	if _, err := lateMetered.ParseWith("main", "ab", ParseOptions{Backend: Closure}); err != nil {
		t.Fatal(err)
	}
}

// buildClosureCore builds the module of the program prog for the closures, as the parse that first
// needs a family does (checked.Source.Core).
func buildClosureCore(prog *frontend.Result) (*closure.Module, error) {
	m, err := checked.Of(prog, pass.Settings{}).Core(nil)
	if err != nil {
		return nil, err
	}
	return m.(*closure.Module), nil
}

// inCoreBuild reports whether the calling goroutine is inside the build of the Core IR of the
// closures (checked.Source.Core).
func inCoreBuild() bool {
	buf := make([]byte, 64<<10)
	return strings.Contains(string(buf[:runtime.Stack(buf, false)]), "/internal/driver/checked.(*Source).Core(")
}

// buildHookContext is a live context whose Err calls hook when it is called from inside the build
// of the Core IR (inCoreBuild) and returns hook's error; elsewhere it returns nil. calls counts the
// calls of hook. It is for one goroutine at a time: a parse that uses it must not run concurrently
// with another parse that uses it.
type buildHookContext struct {
	context.Context
	hook  func() error
	calls int
}

func (c *buildHookContext) Err() error {
	if !inCoreBuild() {
		return nil
	}
	c.calls++
	return c.hook()
}

// closureCoreGrammar is a grammar whose Core IR build polls its context more than once.
func closureCoreGrammar() string {
	var src strings.Builder
	src.WriteString("rule main = (")
	for i := range 40 {
		if i > 0 {
			src.WriteString(" / ")
		}
		fmt.Fprintf(&src, "r%d", i)
	}
	src.WriteString(")+ $$\n")
	for i := range 40 {
		fmt.Fprintf(&src, "rule r%d = \"k%d\" [a-z]* (\",\" / \";\")?\n", i, i)
	}
	return src.String()
}

// TestClosureCoreBuildObservesTheParseContext checks that the parse that first needs a closure
// family interrupts the build of the Core IR when its context ends, reports the context's error,
// and leaves the family and the Core IR unbuilt for the next parse, which builds them.
func TestClosureCoreBuildObservesTheParseContext(t *testing.T) {
	prog := mustCompile(t, closureCoreGrammar())
	base, stop := context.WithCancel(context.Background())
	defer stop()
	ctx := &buildHookContext{Context: base, hook: func() error { return context.Canceled }}
	if _, err := prog.ParseWith("main", "k1ab,k7", ParseOptions{Context: ctx}); !errors.Is(err, context.Canceled) {
		t.Fatalf("err = %v, want the context's error", err)
	}
	if ctx.calls != 1 {
		t.Fatalf("%d checks inside the Core IR build saw the context ended, want 1", ctx.calls)
	}
	metered := prog.budgetProgram
	if metered == nil || metered.families[state.Inlined].built.Load() || prog.core.m != nil {
		t.Fatal("a cancelled build left a family or the Core IR built")
	}
	if want := 2 * len(prog.families); prog.core.pending != want {
		t.Fatalf("pending = %d after a cancelled build, want %d", prog.core.pending, want)
	}
	if n, err := prog.ParseWith("main", "k1ab,k7", ParseOptions{Context: base}); !n.IsValid() || err != nil {
		t.Fatalf("the parse after the cancelled one: node=%v err=%v", n, err)
	}
	for _, q := range []*Program{prog, metered} {
		for f := range q.families {
			if _, err := q.familyRules(state.Family(f), nil); err != nil {
				t.Fatal(err)
			}
		}
	}
	if prog.core.m != nil || prog.core.pending != 0 {
		t.Fatalf("after every family: Core IR held %v, pending %d", prog.core.m != nil, prog.core.pending)
	}
}

// TestClosureCoreBuildAllowsReentrantContexts checks that a context method called during the build
// of the Core IR may parse on the same program, in the metered and in the plain families, without
// deadlocking the build, and that both parses succeed.
func TestClosureCoreBuildAllowsReentrantContexts(t *testing.T) {
	prog := mustCompile(t, closureCoreGrammar())
	base, stop := context.WithCancel(context.Background())
	defer stop()
	var nested []error
	ctx := &buildHookContext{Context: base}
	ctx.hook = func() error {
		if ctx.calls == 1 {
			for _, o := range []ParseOptions{{Context: base}, {Limits: sxirruntime.Limits{Compute: sxirruntime.Unlimited}}} {
				_, err := prog.ParseWith("main", "k3x;k9", o)
				nested = append(nested, err)
			}
		}
		return nil
	}
	done := make(chan error, 1)
	go func() {
		_, err := prog.ParseWith("main", "k1ab,k7", ParseOptions{Context: ctx})
		done <- err
	}()
	select {
	case err := <-done:
		if err != nil {
			t.Fatalf("the parse whose context reentered: %v", err)
		}
	case <-time.After(time.Minute):
		t.Fatal("a parse from a context method during the Core IR build deadlocked")
	}
	if len(nested) != 2 || nested[0] != nil || nested[1] != nil {
		t.Fatalf("the nested parses: %v", nested)
	}
}

// TestClosureCoreBuildContextPanic checks that a panic of a context method during the build of the
// Core IR reaches the caller as its own value and leaves the family unbuilt, so that a later parse
// with a well-behaved context builds it.
func TestClosureCoreBuildContextPanic(t *testing.T) {
	prog := mustCompile(t, closureCoreGrammar())
	base, stop := context.WithCancel(context.Background())
	defer stop()
	ctx := &buildHookContext{Context: base, hook: func() error { panic("context failed") }}
	func() {
		defer func() {
			if x := recover(); x != "context failed" {
				t.Fatalf("recovered %#v, want the context's own panic value", x)
			}
		}()
		_, _ = prog.ParseWith("main", "k1ab,k7", ParseOptions{Context: ctx})
	}()
	metered := prog.budgetProgram
	if metered == nil || metered.families[state.Inlined].built.Load() || prog.core.m != nil {
		t.Fatal("a build interrupted by a context panic left a family or the Core IR built")
	}
	if want := 2 * len(prog.families); prog.core.pending != want {
		t.Fatalf("pending = %d after a context panic, want %d", prog.core.pending, want)
	}
	if n, err := prog.ParseWith("main", "k1ab,k7", ParseOptions{Context: base}); !n.IsValid() || err != nil {
		t.Fatalf("the parse after the context panic: node=%v err=%v", n, err)
	}
}

// TestClosureCoreBuildPanicIsAnError checks that a panic of the Core IR build that is not the
// context's reaches the first parse and makes the family report an internal error on later use, as a
// panic of the closures' build does, and that the family counts as returned.
func TestClosureCoreBuildPanicIsAnError(t *testing.T) {
	t.Parallel()
	prog := mustCompile(t, `rule main = "a" $$`)
	// A rule list with a nil rule makes the Core IR builder panic (frontend.Result.CoreInput).
	prog.Static().RuleList = append(prog.Static().RuleList, nil)
	func() {
		defer func() {
			if recover() == nil {
				t.Fatal("the first use did not panic")
			}
		}()
		_, _ = prog.familyRules(state.Inlined, nil)
	}()
	if _, err := prog.familyRules(state.Inlined, nil); err == nil || !strings.Contains(err.Error(), "was not built") {
		t.Fatalf("err = %v, want the family not built", err)
	}
	if want := len(prog.families) - 1; prog.core.pending != want {
		t.Fatalf("pending = %d, want %d", prog.core.pending, want)
	}
}

// panickingFamily is a Source whose builds of closure families panic.
type panickingFamily struct{ Source }

func (panickingFamily) Family(any, state.Family) ([]*state.Rule, error) {
	panic("build failed")
}
