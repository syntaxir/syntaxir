// Package plandata holds what the planning of a rule table (flowplan) works with and gives: the
// configuration and the Core IR of a table, its plan, the functions of the plan by their use, and the
// table unit, which carries the plan and the module of the table through the stages of its pipeline,
// with the kinds and lenses that the pass manager knows them by. It holds no pass code, so the
// lowering, the driver and the backends name these types without importing the planning.
package plandata

import (
	"strconv"

	"syntaxir.dev/sxir/internal/ir/code"
	"syntaxir.dev/sxir/internal/ir/core"
	"syntaxir.dev/sxir/internal/middleend/flowlower/lowerdata"
	"syntaxir.dev/sxir/internal/pass/pipe"
)

// Use is what a planned function is in its table.
type Use uint8

const (
	// RuleBody is the body of a rule's table row: a flat rule or a framed body.
	RuleBody Use = iota
	// OperatorsSkip is the skip line of an Operators Rule.
	OperatorsSkip
	// OperatorsLine is a line of an Operators Rule: its operands in order, then its operators in the
	// order of their levels. An operand line is a framed function that matches the line in the frame of
	// its captures or, in a table whose unit asks for it (Unit.OperandValues), a flat function that
	// returns the line's value (lowerdata.Func.Line).
	OperatorsLine
	// StreamBody is the body of the start rule that ParseStream runs, whose #stream repetition delivers
	// the elements (lowerdata.Func.Stream).
	StreamBody
	// Outlined is a node that a function of the table runs as a function of its own
	// (flow.CallOutline), which the lowering of the table adds after the planned functions; Line
	// numbers the outlined nodes of a rule in the order the lowering reaches them.
	Outlined
	// RuleEnd is the end of a rule (lowerdata.End): the function that makes the rule's value from the
	// value of its body and its captures.
	RuleEnd
)

// Key names a planned function by its use, its rule's ID and, for an Operators Rule line, the line's
// index.
type Key struct {
	Use  Use
	Rule int
	Line int
}

// FuncSpec is one function of a plan: its use in the table and exactly what its lowering takes
// (lowerdata.Func), a flat function or a framed body.
type FuncSpec struct {
	Key Key
	lowerdata.Func
	// Fallback is the framed body of the rule of a flat function, or nil if the rule has none. The plan
	// holds it in place of a flat function that flowplan.Refused rejects.
	Fallback *FuncSpec
}

// TableConfig says how the functions of a Node or recognizer table run: what the parser that runs
// them charges and records.
type TableConfig struct {
	// Values selects the Node table, whose Core IR gathers the values of projected repetitions as its
	// actions read them; false selects the recognizer, whose actions read no projections.
	Values bool
	// Logical keeps the step of each loop iteration, as the check of the counter of logical compute
	// units (lowerdata.Options.Logical).
	Logical bool
	// Guards selects what the guards of choices do under Logical (lowerdata.Options.Guards).
	Guards lowerdata.LogicalGuards
	// Observe reports the rules a parse enters and the alternatives that guards skip.
	Observe bool
	// Document records how far each call examines the input, as a build with Documents and a traced
	// parse do.
	Document bool
	// Resume lowers the repetitions that a Document parse resumes with the operations of their runs
	// (lowerdata.Options.Resume): set for a parser with Documents.
	Resume bool
	// Suspend lowers the reads of a stream parse with flow.inputDemand, so that a backend can suspend
	// where it needs input (lowerdata.Options.Suspend): set for the TypeScript -stream parser only.
	Suspend bool
	// Deep marks the functions that a backend can run on a heap stack of its own: the functions that call a
	// rule that recurses, and the functions that call those (lowerdata.Options.Deep). It changes no lowering;
	// set for the TypeScript parser, which runs its rule calls past a depth on such a stack.
	Deep bool
	// Traced selects the traced bodies.
	Traced bool
	// Inserts lowers the #missing sites with their insertions (lowerdata.Options.Inserts), for a
	// module that parses inserting missing tokens run; without it they lower as their literals.
	Inserts bool
	// Held holds the lists of stack-held captures on the working stack (lowerdata.Options.Held), for a
	// table that serves no Document and no observed parse.
	Held bool
	// Uncopied makes the recorded concat calls of one list without a copy (lowerdata.Options.Uncopied), for
	// a table that serves no Document.
	Uncopied bool
}

// TableIR is the Core IR of a Node or recognizer table after its Core passes, the options that
// every function of the table is lowered with, and the Action module of the table.
type TableIR struct {
	// M is built with its origin map (core.Module.Origin), which the passes keep.
	M *core.Module
	// Values says that the actions of M build values (TableConfig.Values).
	Values bool
	Opts   lowerdata.Options
	// Actions is the Action module of M: the functions that evaluate the action expressions of its
	// sites (action.Site), as the Action segment of the pipeline lowered them; no module before it.
	Actions code.At[code.Action]
	// LineEnds holds the ends of their own of the lines of the Operators Rules of M, which the pass
	// rule-ends chooses with Opts.RuleEnds (flowplan.EndingRules). A line that it does not hold has none:
	// the general application of the runtime (opr.build), or its general end of an operand line
	// (opr.lineValue), makes the value.
	LineEnds map[*core.OpLine]LineEnd
}

// LineEnd is what a line of an Operators Rule leaves to do after it matched and the operands are known, as
// the end of a rule is what the rule leaves to do (lowerdata.End).
type LineEnd struct {
	Form LineForm
	// Records reports that the action records structs that it makes besides its result, which the end then
	// forgets (flow.dropCreated).
	Records bool
	// Operator reports that the action of an operator reads the value of the operator ($op).
	Operator bool
}

// String writes the end as its form and the facts that hold of it (printCores).
func (e LineEnd) String() string {
	s := strconv.Itoa(int(e.Form))
	if names := [...]string{LinePass: "pass", LineMade: "made", LineRead: "read", LineScalar: "scalar"}; int(e.Form) < len(names) {
		s = names[e.Form]
	}
	if e.Records {
		s += " records"
	}
	if e.Operator {
		s += " operator"
	}
	return s
}

// LineForm is the form of the result of a line's action, which decides how the result becomes the value.
type LineForm uint8

const (
	// LinePass: an operand line without an action whose value is that of its expression.
	LinePass LineForm = iota
	// LineMade: the action is the literal of the struct that is the value, which takes the range of the line or
	// the application (flow.finishMade).
	LineMade
	// LineRead: the result is no struct that the action made (flow.finishRead).
	LineRead
	// LineScalar: the result is an int, a string or a bool (flow.box).
	LineScalar
)

// TableCoreIR is the kind of a table as the Action segment lowers it: its Core IR with the options of
// the table.
var TableCoreIR = pipe.RegisterIR(&pipe.IR[*TableIR]{Name: "table@core"})
