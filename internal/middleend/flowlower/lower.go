// Package flowlower lowers a rule of Core IR (internal/ir/core) to a function of Code IR at the Flow
// stage (internal/ir/code/flow), in a module of its own that the Flow verifier accepts.
//
// Lower threads a failure label through each node: a node's statements leave the block of that
// label when the node fails, and run to their end when it succeeds, leaving the node's value in a
// variable. Captures are variables of the function; those of a repetition element with captures
// of its own are cleared at the start of each iteration. A backtracking point (choice, option,
// repetition element, negative lookahead) saves the position, the number of recovered errors if
// the module can recover, the environment if the expression binds variables, and the capture
// slots the expression may write (Effects.Slots), and restores them when the expression fails.
// Cuts are flags of the function, one per backtracking point inside a rule whose body cuts.
//
// A framed function (LowerFrame) keeps the captures in the runtime's frames instead: a capture
// sets its slot of the current frame, a repetition element with captures of its own runs under a
// frame of its own, and a backtracking point marks the whole parser state, frames included, and
// resets to the mark when it fails. Its outermost scope cuts the flag the runtime gave it.
//
// The lowering follows reachability as it goes: after an Exit the point is unreachable until a
// block that is exited to from a reachable point ends, or a loop ends. A node that begins at an
// unreachable point is not lowered, nor are the alternatives of a choice after one that cannot
// fail, nor the failure path of a backtracking point whose body cannot fail. The other statements
// written at unreachable points are kept (see the package comment of flow).
//
// Variables and labels are numbered from one counter in the order they are made; the variables
// shared by the whole function (ok, ch, size, bv) are made once, at their first use.
package flowlower

import (
	"fmt"
	"strings"

	"syntaxir.dev/sxir/internal/ir/code"
	"syntaxir.dev/sxir/internal/ir/code/exec/prim"
	"syntaxir.dev/sxir/internal/ir/code/flow"
	"syntaxir.dev/sxir/internal/ir/core"
	"syntaxir.dev/sxir/internal/middleend/corepass"
	"syntaxir.dev/sxir/internal/middleend/flowlower/lowerdata"
	"syntaxir.dev/sxir/pkg/grammar/ast"
)

// Recovers reports whether the module has a Recover or a #missing site, which append recovered errors.
func Recovers(m *core.Module) bool {
	return has(m, func(n core.Node) bool {
		switch n.(type) {
		case *core.Recover, *core.Missing:
			return true
		}
		return false
	})
}

// Inserts reports whether the module m has a #missing site (lowerdata.Options.Inserts).
func Inserts(m *core.Module) bool {
	return has(m, func(n core.Node) bool { _, ok := n.(*core.Missing); return ok })
}

// has reports whether a node of a rule of m satisfies f.
func has(m *core.Module, f func(core.Node) bool) bool {
	found := false
	for _, r := range m.Rules {
		if r != nil && !found {
			core.Walk(r.Body, func(n core.Node) {
				if f(n) {
					found = true
				}
			})
		}
	}
	return found
}

// LocalRule reports whether Lower can lower the rule r: its captures can be variables of its
// function. Left-recursion leaders, whose growth the runtime owns, Operators Rules and rules with
// recovery keep runtime frames.
func LocalRule(r *core.Rule) bool {
	if r.Policy.Leader {
		return false
	}
	if _, ok := r.Body.(*core.OperatorsRule); ok {
		return false
	}
	ok := true
	core.Walk(r.Body, func(n core.Node) {
		switch n.(type) {
		case *core.Recover, *core.Nest, *core.OperatorsRule:
			ok = false
		}
	})
	return ok
}

// FramedBody reports whether LowerFrame can lower the body n: it has no Operators Rule or inlined
// call, which the runtime or a local function matches.
func FramedBody(n core.Node) bool {
	ok := true
	core.Walk(n, func(n core.Node) {
		switch n.(type) {
		case *core.Nest, *core.OperatorsRule:
			ok = false
		}
	})
	return ok
}

// LowerFrame lowers the body n with the capture scope slots, building its value if build, to the
// framed function name of the rule r: the body of a left-recursion leader or of a rule that
// recovers, or a line of an Operators Rule of r. Analyze must have run on m.
func LowerFrame(m *core.Module, r *core.Rule, n core.Node, slots []core.Slot, build bool, name string, opts lowerdata.Options) (*code.Module, error) {
	return verified(lowerFunc(m, core.ActionSitesOf(m), newTables(m), lowerdata.Func{Form: lowerdata.Frame, Rule: r, Name: name, Body: n, Slots: slots, Build: build}, opts))
}

// Outlinable reports whether a node can run as a function of its own (a lowerdata.Outline function): it is a framed
// body without a cut, whose flag the function would have to share with the enclosing backtracking points.
func Outlinable(n core.Node) bool {
	if !FramedBody(n) {
		return false
	}
	ok := true
	core.Walk(n, func(n core.Node) {
		switch n.(type) {
		case *core.Cut, *core.Stream:
			ok = false
		}
	})
	return ok
}

func lowerFrameBody(m *core.Module, sites *core.ActionSites, tb *tables, r *core.Rule, n core.Node, slots []core.Slot, build, stream, outline bool, name string, opts lowerdata.Options) (*code.Module, error) {
	if !FramedBody(n) {
		return nil, fmt.Errorf("a body of rule %s is not lowered to a framed function", r.Name)
	}
	if outline && opts.Inserts && HasMissing(n) {
		// An outlined node runs where the body of its rule is, not where the activation began.
		return nil, fmt.Errorf("internal error: an outlined node of rule %s has a #missing site", r.Name)
	}
	l := newLowerer(m, sites, tb, opts, name, &flow.Attrs{Rule: r.ID, Frame: true, Node: opts.Node, Document: opts.Document,
		Traced: opts.Traced, Suspend: opts.Suspend, Binds: n.Attrs().Eff.Set&core.EffBind != 0})
	l.frame = true
	l.stream = stream
	if stream && opts.Checkpoints {
		l.path = core.StreamPath(n)
	}
	l.top = n
	core.Walk(n, func(n core.Node) {
		if _, ok := n.(*core.Cut); ok {
			l.localCuts = true
		}
	})
	if l.localCuts {
		l.at.Cut = l.decl("cut", prim.TypeBool)
		l.set(l.at.Cut, code.R(prim.Cut))
		l.cut = l.at.Cut
	}
	if opts.Inserts && HasMissing(n) {
		// The #missing sites insert for the activation of the rule: a line of an Operators Rule runs
		// inside the activation that the rule's runtime began, and any other framed body, the body of a
		// leader or of a rule that recovers, begins where its activation does.
		l.act = l.decl("act", prim.TypeInt)
		if _, ok := r.Body.(*core.OperatorsRule); ok {
			l.set(l.act, call(flow.OpMissingActivation, nil))
		} else {
			l.set(l.act, pos())
		}
	}
	v := l.node(n, newScope(slots), build, l.at.Fail)
	if l.dead {
		v = nil
	}
	return l.module(v)
}

// Lower lowers the rule r of the module m, a LocalRule, to the function name. Analyze must have
// run on m. The terminal regions of the rule (corepass.TerminalRegions) are forms of the function
// (flow.Forms), which the terminals pass may match as one program.
func Lower(m *core.Module, r *core.Rule, name string, opts lowerdata.Options) (*code.Module, error) {
	return verified(lowerFunc(m, core.ActionSitesOf(m), newTables(m), lowerdata.Func{Form: lowerdata.Flat, Rule: r, Name: name}, opts))
}

func lowerFlat(m *core.Module, sites *core.ActionSites, tb *tables, r *core.Rule, name string, opts lowerdata.Options) (*code.Module, error) {
	if !LocalRule(r) {
		return nil, fmt.Errorf("rule %s is not lowered to a local function", r.Name)
	}
	return lowerLocal(m, sites, tb, r, -1, false, name, opts)
}

// LocalLine reports whether the lowering can lower the operand line n of an Operators Rule to a local
// function (lowerdata.Func.Line): its captures can be variables of the function, as LocalRule says of
// a rule.
func LocalLine(n *core.OpLine) bool {
	ok := n != nil && n.Body != nil
	if ok {
		core.Walk(n.Body, func(n core.Node) {
			switch n.(type) {
			case *core.Recover, *core.Nest, *core.OperatorsRule:
				ok = false
			}
		})
	}
	return ok
}

// lowerFlatLine lowers the operand line n of the Operators Rule r to the local function name: the
// function of a rule whose body, capture scope and end are the line's, and whose value is the line's
// (the runtime's lineValue): that of the line's action, evaluated over the range of the line's match,
// or the value of the line's expression with the line's captures. A cut at the top level of the line
// sets the Cut register, which the Operators Rule loop reads after the line.
func lowerFlatLine(m *core.Module, sites *core.ActionSites, tb *tables, r *core.Rule, n *core.OpLine, name string, opts lowerdata.Options) (*code.Module, error) {
	if !LocalLine(n) {
		return nil, fmt.Errorf("a line of rule %s is not lowered to a local function", r.Name)
	}
	line := &core.Rule{ID: r.ID, Name: r.Name, Where: r.Where, Body: n.Body, Scope: n.Scope, Want: n.Want,
		Finish: core.Finish{Kind: core.FinishScope, Shape: n.Shape}}
	site := -1
	if n.Action != nil {
		line.Finish = core.Finish{Kind: core.FinishAction, Action: n.Action}
		site = sites.Of(n)
	}
	return lowerLocal(m, sites, tb, line, site, true, name, opts)
}

// cutRegister stands for the Cut register as the cut flag of the outermost scope of a local function
// of a line (lowerer.cut).
const cutRegister = "\x00cut"

// lowerLocal lowers r, a rule or an operand line as a rule, to the local function name. site is the
// site of the action of the end of a line, and line reports a line, whose cuts at the top level the caller reads.
func lowerLocal(m *core.Module, sites *core.ActionSites, tb *tables, r *core.Rule, site int, line bool, name string, opts lowerdata.Options) (*code.Module, error) {
	l := newLowerer(m, sites, tb, opts, name, &flow.Attrs{Rule: r.ID, Start: "start", Result: "v", Ctx: "c",
		Node:     opts.Node,
		Document: opts.Document,
		Traced:   opts.Traced,
		Suspend:  opts.Suspend,
		Binds:    r.Body.Attrs().Eff.Set&core.EffBind != 0})
	core.Walk(r.Body, func(n core.Node) {
		if _, ok := n.(*core.Cut); ok {
			l.localCuts = true
		}
	})
	l.regions = corepass.TerminalRegions(r)
	l.endSite = site
	if line && l.localCuts {
		l.cut = cutRegister
	}
	// The #missing sites insert for the activation of the rule, which begins at its entry.
	l.act = l.at.Start
	s := newScope(r.Scope)
	// The action of a line reads its text captures as values: only the scope of a rule holds ranges.
	for i := range r.Scope {
		if !line && opts.TextRange(r.Scope[i]) {
			if s.texts == nil {
				s.texts = make([]bool, len(r.Scope))
			}
			s.texts[i] = true
		}
	}
	text := opts.TextRules && core.TextRule(r)
	body := l.node(r.Body, s, r.Want && !text, l.at.Fail)
	switch {
	case l.dead:
	case text:
		l.set(l.at.Result, null()) // the end of the rule makes the value (lowerEnd)
	default:
		l.finish(r, s, body)
	}
	return l.module(nil)
}

type lowerer struct {
	// top is the root of a framed function, which stays in it.
	top core.Node
	// act is the local that holds the start of the activation of the rule, which the #missing sites
	// insert for (flow.insertMissing), in a function that lowers them.
	act string
	m   *core.Module
	// sites numbers the action sites of m, which the operations of predicates, bindings and actions
	// name.
	sites *core.ActionSites
	// tab holds the tables of m, which the module of the function carries.
	tab  *tables
	opts lowerdata.Options
	// fn is the function being lowered and at its attributes; body is the block that the body
	// leaves on failure (Attrs.Fail).
	fn   *code.Func
	at   *flow.Attrs
	body *code.Block
	n    int
	// loops holds the labels of the loops; an exit to one is a break.
	loops map[string]bool
	anon  int
	// stack holds the statement lists being written, the innermost last.
	stack []*[]code.Stmt
	// dead reports that the current point is unreachable; used holds the labels exited to from
	// reachable points.
	dead bool
	used map[string]bool
	// localCuts reports that the rule's body cuts; cut is the flag of the innermost backtracking
	// point, empty where cuts are discarded (at the rule's top level and inside lookaheads).
	localCuts bool
	cut       string
	// guarded is the class that begins the alternative guardedAlt being lowered, which the guard of
	// the choice guardedChoice has read and accepted. node forgets guarded at any other node.
	guarded       *core.ClassNode
	guardedAlt    core.Node
	guardedChoice *flow.ChoiceForm
	// forms record the forms of the function (flow.Attrs.Forms), formN counts their blocks, and
	// formStack holds the forms being written, the innermost last; regions are the roots of the
	// terminal regions of a local function.
	forms     *flow.Forms
	formN     int
	formStack []*flow.Form
	regions   map[core.Node]bool
	// frame reports a framed function.
	frame bool
	// endSite is the site of the action of the end of a local function of a line, or -1 in the function
	// of a rule, whose action has the rule's site (finish).
	endSite int
	// stream lowers the #stream repetition as the one that delivers the elements (lowerdata.Func.Stream).
	stream bool
	// streaming is the repetition of the Stream node being lowered in a stream parse (lowerdata.Func.Stream).
	streaming *core.Repeat
	// path is the path from the body to the Stream node in a function lowered with stream
	// (core.StreamPath): the top call of the start rule records the checkpoint along it, and resumes
	// from it (spec/runtime/streaming.md#recovery-in-a-stream).
	path []core.Node
	// carried holds the captured sequences being lowered whose values carry the captures made in
	// them (carry), innermost last.
	carried []*carry
	// counts holds the variables of the counts of the repetitions being lowered, which the guards of
	// commit points read, and anchoring the node whose anchor was emitted last (commits.go).
	counts    map[*core.Repeat]string
	anchoring core.Node
}

