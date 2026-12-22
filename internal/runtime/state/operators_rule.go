package state

import (
	"syntaxir.dev/sxir/internal/runtime/nodes"
	"syntaxir.dev/sxir/internal/runtime/program"
	"syntaxir.dev/sxir/pkg/runtime/input"
	"syntaxir.dev/sxir/pkg/runtime/value/impl"
)

// OperatorsRule is a compiled Operators Rule expression. Binding levels are numbered from 1 in declaration
// order (higher binds tighter).
type OperatorsRule struct {
	Skip      Matcher
	SkipEntry int // index of the skip's Flow body in the bytecode program (bytecode backend only; -1 if none)
	Operands  []*OperatorsRuleLine
	Prefix    []*OperatorsRuleOp
	Led       []*OperatorsRuleOp // infix and postfix
	// PrefixTable and LedTable are the dispatch tables of Prefix and Led (core.OpTable), nil for a
	// list without one.
	PrefixTable, LedTable *OperatorsRuleTable
}

// OperatorsRuleTable is the dispatch table of a list of operators (core.OpTable): for each next
// character, the operators that the longest match runs there. The longest match passes over an
// operator that a row leaves out, recording the expectations of its first terminals
// (OperatorsRuleOp.Skip).
type OperatorsRuleTable struct {
	// Rows holds the rows: bit i of a row is set for operator i of the list.
	Rows [OperatorsRuleRows]uint64
}

// The rows of an OperatorsRuleTable (core.OpRowOther, core.OpRowEnd, core.OpRows).
const (
	OperatorsRuleRowOther = 128
	OperatorsRuleRowEnd   = 129
	OperatorsRuleRows     = 130
)

// OperatorsRuleRow returns the row of t for the input at the position: that of the unit there if it
// is an ASCII character, of any other unit, or of the end of the input. It examines the unit at the
// position, which every line that the table lists examines when it is evaluated, and nothing after
// it, so that a parse reads and examines the same input with and without the table.
func (p *Parser) OperatorsRuleRow(t *OperatorsRuleTable) uint64 {
	c := OperatorsRuleRowEnd
	if p.Unit == input.Bytes {
		if b, ok := p.byteAt(p.Pos); ok {
			c = min(int(b), OperatorsRuleRowOther)
		}
	} else if r, _, _, ok := p.Decode(p.Pos); ok {
		c = OperatorsRuleRowOther
		if 0 <= r && r < OperatorsRuleRowOther {
			c = int(r)
		}
	}
	p.touch(p.Pos + 1)
	return t.Rows[c]
}

// OperatorsRuleLine is an operand line or an operator line. Each has its own capture scope.
type OperatorsRuleLine struct {
	Scope *program.Scope
	M     Matcher
	Act   Evaluator // action (nil if none)
	// Value makes the value of an operand line without an action, and single that of an operator
	// line's operator, from the value of the line's expression.
	Value  func(p *Parser, v *valueimpl.Node, start int) *valueimpl.Node
	Single program.SingleMode
	Shape  program.Shaper
	// Span reports that the line is a span-valued operator line (core.OpLine.Span): M builds no
	// value, and the operator's value is the string node of the input of its match.
	Span bool
	// OpUnused reports that the action of a span-valued line does not read $op
	// (core.OpLine.OpUnused): the application builds no operator node.
	OpUnused bool
	Entry    int // index of the line's Flow body in the bytecode program (bytecode backend only)
	// Key is the line's *ast.OperatorsRuleOperand or *ast.OperatorsRuleOperator.
	Key any
}

type OperatorsRuleOp struct {
	Id    int
	Kind  string
	Assoc string
	Level int
	Line  *OperatorsRuleLine
	// Skip holds the expectations that the line records when it fails at its first terminals, for
	// an operator that a row of its list's dispatch table leaves out (core.OpTable.Skip).
	Skip []ExpID
}

