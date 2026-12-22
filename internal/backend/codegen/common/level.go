package common

import (
	"fmt"

	"syntaxir.dev/sxir/internal/ir/core"
	"syntaxir.dev/sxir/internal/runtime/limits"
)

// LevelCalls returns the most calls that a level of the call stack of a parse with the rules of m
// holds (LevelBytes, counting one for each call). A generated Go parser counts a level of its call
// stack by the memory limit as this many calls, each as the most that one call holds on its backend.
func LevelCalls(m *core.Module) (int, error) {
	n, err := LevelBytes(m, func(int) uint64 { return 1 })
	return int(n), err
}

// LevelBytes returns the most that a level of the call stack of a parse with the rules of m holds
// (limits.LevelBytes), where a call of the rule i holds size(i): the call of a rule that starts a level,
// a rule on a cycle of calls or an Operators Rule, and the calls from it through rules that start none.
// A level of an Operators Rule within one activation (an operand nested in an operator) holds at most
// what the entry of the rule does.
func LevelBytes(m *core.Module, size func(i int) uint64) (uint64, error) {
	if len(m.Calls) != len(m.Rules) {
		return 0, fmt.Errorf("internal error: the call graph of the module is not set")
	}
	n, ok := limits.LevelBytes(len(m.Rules), func(i int) []int { return m.Calls[i] }, func(i int) bool {
		r := m.Rules[i]
		if r == nil {
			return false
		}
		_, ops := r.Body.(*core.OperatorsRule)
		return r.Policy.Rec || ops
	}, size)
	if !ok {
		return 0, fmt.Errorf("internal error: rules off every cycle of calls call each other in a cycle")
	}
	return n, nil
}