// carry is a captured expression being lowered whose value is the tuple of its elements, which
// carries the captures made inside it (spec/language/actions.md: a captured sequence carries the
// captures inside it). A capture inside it sets its slot of the scope s and also the variable of the
// slot in vars, which starts empty and which a backtracking point inside it saves and restores with
// the slot, so that the value takes exactly the captures that its match made, and not the earlier
// value of a slot that a capture outside it of the same name set.
type carry struct {
	s     *scope
	slots []int
	vars  map[int]string
}

// carryVars returns the variables of the slot of the scope s in the captured sequences being lowered.
func (l *lowerer) carryVars(s *scope, slot int) []string {
	var vars []string
	for _, c := range l.carried {
		if v, ok := c.vars[slot]; ok && c.s == s {
			vars = append(vars, v)
		}
	}
	return vars
}

// setCarried sets the variables of the slot of the scope s in the captured sequences being lowered
// to the captured value v.
func (l *lowerer) setCarried(s *scope, slot int, v code.Expr) {
	for _, cv := range l.carryVars(s, slot) {
		l.set(cv, v)
	}
}

// carries reports whether the capture n gives its value the captures made inside it: its body's value
// where it is captured is the tuple of the body's elements, and the body may set slots of the scope.
func carries(n *core.Capture) bool {
	return n.Project == "" && n.Body.Attrs().Shape.Mode == core.SingleTuple && len(n.Body.Attrs().Eff.Slots) > 0
}

// carryBegin begins the captured sequence n of the scope s, whose captures its value carries.
func (l *lowerer) carryBegin(n *core.Capture, s *scope) *carry {
	c := &carry{s: s, slots: n.Body.Attrs().Eff.Slots, vars: map[int]string{}}
	for _, slot := range c.slots {
		v := l.decl("k", prim.TypeValue)
		l.set(v, null())
		c.vars[slot] = v
	}
	l.carried = append(l.carried, c)
	return c
}

// carryEnd ends the captured sequence c, whose value v matched from start, and returns v with the
// captures made in it attached.
func (l *lowerer) carryEnd(c *carry, v, start code.Expr) code.Expr {
	l.carried = l.carried[:len(l.carried)-1]
	names := make([]string, len(c.slots))
	vals := make([]string, len(c.slots))
	for i, slot := range c.slots {
		names[i], vals[i] = c.s.slots[slot].Name, c.vars[slot]
	}
	attached := l.decl("v", prim.TypeValue)
	if !l.opts.Node {
		l.set(attached, attach(v, start, &prim.Names{List: names}, vals, false))
		return use(attached)
	}
	// The Node runtime attaches the captures of a frame: a frame of their own takes the values.
	declared := &prim.Names{List: names, Declared: true}
	frame, prev := l.decl("x", prim.TypeFrame), l.decl("x", prim.TypeFrame)
	l.set(prev, call(flow.OpFrame, nil))
	l.set(frame, call(flow.OpNewFrame, declared))
	l.setFrame(use(frame))
	for i, k := range vals {
		l.emit(do(flow.OpSetCapture, prim.Slot(i), use(k)))
	}
	l.setFrame(use(prev))
	l.set(attached, call(flow.OpAttachFrame, prim.Attach{Names: declared, Frame: true}, v, start, use(frame)))
	l.emit(do(flow.OpDeclareNames, declared))
	return use(attached)
}

// newLowerer returns a lowerer of the function name with the attributes at, whose body is the block
// that it leaves on failure.
func newLowerer(m *core.Module, sites *core.ActionSites, tb *tables, opts lowerdata.Options, name string, at *flow.Attrs) *lowerer {
	at.Fail = "fail"
	at.Forms = &flow.Forms{}
	l := &lowerer{m: m, sites: sites, tab: tb, opts: opts, at: at, fn: &code.Func{Name: name, Attrs: at}, body: &code.Block{Label: at.Fail},
		used: map[string]bool{}, loops: map[string]bool{}, forms: at.Forms}
	l.stack = []*[]code.Stmt{&l.body.Stmts}
	return l
}

// module returns the module of the lowered function, at the Flow stage, if the Flow verifier accepts it:
// a function that breaks an invariant is a lowering error, not something for the printer to write.
//
// The body of the function is the block labeled Attrs.Fail, which an exit on failure leaves; the
// caller prints what follows success and failure. A framed function ends its block by publishing its
// cut flag (Attrs.Cut) and returning value (the null value where it is nil, because the function cannot
// succeed) and true; after the block, it publishes the cut flag again and returns the null value and
// false. A local function declares its entry variables (Start, Result, Ctx) as locals after its
// variables (Attrs.Vars), and so does a rule end, with its body value and its captures.
func (l *lowerer) module(value code.Expr) (*code.Module, error) {
	fn, at := l.fn, l.at
	at.Forms.N = l.n
	fn.Body = l.body
	for _, e := range []struct {
		name string
		t    prim.Type
	}{{at.Start, prim.TypeInt}, {at.Result, prim.TypeValue}, {at.Ctx, prim.TypeCtx}, {at.Body, prim.TypeValue}, {at.Captures, prim.TypeFrame}} {
		if e.name != "" {
			fn.Locals = append(fn.Locals, code.P(e.name, prim.CodeType(e.t)))
		}
	}
	if at.Frame {
		t := code.THandle(prim.TValue)
		fn.Results = []code.Type{t, code.TBool}
		publish := func() []code.Stmt {
			if at.Cut == "" {
				return nil
			}
			return []code.Stmt{&code.Set{Dst: []code.Place{{Name: prim.Cut, Reg: true}}, Values: []code.Expr{code.L(at.Cut)}}}
		}
		if value == nil {
			value = null()
		}
		l.body.Stmts = append(append(l.body.Stmts, publish()...), &code.Return{Values: []code.Expr{value, code.BoolC(true)}})
		fn.Body = &code.Block{Stmts: append(append([]code.Stmt{l.body}, publish()...),
			&code.Return{Values: []code.Expr{null(), code.BoolC(false)}})}
	}
	unshare(fn.Body)
	at.Forms.Named, at.Forms.Order = flow.NamedVars(fn.Body), append([]string(nil), at.Vars...)
	m := code.EnterFlow(flow.NewModule("flow " + fn.Name)).Module()
	m.Attrs = l.tab.t
	m.Funcs = append(m.Funcs, fn)
	return m, nil
}

// scope is a capture scope: its slots and the variables made for them.
type scope struct {
	slots []core.Slot
	vars  []string
	// spans holds the variables of the start and the end of the range of each text slot that the
	// function holds as a range (textSlot), or "" for the others.
	spans [][2]string
	// texts reports the slots that the function holds as ranges (lowerdata.Options.TextRange): only the
	// scope of the rule of a flat function has them.
	texts []bool
}

func newScope(slots []core.Slot) *scope {
	return &scope{slots: slots, vars: make([]string, len(slots)), spans: make([][2]string, len(slots))}
}

func (l *lowerer) emit(s code.Stmt) {
	l.tab.control.Poll()
	p := l.stack[len(l.stack)-1]
	*p = append(*p, s)
}

// open begins a block of the label lb in the current statement list; close ends it.
func (l *lowerer) open(lb string) *code.Block {
	b := &code.Block{Label: lb}
	l.emit(b)
	l.stack = append(l.stack, &b.Stmts)
	return b
}

func (l *lowerer) close(b *code.Block) {
	l.stack = l.stack[:len(l.stack)-1]
	if l.used[b.Label] {
		l.dead = false
	}
}

// loop begins the loop lp in the current statement list; endLoop ends it. The point after a loop
// is reachable: every loop can be left.
func (l *lowerer) loop(lp *code.Loop) {
	l.loops[lp.Label] = true
	lp.Body = &code.Block{}
	l.emit(lp)
	l.stack = append(l.stack, &lp.Body.Stmts)
}

func (l *lowerer) endLoop() {
	l.stack = l.stack[:len(l.stack)-1]
	l.dead = false
}

// decl makes a variable of the type t, named with prefix and the counter.
func (l *lowerer) decl(prefix string, t prim.Type) string {
	l.n++
	return l.local(fmt.Sprintf("%s%d", prefix, l.n), t)
}

func (l *lowerer) local(name string, t prim.Type) string {
	l.fn.Locals = append(l.fn.Locals, code.P(name, prim.CodeType(t)))
	l.at.Vars = append(l.at.Vars, name)
	return name
}

// shared returns the variable name shared by the whole function, making it at its first use.
func (l *lowerer) shared(name string, t prim.Type) string {
	l.forms.Events = append(l.forms.Events, &flow.Event{Name: name, Vars: len(l.at.Vars), Outer: l.outer()})
	for _, v := range l.at.Vars {
		if v == name {
			return v
		}
	}
	return l.local(name, t)
}

func (l *lowerer) label() string {
	l.n++
	return fmt.Sprintf("L%d", l.n)
}

// loopLabel returns the label of a new loop, which the lowering leaves unnamed (prim.UnnamedLabel).
func (l *lowerer) loopLabel() string {
	l.anon++
	return prim.UnnamedLabel(l.anon)
}

// jump returns the statement that leaves the block or loop to.
func (l *lowerer) jump(to string) code.Stmt {
	if l.loops[to] {
		return &code.Break{Label: to}
	}
	return &code.Exit{Label: to}
}

func (l *lowerer) ok() string { return l.shared("ok", prim.TypeBool) }

// exit leaves the block or loop to; the point after it is unreachable.
func (l *lowerer) exit(to string) {
	if !l.dead {
		l.used[to] = true
	}
	l.emit(l.jump(to))
	l.dead = true
}

func (l *lowerer) cont(to string) {
	l.emit(&code.Continue{Label: to})
	l.dead = true
}

// failIf leaves the block fail, after the statements pre, when cond holds.
func (l *lowerer) failIf(init *code.Set, cond code.Expr, fail string, pre ...code.Stmt) {
	if !l.dead {
		l.used[fail] = true
	}
	l.emit(&code.If{Init: init, Cond: cond, Then: &code.Block{Stmts: append(pre, l.jump(fail))}})
}

// set assigns x to the variable dst.
func (l *lowerer) set(dst string, x code.Expr) {
	l.emit(code.Assign(dst, x))
}

// setPos, setEnv and setFrame assign x to the registers of the position, the environment and the frame.
func (l *lowerer) setPos(x code.Expr) {
	l.emit(&code.Set{Dst: []code.Place{{Name: prim.Pos, Reg: true}}, Values: []code.Expr{x}})
}

func (l *lowerer) setEnv(x code.Expr) { l.emit(do(flow.OpSetEnv, nil, x)) }

func (l *lowerer) setFrame(x code.Expr) { l.emit(do(flow.OpSetFrame, nil, x)) }

// step emits the step of an iteration of a repetition under logical units (lowerdata.Options.Logical),
// which counts nothing and checks the counter of the units (flow.step).
func (l *lowerer) step() {
	if l.opts.Logical {
		l.emit(do(flow.OpStep, nil))
	}
}

// capVar returns the variable of the slot of s, making it at its first use.
func (l *lowerer) capVar(s *scope, slot int) string {
	if l.textSlot(s, slot) {
		panic(fmt.Sprintf("flowlower: the variable of the text slot %s", s.slots[slot].Name))
	}
	if s.vars[slot] == "" {
		s.vars[slot] = l.decl("k", prim.TypeValue)
	}
	return s.vars[slot]
}

// textSlot reports whether the function holds the slot of s as the range of its match: a text slot of
// the rule of a flat function that its options hold so (lowerdata.Options.TextRange).
func (l *lowerer) textSlot(s *scope, slot int) bool {
	return s.texts != nil && s.texts[slot]
}

// spanVars returns the variables of the start and the end of the range of the text slot of s. A
// variable of grammar code starts at zero, so that a slot that no capture set reads as the empty text,
// as text reads the null value.
func (l *lowerer) spanVars(s *scope, slot int) [2]string {
	if s.spans[slot][0] == "" {
		s.spans[slot] = [2]string{l.decl("x", prim.TypeInt), l.decl("x", prim.TypeInt)}
	}
	return s.spans[slot]
}

// slotVars declares the variables of every slot of s.
func (l *lowerer) slotVars(s *scope) {
	for i := range s.slots {
		if l.textSlot(s, i) {
			l.spanVars(s, i)
		} else {
			l.capVar(s, i)
		}
	}
}

// mark is the state a backtracking point restores: in a framed function, the mark state of the
// whole parser state.
type mark struct {
	pos, rec, env string
	// missing is the length of the path of insertions, saved where the code after the mark may insert.
	missing string
	saves   [][2]string // capture variable, saved value
	state   string
}

// at is the position of the mark.
func (m mark) at() code.Expr {
	if m.state != "" {
		return call(flow.OpMarkPos, nil, use(m.state))
	}
	return use(m.pos)
}

