package vm

import (
	"fmt"
	"slices"

	"syntaxir.dev/sxir/internal/runtime/nodes"
	"syntaxir.dev/sxir/internal/runtime/program"
	"syntaxir.dev/sxir/internal/runtime/state"
	"syntaxir.dev/sxir/pkg/bytecode"
	"syntaxir.dev/sxir/pkg/runtime/value"
	"syntaxir.dev/sxir/pkg/runtime/value/impl"
)

// Program is a module prepared for execution. Rule calls, memoization, left recursion, and
// end-of-rule processing use the runtime shared with the closure engine (state/runtime.go), while rule
// bodies and Operators Rule lines and skips run as Flow bodies, and actions and predicates as action
// code.
type Program struct {
	m        *bytecode.Module
	rules    []*state.Rule
	byName   map[string]*state.Rule
	nseen    int        // number of rules with rule.seen set
	runes    [][]rune   // code points of each string in the string table
	bytes    [][]byte   // UTF-8 of the decoded literal strings
	literals []string   // matching text; aliases m.Strings unless normalization is needed
	ascii    []asciiSet // the ASCII part of each class, as a bitmap
	descs    []string   // expectation table: fixedDescs followed by the string table (string i has index numFixedDescs+i)
	// scopeOf holds the scope of each entry of the scope table, whose frames the Flow bodies'
	// NEWFRAME opens and whose captures their ATTACHFRAME attaches.
	scopeOf []*program.Scope
	// action expressions holds the programs of the module's action expressions (Module.Actions).
	actionExprs []*state.ActionProgram
	// nodeKinds holds the kinds of the module's named node types by the string index of their
	// names, at every index of the name (nil when the module has none).
	nodeKinds []*nodes.NodeTypeKinds
	// vars is the module's variable table (nil when it declares none).
	vars *program.VarTable
	// direct reports, by rule ID, that a call of the rule invokes it with state.Parser.InvokePlain,
	// leaving out the call protocol of state.Parser.Call: the module marks the rule plain (bytecode.RuleInfo.Plain) and the
	// program runs the inlined family (state.Inlined).
	direct []bool
	// step reports, by rule ID, that a call of the rule is a step call of a direct left recursion
	// (state.Parser.StepCall): the module marks the rule a step rule (bytecode.RuleInfo.Step) and the
	// program runs the inlined family. In that family a CALL marked left (bytecode.FlowCallOf.Left)
	// takes state.Parser.LeftAnswer.
	step []bool
	// inlined reports that the program runs the inlined family (state.Inlined).
	inlined bool
	// flows holds, by rule ID, the decoded Flow body of the rule (Module.Flows), nil for a rule whose
	// body is the expression of its Operators Rule.
	flows []*xflow
	// streams holds, by rule ID, the stream body of the rule (Module.Streams), which a call that
	// delivers the elements of the rule's #stream repetition (state.Parser.StreamsIn) runs in place of
	// its body; nil for a rule without one.
	streams []*xflow
	// lines holds the Flow body of each line and skip of the Operators Rules, which the iterative
	// model runs: state.OperatorsRuleLine.Entry and state.OperatorsRule.SkipEntry index it.
	lines []*xflow
	// trivia, shapes and resumes hold the immediates of the decoded TRIVIAGUARD, TRIVIAGUARDJUMP,
	// SHAPESINGLE, SCOPEVALUE, SHAPECAPTURE and RESUMESTART instructions, which index them, so that
	// running one reads its immediate without asserting its type; the counts of a resumed repetition
	// keep their full range.
	trivia  []bytecode.FlowTriviaOf
	shapes  []bytecode.FlowShapeOf
	resumes []bytecode.FlowResumeOf
}

// addLine adds the decoded Flow body xf of a line or skip to vm.lines and returns its index.
func (vm *Program) addLine(xf *xflow) int {
	vm.lines = append(vm.lines, xf)
	return len(vm.lines) - 1
}

