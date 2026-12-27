package corepass

import "syntaxir.dev/sxir/internal/ir/core"

// SeededDirectOnly, when set, makes SeededRepeats count only the leaders that an element calls itself,
// not those that it reaches through other rules, for the negative control of the tests of Document
// runs; nothing else sets it.
var SeededDirectOnly bool

// SeededRepeats returns the seeded repetitions of the module of f (core.Repeat.Seeded): those with an
// element that may read the current result of a growth that is open where the element starts.
//
// Such a growth, of a leader L, began at the position of the element, so L reached the repetition
// before it consumed input: the rule R that contains the repetition is reached from L by left calls,
// and may evaluate the repetition before it consumes input. The element reads the growth in a call of
// L that it reaches by left calls. So L and R are on one left-recursion cycle, and the element makes a
// left call of a rule of that cycle. The converse need not hold: a seeded repetition may never read
// such a growth. A repetition is seeded if this holds of the left calls of a parse with token
// insertion or of those of a parse without it. The left calls of a strict pass are among the latter,
// so a cycle of a strict pass adds no seeded repetition.
func (f *Facts) SeededRepeats() map[*core.Repeat]bool {
	c, seeded := f.c, map[*core.Repeat]bool{}
	for _, id := range c.order {
		for _, ins := range []bool{false, true} {
			cycle := c.cycle(id, ins)
			if cycle == 0 || ins && !c.inserts {
				continue
			}
			c.atStart(c.m.Rules[id].Body, analysisOf(ins), func(n core.Node) {
				rep, ok := n.(*core.Repeat)
				if !ok || seeded[rep] {
					return
				}
				for _, k := range c.leftCalls(rep.Body, nil, analysisOf(ins)) {
					if c.cycle(k, ins) == cycle && (!SeededDirectOnly || c.rules[k].Leader) {
						seeded[rep] = true
						return
					}
				}
			})
		}
	}
	return seeded
}

// cycle returns the number of the left-recursion cycle of the rule id in a parse with token insertion
// if ins, and in one without it otherwise; 0 for a rule on none.
func (c *computer) cycle(id int, ins bool) int {
	if ins {
		return c.rules[id].CycleIns
	}
	return c.rules[id].Cycle
}
