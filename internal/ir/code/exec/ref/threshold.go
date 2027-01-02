package ref

import (
	"syntaxir.dev/sxir/internal/ir/code"
	"syntaxir.dev/sxir/internal/ir/code/exec/prim"
)

// The reference model of the threshold policy (component threshold): the evaluation of a threshold rule
// in progress and the start table (spec/runtime/parsing.md, Evaluations of Rules).

// ThresholdUnits is T: an evaluation of a threshold rule is long when a repetition without an upper
// bound that consumed input, the skip of a #recover that consumed input, an operand or the application of an
// operator part ends this many position units past its start or later.
const ThresholdUnits = prim.ThresholdUnits

// thrState is the state of the component threshold.
type thrState struct {
	// limit is the first position at which the evaluation in progress is long; long, whether it is.
	limit int64
	long  bool
	// marked are the positions of the start table that are set.
	marked map[int64]bool
}

// allowsThr reports whether a call of an operation of the threshold policy meets its precondition.
func (m *Model) allowsThr(o *code.Op, args []any) (allowed, ok bool) {
	switch o.Name {
	case "thr.mark", "thr.marked", "thr.far":
		return args[0].(int64) >= 0, true
	}
	return false, false
}

// callThr runs an operation of the threshold policy, and reports false for any other.
func (m *Model) callThr(o *code.Op, args []any) ([]any, bool) {
	switch o.Name {
	case "thr.enter":
		m.thr.limit, m.thr.long = args[1].(int64)+ThresholdUnits, m.spec(args[0].(RuleRef).Index).StoreAll
		return nil, true
	case "thr.reach":
		m.reach(args[0].(int64))
		return nil, true
	case "thr.long":
		return []any{m.thr.long}, true
	case "thr.far":
		return []any{m.regs["pos"].(int64)-args[0].(int64) >= ThresholdUnits}, true
	case "thr.marked":
		return []any{m.thr.marked[args[0].(int64)]}, true
	case "thr.mark":
		if m.thr.marked == nil {
			m.thr.marked = map[int64]bool{}
		}
		m.thr.marked[args[0].(int64)] = true
		return nil, true
	}
	return nil, false
}

// reach is thr.reach: a repetition that consumed n units stopped at the position.
func (m *Model) reach(n int64) {
	if n > 0 && m.regs["pos"].(int64) >= m.thr.limit {
		m.thr.long = true
	}
}