// OperatorsRuleAttempt is the result of trying an operator part.
type OperatorsRuleAttempt struct {
	Op         *OperatorsRuleOp
	Frame      *Frame
	V          *valueimpl.Node
	Start, End int
	Env        *Env
	Cut        bool
	Errs       RecEntry // syntax errors recovered in this candidate
	missing    []MissingTokenEvent
}

// LongestState is the record of a suspended longest match (Parser.LongestBegin, LongestNext and
// LongestStep), which the iterative VM holds. Best is the match when the last step returned.
type LongestState struct {
	L         []*OperatorsRuleOp
	I         int
	M0        Mark
	Best      OperatorsRuleAttempt
	CutFailed bool
	// T is the dispatch table of L, nil for none, and Row its row for the position of the match.
	T         *OperatorsRuleTable
	Row       uint64
	PrevFrame *Frame
	PrevCut   bool
	F         *Frame
}

// NudState is the record of the suspended start of an expression (Parser.NudBegin and its steps). The
// caller puts the longest match of the prefix operators in A.
type NudState struct {
	M0        Mark
	A         OperatorsRuleAttempt
	I         int
	PrevFrame *Frame
	PrevCut   bool
	F         *Frame
}

// ExprState is the record of the suspended loop of an expression (Parser.ExprStart and its steps). The
// caller sets Min and puts the longest match of each iteration in A; Lhs is the value so far.
type ExprState struct {
	Min      int
	Lhs      *valueimpl.Node
	LastNone int
	Bound    int
	Guard    int
	M0       Mark
	A        OperatorsRuleAttempt
	// Saved is the carry before the right operand that the expression parses.
	Saved OperatorsRuleCarry
}

// OperatorsRuleCarry is the carry of an activation of an Operators Rule (spec/runtime/parsing.md,
// Expressions That Repeat Cost): the settled outcome A, with its cut failure, of the last iteration of
// the loop that evaluated the skip and the operator parts, kept at Pos, at Depth, after the insertion
// event Newest and in the environment Env; and the failure of the right operand of FailOp parsed with
// the minimum FailMin (FailOp nil for none). The zero carry holds no outcome.
type OperatorsRuleCarry struct {
	A OperatorsRuleAttempt
	carryAt
	Depth     int
	CutFailed bool
	valid     bool
	FailOp    *OperatorsRuleOp
	FailMin   int
}

// carryAt is where the carry was kept: the position, the newest insertion event and the environment
// that an iteration that takes it must begin with. They are one value so that the iteration of the
// loop compares them in one comparison: the step of the iterative VM that begins it stays inlinable.
type carryAt struct {
	Pos, Newest int
	Env         *Env
}

// CanTakeCarry reports whether the iteration of the loop that begins at the position, at the current
// depth, after the insertion event newest and in the current environment takes the carry
// (opr.canTake). In the reference build (CarryShadow) no iteration takes it: each evaluates, and the
// build checks that it settles what the carry holds.
func (p *Parser) CanTakeCarry(newest int) bool {
	c := &p.carry
	can := c.valid && c.carryAt == (carryAt{p.Pos, newest, p.Env}) && p.Depth <= c.Depth
	if FramePoison && can {
		// The frame of the carried outcome belongs to the call of the activation that kept it.
		LiveFrame(c.A.Frame)
	}
	if CarryShadow {
		if can {
			p.shadowTake()
		} else {
			p.shadowCheck()
		}
		return false
	}
	return can
}

// TakeCarry returns the carried match and true when the iteration of the loop that begins at the
// position, at the current depth, after the insertion event newest and in the current environment
// takes the carry, and records its cut failure; otherwise the null attempt and false.
func (p *Parser) TakeCarry(newest int) (OperatorsRuleAttempt, bool) {
	if !p.CanTakeCarry(newest) {
		return OperatorsRuleAttempt{}, false
	}
	c := &p.carry
	p.cutFailed = c.CutFailed
	return c.A, true
}