// lineMatcher returns a matcher that runs the decoded Flow body xf of a line or skip with the
// recursive model.
func (vm *Program) lineMatcher(xf *xflow) state.Matcher {
	return func(p *state.Parser) (*valueimpl.Node, bool) { return execFlow(vm, p, xf) }
}

// vmBodies returns the body of the rule r in vm. Each driver of the VM passes its own to
// buildVMProgram, deciding how a body runs the rule's Flow body (Program.flows) or the expression
// of its Operators Rule: the recursive VM's execBody recurses for each rule call.
type vmBodies func(vm *Program, r *state.Rule) func(p *state.Parser, min int) (*valueimpl.Node, bool)

// New prepares a module for execution with the recursive model, in the family f; action expressions are the
// programs of its action expressions (LoadActions).
func New(m *bytecode.Module, actionExprs []*state.ActionProgram, f state.Family) *Program {
	return buildVMProgram(m, actionExprs, f, execBody)
}

// Rule returns the rule called name, or nil when the module has none.
func (vm *Program) Rule(name string) *state.Rule { return vm.byName[name] }

// Descs returns the expectation table of the program: program.FixedDescs followed by the string
// table.
func (vm *Program) Descs() []string { return vm.descs }

// NumSeen returns the number of rules whose memoization a first call may defer
// (program.NumberSeen), which a parse uses as the stride of its memo table.
func (vm *Program) NumSeen() int { return vm.nseen }

// execBody runs a rule body with the recursive model: each call recurses into the Flow body that
// it runs (Program.ruleFlow), or into the expression of the rule's Operators Rule.
func execBody(vm *Program, r *state.Rule) func(p *state.Parser, min int) (*valueimpl.Node, bool) {
	if vm.streams[r.ID] != nil {
		// Which body a call runs depends on whether it delivers the elements of the stream.
		return func(p *state.Parser, min int) (*valueimpl.Node, bool) { return execFlow(vm, p, vm.ruleFlow(p, r)) }
	}
	if f := vm.flows[r.ID]; f != nil {
		return flowBody(vm, f)
	}
	return func(p *state.Parser, min int) (*valueimpl.Node, bool) { return p.OperatorsRuleParse(r, min) }
}

