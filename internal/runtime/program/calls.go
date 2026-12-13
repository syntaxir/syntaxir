package program

import "syntaxir.dev/sxir/pkg/bytecode"

// ModuleCalls returns, by rule, the rules that a run of each rule of m may call: the rule of each
// CALL and CALLJUMP instruction of its Flow body, its stream body, and the bodies of the lines and
// the skip of its Operators Rule, once for each instruction, in that order. A Flow body may run any of
// its instructions, so the calls over-approximate those of a run. It is the graph on which the loader
// checks the recursive marks (bytecode.ValidateModule), which pkg/bytecode computes with its own
// copy of this walk; a test of package bytecode checks that the two agree. m must have passed the
// range checks of ValidateModule.
func ModuleCalls(m *bytecode.Module) [][]int32 {
	calls := make([][]int32, len(m.Rules))
	for i := range m.Rules {
		add := func(fl *bytecode.Flow) {
			if fl == nil {
				return
			}
			for _, in := range fl.Code {
				if c, ok := in.Imm.(bytecode.FlowCallOf); ok && in.Op.Calls() {
					calls[i] = append(calls[i], int32(c.Rule))
				}
			}
		}
		add(m.Flows[i])
		add(m.Streams[i])
		if o := m.Rules[i].OperatorsRule; o >= 0 && o < len(m.OperatorsRules) {
			p := &m.OperatorsRules[o]
			add(p.SkipFlow)
			for j := range p.Operands {
				add(p.Operands[j].Flow)
			}
			for j := range p.Prefix {
				add(p.Prefix[j].Line.Flow)
			}
			for j := range p.InfixPostfix {
				add(p.InfixPostfix[j].Line.Flow)
			}
		}
	}
	return calls
}