// mark saves the state before n; with saves, also the capture slots of s that n may write.
func (l *lowerer) mark(s *scope, n core.Node, saves bool) mark {
	if l.frame {
		m := mark{state: l.decl("x", prim.TypeMark)}
		eff := n.Attrs().Eff
		rec := eff.Set&core.EffRecover != 0
		st := prim.StateMark{Env: eff.Set&core.EffBind != 0, Rec: rec, Missing: rec && l.opts.Inserts}
		core.Walk(n, func(n core.Node) {
			if _, ok := n.(*core.Capture); ok {
				st.Trail = true
			}
		})
		l.set(m.state, call(flow.OpMarkState, st))
		if saves {
			l.saveCarried(&m, s, eff.Slots)
		}
		return m
	}
	m := mark{pos: l.decl("x", prim.TypeInt)}
	if l.opts.Recovers {
		m.rec = l.decl("x", prim.TypeInt)
		l.emit(&code.Set{Dst: []code.Place{{Name: m.pos}, {Name: m.rec}}, Values: []code.Expr{pos(), call(flow.OpRecLen, nil)}})
	} else {
		l.set(m.pos, pos())
	}
	eff := n.Attrs().Eff
	m.missing = l.missingMark(eff)
	if eff.Set&core.EffBind != 0 {
		m.env = l.decl("x", prim.TypeEnv)
		l.set(m.env, call(flow.OpEnv, nil))
	}
	if saves {
		for _, slot := range eff.Slots {
			if l.textSlot(s, slot) {
				for _, k := range l.spanVars(s, slot) {
					sv := l.decl("x", prim.TypeInt)
					l.set(sv, use(k))
					m.saves = append(m.saves, [2]string{k, sv})
				}
				continue
			}
			k := l.capVar(s, slot)
			sv := l.decl("x", prim.TypeValue)
			l.set(sv, use(k))
			m.saves = append(m.saves, [2]string{k, sv})
		}
		l.saveCarried(&m, s, eff.Slots)
	}
	return m
}

// saveCarried adds to m the variables of the slots of the scope s in the captured sequences being
// lowered.
func (l *lowerer) saveCarried(m *mark, s *scope, slots []int) {
	for _, slot := range slots {
		for _, k := range l.carryVars(s, slot) {
			sv := l.decl("x", prim.TypeValue)
			l.set(sv, use(k))
			m.saves = append(m.saves, [2]string{k, sv})
		}
	}
}

// reset restores the state saved by m.
func (l *lowerer) reset(m mark) {
	if m.state != "" {
		l.emit(do(flow.OpReset, nil, use(m.state)))
		for _, kv := range m.saves {
			l.set(kv[0], use(kv[1]))
		}
		return
	}
	if m.rec == "" {
		l.setPos(use(m.pos))
	} else {
		l.emit(do(flow.OpRestore, nil, use(m.pos), use(m.rec)))
	}
	l.resetMissing(m.missing)
	if m.env != "" {
		l.setEnv(use(m.env))
	}
	for _, kv := range m.saves {
		l.set(kv[0], use(kv[1]))
	}
}

// missingMark saves the length of the path of insertions before code of the effects eff, if that code
// may insert (lowerdata.Options.Inserts), and returns its variable, or "".
func (l *lowerer) missingMark(eff core.Effects) string {
	if !l.opts.Inserts || eff.Set&core.EffRecover == 0 {
		return ""
	}
	v := l.decl("x", prim.TypeInt)
	l.set(v, call(flow.OpMissingLen, nil))
	return v
}

// resetMissing drops the insertions made after missingMark saved v, if it saved one.
func (l *lowerer) resetMissing(v string) {
	if v != "" {
		l.emit(do(flow.OpResetMissing, nil, use(v)))
	}
}

// cutNode lowers a backtracking point's body with a cut flag of its own, if the rule cuts.
func (l *lowerer) cutNode(n core.Node, s *scope, build bool, fail string) (code.Expr, string) {
	if !l.localCuts {
		return l.node(n, s, build, fail), ""
	}
	prev := l.cut
	cut := l.decl("cut", prim.TypeBool)
	l.set(cut, code.BoolC(false))
	l.cut = cut
	v := l.node(n, s, build, fail)
	l.cut = prev
	return v, cut
}

// cutFail fails, after the statements cleanup, when the body of a backtracking point cut.
func (l *lowerer) cutFail(cut string, fail string, cleanup ...code.Stmt) {
	if cut != "" {
		l.failIf(nil, use(cut), fail, cleanup...)
	}
}

// node lowers n, leaving fail when it fails, and returns its value: nil unless build.
func (l *lowerer) node(n core.Node, s *scope, build bool, fail string) code.Expr {
	l.tab.control.Poll()
	if l.dead {
		return null()
	}
	if l.guarded != nil && n != l.guarded && n != l.guardedAlt {
		// Only the first node the alternative matches may consume the guard's character.
		l.guarded = nil
	}
	if l.anchors(n) {
		return l.anchored(n, s, build, fail)
	}
	if l.outlines(n) {
		return l.outlined(n, s, build, fail)
	}
	if l.regions[n] {
		form := l.openForm(flow.FormRegion, n, build, fail)
		form.Terminal = l.tab.terminal(n)
		delete(l.regions, n) // the region's root is lowered as itself inside its form
		v := l.node(n, s, build, fail)
		l.regions[n] = true
		l.closeForm(form)
		return v
	}
	switch n := n.(type) {
	case *core.Lit:
		return l.lit(n, build, fail)
	case *core.Missing:
		return l.missing(n, s, build, fail)
	case *core.ClassNode:
		form := l.openForm(flow.FormClass, n, build, fail)
		form.Class = l.tab.class(n.Class)
		if n == l.guarded {
			form.Guard = l.guardedChoice
		}
		l.forms.Classes = append(l.forms.Classes, form)
		ch, size, ok := l.shared("ch", prim.TypeRune), l.shared("size", prim.TypeInt), l.ok()
		l.demandChar()
		l.emit(peek(ch, size, ok))
		l.failIf(nil, code.Bin("||", code.Not(use(ok)), code.Not(call(flow.OpInClass, form.Class, use(ch)))), fail,
			do(flow.OpExpect, prim.Expectation{Exp: prim.ExpID(n.Class.Exp)}, pos()))
		v := l.single(size, build, n.Attrs().Own)
		l.closeForm(form)
		return v
	case *core.Any:
		size, ok := l.shared("size", prim.TypeInt), l.ok()
		l.demandChar()
		l.emit(peek("", size, ok))
		l.failIf(nil, code.Not(use(ok)), fail, do(flow.OpExpect, prim.Expectation{Exp: 0}, pos()))
		return l.single(size, build, n.Attrs().Own)
	case *core.Call:
		return l.callRule(l.ruleCall(n), build, fail)
	case *core.Seq:
		return l.seq(n, s, build, fail)
	case *core.Choice:
		return l.choice(n, s, build, fail)
	case *core.Stream:
		if l.stream {
			if !l.frame || n.Repeat.Project != "" {
				panic("flow: a stream repetition is lowered in a framed function and is not projected")
			}
			l.streaming = n.Repeat
		}
		return l.repeat(n.Repeat, s, build, fail)
	case *core.Repeat:
		return l.repeat(n, s, build, fail)
	case *core.Scan:
		return l.scan(n, fail)
	case *core.Opt:
		m := l.mark(s, n.Body, true)
		var v string
		if build {
			v = l.decl("v", prim.TypeValue)
		}
		f, done := l.label(), l.label()
		bd := l.open(done)
		bf := l.open(f)
		x, cut := l.cutNode(n.Body, s, build, f)
		if build {
			l.set(v, l.shapeOne(n.Body, x, m.at(), false, n.Attrs().Own))
		}
		if l.used[f] {
			l.exit(done)
			l.close(bf)
			l.reset(m)
			l.cutFail(cut, fail)
			if build {
				l.set(v, null())
				if n.Attrs().Shape.Scope == core.ScopeOwn {
					l.set(v, scopeTuple(use(v), m.at(), n.Attrs().Own))
				}
			}
			l.close(bd)
		} else {
			l.close(bf)
			l.close(bd)
		}
		if !build {
			return null()
		}
		return use(v)
	case *core.Look:
		if n.Neg {
			return l.not(n, s, fail)
		}
		// The lookahead goes back to its start and discards the errors recovered inside it, and
		// keeps its captures and bindings.
		start := l.decl("x", prim.TypeInt)
		var rec string
		if l.opts.Recovers && n.Body.Attrs().Eff.Set&core.EffRecover != 0 {
			rec = l.decl("x", prim.TypeInt)
			l.emit(&code.Set{Dst: []code.Place{{Name: start}, {Name: rec}}, Values: []code.Expr{pos(), call(flow.OpRecLen, nil)}})
		} else {
			l.set(start, pos())
		}
		missing := l.missingMark(n.Body.Attrs().Eff)
		back := func() {
			if rec == "" {
				l.setPos(use(start))
			} else {
				l.emit(do(flow.OpRestore, nil, use(start), use(rec)))
			}
			l.resetMissing(missing)
		}
		l.emit(do(flow.OpSilent, prim.Silence{Delta: 1, Site: n.Site}))
		f, done := l.label(), l.label()
		bd := l.open(done)
		bf := l.open(f)
		prev := l.cut
		l.cut = ""
		l.node(n.Body, s, n.Body.Attrs().Want, f)
		l.cut = prev
		l.emit(do(flow.OpSilent, prim.Silence{Delta: -1, Site: n.Site, Ok: true}))
		back()
		if l.used[f] {
			l.exit(done)
			l.close(bf)
			l.emit(do(flow.OpSilent, prim.Silence{Delta: -1, Site: n.Site}))
			back()
			l.exit(fail)
			l.close(bd)
		} else {
			l.close(bf)
			l.close(bd)
		}
		return null()
	case *core.Text:
		var start string
		if build {
			start = l.decl("x", prim.TypeInt)
			l.set(start, pos())
		}
		l.node(n.Body, s, false, fail)
		if !build {
			return null()
		}
		v := l.decl("v", prim.TypeValue)
		l.set(v, l.match(use(start), call(flow.OpText, nil, use(start)), n.Attrs().Own))
		return use(v)
	case *core.Drop:
		l.node(n.Body, s, false, fail)
		return null()
	case *core.Capture:
		if l.frame {
			return l.frameCapture(n, s, build, fail)
		}
		if l.textSlot(s, n.Slot) {
			l.textCapture(n, s, fail)
			return null()
		}
		k := l.capVar(s, n.Slot)
		var v code.Expr
		if n.Project != "" {
			v = l.projectRepeat(n.Body.(*core.Repeat), fail)
		} else {
			start := l.decl("x", prim.TypeInt)
			l.set(start, pos())
			var c *carry
			if carries(n) {
				c = l.carryBegin(n, s)
			}
			v = l.captured(n, s, use(start), fail)
			if c != nil {
				v = l.carryEnd(c, v, use(start))
			}
		}
		l.set(k, v)
		l.setCarried(s, n.Slot, v)
		if !build {
			return null()
		}
		return v
	case *core.Succeed:
		return null()
	case *core.FailNode:
		l.exit(fail)
		return null()
	case *core.Cut:
		switch l.cut {
		case "":
		case cutRegister:
			l.emit(&code.Set{Dst: []code.Place{{Name: prim.Cut, Reg: true}}, Values: []code.Expr{code.BoolC(true)}})
		default:
			l.set(l.cut, code.BoolC(true))
		}
		return null()
	case *core.Anchor:
		op := flow.OpAtAnchor
		if n.Kind == core.EndInput || n.Kind == core.EndLine {
			// An end anchor reads the character at the position, which a suspended stream demands first: the end
			// of the input is known when the stream is final, and a line's end when the next character is.
			op = flow.OpAtEnd
			l.demandChar()
		}
		l.failIf(nil, code.Not(call(op, anchors[n.Kind].a)), fail, do(flow.OpExpect, prim.Expectation{Exp: anchors[n.Kind].exp}, pos()))
		return null()
	case *core.Pred:
		c, args := l.actionCaps(n.Action, s)
		l.failIf(nil, code.Not(call(flow.OpPred, prim.Predicate{Action: l.sites.Of(n), Capture: c}, args...)), fail)
		return null()
	case *core.BindNode:
		c, args := l.actionCaps(n.Action, s)
		l.failIf(nil, code.Not(call(flow.OpBind, prim.Binding{Var: n.Var, Action: l.sites.Of(n), Capture: c}, args...)), fail)
		return null()
	case *core.Label:
		return l.label_(n, s, build, fail)
	case *core.Recover:
		if l.frame {
			return l.recover(n, s, build, fail)
		}
	}
	panic(fmt.Sprintf("flow: cannot lower %T", n))
}

// demandChar emits the demand of one character at the position before a read of it, for a suspended stream
// (lowerdata.Options.Suspend).
func (l *lowerer) demandChar() {
	for _, st := range l.charDemand() {
		l.emit(st)
	}
}

// charDemand returns the statement that demands one character at the position before a read of it, for a
// suspended stream (lowerdata.Options.Suspend), or none: for a statement that is emitted in a block of its own.
func (l *lowerer) charDemand() []code.Stmt {
	if !l.opts.Suspend {
		return nil
	}
	return []code.Stmt{do(flow.OpInputDemand, prim.Demand{Char: true})}
}

// lit lowers a literal.
func (l *lowerer) lit(n *core.Lit, build bool, fail string) code.Expr {
	var start string
	if build {
		start = l.decl("x", prim.TypeInt)
		l.set(start, pos())
	}
	ok := l.ok()
	if l.opts.Suspend {
		l.emit(do(flow.OpInputDemand, prim.Demand{Lit: lit(n)}))
	}
	l.failIf(&code.Set{Dst: []code.Place{{}, {Name: ok}}, Values: []code.Expr{call(flow.OpMatchLit, lit(n))}}, code.Not(use(ok)), fail)
	if !build {
		return null()
	}
	v := l.decl("v", prim.TypeValue)
	var text code.Expr = call(flow.OpStr, prim.Chars(n.Text))
	switch {
	case n.Fold:
		// The input matched may differ in case from the literal: the node holds the input.
		text = call(flow.OpText, nil, use(start))
	case strings.ContainsRune(n.Text, '�'):
		text = call(flow.OpLiteralText, prim.Chars(n.Text), use(start))
	}
	l.set(v, l.match(use(start), text, n.Attrs().Own))
	return use(v)
}