// buildVMProgram prepares a module for execution in the family f. bodies makes the rule bodies.
func buildVMProgram(m *bytecode.Module, actionExprs []*state.ActionProgram, f state.Family, bodies vmBodies) *Program {
	vm := &Program{m: m, byName: map[string]*state.Rule{}, descs: append(append([]string(nil), program.FixedDescs...), m.Strings...)}
	vm.literals = m.Strings
	normalized := false
	for i, s := range m.Strings {
		val := nodes.LiteralValue(s)
		if val != s {
			if !normalized {
				vm.literals = append([]string(nil), m.Strings...)
				normalized = true
			}
			vm.literals[i] = val
		}
		vm.runes = append(vm.runes, []rune(val))
		vm.bytes = append(vm.bytes, []byte(val))
	}
	for _, sc := range m.Scopes {
		vm.scopeOf = append(vm.scopeOf, &program.Scope{Names: vm.names(sc)})
	}
	for _, i := range m.FreshScopes {
		vm.scopeOf[i].Fresh = true
	}
	if classMasks {
		for i := range m.Classes {
			vm.ascii = append(vm.ascii, newASCIISet(&m.Classes[i]))
		}
	}
	var nodeTypes map[string]*nodes.NodeTypeKinds
	for _, t := range m.Types {
		if t.Node >= 0 {
			if nodeTypes == nil {
				nodeTypes = map[string]*nodes.NodeTypeKinds{}
			}
			nodeTypes[m.Strings[t.Name]] = nodes.NewNodeTypeKinds(m.Strings[t.Name])
		}
	}
	if nodeTypes != nil {
		// The module file checks the type of an ENODE by its name, which the string table may hold at
		// more than one index.
		vm.nodeKinds = make([]*nodes.NodeTypeKinds, len(m.Strings))
		for i, s := range m.Strings {
			vm.nodeKinds[i] = nodeTypes[s]
		}
	}
	vtable := program.ModuleVarTable(m)
	vm.vars = vtable
	vm.actionExprs = actionExprs
	for i := range m.Rules {
		ri := &m.Rules[i]
		r := &state.Rule{
			ID: i, Name: m.Strings[ri.Name], Scope: vm.scope(ri.Scope, ri.FreshFrame),
			Memo: ri.Memo, Leader: ri.Leader, Member: ri.Member, Cycle: ri.Cycle, Positional: ri.PositionDependent, Novalue: ri.ValueFreeTwin, Transient: ri.Transient, Rec: ri.Rec, Splice: ri.Splice, Missing: ri.Missing, Vars: vm.names(ri.Vars),
		}
		if ri.Where >= 0 {
			r.Where = m.Strings[ri.Where]
		}
		r.InitVals = vtable.ValuesOf(r.Vars)
		r.VarSlots = vtable.Slots(r.Vars)
		if ri.NodeType >= 0 {
			if ri.OperatorsRule >= 0 && ri.Action < 0 {
				// Without a whole-rule action, the node type of an Operators Rule is that of its
				// operators; with one, it is that of the action's result.
				r.OpNodeType, r.OpKinds = m.Strings[ri.NodeType], vm.nodeKinds[ri.NodeType]
			} else {
				r.NodeType, r.NodeKinds = m.Strings[ri.NodeType], vm.nodeKinds[ri.NodeType]
			}
		}
		r.Kinds = valueimpl.NewRuleKinds(r.Name)
		switch x := ri.Value; {
		case x == nil || flowScopePasses(x): // the value of the body
		case x.Tuple:
			x := *x
			r.Value = func(p *state.Parser, v *valueimpl.Node, start int) *valueimpl.Node {
				return flowShapeTuple(p, &x, v, start)
			}
		default:
			sh := flowShaper(x)
			r.Value = func(p *state.Parser, v *valueimpl.Node, _ int) *valueimpl.Node {
				if x, ok := sh.OneFlat(v); ok {
					return x
				}
				return sh.One(v, p.Shift)
			}
		}
		if ri.Action >= 0 {
			r.SetAction(vm.actionExprs[ri.Action])
		}
		vm.rules = append(vm.rules, r)
		if _, twin := vm.byName[r.Name]; !twin { // value-free twins follow the original rules
			vm.byName[r.Name] = r
		}
	}
	statics := make([]*program.Rule, len(vm.rules))
	for i, r := range vm.rules {
		statics[i] = state.StaticRuleOf(r)
	}
	vm.nseen = program.NumberSeen(statics)
	program.NumberLeaders(statics)
	vm.flows = make([]*xflow, len(vm.rules))
	for i, f := range m.Flows {
		vm.flows[i] = decodeFlow(vm, f)
	}
	vm.streams = make([]*xflow, len(vm.rules))
	for i, f := range m.Streams {
		vm.streams[i] = decodeFlow(vm, f)
	}
	vm.direct = make([]bool, len(vm.rules))
	vm.step = make([]bool, len(vm.rules))
	vm.inlined = f == state.Inlined
	for i := range vm.rules {
		vm.direct[i] = m.Rules[i].Plain && f == state.Inlined
		vm.step[i] = m.Rules[i].Step && f == state.Inlined
	}
	for i := range m.Rules {
		ri, r := &m.Rules[i], vm.rules[i]
		if ri.OperatorsRule >= 0 {
			r.OperatorsRule = vm.operatorsRule(&m.OperatorsRules[ri.OperatorsRule])
		}
		r.Stream = m.RuleStreams(i)
		r.Body = bodies(vm, r)
	}
	return vm
}

// ruleFlow returns the Flow body that a call of r runs in p: its stream body if the call delivers the
// elements of its #stream repetition, otherwise its Flow body; nil for a rule whose body is the
// expression of its Operators Rule.
func (vm *Program) ruleFlow(p *state.Parser, r *state.Rule) *xflow {
	if f := vm.streams[r.ID]; f != nil && p.StreamsIn(r.ID, r.Rec) {
		return f
	}
	return vm.flows[r.ID]
}

