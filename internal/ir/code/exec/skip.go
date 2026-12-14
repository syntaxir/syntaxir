package exec

import "syntaxir.dev/sxir/internal/ir/code"

// Summary is the handle of a failure summary (record 095): the events that the evaluation of an
// expression makes at a position where it fails before its first terminal matches.
const Summary = "Summary"

// The kinds of the steps of a failure summary (fail.kind).
const (
	// FailExp is an expectation recorded at the position.
	FailExp = 0
	// FailFrame is a capture frame taken by a repetition element with a scope of its own.
	FailFrame = 1
	// FailCall is a call of a rule, whose body fails with a summary of its own.
	FailCall = 2
)

// failSummaries adds the failure summaries of the grammar and the operations that read them: what a
// skip by a guard walks to make the events of the evaluation that it leaves out (the composition
// skipFail).
func failSummaries(m *code.Module, rule code.Type) {
	fail := m.AddHandle(Summary, Rules, `A failure summary of the grammar: the events, in order, that the evaluation of
an expression makes at a position where the next character cannot begin it. A summary enters no
left-recursion leader and no Operators Rule, and starts the walk of no site.`)
	steps := []code.Param{code.P("f", fail), code.P("i", code.TInt)}
	inRange := `0 <= i < fail.steps(f).`
	m.AddOp(&code.Op{Name: "fail.steps", Component: Rules, Params: []code.Param{code.P("f", fail)}, Results: []code.Type{code.TInt},
		Contract: `Returns the number of the steps of f.`})
	m.AddOp(&code.Op{Name: "fail.kind", Component: Rules, Params: steps, Results: []code.Type{code.TInt}, Requires: inRange,
		Contract: `Returns the kind of step i of f: 0 for an expectation recorded at the position, 1 for a capture frame
that a repetition element with a scope of its own takes, 2 for a call of a rule.`})
	m.AddOp(&code.Op{Name: "fail.exp", Component: Rules, Params: steps, Results: []code.Type{code.THandle(ExpID)},
		Requires: inRange + ` Step i is an expectation.`, Contract: `Returns the expectation of step i of f.`})
	m.AddOp(&code.Op{Name: "fail.rule", Component: Rules, Params: steps, Results: []code.Type{rule},
		Requires: inRange + ` Step i is a call.`, Contract: `Returns the rule that step i of f calls.`})
	m.AddOp(&code.Op{Name: "fail.body", Component: Rules, Params: steps, Results: []code.Type{fail},
		Requires: inRange + ` Step i is a call.`,
		Contract: `Returns the summary of the failure of the body of the rule that step i of f calls.`})
	m.AddOp(&code.Op{Name: "fail.slots", Component: Rules, Params: steps, Results: []code.Type{code.TInt},
		Requires: inRange + ` Step i is a frame.`, Contract: `Returns the number of slots of the frame of step i of f.`})
	m.AddOp(&code.Op{Name: "fail.fresh", Component: Rules, Params: steps, Results: []code.Type{code.TBool},
		Requires: inRange + ` Step i is a frame.`,
		Contract: `Reports whether the frame of step i of f is a frame of its own although it has no slots, as
rule.freshFrame reports for a rule.`})
	m.AddOp(&code.Op{Name: "fail.examined", Component: Rules, Params: []code.Param{code.P("f", fail)}, Results: []code.Type{code.TInt},
		Reads: []string{Pos},
		Contract: `Returns the end of the input that the terminals of f examine at the position: one past the character
there where one of them decodes it, and otherwise one past the furthest unit that their literals compare
as a literal compares its first character, up to the first unit that differs; at the end of the
input, one past the position, as the end counts as the unit there. A guard read that input already, so
the operation reads no more.`})
	m.AddOp(&code.Op{Name: "rule.rec", Component: Rules, Params: []code.Param{code.P("r", rule)}, Results: []code.Type{code.TBool},
		Contract: `Reports whether a call of the rule counts toward the nesting limit: the invocation of the rule
takes a nesting level (depth.enter) while it runs. A target may take every rule as on a cycle of calls
(rule.cyclic) and still enter levels only for these.`})
}