// missing lowers a #missing site: its body, the literal, and where the literal does not match, the
// insertion of its text. Without lowerdata.Options.Inserts it lowers the literal alone. The expectations of the literal are recorded in a scope of their own: they are
// those of the error that an insertion builds, which the insertion keeps out of the enclosing record.
func (l *lowerer) missing(n *core.Missing, s *scope, build bool, fail string) code.Expr {
	if !l.opts.Inserts {
		// A lowering for parses that never insert matches the literal alone (lowerdata.Options.Inserts).
		return l.node(n.Body, s, build, fail)
	}
	start := l.decl("x", prim.TypeInt)
	l.set(start, pos())
	mk, far, exps := l.decl("x", prim.TypeExpMark), l.decl("x", prim.TypeInt), l.decl("x", prim.TypeExpIDs)
	l.set(mk, call(flow.OpIsolate, nil))
	var v string
	if build {
		v = l.decl("v", prim.TypeValue)
	}
	f, done := l.label(), l.label()
	bd := l.open(done)
	bf := l.open(f)
	x := l.node(n.Body, s, build, f)
	l.emit(&code.Set{Dst: []code.Place{{Name: far}, {Name: exps}}, Values: []code.Expr{call(flow.OpUnisolate, nil, use(mk))}})
	l.emit(do(flow.OpMergeExpected, nil, use(far), use(exps)))
	if build {
		l.set(v, x)
	}
	l.exit(done)
	l.close(bf)
	l.emit(&code.Set{Dst: []code.Place{{Name: far}, {Name: exps}}, Values: []code.Expr{call(flow.OpUnisolate, nil, use(mk))}})
	l.setPos(use(start))
	err, ok := l.decl("x", prim.TypeError), l.decl("x", prim.TypeBool)
	l.emit(&code.Set{Dst: []code.Place{{Name: err}, {Name: ok}}, Values: []code.Expr{call(flow.OpInsertMissing, insertion(n), use(l.act), use(exps))}})
	l.failIf(nil, code.Not(use(ok)), fail, do(flow.OpMergeExpected, nil, use(far), use(exps)))
	if build {
		l.set(v, l.missingValue(insertionValue(n), use(start), use(err)))
	}
	l.close(bd)
	if !build {
		return null()
	}
	return use(v)
}

// single consumes the character of the given size, after a successful peek.
func (l *lowerer) single(size string, build, own bool) code.Expr {
	if !build {
		l.emit(do(flow.OpAdvance, nil, use(size)))
		return null()
	}
	start, v := l.decl("x", prim.TypeInt), l.decl("v", prim.TypeValue)
	l.set(start, pos())
	l.emit(do(flow.OpAdvance, nil, use(size)))
	l.set(v, l.match(use(start), call(flow.OpText, nil, use(start)), own))
	return use(v)
}

func (l *lowerer) seq(n *core.Seq, s *scope, build bool, fail string) code.Expr {
	var start, kids string
	if build {
		start, kids = l.decl("x", prim.TypeInt), l.decl("x", prim.TypeVals)
		l.set(start, pos())
		l.set(kids, call(flow.OpNewVals, prim.Room(n.Attrs().Shape.K)))
	}
	// A sequence on the path to the #stream repetition records the items before the item on the path
	// in the checkpoint, and replays them when it resumes (pathItem).
	path := core.PathItem(n, l.path)
	var resumes, records string
	if path > 0 {
		resumes, records = l.decl("x", prim.TypeBool), l.decl("x", prim.TypeBool)
		l.set(resumes, call(flow.OpResumeTop, nil))
		l.set(records, call(flow.OpCheckpointOn, nil))
	}
	// The value is the tuple node of the elements, flattened through nested sequences.
	var seq *flow.SeqForm
	if !build && !n.Attrs().Want && path < 0 {
		seq = &flow.SeqForm{ID: int32(n.Attrs().ID), Items: make([]*flow.Form, len(n.Items)), Outer: l.outer()}
	}
	classes := 0
	for i, it := range n.Items {
		before := len(l.forms.Classes)
		var v code.Expr
		if i < path {
			v = l.pathItem(it, s, build, fail, resumes, records)
		} else {
			v = l.node(it, s, build, fail)
		}
		if _, ok := it.(*core.ClassNode); ok && seq != nil && len(l.forms.Classes) == before+1 {
			seq.Items[i] = l.forms.Classes[before]
			classes++
		}
		if !build {
			continue
		}
		switch sh := it.Attrs().Shape; {
		case sh.Elems:
			l.emit(code.Assign(kids, call(flow.OpAppend, prim.Spread(true), use(kids), v)))
		case sh.K == 1:
			l.emit(code.Assign(kids, call(flow.OpAppend, prim.Spread(false), use(kids), v)))
		}
	}
	if classes >= 2 {
		l.forms.Seqs = append(l.forms.Seqs, seq)
	}
	if !build {
		return null()
	}
	v := l.decl("v", prim.TypeValue)
	l.set(v, l.branch(false, n.Attrs().Own, use(start), use(kids)))
	return use(v)
}

// pathItem lowers the item it of a sequence on the path to the #stream repetition, before the item on
// the path, in the scope s: when the top call resumes (resumes), it replays the item from the
// checkpoint, its value, its end and the captures it made; otherwise it matches it, and records it in
// the checkpoint when the top call records (records).
func (l *lowerer) pathItem(it core.Node, s *scope, build bool, fail, resumes, records string) code.Expr {
	x := l.decl("v", prim.TypeValue)
	done, skip := l.label(), l.label()
	bd := l.open(done)
	bs := l.open(skip)
	l.failIf(nil, code.Not(use(resumes)), skip)
	l.set(x, call(flow.OpRestoreItem, nil))
	for _, slot := range it.Attrs().Eff.Slots {
		k := l.decl("v", prim.TypeValue)
		l.set(k, call(flow.OpRestoreSlot, nil))
		l.emit(do(flow.OpSetCapture, prim.Slot(slot), use(k)))
		l.setCarried(s, slot, use(k))
	}
	l.exit(done)
	l.close(bs)
	v := l.node(it, s, build, fail)
	if !build {
		v = null()
	}
	l.set(x, v)
	record := []code.Stmt{do(flow.OpCheckpointItem, nil, use(x))}
	for _, slot := range it.Attrs().Eff.Slots {
		record = append(record, do(flow.OpCheckpointSlot, nil, call(flow.OpFrameVal, prim.Slot(slot), call(flow.OpFrame, nil))))
	}
	l.emit(&code.If{Cond: use(records), Then: &code.Block{Stmts: record}})
	l.close(bd)
	return use(x)
}

// leadingClass returns the class that begins the alternative body n.
func leadingClass(n core.Node) *core.ClassNode {
	if s, ok := n.(*core.Seq); ok && len(s.Items) > 0 {
		n = s.Items[0]
	}
	c, _ := n.(*core.ClassNode)
	return c
}

// guard reports whether the alternative a keeps its guard, the rules whose calls its skip makes, and
// whether only a parse that is not a Document's takes the guard (outside), as the
// pass dispatch chose them (lowerdata.Options.Guarded).
func (l *lowerer) guard(a *core.Alt) (keep bool, calls []int, outside bool) {
	g, keep := l.opts.Guarded[a]
	return keep, g.Calls, g.Outside
}

func (l *lowerer) choice(n *core.Choice, s *scope, build bool, fail string) code.Expr {
	m := l.mark(s, n, true)
	var v string
	if build {
		v = l.decl("v", prim.TypeValue)
	}
	done := l.label()
	// A choice with an alternative that begins with a class is a form: the guarded-classes pass may
	// keep the size of the character the guards read, here, before the alternatives.
	var form *flow.ChoiceForm
	for _, a := range n.Alts {
		if leadingClass(a.Body) != nil {
			form = &flow.ChoiceForm{ID: int32(n.Attrs().ID), Event: &flow.Event{Vars: len(l.at.Vars), Outer: l.outer()}, Outer: l.outer()}
			l.forms.Events = append(l.forms.Events, form.Event)
			l.forms.Choices = append(l.forms.Choices, form)
			break
		}
	}
	bd := l.open(done)
	var ch, more string
	for _, a := range n.Alts {
		if l.dead {
			break // the alternatives after one that cannot fail are never tried
		}
		var bs *code.Block
		var guarded *core.ClassNode
		guard, skipped, outside := l.guard(a)
		if guard && a.Trivia != nil && l.opts.Guarded[a].Trivia {
			skip := l.label()
			bs = l.open(skip)
			l.failIf(nil, call(flow.OpTriviaSkips, l.tab.trivia(a.Trivia)), skip)
		} else if guard {
			// The alternative is skipped when the next character cannot begin it, and the guard examines
			// what the alternative would examine there. The guard of a literal compares the literal's first
			// character as the literal does (flow.guardLitFails), reading no further than the first byte
			// that differs. The guard of a class decodes the character, and one read serves the guards
			// of all of them.
			if !a.Guard.Lit && ch == "" {
				if ch == "" {
					ch, more = l.decl("x", prim.TypeRune), l.decl("x", prim.TypeBool)
				}
				p := peek(ch, "", more)
				if form != nil {
					form.Peeks = append(form.Peeks, p.(*code.Set))
				}
				l.demandChar()
				l.emit(p)
			}
			if a.GuardedClass {
				guarded = leadingClass(a.Body)
			}
			skip := l.label()
			bs = l.open(skip)
			pre := []code.Stmt{do(flow.OpExpect, prim.Expectation{Exp: prim.ExpID(a.Guard.Exp)}, pos())}
			if len(skipped) > 0 {
				pre = append(pre, do(flow.OpSkippedCalls, prim.SkippedCalls{Rules: skipped, Exp: prim.ExpID(a.Guard.Exp), Lit: a.Guard.Lit, Rune: a.Guard.Rune}))
			}
			if l.opts.Observe {
				if o, ok := l.observedSkip(a.Body); ok {
					pre = append(pre, do(flow.OpObserveSkip, o))
				}
			}
			var fails code.Expr
			if a.Guard.Lit {
				fails = call(flow.OpGuardLitFails, l.tab.guard(a.Guard))
			} else {
				fails = call(flow.OpGuardFails, l.tab.guard(a.Guard), use(ch), use(more))
			}
			if outside {
				// A Document parse evaluates the alternative without the guard (docMemoized).
				fails = code.And(code.Not(call(flow.OpInDocument, nil)), fails)
			}
			if l.opts.Inserts {
				// A literal that may insert its text matches where the next character cannot begin it.
				fails = code.And(code.Not(call(flow.OpInserting, nil)), fails)
			}
			if a.Guard.Lit {
				// The guard of a literal reads the character that the literal begins with, at the choice.
				l.demandChar()
			}
			l.failIf(nil, fails, skip, pre...)
		}
		f := l.label()
		bf := l.open(f)
		l.guarded, l.guardedAlt, l.guardedChoice = guarded, a.Body, form
		x, cut := l.cutNode(a.Body, s, build, f)
		if build {
			l.set(v, l.shapeOne(a.Body, x, m.at(), false, n.Attrs().Own))
		}
		l.exit(done)
		l.close(bf)
		l.reset(m)
		l.cutFail(cut, fail)
		if bs != nil {
			l.close(bs)
		}
	}
	l.exit(fail)
	l.close(bd)
	if !build {
		return null()
	}
	return use(v)
}

// shapeOne converts the value x of n, matched from start, to its value where it takes one
// element; with capture, where it is captured.
func (l *lowerer) shapeOne(n core.Node, x code.Expr, start code.Expr, capture, own bool) code.Expr {
	sh := n.Attrs().Shape
	if sh.Scope == core.ScopeWrap {
		if sh.Mode != core.SinglePass || sh.Elems {
			one := l.decl("v", prim.TypeValue)
			l.emit(&code.Set{Dst: []code.Place{{Name: one}, {}}, Values: []code.Expr{call(flow.OpShapeSingle, shape(sh, false), x, start)}})
			x = use(one)
		}
		v := l.decl("v", prim.TypeValue)
		l.set(v, scopeTuple(x, start, own))
		return use(v)
	}
	if sh.Mode == core.SinglePass && !sh.Elems {
		return x
	}
	v := l.decl("v", prim.TypeValue)
	if capture {
		l.set(v, call(flow.OpShapeCapture, shape(sh, own), x, start))
	} else {
		l.emit(&code.Set{Dst: []code.Place{{Name: v}, {}}, Values: []code.Expr{call(flow.OpShapeSingle, shape(sh, own), x, start)}})
	}
	return use(v)
}

// scopeTuple returns the tuple of the one value x, matched from start, that stands for the value of a
// rule or an iteration whose body makes the tuple of it in its parts (core.ScopeWrap, core.ScopeOwn). own
// reports that it is the value of the rule or operand line (core.Attrs.Own).
func scopeTuple(x, start code.Expr, own bool) code.Expr {
	return call(flow.OpScopeValue, prim.Shape{K: 1, Mode: prim.SinglePass, Tuple: true, Own: own}, x, start)
}

