package print_test

import (
	"strings"
	"testing"

	"syntaxir.dev/sxir/internal/testing/codegentest"
	"syntaxir.dev/sxir/internal/testing/mutanttest"
)

// earlyStops runs the early stops and requires a report of each of them at each size.
func earlyStops(t *testing.T, typed bool) (passed bool, out string) {
	t.Helper()
	passed, out = codegentest.EarlyStopCheck(t, typed)
	for _, p := range codegentest.EarlyStops {
		if got := strings.Count(out, "early stops "+p.Name+" n="); got != len(codegentest.EarlyStopSizes) {
			t.Fatalf("%d reports of %s, want %d:\n%s", got, p.Name, len(codegentest.EarlyStopSizes), out)
		}
	}
	return passed, out
}

// TestEarlyStopsCopyNothing checks that a loop or a cast in a predicate that ends at the first element does not copy the
// shared list that it reads, in the Node library and in the typed library.
func TestEarlyStopsCopyNothing(t *testing.T) {
	t.Parallel()
	for _, typed := range []bool{false, true} {
		if passed, out := earlyStops(t, typed); !passed {
			t.Errorf("typed %v: a read that ends early copies its list:\n%s", typed, out)
		} else {
			t.Log(out)
		}
	}
}

// The files that TestEarlyStopsControl edits, and the start of the read of the elements in ActionElemsConform.
const (
	earlyStopView  = "pkg/runtime/libgo/action_view.go"
	earlyStopExec  = "pkg/runtime/libgo/action_exec.go"
	earlyStopElems = "\t\treturn true\n\t}\n\titems, flat := "
)

// TestEarlyStopsControl checks that TestEarlyStopsCopyNothing is not vacuous: it fails for the loops if they gather the
// elements of a shared list first, and for the cast if the check of the types does.
func TestEarlyStopsControl(t *testing.T) {
	loops := []string{"foldl", "foldr", "filter", "map"}
	for _, c := range []struct {
		name  string
		typed bool
		edit  mutanttest.Edit
		want  []string
	}{
		{"node loops", false, mutanttest.Edit{File: earlyStopView, Old: "if n, ok := x.(*valueimpl.Node); ok {", New: "if n, ok := x.(*valueimpl.Node); ok && fn == \"\" {"}, loops},
		{"node cast", false, mutanttest.Edit{File: earlyStopExec, Old: earlyStopElems + "valFlat(n)", New: earlyStopElems + "p.nodeElems(n), true"}, []string{"cast"}},
		{"typed loops", true, mutanttest.Edit{File: earlyStopView, Old: "if r, ok := x.(*TRun); ok {", New: "if r, ok := x.(*TRun); ok && fn == \"\" {"}, loops},
		{"typed cast", true, mutanttest.Edit{File: earlyStopExec, Old: earlyStopElems + "tvalFlat(n)", New: earlyStopElems + "n.TKids(), true"}, []string{"cast"}},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Setenv(codegentest.GoLibPatchEnv, codegentest.LibEditSpec(c.edit))
			passed, out := earlyStops(t, c.typed)
			if passed {
				t.Fatalf("the check passed:\n%s", out)
			}
			for _, name := range c.want {
				if !strings.Contains(out, "early stop "+name+" n=") {
					t.Errorf("%s does not fail:\n%s", name, out)
				}
			}
		})
	}
}