// KeepCarry makes the outcome a of the iteration that began at m, after the insertion event newest,
// the carry, with no recorded failure.
func (p *Parser) KeepCarry(m Mark, a OperatorsRuleAttempt, newest int) {
	if CarryShadow && p.shadowKeep(m, a) {
		return
	}
	p.carry = OperatorsRuleCarry{A: a, carryAt: carryAt{m.Pos, newest, m.Env}, Depth: p.Depth, CutFailed: p.cutFailed, valid: true}
}

// CarryFailed reports whether the carry records the failure of the right operand of op parsed with
// the minimum min (opr.failed).
func (p *Parser) CarryFailed(op *OperatorsRuleOp, min int) bool {
	failed := p.carry.FailOp == op && p.carry.FailMin == min
	if CarryShadow {
		if failed {
			p.shadowFailed()
			return false
		}
		p.shadowCheck()
	}
	return failed
}

// RecordCarryFailure records in the carry the failure of the right operand of op parsed with the
// minimum min (opr.recordFailure).
func (p *Parser) RecordCarryFailure(op *OperatorsRuleOp, min int) {
	if CarryShadow {
		p.shadowRecord()
	}
	p.carry.FailOp, p.carry.FailMin = op, min
}

// BacktrackCarry clears the carry when it was kept at a position after pos.
func (p *Parser) BacktrackCarry(pos int) {
	if p.carry.valid && p.carry.Pos > pos {
		p.carry = OperatorsRuleCarry{}
	}
}

// ApplyRecovered replays the recovery errors, and under missing-token support the missing-token
// events, of an applied operator. It is separate so that the step that applies an operator stays
// small: the common strict parse has neither.
func (p *Parser) ApplyRecovered(a *OperatorsRuleAttempt) {
	if p.Missing == nil {
		p.RecAdd(a.Errs)
	} else {
		p.restoreMissing(a.missing, a.Errs, false)
	}
}

// LineResult builds the value of an operand line, and checks it against the rule's declared type
// if needed.
func (p *Parser) LineResult(r *Rule, l *OperatorsRuleLine, f *Frame, v *valueimpl.Node, start int, locals *Local) *valueimpl.Node {
	if r.Novalue {
		return nil
	}
	if l.Act != nil {
		ctx := p.UseCtx(EvalCtx{P: p, Scope: l.Scope, Frame: f, Start: start, End: p.Pos, Locals: locals, Cbase: len(p.Created)})
		v = p.ActionResult(ctx, l.Act, r.WhereName())
	} else {
		v = l.Value(p, v, start)
		if len(l.Scope.Names) > 0 {
			v = p.AttachCaptures(v, l.Scope, f, start, p.Pos)
		}
		if v != nil && nodes.D(v).Fresh() {
			if p.Prog.RecordsSourceInfo && nodes.D(v).Kind().Rule == "" {
				nodes.D(v).SetKind(r.Kinds.Named(nodes.D(v).Kind(), r.Name))
			}
			nodes.D(v).SetFresh(false)
		}
	}
	return v
}

// convertOperator converts v, the value of an operator of rule r, to the named node type of the
// rule's operators.
func (p *Parser) convertOperator(r *Rule, v *valueimpl.Node) *valueimpl.Node {
	n, ok := r.OpKinds.Convert(nodes.UnboxNode(v))
	if !ok {
		p.Fail("cannot convert %s to %s in result of rule %s", TypeName(nodes.UnboxNode(v)), r.OpNodeType, r.WhereName())
	}
	return n
}