// not lowers a negative lookahead.
func (l *lowerer) not(n *core.Look, s *scope, fail string) code.Expr {
	m := l.mark(s, n.Body, true)
	l.emit(do(flow.OpSilent, prim.Silence{Delta: 1, Site: n.Site}))
	f := l.label()
	bf := l.open(f)
	prev := l.cut
	l.cut = ""
	l.node(n.Body, s, false, f)
	l.cut = prev
	l.emit(do(flow.OpSilent, prim.Silence{Delta: -1, Site: n.Site, Ok: true}))
	l.reset(m)
	l.exit(fail)
	l.close(bf)
	l.emit(do(flow.OpSilent, prim.Silence{Delta: -1, Site: n.Site}))
	l.reset(m)
	return null()
}

func (l *lowerer) repeat(n *core.Repeat, s *scope, build bool, fail string) code.Expr {
	if n.Site != 0 {
		return l.skipRepeat(n, s, fail)
	}
	if n.ScanSite != 0 {
		return l.scanSiteRepeat(n, s, build, fail)
	}
	if l.frame {
		return l.frameRepeat(n, s, build, fail)
	}
	// An element with captures has its own scope per iteration.
	own := n.Scope != nil
	es := s
	if own {
		es = newScope(n.Scope)
	}
	var start, base string
	if build {
		start, base = l.decl("x", prim.TypeInt), l.decl("x", prim.TypeInt)
		l.emit(&code.Set{Dst: []code.Place{{Name: start}, {Name: base}}, Values: []code.Expr{pos(), call(flow.OpKidsLen, nil)}})
	}
	rr := l.resumeBegin(n)
	run := l.runBegin(n, build, start, rr)
	count := l.decl("x", prim.TypeInt)
	l.set(count, num(0))
	l.countOf(n, count)
	lp := l.newLoop(n.Max, func(lp *code.Loop) {
		rr.next(l, count, "", build, lp)
		run.visit(l, count, lp)
	})
	m := l.mark(s, n.Body, !own)
	if own {
		l.clearScope(es, n.Body)
	}
	rr.begin(l)
	f := l.label()
	bf := l.open(f)
	v, cut := l.cutNode(n.Body, es, build, f)
	if build {
		sv := l.decl("v", prim.TypeValue)
		l.set(sv, call(flow.OpScopeValue, shape(n.Body.Attrs().Shape.Element(), false), v, use(m.pos)))
		v = use(sv)
	}
	if own && build {
		attached := l.decl("v", prim.TypeValue)
		l.set(attached, attach(v, use(m.pos), &prim.Names{List: core.SlotNames(es.slots)}, l.scopeVals(es), false))
		v = use(attached)
	}
	rr.end(l, true, v)
	l.emit(inc(count))
	if build {
		l.emit(run.push(do(flow.OpPushKid, nil, v), v))
	}
	l.emit(&code.If{Cond: code.Bin("==", pos(), use(m.pos)), Then: &code.Block{Stmts: []code.Stmt{l.jump(lp.Label)}}})
	l.commit(n)
	if l.used[f] {
		l.cont(lp.Label)
		l.close(bf)
		rr.end(l, false, null())
		l.reset(m)
		if build {
			l.cutFail(cut, fail, run.drop(do(flow.OpDropKids, nil, use(base)))...)
		} else {
			l.cutFail(cut, fail, run.drop(nil)...)
		}
		l.exitLoop(lp)
	} else {
		l.close(bf)
	}
	l.endLoop()
	if n.Min > 0 {
		cond := code.Bin("<", use(count), num(n.Min))
		if build {
			l.failIf(nil, cond, fail, run.drop(do(flow.OpDropKids, nil, use(base)))...)
		} else {
			l.failIf(nil, cond, fail, run.drop(nil)...)
		}
	}
	rr.finish(l)
	if !build {
		run.end(l, nil)
		return null()
	}
	list := l.decl("v", prim.TypeValue)
	run.end(l, func(hot bool) {
		var kids code.Expr = call(flow.OpKids, nil, use(base))
		if hot {
			kids = call(flow.OpSkipKids, nil)
		}
		l.set(list, l.branch(true, n.Attrs().Own, use(start), kids))
	})
	return use(list)
}

// resumeRun is the lowering of a repetition that a Document parse resumes (core.Repeat.Resume), as
// the engine runs it: the variable of whether the walk resumes its run (flow.resumeOn), set once when
// it begins, and of the run. A resuming walk first reuses the elements of the run that the record it
// took over holds (flow.resumeNext), each charging no step, evaluates each other element between
// flow.resumeBegin and flow.resumeEnd, and records the run if it matched (flow.resumeFinish); it is
// no walk of a run or scan site. A walk that does not resume, outside a Document parse or inside a
// lookahead or a skip expression, is the repetition's ordinary walk. nil for any other repetition,
// whose methods then emit nothing.
type resumeRun struct {
	on, r string
}

// ResumeMutation, when not zero, breaks how the top call of a start rule with a #stream repetition
// keeps the run of a Document, for the mutation tests of the resume of its recovery pass; nothing
// else sets it.
var ResumeMutation int

// The settings of ResumeMutation.
const (
	// ResumeReusedNoCheckpoint records no checkpoint at an element that the run reuses.
	ResumeReusedNoCheckpoint = 1 + iota
	// ResumeRunFromStart begins the run at the start of the repetition, not at the commit point where
	// a recovery pass resumes.
	ResumeRunFromStart
)

// resumeBegin begins the lowering of the repetition n at the position, before the walk of a run site
// begins. It returns nil if the lowering does not resume n: a skip-run site keeps no run, as in the
// engine. A projected repetition keeps the projected values of its elements in its run.
func (l *lowerer) resumeBegin(n *core.Repeat) *resumeRun {
	if !l.opts.Resume || !l.opts.Document || n.Resume == 0 || n.Site != 0 {
		return nil
	}
	rr := &resumeRun{on: l.decl("x", prim.TypeBool), r: l.decl("x", prim.TypeRun)}
	l.set(rr.on, call(flow.OpResumeOn, nil))
	start := prim.Resume{Site: n.Resume, Min: n.Min, Max: n.Max, Shiftable: n.Shiftable, Seeded: n.Seeded}
	l.emit(&code.If{Cond: use(rr.on), Then: &code.Block{Stmts: []code.Stmt{code.Assign(rr.r, call(flow.OpResumeStart, start))}}})
	return rr
}

// off returns the condition that the walk does not resume: cond, which holds for an ordinary walk,
// and that the walk does not resume.
func (rr *resumeRun) off(cond code.Expr) code.Expr {
	if rr == nil {
		return cond
	}
	return code.And(code.Not(use(rr.on)), cond)
}

// unless returns the statements ss, which a walk that does not resume runs.
func (rr *resumeRun) unless(ss ...code.Stmt) []code.Stmt {
	if rr == nil {
		return ss
	}
	return []code.Stmt{&code.If{Cond: code.Not(use(rr.on)), Then: &code.Block{Stmts: ss}}}
}

// next emits the beginning of an iteration of the loop lp, before its charge: a resuming walk stops
// when its run may take no more elements, and keeps the next element that the run reuses, gathered
// on the stack if build, and counted in count. If records names a variable, a walk of the top call of
// the start rule that holds in it that it records its checkpoint records the commit point at the end
// of the reused element too.
func (rr *resumeRun) next(l *lowerer, count, records string, build bool, lp *code.Loop) {
	if rr == nil {
		return
	}
	v, ok := l.decl("v", prim.TypeValue), l.decl("x", prim.TypeBool)
	keep := []code.Stmt{inc(count)}
	if build {
		keep = append(keep, do(flow.OpPushKid, nil, use(v)))
	}
	if records != "" && ResumeMutation != ResumeReusedNoCheckpoint {
		at := l.decl("x", prim.TypeInt)
		l.set(at, pos())
		keep = append(keep, &code.If{Cond: use(records), Then: &code.Block{Stmts: []code.Stmt{
			do(flow.OpCheckpoint, nil, use(count), code.Bin("==", pos(), use(at)), use(v), code.BoolC(build)),
		}}})
	}
	keep = append(keep, &code.Continue{Label: lp.Label})
	l.emit(&code.If{Cond: use(rr.on), Then: &code.Block{Stmts: []code.Stmt{
		&code.If{Cond: code.Not(call(flow.OpResumeMore, nil, use(rr.r))), Then: &code.Block{Stmts: []code.Stmt{l.jump(lp.Label)}}},
		&code.Set{Dst: []code.Place{{Name: v}, {Name: ok}}, Values: []code.Expr{call(flow.OpResumeNext, nil, use(rr.r))}},
		&code.If{Cond: use(ok), Then: &code.Block{Stmts: keep}},
	}}})
}

// begin emits the start of the evaluation of an element, after the charge of its iteration.
func (rr *resumeRun) begin(l *lowerer) {
	if rr != nil {
		l.emit(&code.If{Cond: use(rr.on), Then: &code.Block{Stmts: []code.Stmt{do(flow.OpResumeBegin, nil, use(rr.r))}}})
	}
}

// end emits the end of the evaluation of an element that matched (ok) with the value v, or failed,
// before the state is reset.
func (rr *resumeRun) end(l *lowerer, ok bool, v code.Expr) {
	if rr != nil {
		l.emit(&code.If{Cond: use(rr.on), Then: &code.Block{Stmts: []code.Stmt{do(flow.OpResumeEnd, nil, use(rr.r), code.BoolC(ok), v)}}})
	}
}

// finish emits the record of the run of a resuming walk that matched.
func (rr *resumeRun) finish(l *lowerer) {
	if rr != nil {
		l.emit(&code.If{Cond: use(rr.on), Then: &code.Block{Stmts: []code.Stmt{do(flow.OpResumeFinish, nil, use(rr.r))}}})
	}
}

// runSite is the lowering of a repetition that is a run site (core.Repeat.Run), whose walks keep
// records once the site is hot (flow.runHot); nil for any other repetition, whose methods then emit
// what a plain repetition does. A walk tests hot once, when it begins: a hot walk is a walk of the
// site (flow.runBegin), and a walk of a site that is not hot is an ordinary repetition that tells
// the site where it walked (flow.runWalked). The engine's backends walk the same way.
type runSite struct {
	n          *core.Repeat
	hot, start string
	rr         *resumeRun
}

// runBegin begins the lowering of the repetition n, whose walk begins at the position, held in
// start if not empty (the variable of a walk that builds a value). It returns nil if n is no run
// site. A walk that resumes its run (rr) is no walk of the site: it is not hot and tells the site
// nothing.
func (l *lowerer) runBegin(n *core.Repeat, build bool, start string, rr *resumeRun) *runSite {
	if n.Run == 0 || n.Project != "" {
		return nil
	}
	r := &runSite{n: n, hot: l.decl("x", prim.TypeBool), start: start, rr: rr}
	if start == "" {
		r.start = l.decl("x", prim.TypeInt)
		l.set(r.start, pos())
	}
	l.set(r.hot, rr.off(call(flow.OpRunHot, prim.Site(n.Run))))
	walk := prim.RunWalk{Site: n.Run, Build: build, KeyEnv: !n.RunEnvFree}
	l.emit(&code.If{Cond: use(r.hot), Then: &code.Block{Stmts: []code.Stmt{do(flow.OpRunBegin, walk)}}})
	return r
}

// visit emits the beginning of an iteration of a hot walk, after the charge of the iteration: from
// the minimum on, the walk takes the rest from the record of the position, if there is one, and
// leaves the loop lp; otherwise the iteration is a visit of the walk.
func (r *runSite) visit(l *lowerer, count string, lp *code.Loop) {
	if r == nil {
		return
	}
	hit := []code.Stmt{&code.If{Cond: call(flow.OpSkipHit, nil), Then: &code.Block{Stmts: []code.Stmt{l.jump(lp.Label)}}}}
	if r.n.Min > 0 {
		hit = []code.Stmt{&code.If{Cond: code.Bin(">=", use(count), num(r.n.Min)), Then: &code.Block{Stmts: hit}}}
	}
	visit := append(hit, l.charDemand()...)
	l.emit(&code.If{Cond: use(r.hot), Then: &code.Block{Stmts: append(visit, do(flow.OpSkipVisit, nil))}})
}

// push returns the statement that adds the value v of an iteration: plain, the statement keep.
func (r *runSite) push(keep code.Stmt, v code.Expr) code.Stmt {
	if r == nil {
		return keep
	}
	return &code.If{Cond: use(r.hot), Then: &code.Block{Stmts: []code.Stmt{do(flow.OpSkipValue, nil, v)}}, Else: &code.Block{Stmts: []code.Stmt{keep}}}
}

// drop returns the statements that end a walk that fails: plain, the statement plain (none if nil).
func (r *runSite) drop(plain code.Stmt) []code.Stmt {
	var els []code.Stmt
	if plain != nil {
		els = []code.Stmt{plain}
	}
	if r == nil {
		return els
	}
	b := &code.If{Cond: use(r.hot), Then: &code.Block{Stmts: []code.Stmt{do(flow.OpSkipEnd, nil)}}}
	if els != nil {
		b.Else = &code.Block{Stmts: els}
	}
	return []code.Stmt{b}
}

// end emits the end of a walk that matched. list, if not nil, emits the list of the values, from
// flow.skipKids in a hot walk (hot) and from the stack in a plain one. A hot walk that builds no
// value ends with flow.skipEnd; a plain walk tells the site where it walked.
func (r *runSite) end(l *lowerer, list func(hot bool)) {
	if r == nil {
		if list != nil {
			list(false)
		}
		return
	}
	b := &code.If{Cond: use(r.hot), Then: &code.Block{}, Else: &code.Block{}}
	l.emit(b)
	l.stack = append(l.stack, &b.Then.Stmts)
	if list != nil {
		list(true)
	} else {
		l.emit(do(flow.OpSkipEnd, nil))
	}
	l.stack[len(l.stack)-1] = &b.Else.Stmts
	for _, st := range r.rr.unless(do(flow.OpRunWalked, prim.Site(r.n.Run), use(r.start))) {
		l.emit(st)
	}
	if list != nil {
		list(false)
	}
	l.stack = l.stack[:len(l.stack)-1]
}

