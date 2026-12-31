// Package lowerdata holds what the lowering from Core IR to Flow IR (flowlower) takes: the functions
// of a table, each in its form, with the options they are lowered with. It holds no pass code, so the
// planning code, the driver and the backends name these types without importing the lowering.
package lowerdata

import (
	"syntaxir.dev/sxir/internal/ir/code"
	"syntaxir.dev/sxir/internal/ir/core"
	"syntaxir.dev/sxir/internal/middleend/corepass"
)

// Form selects the function a Unit is lowered to.
type Form int

const (
	// Flat is a local function of a rule (flowlower.Lower), or of an operand line of an Operators Rule
	// (Func.Line): Node, Slots and Build are unused.
	Flat Form = iota
	// Frame is a framed function (flowlower.LowerFrame).
	Frame
	// Outline is a function that a CallOutline of a framed function runs, lowered by the unit lowering.
	Outline
	// End is the end of a rule (flowlower.lowerEnd): the function that makes the value of Rule from the
	// value of its body and its captures. Body, Slots and Build are unused.
	End
)

// Func is one function to lower, as the planner of a table (plandata.FuncSpec) lists it: the rule
// Rule in the form Form, named Name. A framed function or an outline lowers the node Body with the
// capture scope Slots, building its value if Build; a flat function lowers the body of Rule, and
// Body, Slots and Build are unused.
type Func struct {
	Form Form
	Rule *core.Rule
	// Line, if not nil, makes a flat function that of the operand line Line of the Operators Rule Rule
	// in place of the rule: its body, its capture scope and its end are the line's, so that it matches
	// the line with its captures in variables and returns the line's value.
	Line  *core.OpLine
	Name  string
	Body  core.Node
	Slots []core.Slot
	Build bool
	// Stream lowers the #stream repetition (core.Stream) of a framed function as the repetition of the
	// body of the start rule that the top call of a parse runs, outside the run site of the
	// repetition. In the Node table it delivers its elements in a stream
	// parse: it hands each committed element to the callback instead of gathering it, when the
	// invocation streams (StreamOn), and gathers it otherwise. The typed table delivers nothing: a typed
	// stream parse converts the elements of the Node table.
	Stream bool
	// Fallback is, for a flat function, the function that the table runs in its place if the
	// function is refused (Unit.Refuse), or nil if the rule has none.
	Fallback *Func
}

// Unit is what one run of the lowering takes: the Core module Module of a table, on which core.Analyze
// must have run, the options Opts of its functions, and the functions Funcs in order. The lowering
// only reads Module, so the units of the tables of a program may share it.
type Unit struct {
	Module *core.Module
	Opts   Options
	Funcs  []Func
	// Refuse, if not nil, decides on each flat function right after it is lowered, before any pass:
	// it is called with the index of the function in Funcs and the function as the lowering wrote
	// it, and a function that it refuses is replaced in the module by its lowered Fallback, or left
	// out if it has none. The planner of the table decides (flowplan.Refused).
	Refuse func(i int, f *code.Func) bool
}

// LogicalGuards selects what the guard of an alternative does under logical compute units. A
// lowering without logical units keeps the guards of GuardsExact, but with GuardsNone.
type LogicalGuards uint8

const (
	// GuardsExact keeps a guard when skipping the alternative can leave the state that evaluating
	// it leaves: when core.GuardCalls describes the calls of the alternative, whose effects the skip
	// makes (flow.skippedCalls). Every other guard is left out, and the alternative is tried. In a
	// lowering for Documents (Document) a Document parse does not take a guard whose skip passes over
	// a call of a rule that it memoizes (flow.inDocument), with or without logical units; the other
	// parses that run the same functions take it.
	GuardsExact LogicalGuards = iota
	// GuardsEvent keeps only the guards whose skip makes no call, so that every call is counted
	// where it happens: the reference of the tests of GuardsExact.
	GuardsEvent
	// GuardsKeep keeps every guard and makes none of the effects of the calls it skips. It is not
	// exact, and measures what the effects cost.
	GuardsKeep
	// GuardsNone keeps no guard: the lowering of a module that only parses inserting missing tokens
	// run, where a literal that may insert its text matches where the next character cannot begin
	// it, so that no guard holds (Inserts).
	GuardsNone
)