func (vm *Program) names(ids []int) []string {
	out := make([]string, len(ids))
	for i, id := range ids {
		out[i] = vm.m.Strings[id]
	}
	return out
}

// scope returns the scope of the capture names ids, whose frames are their own although it is empty
// if fresh.
func (vm *Program) scope(ids []int, fresh bool) *program.Scope {
	s := program.NewScope()
	s.Fresh = fresh
	for _, n := range vm.names(ids) {
		s.Slot(n)
	}
	return s
}

// line returns the line l of an Operators Rule. Its Flow body returns the value of the line's
// expression, which the shape of the line makes the value of the line: the scope value of an operand
// line, the single of an operator line.
func (vm *Program) line(l *bytecode.LineInfo) *state.OperatorsRuleLine {
	xf := decodeFlow(vm, l.Flow)
	pl := &state.OperatorsRuleLine{Scope: vm.scope(l.Scope, l.FreshFrame), M: vm.lineMatcher(xf), Entry: vm.addLine(xf), Span: l.Span, OpUnused: l.OpUnused}
	x := l.Shape
	pl.Single, pl.Shape = program.SingleMode(x.Mode), flowShaper(&x)
	switch {
	case flowScopePasses(&x): // the value of the line's expression
	case x.Tuple:
		pl.Value = func(p *state.Parser, v *valueimpl.Node, start int) *valueimpl.Node {
			return flowShapeTuple(p, &x, v, start)
		}
	default:
		sh := flowShaper(&x)
		pl.Value = func(p *state.Parser, v *valueimpl.Node, _ int) *valueimpl.Node {
			if x, ok := sh.OneFlat(v); ok {
				return x
			}
			return sh.One(v, p.Shift)
		}
	}
	if l.Action >= 0 {
		pl.Act = vm.actionExprs[l.Action].Eval
	}
	return pl
}

func (vm *Program) operatorsRule(pi *bytecode.OperatorsRuleInfo) *state.OperatorsRule {
	pr := &state.OperatorsRule{SkipEntry: -1}
	if pi.SkipFlow != nil {
		xf := decodeFlow(vm, pi.SkipFlow)
		pr.SkipEntry = vm.addLine(xf)
		pr.Skip = vm.lineMatcher(xf)
	}
	for i := range pi.Operands {
		pr.Operands = append(pr.Operands, vm.line(&pi.Operands[i]))
	}
	op := func(o *bytecode.OperatorInfo) *state.OperatorsRuleOp {
		po := &state.OperatorsRuleOp{Id: o.ID, Level: o.Level, Line: vm.line(&o.Line)}
		po.Kind = []string{"prefix", "postfix", "infix"}[o.Kind]
		if o.Kind == bytecode.OperatorInfix {
			po.Assoc = []string{"left", "right", "none"}[o.Assoc]
		}
		if o.Dispatch != nil {
			for _, x := range o.Dispatch.Skip {
				po.Skip = append(po.Skip, state.ExpID(x))
			}
		}
		return po
	}
	for i := range pi.Prefix {
		pr.Prefix = append(pr.Prefix, op(&pi.Prefix[i]))
	}
	for i := range pi.InfixPostfix {
		pr.Led = append(pr.Led, op(&pi.InfixPostfix[i]))
	}
	pr.PrefixTable, pr.LedTable = operatorsTable(pi.Prefix), operatorsTable(pi.InfixPostfix)
	return pr
}

// operatorsTable returns the dispatch table of the list ops of operators, nil if the longest match
// passes over none of them: the rows that the entries of the operators mean (bytecode.OperatorDispatch).
func operatorsTable(ops []bytecode.OperatorInfo) *state.OperatorsRuleTable {
	if !slices.ContainsFunc(ops, func(o bytecode.OperatorInfo) bool { return o.Dispatch != nil }) {
		return nil
	}
	t := &state.OperatorsRuleTable{}
	for i := range ops {
		d := ops[i].Dispatch
		for c := range t.Rows {
			runs := d == nil || c == state.OperatorsRuleRowOther
			if d != nil && c < state.OperatorsRuleRowOther {
				runs = d.ASCII[c>>6]>>(uint(c)&63)&1 != 0
			}
			if runs {
				t.Rows[c] |= 1 << uint(i)
			}
		}
	}
	return t
}

