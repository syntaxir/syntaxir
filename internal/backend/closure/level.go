package closure

import (
	"fmt"

	ir "syntaxir.dev/sxir/internal/ir/core"
	"syntaxir.dev/sxir/internal/runtime/state"
)

// Levels returns the bytes of a level of the call stack of the parses that the closures built
// from mod run (state.ProgramLevelBytes), from the call graph of its Core IR: a family calls at most
// the rules that the Core IR calls, so the analysis bounds a level of either family. The closures run
// their levels on the host stack and count each as the same level on the iterative VM's stack would
// be counted.
func Levels(mod *Module) (state.LevelSizes, error) {
	m := mod.Core
	if len(m.Calls) != len(m.Rules) {
		return state.LevelSizes{}, fmt.Errorf("internal error: the call graph of the module is not set")
	}
	return state.ProgramLevelBytes(len(m.Rules), func(i int) []int { return m.Calls[i] },
		func(i int) bool { return m.Rules[i] != nil && m.Rules[i].Policy.Rec },
		func(i int) bool {
			if m.Rules[i] == nil {
				return false
			}
			_, ok := m.Rules[i].Body.(*ir.OperatorsRule)
			return ok
		})
}