// Options selects the forms the lowering writes.
type Options struct {
	// Logical emits the step of each loop iteration, as the check of a counter of logical compute
	// units (design record 076); nothing else charges.
	Logical bool
	// Guards selects what the guards of choices do under Logical, which the pass dispatch reads to
	// choose the guards that the lowering keeps (Guarded).
	Guards LogicalGuards
	// Recovers reports that the module can append recovered errors (flowlower.Recovers), so backtracking
	// points save their number.
	Recovers bool
	// Inserts lowers the #missing sites of the module (flowlower.Inserts) with their insertions: the
	// backtracking points that may undo an insertion save the length of the path of insertions, and the
	// guards of choices skip only in a parse that does not insert missing tokens. Without it a #missing
	// site lowers as its literal, for a module that only parses without insertion run.
	Inserts bool
	// Sure holds the recoveries of the module whose expression its facts prove always succeeds in the
	// parses that the lowering is for, with insertion as Inserts says (corepass.Facts.RecoverySure):
	// such a recovery never runs, so it lowers as an inert one without the test for a strict pass,
	// and the code of a rule tests for one exactly where its Recovers fact counts a recovery.
	Sure map[*core.Recover]bool
	// Suspend lowers the reads of a literal in a stream parse whose input arrives in chunks with flow.inputDemand before
	// the match, so that a backend can suspend until the input holds the literal (the TypeScript -stream parser). The
	// lowering emits nothing else for it: the charges and the results of the parse are those of the lowering without it.
	// Without it the batch and Go stream lowerings are unchanged.
	Suspend bool
	// Deep asks flowplan.Resumable to mark as resumable the functions that call a rule that recurses (Policy.Rec),
	// and those that call such functions, so that a backend can run a call of a deep nesting on a stack of its own
	// (the TypeScript parser). The lowering emits nothing for it: the charges and the results are those of the
	// lowering without it.
	Deep bool
	// Observe reports the alternatives that the guards of choices skip (ObserveSkip).
	Observe bool
	// Node builds the values of the Node runtime (NewTerminalNode, NewBranchNode) in place of the typed
	// ones, in the functions it lowers (flow.Attrs.Node). It holds for every function of a module's lowering,
	// so the options of the Node and recognizer tables are never shared with the typed table's.
	Node bool
	// Document lowers for a build with Documents. A parse of a Document records how far it examined the input
	// in the primitives that read it; the form that reads input in place (HasLit) is then valid only with
	// the recording primitive (MatchLit) as its alternative, which the target takes when the parse is a
	// Document's. The Flow verifier rejects an in-place read without one in a function lowered with it (flow.Attrs.Document).
	Document bool
	// Resume lowers the repetitions that a Document parse resumes (core.Repeat.Resume) with the
	// operations of their runs (flow.resumeStart and the rest), in the Node and the typed functions of
	// a lowering for Documents: the generators set it for a parser with Documents. A lowering that records the examined
	// input only for observed parses (Traced) sets Document without it, since those parses keep no runs.
	Resume bool
	// Checkpoints lowers the checkpoints of a #stream start rule in its stream body
	// (flow.checkpointOn and the rest): set for the bytecode VMs and the generated Go and TypeScript
	// parsers, whose libraries run them.
	Checkpoints bool
	// Traced lowers the traced copy of a rule that an observed parse runs (flow.Attrs.Traced): every read of the
	// input records how far the parse examined, and the Flow verifier rejects a read in place in the function.
	Traced bool
	// Outlined holds the nodes of the framed functions that run as functions of their own, which the
	// pass outline chooses (flowplan.Outlining): a function calls them (CallOutline) under its frame and
	// lowers them as Outline functions. A node it holds must be flowlower.Outlinable; the lowering
	// keeps every node in a function lowered with Observe. Empty, no node is outlined.
	Outlined map[core.Node]bool
	// RuleEnds asks the planning of a Node or recognizer table for the ends of its rules
	// (plandata.RuleEnd), which the pass rule-ends chooses (flowplan.EndingRules). The lowering of
	// every other function is the same with and without it.
	RuleEnds bool
	// TextRules lowers the bodies of the text rules of a Node table (core.TextRule) without their
	// value, which the ends of the rules make from their range (flow.textValue): the pass rule-ends sets
	// it with RuleEnds, and also for the traced copy of a table, whose rows have the ends of the table.
	TextRules bool
	// Guarded holds the alternatives of the choices of the module that keep their guard (core.Alt.Guard),
	// which the pass dispatch chooses (flowplan.Dispatching): the lowering skips such an alternative when
	// the next character cannot begin it, making what its Guard says. Every other alternative is tried.
	// Empty, no alternative is guarded.
	Guarded map[*core.Alt]Guard
	// TextRanges reports that the typed functions of an ordinary parse hold the text slots of their
	// rules as the ranges of their matches (TextRange). False, every text capture builds the value of
	// the rule it reads (core.Capture.Of).
	TextRanges bool
	// Commits holds the commit sites of the module, its committed calls and anchors
	// (corepass.ComputeCommits on the module that the functions are lowered from), whose operations
	// (flow.commit, flow.minReached, flow.scanHot, flow.anchor, flow.unanchor and committed calls) the
	// lowering emits; nil emits none. The operations do nothing in a frame that is not committed, so
	// every parse runs the same functions and only a parse from a reader of chunks commits.
	Commits *corepass.Commits
}

// TextRange reports whether a function lowered with the options holds the slot s of its rule as the
// range of the match of each text capture that sets it (core.Slot.Text), which its actions and
// predicates read as text: a text slot of a typed function (not Node, whose runtime holds nodes in
// its slots) of an ordinary parse, in a table that holds them so (TextRanges). Elsewhere the capture
// builds the string node of the match. Both are the same evaluation: the capture calls the twin.
func (o Options) TextRange(s core.Slot) bool {
	return o.TextRanges && s.Text && !o.Node && !o.Document && !o.Traced && !o.Observe
}

// Guard is what the skip of an alternative that keeps its guard makes (Options.Guarded).
type Guard struct {
	// Calls are the rules whose calls the skip makes, in order (flow.skippedCalls): the calls that
	// evaluating the alternative would make before it fails at its first terminal. The skip stores
	// the memo entries of these calls in every lowering, and counts their units under logical units.
	Calls []int
	// Outside reports that only a parse that is not a Document's takes the guard: a Document parse
	// evaluates the alternative (flow.inDocument).
	Outside bool
	// Trivia reports that the guard is the alternative's guard through trivia (core.Alt.Trivia), which
	// the lowering keeps as one operation, flow.triviaSkips: the operation tells the parses that take
	// it and makes the events of the calls and of the walk of the trivia. Its Calls is empty.
	Trivia bool
}