// scanSiteRepeat lowers the scan site n, a repetition of one character without a maximum or a scope of
// its own, in a local or a framed function. A walk that matches ScanHotSpan characters takes the
// rest from the record of its start or goes on (ScanReach), and records itself when it ends
// (ScanEnd; ScanKids for a walk that builds a value, whose records are those of the next site),
// whether or not it reached the minimum. A walk that resumes its run (resumeRun) is no walk of the site.
func (l *lowerer) scanSiteRepeat(n *core.Repeat, s *scope, build bool, fail string) code.Expr {
	if n.Max >= 0 || n.Scope != nil || n.Project != "" {
		panic("flow: a scan site has no maximum, no scope of its own and no projection")
	}
	site := n.ScanSite
	start, count := l.decl("x", prim.TypeInt), l.decl("x", prim.TypeInt)
	var base string
	if build {
		site++
		base = l.decl("x", prim.TypeInt)
		l.emit(&code.Set{Dst: []code.Place{{Name: start}, {Name: base}, {Name: count}}, Values: []code.Expr{pos(), call(flow.OpKidsLen, nil), num(0)}})
	} else {
		l.emit(&code.Set{Dst: []code.Place{{Name: start}, {Name: count}}, Values: []code.Expr{pos(), num(0)}})
	}
	l.countOf(n, count)
	threshold := l.scanThreshold(n, site)
	rr := l.resumeBegin(n)
	lp := l.newLoop(-1, func(lp *code.Loop) { rr.next(l, count, "", build, lp) })
	m := l.mark(s, n.Body, true)
	rr.begin(l)
	f := l.label()
	bf := l.open(f)
	v, cut := l.cutNode(n.Body, s, build, f)
	if build {
		sv := l.decl("v", prim.TypeValue)
		l.set(sv, call(flow.OpScopeValue, shape(n.Body.Attrs().Shape.Element(), false), v, m.at()))
		rr.end(l, true, use(sv))
		l.emit(do(flow.OpPushKid, nil, use(sv)))
	} else {
		rr.end(l, true, null())
	}
	l.emit(inc(count))
	l.scanReach(site, start, count, rr)
	if threshold != "" {
		l.commit(n, use(count), use(threshold))
	}
	if l.used[f] {
		l.cont(lp.Label)
		l.close(bf)
		rr.end(l, false, null())
		l.reset(m)
		if build {
			l.cutFail(cut, fail, do(flow.OpDropKids, nil, use(base)))
		} else {
			l.cutFail(cut, fail)
		}
		l.exitLoop(lp)
	} else {
		l.close(bf)
	}
	l.endLoop()
	if !build {
		l.emit(l.scanEnd(site, start, count, rr))
	}
	if n.Min > 0 {
		var drop []code.Stmt
		if build {
			drop = append(drop, do(flow.OpDropKids, nil, use(base)))
			if n.Min > 1 {
				// The walk ends without its elements, which nothing can read. With a minimum of 1 it
				// matched nothing and did not reach the hot span.
				drop = append(drop, l.scanEnd(site, start, count, rr))
			}
		}
		l.failIf(nil, code.Bin("<", use(count), num(n.Min)), fail, drop...)
	}
	rr.finish(l)
	if !build {
		return null()
	}
	list := l.decl("v", prim.TypeValue)
	scanned := code.Assign(list, l.branch(true, n.Attrs().Own, use(start), call(flow.OpScanKids, prim.Site(site), use(start), use(base), use(count))))
	if rr == nil {
		l.emit(scanned)
	} else {
		// A resuming walk gathers its elements on the stack, as any repetition does.
		l.emit(&code.If{Cond: use(rr.on), Then: &code.Block{Stmts: []code.Stmt{code.Assign(list, l.branch(true, n.Attrs().Own, use(start), call(flow.OpKids, nil, use(base))))}},
			Else: &code.Block{Stmts: []code.Stmt{scanned}}})
	}
	return use(list)
}

// scanReach emits the test of a walk of the scan site that began at start after its count was
// raised: at ScanHotSpan characters, the walk takes the count from ScanReach.
func (l *lowerer) scanReach(site int, start, count string, rr *resumeRun) {
	reach := append(l.charDemand(), &code.Set{Dst: []code.Place{{Name: count}}, Values: []code.Expr{call(flow.OpScanReach, prim.Site(site), use(start), use(count))}})
	l.emit(&code.If{Cond: rr.off(code.Bin("==", use(count), num(flow.ScanHotSpan))), Then: &code.Block{Stmts: reach}})
}

// scanEnd returns the end of a walk of the scan site that began at start and leaves no elements, as it
// builds no value or fell short of its minimum: a walk that reached ScanHotSpan characters records
// itself or notes that it walked (ScanEnd).
func (l *lowerer) scanEnd(site int, start, count string, rr *resumeRun) code.Stmt {
	return &code.If{Cond: rr.off(code.Bin("<", num(flow.ScanHotSpan-1), use(count))), Then: &code.Block{Stmts: []code.Stmt{
		do(flow.OpScanEnd, prim.Site(site), use(start), use(count)),
	}}}
}

// skipRepeat lowers the skip-run site n, a value-free repetition without a maximum or a scope of
// its own, whose iterations are the visits of a walk (SkipBegin): from the minimum on, an iteration
// first takes the rest of the walk from the record of the position, if there is one.
func (l *lowerer) skipRepeat(n *core.Repeat, s *scope, fail string) code.Expr {
	if n.Max >= 0 || n.Scope != nil {
		panic("flow: a skip-run site has no maximum and no scope of its own")
	}
	l.emit(do(flow.OpSkipBegin, prim.Site(n.Site)))
	count := l.decl("x", prim.TypeInt)
	l.set(count, num(0))
	l.countOf(n, count)
	lp := l.newLoop(-1, func(lp *code.Loop) {
		hit := []code.Stmt{&code.If{Cond: call(flow.OpSkipHit, nil), Then: &code.Block{Stmts: []code.Stmt{l.jump(lp.Label)}}}}
		if n.Min > 0 {
			hit = []code.Stmt{&code.If{Cond: code.Bin(">=", use(count), num(n.Min)), Then: &code.Block{Stmts: hit}}}
		}
		for _, st := range hit {
			l.emit(st)
		}
		l.demandChar()
		l.emit(do(flow.OpSkipVisit, nil))
	})
	m := l.mark(s, n.Body, false)
	f := l.label()
	bf := l.open(f)
	_, cut := l.cutNode(n.Body, s, false, f)
	l.emit(inc(count))
	l.emit(&code.If{Cond: code.Bin("==", pos(), m.at()), Then: &code.Block{Stmts: []code.Stmt{l.jump(lp.Label)}}})
	l.commit(n)
	if l.used[f] {
		l.cont(lp.Label)
		l.close(bf)
		l.reset(m)
		l.cutFail(cut, fail, do(flow.OpSkipEnd, nil))
		l.exitLoop(lp)
	} else {
		l.close(bf)
	}
	l.endLoop()
	l.emit(do(flow.OpSkipEnd, nil))
	if n.Min > 0 {
		l.failIf(nil, code.Bin("<", use(count), num(n.Min)), fail)
	}
	return null()
}

// newLoop begins a loop of at most max iterations (unbounded if max < 0). Each iteration runs visit,
// if not nil, and then charges one step before its element, whatever the element is: the iteration
// of the cost. The visit of a walk may take the rest of it from a record and leave the loop, which
// evaluates no element and charges no step, and the visit of a resuming walk may keep an element that
// its run reuses and continue, which polls in place of the step (flow.resumeNext).
func (l *lowerer) newLoop(max int, visit func(*code.Loop)) *code.Loop {
	lp := &code.Loop{Label: l.loopLabel()}
	if max >= 0 {
		c := l.decl("x", prim.TypeInt)
		lp.Init = code.Assign(c, num(0))
		lp.Cond = code.Lt(use(c), num(max))
		lp.Post = inc(c)
	}
	l.loop(lp)
	if visit != nil {
		visit(lp)
	}
	l.step()
	return lp
}

// exitLoop leaves the loop lp from its body.
func (l *lowerer) exitLoop(lp *code.Loop) {
	l.emit(l.jump(lp.Label))
	l.dead = true
}

// clearScope sets the capture slots of the element n in its own scope es to nil.
func (l *lowerer) clearScope(es *scope, n core.Node) {
	for _, slot := range n.Attrs().Eff.Slots {
		l.set(l.capVar(es, slot), null())
	}
}

// scopeVals returns the variables of the slots of es, in slot order.
func (l *lowerer) scopeVals(es *scope) []string {
	vals := make([]string, len(es.slots))
	for i := range es.slots {
		vals[i] = l.capVar(es, i)
	}
	return vals
}

// scan lowers a value-free repetition of one character.
func (l *lowerer) scan(n *core.Scan, fail string) code.Expr {
	var ch string
	if n.Class != nil {
		ch = l.shared("ch", prim.TypeRune)
	}
	size, ok := l.shared("size", prim.TypeInt), l.ok()
	var start, count string
	if n.Site != 0 {
		start = l.decl("x", prim.TypeInt)
		l.set(start, pos())
	}
	commits := l.commitSite(n)
	if n.Max >= 0 || n.Min > 0 || n.Site != 0 || commits {
		count = l.decl("x", prim.TypeInt)
		l.set(count, num(0))
	}
	// A scan that is a commit site compares its own count with its minimum and, at a scan site, with
	// the threshold of its walk, and commits at the end of each chunk of ScanCommitSpan characters and
	// at its end: next is the count at which the chunk ends.
	var least []code.Expr
	if n.Min > 0 && commits {
		least = append(least, use(count), num(n.Min))
	}
	if n.Site != 0 {
		if t := l.scanThreshold(n, n.Site); t != "" {
			least = append(least, use(count), use(t))
		}
	}
	var next string
	if commits {
		next = l.decl("x", prim.TypeInt)
		l.set(next, num(flow.ScanCommitSpan))
	}
	lp := &code.Loop{Label: l.loopLabel()}
	if n.Max >= 0 {
		lp.Cond = code.Bin("<", use(count), num(n.Max))
	}
	l.loop(lp)
	l.step()
	l.demandChar()
	l.emit(peek(ch, size, ok))
	var stop code.Expr = code.Not(use(ok))
	exp := prim.ExpID(0)
	if n.Class != nil {
		stop = code.Bin("||", stop, code.Not(call(flow.OpInClass, l.tab.class(n.Class), use(ch))))
		exp = prim.ExpID(n.Class.Exp)
	}
	l.emit(&code.If{Cond: stop, Then: &code.Block{Stmts: []code.Stmt{do(flow.OpExpect, prim.Expectation{Exp: exp}, pos()), l.jump(lp.Label)}}})
	l.emit(do(flow.OpAdvance, nil, use(size)))
	if count != "" {
		l.emit(inc(count))
	}
	if n.Site != 0 {
		l.scanReach(n.Site, start, count, nil)
	}
	if commits {
		l.chunkCommit(n, count, next, least)
	}
	l.endLoop()
	if n.Site != 0 {
		l.emit(l.scanEnd(n.Site, start, count, nil))
	}
	l.commit(n, least...)
	if n.Min > 0 {
		l.failIf(nil, code.Bin("<", use(count), num(n.Min)), fail)
	}
	return null()
}

// projectRepeat lowers a repetition that gathers the values of the capture Project of its
// elements.
func (l *lowerer) projectRepeat(n *core.Repeat, fail string) code.Expr {
	es := newScope(n.Scope)
	start, base, count := l.decl("x", prim.TypeInt), l.decl("x", prim.TypeInt), l.decl("x", prim.TypeInt)
	l.emit(&code.Set{Dst: []code.Place{{Name: start}, {Name: base}, {Name: count}}, Values: []code.Expr{pos(), call(flow.OpKidsLen, nil), num(0)}})
	l.countOf(n, count)
	rr := l.resumeBegin(n)
	lp := l.newLoop(n.Max, func(lp *code.Loop) { rr.next(l, count, "", true, lp) })
	m := l.mark(es, n.Body, false)
	l.clearScope(es, n.Body)
	rr.begin(l)
	f := l.label()
	bf := l.open(f)
	_, cut := l.cutNode(n.Body, es, false, f)
	field := -1
	for i, sl := range es.slots {
		if sl.Name == n.Project {
			field = i
		}
	}
	fv := l.capVar(es, field)
	rr.end(l, true, use(fv))
	l.emit(inc(count))
	l.emit(do(flow.OpPushKid, nil, use(fv)))
	l.emit(&code.If{Cond: code.Bin("==", pos(), use(m.pos)), Then: &code.Block{Stmts: []code.Stmt{l.jump(lp.Label)}}})
	l.commit(n)
	if l.used[f] {
		l.cont(lp.Label)
		l.close(bf)
		rr.end(l, false, null())
		l.reset(m)
		l.cutFail(cut, fail, do(flow.OpDropKids, nil, use(base)))
		l.exitLoop(lp)
	} else {
		l.close(bf)
	}
	l.endLoop()
	if n.Min > 0 {
		l.failIf(nil, code.Bin("<", use(count), num(n.Min)), fail, do(flow.OpDropKids, nil, use(base)))
	}
	rr.finish(l)
	v := l.decl("v", prim.TypeValue)
	l.set(v, l.branch(true, false, use(start), call(flow.OpKids, nil, use(base))))
	return use(v)
}