// OperatorsRuleBuild builds the value of an operator application.
func (p *Parser) OperatorsRuleBuild(r *Rule, a *OperatorsRuleAttempt, lhs, rhs *valueimpl.Node) *valueimpl.Node {
	LiveFrame(a.Frame)
	if r.Novalue {
		return nil
	}
	start, end := a.Start, p.Pos
	if lhs != nil {
		start = lhs.Start()
	}
	if a.Op.Kind == program.OpPostfix {
		end = a.End
	}
	l := a.Op.Line
	// The operator's value is its one element, or the node of its tuple, which has the line's
	// captures.
	var opv *valueimpl.Node
	ok := true
	if l.Span {
		// Where the action does not read $op, nothing reads the node, and it is not built.
		if !l.OpUnused {
			opv = p.NewNode(valueimpl.NewString(valueimpl.MatchKind, int32(a.Start), int32(a.End), p.Text(a.Start, a.End), valueimpl.FlagFresh|valueimpl.FlagTerminal))
		}
	} else {
		opv, ok = ShapeSingle(p, l.Shape, l.Single, a.V, a.Start)
	}
	if !ok {
		opv = p.NewNode(valueimpl.NewData(valueimpl.SeqKind, int32(a.Start), int32(a.End), 0))
	}
	if l.Single == program.SingleTuple && len(l.Scope.Names) > 0 {
		opv = p.AttachCaptures(opv, l.Scope, a.Frame, a.Start, a.End)
	}
	if opv != nil {
		nodes.D(opv).SetFresh(false)
	}
	if l.Act != nil {
		// The locals live in the parser, like the evaluation context (see UseCtx).
		ls := &p.oplocals
		ls[0] = Local{Name: "op", Val: NodeOrNil(opv)}
		locals := &ls[0]
		if a.Op.Kind != program.OpPrefix {
			ls[1] = Local{Name: "lhs", Val: NodeOrNil(lhs), Next: locals}
			locals = &ls[1]
		}
		if a.Op.Kind != program.OpPostfix {
			ls[2] = Local{Name: "rhs", Val: NodeOrNil(rhs), Next: locals}
			locals = &ls[2]
		}
		ctx := p.UseCtx(EvalCtx{P: p, Scope: l.Scope, Frame: a.Frame, Start: start, End: end, Locals: locals, Cbase: len(p.Created)})
		v := p.ActionResult(ctx, l.Act, r.WhereName())
		if r.OpKinds != nil {
			v = p.convertOperator(r, v)
		}
		return v
	}
	// Without an action, the application is the node of the tuple (lhs, op, rhs) of the line's
	// kind, with those captures.
	var kids []*valueimpl.Node
	var fields valueimpl.Fields
	switch a.Op.Kind {
	case program.OpPrefix:
		kids = p.Nodes(2)
		kids[0], kids[1] = opv, rhs
		fields = valueimpl.Fields{{Name: "op", Value: NodeOrNil(opv)}, {Name: "rhs", Value: NodeOrNil(rhs)}}
	case program.OpPostfix:
		kids = p.Nodes(2)
		kids[0], kids[1] = lhs, opv
		fields = valueimpl.Fields{{Name: "lhs", Value: NodeOrNil(lhs)}, {Name: "op", Value: NodeOrNil(opv)}}
	default:
		kids = p.Nodes(3)
		kids[0], kids[1], kids[2] = lhs, opv, rhs
		fields = valueimpl.Fields{{Name: "lhs", Value: NodeOrNil(lhs)}, {Name: "op", Value: NodeOrNil(opv)}, {Name: "rhs", Value: NodeOrNil(rhs)}}
	}
	kind := valueimpl.SeqKind
	if r.OpKinds != nil {
		kind = r.OpKinds[valueimpl.BaseTuple] // made with the named node type of the operators
	} else if p.Prog.RecordsSourceInfo {
		kind = r.Kinds.Named(valueimpl.SeqKind, r.Name)
	}
	nd := valueimpl.NewElems(kind, int32(start), int32(end), kids, valueimpl.FlagIf(p.Prog.RecordsSourceInfo, valueimpl.FlagLabeled))
	nd.SetFieldsIn(fields, p)
	n := p.NewNode(nd)
	return n
}
