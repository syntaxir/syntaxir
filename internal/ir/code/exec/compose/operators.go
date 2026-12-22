package compose

import (
	"fmt"
	"reflect"
	"slices"
	"strings"

	. "syntaxir.dev/sxir/internal/ir/code"
	"syntaxir.dev/sxir/internal/ir/code/action"
	"syntaxir.dev/sxir/internal/ir/code/exec"
)

// addOperators adds the compositions of the Operators Rule loop: the longest match of an operator,
// the trivia between operands and operators, and the loop of binding powers with its prefix
// operators and operands. The node and the TypeScript runtimes print the forms without typed
// values; the typed runtime prints operatorsParseTyped, operatorsExprTyped and operatorsNudTyped,
// whose values travel with where they start (opr.buildTyped). The engine prints the forms without
// typed values and the split forms, which stop where the iterative VM runs a line, a skip or an
// expression, and keep their state in a record the VM holds; both come from the same builders.
// unbounded is the binding level above which no operator follows an operand: a level above every
// level that a rule declares, so that it bounds nothing.
const unbounded = 1 << 30

func addOperators(m *Module) {
	addReset(m)
	addOperatorsOf(m, nil)
}

// StaticOperators is the table of one Operators Rule as the functions built for that rule alone read
// it (AddStaticOperators): the table's lists are constants of the functions, which try the operators
// and the operand lines in declaration order, unrolled, and run each line by a direct call of its
// expression (opr.runLine). The functions read the table only where a step reads the operator of a
// match, so they keep the protocol of the rule's table, of which they are a specialization.
type StaticOperators struct {
	// Suffix makes the names of the rule's functions, the compositions' names with Suffix appended;
	// it is unique among the rules whose functions a module holds.
	Suffix string
	// Typed selects the forms with typed values (operatorsParseTyped) rather than the node forms.
	Typed bool
	// Skip reports whether the rule skips trivia between its operands and operators.
	Skip bool
	// Threshold reports whether the rule is a threshold rule, whose lines test where they end
	// (thr.reach).
	Threshold bool
	// Operands are the operand lines, and Prefix and Led the prefix and the infix and postfix
	// operators, in declaration order, as opr.operand, opr.prefix and opr.led give them.
	Operands    []StaticLine
	Prefix, Led []StaticOperator
	// Values, if not nil, makes the typed functions hold the values of the rule in registers of a type
	// of the rule's own instead of the values of the runtime (StaticValues). Every operand line is
	// then a function that returns its value (StaticLine.Value).
	Values *StaticValues
	// PrefixTable and LedTable report that the list of the prefix operators, and that of the infix
	// and postfix operators, has a dispatch table (opr.prefixTable, opr.ledTable): its longest match
	// reads the row of the next character, runs the operators that the row holds and passes over the
	// others (StaticOperator.Passed).
	PrefixTable, LedTable bool
	// Returned selects the form in which each level leaves the outcome that ended it, the settled
	// match of the operators at its end, to the level that called it, in place of a carry: that level
	// goes on where the level ended, so its next iteration takes the outcome without a test of where
	// it was kept, and nothing is saved and restored around a right operand. It requires a rule in
	// which every operand line and every operator part consumes input when it matches, in every mode
	// of the parser. There a level reaches a position once, so an iteration takes the carry exactly
	// where it follows a right operand or the operand of a prefix operator. A rule without infix and
	// postfix operators settles nothing, and must not set it.
	Returned bool
	// Ends reports that the rule has a function of its own that applies its operators (OpApply), in place of
	// opr.build. It is read only in a table whose values are those of the runtime.
	Ends bool
	// SkipLacks is the state that the trivia lacks, as StaticLine.Lacks is of a line.
	SkipLacks LineState
}

// LineState is a set of the kinds of state, besides the position, that matching a line of an Operators
// Rule can change.
type LineState uint8

const (
	// StateCut is the cut flag of the scope of the line.
	StateCut LineState = 1 << iota
	// StateBind is the variable environment.
	StateBind
	// StateRecover is the record of recovered errors and of inserted tokens.
	StateRecover
	// StateCapture is the frame of the line, and the trail of the writes to frames.
	StateCapture
)

// lacks reports whether every kind of state in x is in s.
func (s LineState) lacks(x LineState) bool { return s&x == x }

// StaticLine is a line of a StaticOperators: Line numbers it as the line number of opr.runLine
// does, Slots is its number of capture slots (opr.scope) and Fresh is opr.freshFrame.
type StaticLine struct {
	Line, Slots int
	Fresh       bool
	// Value reports an operand line that is a function which returns the value of the line
	// (OpRunValue): it keeps its captures itself and evaluates the line's action, so the functions of
	// the rule open no frame for it and make no value from it (opr.lineValue).
	Value bool
	// End reports an operand line whose value a function of its own makes from the match (OpEndLine), in
	// place of opr.lineValue.
	End bool
	// Passes reports, for an operand line of a rule with Values, that the line passes on a value made
	// elsewhere, whose start the functions read from it (OpValueStart). The value of any other line
	// starts where the line does.
	Passes bool
	// Lacks is the state that no match of the line changes, with token insertion or without, whether it
	// succeeds or fails, itself or through the rules that it calls. The functions neither save nor restore
	// it around the line, and a match of an operator does not hold it. The zero value, a line that may
	// change everything, gives the form of the library's compositions.
	Lacks LineState
	// NoValue reports that the line builds no value: a match of the operator does not hold one. It is
	// read only for an operator, and only where the match is held field by field (Lacks).
	NoValue bool
}

// StaticValues says how the typed functions of a StaticOperators hold the values of the rule in
// registers of its own type: the left and right operands, and what the functions return.
type StaticValues struct {
	// Type is the type of the registers.
	Type Type
	// Apply is the immediate operand of OpApplyValue: what the target evaluates for each operator of the
	// rule.
	Apply any
}

// The operations of the functions of a StaticOperators that only a target which prints the lines of
// the rule as functions of its own implements. StaticOperatorsModule declares them; the library's
// compositions, which every backend runs, do not use them.
const (
	// OpRunValue runs an operand line that returns its value.
	OpRunValue = "opr.runValue"
	// OpApplyValue applies the operator of a match to operands in registers.
	OpApplyValue = "opr.applyValue"
	// OpApply applies the operator of a match by a function of the rule's own (StaticOperators.Ends).
	OpApply = "opr.apply"
	// OpEndLine makes the value of an operand line by a function of the line's own (StaticLine.End).
	OpEndLine = "opr.endLine"
	// OpValueStart reads where a value in a register starts.
	OpValueStart = "opr.valueStart"
	// OpPosition converts an offset of the input to the position that the range of a value holds.
	OpPosition = "opr.position"
	// OpSettled reads the outcome that the last level left (StaticOperators.Returned).
	OpSettled = "opr.settled"
	// OpSettle records it.
	OpSettle = "opr.settle"
	// OpSettleNone records that no operator applies.
	OpSettleNone = "opr.settleNone"
	// OpSettleMatch records a match that is held field by field (StaticLine.Lacks).
	OpSettleMatch = "opr.settleMatch"
	// OpMatchOf makes the match of such fields.
	OpMatchOf = "opr.matchOf"
	// OpStart, OpFrame and OpValue read the start, the frame and the value of a match.
	OpStart = "opr.start"
	OpFrame = "opr.frame"
	OpValue = "opr.value"
)