// actionCaps returns the captures of the scope s for an action expression of a predicate or a binding, with their
// arguments (capArgs), making the variables of the slots it refers to. In a framed function, and
// where the scope has no slots, the action expression reads the current frame and has no arguments.
func (l *lowerer) actionCaps(t core.ActionExpr, s *scope) (prim.Capture, []code.Expr) {
	c := prim.Capture{Names: core.SlotNames(s.slots), Frame: true}
	if l.frame {
		return c, nil
	}
	core.WalkActionExpr(t, func(t core.ActionExpr) {
		if r, ok := t.(*core.SlotRef); ok {
			if l.textSlot(s, r.Slot) {
				l.spanVars(s, r.Slot)
			} else {
				l.capVar(s, r.Slot)
			}
		}
	})
	if len(s.vars) == 0 {
		return c, nil
	}
	c.Frame = false
	return c, capArgs(t, s)
}

// capArgs returns the arguments of the captures of the scope s for the action expression t, one per slot: the
// variable of each slot that t reads, and the null value for the others.
func capArgs(t core.ActionExpr, s *scope) []code.Expr {
	read := map[int]bool{}
	core.WalkActionExpr(t, func(t core.ActionExpr) {
		if r, ok := t.(*core.SlotRef); ok {
			read[r.Slot] = true
		}
	})
	out := make([]code.Expr, len(s.vars))
	for k, v := range s.vars {
		if sp := s.spans[k]; read[k] && sp[0] != "" {
			// The text of the range of a text slot (textSlot), which an action reads only as text.
			out[k] = call(flow.OpTextOf, nil, use(sp[0]), use(sp[1]))
		} else if read[k] && v != "" {
			out[k] = use(v)
		} else {
			out[k] = null()
		}
	}
	return out
}

// label_ lowers @error and @diagnostic: the expectations recorded inside are isolated, so that
// the label changes only those of a failed body.
func (l *lowerer) label_(n *core.Label, s *scope, build bool, fail string) code.Expr {
	var scope string
	if n.MissingScope && l.opts.Inserts {
		// The label is the message of the insertions inside it, unless an outer label is.
		scope = l.decl("x", prim.TypeInt)
		l.set(scope, call(flow.OpMissingScope, prim.ExpID(n.Exp)))
	}
	mk, far, exps := l.decl("x", prim.TypeExpMark), l.decl("x", prim.TypeInt), l.decl("x", prim.TypeExpIDs)
	l.set(mk, call(flow.OpIsolate, nil))
	f, done := l.label(), l.label()
	bd := l.open(done)
	bf := l.open(f)
	v := l.node(n.Body, s, build, f)
	unisolate := &code.Set{Dst: []code.Place{{Name: far}, {Name: exps}}, Values: []code.Expr{call(flow.OpUnisolate, nil, use(mk))}}
	l.emit(unisolate)
	l.emit(do(flow.OpMergeExpected, nil, use(far), use(exps)))
	if scope != "" {
		l.emit(do(flow.OpMissingScopeEnd, nil, use(scope)))
	}
	if l.used[f] {
		l.exit(done)
		l.close(bf)
		l.emit(&code.Set{Dst: []code.Place{{Name: far}, {Name: exps}}, Values: []code.Expr{call(flow.OpUnisolate, nil, use(mk))}})
		if scope != "" {
			l.emit(do(flow.OpMissingScopeEnd, nil, use(scope)))
		}
		if n.Diagnostic {
			l.emit(do(flow.OpMergeRenamed, prim.ExpID(n.Exp), use(far), use(exps)))
		} else {
			l.emit(do(flow.OpExpect, prim.Expectation{Exp: prim.ExpID(n.Exp), Message: true}, use(far)))
		}
		l.exit(fail)
		l.close(bd)
	} else {
		l.close(bf)
		l.close(bd)
	}
	return v
}

// finish makes the rule's value from the body's value body and the captures s, leaving it in
// the Result variable.
func (l *lowerer) finish(r *core.Rule, s *scope, body code.Expr) {
	f := l.at
	var owned code.Expr
	if r.Finish.NodeType != "" && r.Finish.Kind == core.FinishScope {
		bv := l.shared("bv", prim.TypeValue)
		l.set(bv, call(flow.OpFreshNode, nil, body))
		owned = use(bv)
	}
	switch r.Finish.Kind {
	case core.FinishNone:
		l.set(f.Result, null())
	case core.FinishAction:
		l.slotVars(s)
		c := prim.Capture{Names: core.SlotNames(s.slots)}
		args := append([]code.Expr{use(f.Ctx)}, capArgs(r.Finish.Action, s)...)
		l.set(f.Ctx, call(flow.OpUseCtx, nil, use(f.Start)))
		l.emit(do(flow.OpSetWhere, prim.Chars(r.Where)))
		site := l.endSite
		if site < 0 {
			site = l.sites.OfRule(r.ID)
		}
		l.set(f.Result, call(flow.OpEval, prim.Action{Action: site, Capture: c}, args...))
		switch r.Finish.Action.(type) {
		case *core.New, *core.Convert:
			// The result takes the rule's range as it is made; what the action records besides it is
			// forgotten.
			if l.tab.records(site) {
				l.emit(do(flow.OpDropCreated, nil, use(f.Ctx)))
			}
		default:
			l.set(f.Result, call(flow.OpCtxFinish, nil, use(f.Ctx), use(f.Result)))
		}
	case core.FinishSplice:
		l.set(f.Result, body)
	case core.FinishScope:
		l.set(f.Result, call(flow.OpScopeValue, shape(r.Finish.Shape, true), body, use(f.Start)))
		if len(s.slots) > 0 {
			l.set(f.Result, attach(use(f.Result), use(f.Start), &prim.Names{List: core.SlotNames(s.slots)}, l.scopeVals(s), true))
		}
		l.emit(do(flow.OpUnfresh, nil, use(f.Result)))
	}
	if r.Finish.NodeType != "" {
		args := []code.Expr{use(f.Result)}
		if owned != nil {
			args = append(args, owned)
		}
		l.set(f.Result, call(flow.OpConvertResult, prim.Conversion{Rule: r.ID, Owned: owned != nil}, args...))
	}
}

// callRule lowers the call c of a rule (ruleCall), keeping its value if build.
func (l *lowerer) callRule(c code.Expr, build bool, fail string) code.Expr {
	ok := l.ok()
	if !build {
		l.failIf(&code.Set{Dst: []code.Place{{}, {Name: ok}}, Values: []code.Expr{c}}, code.Not(use(ok)), fail)
		return null()
	}
	v := l.decl("v", prim.TypeValue)
	l.failIf(&code.Set{Dst: []code.Place{{Name: v}, {Name: ok}}, Values: []code.Expr{c}}, code.Not(use(ok)), fail)
	return use(v)
}

// textCapture lowers the text capture n, which sets a text slot of s that the function holds as a
// range (textSlot): it calls the value-free twin of the rule, which matches the same input with the
// same calls, units and expectations, and sets the range of the slot to the match. A text capture
// wants no value (core.Verify).
func (l *lowerer) textCapture(n *core.Capture, s *scope, fail string) {
	start := l.decl("x", prim.TypeInt)
	l.set(start, pos())
	l.guarded = nil // a guard is the first node of its alternative's, never a call's
	body := n.Body.(*core.Call)
	l.callRule(l.committedCall(body, prim.RuleCall{Rule: body.Rule}), false, fail)
	sp := l.spanVars(s, n.Slot)
	l.set(sp[0], use(start))
	l.set(sp[1], pos())
}

// captured lowers the body of the capture n, which matches from start, and returns the value that the
// capture holds: the value of its body, or for a text capture the value of the rule it reads
// (core.Capture.Of), which it builds from the match of the twin that it calls as the rule's end
// builds it from the string node of the match: in the Node runtime with flow.textValue, and in the
// typed runtime as the match converted in place to the rule's node type.
func (l *lowerer) captured(n *core.Capture, s *scope, start code.Expr, fail string) code.Expr {
	if !n.Text {
		return l.shapeOne(n.Body, l.node(n.Body, s, true, fail), start, true, false)
	}
	l.node(n.Body, s, false, fail)
	v := l.decl("v", prim.TypeValue)
	if l.opts.Node {
		l.set(v, call(flow.OpTextValue, prim.RuleOf(n.Of), start))
		return l.shapeOne(n.Body, use(v), start, true, false)
	}
	l.set(v, call(flow.OpNewMatch, prim.Own(false), start, call(flow.OpText, nil, start)))
	if l.m.Rules[n.Of].Finish.NodeType != "" {
		l.set(v, call(flow.OpConvertResult, prim.Conversion{Rule: n.Of, Owned: true}, use(v), use(v)))
	}
	return l.shapeOne(n.Body, use(v), start, true, false)
}

// frameCapture lowers a capture in a framed function: it sets the slot of the current frame.
func (l *lowerer) frameCapture(n *core.Capture, s *scope, build bool, fail string) code.Expr {
	var v code.Expr
	if n.Project != "" {
		v = l.frameRepeat(n.Body.(*core.Repeat), s, true, fail)
	} else {
		start := l.decl("x", prim.TypeInt)
		l.set(start, pos())
		var c *carry
		if carries(n) {
			c = l.carryBegin(n, s)
		}
		v = l.captured(n, s, use(start), fail)
		if c != nil {
			v = l.carryEnd(c, v, use(start))
		}
	}
	l.emit(do(flow.OpSetCapture, prim.Slot(n.Slot), v))
	l.setCarried(s, n.Slot, v)
	if !build {
		return null()
	}
	return v
}

// frameRepeat lowers a repetition in a framed function. An element with captures of its own runs
// under a new frame, which a projected repetition (Project) makes once and clears for each
// element.
func (l *lowerer) frameRepeat(n *core.Repeat, s *scope, build bool, fail string) code.Expr {
	field := n.Project
	own := n.Scope != nil
	es := s
	var start, base, frame, prev string
	var names *prim.Names
	if build {
		start, base = l.decl("x", prim.TypeInt), l.decl("x", prim.TypeInt)
		l.emit(&code.Set{Dst: []code.Place{{Name: start}, {Name: base}}, Values: []code.Expr{pos(), call(flow.OpKidsLen, nil)}})
	}
	if own {
		es = newScope(n.Scope)
		frame, prev = l.decl("x", prim.TypeFrame), l.decl("x", prim.TypeFrame)
		names = &prim.Names{List: core.SlotNames(es.slots), Declared: true, Fresh: n.FreshFrame}
		if field != "" {
			l.set(frame, call(flow.OpNewFrame, names))
		}
	}
	stream := n == l.streaming
	checkpoints := stream && l.opts.Checkpoints
	var rr *resumeRun
	if !checkpoints || ResumeMutation == ResumeRunFromStart {
		rr = l.resumeBegin(n)
	}
	var run *runSite
	if !stream {
		run = l.runBegin(n, build && field == "", start, rr)
	}
	count := l.decl("x", prim.TypeInt)
	l.set(count, num(0))
	l.countOf(n, count)
	max := n.Max
	var records, ended string
	// Only the Node table delivers the elements of a stream; the stream body of the typed table records
	// and replays the checkpoints alone.
	delivers := stream && l.opts.Node
	if delivers {
		l.emit(&code.If{Cond: call(flow.OpStreamOn, nil), Then: &code.Block{Stmts: []code.Stmt{do(flow.OpStreamStart, nil)}}})
	}
	if checkpoints {
		// The top call of the start rule records the checkpoint of each commit point in a strict pass,
		// and the recovery pass resumes after the elements before the last one: from the count of
		// them, unless the repetition ended there (spec/runtime/streaming.md#recovery-in-a-stream).
		records, ended = l.decl("x", prim.TypeBool), l.decl("x", prim.TypeBool)
		l.set(records, call(flow.OpCheckpointOn, nil))
		l.set(ended, code.BoolC(false))
		l.emit(&code.If{Cond: call(flow.OpResumeTop, nil), Then: &code.Block{Stmts: []code.Stmt{
			&code.Set{Dst: []code.Place{{Name: count}, {Name: ended}}, Values: []code.Expr{call(flow.OpResumeStream, nil, num(n.Max))}},
		}}})
		max = -1
		// The run of a Document parse begins where the repetition continues, at the commit point of a
		// recovery pass that resumes, so its record holds the elements of its own pass alone. Its
		// count begins there too, so the loop checks the count of the repetition.
		if rr == nil {
			rr = l.resumeBegin(n)
		}
	}
	lp := l.newLoop(max, func(lp *code.Loop) {
		if checkpoints {
			cond := use(ended)
			if n.Max >= 0 {
				cond = code.Bin("||", cond, code.Bin(">=", use(count), num(n.Max)))
			}
			l.emit(&code.If{Cond: cond, Then: &code.Block{Stmts: []code.Stmt{l.jump(lp.Label)}}})
		}
		rr.next(l, count, records, build, lp)
		run.visit(l, count, lp)
	})
	if field != "" {
		l.emit(do(flow.OpClearVals, nil, use(frame)))
	}
	m := l.mark(s, n.Body, true)
	frameReg := call(flow.OpFrame, nil)
	if own {
		l.set(prev, frameReg)
		if field == "" {
			l.set(frame, call(flow.OpNewFrame, names))
		}
		l.setFrame(use(frame))
	}
	rr.begin(l)
	f := l.label()
	bf := l.open(f)
	v, cut := l.cutNode(n.Body, es, build && field == "", f)
	if build && field == "" {
		sv := l.decl("v", prim.TypeValue)
		l.set(sv, call(flow.OpScopeValue, shape(n.Body.Attrs().Shape.Element(), false), v, m.at()))
		v = use(sv)
	}
	if own {
		l.setFrame(use(prev))
		if build {
			if field != "" {
				v = call(flow.OpFrameVal, prim.Slot(slotOf(es.slots, field)), use(frame))
			} else {
				attached := l.decl("v", prim.TypeValue)
				l.set(attached, call(flow.OpAttachFrame, prim.Attach{Names: names, Frame: true}, v, m.at(), use(frame)))
				v = use(attached)
			}
		}
		l.emit(do(flow.OpDeclareNames, names))
		if field == "" && !l.opts.Node {
			// The Node runtime does not recycle capture frames or keep a trail of them.
			l.emit(do(flow.OpDropTrail, nil, use(m.state)))
			l.emit(do(flow.OpFreeFrame, nil, use(frame)))
		}
	}
	rr.end(l, true, v)
	l.emit(inc(count))
	if records != "" {
		var x code.Expr = null()
		if build {
			x = v
		}
		l.emit(&code.If{Cond: use(records), Then: &code.Block{Stmts: []code.Stmt{
			do(flow.OpCheckpoint, nil, use(count), code.Bin("==", pos(), m.at()), x, code.BoolC(build)),
		}}})
	}
	if delivers {
		// The element is delivered and committed, not retained.
		var x code.Expr = null()
		if build {
			x = v
		}
		l.emit(&code.If{Cond: call(flow.OpStreamOn, nil), Then: &code.Block{Stmts: []code.Stmt{
			do(flow.OpEmitStream, nil, x),
			&code.If{Cond: code.Bin("==", pos(), m.at()), Then: &code.Block{Stmts: []code.Stmt{l.jump(lp.Label)}}},
			&code.Continue{Label: lp.Label},
		}}})
	}
	if build {
		l.emit(run.push(do(flow.OpPushKid, nil, v), v))
	}
	l.emit(&code.If{Cond: code.Bin("==", pos(), m.at()), Then: &code.Block{Stmts: []code.Stmt{l.jump(lp.Label)}}})
	l.commit(n)
	if l.used[f] {
		l.cont(lp.Label)
		l.close(bf)
		if own {
			l.setFrame(use(prev))
		}
		rr.end(l, false, null())
		l.reset(m)
		if build {
			l.cutFail(cut, fail, run.drop(do(flow.OpDropKids, nil, use(base)))...)
		} else {
			l.cutFail(cut, fail, run.drop(nil)...)
		}
		l.exitLoop(lp)
	} else {
		l.close(bf)
	}
	l.endLoop()
	if n.Min > 0 {
		cond := code.Bin("<", use(count), num(n.Min))
		if build {
			l.failIf(nil, cond, fail, run.drop(do(flow.OpDropKids, nil, use(base)))...)
		} else {
			l.failIf(nil, cond, fail, run.drop(nil)...)
		}
	}
	rr.finish(l)
	if !build {
		run.end(l, nil)
		return null()
	}
	list := l.decl("v", prim.TypeValue)
	run.end(l, func(hot bool) {
		var kids code.Expr = call(flow.OpKids, nil, use(base))
		if hot {
			kids = call(flow.OpSkipKids, nil)
		}
		l.set(list, l.branch(true, n.Attrs().Own, use(start), kids))
	})
	return use(list)
}