// Machine is the state of the bytecode VM for one parse, beside the parser it runs on: the register
// files of the running Flow bodies. The parser holds it as its backend state (machineOf). A driver
// built on this VM that needs state of its own, such as frames, embeds Machine in that state and
// points driver at it.
type Machine struct {
	p      *state.Parser
	regs   regFiles // the register files of the running Flow bodies
	driver vmDriverState
}

// vmDriverState is the state that a driver built on the VM keeps beside Machine.
type vmDriverState interface {
	// reset drops the state of the last parse. Machine keeps the driver state for the next
	// parse only through keep, which resets it.
	reset()
}

// machineOf returns the VM state of the parse that p runs, making it on first use.
func machineOf(p *state.Parser) *Machine {
	if mc, ok := p.Backend.(*Machine); ok {
		return mc
	}
	mc := &Machine{p: p}
	p.Backend = mc
	return mc
}

// SplitChunks does nothing: the VM allocates no values from chunks of its own.
func (mc *Machine) SplitChunks() {}

// ClearInactive clears the registers above those of the running Flow bodies, which may still hold
// the values of finished calls. It charges nothing: the registers are no item of the cost
// (spec/runtime/parsing.md#cost), and the backends must charge the same units.
func (mc *Machine) ClearInactive() { mc.regs.clearInactive() }

func (mc *Machine) Attach(p *state.Parser) { mc.p = p }

// Keep keeps the first chunk of each bank of registers, cleared, whose slots a Document reuses
// (reuseDocumentVMValues), and the reset driver state. The chunk holds at most MinRegChunkBytes or
// the slots of the largest body of the grammar in the bank, whichever is more (KeptRegisterBytes),
// which does not grow with the input, so n does not bound it.
func (mc *Machine) Keep(n int, clearUsed bool) {
	if mc.driver != nil {
		mc.driver.reset()
	}
	mc.regs.drop()
	*mc = Machine{regs: mc.regs, driver: mc.driver}
}

func (mc *Machine) Release() {
	if mc.driver != nil {
		mc.driver.reset()
	}
	mc.regs.drop()
	*mc = Machine{regs: mc.regs, driver: mc.driver}
}

// RetainedBytes returns the bytes of the banks of registers, all of which the state keeps.
func (mc *Machine) RetainedBytes() uint64 { return mc.regs.bytes() }

// StackBytes returns the bytes of the registers that the running Flow bodies held at most at once,
// whatever room the banks have for them.
func (mc *Machine) StackBytes() uint64 { return mc.regs.peakBytes() }

// NewMachine returns VM state whose banks of registers start with a first chunk of n slots each,
// as a Document keeps them between parses.
func NewMachine(n int) *Machine {
	mc := &Machine{}
	if n > 0 {
		mc.regs.words.chunks = [][]int{make([]int, n)}
		mc.regs.nodes.chunks = [][]*valueimpl.Node{make([]*valueimpl.Node, n)}
		mc.regs.vals.chunks = [][][]*valueimpl.Node{make([][]*valueimpl.Node, n)}
		mc.regs.texts.chunks = [][]string{make([]string, n)}
		mc.regs.marks.chunks = [][]state.Mark{make([]state.Mark, n)}
		mc.regs.xmarks.chunks = [][]state.ExpMark{make([]state.ExpMark, n)}
		mc.regs.exps.chunks = [][][]state.ExpID{make([][]state.ExpID, n)}
		mc.regs.frames.chunks = [][]*state.Frame{make([]*state.Frame, n)}
		mc.regs.errs.chunks = [][]*value.SyntaxError{make([]*value.SyntaxError, n)}
		mc.regs.runs.chunks = [][]*state.RunState{make([]*state.RunState, n)}
	}
	return mc
}

