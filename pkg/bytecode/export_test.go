package bytecode

import (
	"fmt"
	"slices"
)

// MaxMarkChanges is the bound on the changes of one state in the check of the marks.
const MaxMarkChanges = maxMarkChanges

// MarkWork is the work of the check of the marks of a body: the instructions visited, the registers in
// the states that they passed on, the most changes of one state by paths that jump back, and the states
// that the check gave up on.
type MarkWork struct{ Visits, Nodes, Changes, Widened int }

func markWork(f *Flow, end markEnd) (MarkWork, error) {
	c := newMarkCheck(f, end)
	err := c.run()
	return MarkWork{Visits: c.visits, Nodes: c.nodes, Changes: slices.Max(c.changes), Widened: c.widened}, err
}

// CheckMarks checks the marks of the body f of a rule that has no value shape.
func CheckMarks(f *Flow) (MarkWork, error) { return markWork(f, markEnd{}) }

// CheckModuleMarks checks the marks of every body of m, as ValidateModule does, and calls visit with the
// work on each.
func CheckModuleMarks(m *Module, visit func(name string, f *Flow, w MarkWork, err error)) {
	check := func(name string, f *Flow, end markEnd) {
		if f != nil {
			w, err := markWork(f, end)
			visit(name, f, w, err)
		}
	}
	for i := range m.Rules {
		r := &m.Rules[i]
		check("rule "+m.Strings[r.Name], m.Flows[i], ruleEnd(r))
		check("stream of rule "+m.Strings[r.Name], m.Streams[i], ruleEnd(r))
	}
	for i, p := range m.OperatorsRules {
		check(fmt.Sprint("skip of Operators Rule ", i), p.SkipFlow, markEnd{})
		for _, l := range p.Operands {
			check(fmt.Sprint("operand of Operators Rule ", i), l.Flow, lineEnd(&l, true))
		}
		for _, o := range slices.Concat(p.Prefix, p.InfixPostfix) {
			check(fmt.Sprint("operator of Operators Rule ", i), o.Line.Flow, lineEnd(&o.Line, false))
		}
	}
}