// slotOf returns the index of the slot name among slots.
func slotOf(slots []core.Slot, name string) int {
	for i, sl := range slots {
		if sl.Name == name {
			return i
		}
	}
	panic(fmt.Sprintf("flow: no capture slot %s", name))
}

// recover lowers #recover in a framed function. The expectations recorded inside are isolated;
// when the body fails, the parser state goes back to the mark, the skip expression consumes at
// least one character, and the error is recorded and is the value. In a strict pass (flow.strict)
// a body that fails fails the recovery, with the expectations it recorded. A recovery whose body the
// facts prove always succeeds (lowerdata.Options.Sure) is lowered as that inert recovery alone, so that
// the code of a rule tests for a strict pass only where its Recovers fact counts a recovery.
func (l *lowerer) recover(n *core.Recover, s *scope, build bool, fail string) code.Expr {
	l.emit(&code.Comment{Text: "Recovery inlined under the runtime-owned frame."})
	m := l.mark(s, n, true)
	mk, far, exps := l.decl("x", prim.TypeExpMark), l.decl("x", prim.TypeInt), l.decl("x", prim.TypeExpIDs)
	l.set(mk, call(flow.OpIsolate, nil))
	f, done := l.label(), l.label()
	var v string
	if build {
		v = l.decl("v", prim.TypeValue)
	}
	bd := l.open(done)
	bf := l.open(f)
	inner := l.node(n.Body, s, build, f)
	if build {
		l.set(v, l.shapeOne(n.Body, inner, m.at(), true, n.Attrs().Own))
	}
	l.emit(&code.Set{Dst: []code.Place{{Name: far}, {Name: exps}}, Values: []code.Expr{call(flow.OpUnisolate, nil, use(mk))}})
	l.emit(do(flow.OpMergeExpected, nil, use(far), use(exps)))
	switch {
	case l.used[f] && l.opts.Sure[n]:
		// The facts prove that the body always succeeds, so the recovery never runs: a failure of
		// the body's code, which no parse reaches, fails as an inert recovery does, without a test
		// for a strict pass.
		l.exit(done)
		l.close(bf)
		l.emit(&code.Set{Dst: []code.Place{{Name: far}, {Name: exps}}, Values: []code.Expr{call(flow.OpUnisolate, nil, use(mk))}})
		l.emit(do(flow.OpMergeExpected, nil, use(far), use(exps)))
		l.exit(fail)
		l.close(bd)
	case l.used[f]:
		l.exit(done)
		l.close(bf)
		l.emit(&code.Set{Dst: []code.Place{{Name: far}, {Name: exps}}, Values: []code.Expr{call(flow.OpUnisolate, nil, use(mk))}})
		// In a strict pass the recovery is inert: it fails with the body, whose expectations it
		// merges as a failed expression without #recover does.
		l.failIf(nil, call(flow.OpStrict, nil), fail, do(flow.OpMergeExpected, nil, use(far), use(exps)))
		l.set(exps, call(flow.OpKeep, nil, use(exps)))
		l.reset(m)
		skipFail := l.label()
		bs := l.open(skipFail)
		l.node(n.Skip, s, false, skipFail)
		l.failIf(nil, code.Bin("==", pos(), m.at()), skipFail)
		err := l.decl("x", prim.TypeError)
		l.set(err, call(flow.OpMakeError, nil, use(far), use(exps)))
		l.emit(do(flow.OpAppendError, nil, use(err)))
		if build {
			wrap := n.Attrs().Shape.Scope == core.ScopeOwn
			l.set(v, l.errorValue(m.at(), use(err), n.Attrs().Own && !wrap))
			if wrap {
				l.set(v, scopeTuple(use(v), m.at(), n.Attrs().Own))
			}
		}
		l.exit(done)
		l.close(bs)
		l.reset(m)
		l.emit(do(flow.OpMergeExpected, nil, use(far), use(exps)))
		l.exit(fail)
		l.close(bd)
	default:
		l.close(bf)
		l.close(bd)
	}
	if !build {
		return null()
	}
	return use(v)
}

// missingValue returns the value of the insertion ins whose error is err, at start, built for the runtime of the
// function.
func (l *lowerer) missingValue(ins prim.Insertion, start, err code.Expr) code.Expr {
	if l.opts.Node {
		return call(flow.OpNewMissingNode, ins, start, err)
	}
	return call(flow.OpMissingValue, ins, start, err)
}

// errorValue returns the value of the recovered error err over the input from start, built for the runtime of
// the function.
func (l *lowerer) errorValue(start, err code.Expr, own bool) code.Expr {
	if l.opts.Node {
		return call(flow.OpNewErrorNode, prim.Own(own), start, err)
	}
	return call(flow.OpErrorValue, prim.Own(own), start, err)
}

// match returns the value of a match from start with the text, built for the runtime of the function.
func (l *lowerer) match(start, text code.Expr, own bool) code.Expr {
	if l.opts.Node {
		return call(flow.OpNewTerminalNode, prim.Own(own), start, text)
	}
	return call(flow.OpNewMatch, prim.Own(own), start, text)
}

// branch returns the node of the children kids from start, built for the runtime of the function.
func (l *lowerer) branch(list, own bool, start, kids code.Expr) code.Expr {
	if l.opts.Node {
		return call(flow.OpNewBranchNode, prim.Branch{List: list, Own: own}, start, kids)
	}
	return call(flow.OpNewNode, prim.Branch{List: list, Own: own}, start, kids)
}

// callLevel returns the minimum binding level of the call that the reference e writes, as
// core.Call.Level counts it: the index of the level of the Operators Rule that e names, the number of
// levels looser than it, or 0 if e names none.
func (l *lowerer) callLevel(e *ast.Ref) int {
	if e.Level == "" {
		return 0
	}
	for _, r := range l.m.Rules {
		if r.Name != e.Name {
			continue
		}
		if o, ok := l.m.Origin.Of(r.Body).(*ast.OperatorsRule); ok {
			for i, lv := range o.Levels {
				if lv.Name == e.Level {
					return i
				}
			}
		}
	}
	panic(fmt.Sprintf("flow: rule %s has no Operators Rule level %s", e.Name, e.Level))
}

// observedSkip returns the rule call that the alternative a, which a guard skips, begins with, as the
// grammar that the module was built from writes it (core.Module.Origin): the first item of a sequence,
// through captures, atomic groups and discards, if it is a rule reference, with the minimum binding
// level of the call (callLevel). It reports false if the alternative begins with no reference, or the
// module has no origin.
func (l *lowerer) observedSkip(a core.Node) (prim.ObservedSkip, bool) {
	expr := l.m.Origin.Of(a)
	for {
		switch e := expr.(type) {
		case *ast.Seq:
			if len(e.Items) == 0 {
				return prim.ObservedSkip{}, false
			}
			expr = e.Items[0]
		case *ast.Capture:
			expr = e.Expr
		case *ast.Atomic:
			expr = e.Expr
		case *ast.Discard:
			expr = e.Expr
		case *ast.Ref:
			return prim.ObservedSkip{Rule: e.Name, Level: l.callLevel(e)}, true
		default:
			return prim.ObservedSkip{}, false
		}
	}
}

// outlines reports whether the node n runs as a function of its own.
func (l *lowerer) outlines(n core.Node) bool {
	return l.opts.Outlined[n] && n != l.top && !l.opts.Observe && l.streaming == nil &&
		(l.frame && len(l.carried) == 0 || noCaptures(n)) && !l.holdsAnchor(n)
}

// HasMissing reports whether the node n has a #missing site. In a lowering that inserts, such a node
// is not outlined: its function holds the start of the activation that the sites insert for.
func HasMissing(n core.Node) bool {
	found := false
	core.Walk(n, func(n core.Node) {
		if _, ok := n.(*core.Missing); ok {
			found = true
		}
	})
	return found
}

// noCaptures reports whether the node n neither sets nor reads captures, so that a function of its own
// can run it for a function whose captures are variables.
func noCaptures(n core.Node) bool {
	ok := true
	core.Walk(n, func(n core.Node) {
		switch n.(type) {
		case *core.Capture, *core.Pred, *core.BindNode, *core.Recover:
			ok = false
		}
	})
	return ok
}

// outlined lowers the node n to a call of its function.
func (l *lowerer) outlined(n core.Node, s *scope, build bool, fail string) code.Expr {
	ok := l.ok()
	rc := call(flow.OpCallOutline, prim.Outline{Call: l.tab.outline(n, s.slots, build), Slots: core.SlotNames(s.slots), Build: build})
	if !build {
		l.failIf(&code.Set{Dst: []code.Place{{}, {Name: ok}}, Values: []code.Expr{rc}}, code.Not(use(ok)), fail)
		return null()
	}
	v := l.decl("v", prim.TypeValue)
	l.failIf(&code.Set{Dst: []code.Place{{Name: v}, {Name: ok}}, Values: []code.Expr{rc}}, code.Not(use(ok)), fail)
	return use(v)
}

// attach returns x, matched from start, with the captures of the scope whose slots are names
// attached: the values of the variables vals. own reports that x is the value of its rule.
func attach(x, start code.Expr, names *prim.Names, vals []string, own bool) code.Expr {
	args := []code.Expr{x, start}
	for _, v := range vals {
		args = append(args, use(v))
	}
	return call(flow.OpAttachCaptures, prim.Attach{Names: names, Own: own}, args...)
}

// openForm begins a form of the node n in the current statement list, which leaves fail
// on failure; closeForm ends it.
func (l *lowerer) openForm(kind flow.FormKind, n core.Node, build bool, fail string) *flow.Form {
	form := &flow.Form{Kind: kind, ID: int32(n.Attrs().ID), Build: build, Fail: fail, Loop: l.loops[fail], Outer: l.outer()}
	if kind == flow.FormRegion {
		l.forms.Regions = append(l.forms.Regions, form)
	}
	// The block has a label of its own, as every Flow block does; nothing exits to it, and
	// flowpass.Finishing splices it away.
	form.Block = &code.Block{Label: fmt.Sprintf("form%d", l.formN+1)}
	l.formN++
	l.emit(form.Block)
	l.stack = append(l.stack, &form.Block.Stmts)
	l.formStack = append(l.formStack, form)
	return form
}

func (l *lowerer) closeForm(form *flow.Form) {
	l.stack = l.stack[:len(l.stack)-1]
	l.formStack = l.formStack[:len(l.formStack)-1]
}

// outer returns the forms being written, outermost first.
func (l *lowerer) outer() []*flow.Form {
	if len(l.formStack) == 0 {
		return nil
	}
	return append([]*flow.Form(nil), l.formStack...)
}
