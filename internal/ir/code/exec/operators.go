package exec

import (
	"reflect"
	"strings"

	"syntaxir.dev/sxir/internal/ir/code"
)

// State components of the capture frames and the Operators Rule loop.
const (
	// Frames is the capture frames: the current frame, the slots of each frame and the trail of the
	// writes that a reset undoes.
	Frames = "frames"
	// Opr is the bookkeeping of the Operators Rule loop: the outcome of the last longest match.
	Opr = "operators"
)

// Names of the handle types of the capture frames and the Operators Rule loop.
const (
	// Frame is a capture frame: the slots of the captures of a rule body or a line.
	Frame = "Frame"
	// Backtrack is a backtracking point: the position, the variable environment, the recovered
	// errors and the length of the trail when it was taken.
	Backtrack = "Mark"
	// Operators is a list of the operators of an Operators Rule: its prefix or its other operators.
	Operators = "Operators"
	// Operator is an operator of an Operators Rule.
	Operator = "Operator"
	// Line is a line of an Operators Rule: an operand, or the expression of an operator.
	Line = "Line"
	// Attempt is a match of an operator: the operator, its span, value, captures, environment,
	// cut and recovered errors.
	Attempt = "Attempt"
	// Dispatch is the dispatch table of a list of operators of an Operators Rule: for each next
	// character, the operators that a longest match runs there.
	Dispatch = "Dispatch"
	// Row is a row of a dispatch table: the operators that a longest match runs at a position.
	Row = "Row"
	// Carry is the carry of an activation of an Operators Rule: the settled outcome of an iteration of
	// its loop, with the key under which a level takes it and the failure of a right operand after it.
	Carry = "Carry"
)

// The names of the handle types of the records of the split forms of the Operators Rule loop.
const (
	LongestState = "LongestState"
	NudState     = "NudState"
	ExprState    = "ExprState"
)

// Cut is the register of the cut flag: whether the scope the parse entered last committed.
const Cut = "cut"