// Registers returns a view of the first chunks of the banks of registers of mc, which a Document
// keeps between parses: the chunks themselves, not copies.
func (mc *Machine) Registers() *Registers {
	r := &Registers{f: mc.regs}
	keepFirst(&r.f.words, &r.inUse)
	keepFirst(&r.f.nodes, &r.inUse)
	keepFirst(&r.f.vals, &r.inUse)
	keepFirst(&r.f.texts, &r.inUse)
	keepFirst(&r.f.marks, &r.inUse)
	keepFirst(&r.f.xmarks, &r.inUse)
	keepFirst(&r.f.exps, &r.inUse)
	keepFirst(&r.f.frames, &r.inUse)
	keepFirst(&r.f.errs, &r.inUse)
	keepFirst(&r.f.runs, &r.inUse)
	return r
}

// keepFirst keeps only the first chunk of b and adds the slots of it in use to inUse.
func keepFirst[T any](b *bank[T], inUse *int) {
	if len(b.chunks) == 0 {
		return
	}
	b.chunks = b.chunks[:1]
	if b.cur == 0 {
		*inUse += b.top
	} else {
		*inUse += len(b.chunks[0])
	}
}

// Registers is a view of the first chunks of the banks of registers of a Machine (Machine.Registers).
type Registers struct {
	f     regFiles
	inUse int
}

// InUse returns the number of slots of the chunks that the running Flow bodies use.
func (r *Registers) InUse() int { return r.inUse }

// Held returns the number of slots of the chunks that hold a value that keeps memory alive: any
// value but zero, outside the bank of the words.
func (r *Registers) Held() int { return r.f.held() }

// Bytes returns the bytes of the chunks.
func (r *Registers) Bytes() uint64 { return r.f.bytes() }

// Same reports whether r and o view the same chunks.
func (r *Registers) Same(o *Registers) bool {
	return sameFirst(&r.f.words, &o.f.words) && sameFirst(&r.f.nodes, &o.f.nodes) && sameFirst(&r.f.vals, &o.f.vals) &&
		sameFirst(&r.f.texts, &o.f.texts) && sameFirst(&r.f.marks, &o.f.marks) && sameFirst(&r.f.xmarks, &o.f.xmarks) &&
		sameFirst(&r.f.exps, &o.f.exps) && sameFirst(&r.f.frames, &o.f.frames) && sameFirst(&r.f.errs, &o.f.errs) &&
		sameFirst(&r.f.runs, &o.f.runs)
}

func sameFirst[T any](a, b *bank[T]) bool {
	if len(a.chunks) == 0 || len(b.chunks) == 0 {
		return len(a.chunks) == len(b.chunks)
	}
	return len(a.chunks[0]) == len(b.chunks[0]) && (len(a.chunks[0]) == 0 || &a.chunks[0][0] == &b.chunks[0][0])
}

// KeptRegisterBytes returns the most bytes of registers that a Machine keeps between parses
// (Machine.Keep) of a module whose largest Flow body has regs registers: the first chunk of each
// bank, which is sized for the first body that takes it and is no larger than MinRegChunkBytes or
// the slots of that largest body in the bank, whichever is more.
func KeptRegisterBytes(regs int) uint64 {
	var f regFiles
	n := regs + 1 // a body has at most one slot for each register and the slot of discarded values in a bank
	var b uint64
	b += keptBytes(&f.words, n) + keptBytes(&f.nodes, n) + keptBytes(&f.vals, n) + keptBytes(&f.texts, n) +
		keptBytes(&f.marks, n) + keptBytes(&f.xmarks, n) + keptBytes(&f.exps, n) + keptBytes(&f.frames, n) +
		keptBytes(&f.errs, n) + keptBytes(&f.runs, n)
	return b
}

func keptBytes[T any](b *bank[T], n int) uint64 {
	b.push(n)
	return b.bytes()
}

// Parser returns the parser that mc serves, or nil when it serves none.
func (mc *Machine) Parser() *state.Parser { return mc.p }