// declareStatic adds the operations of static lines and values to the module m of the functions of
// static Operators Rules.
func declareStatic(m *Module) {
	run := m.Op("opr.runLine")
	rule, value, attempt := THandle(exec.Rule), THandle(exec.Value), THandle(exec.Attempt)
	// typed returns the typing rule of an operation whose immediate operand, or whose first argument
	// of a checked type, gives the type of the registers.
	results := func(n int) func(*Module, *Call, []Type) ([]Type, error) {
		return func(_ *Module, c *Call, args []Type) ([]Type, error) {
			t := value
			if x, ok := c.Imm.(StaticRun); ok && x.Type != (Type{}) {
				t = x.Type
			}
			if c.Callee == OpApplyValue {
				t = args[1]
				if args[3] != t {
					return nil, fmt.Errorf("%s applies an operator to operands of the types %v and %v", c.Callee, args[1], args[3])
				}
			}
			return [][]Type{{TInt}, {t, TInt}, {t, TBool}}[n], nil
		}
	}
	m.AddOp(&Op{Name: OpRunValue, Component: run.Component, Params: []Param{P("r", rule)}, Results: []Type{TChecked, TBool},
		Typing: results(2), Reads: run.Reads, Writes: run.Writes, NoReturn: true, Cost: run.Cost,
		Imm: "the line and the type of its value (StaticRun)", ImmType: reflect.TypeFor[StaticRun](),
		Contract: `Runs the operand line of the Operators Rule r that the immediate operand numbers, as opr.runLine
numbers it, as a function that returns the value of the line: it matches the line's expression with
captures of its own, and then returns what opr.lineValue makes of the match, in the type of the
immediate operand or, without one, as a value of the runtime. On failure the position is unspecified. A
cut at the top level of the expression sets the cut register.`,
		Requires: `r has the line, and its table has the function.`})
	m.AddOp(&Op{Name: OpApplyValue, Component: exec.Host, Params: []Param{P("a", attempt), P("lhs", TChecked), P("lstart", TInt), P("rhs", TChecked)},
		Results: []Type{TChecked, TInt}, Typing: results(1), Reads: []string{exec.Opr}, Writes: []string{exec.Host}, NoReturn: true, Cost: run.Cost,
		Imm: "what the target evaluates for each operator of the rule", ImmType: reflect.TypeFor[any](),
		Contract: `Returns the application of the operator of the match a to lhs and rhs, registers of the type of
the rule's values: the value that opr.buildTyped returns for the same operands, with the same events,
by the action of the operator that the immediate operand names for it, and the position at which the
range of that value starts. The range of a value that the action makes starts at the position lstart; an
action may give one of its operands instead. A prefix operator has no lhs and a postfix operator no rhs:
the register is not read.`,
		Requires: `The operator of a is one of the rule of the immediate operand.`})
	build, line := m.Op("opr.build"), m.Op("opr.lineValue")
	m.AddOp(&Op{Name: OpApply, Component: build.Component, Params: build.Params, Results: build.Results, Reads: build.Reads,
		Writes: build.Writes, NoReturn: true, Cost: build.Cost,
		Contract: `Returns what opr.build returns for the same operands, with the same events, by the function of the
rule that the target makes for the actions of its operators.`,
		Requires: `r is the rule of the functions.`})
	m.AddOp(&Op{Name: OpEndLine, Component: line.Component, Params: []Param{P("r", rule), P("f", THandle(exec.Frame)), P("v", value), P("start", TInt)},
		Results: line.Results, Reads: line.Reads, Writes: line.Writes, NoReturn: true, Cost: line.Cost,
		Imm: "the number of the operand line (an int)", ImmType: reflect.TypeFor[int](),
		Contract: `Returns what opr.lineValue returns for the operand line of r that the immediate operand numbers, with
the same events, by the function that the target makes for the line. The frame is null for a line without
captures.`,
		Requires: `r is the rule of the functions, and f a frame of the slots of the line.`})
	m.AddOp(&Op{Name: OpValueStart, Component: exec.Host, Params: []Param{P("v", TChecked)}, Results: []Type{TInt},
		Typing: results(0), Reads: []string{exec.Host},
		Contract: `Returns the position at which the range of the value v in a register starts.`})
	m.AddOp(&Op{Name: OpPosition, Component: exec.Host, Params: []Param{P("offset", TInt)}, Results: []Type{TInt},
		Reads:    []string{exec.Host},
		Contract: `Returns the position of the offset of the input, as the range of a value holds it.`})
	m.AddOp(&Op{Name: OpSettled, Component: exec.Opr, Results: []Type{attempt}, Reads: []string{exec.Opr},
		Contract: `Returns the match that the last opr.settle recorded, or the null attempt when the last
opr.settleNone followed it.`,
		Requires: `No line ran since the match was recorded.`})
	m.AddOp(&Op{Name: OpSettle, Component: exec.Opr, Params: []Param{P("a", attempt)}, Writes: []string{exec.Opr},
		Contract: `Records the longest match a, or the null attempt, as the settled outcome of the iteration.`})
	m.AddOp(&Op{Name: OpSettleNone, Component: exec.Opr, Writes: []string{exec.Opr},
		Contract: `Records the null attempt as the settled outcome, and that no candidate failed after a cut, as
opr.setCutFailed does.`})
	op, frame := THandle(exec.Operator), THandle(exec.Frame)
	fields := []Param{P("op", op), P("f", frame), P("v", value), P("start", TInt), P("end", TInt)}
	m.AddOp(&Op{Name: OpSettleMatch, Component: exec.Opr, Params: fields, Writes: []string{exec.Opr},
		Contract: `Records the match of the operator op from start to end, with the frame f and the value v, as
the settled outcome of the iteration; a null op records the null attempt. A null constant for f or v
leaves the field as it is, which the functions then do not read.`,
		Requires: `The match passed no cut, bound no variable, and recovered and inserted nothing, and so did every
match recorded since the last opr.settleNone.`})
	m.AddOp(&Op{Name: OpMatchOf, Component: exec.Opr, Params: fields, Results: []Type{attempt},
		Contract: `Returns the match of the operator op from start to end, with the frame f and the value v, which
passed no cut and holds no environment, no errors and no insertions.`})
	for _, x := range []struct {
		name, doc string
		t         Type
	}{{OpStart, "the position where the match a starts", TInt}, {OpFrame, "the frame of the captures of the match a", frame}, {OpValue, "the value of the match a", value}} {
		m.AddOp(&Op{Name: x.name, Component: exec.Opr, Params: []Param{P("a", attempt)}, Results: []Type{x.t}, Reads: []string{exec.Opr},
			Contract: "Returns " + x.doc + "."})
	}
}

// StaticRegister returns the type of the registers that hold the values of the static type named static
// of a table (StaticValues.Type): a handle type, which the target prints as the type of the table's own.
func StaticRegister(static string) Type { return THandle(staticRegister + static) }

// StaticRegisterOf returns the name of the static type whose values a register of the handle type named
// handle holds (StaticRegister), and whether it is one.
func StaticRegisterOf(handle string) (string, bool) { return strings.CutPrefix(handle, staticRegister) }

const staticRegister = "opr.static:"

// StaticRun is the immediate operand of OpRunValue: the number of the line and, in a rule with
// StaticValues, the type of the register that takes its value.
type StaticRun struct {
	Line int
	Type Type
}

// StaticOperator is an operator of a StaticOperators: Infix is opr.infix, Postfix opr.postfix, and
// Line its line.
type StaticOperator struct {
	Infix, Postfix bool
	Line           StaticLine
	// Passed reports that a row of the dispatch table of the operator's list leaves the operator
	// out: the longest match tests the row before it runs the operator.
	Passed bool
}

// Funcs returns the names of the functions that AddStaticOperators adds for s: its parse function,
// the body of the rule, first.
func (s *StaticOperators) Funcs() []string {
	suffix := ""
	if s.Typed {
		suffix = "Typed"
	}
	fs := []string{"operatorsParse" + suffix, "operatorsLevel" + suffix, "operatorsExpr" + suffix, "operatorsNud" + suffix, "longestLed", "longestPrefix"}
	if s.noPrefix() {
		fs = fs[:len(fs)-1]
	}
	if s.Skip {
		fs = append(fs, "skipTrivia")
	}
	for i, f := range fs {
		fs[i] = f + s.Suffix
	}
	return fs
}

// lacksState reports whether some line of s, or its trivia, lacks some state (StaticLine.Lacks).
func (s *StaticOperators) lacksState() bool {
	lacks := func(op StaticOperator) bool { return op.Line.Lacks != 0 }
	return s.SkipLacks != 0 || slices.ContainsFunc(s.Operands, func(l StaticLine) bool { return l.Lacks != 0 }) ||
		slices.ContainsFunc(s.Prefix, lacks) || slices.ContainsFunc(s.Led, lacks)
}

// noPrefix reports whether the start of an expression of s tries no prefix operators: it has none, and
// no line reads the cut failure that trying none clears.
func (s *StaticOperators) noPrefix() bool { return s.lacksState() && len(s.Prefix) == 0 }

// StaticOperatorsModule returns the module of the functions of the Operators Rules rules
// (AddStaticOperators), verified: the operations of the runtime, the compositions reset and expect that
// the functions call, and the functions of each rule.
func StaticOperatorsModule(rules []StaticOperators) (*Module, error) {
	m := exec.Parser()
	action.Declare(m)
	addReset(m)
	declareStatic(m)
	addExpect(m)
	for i := range rules {
		// The registers of a rule that holds values of its static type have a handle type of the type's name.
		if v := rules[i].Values; v != nil && !slices.ContainsFunc(m.Handles, func(h *HandleType) bool { return h.Name == v.Type.Handle }) {
			static, _ := StaticRegisterOf(v.Type.Handle)
			m.Handles = append(m.Handles, &HandleType{Name: v.Type.Handle, Component: exec.Host, Doc: "A value of the static type " + static + " of the table of the rule, in the form of the registers of the target."})
		}
		addOperatorsOf(m, &rules[i])
	}
	if err := Verify(m); err != nil {
		return nil, err
	}
	return m, nil
}

// dropRecovered discards the errors recovered, and the tokens inserted, since the backtracking point
// m.
func dropRecovered(b *Builder, m Expr) {
	b.If(F(exec.Missing), func(b *Builder) { b.Do("missing.reset", C("frame.markMissing", m)) })
	b.Do("rec.truncate", C("frame.markRec", m))
}

// addReset adds the composition reset, which returns to a backtracking point.
func addReset(m *Module) {
	reset := m.AddFunc("reset", []Param{P("m", THandle(exec.Backtrack))}, nil, []string{exec.Missing}, func(b *Builder) {
		mk := L("m")
		b.SetReg(exec.Pos, C("frame.markPos", mk))
		b.Do("env.restore", C("frame.markEnv", mk))
		dropRecovered(b, mk)
		b.Do("frame.undo", C("frame.markTrail", mk))
	})
	reset.Doc = `reset returns to the backtracking point m: the position, the variable environment, the recovered
errors and the captures (undoing the trail) become what they were when m was taken.`
}