// framesAndOperators adds the operations of the capture frames and the Operators Rule loop.
func framesAndOperators(m *code.Module, rule, value, errs code.Type) {
	m.AddRegister(Cut, code.TBool, "The cut flag of the scope the parse entered last.")
	m.AddComponent(Frames, `The capture frames: the frame that captures write to, the slots of each frame and the
trail of the writes that a reset undoes.`)
	m.AddComponent(Opr, `The bookkeeping of the Operators Rule loop: whether a candidate of the last longest match
failed after a cut, and the carry of the activation.`)
	frame := m.AddHandle(Frame, Frames, "A capture frame: the slots of the captures of a rule body or a line.")
	mark := m.AddHandle(Backtrack, Frames, `A backtracking point: the position, the variable environment, the
recovered errors and the length of the trail when it was taken.`)
	scope := code.THandle(Scope)
	expID := code.THandle(ExpID)
	opsList := m.AddHandle(Operators, Rules, "The prefix operators of an Operators Rule, or its other operators.")
	op := m.AddHandle(Operator, Rules, "An operator of an Operators Rule: its kind, binding power, associativity and line.")
	line := m.AddHandle(Line, Rules, "A line of an Operators Rule: an operand, or the expression of an operator.")
	table := m.AddHandle(Dispatch, Rules, `The dispatch table of a list of operators of an Operators Rule: for each next
character, and for the end of the input, the operators of the list that a longest match runs there. An
operator that a row leaves out fails where the next character is the row's, at the first terminals of its
line: it consumes nothing, counts no unit, calls no rule, passes no cut and records only the expectations
of those terminals at the position (opr.firsts). The null table is that of a list without one.`)
	row := m.AddHandle(Row, Rules, "A row of a dispatch table: the operators that a longest match runs at a position.")
	attempt := m.AddHandle(Attempt, Opr, `A match of an operator: the operator, where it started and ended, its value,
the frame of its captures, the environment after it, whether it cut, and the errors it recovered. The
null attempt is no match.`)
	carry := m.AddHandle(Carry, Opr, `The carry of an activation of an Operators Rule: the settled outcome that an
iteration of the loop computed, where, at which depth, after which insertion event and in which variable
environment, and the right operand that failed after it.`)
	regs := []string{Pos, Silent, Cut}
	r := []code.Param{code.P("r", rule)}
	f := []code.Param{code.P("f", frame)}
	m1 := []code.Param{code.P("m", mark)}
	a := []code.Param{code.P("a", attempt)}
	o := []code.Param{code.P("op", op)}

	// The capture frames and backtracking.
	m.AddOp(&code.Op{Name: "frame.mark", Component: Frames, Results: []code.Type{mark}, Reads: []string{Frames, Env, Rec},
		Contract: `Returns a backtracking point at the position.`})
	m.AddOp(&code.Op{Name: "frame.markPos", Component: Frames, Params: m1, Results: []code.Type{code.TInt},
		Contract: `Returns the position of the backtracking point m.`})
	m.AddOp(&code.Op{Name: "frame.markRec", Component: Frames, Params: m1, Results: []code.Type{code.TInt},
		Contract: `Returns the number of the errors recovered before the backtracking point m, as rec.mark does.`})
	m.AddOp(&code.Op{Name: "frame.markEnv", Component: Frames, Params: m1, Results: []code.Type{scope},
		Contract: `Returns the variable environment of the backtracking point m.`})
	m.AddOp(&code.Op{Name: "frame.markMissing", Component: Frames, Params: m1, Results: []code.Type{code.TInt}, Features: []string{Missing},
		Contract: `Returns the mark of the missing-token record at the backtracking point m, as missing.mark does.`})
	m.AddOp(&code.Op{Name: "frame.markTrail", Component: Frames, Params: m1, Results: []code.Type{code.TInt},
		Contract: `Returns the length of the trail at the backtracking point m.`})
	m.AddOp(&code.Op{Name: "frame.undo", Component: Frames, Params: []code.Param{code.P("trail", code.TInt)}, Reads: []string{Frames},
		Writes: []string{Frames},
		Contract: `Undoes the writes of the trail after its first trail writes, in reverse order, and drops them:
every slot they wrote has the value it had before. Captures are not an item of the cost, so undoing
them costs nothing: each write was made by a step that was counted.`,
		Requires: `trail is at most the length of the trail.`})
	m.AddOp(&code.Op{Name: "frame.trail", Component: Frames, Results: []code.Type{code.TInt}, Reads: []string{Frames},
		Contract: `Returns the length of the trail.`})
	m.AddOp(&code.Op{Name: "frame.drop", Component: Frames, Params: []code.Param{code.P("trail", code.TInt)}, Writes: []string{Frames},
		Contract: `Drops the writes of the trail after its first trail writes without undoing them, as a rule's call
does when it ends: the slots they wrote belong to the frames of the calls that wrote them, which no
reset reaches any more. Dropping them costs nothing.`,
		Requires: `trail is at most the length of the trail.`})
	m.AddOp(&code.Op{Name: "frame.current", Component: Frames, Results: []code.Type{frame}, Reads: []string{Frames},
		Contract: `Returns the frame that captures write to.`})
	m.AddOp(&code.Op{Name: "frame.use", Component: Frames, Params: f, Writes: []string{Frames},
		Contract: `Makes f the frame that captures write to.`})
	m.AddOp(&code.Op{Name: "frame.open", Component: Frames, Params: []code.Param{code.P("n", code.TInt), code.P("fresh", code.TBool)}, Results: []code.Type{frame},
		Writes: []string{Frames},
		Contract: `Returns a new frame of n empty slots, which is in use until the call that opened it gives it
back (frame.rewind) or, in an implementation without that stack, until the parse ends. A frame of no
slots is never written, so it is shared unless fresh, which asks for a frame of its own; fresh is false for
n > 0, and an implementation reads it only for n = 0. Opening it costs nothing: n and fresh are
constants of the grammar for the call that opens it.`})
	m.AddOp(&code.Op{Name: "frame.set", Component: Frames, Params: []code.Param{code.P("slot", code.TInt), code.P("v", value)},
		Reads: []string{Frames}, Writes: []string{Frames},
		Contract: `Writes v to the slot of the current frame and adds the slot's old value to the trail. The write
is free: its size depends on nothing and the match that made v paid for itself.`,
		Requires: `slot is a slot of the current frame.`})
	m.AddOp(&code.Op{Name: "frame.close", Component: Frames, Params: f, Writes: []string{Frames},
		Contract: `Ends f, which nothing refers to any more: a rule's frame when the rule returns. A target may
reuse it, and one without a pool of frames does nothing.`,
		Requires: `No trail entry and no current frame refer to f.`})
	m.AddOp(&code.Op{Name: "frame.top", Component: Frames, Results: []code.Type{code.TInt}, Reads: []string{Frames},
		Contract: `Returns the top of the stack of the capture frames in use, for frame.rewind. The number has no
other meaning: an implementation may count the frames, their slots or their bytes.`})
	m.AddOp(&code.Op{Name: "frame.rewind", Component: Frames, Params: []code.Param{code.P("top", code.TInt)}, Writes: []string{Frames},
		Contract: `Gives back the capture frames opened since frame.top returned top, as a rule's call does when it
ends, whether frame.close ended them or not. The memory count holds the frames in use at the most they
have been at once.`,
		Requires: `frame.top returned top, no frame.rewind has gone below it since, and nothing refers to a
frame opened since.`})
	m.AddOp(&code.Op{Name: "frame.slots", Component: Frames, Params: f, Results: []code.Type{code.TInt},
		Contract: `Returns the number of slots of f.`})
	m.AddOp(&code.Op{Name: "frame.save", Component: Frames, Params: f, Reads: []string{Frames}, Writes: []string{Frames},
		Contract: `Copies the slots of f aside. The copy costs nothing: the slots are a constant of the grammar
for the operator whose try saves them.`})
	m.AddOp(&code.Op{Name: "frame.restore", Component: Frames, Params: f, Reads: []string{Frames}, Writes: []string{Frames},
		Contract: `Copies the slots that the last frame.save set aside back into f, which costs nothing, as
frame.save does not.`,
		Requires: `The last frame.save copied the slots of f, and nothing parsed since.`})

	// The descriptors of an Operators Rule.
	m.AddOp(&code.Op{Name: "opr.led", Component: Rules, Params: r, Results: []code.Type{opsList},
		Contract: `Returns the infix and postfix operators of the Operators Rule r, in declaration order.`})
	m.AddOp(&code.Op{Name: "opr.prefix", Component: Rules, Params: r, Results: []code.Type{opsList},
		Contract: `Returns the prefix operators of the Operators Rule r, in declaration order.`})
	m.AddOp(&code.Op{Name: "opr.count", Component: Rules, Params: []code.Param{code.P("l", opsList)}, Results: []code.Type{code.TInt},
		Contract: `Returns the number of operators of l.`})
	m.AddOp(&code.Op{Name: "opr.at", Component: Rules, Params: []code.Param{code.P("l", opsList), code.P("i", code.TInt)},
		Results: []code.Type{op}, Requires: `0 <= i < opr.count(l).`, Contract: `Returns operator i of l.`})
	m.AddOp(&code.Op{Name: "opr.operands", Component: Rules, Params: r, Results: []code.Type{code.TInt},
		Contract: `Returns the number of operand lines of the Operators Rule r.`})
	m.AddOp(&code.Op{Name: "opr.operand", Component: Rules, Params: append(r, code.P("i", code.TInt)), Results: []code.Type{line},
		Requires: `0 <= i < opr.operands(r).`, Contract: `Returns operand line i of the Operators Rule r, in declaration order.`})
	m.AddOp(&code.Op{Name: "opr.line", Component: Rules, Params: o, Results: []code.Type{line},
		Contract: `Returns the line of the operator op.`})
	m.AddOp(&code.Op{Name: "opr.level", Component: Rules, Params: o, Results: []code.Type{code.TInt},
		Contract: `Returns the binding power of the operator op: the higher, the tighter it binds.`})
	for _, x := range []struct{ name, doc string }{
		{"opr.infix", "Reports whether the operator op is an infix operator."},
		{"opr.postfix", "Reports whether the operator op is a postfix operator."},
		{"opr.right", "Reports whether the operator op associates to the right."},
		{"opr.nonAssoc", "Reports whether the operator op does not associate."},
	} {
		m.AddOp(&code.Op{Name: x.name, Component: Rules, Params: o, Results: []code.Type{code.TBool}, Contract: x.doc})
	}
	m.AddOp(&code.Op{Name: "opr.scope", Component: Rules, Params: []code.Param{code.P("l", line)}, Results: []code.Type{code.TInt},
		Contract: `Returns the number of capture slots of the line l.`})
	m.AddOp(&code.Op{Name: "opr.freshFrame", Component: Rules, Params: []code.Param{code.P("l", line)}, Results: []code.Type{code.TBool},
		Contract: `Reports whether the frame of a match of the line l is a frame of its own although l has no
capture slots, rather than the shared empty one (the setting empty-scopes off at the line); never for a
line with slots.`})
	m.AddOp(&code.Op{Name: "opr.ledTable", Component: Rules, Params: r, Results: []code.Type{table},
		Contract: `Returns the dispatch table of opr.led(r), or the null table if the list has none.`})
	m.AddOp(&code.Op{Name: "opr.prefixTable", Component: Rules, Params: r, Results: []code.Type{table},
		Contract: `Returns the dispatch table of opr.prefix(r), or the null table if the list has none.`})
	m.AddOp(&code.Op{Name: "opr.dispatches", Component: Rules, Params: []code.Param{code.P("t", table)}, Results: []code.Type{code.TBool},
		Contract: `Reports whether t is a dispatch table, not the null table.`})
	m.AddOp(&code.Op{Name: "opr.row", Component: Call, Params: []code.Param{code.P("t", table)}, Results: []code.Type{row},
		Reads: []string{Pos, Rules, Call}, Writes: []string{Call},
		Requires: `opr.dispatches(t).`,
		Contract: `Returns the row of t for the character at the position, or for the end of the input there. It
demands and reads the unit at the position as the first terminal of a line does there, so a reader error
or an input limit at the position ends the parse here, and the active rule call has examined the unit
(doc.touch). A longest match therefore reads the row only where it comes to an operator that a row of t
leaves out (opr.firsts), which would demand the unit there. Reading the row is no event.`})
	m.AddOp(&code.Op{Name: "opr.runs", Component: Rules, Params: []code.Param{code.P("row", row), code.P("i", code.TInt)}, Results: []code.Type{code.TBool},
		Requires: `row is a row of the table of a list l, and 0 <= i < opr.count(l).`,
		Contract: `Reports whether the row holds operator i of its list: whether a longest match runs the operator
where the row was read. An operator that the row leaves out is passed over there.`})
	m.AddOp(&code.Op{Name: "opr.firsts", Component: Rules, Params: o, Results: []code.Type{code.TInt},
		Contract: `Returns the number of the expectations that the line of the operator op records when it fails at
its first terminals: what a longest match records, in order, when it passes over the operator (opr.first).
The line then consumes nothing, counts no unit, calls no rule and passes no cut. It is 0 for an operator
that every row of its list's table holds, and for an operator of a list without a table.`})
	m.AddOp(&code.Op{Name: "opr.first", Component: Rules, Params: []code.Param{code.P("op", op), code.P("k", code.TInt)}, Results: []code.Type{expID},
		Requires: `0 <= k < opr.firsts(op).`,
		Contract: `Returns expectation k of those that the line of the operator op records when it fails at its first
terminals, in the order of the line.`})
	m.AddOp(&code.Op{Name: "opr.hasSkip", Component: Rules, Params: r, Results: []code.Type{code.TBool},
		Contract: `Reports whether the Operators Rule r skips trivia between its operands and operators.`})

	// The grammar code and the values of an Operators Rule, which charge what the expression or the
	// action that they run charges (QBody).
	body := code.Cost{Terms: []code.CostTerm{{Coef: 1, Quantity: QBody}}}
	m.AddOp(&code.Op{Name: "opr.skip", Component: Rules, Params: r, Results: []code.Type{code.TBool},
		Writes: append([]string{Rules}, regs...), NoReturn: true, Cost: body,
		Contract: `Runs the trivia expression of the Operators Rule r and reports whether it matched; on failure
the position is unspecified.`, Requires: `opr.hasSkip(r).`})
	m.AddOp(&code.Op{Name: "opr.match", Component: Rules, Params: []code.Param{code.P("l", line)}, Results: []code.Type{value, code.TBool},
		Writes: append([]string{Rules}, regs...), NoReturn: true, Cost: body,
		Contract: `Runs the expression of the line l in the current frame and returns its value and success; on
failure the position is unspecified. A cut in the expression sets the cut register.`})
	m.AddOp(&code.Op{Name: "opr.runLine", Component: Rules, Params: r, Results: []code.Type{value, code.TBool},
		Writes: append([]string{Rules}, regs...), NoReturn: true, Cost: body, Imm: "the number of the line",
		ImmType: reflect.TypeFor[int](),
		Contract: `Is opr.match of the line of the Operators Rule r that the immediate operand numbers: the operand
lines in declaration order from 0, then the line of each operator by its number in declaration order,
after the operand lines. A printer that knows the table of r runs the line's expression directly.`,
		Requires: `r has the line.`})
	m.AddOp(&code.Op{Name: "opr.lineValue", Component: Host, Params: append(r, code.P("l", line), code.P("f", frame),
		code.P("v", value), code.P("start", code.TInt)), Results: []code.Type{value}, Reads: []string{Frames},
		Writes: []string{Host}, NoReturn: true, Cost: body,
		Contract: `Returns the value of the operand line l of the rule r that matched from start to the position
with the value v and the captures of f: the line's action, or its shaped value with its captures. The captures become fields of the value
itself if it is a tuple that was made for the line and that nothing else has taken. Any other value, such
as one that a rule or an operator has taken or one that is itself a capture, is first wrapped in a new
tuple. The line then takes the value. The runtime may run the line's own end, where the line has one,
which returns the same value and charges the same.`,
		Requires: `l is an operand line of r, and f a frame of opr.scope(l) slots.`})
	m.AddOp(&code.Op{Name: "opr.build", Component: Host, Params: append(r, code.P("a", attempt), code.P("lhs", value), code.P("rhs", value)),
		Results: []code.Type{value}, Reads: []string{Opr, Frames}, Writes: []string{Host}, NoReturn: true, Cost: body,
		Contract: `Returns the value of the application of the operator of a to lhs (null for a prefix operator)
and rhs (null for a postfix operator), which ends at the position, or for a postfix operator with it:
the action of the operator's line, or the node of the tuple (lhs, operator, rhs). The operator is the
value of its line, which takes the line's captures if it is the node of a tuple, or a node of its match
if the line has no value; the operator of a span-valued line, whose match builds no value, is the string
node of the text of its match, or nothing where the line's action does not read the operator. When the operators of r have a named node type, the node of the tuple is of
that type and carries no rule name, and the value of the action is converted to it as an action expression converts
(the failure not convertible of the Exec IR values): one that is not a string, tuple or list node ends
the parse with the error "cannot convert <type> to <type> in result of rule <name>". The runtime may
run the own end of the operator's line, where the line has one, which returns the same value and charges
the same.`,
		Requires: `The operator of a is one of r, and the frame of a has the slots of its line. If the operator is the tuple
of the elements of its line, which takes the captures, the match of a made it and nothing else has taken it.`})
	m.AddOp(&code.Op{Name: "opr.buildTyped", Component: Host, Params: append(r, code.P("a", attempt), code.P("lhs", value),
		code.P("lstart", code.TInt), code.P("rhs", value)), Results: []code.Type{value, code.TInt}, Reads: []string{Opr, Frames},
		Writes: []string{Host}, NoReturn: true, Cost: body, Features: []string{Typed},
		Contract: `Is opr.build for typed values, where lhs, if it is not a node, starts at lstart; it also returns
where the value of the application starts.`,
		Requires: `As for opr.build.`})

	// The matches of operators.
	m.AddOp(&code.Op{Name: "opr.attempt", Component: Opr, Params: append(o, code.P("f", frame), code.P("v", value),
		code.P("start", code.TInt), code.P("cut", code.TBool), code.P("errs", errs)), Results: []code.Type{attempt},
		Reads: []string{Env, Pos},
		Contract: `Returns the match of op from start to the position with the value v, the captures of f, the
variable environment, the cut flag cut and the recovered errors errs.`,
		Requires: `start is at or before the position.`})
	m.AddOp(&code.Op{Name: "opr.attemptMissing", Component: Opr, Params: append(o, code.P("f", frame), code.P("v", value),
		code.P("start", code.TInt), code.P("cut", code.TBool), code.P("errs", errs), code.P("mark", code.TInt)), Results: []code.Type{attempt},
		Reads: []string{Env, Pos, Rec}, Features: []string{Missing}, NoReturn: true,
		Cost: code.Cost{Terms: []code.CostTerm{{Coef: 1, Quantity: QTokens}}},
		Contract: `Is opr.attempt in a parse that can insert missing tokens: the match also holds a copy of the tokens
inserted after mark, none outside the missing-token mode. It costs one step for each token it copies.`,
		Requires: `start is at or before the position, and mark is a result of missing.mark at or before every
later mark that is still in use and not before a token that missing.commit forgot.`})
	m.AddOp(&code.Op{Name: "opr.replay", Component: Rec, Params: a, Reads: []string{Opr}, Writes: []string{Rec}, Features: []string{Missing}, NoReturn: true,
		Cost: code.Cost{Terms: []code.CostTerm{{Coef: 1, Quantity: QTokens}, {Coef: 1, Quantity: QErrs}}},
		Contract: `Records again the tokens that the match a inserted and the errors it recovered, as missing.replay
does for the call of a memo entry and at the same cost; outside the missing-token mode, where a holds no
token, it records the errors as rec.add does.`,
		Requires: `opr.found(a).`})
	m.AddOp(&code.Op{Name: "opr.found", Component: Opr, Params: a, Results: []code.Type{code.TBool},
		Contract: `Reports whether a is a match, not the null attempt.`})
	m.AddOp(&code.Op{Name: "opr.op", Component: Opr, Params: a, Results: []code.Type{op},
		Requires: `opr.found(a).`, Contract: `Returns the operator of the match a.`})
	m.AddOp(&code.Op{Name: "opr.end", Component: Opr, Params: a, Results: []code.Type{code.TInt},
		Requires: `opr.found(a).`, Contract: `Returns where the match a ended.`})
	m.AddOp(&code.Op{Name: "opr.cut", Component: Opr, Params: a, Results: []code.Type{code.TBool},
		Requires: `opr.found(a).`, Contract: `Reports whether the match a cut.`})
	m.AddOp(&code.Op{Name: "opr.env", Component: Opr, Params: a, Results: []code.Type{scope},
		Requires: `opr.found(a).`, Contract: `Returns the variable environment after the match a.`})
	m.AddOp(&code.Op{Name: "opr.errs", Component: Opr, Params: a, Results: []code.Type{errs},
		Requires: `opr.found(a).`, Contract: `Returns the errors that the match a recovered.`})
	m.AddOp(&code.Op{Name: "opr.setCutFailed", Component: Opr, Params: []code.Param{code.P("failed", code.TBool)},
		Writes: []string{Opr}, Contract: `Records whether a candidate of the longest match failed after a cut.`})
	m.AddOp(&code.Op{Name: "opr.cutFailed", Component: Opr, Results: []code.Type{code.TBool}, Reads: []string{Opr},
		Contract: `Reports what the last opr.setCutFailed recorded.`})
	m.AddOp(&code.Op{Name: "opr.setNudBound", Component: Opr, Params: []code.Param{code.P("bound", code.TInt)},
		Writes: []string{Opr}, Contract: `Records the binding level above which no operator can follow the start of an expression.`})
	m.AddOp(&code.Op{Name: "opr.nudBound", Component: Opr, Results: []code.Type{code.TInt}, Reads: []string{Opr},
		Contract: `Returns what the last opr.setNudBound recorded.`})
	m.AddOp(&code.Op{Name: "opr.setAfterEmpty", Component: Opr, Params: []code.Param{code.P("empty", code.TBool)},
		Writes: []string{Opr}, Contract: `Records whether the right operand that the next expression parses follows an infix operator applied without consuming input.`})
	m.AddOp(&code.Op{Name: "opr.afterEmpty", Component: Opr, Results: []code.Type{code.TBool}, Reads: []string{Opr},
		Contract: `Returns what the last opr.setAfterEmpty recorded.`})

	// The carry of an activation of an Operators Rule (spec/runtime/parsing.md, Expressions That Repeat
	// Cost): the settled outcome of the last iteration that evaluated the skip and the operator parts,
	// which the levels that go on at its position take instead of evaluating them again.
	mk := []code.Param{code.P("m", mark)}
	newest := code.P("newest", code.TInt)
	oprMin := append(o, code.P("min", code.TInt))
	m.AddOp(&code.Op{Name: "opr.canTake", Component: Opr, Params: []code.Param{newest}, Results: []code.Type{code.TBool},
		Reads: []string{Opr, Pos, Depth, Env},
		Contract: `Reports whether opr.take with the newest insertion event newest takes the carry, and changes
nothing. A step that only decides whether the iteration evaluates asks it, and takes the carry with
opr.take in a later step, so that it does not copy the carried match.`})
	m.AddOp(&code.Op{Name: "opr.take", Component: Opr, Params: []code.Param{newest}, Results: []code.Type{attempt, code.TBool},
		Reads: []string{Opr, Pos, Depth, Env}, Writes: []string{Opr},
		Contract: `Takes the carry: when it holds an outcome kept at the position, at a depth no smaller than the
current one, with the newest insertion event newest and the current variable environment, records the
carried cut failure as opr.setCutFailed does and returns the carried match, the null attempt for no match,
and true. Otherwise returns the null attempt and false and changes nothing. Taking evaluates nothing, so it
counts no unit and charges no budget.`})
	m.AddOp(&code.Op{Name: "opr.keep", Component: Opr, Params: append(mk, code.P("a", attempt), newest),
		Reads: []string{Opr, Depth}, Writes: []string{Opr},
		Contract: `Replaces the carry with the outcome a of the iteration that began at the backtracking point m:
the match a, or none for the null attempt, with what opr.cutFailed reports, kept at the position and the
variable environment of m, the current depth and the newest insertion event newest, and with no recorded
failure.`})
	m.AddOp(&code.Op{Name: "opr.carry", Component: Opr, Results: []code.Type{carry}, Reads: []string{Opr},
		Contract: `Returns the carry with its recorded failure, which opr.setCarry takes; later changes of the
carry do not change it.`})
	m.AddOp(&code.Op{Name: "opr.setCarry", Component: Opr, Params: []code.Param{code.P("c", carry)}, Writes: []string{Opr},
		Contract: `Makes c the carry.`})
	m.AddOp(&code.Op{Name: "opr.clearCarry", Component: Opr, Writes: []string{Opr},
		Contract: `Empties the carry: it holds no outcome.`})
	m.AddOp(&code.Op{Name: "opr.recordFailure", Component: Opr, Params: oprMin, Reads: []string{Opr}, Writes: []string{Opr},
		Contract: `Records in the carry that the right operand of op, parsed with the minimum binding level min,
failed.`,
		Requires: `The carry holds a match of op.`})
	m.AddOp(&code.Op{Name: "opr.failed", Component: Opr, Params: oprMin, Results: []code.Type{code.TBool}, Reads: []string{Opr},
		Contract: `Reports whether the carry records that the right operand of op, parsed with the minimum binding
level min, failed.`})
	m.AddOp(&code.Op{Name: "opr.backtrack", Component: Opr, Params: []code.Param{code.P("pos", code.TInt)},
		Reads: []string{Opr}, Writes: []string{Opr},
		Contract: `Clears the carry when it holds an outcome kept at a position after pos: the activation went back
before it.`})

	// The records of the split forms of the loop, which their caller holds between two steps.
	field := func(n string, t code.Type) splitField { return splitField{n, t} }
	lines := []splitField{field("prevFrame", frame), field("prevCut", code.TBool), field("f", frame)}
	for _, rec := range []struct {
		prefix, handle, doc string
		fields              []splitField
	}{
		{"oprLongest", LongestState, "The record of a suspended longest match.", append([]splitField{field("l", opsList), field("i", code.TInt),
			field("m0", mark), field("best", attempt), field("cutFailed", code.TBool), field("t", table)}, lines...)},
		{"oprNud", NudState, "The record of the suspended start of an expression.", append([]splitField{field("m0", mark), field("a", attempt),
			field("i", code.TInt)}, lines...)},
		{"oprExpr", ExprState, "The record of the suspended loop of an expression.", []splitField{field("min", code.TInt), field("lhs", value),
			field("lastNone", code.TInt), field("bound", code.TInt), field("guard", code.TInt), field("m0", mark), field("a", attempt), field("saved", carry)}},
	} {
		st := code.P("st", m.AddHandle(rec.handle, Suspended, rec.doc))
		for _, f := range rec.fields {
			m.AddOp(&code.Op{Name: rec.prefix + "." + f.name, Component: Suspended, Params: []code.Param{st}, Results: []code.Type{f.t},
				Reads: []string{Suspended},
				Contract: `Returns the field ` + f.name + ` of the record st: what the last set of it stored, and before the
first the zero value of its type (0, false, the list of no operators, the zero backtracking point, the null
table, no frame, value, match or carry).`})
			m.AddOp(&code.Op{Name: rec.prefix + ".set" + strings.ToUpper(f.name[:1]) + f.name[1:], Component: Suspended,
				Params: []code.Param{st, code.P("x", f.t)}, Writes: []string{Suspended},
				Contract: `Sets the field ` + f.name + ` of the record st to x.`})
		}
	}
}

// A splitField is a field of a record of the split forms of the Operators Rule loop.
type splitField struct {
	name string
	t    code.Type
}
