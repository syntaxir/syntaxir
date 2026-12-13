package checked

import (
	"testing"

	"syntaxir.dev/sxir/internal/backend/closure"
	"syntaxir.dev/sxir/internal/frontend/check"
	ir "syntaxir.dev/sxir/internal/ir/core"
	"syntaxir.dev/sxir/internal/pass"
	"syntaxir.dev/sxir/internal/runtime/limits"
	"syntaxir.dev/sxir/internal/runtime/program"
	"syntaxir.dev/sxir/internal/testing/codegentest"
	"syntaxir.dev/sxir/internal/testing/compiletest"
	"syntaxir.dev/sxir/pkg/bytecode"
)

// TestLevelGraphsAgree checks that the two call graphs from which the engine bounds a level of the
// call stack, the Core IR's for the closures (closure.Levels) and the bytecode module's for the VMs
// (program.ModuleCalls), have one level structure for the corpus grammars: the same rules start a
// level, and a level holds the same number of calls at most, in the module of the ordinary parses and
// in that of the Documents. The sizes of a call differ by backend; the structure does not.
func TestLevelGraphsAgree(t *testing.T) {
	t.Parallel()
	levels := 0
	for _, c := range codegentest.GenCorpus(t) {
		s := Of(compiletest.Program(t, c.Src, check.Options{SourceInfo: true}), pass.Settings{})
		core, err := s.Core(nil)
		if err != nil {
			t.Fatalf("%s: %v", c.Name, err)
		}
		cm := core.(*closure.Module).Core
		coreStarts := func(i int) bool {
			r := cm.Rules[i]
			if r == nil {
				return false
			}
			_, ops := r.Body.(*ir.OperatorsRule)
			return r.Policy.Rec || ops
		}
		want, ok := limits.LevelBytes(len(cm.Rules), func(i int) []int { return cm.Calls[i] }, coreStarts, func(int) uint64 { return 1 })
		if !ok {
			t.Fatalf("%s: the Core IR's graph has no bound", c.Name)
		}
		for _, build := range []func() (*bytecode.Module, error){s.Module, s.DocumentModule} {
			m, err := build()
			if err != nil {
				t.Fatalf("%s: %v", c.Name, err)
			}
			if len(m.Rules) != len(cm.Rules) {
				t.Fatalf("%s: %d rules in the module, %d in the Core IR", c.Name, len(m.Rules), len(cm.Rules))
			}
			starts := func(i int) bool { return m.Rules[i].Rec || m.Rules[i].OperatorsRule >= 0 }
			for i := range m.Rules {
				if starts(i) != coreStarts(i) {
					t.Errorf("%s: rule %d starts a level in one graph only (module %v)", c.Name, i, starts(i))
				}
			}
			calls := program.ModuleCalls(m)
			got, ok := limits.LevelBytes(len(m.Rules), func(i int) []int32 { return calls[i] }, starts, func(int) uint64 { return 1 })
			if !ok || got != want {
				t.Errorf("%s: a level holds %d calls in the module (bounded %v), %d in the Core IR", c.Name, got, ok, want)
			}
			if want > 0 {
				levels++
			}
		}
	}
	if levels == 0 {
		t.Fatal("no grammar of the corpus has a level")
	}
}