// errorNode returns the error node of the recovered error se from start to the position, as the Go
// library's NewErrorNode builds it, with the flags of the immediate Own (ownFlag).
func errorNode(p *state.Parser, start int, se *value.SyntaxError, own int) *valueimpl.Node {
	return p.NewNode(valueimpl.NewData(valueimpl.ErrorKind, int32(start), int32(p.Pos), valueimpl.Flags(own)|valueimpl.FlagTerminal).WithFields(valueimpl.Fields{{Name: "message", Value: p.RecoveryErrorText(se)}}))
}

// asciiSet is the membership of the characters below 128 in a class.
type asciiSet [2]uint64

func newASCIISet(cl *bytecode.Class) asciiSet {
	var s asciiSet
	for ch := rune(0); ch < 128; ch++ {
		if cl.Has(ch) {
			s[ch>>6] |= 1 << (ch & 63)
		}
	}
	return s
}

// has reports whether the character ch is in class a: below 128 by its bitmap, otherwise, and for
// every character in the reference build without bitmaps (classMasks), by a walk of its ranges.
func (vm *Program) has(p *state.Parser, a int32, ch rune) bool {
	if classMasks && uint32(ch) < 128 {
		return vm.ascii[a][ch>>6]&(1<<(ch&63)) != 0
	}
	return vm.m.Classes[a].Has(ch)
}

// --- Actions ---

// The VM implements the backend state of package state.
var _ state.BackendState = (*Machine)(nil)

// LoadActions makes the programs of the action expressions of the module m, checking each (state.LoadAction). A
// loader calls it to reject a module file whose action code is invalid. An action that keeps a held list,
// which a HOLDKIDS of the body of its rule made, is invalid (checkHeld).
func LoadActions(m *bytecode.Module) ([]*state.ActionProgram, error) {
	if len(m.Actions) == 0 {
		return nil, nil
	}
	progs, err := state.LoadActions(m.Actions, m.Strings, len(m.Vars), moduleActionTypes(m))
	if err != nil {
		return nil, err
	}
	return progs, checkHeld(m, progs)
}

// checkHeld checks that the action of each rule of m, and the predicates and bindings of its bodies, read
// the slots that the bodies set to held lists only for the elements: a held list ends with its rule, and
// nothing may keep it. The actions of m are progs.
func checkHeld(m *bytecode.Module, progs []*state.ActionProgram) error {
	for _, bodies := range []map[int]*bytecode.Flow{m.Flows, m.Streams} {
		for i, f := range bodies {
			slots, _, _ := f.HeldSlots()
			if len(slots) == 0 {
				continue
			}
			reads := append(f.HeldReads(), m.Rules[i].Action)
			for _, slot := range slots {
				for _, a := range reads {
					if !progs[a].ReadsElems(slot) {
						return fmt.Errorf("action %d keeps the held list of slot %d of rule %s", a, slot, m.Strings[m.Rules[i].Name])
					}
				}
			}
		}
	}
	return nil
}

// moduleActionTypes resolves the types that the action code of m names from its type table.
func moduleActionTypes(m *bytecode.Module) state.ActionTypes {
	nodeTypes := map[string]*nodes.NodeTypeKinds{}
	structs := map[string]*valueimpl.Kind{}
	for _, t := range m.Types {
		name := m.Strings[t.Name]
		if t.Node >= 0 {
			nodeTypes[name] = nodes.NewNodeTypeKinds(name)
		} else {
			structs[name] = valueimpl.KindOf(name, "")
		}
	}
	var typeNames map[string]bool
	casts := map[string]*program.FieldType{}
	return state.ActionTypes{
		NodeType: func(name string) *nodes.NodeTypeKinds { return nodeTypes[name] },
		Struct:   func(name string) *valueimpl.Kind { return structs[name] },
		Cast: func(text string) (*program.FieldType, error) {
			if t, ok := casts[text]; ok {
				return t, nil
			}
			if typeNames == nil {
				typeNames = program.ModuleTypeNames(m)
			}
			t, err := program.ParseFieldType(text, typeNames)
			if err != nil {
				return nil, err
			}
			casts[text] = t
			return t, nil
		},
	}
}