// addOperatorsOf adds the compositions of the Operators Rule loop that read the table of the rule
// they parse through the operations on it, with s nil, or else the functions of the Operators Rule s
// alone, built by the same builders over its constant table (StaticOperators). Only the former adds
// the split forms.
func addOperatorsOf(m *Module, s *StaticOperators) {
	rule, value := THandle(exec.Rule), THandle(exec.Value)
	attempt, list, line := THandle(exec.Attempt), THandle(exec.Operators), THandle(exec.Line)
	table := THandle(exec.Dispatch)
	carry := THandle(exec.Carry)
	r := L("r")
	st := L("st")
	// name is the name of the composition fn in the functions being built: the rule's own in the
	// functions of a static rule.
	name := func(fn string) string {
		if s == nil {
			return fn
		}
		return fn + s.Suffix
	}
	// skipTrivia skips the trivia of the rule r: the call of its composition, which the functions of a
	// static rule without trivia leave out.
	skipTrivia := func(b *Builder) {
		if s == nil || s.Skip {
			b.Do(name("skipTrivia"), r)
		}
	}
	// longestOf returns the longest match of the operators l of r, which are led if led and the prefix
	// operators otherwise: the static rule's own function for them.
	longestOf := func(l Expr, led bool) *Call {
		switch {
		case s == nil && led:
			return C("longest", l, C("opr.ledTable", r))
		case s == nil:
			return C("longest", l, C("opr.prefixTable", r))
		case led:
			return C(name("longestLed"), r)
		}
		return C(name("longestPrefix"), r)
	}
	// lineOf returns the line x of the operator op, which is the static operator sop if not nil.
	lineOf := func(x Expr, sop *StaticOperator) oprLine {
		if sop == nil {
			return oprLine{x: x}
		}
		return oprLine{x: x, s: &sop.Line}
	}
	charge := func(b *Builder) {
		b.If(F(exec.Budget), func(b *Builder) { b.Do("budget.charge", U64(1)) })
	}
	// chargeLines charges the lines of the longest match over l at once: the match tries every one of
	// them, and charges are not rolled back, so a fixed limit admits the same parses as one charge per
	// line, at a fraction of the calls. A default budget that grows with demand, as a stream's does,
	// can run out up to the lines of the match less one unit earlier.
	chargeLines := func(b *Builder, l Expr) {
		b.If(F(exec.Budget), func(b *Builder) { b.Do("budget.charge", Conv(TU64, C("opr.count", l))) })
	}
	// check is the check of the compute units at the back-edge of a loop of an Operators Rule, in a
	// parse that counts them.
	check := func(b *Builder) {
		b.If(F(exec.Units), func(b *Builder) { b.Do("units.check") })
	}
	// The state that the trivia, the lines of each list, and all of them lack: a list without lines lacks
	// everything, and the compositions, which know no line, and a rule whose lines all have everything,
	// nothing.
	const allState = StateCut | StateBind | StateRecover | StateCapture
	var skipLacks, ledLacks, prefixLacks, operandLacks LineState
	if s != nil && s.lacksState() {
		skipLacks, ledLacks, prefixLacks, operandLacks = allState, allState, allState, allState
		if s.Skip {
			skipLacks = s.SkipLacks
		}
		for _, l := range s.Operands {
			operandLacks &= l.Lacks
		}
		for _, op := range s.Prefix {
			prefixLacks &= op.Line.Lacks
		}
		for _, op := range s.Led {
			ledLacks &= op.Line.Lacks
		}
	}
	exprLacks := skipLacks & ledLacks & prefixLacks & operandLacks
	// held is a list of operators whose matches the functions hold field by field, in locals, instead of
	// as an attempt: their lines and what runs between the backtracking point and them change nothing
	// that an attempt would hold besides the operator, the range and, if frames and values, the frame
	// and the value.
	type held struct{ fields, frames, values bool }
	heldOf := func(ops []StaticOperator, lacks LineState) held {
		h := held{fields: lacks.lacks(StateCut | StateBind | StateRecover)}
		for _, op := range ops {
			h.frames = h.frames || !op.Line.Lacks.lacks(StateCapture)
			h.values = h.values || !op.Line.NoValue
		}
		return h
	}
	var ledHeld, prefixHeld held
	if s != nil && s.Returned {
		// The environment after the trivia is that of the match too.
		ledHeld = heldOf(s.Led, ledLacks&(skipLacks|^StateBind))
	}
	if s != nil && len(s.Prefix) > 0 {
		prefixHeld = heldOf(s.Prefix, prefixLacks)
	}
	// results returns the results of the longest match of operators held as h, and names the names of the
	// locals that take them.
	results := func(h held) []Type {
		if !h.fields {
			return []Type{attempt}
		}
		ts := []Type{THandle(exec.Operator), TInt, TInt}
		if h.frames {
			ts = append(ts, THandle(exec.Frame))
		}
		if h.values {
			ts = append(ts, value)
		}
		return ts
	}
	names := func(h held) []string {
		if !h.fields {
			return []string{"a"}
		}
		ns := []string{"aop", "astart", "aend"}
		if h.frames {
			ns = append(ns, "aframe")
		}
		if h.values {
			ns = append(ns, "av")
		}
		return ns
	}
	// frameless is the frame of a line that writes none.
	frameless := func() Expr { return C("frame.open", Int(0), BoolC(false)) }
	// matchOf is the match of the operators op held as h in the locals names(h).
	matchOf := func(h held, op Expr) Expr {
		f, v := frameless(), Expr(Null(value))
		if h.frames {
			f = L("aframe")
		}
		if h.values {
			v = L("av")
		}
		return C(OpMatchOf, op, f, v, L("astart"), L("aend"))
	}
	// point is a backtracking point: start is its position, mark the whole point, nil where nothing that
	// runs after it binds a variable, recovers or inserts, and trail then the length of the trail, nil
	// where nothing writes a capture either.
	type point struct{ start, mark, trail Expr }
	whole := func(mark Expr) point { return point{start: C("frame.markPos", mark), mark: mark} }
	// restore goes back to p from code that lacks the state lacks.
	restore := func(b *Builder, p point, lacks LineState) {
		if !lacks.lacks(StateBind | StateRecover) {
			b.Do("reset", p.mark)
			return
		}
		b.SetReg(exec.Pos, p.start)
		if !lacks.lacks(StateCapture) {
			trail := p.trail
			if trail == nil {
				trail = C("frame.markTrail", p.mark)
			}
			b.Do("frame.undo", trail)
		}
	}
	// newPoint binds the point where code that lacks lacks begins to the local m0, or, where the whole
	// point is not needed, its position to start.
	newPoint := func(b *Builder, lacks LineState) point {
		if !lacks.lacks(StateBind | StateRecover) {
			return whole(b.Let("m0", C("frame.mark")))
		}
		p := point{start: b.Let("start", R(exec.Pos))}
		if !lacks.lacks(StateCapture) {
			p.trail = b.Let("trail", C("frame.trail"))
		}
		return p
	}
	// enterLine gives the line l a frame of its own and the cut flag of its own scope, and binds the
	// frame to the local f and what it replaces to prevFrame and prevCut. It returns the frame. A line
	// that writes no capture, or sets no cut flag, leaves the frame or the flag as it is.
	enterLine := func(b *Builder, l oprLine) Expr {
		captures, cuts := !l.lacks(StateCapture), !l.lacks(StateCut)
		f := frameless()
		if captures {
			b.Let("prevFrame", C("frame.current"))
		}
		if cuts {
			b.Let("prevCut", R(exec.Cut))
		}
		if captures {
			f = b.Let("f", C("frame.open", l.scope(), l.fresh()))
			b.Do("frame.use", L("f"))
		}
		if cuts {
			b.SetReg(exec.Cut, BoolC(false))
		}
		return f
	}
	// leaveLine binds the cut flag of the line that ran to the local cut and restores what enterLine
	// replaced.
	leaveLine := func(b *Builder, prevFrame, prevCut Expr) {
		b.Let("cut", R(exec.Cut))
		b.Do("frame.use", prevFrame)
		b.SetReg(exec.Cut, prevCut)
	}
	// framed runs the line l in a frame of its own, with the cut flag of its own scope, and binds
	// its value, success, frame and cut flag to the locals v, ok, f and cut, except the frame or the flag
	// that the line lacks. It returns the frame and the flag.
	framed := func(b *Builder, l oprLine, ok string) (f, cut Expr) {
		f = enterLine(b, l)
		b.LetN([]string{"v", ok}, l.match(r))
		if !l.lacks(StateCut) {
			cut = b.Let("cut", R(exec.Cut))
		}
		if !l.lacks(StateCapture) {
			b.Do("frame.use", L("prevFrame"))
		}
		if !l.lacks(StateCut) {
			b.SetReg(exec.Cut, L("prevCut"))
		} else {
			cut = BoolC(false)
		}
		return f, cut
	}
	// saveLine keeps what enterLine bound in the record st of a split form.
	saveLine := func(b *Builder, rec string) {
		b.Do(rec+".setPrevFrame", st, L("prevFrame"))
		b.Do(rec+".setPrevCut", st, L("prevCut"))
		b.Do(rec+".setF", st, L("f"))
	}
	// reach is the test of the threshold policy where an operand or the application of an operator
	// part ends (thr.reach), in a parse that keeps threshold entries of r. The functions of a static
	// rule that is no threshold rule leave it out.
	reach := func(b *Builder) {
		if s == nil || s.Threshold {
			b.If(C("rule.threshold", r), func(b *Builder) { b.Do("thr.reach", Int(1)) })
		}
	}
	// apply moves the parse to the end of the match a, with its environment and its recovered
	// errors, those of which the lines of a's list and the trivia before them lack left out: the
	// application of an operator part.
	apply := func(b *Builder, a Expr, lacks LineState) {
		b.SetReg(exec.Pos, C("opr.end", a))
		reach(b)
		if !lacks.lacks(StateBind) {
			b.Do("env.restore", C("opr.env", a))
		}
		if lacks.lacks(StateRecover) {
			return
		}
		b.IfElse(F(exec.Missing), func(b *Builder) { b.Do("opr.replay", a) }, func(b *Builder) {
			b.If(Not(C("rec.none", C("opr.errs", a))), func(b *Builder) { b.Do("rec.add", C("opr.errs", a)) })
		})
	}
	drop := dropRecovered

	// newest is the identity of the newest insertion event on the path, none outside the missing-token
	// mode, where the path is always empty.
	newest := func(b *Builder) Expr {
		b.Var("newest", TInt)
		b.If(F(exec.Missing), func(b *Builder) { b.Set("newest", C("missing.newest")) })
		return L("newest")
	}
	// settle binds the local a to the settled outcome of the iteration that begins at the backtracking
	// point m0: the carry when the iteration takes it, and otherwise the longest match of the operators
	// led after the trivia, which then replaces the carry.
	settle := func(b *Builder, m0, led Expr) {
		n := newest(b)
		b.LetN([]string{"a", "took"}, C("opr.take", n))
		b.If(Not(L("took")), func(b *Builder) {
			skipTrivia(b)
			b.Set("a", longestOf(led, true))
			b.Do("opr.keep", m0, L("a"), n)
		})
	}

	// skipEnter and skipLeave go around the trivia expression.
	skipEnter := func(b *Builder) {
		if skipLacks.lacks(StateBind | StateRecover | StateCapture) {
			b.Let("start", R(exec.Pos))
		} else {
			b.Let("m", C("frame.mark"))
		}
		b.SetReg(exec.Silent, Add(R(exec.Silent), Int(1)))
	}
	skipLeave := func(b *Builder) {
		b.SetReg(exec.Silent, Bin("-", R(exec.Silent), Int(1)))
		if skipLacks.lacks(StateBind | StateRecover | StateCapture) {
			b.If(Not(L("ok")), func(b *Builder) { b.SetReg(exec.Pos, L("start")) })
			return
		}
		b.IfElse(Not(L("ok")), func(b *Builder) { b.Do("reset", L("m")) }, func(b *Builder) { drop(b, L("m")) })
	}
	if s == nil || s.Skip {
		skip := m.AddFunc(name("skipTrivia"), []Param{P("r", rule)}, nil, []string{exec.Missing}, func(b *Builder) {
			if s == nil {
				b.If(Not(C("opr.hasSkip", r)), func(b *Builder) { b.Return() })
			}
			skipEnter(b)
			b.Let("ok", C("opr.skip", r))
			skipLeave(b)
		})
		skip.Doc = `skipTrivia skips the trivia of the Operators Rule r, if it has any, in a lookahead: a failed skip
leaves the parse as it was, and one that matches discards the errors recovered in it, as a
lookahead does.`
	}

	// passOver records what the line of the operator op, which the row of the position leaves out,
	// records when it is evaluated there: the expectations of its first terminals, in order. It
	// counts them in the local k of the function, an integer.
	passOver := func(b *Builder, op Expr) {
		b.For("firsts", Assign("k", Int(0)), Lt(L("k"), C("opr.firsts", op)), Assign("k", Add(L("k"), Int(1))), func(b *Builder) {
			b.Do("expect", R(exec.Pos), C("opr.first", op, L("k")))
		})
	}
	// candidate settles the operator op of a longest match after its line ran, with the value and
	// success in the locals v and ok and the cut flag in cut.
	longestFeats := []string{exec.Budget, exec.Missing, exec.Units}
	candidate := func(b *Builder, op Expr, sop *StaticOperator, p point, h held, f, cut, best Expr, setBest func(*Builder, Expr), setFailed func(*Builder)) {
		m0, start := p.mark, p.start
		infix := Expr(C("opr.infix", op))
		var lacks LineState
		if sop != nil {
			infix, lacks = BoolC(sop.Infix), sop.Line.Lacks
		}
		// An empty prefix or postfix match could be applied forever.
		b.Let("matched", And(L("ok"), Not(And(Eq(R(exec.Pos), start), Not(infix)))))
		longer := Bin("||", Not(C("opr.found", best)), Bin(">", R(exec.Pos), C("opr.end", best)))
		if h.fields {
			longer = Bin(">", R(exec.Pos), L("aend"))
		}
		b.If(And(L("matched"), longer), func(b *Builder) {
			if h.fields {
				b.Set("aop", op)
				b.Set("aend", R(exec.Pos))
				if h.frames {
					b.Set("aframe", f)
				}
				if h.values {
					b.Set("av", L("v"))
				}
				return
			}
			if !lacks.lacks(StateRecover) {
				b.If(F(exec.Units), func(b *Builder) { takeEntries(b, C("frame.markRec", m0)) })
			}
			errs := C("rec.since", C("frame.markRec", m0))
			b.IfElse(F(exec.Missing), func(b *Builder) {
				setBest(b, C("opr.attemptMissing", op, f, L("v"), start, cut, errs, C("frame.markMissing", m0)))
			}, func(b *Builder) { setBest(b, C("opr.attempt", op, f, L("v"), start, cut, errs)) })
		})
		if !lacks.lacks(StateCut) {
			b.If(And(Not(L("matched")), cut), setFailed)
		}
		slots := Expr(C("frame.slots", f))
		if sop != nil {
			slots = Int(int64(sop.Line.Slots))
		}
		b.IfElse(Eq(slots, Int(0)), func(b *Builder) { restore(b, p, lacks) }, func(b *Builder) {
			// The reset undoes the captures of this candidate; they are restored. Nothing parses
			// between saving and restoring them.
			b.Do("frame.save", f)
			restore(b, p, lacks)
			b.Do("frame.restore", f)
		})
	}

	// longestBody is the longest match of the operators l, whose dispatch table is t. It reads the row
	// of the position at the first operator that a row leaves out, after the check of the units there:
	// the read demands the unit at the position, as the first terminal of that operator does in the
	// match of every operator, and an operator before it can count units, call rules and reach a limit
	// before the input is demanded. The functions of a static rule read the table if dispatch, and test
	// the row only for the operators that a row leaves out (ops). The form over a table of the rule
	// reads t if it is not the null table, in a loop of its own, so that the loop of a list without a
	// table tests nothing more.
	longestBody := func(b *Builder, l, t Expr, ops []StaticOperator, dispatch bool, lacks LineState, h held) {
		var p point
		if h.fields {
			p = newPoint(b, lacks)
			b.Var("aop", THandle(exec.Operator))
			b.Let("aend", Int(-1))
			if h.frames {
				b.Var("aframe", THandle(exec.Frame))
			}
			if h.values {
				b.Var("av", value)
			}
		} else {
			// An attempt holds the environment and what the line recovered since the whole point.
			b.Let("m0", C("frame.mark"))
			p = point{mark: L("m0"), start: b.Let("start", C("frame.markPos", L("m0")))}
			b.Var("best", attempt)
		}
		if !lacks.lacks(StateCut) {
			b.Var("cutFailed", TBool)
		}
		row := L("row")
		if s == nil || dispatch {
			b.Var("k", TInt)
			b.Var("row", THandle(exec.Row))
		}
		run := func(b *Builder, op Expr, sop *StaticOperator) {
			f, cut := framed(b, lineOf(C("opr.line", op), sop), "ok")
			candidate(b, op, sop, p, h, f, cut, L("best"), func(b *Builder, x Expr) { b.Set("best", x) },
				func(b *Builder) { b.Set("cutFailed", BoolC(true)) })
		}
		// try runs the operator op, or passes over it if the condition of runs, when not nil, is
		// false. The check of the units comes first either way, where the match of every operator has
		// it: an operator passed over counts nothing, so the checks see the units that those of the
		// plain match see. A row that runs reads is read after the check.
		try := func(b *Builder, op Expr, sop *StaticOperator, runs func(b *Builder, op Expr) Expr) {
			check(b)
			op = b.Let("op", op)
			if runs == nil {
				run(b, op, sop)
				return
			}
			b.IfElse(runs(b, op), func(b *Builder) { run(b, op, sop) }, func(b *Builder) { passOver(b, op) })
		}
		if s == nil {
			b.Var("i", TInt)
			chargeLines(b, l)
			b.If(C("opr.dispatches", t), func(b *Builder) {
				b.Var("read", TBool)
				b.For("selected", Assign("i", Int(0)), Lt(L("i"), C("opr.count", l)), Assign("i", Add(L("i"), Int(1))), func(b *Builder) {
					try(b, C("opr.at", l, L("i")), nil, func(b *Builder, op Expr) Expr {
						b.Let("runs", BoolC(true))
						b.If(Bin(">", C("opr.firsts", op), Int(0)), func(b *Builder) {
							b.If(Not(L("read")), func(b *Builder) {
								b.Set("row", C("opr.row", t))
								b.Set("read", BoolC(true))
							})
							b.Set("runs", C("opr.runs", row, L("i")))
						})
						return L("runs")
					})
				})
				b.Do("opr.setCutFailed", L("cutFailed"))
				b.Return(L("best"))
			})
			b.For("each", Assign("i", Int(0)), Lt(L("i"), C("opr.count", l)), Assign("i", Add(L("i"), Int(1))), func(b *Builder) {
				try(b, C("opr.at", l, L("i")), nil, nil)
			})
		} else {
			b.If(F(exec.Budget), func(b *Builder) { b.Do("budget.charge", U64(uint64(len(ops)))) })
			// The operators in declaration order, unrolled: each in a block of its own. The first that a
			// row leaves out reads the row.
			first := slices.IndexFunc(ops, func(op StaticOperator) bool { return op.Passed })
			for i := range ops {
				var runs func(b *Builder, op Expr) Expr
				if ops[i].Passed {
					runs = func(b *Builder, _ Expr) Expr {
						if i == first {
							b.Set("row", C("opr.row", t))
						}
						return C("opr.runs", row, Int(int64(i)))
					}
				}
				b.Block("", func(b *Builder) { try(b, C("opr.at", l, Int(int64(i))), &ops[i], runs) })
			}
		}
		if !lacks.lacks(StateCut) {
			b.Do("opr.setCutFailed", L("cutFailed"))
		}
		if h.fields {
			rs := []Expr{L("aop"), p.start, L("aend")}
			if h.frames {
				rs = append(rs, L("aframe"))
			}
			if h.values {
				rs = append(rs, L("av"))
			}
			b.Return(rs...)
			return
		}
		b.Return(L("best"))
	}
	const longestDoc = ` tries the operators of l from the position and returns the longest match, the first
declared among equals, or the null attempt; it records in the parser whether a candidate failed after a
cut (opr.cutFailed). The parse is left at the
position, with the captures of each candidate in its frame. With a dispatch table it runs the operators
that the row of the next character holds and passes over the others, which fail there at their first
terminals, recording the expectations that they record (opr.firsts). It reads the row at the first
operator that a row can leave out, after the operators before it ran, where that operator demands the
character: the match makes what the match of every operator makes, in the same order.`
	if s == nil {
		longest := m.AddFunc("longest", []Param{P("l", list), P("t", table)}, []Type{attempt}, longestFeats, func(b *Builder) { longestBody(b, L("l"), L("t"), nil, false, 0, held{}) })
		longest.Doc = "longest" + strings.Replace(longestDoc, "With a dispatch table", "With a dispatch table t, of l,", 1)
	} else {
		led := m.AddFunc(name("longestLed"), []Param{P("r", rule)}, results(ledHeld), longestFeats, func(b *Builder) {
			longestBody(b, C("opr.led", r), C("opr.ledTable", r), s.Led, s.LedTable, ledLacks, ledHeld)
		})
		led.Doc = name("longestLed") + strings.Replace(longestDoc, "of l", "of opr.led(r)", 1)
		if !s.noPrefix() {
			prefix := m.AddFunc(name("longestPrefix"), []Param{P("r", rule)}, results(prefixHeld), longestFeats, func(b *Builder) {
				longestBody(b, C("opr.prefix", r), C("opr.prefixTable", r), s.Prefix, s.PrefixTable, prefixLacks, prefixHeld)
			})
			prefix.Doc = name("longestPrefix") + strings.Replace(longestDoc, "of l", "of opr.prefix(r)", 1)
		}
	}

	// The steps of the Operators Rule loop that the recursive and the split forms share. An exit ends
	// a step: fail fails the expression, brk ends the loop with the left operand, and next goes on.
	type exits struct{ fail, brk, next func(*Builder) }
	// loopState names where a step of the loop reads and writes the state of the expression: bound is
	// the tightest level that may follow the start or the last operator applied, and guard is where
	// the expression began when it is the right operand of an infix operator applied without
	// consuming input, and -1 otherwise.
	type loopState struct {
		a, m0, start, min, lastNone, bound, guard Expr
		setLastNone, setBound                     func(*Builder, Expr)
		// hold, if not nil, binds the match that the step applies, which a stays only until a line runs. It
		// returns nil when it holds the match field by field, and then moves the parse to its end.
		hold func(*Builder) Expr
		// consumes reports that every line consumes input when it matches: an application always moves
		// the position, so the step reads neither start nor guard.
		consumes bool
		// lacks is the state that the operators and the trivia lack. refuse, if not nil, goes back to m0
		// from an iteration that applied nothing, and back from one whose right operand failed.
		lacks        LineState
		refuse, back func(*Builder)
	}
	// refused and failedBack are refuse and back of a step, or the reset to its point.
	refused := func(b *Builder, s loopState) {
		if s.refuse != nil {
			s.refuse(b)
			return
		}
		b.Do("reset", s.m0)
	}
	failedBack := func(b *Builder, s loopState) {
		if s.back != nil {
			s.back(b)
			return
		}
		b.Do("reset", s.m0)
	}
	// ledStep settles the match a of the loop: it ends the loop, or applies the operator, and ends the
	// step for a postfix operator or else binds the level of the right operand to the local rmin.
	// rminOf binds the minimum binding level of the right operand of the infix operator op of the level
	// level to the local rmin.
	rminOf := func(b *Builder, op, level Expr) {
		b.Let("rmin", level)
		b.If(C("opr.right", op), func(b *Builder) { b.Set("rmin", Bin("-", L("rmin"), Int(1))) })
	}
	// rhsFailed ends the step whose right operand failed: an operator that cut fails the expression,
	// and otherwise the loop ends before the operator.
	rhsFailed := func(b *Builder, s loopState, x exits) {
		if !s.lacks.lacks(StateCut) {
			b.If(C("opr.cut", s.a), x.fail)
		}
		failedBack(b, s)
		x.brk(b)
	}
	// carriedFailure ends the step that takes a recorded failure of its right operand. It checks no
	// cut: a level whose operator passed one fails when the right operand fails, and the failure ends
	// where the carry is restored (an infix operand), cleared by a backtrack before its position (a
	// prefix operand that passed no cut) or dropped with the activation, so no level takes the
	// failure that such an operator recorded.
	carriedFailure := func(b *Builder, s loopState, x exits) {
		b.Comment("The operator of a recorded failure passed no cut (Operator Carries proof, Theorem: Carries Keep the Outcome).")
		refused(b, s)
		x.brk(b)
	}
	// restoreFailed restores the carry saved before the right operand of op, which failed with the
	// minimum rmin, and records the failure in it, for the levels around that took the same carry.
	restoreFailed := func(b *Builder, saved, op, rmin Expr) {
		b.Do("opr.setCarry", saved)
		b.Do("opr.recordFailure", op, rmin)
	}
	ledStep := func(b *Builder, s loopState, x exits, build func(b *Builder, lhs, rhs Expr), lhs Expr) {
		a := s.a
		b.If(Not(C("opr.found", a)), func(b *Builder) {
			if s.lacks.lacks(StateCut) {
				refused(b, s)
				x.brk(b)
				return
			}
			b.Let("failed", C("opr.cutFailed"))
			refused(b, s)
			b.If(L("failed"), x.fail)
			x.brk(b)
		})
		op := b.Let("op", C("opr.op", a))
		level := b.Let("level", C("opr.level", op))
		b.If(Bin("||", Bin("||", Bin("<=", level, s.min), Bin(">", level, s.bound)), And(C("opr.nonAssoc", op), Eq(level, s.lastNone))), func(b *Builder) {
			refused(b, s)
			x.brk(b)
		})
		// The right operand of an infix operator applied without consuming input does not apply an
		// empty operator again before it consumes input: it would begin the same expression at the
		// same position without end.
		if !s.consumes {
			b.If(And(Eq(s.start, s.guard), Eq(C("opr.end", a), s.start)), func(b *Builder) {
				refused(b, s)
				x.brk(b)
			})
		}
		if s.hold != nil {
			a = s.hold(b)
		}
		if a != nil {
			apply(b, a, s.lacks)
		}
		b.If(C("opr.postfix", op), func(b *Builder) {
			build(b, lhs, nil)
			s.setLastNone(b, Int(-1))
			s.setBound(b, Int(unbounded))
			if !s.consumes {
				b.If(Eq(R(exec.Pos), s.start), x.brk)
			}
			x.next(b)
		})
		rminOf(b, op, level)
	}
	// rhsFollows records for the right operand whether its operator consumed no input. The record is for
	// the next expression that begins, so a step makes it only when nothing can end the step before the
	// right operand begins: a step that made it and then took a recorded failure would leave it to an
	// expression that is no right operand.
	rhsFollows := func(b *Builder, s loopState) { b.Do("opr.setAfterEmpty", Eq(R(exec.Pos), s.start)) }
	// guardAt binds where the expression that begins here is guarded (see loopState) to the place
	// set, and clears the record that rhsFollows made for it.
	guardAt := func(b *Builder, init, set func(b *Builder, x Expr)) {
		init(b, Int(-1))
		b.If(C("opr.afterEmpty"), func(b *Builder) { set(b, R(exec.Pos)) })
		b.Do("opr.setAfterEmpty", BoolC(false))
	}
	// rhsApplied applies the infix operator op to its right operand in the local rhs.
	rhsApplied := func(b *Builder, s loopState, op, level Expr, x exits, build func(b *Builder, lhs, rhs Expr), lhs Expr) {
		build(b, lhs, L("rhs"))
		s.setLastNone(b, Int(-1))
		b.If(C("opr.nonAssoc", op), func(b *Builder) { s.setLastNone(b, level) })
		// The right operand takes every operator that binds tighter than the operator's own level, so
		// when one that does follows, the right operand refused it (a non-associative operator
		// there does not chain, and an operator whose right operand fails is not applied): it cannot
		// apply to the operator and its operands as a whole either. bound is the tightest level that
		// can still follow.
		b.Let("rbound", level)
		b.If(C("opr.right", op), func(b *Builder) { b.Set("rbound", Bin("-", L("rbound"), Int(1))) })
		s.setBound(b, L("rbound"))
		if s.consumes {
			return
		}
		// An application that consumed no input ends the loop, as an empty iteration ends a
		// repetition: otherwise an operator that can match empty after an operand that can
		// loops forever.
		b.If(Eq(R(exec.Pos), s.start), x.brk)
	}
	// rhsStep ends the step of an infix operator with its right operand in the locals rhs and rok.
	rhsStep := func(b *Builder, s loopState, op, level Expr, x exits, build func(b *Builder, lhs, rhs Expr), lhs Expr) {
		b.If(Not(L("rok")), func(b *Builder) { rhsFailed(b, s, x) })
		rhsApplied(b, s, op, level, x, build, lhs)
	}
	// prefixRhs ends the application of the prefix operator of a with its operand in the locals rhs
	// and rok: done returns the application, failed fails the start, and otherwise the parse is back
	// at m0.
	prefixRhs := func(b *Builder, a Expr, p point, done, failed func(*Builder)) {
		b.If(L("rok"), done)
		if !prefixLacks.lacks(StateCut) {
			b.If(C("opr.cut", a), failed)
		}
		restore(b, p, exprLacks)
		if s != nil && s.Returned {
			// No level takes the outcomes of the operand: the operand line that follows settles its own.
			return
		}
		// The iterations of the operand ran after m0, where no iteration of the activation goes on.
		if p.mark != nil {
			b.Do("opr.backtrack", C("frame.markPos", p.mark))
		} else {
			b.Do("opr.backtrack", p.start)
		}
	}
	// operandEnd ends the operand line that ran: matched returns its value, failed fails the start.
	operandEnd := func(b *Builder, p point, lacks LineState, matched, failed func(*Builder)) {
		b.If(L("ok"), func(b *Builder) {
			reach(b)
			matched(b)
		})
		restore(b, p, lacks)
		if !lacks.lacks(StateCut) {
			b.If(L("cut"), failed)
		}
	}

	forms := []bool{false, true}
	if s != nil {
		forms = []bool{s.Typed}
	}
	for _, typed := range forms {
		suffix, feats := "", []string{exec.Budget, exec.Missing, exec.Units}
		valResults := []Type{value, TBool}
		if typed {
			suffix, feats = "Typed", []string{exec.Budget, exec.Missing, exec.Typed, exec.Units}
		}
		parseName, levelName := name("operatorsParse"+suffix), name("operatorsLevel"+suffix)
		exprName, nudName := name("operatorsExpr"+suffix), name("operatorsNud"+suffix)
		// vals says how the functions hold the values of the rule in registers of its own type, val is
		// the type of the values, and none the value of a function that fails or of an operand that an
		// operator does not have.
		var vals *StaticValues
		val, none := value, Expr(Null(value))
		if s != nil && typed && s.Values != nil {
			vals, val, none = s.Values, s.Values.Type, L("none")
			valResults = []Type{val, TBool}
		}
		// declare declares what none reads in a function of the form.
		declare := func(b *Builder) {
			if vals != nil {
				b.Var("none", val)
			}
		}
		fail := func(b *Builder, typed bool) {
			if typed {
				b.Return(none, Int(0), BoolC(false))
				return
			}
			b.Return(none, BoolC(false))
		}
		applyName := "opr.build"
		if s != nil && s.Ends {
			applyName = OpApply
		}
		// build binds lhs, and lstart for typed values, to the application of the operator of a. A
		// postfix operator has no right operand.
		build := func(b *Builder, lhs, rhs Expr) {
			if rhs == nil {
				rhs = none
			}
			if ledHeld.fields {
				b.Let("a", matchOf(ledHeld, L("op")))
			}
			if vals != nil {
				// An application that makes its value starts where its left operand does.
				b.SetN([]Place{{Name: "lhs"}, {Name: "lstart"}}, CI(OpApplyValue, vals.Apply, L("a"), lhs, L("lstart"), rhs))
				return
			}
			if typed {
				b.SetN([]Place{{Name: "lhs"}, {Name: "lstart"}}, C("opr.buildTyped", r, L("a"), lhs, L("lstart"), rhs))
				return
			}
			b.Set("lhs", C(applyName, r, L("a"), lhs, rhs))
		}

		returned := s != nil && s.Returned
		parse := m.AddFunc(parseName, []Param{P("r", rule), P("min", TInt)}, valResults, feats, func(b *Builder) {
			// The carry of the caller, which the activation gives back when it ends. An activation that
			// returns its outcomes leaves none, so that nothing keeps the match after it.
			begin := func(b *Builder) {
				b.Let("outer", C("opr.carry"))
				b.Do("opr.clearCarry")
			}
			end := func(b *Builder) { b.Do("opr.setCarry", L("outer")) }
			if returned {
				begin, end = func(*Builder) {}, func(b *Builder) { b.Do(OpSettleNone) }
			}
			begin(b)
			b.IfElse(F(exec.Missing), func(b *Builder) {
				// The #missing sites of the lines insert for the activation, which begins here.
				act := b.Let("act", C("missing.activation"))
				b.Do("missing.setActivation", R(exec.Pos))
				b.LetN([]string{"v", "ok"}, C(levelName, r, L("min")))
				b.Do("missing.setActivation", act)
				end(b)
				b.Return(L("v"), L("ok"))
			}, func(b *Builder) {
				b.LetN([]string{"v", "ok"}, C(levelName, r, L("min")))
				end(b)
				b.Return(L("v"), L("ok"))
			})
		})
		parse.Doc = parseName + ` parses an expression of the Operators Rule r with operators that bind tighter than
min, as the body of r: an activation of its own, which begins with an empty carry and gives the carry of
its caller back when it returns, so that no carry passes into or out of it. In the missing-token mode
the activation also begins at the position for the #missing sites of the lines, and gives the
activation of its caller back when it returns.`
		if returned {
			parse.Doc = parseName + ` parses an expression of the Operators Rule r with operators that bind tighter than
min, as the body of r: an activation of its own, whose levels leave the outcomes that end them to each
other, and which leaves none to its caller. In the missing-token mode the activation also begins at the
position for the #missing sites of the lines, and gives the activation of its caller back when it
returns.`
		}
		level := m.AddFunc(levelName, []Param{P("r", rule), P("min", TInt)}, valResults, feats, func(b *Builder) {
			b.Do("depth.enter")
			b.LetN([]string{"v", "ok"}, C(exprName, r, L("min")))
			b.Do("depth.exit")
			b.Return(L("v"), L("ok"))
		})
		level.Doc = levelName + ` parses an expression of the Operators Rule r with operators that bind tighter than
min, as a level of the activation that calls it. Each level of its recursion (the operand of a prefix
operator, the right operand of an infix operator) counts against the nesting limit, like the entry of a
recursive rule.`

		expr := m.AddFunc(exprName, []Param{P("r", rule), P("min", TInt)}, valResults, feats, func(b *Builder) {
			declare(b)
			if !returned {
				guardAt(b, func(b *Builder, x Expr) { b.Let("guard", x) }, func(b *Builder, x Expr) { b.Set("guard", x) })
			}
			if typed {
				b.LetN([]string{"lhs", "lstart", "ok"}, C(nudName, r))
			} else {
				b.LetN([]string{"lhs", "ok"}, C(nudName, r))
			}
			b.If(Not(L("ok")), func(b *Builder) { b.Return(none, BoolC(false)) })
			// Without an infix or postfix operator nothing can follow the start: the loop would only
			// evaluate the skip again at every level of a chain of prefix operators.
			if s == nil {
				b.Let("led", C("opr.led", r))
				b.If(Eq(C("opr.count", L("led")), Int(0)), func(b *Builder) { b.Return(L("lhs"), BoolC(true)) })
			} else if len(s.Led) == 0 {
				b.Return(L("lhs"), BoolC(true))
			}
			b.Let("lastNone", Int(-1))
			b.Let("bound", C("opr.nudBound"))
			if returned {
				// A start that is a prefix application ends where the level of its operand did, whose
				// outcome is that of the first iteration; an operand line bounds nothing and settles none.
				b.Let("took", Bin("!=", L("bound"), Int(unbounded)))
				b.Loop("loop", func(b *Builder) {
					check(b)
					p := newPoint(b, exprLacks)
					b.If(Not(L("took")), func(b *Builder) {
						skipTrivia(b)
						if !ledHeld.fields {
							b.Do(OpSettle, longestOf(nil, true))
							return
						}
						b.LetN(names(ledHeld), longestOf(nil, true))
						f, v := Expr(Null(THandle(exec.Frame))), Expr(Null(value))
						if ledHeld.frames {
							f = L("aframe")
						}
						if ledHeld.values {
							v = L("av")
						}
						b.Do(OpSettleMatch, L("aop"), f, v, L("astart"), L("aend"))
					})
					s := loopState{a: C(OpSettled), lacks: ledLacks & (skipLacks | ^StateBind),
						// Only the trivia ran: the longest match goes back to its start.
						refuse: func(b *Builder) { restore(b, p, skipLacks|StateRecover) },
						back:   func(b *Builder) { restore(b, p, exprLacks) },
						m0:     p.mark, min: L("min"), lastNone: L("lastNone"), bound: L("bound"),
						setLastNone: func(b *Builder, x Expr) { b.Set("lastNone", x) },
						setBound:    func(b *Builder, x Expr) { b.Set("bound", x) },
						hold: func(b *Builder) Expr {
							if !ledHeld.fields {
								return b.Let("a", C(OpSettled))
							}
							b.Let("astart", C(OpStart, C(OpSettled)))
							b.Let("aend", C("opr.end", C(OpSettled)))
							if ledHeld.frames {
								b.Let("aframe", C(OpFrame, C(OpSettled)))
							}
							if ledHeld.values {
								b.Let("av", C(OpValue, C(OpSettled)))
							}
							b.SetReg(exec.Pos, L("aend"))
							reach(b)
							return nil
						},
						consumes: true}
					x := exits{fail: func(b *Builder) { b.Return(none, BoolC(false)) },
						brk: func(b *Builder) { b.Break("loop") },
						next: func(b *Builder) {
							b.Set("took", BoolC(false))
							b.Continue("loop")
						}}
					ledStep(b, s, x, build, L("lhs"))
					b.LetN([]string{"rhs", "rok"}, C(levelName, r, L("rmin")))
					s.a = L("a")
					b.If(Not(L("rok")), func(b *Builder) {
						// The levels around go on before the operator, where one that admits it would parse the
						// same right operand and fail with it: no operator applies there (Operator Carries
						// proof, Theorem: Carries Keep the Outcome).
						b.Do(OpSettleNone)
						rhsFailed(b, s, x)
					})
					rhsApplied(b, s, L("op"), L("level"), x, build, L("lhs"))
					b.Set("took", BoolC(true))
				})
				b.Return(L("lhs"), BoolC(true))
				return
			}
			b.Loop("loop", func(b *Builder) {
				check(b)
				b.Let("m0", C("frame.mark"))
				start := b.Let("start", C("frame.markPos", L("m0")))
				settle(b, L("m0"), L("led"))
				a := L("a")
				p := point{mark: L("m0"), start: start}
				s := loopState{a: a, m0: L("m0"), lacks: ledLacks & (skipLacks | ^StateBind),
					refuse: func(b *Builder) { restore(b, p, skipLacks|StateRecover) },
					back:   func(b *Builder) { restore(b, p, exprLacks) },
					start:  start, min: L("min"), lastNone: L("lastNone"), bound: L("bound"), guard: L("guard"),
					setLastNone: func(b *Builder, x Expr) { b.Set("lastNone", x) },
					setBound:    func(b *Builder, x Expr) { b.Set("bound", x) }}
				x := exits{fail: func(b *Builder) { b.Return(none, BoolC(false)) },
					brk: func(b *Builder) { b.Break("loop") }, next: func(b *Builder) { b.Continue("loop") }}
				ledStep(b, s, x, build, L("lhs"))
				// A right operand that failed after the carried outcome fails again, and is not parsed.
				b.If(C("opr.failed", L("op"), L("rmin")), func(b *Builder) { carriedFailure(b, s, x) })
				rhsFollows(b, s)
				b.Let("saved", C("opr.carry"))
				b.LetN([]string{"rhs", "rok"}, C(levelName, r, L("rmin")))
				b.If(Not(L("rok")), func(b *Builder) { restoreFailed(b, L("saved"), L("op"), L("rmin")) })
				rhsStep(b, s, L("op"), L("level"), x, build, L("lhs"))
			})
			b.Return(L("lhs"), BoolC(true))
		})
		expr.Doc = exprName + ` parses an operand, or a prefix application, and then applies the operators that
follow it while they bind tighter than min: the longest operator match wins, a non-associative
operator does not apply again at its own level, a right-associative one parses its right operand at
one level less, and a failed right operand ends the loop before the operator unless the operator cut.
An operator that binds tighter than the last one applied, or than the prefix operator of the start,
ends the loop: its right operand refused it, so it cannot apply to the operator as a whole.`

		nudResults := valResults
		if typed {
			nudResults = []Type{val, TInt, TBool}
		}
		nud := m.AddFunc(nudName, []Param{P("r", rule)}, nudResults, feats, func(b *Builder) {
			declare(b)
			skipTrivia(b)
			nudLacks := operandLacks
			if s != nil && len(s.Prefix) > 0 {
				// The operand of a prefix operator is an expression of the rule.
				nudLacks = exprLacks
			}
			p := newPoint(b, nudLacks)
			if p.mark != nil {
				p.start = b.Let("start", p.start)
			}
			start := p.start
			if s == nil || !s.noPrefix() {
				b.LetN(names(prefixHeld), longestOf(C("opr.prefix", r), false))
				a, op, found := L("a"), Expr(C("opr.op", L("a"))), Expr(C("opr.found", L("a")))
				if prefixHeld.fields {
					op, found = L("aop"), Bin(">=", L("aend"), Int(0))
				}
				b.IfElse(found, func(b *Builder) {
					if prefixHeld.fields {
						b.SetReg(exec.Pos, L("aend"))
						reach(b)
					} else {
						apply(b, a, prefixLacks)
					}
					b.LetN([]string{"rhs", "rok"}, C(levelName, r, C("opr.level", op)))
					prefixRhs(b, a, p, func(b *Builder) {
						b.Do("opr.setNudBound", C("opr.level", op))
						if prefixHeld.fields {
							b.Let("a", matchOf(prefixHeld, op))
						}
						if vals != nil {
							// The application of a prefix operator starts where the operator does.
							b.LetN([]string{"x", "xstart"}, CI(OpApplyValue, vals.Apply, a, none, C(OpPosition, start), L("rhs")))
							b.Return(L("x"), L("xstart"), BoolC(true))
							return
						}
						if typed {
							b.LetN([]string{"x", "xstart"}, C("opr.buildTyped", r, a, Null(value), Int(0), L("rhs")))
							b.Return(L("x"), L("xstart"), BoolC(true))
							return
						}
						b.Return(C(applyName, r, a, Null(value), L("rhs")), BoolC(true))
					}, func(b *Builder) { fail(b, typed) })
				}, func(b *Builder) {
					if !prefixLacks.lacks(StateCut) {
						b.If(C("opr.cutFailed"), func(b *Builder) { fail(b, typed) })
					}
				})
			}
			operand := func(b *Builder, i Expr, sl *StaticLine) {
				charge(b)
				check(b)
				if sl != nil && sl.Value {
					// The line keeps its captures itself: it has the cut flag of its own scope, and no frame.
					if !sl.Lacks.lacks(StateCut) {
						b.Let("prevCut", R(exec.Cut))
						b.SetReg(exec.Cut, BoolC(false))
					}
					run := StaticRun{Line: sl.Line}
					if vals != nil {
						run.Type = val
					}
					b.LetN([]string{"v", "ok"}, CI(OpRunValue, run, r))
					if !sl.Lacks.lacks(StateCut) {
						b.Let("cut", R(exec.Cut))
						b.SetReg(exec.Cut, L("prevCut"))
					}
					operandEnd(b, p, sl.Lacks, func(b *Builder) {
						b.Do("opr.setNudBound", Int(unbounded))
						switch {
						case vals != nil && sl.Passes:
							b.Return(L("v"), C(OpValueStart, L("v")), BoolC(true))
						case vals != nil:
							b.Return(L("v"), C(OpPosition, start), BoolC(true))
						case typed:
							b.Return(L("v"), start, BoolC(true))
						default:
							b.Return(L("v"), BoolC(true))
						}
					}, func(b *Builder) { fail(b, typed) })
					return
				}
				end := sl != nil && sl.End
				o := Expr(C("opr.operand", r, i))
				if !end {
					o = b.Let("o", o)
				}
				l := oprLine{x: o, s: sl}
				f, _ := framed(b, l, "ok")
				var lacks LineState
				if sl != nil {
					lacks = sl.Lacks
				}
				operandEnd(b, p, lacks, func(b *Builder) {
					b.Do("opr.setNudBound", Int(unbounded))
					if typed {
						b.Return(C("opr.lineValue", r, o, f, L("v"), start), start, BoolC(true))
						return
					}
					if end {
						if sl.Slots == 0 {
							f = Null(THandle(exec.Frame))
						}
						b.Return(CI(OpEndLine, sl.Line, r, f, L("v"), start), BoolC(true))
						return
					}
					b.Return(C("opr.lineValue", r, o, f, L("v"), start), BoolC(true))
				}, func(b *Builder) { fail(b, typed) })
			}
			if s == nil {
				b.Var("i", TInt)
				b.For("each", Assign("i", Int(0)), Lt(L("i"), C("opr.operands", r)), Assign("i", Add(L("i"), Int(1))), func(b *Builder) {
					operand(b, L("i"), nil)
				})
			} else {
				// The operand lines in declaration order, unrolled: each in a block of its own.
				for i := range s.Operands {
					b.Block("", func(b *Builder) { operand(b, Int(int64(i)), &s.Operands[i]) })
				}
			}
			fail(b, typed)
		})
		nud.Doc = nudName + ` parses the start of an expression of the Operators Rule r: the application of the
longest prefix operator to its operand, or else the first operand line that matches. A failure after
a cut fails the expression.`
		if typed {
			nud.Doc += ` Besides its value it returns where the value starts: a value that is not a node has no
span of its own.`
		}
	}

	if s != nil {
		return
	}
	// The split forms of the engine's iterative VM, which does not recurse: each function is a step
	// between two points where the VM runs a line, a skip or an expression, built from the steps of
	// the recursive forms, with what the next step needs in a record that the caller holds.
	split := func(name string, params []Param, results []Type, doc string, body func(b *Builder)) {
		m.AddFunc(name, params, results, longestFeats, body).Doc = doc
	}
	longestSt, nudSt, exprSt := P("st", THandle(exec.LongestState)), P("st", THandle(exec.NudState)), P("st", THandle(exec.ExprState))
	lg := func(field string) Expr { return C("oprLongest."+field, st) }
	nd := func(field string) Expr { return C("oprNud."+field, st) }
	ex := func(field string) Expr { return C("oprExpr."+field, st) }

	split("triviaBegin", nil, []Type{THandle(exec.Backtrack)}, `triviaBegin begins the trivia of an Operators Rule: the
caller runs the trivia expression and passes the mark to triviaEnd.`, func(b *Builder) {
		skipEnter(b)
		b.Return(L("m"))
	})
	split("triviaEnd", []Param{P("m", THandle(exec.Backtrack)), P("ok", TBool)}, nil, `triviaEnd ends the trivia that triviaBegin
began, whose expression reported ok, as skipTrivia does.`, skipLeave)

	split("longestBegin", []Param{longestSt, P("l", list), P("t", table)}, nil, `longestBegin begins the longest match of the
operators l, whose dispatch table is t, at the position, in the empty record st.`, func(b *Builder) {
		b.Do("oprLongest.setL", st, L("l"))
		b.Do("oprLongest.setM0", st, C("frame.mark"))
		b.Do("oprLongest.setT", st, L("t"))
		chargeLines(b, L("l"))
	})
	// nextLine ends a step of the match: it returns the line of the next operator, or false after the
	// last one.
	nextLine := func(b *Builder) {
		// The operators that the row of the position leaves out are passed over here, each after the
		// check of the units that the match of every operator has before it. The step reads the row at
		// its first operator that a row can leave out, as longest does at the first of the match: a
		// later step reads it again at the same position, where the read demands nothing new. An
		// operator of a list without a table has no first terminals (opr.firsts).
		b.Var("k", TInt)
		b.Var("row", THandle(exec.Row))
		b.Var("read", TBool)
		b.Loop("pass", func(b *Builder) {
			b.If(Eq(lg("i"), C("opr.count", lg("l"))), func(b *Builder) {
				b.Do("opr.setCutFailed", lg("cutFailed"))
				b.Return(Null(line), BoolC(false))
			})
			check(b)
			cand := b.Let("cand", C("opr.at", lg("l"), lg("i")))
			b.If(Eq(C("opr.firsts", cand), Int(0)), func(b *Builder) { b.Break("pass") })
			b.If(Not(L("read")), func(b *Builder) {
				b.Set("row", C("opr.row", lg("t")))
				b.Set("read", BoolC(true))
			})
			b.If(C("opr.runs", L("row"), lg("i")), func(b *Builder) { b.Break("pass") })
			passOver(b, cand)
			b.Do("oprLongest.setI", st, Add(lg("i"), Int(1)))
		})
		op := b.Let("nextOp", C("opr.at", lg("l"), lg("i")))
		enterLine(b, oprLine{x: C("opr.line", op)})
		saveLine(b, "oprLongest")
		b.Return(C("opr.line", op), BoolC(true))
	}
	split("longestNext", []Param{longestSt}, []Type{line, TBool}, `longestNext returns the first line of the match st,
which the caller runs and passes to longestStep, and false if it has none.`, nextLine)
	split("longestStep", []Param{longestSt, P("v", value), P("ok", TBool)}, []Type{line, TBool}, `longestStep ends the line
of the match st that the caller ran, with its value v and success ok, as longest does for each
operator, and returns the next line. It returns false after the last one, when the record holds the
match and the parser whether a candidate failed after a cut. It is one step, not two, because the VM
pays for a call at every line of every match.`, func(b *Builder) {
		op := b.Let("op", C("opr.at", lg("l"), lg("i")))
		leaveLine(b, lg("prevFrame"), lg("prevCut"))
		candidate(b, op, nil, whole(lg("m0")), held{}, lg("f"), L("cut"), lg("best"),
			func(b *Builder, x Expr) { b.Do("oprLongest.setBest", st, x) },
			func(b *Builder) { b.Do("oprLongest.setCutFailed", st, BoolC(true)) })
		b.Do("oprLongest.setI", st, Add(lg("i"), Int(1)))
		nextLine(b)
	})

	// The start of an expression: the caller skips the trivia, calls nudBegin, runs the longest match
	// of the prefix operators, puts it in the record and calls nudPrefix.
	split("nudBegin", []Param{nudSt}, nil, `nudBegin begins the start of an expression in the empty record st, after
its trivia.`, func(b *Builder) { b.Do("oprNud.setM0", st, C("frame.mark")) })
	split("nudPrefix", []Param{P("r", rule), nudSt}, []Type{TInt, TBool}, `nudPrefix settles the longest match of the prefix
operators in st: it applies the operator and returns the binding level of its operand, or 0 for
no operator, with false when the start fails.`, func(b *Builder) {
		a := nd("a")
		b.IfElse(C("opr.found", a), func(b *Builder) {
			apply(b, a, 0)
			b.Return(C("opr.level", C("opr.op", a)), BoolC(true))
		}, func(b *Builder) {
			b.If(C("opr.cutFailed"), func(b *Builder) { b.Return(Int(0), BoolC(false)) })
		})
		b.Return(Int(0), BoolC(true))
	})
	split("nudRhs", []Param{P("r", rule), nudSt, P("rhs", value), P("rok", TBool)}, []Type{value, TBool, TBool}, `nudRhs ends the
application of a prefix operator to its operand rhs, whose parse reported rok: with done set it
returns the result of the start, and otherwise the parse goes on with the operand lines.`, func(b *Builder) {
		a := nd("a")
		prefixRhs(b, a, whole(nd("m0")), func(b *Builder) {
			b.Do("opr.setNudBound", C("opr.level", C("opr.op", a)))
			b.Return(C("opr.build", r, a, Null(value), L("rhs")), BoolC(true), BoolC(true))
		}, func(b *Builder) { b.Return(Null(value), BoolC(false), BoolC(true)) })
		b.Return(Null(value), BoolC(false), BoolC(false))
	})
	split("nudNext", []Param{P("r", rule), nudSt}, []Type{line, TBool}, `nudNext returns the next operand line of the start st,
which the caller runs and passes to nudOperand, and false after the last one, when the start fails.`, func(b *Builder) {
		b.If(Eq(nd("i"), C("opr.operands", r)), func(b *Builder) { b.Return(Null(line), BoolC(false)) })
		charge(b)
		check(b)
		o := b.Let("o", C("opr.operand", r, nd("i")))
		enterLine(b, oprLine{x: o})
		saveLine(b, "oprNud")
		b.Return(o, BoolC(true))
	})
	split("nudOperand", []Param{P("r", rule), nudSt, P("v", value), P("ok", TBool)}, []Type{value, TBool, TBool}, `nudOperand ends the
operand line that nudNext returned, with its value v and success ok: with done set it returns the
result of the start, and otherwise the next line is tried.`, func(b *Builder) {
		o := b.Let("o", C("opr.operand", r, nd("i")))
		leaveLine(b, nd("prevFrame"), nd("prevCut"))
		operandEnd(b, whole(nd("m0")), 0, func(b *Builder) {
			b.Do("opr.setNudBound", Int(unbounded))
			b.Return(C("opr.lineValue", r, o, nd("f"), L("v"), C("frame.markPos", nd("m0"))), BoolC(true), BoolC(true))
		}, func(b *Builder) { b.Return(Null(value), BoolC(false), BoolC(true)) })
		b.Do("oprNud.setI", st, Add(nd("i"), Int(1)))
		b.Return(Null(value), BoolC(false), BoolC(false))
	})

	// The loop of an expression. Its steps return done with the success of the expression, whose value
	// is the left operand in the record.
	exprState := func() loopState {
		return loopState{a: ex("a"), m0: ex("m0"), start: C("frame.markPos", ex("m0")), min: ex("min"), lastNone: ex("lastNone"), bound: ex("bound"), guard: ex("guard"),
			setLastNone: func(b *Builder, x Expr) { b.Do("oprExpr.setLastNone", st, x) },
			setBound:    func(b *Builder, x Expr) { b.Do("oprExpr.setBound", st, x) }}
	}
	exprBuild := func(b *Builder, lhs, rhs Expr) {
		if rhs == nil {
			rhs = Null(value)
		}
		b.Do("oprExpr.setLhs", st, C("opr.build", r, ex("a"), lhs, rhs))
	}
	split("exprBegin", []Param{exprSt}, nil, `exprBegin begins the expression st, before its start.`, func(b *Builder) {
		set := func(b *Builder, x Expr) { b.Do("oprExpr.setGuard", st, x) }
		guardAt(b, set, set)
	})
	split("exprStart", []Param{P("r", rule), exprSt, P("lhs", value), P("ok", TBool)}, []Type{TBool, TBool}, `exprStart takes the start
lhs of an expression, whose parse reported ok, into the record st: done is set when nothing can
follow it.`, func(b *Builder) {
		b.If(Not(L("ok")), func(b *Builder) { b.Return(BoolC(true), BoolC(false)) })
		b.Do("oprExpr.setLhs", st, L("lhs"))
		// Without an infix or postfix operator nothing can follow the start: the loop would only
		// evaluate the skip again at every level of a chain of prefix operators.
		b.If(Eq(C("opr.count", C("opr.led", r)), Int(0)), func(b *Builder) { b.Return(BoolC(true), BoolC(true)) })
		b.Do("oprExpr.setLastNone", st, Int(-1))
		b.Do("oprExpr.setBound", st, C("opr.nudBound"))
		b.Return(BoolC(false), BoolC(true))
	})
	split("exprLoop", []Param{exprSt}, []Type{TBool}, `exprLoop begins an iteration of the loop of the expression st and
returns whether it takes the carry, which exprLed then puts in the record; otherwise the caller skips the
trivia, runs the longest match of the operators into the record, and passes false to exprLed.`, func(b *Builder) {
		check(b)
		b.Do("oprExpr.setM0", st, C("frame.mark"))
		// Only whether the iteration takes the carry: exprLed takes it, so that this step, which the VM
		// runs at every iteration, stays small and copies no match.
		b.Return(C("opr.canTake", newest(b)))
	})
	split("exprLed", []Param{P("r", rule), exprSt, P("took", TBool)}, []Type{TBool, TBool, TInt}, `exprLed settles the match
of the iteration: with took set it takes the carry into the record st, and otherwise keeps the match in
the record as the carry; with done set it ends the expression, with the level of a right operand to parse it returns
that level, and with a negative level the loop goes on.`, func(b *Builder) {
		ret := func(done, ok bool) func(*Builder) {
			return func(b *Builder) { b.Return(BoolC(done), BoolC(ok), Int(-1)) }
		}
		n := newest(b)
		b.IfElse(L("took"), func(b *Builder) {
			b.LetN([]string{"a", "_"}, C("opr.take", n))
			b.Do("oprExpr.setA", st, L("a"))
		}, func(b *Builder) { b.Do("opr.keep", ex("m0"), ex("a"), n) })
		s, x := exprState(), exits{fail: ret(true, false), brk: ret(true, true), next: ret(false, true)}
		ledStep(b, s, x, exprBuild, ex("lhs"))
		b.If(C("opr.failed", L("op"), L("rmin")), func(b *Builder) { carriedFailure(b, s, x) })
		rhsFollows(b, s)
		b.Do("oprExpr.setSaved", st, C("opr.carry"))
		b.Return(BoolC(false), BoolC(true), L("rmin"))
	})
	split("exprRhs", []Param{P("r", rule), exprSt, P("rhs", value), P("rok", TBool)}, []Type{TBool, TBool}, `exprRhs ends the
application of an infix operator to its right operand rhs, whose parse reported rok: with done
set it ends the expression, and otherwise the loop goes on.`, func(b *Builder) {
		ret := func(done, ok bool) func(*Builder) {
			return func(b *Builder) { b.Return(BoolC(done), BoolC(ok)) }
		}
		op := b.Let("op", C("opr.op", ex("a")))
		level := b.Let("level", C("opr.level", op))
		b.If(Not(L("rok")), func(b *Builder) {
			rminOf(b, op, level)
			restoreFailed(b, ex("saved"), op, L("rmin"))
		})
		rhsStep(b, exprState(), op, level, exits{fail: ret(true, false), brk: ret(true, true)}, exprBuild, ex("lhs"))
		b.Return(BoolC(false), BoolC(true))
	})

	// The activation of an Operators Rule on the iterative VM, around the expression of its body.
	split("activationBegin", nil, []Type{carry, TInt}, `activationBegin begins an activation of an Operators Rule, before the
expression of its body: it returns the carry of the caller and the start of the caller's activation,
which the caller passes to activationEnd when the expression ends, and empties the carry and begins
the activation at the position, as operatorsParse does.`, func(b *Builder) {
		b.Let("outer", C("opr.carry"))
		b.Do("opr.clearCarry")
		b.IfElse(F(exec.Missing), func(b *Builder) {
			act := b.Let("act", C("missing.activation"))
			b.Do("missing.setActivation", R(exec.Pos))
			b.Return(L("outer"), act)
		}, func(b *Builder) { b.Return(L("outer"), Int(0)) })
	})
	split("activationEnd", []Param{P("outer", carry), P("act", TInt)}, nil, `activationEnd ends the activation that activationBegin began,
giving back the carry outer and the activation act of the caller.`, func(b *Builder) {
		b.Do("opr.setCarry", L("outer"))
		b.If(F(exec.Missing), func(b *Builder) { b.Do("missing.setActivation", L("act")) })
	})
}

// oprLine is a line of an Operators Rule that a composition runs: the expression x of it, which is
// the static line s if s is not nil (StaticOperators).
type oprLine struct {
	x Expr
	s *StaticLine
}

// scope returns the number of capture slots of the line.
func (l oprLine) scope() Expr {
	if l.s == nil {
		return C("opr.scope", l.x)
	}
	return Int(int64(l.s.Slots))
}

// fresh reports whether a match of the line takes a frame of its own (opr.freshFrame).
func (l oprLine) fresh() Expr {
	if l.s == nil {
		return C("opr.freshFrame", l.x)
	}
	return BoolC(l.s.Fresh)
}

// lacks reports whether no match of the line changes the state x (StaticLine.Lacks).
func (l oprLine) lacks(x LineState) bool { return l.s != nil && l.s.Lacks.lacks(x) }

// match runs the line of the Operators Rule r: through its table, or by a direct call of the static
// line's expression.
func (l oprLine) match(r Expr) *Call {
	if l.s == nil {
		return C("opr.match", l.x)
	}
	return CI("opr.runLine", l.s.Line, r)
}
