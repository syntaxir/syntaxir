// Package elaborate builds Core IR (internal/ir/core) from a compiled program.
//
// Core makes the module of the program variant whose rule bodies build values where the
// compiled rules do: a rule body builds its value unless the rule is lean (its action reads only
// captures, or it is a value-free twin); a capture, and the sequence, choice, optional and
// repetition around a built expression, build theirs; text (#atomic), drop (-), negative
// lookaheads and recovery skips build none; a positive lookahead builds only when it contains
// captures; the element of a projected repetition builds none. A call where no value is wanted
// calls the rule's value-free twin, if it has one.
//
// Capture slots follow the frame layouts of the compiled rules: the scope of a rule body, a
// repetition element with captures of its own (elementScoped) or an Operators Rule line lists
// every capture written in it, including unreachable ones, in the order they are first met
// (coreLayout).
//
// A type-checked program gives the module its checked types (check.ValueRecord): those of the rules'
// values, of the capture slots, of every action expression and of the named types and variables. The
// expectations of the module begin with the fixed ones of the runtime (core.FixedDescs), so that Any
// and the anchors, which name none, record those of the same index. A #stream repetition at the
// top of a rule body is a Stream if it is the first #stream of the body, in every rule, whether
// or not it starts a parse; elsewhere it is built as its repetition. A body the compiler accepts
// has at most one #stream; for one it rejects, the module has a Stream exactly where the compiler
// checks a #stream against left recursion, so that the facts report that error where the
// compiler does.
package elaborate

import (
	"fmt"
	"strconv"

	"syntaxir.dev/sxir/internal/cancel"
	"syntaxir.dev/sxir/internal/frontend/astinspect"
	"syntaxir.dev/sxir/internal/frontend/check"
	"syntaxir.dev/sxir/internal/frontend/desugar"
	"syntaxir.dev/sxir/internal/frontend/types"
	"syntaxir.dev/sxir/internal/ir/core"
	"syntaxir.dev/sxir/internal/runtime/nodes"
	"syntaxir.dev/sxir/pkg/grammar/ast"
)

// CoreFrom builds the Core IR of the program: its rules and then its value-free twins, each at
// the position of its ID. Shapes are those of the value model (internal/frontend/check/value_shape.go);
// Analyze has not run. If origin, the module records the expression each node is built from (the
// innermost one, for nodes built from a chain of expressions), and the action expression each
// action expression is built from, in its origin map (core.Module.Origin).
func CoreFrom(prog Program, origin bool) (*core.Module, error) {
	return CoreProjecting(prog, origin, true)
}

// The optimizations that the build of the Core IR decides, by the names of their flags. Each is
// decided per rule (Decide, RuleSite) or per scope (ScopeSite). A site is asked about only where the program's facts allow the
// optimization; one that is decided off builds the general form. Which calls evaluate value-free
// twins, in a rule body or an Operators Rule line whose value is unused or in the element of a
// projected repetition, is not among them: the specification defines it, and the units of a parse
// depend on it.
const (
	// PlainCalls makes plain (core.Policy.Plain) a rule that is never memoized outside Documents and
	// has no captures (check.Rule.PlainOK): its calls leave out the call protocol. Off, every call of
	// the rule goes through the call protocol. It also makes direct (core.Policy.Direct) a threshold
	// rule without captures (check.Rule.DirectOK), whose calls keep the threshold policy around a
	// direct evaluation of the body; off, they go through the call protocol too.
	PlainCalls = "plain-calls"
	// ThresholdStoreAll is the experiment control of the threshold policy: it makes every evaluation
	// of a threshold rule long, so that each stores its result, as with a threshold of 0 units
	// (core.Policy.StoreAll). It is off unless a build decides it.
	ThresholdStoreAll = "threshold-store-all"
	// EmptyScopes lets the frames of a scope without slots share one empty frame, which is never
	// written: a rule that its calls evaluate through the call protocol, an Operators Rule line and
	// the element of a repetition. Off, each of them opens a frame of its own (core.Rule.FreshFrame,
	// core.OpLine.FreshFrame, core.Repeat.FreshFrame), with the same results and units.
	EmptyScopes = "empty-scopes"
	// OperatorTerminals runs a span-valued operator line (spanValued) without its value: the
	// application of the operator builds the string node of its match from the range of the
	// attempt (core.OpLine.Span), so a candidate that is not applied builds none. Off, the line
	// builds the node of every match. Decided per line (ScopeSite).
	OperatorTerminals = "operator-terminals"
)

// ScopeSite is the site of an optimization decided per capture scope: the rule, and the part of the
// rule whose scope it is, "" for the rule's own scope, "lineN" for the Nth operand or operator line
// of an Operators Rule, operand lines first, and "repeatN" for the Nth
// repetition of the rule with a scope of its own, in the order the build meets them, counted from 1.
// They label the decision as the rule and the part (pipe.LabeledSite), such as "expr/line2".
type ScopeSite struct {
	Rule RuleSite
	Part string
}

// SiteLabel is the name of the rule and the part.
func (s ScopeSite) SiteLabel() string {
	if s.Part == "" {
		return s.Rule.Name
	}
	return s.Rule.Name + "/" + s.Part
}

// RuleSite is the site of an optimization decided per rule: the ID of the rule in the module, and
// its name, which labels the decision (pipe.LabeledSite).
type RuleSite struct {
	ID   int
	Name string
}

// SiteLabel is the name of the rule.
func (s RuleSite) SiteLabel() string { return s.Name }

// Decide decides one site of the optimization named param (PlainCalls, EmptyScopes): whether the
// site gets it.
// The build asks once per site, in the order of the rules. A nil Decide gives every site its
// optimization.
type Decide func(param string, site any) bool

// CoreControlled is CoreProjecting under the control of the work that builds it (nil for none): the
// build polls control for each expression it builds, and the module keeps it (core.Module.Control)
// for the passes that follow. A cancellation unwinds as cancel.Cancellation.
func CoreControlled(prog Program, origin, project bool, control *cancel.Control) (*core.Module, error) {
	return coreModule(prog, origin, project, control, nil)
}

// CoreDecided is CoreControlled with the sites of the optimizations that the build decides decided
// by decide (Decide).
func CoreDecided(prog Program, origin, project bool, control *cancel.Control, decide Decide) (*core.Module, error) {
	return coreModule(prog, origin, project, control, decide)
}

// CoreProjecting is CoreFrom; if project is false, no repetition gathers the values of a
// capture (Rule.Projections is ignored), the shape of the values the recognizer's table
// writes its actions for (the Go generator's projections).
func CoreProjecting(prog Program, origin, project bool) (*core.Module, error) {
	return coreModule(prog, origin, project, nil, nil)
}

// coreModule builds the module of prog under control (nil for none), with its origin map if origin.
// A program without a checker (see Structural) builds an untyped module.
func coreModule(prog Program, origin, project bool, control *cancel.Control, decide Decide) (*core.Module, error) {
	in := prog.CoreInput()
	all := in.Rules
	b := &coreBuilder{prog: prog, in: in, chk: prog.Checker(), m: &core.Module{Rules: make([]*core.Rule, len(all))},
		exps: map[string]core.ExpID{}, classes: map[string]*core.Class{}, decide: decide}
	if origin {
		b.origin = map[core.Node]ast.Expr{}
		b.actionExprOrigin = map[core.ActionExpr]ast.ActionExpr{}
	}
	b.noProject = !project
	b.m.Control = control
	if b.chk != nil {
		b.shapes = check.NewShapeCache(b.chk)
	}
	if b.chk != nil {
		b.rec = b.chk.ValueRecord()
	}
	for _, d := range core.FixedDescs {
		b.exp(d)
	}
	for _, r := range in.Starts {
		b.m.Starts = append(b.m.Starts, r.ID)
	}
	for i, r := range all {
		if r.ID != i {
			return nil, fmt.Errorf("internal error: rule %s has ID %d at position %d", r.Name, r.ID, i)
		}
		cr, err := b.rule(r)
		if err != nil {
			return nil, fmt.Errorf("rule %s: %w", r.Name, err)
		}
		b.m.Rules[i] = cr
	}
	for _, r := range all {
		if r.Twin != nil {
			b.m.Rules[r.ID].Twin = b.m.Rules[r.Twin.ID]
		}
	}
	if b.rec != nil {
		b.m.Typed = true
		b.m.Types = map[string]core.Type{}
		k := &check.TypeResolver{Checker: b.chk}
		for name := range in.Types {
			b.m.Types[name] = k.ResolveNamed(name, ast.Pos{})
		}
		b.m.Statics = statics(b.m.Rules, in.Types, k)
	}
	if in.Vars != nil {
		for _, d := range in.Vars.List {
			b.m.Vars = append(b.m.Vars, &core.VarDecl{Name: d.Name, Type: d.Typ, Init: d.Init})
		}
	}
	core.CallGraph(b.m)
	core.Number(b.m)
	core.MarkElementWise(b.m)
	if b.origin != nil {
		b.m.Origin.Exprs = make(map[core.NodeID]ast.Expr, len(b.origin))
		for n, e := range b.origin {
			if id := n.Attrs().ID; id != 0 { // a node that the module does not hold has none
				b.m.Origin.Exprs[id] = e
			}
		}
		b.m.Origin.ActionExprs = make(map[core.ActionExprID]ast.ActionExpr, len(b.actionExprOrigin))
		for x, t := range b.actionExprOrigin {
			if id := core.ActionExprIDOf(x); id != 0 { // one that the module does not hold has none
				b.m.Origin.ActionExprs[id] = t
			}
		}
	}
	return b.m, nil
}

type coreBuilder struct {
	prog Program
	in   *Input
	chk  *check.Checker
	m    *core.Module
	cur  *Rule
	// decide decides the sites of the optimizations of the build (Decide); nil gives every site its
	// optimization.
	decide Decide
	// noProject builds no projected repetition: proj stays empty.
	noProject bool
	// proj holds the projected repetition captures of the rule being built (ruleProjections).
	proj map[string]string
	// final is the action whose value is the result of the rule or line being built.
	final ast.ActionExpr
	// origin, if not nil, records the expression each node is built from, and actionExprOrigin the
	// action expression each action expression is built from, until they have their IDs
	// (Module.Origin).
	origin           map[core.Node]ast.Expr
	actionExprOrigin map[core.ActionExpr]ast.ActionExpr
	// rec holds the checked types of the program, nil if it has none.
	rec *check.ValueRecord
	// shapes computes the shapes of the program's expressions, nil if it has no checker.
	shapes *check.ShapeCache
	// exps and classes intern the expectations and classes of the module.
	exps    map[string]core.ExpID
	classes map[string]*core.Class
	// stream is the #stream of the rule being built that makes a Stream: its first #stream in
	// walk order, if that one is at the top of the body (check.StreamTops), else nil.
	stream ast.Expr
	// looks is the number of lookaheads built (core.Look.Site).
	looks int
	// resumes is the number of resumable repetitions built (core.Repeat.Resume).
	resumes int
	// scoped is the number of the repetitions of the current rule with a scope of its own built so
	// far, which numbers their sites (ScopeSite).
	scoped int
	// texts holds the text captures of each name of the current rule (textCapture), which the end of
	// the rule decides (textSlots); a name in textOff has a capture that cannot be one.
	texts   map[string][]*core.Capture
	textOff map[string]bool
	// missing numbers the #missing attributes (core.Missing.Site).
	missing map[*ast.Attribute]int
	// streaming reports that the repetition being built delivers stream elements (core.Stream).
	streaming bool
}

// callLevel returns the minimum binding level of a call of the rule r (core.Call.Level).
func callLevel(e *ast.Ref, r *Rule) (int, error) {
	if e.Level == "" {
		return 0, nil
	}
	o, ok := r.Def.Expr.(*ast.OperatorsRule)
	if !ok {
		return 0, fmt.Errorf("rule %s has no Operators Rule levels", e.Name)
	}
	for i, l := range o.Levels {
		if l.Name == e.Level {
			return i, nil
		}
	}
	return 0, fmt.Errorf("rule %s has no level %s", e.Name, e.Level)
}

// exp returns the ID of the expectation d, interning it.
func (b *coreBuilder) exp(d string) core.ExpID {
	id, ok := b.exps[d]
	if !ok {
		id = core.ExpID(len(b.m.Exps))
		b.exps[d] = id
		b.m.Exps = append(b.m.Exps, d)
	}
	return id
}

// class returns the class of a character class expression, interning it.
func (b *coreBuilder) class(e *ast.CharClass) *core.Class {
	d := core.CharClassString(e)
	key := fmt.Sprint(e.Negated, e.Ranges, d)
	if c, ok := b.classes[key]; ok {
		return c
	}
	c := &core.Class{Negated: e.Negated, Exp: b.exp(d)}
	for _, r := range e.Ranges {
		c.Ranges = append(c.Ranges, core.Range{Lo: r.Lo, Hi: r.Hi})
	}
	b.classes[key] = c
	b.m.Classes = append(b.m.Classes, c)
	return c
}

// coreScope is a capture scope being built: the names of its slots and the checked types of the
// captures of its body.
type coreScope struct {
	names []string
	types map[string]types.Ty
}

// scope returns a scope with the slots names for the scope body e.
func (b *coreBuilder) scope(names []string, e ast.Expr) *coreScope {
	s := &coreScope{names: names}
	if b.rec != nil {
		s.types = b.rec.Scopes[e]
	}
	return s
}

// slots returns the slots of the scope s, each with the checked type of its capture.
func (s *coreScope) slots() []core.Slot {
	if s.names == nil {
		return nil
	}
	out := make([]core.Slot, len(s.names))
	for i, n := range s.names {
		out[i] = core.Slot{Name: n}
		if t, ok := s.types[n]; ok {
			out[i].Type = t
		}
	}
	return out
}

func (s *coreScope) slot(name string) int {
	for i, n := range s.names {
		if n == name {
			return i
		}
	}
	s.names = append(s.names, name)
	return len(s.names) - 1
}

func (s *coreScope) lookup(name string) (int, bool) {
	for i, n := range s.names {
		if n == name {
			return i, true
		}
	}
	return 0, false
}

// textCapture marks the capture n built from e a text capture (core.Capture.Text) if the rule being
// built has e among its text captures and the value of n is not wanted; textSlots decides it with
// the other captures of its name.
func (b *coreBuilder) textCapture(n *core.Capture, e *ast.Capture, build bool) {
	if !b.cur.TextCaptures[e] {
		return
	}
	c, ok := n.Body.(*core.Call)
	if !ok || b.in.Rules[c.Rule].Twin == nil || build {
		b.textOff[e.Name] = true
		return
	}
	b.texts[e.Name] = append(b.texts[e.Name], n)
}

// textSlots decides the text captures of the current rule by name, whose slots of the scope slots of
// the rule they set: the captures of a name all of whose captures are text captures become text
// captures, which call the twin of the rule they call and build its value from the match, and their
// slot is a text slot (core.Slot.Text); the others call the rule.
func (b *coreBuilder) textSlots(slots []core.Slot) {
	for i := range slots {
		caps := b.texts[slots[i].Name]
		if len(caps) == 0 || b.textOff[slots[i].Name] {
			continue
		}
		slots[i].Text = true
		for _, n := range caps {
			c := n.Body.(*core.Call)
			n.Text, n.Of = true, c.Rule
			c.Rule = b.in.Rules[c.Rule].Twin.ID
			c.Attrs().Want = false
		}
	}
}

// allows reports whether the site of the optimization named param gets it (Decide).
func (b *coreBuilder) allows(param string, site any) bool {
	return b.decide == nil || b.decide(param, site)
}

// freshFrame reports whether the frames of the scope of the part of the current rule with the slots
// names are fresh: the scope has no slots and its site does not share the empty frame (EmptyScopes).
func (b *coreBuilder) freshFrame(names []string, part string) bool {
	return len(names) == 0 && !b.allows(EmptyScopes, ScopeSite{RuleSite{b.cur.ID, b.cur.Name}, part})
}

// valueFree reports whether the body of the rule r runs value-free: the rule is value-free, or its
// action leaves the body's value unused, so that the calls of the body whose values are not used
// evaluate the value-free twins (spec/runtime/parsing.md, Evaluations of Rules).
func (b *coreBuilder) valueFree(r *Rule) bool { return r.ValueUnused }

func (b *coreBuilder) rule(r *Rule) (*core.Rule, error) {
	b.cur, b.scoped, b.texts, b.textOff = r, 0, map[string][]*core.Capture{}, map[string]bool{}
	lean := b.valueFree(r)
	cr := &core.Rule{ID: r.ID, Name: r.Name, Where: r.WhereName(), Want: !lean}
	if b.rec != nil && !r.Novalue {
		if t, ok := b.rec.Rules[r.Def.Name]; ok {
			cr.Type = t
		}
	}
	plain := r.PlainOK && b.allows(PlainCalls, RuleSite{r.ID, r.Name})
	direct := r.DirectOK && b.allows(PlainCalls, RuleSite{r.ID, r.Name})
	cr.Policy = core.Policy{Memo: r.Memo, Transient: r.Transient, Plain: plain, Threshold: r.Threshold, Direct: direct,
		StoreAll: r.Threshold && b.decide != nil && b.decide(ThresholdStoreAll, RuleSite{r.ID, r.Name}), Rec: r.Rec, Leader: r.Leader, Splice: r.Splice,
		NoValue: r.Novalue, Seen: r.Seen, Vars: r.Vars}
	if o, ok := r.Def.Expr.(*ast.OperatorsRule); ok {
		b.proj = nil
		body, err := b.operatorsRule(o)
		if err != nil {
			return nil, err
		}
		if b.origin != nil {
			b.origin[body] = o
		}
		cr.Body = body
		// A call through the call protocol opens the rule's frame, which has no slots.
		cr.FreshFrame = !plain && b.freshFrame(nil, "")
		cr.Finish = core.Finish{Kind: core.FinishSplice}
		if r.Action != nil && !r.Novalue {
			// The whole-rule action runs once per call on the folded value, $value.
			env := map[string]*core.Local{check.OperatorsRuleValue: {Kind: core.LocalValue, Name: check.OperatorsRuleValue}}
			b.final = r.Action
			cr.Finish.Action, err = b.actionExpr(r.Action, b.scope(nil, o), env)
			b.final = nil
			if err != nil {
				return nil, err
			}
			cr.Finish.Kind, cr.Finish.NodeType = core.FinishAction, r.NodeType
		}
		return cr, nil
	}
	if !b.noProject {
		b.proj = r.Projections()
	}
	defer func() { b.proj = nil }()
	body := r.Body
	b.stream = firstStream(body)
	s := b.scope(coreLayout(r, b.proj, body, !lean).names, body)
	n, err := b.expr(body, s, !lean)
	if err != nil {
		return nil, err
	}
	cr.Body = n
	cr.Finish.NodeType = r.NodeType
	cr.Finish.Shape = b.shape(body)
	switch {
	case r.Novalue:
		cr.Finish.Kind = core.FinishNone
		cr.Finish.NodeType = ""
	case r.Action != nil:
		cr.Finish.Kind = core.FinishAction
		b.final = r.Action
		cr.Finish.Action, err = b.actionExpr(r.Action, s, nil)
		b.final = nil
		if err != nil {
			return nil, err
		}
	case r.Splice:
		cr.Finish.Kind = core.FinishSplice
	default:
		cr.Finish.Kind = core.FinishScope
		if b.chk != nil && b.shapes.BodyTuple(body) {
			sh := check.RuleShapeOf(b.chk, body, true)
			cr.Finish.Shape = core.Shape{Elems: sh.Elems, K: sh.K, Mode: core.SingleMode(sh.Mode), Tuple: sh.Tuple, Shared: sh.Shared}
			b.bodyTuple(n, body)
		}
	}
	cr.Scope = s.slots()
	b.textSlots(cr.Scope)
	cr.FreshFrame = !plain && b.freshFrame(s.names, "")
	return cr, nil
}

func (b *coreBuilder) operatorsRule(e *ast.OperatorsRule) (*core.OperatorsRule, error) {
	o := &core.OperatorsRule{}
	var err error
	if e.Skip != nil {
		if o.Skip, err = b.opLine(e.Skip, nil, false, true, ""); err != nil {
			return nil, err
		}
	}
	line := 0
	part := func() string { line++; return "line" + strconv.Itoa(line) }
	for _, x := range e.Operands {
		l, err := b.opLine(x.Expr, x.Action, false, false, part())
		if err != nil {
			return nil, err
		}
		o.Operands = append(o.Operands, l)
	}
	id := 0
	for i, level := range e.Levels {
		for _, x := range level.Operators {
			l, err := b.opLine(x.Expr, x.Action, true, false, part())
			if err != nil {
				return nil, err
			}
			o.Ops = append(o.Ops, &core.Operator{ID: id, Kind: x.Kind, Assoc: x.Assoc, Level: i + 1, Line: l})
			id++
		}
	}
	return o, nil
}

// opLine builds an Operators Rule line, the skip line if skip. The skip line, the lines of a
// value-free rule and the lines whose action leaves their value unused are matched without values,
// so that their calls whose values are not used evaluate the value-free twins
// (spec/runtime/parsing.md, Evaluations of Rules). part names the line in the site of its scope
// (ScopeSite).
func (b *coreBuilder) opLine(e ast.Expr, action ast.ActionExpr, operator, skip bool, part string) (*core.OpLine, error) {
	var locals []string
	if operator {
		locals = []string{"lhs", "rhs", "op"}
	}
	build := !skip && !b.cur.Novalue && !check.LineValueUnused(action, locals)
	span := operator && build && b.spanValued(e) && b.allows(OperatorTerminals, ScopeSite{RuleSite{b.cur.ID, b.cur.Name}, part})
	if span {
		build = false
	}
	s := b.scope(coreLayout(b.cur, nil, e, build).names, e)
	body, err := b.expr(e, s, build)
	if err != nil {
		return nil, err
	}
	l := &core.OpLine{Body: body, Shape: b.shape(e), Want: build, Span: span}
	if !operator && action == nil && build && b.chk != nil && b.shapes.BodyTuple(e) {
		// The value of the operand is that of the line, made as that of a rule is.
		b.bodyTuple(body, e)
		l.Shape = body.Attrs().Shape.Element()
	}
	if action != nil && !b.cur.Novalue {
		env := map[string]*core.Local{}
		if operator {
			env["lhs"] = &core.Local{Kind: core.LocalLhs, Name: "lhs"}
			env["rhs"] = &core.Local{Kind: core.LocalRhs, Name: "rhs"}
			env["op"] = &core.Local{Kind: core.LocalOp, Name: "op"}
		}
		b.final = action
		l.Action, err = b.actionExpr(action, s, env)
		b.final = nil
		if err != nil {
			return nil, err
		}
		// Where the action does not read $op, nothing reads the operator's node of a span-valued
		// line, and the application does not build it (design record 087, Mechanism A).
		l.OpUnused = span && !readsLocal(l.Action, core.LocalOp)
	}
	l.Scope = s.slots()
	// The skip line runs in the frame of the line that it precedes, and opens none of its own.
	l.FreshFrame = !skip && b.freshFrame(s.names, part)
	return l, nil
}

// shape returns the static shape of the value of e.
func (b *coreBuilder) shape(e ast.Expr) core.Shape {
	chk := b.chk
	if chk == nil {
		return core.Shape{} // an untyped module has no shapes
	}
	elems := check.IsElems(chk, e)
	k, mode, tuple := b.shapes.Facts(e)
	return core.Shape{Elems: elems, K: k, Mode: core.SingleMode(mode), Tuple: tuple, Shared: elems && check.SharesTuple(chk, e)}
}

// bodyTuple marks the parts of n, built from e, that give the tuple of the value of a rule, an iteration or
// an operand whose body makes it in its parts (check.ShapeCache.BodyTuple): a sequence gives the tuple of its elements
// as it is, and a value that is not a tuple of the body is wrapped in one.
func (b *coreBuilder) bodyTuple(n core.Node, e ast.Expr) {
	sh := &n.Attrs().Shape
	switch {
	case sh.Mode == core.SingleTuple:
		return
	case !b.shapes.GivesTuple(e):
		sh.Scope = core.ScopeWrap
		return
	}
	sh.Scope = core.ScopeOwn
	switch n := n.(type) {
	case *core.Label:
		b.bodyTuple(n.Body, e)
	case *core.Recover:
		b.bodyTuple(n.Body, e)
	case *core.Opt:
		b.bodyTuple(n.Body, unattributed(e).(*ast.Optional).Expr)
	case *core.Choice:
		for i, alt := range unattributed(e).(*ast.Choice).Alts {
			b.bodyTuple(n.Alts[i].Body, alt)
		}
	default:
		panic(fmt.Sprintf("elaborate: %T gives a tuple of its own", n))
	}
}

// unattributed returns e without its enclosing parentheses and attributes.
func unattributed(e ast.Expr) ast.Expr {
	for {
		a, ok := check.UngroupExpr(e).(*ast.Attributed)
		if !ok {
			return check.UngroupExpr(e)
		}
		e = a.Expr
	}
}

// coreLayout returns the frame layout of a scope with the body e: the captures written in it in
// the order they are first met, unreachable ones included, following the build policy of the
// rule r with the projections proj.
func coreLayout(r *Rule, proj map[string]string, e ast.Expr, build bool) *coreScope {
	s := &coreScope{}
	var visit func(ast.Expr, bool)
	visit = func(e ast.Expr, build bool) {
		switch e := e.(type) {
		case *ast.Capture:
			if !build && r.PredCaps != nil && !r.PredCaps.Records(e) {
				if r.PredCaps.Slotted(e) {
					s.slot(e.Name)
				}
				visit(e.Expr, false)
				return
			}
			s.slot(e.Name)
			if proj[e.Name] == "" {
				visit(e.Expr, true)
			}
		case *ast.Seq:
			for _, it := range e.Items {
				visit(it, build)
			}
		case *ast.Choice:
			for _, alt := range e.Alts {
				visit(alt, build)
			}
		case *ast.Repeat:
			if !check.ElementScoped(e.Expr) {
				visit(e.Expr, build)
			}
		case *ast.Optional:
			visit(e.Expr, build)
		case *ast.And:
			visit(e.Expr, build && check.HasCaptures(e.Expr))
		case *ast.Not:
			visit(e.Expr, false)
		case *ast.Atomic:
			visit(e.Expr, false)
		case *ast.Discard:
			visit(e.Expr, false)
		case *ast.Attributed:
			visit(e.Expr, build)
			for _, a := range e.Attrs {
				if a.Name == "recover" {
					skip, _ := a.Arg("skip")
					visit(skip, false)
				}
			}
		}
	}
	visit(e, build)
	return s
}

// set sets the attributes of the node n built from the expression e that the builder sets: whether
// its value is wanted, and its shape.
func (b *coreBuilder) set(n core.Node, e ast.Expr, want bool) core.Node {
	a := n.Attrs()
	a.Want, a.Shape = want, b.shape(e)
	return n
}

// expr builds the expression e in the scope s; build reports whether its value is wanted.
func (b *coreBuilder) expr(e ast.Expr, s *coreScope, build bool) (core.Node, error) {
	n, err := b.node(e, s, build)
	if err == nil && b.origin != nil {
		if _, ok := b.origin[n]; !ok {
			b.origin[n] = e
		}
	}
	return n, err
}

func (b *coreBuilder) node(e ast.Expr, s *coreScope, build bool) (core.Node, error) {
	b.m.Control.Poll()
	switch e := e.(type) {
	case *ast.Literal:
		n := &core.Lit{Text: nodes.LiteralValue(e.Value), Fold: e.IgnoreCase}
		if n.Text != "" {
			n.Exp = b.exp(core.LiteralDesc(e))
		}
		return b.set(n, e, build), nil
	case *ast.CharClass:
		return b.set(&core.ClassNode{Class: b.class(e)}, e, build), nil
	case *ast.Any:
		return b.set(&core.Any{}, e, build), nil
	case *ast.Ref:
		r := b.in.ByName[e.Name]
		if r == nil {
			return nil, fmt.Errorf("undefined rule %s", e.Name)
		}
		level, err := callLevel(e, r)
		if err != nil {
			return nil, err
		}
		if !build && r.Twin != nil {
			r = r.Twin
		}
		return b.set(&core.Call{Rule: r.ID, Level: level}, e, build), nil
	case *ast.Seq:
		n := &core.Seq{}
		for _, it := range e.Items {
			x, err := b.expr(it, s, build)
			if err != nil {
				return nil, err
			}
			n.Items = append(n.Items, x)
		}
		return b.set(n, e, build), nil
	case *ast.Choice:
		n := &core.Choice{}
		for _, alt := range e.Alts {
			x, err := b.expr(alt, s, build)
			if err != nil {
				return nil, err
			}
			n.Alts = append(n.Alts, &core.Alt{Body: x})
		}
		return b.set(n, e, build), nil
	case *ast.Repeat:
		return b.repeat(e, s, build, "")
	case *ast.Optional:
		x, err := b.expr(e.Expr, s, build)
		if err != nil {
			return nil, err
		}
		return b.set(&core.Opt{Body: x}, e, build), nil
	case *ast.And:
		captures := check.HasCaptures(e.Expr)
		x, err := b.expr(e.Expr, s, build && captures)
		if err != nil {
			return nil, err
		}
		if check.LookKeepsState(e.Expr) {
			// Its captures and bindings outlast it: no observation (check.LookKeepsState).
			return b.set(&core.Look{Body: x, Captures: captures}, e, false), nil
		}
		b.looks++
		return b.set(&core.Look{Body: x, Captures: captures, Site: b.looks}, e, false), nil
	case *ast.Not:
		x, err := b.expr(e.Expr, s, false)
		if err != nil {
			return nil, err
		}
		b.looks++
		return b.set(&core.Look{Body: x, Neg: true, Site: b.looks}, e, false), nil
	case *ast.Atomic:
		x, err := b.expr(e.Expr, s, false)
		if err != nil {
			return nil, err
		}
		return b.set(&core.Text{Body: x}, e, build), nil
	case *ast.Discard:
		x, err := b.expr(e.Expr, s, false)
		if err != nil {
			return nil, err
		}
		return b.set(&core.Drop{Body: x}, e, false), nil
	case *ast.Capture:
		if pc := b.cur.PredCaps; !build && pc != nil && !pc.Records(e) {
			// Captures that no predicate can read build nothing where no value is wanted; one of a
			// name that a predicate reads keeps its slot, which it leaves unset.
			if pc.Slotted(e) {
				s.slot(e.Name)
			}
			return b.expr(e.Expr, s, false)
		}
		slot := s.slot(e.Name)
		n := &core.Capture{Slot: slot, Name: e.Name}
		if field := b.proj[e.Name]; field != "" {
			rep, ok := e.Expr.(*ast.Repeat)
			if !ok {
				return nil, fmt.Errorf("projected capture %s is not a repetition", e.Name)
			}
			x, err := b.repeat(rep, s, true, field)
			if err != nil {
				return nil, err
			}
			if b.origin != nil {
				b.origin[x] = rep
			}
			n.Body, n.Project = x, field
		} else {
			x, err := b.expr(e.Expr, s, true)
			if err != nil {
				return nil, err
			}
			n.Body = x
			b.textCapture(n, e, build)
		}
		return b.set(n, e, build), nil
	case *ast.Cut:
		return b.set(&core.Cut{}, e, build), nil
	case *ast.Top:
		return b.set(&core.Succeed{}, e, build), nil
	case *ast.Bottom:
		return b.set(&core.FailNode{}, e, build), nil
	case *ast.BeginInput:
		return b.set(&core.Anchor{Kind: core.BeginInput}, e, build), nil
	case *ast.EndInput:
		return b.set(&core.Anchor{Kind: core.EndInput}, e, build), nil
	case *ast.BeginLine:
		return b.set(&core.Anchor{Kind: core.BeginLine}, e, build), nil
	case *ast.EndLine:
		return b.set(&core.Anchor{Kind: core.EndLine}, e, build), nil
	case *ast.Predicate:
		if a, ok := e.Action.(*ast.Bind); ok {
			t, err := b.actionExpr(a.Value, s, nil)
			if err != nil {
				return nil, err
			}
			return b.set(&core.BindNode{Var: a.Name, Action: t}, e, build), nil
		}
		t, err := b.actionExpr(e.Action, s, nil)
		if err != nil {
			return nil, err
		}
		return b.set(&core.Pred{Action: t}, e, build), nil
	case *ast.Attributed:
		return b.attributed(e, len(e.Attrs)-1, s, build)
	}
	return nil, fmt.Errorf("unsupported expression %T", e)
}

// firstStream returns the first #stream of body in walk order if it is at the top of body, else
// nil.
func firstStream(body ast.Expr) ast.Expr {
	var first ast.Expr
	astinspect.WalkExpr(body, func(e ast.Expr) {
		if first == nil && check.IsStream(e) {
			first = e
		}
	})
	if first == nil || !check.StreamTops(body)[first] {
		return nil
	}
	return first
}

// attributed builds e under its attributes Attrs[:i+1], the last one outermost.
func (b *coreBuilder) attributed(e *ast.Attributed, i int, s *coreScope, build bool) (core.Node, error) {
	if i < 0 {
		if rep, ok := e.Expr.(*ast.Repeat); ok && e == b.stream {
			b.streaming = true
			x, err := b.expr(rep, s, build)
			b.streaming = false
			if err != nil {
				return nil, err
			}
			n := &core.Stream{Repeat: x.(*core.Repeat)}
			n.Attrs().Want, n.Attrs().Shape = x.Attrs().Want, x.Attrs().Shape
			return n, nil
		}
		return b.expr(e.Expr, s, build)
	}
	a := e.Attrs[i]
	switch a.Name {
	case "error", "diagnostic":
		x, err := b.attributed(e, i-1, s, build)
		if err != nil {
			return nil, err
		}
		n := &core.Label{Body: x, Diagnostic: a.Name == "diagnostic"}
		n.MissingScope = !n.Diagnostic && b.prog.MissingTokens()
		if n.Diagnostic {
			n.Exp = b.exp(desugar.AttributeDiagnosticName(a))
		} else {
			n.Exp = b.exp(desugar.AttributeMessage(a))
		}
		// The value of a label is that of its operand: the attributed expression once it recovers.
		shaped := ast.Expr(e.Expr)
		if i == len(e.Attrs)-1 {
			shaped = e
		}
		for _, inner := range e.Attrs[:i] {
			if inner.Name == "recover" {
				shaped = e
			}
		}
		return b.set(n, shaped, build), nil
	case "recover":
		x, err := b.attributed(e, i-1, s, build)
		if err != nil {
			return nil, err
		}
		skipExpr, _ := a.Arg("skip")
		skip, err := b.expr(skipExpr, s, false)
		if err != nil {
			return nil, err
		}
		n := &core.Recover{Body: x, Skip: skip}
		if build {
			// What recovers is one element: the value of the expression, or the error. Its shape
			// gives an expression without a value no element, which its users then leave out.
			n.Attrs().Want, n.Attrs().Shape = true, b.shape(e)
		}
		return n, nil
	case "stream":
		// The innermost attribute applies to the repetition itself (attributed).
		return b.attributed(e, i-1, s, build)
	case "missing":
		x, err := b.attributed(e, i-1, s, build)
		if err != nil {
			return nil, err
		}
		lit, ok := e.Expr.(*ast.Literal)
		if !ok || lit.Value == "" {
			return nil, fmt.Errorf("#missing on %T, not a nonempty literal", e.Expr)
		}
		l := &core.Lit{Text: nodes.LiteralValue(lit.Value), Fold: lit.IgnoreCase, Exp: b.exp(core.LiteralDesc(lit))}
		b.set(l, lit, x.Attrs().Want)
		if b.missing == nil {
			b.missing = map[*ast.Attribute]int{}
		}
		site := b.missing[a]
		if site == 0 {
			site = len(b.missing) + 1
			b.missing[a] = site
		}
		n := &core.Missing{Lit: l, Body: x, Site: site}
		n.Attrs().Want, n.Attrs().Shape = x.Attrs().Want, x.Attrs().Shape
		return n, nil
	}
	return nil, fmt.Errorf("unknown attribute %s", a.Name)
}

// repeat builds a repetition; with field, a projected repetition gathering the values of the
// capture field of its elements.
func (b *coreBuilder) repeat(e *ast.Repeat, s *coreScope, build bool, field string) (core.Node, error) {
	n := &core.Repeat{Min: e.Min, Max: e.Max, Project: field, Site: b.prog.SkipSite(e), ScanSite: b.prog.ScanSite(e)}
	stream := b.streaming
	b.streaming = false
	if !stream {
		n.Run = b.prog.RunSite(e)
		n.RunEnvFree = n.Run != 0 && b.prog.EnvFree(n.Run)
	}
	// A skip-run site is never resumed, nor is a value-free repetition of one character outside a
	// stream, which matches as a scan. A projected repetition is resumed as the repetition it was
	// written as: its run records the projected values of its elements, so whether a Document
	// reparse reuses them does not depend on the projection.
	if n.Site == 0 && (stream || build || !singleChar(e.Expr)) && b.prog.Resumable(e.Expr) {
		b.resumes++
		n.Resume, n.Shiftable, n.Seeded = b.resumes, !b.prog.Positional(e.Expr), b.prog.Seeded(e)
	}
	es := s
	if field != "" || check.ElementScoped(e.Expr) {
		es = b.scope(coreLayout(b.cur, b.proj, e.Expr, build && field == "").names, e.Expr)
		b.scoped++
		n.FreshFrame = b.freshFrame(es.names, "repeat"+strconv.Itoa(b.scoped))
	}
	x, err := b.expr(e.Expr, es, build && field == "")
	if err != nil {
		return nil, err
	}
	n.Body = x
	if build && field == "" && b.chk != nil && b.shapes.BodyTuple(e.Expr) {
		b.bodyTuple(x, e.Expr)
	}
	if es != s {
		n.Scope = es.slots()
		if n.Scope == nil {
			n.Scope = []core.Slot{}
		}
		if field != "" {
			if _, ok := es.lookup(field); !ok {
				return nil, fmt.Errorf("projected field %s is not captured in the element", field)
			}
		}
	}
	return b.set(n, e, build), nil
}

// singleChar reports that e is a character class or ".".
func singleChar(e ast.Expr) bool {
	switch e.(type) {
	case *ast.CharClass, *ast.Any:
		return true
	}
	return false
}

// actionExpr builds the actionExpr t in the scope s, with its checked type; env maps the names of lambda
// parameters and Operators Rule locals in scope to their locals.
func (b *coreBuilder) actionExpr(t ast.ActionExpr, s *coreScope, env map[string]*core.Local) (core.ActionExpr, error) {
	if g, ok := t.(*ast.ActionGroup); ok {
		return b.actionExpr(g.Action, s, env)
	}
	x, err := b.actionExprNode(t, s, env)
	if err != nil {
		return nil, err
	}
	if b.rec != nil {
		if typ, ok := b.rec.ActionExprs[t]; ok {
			core.SetType(x, typ)
		}
	}
	if b.actionExprOrigin != nil {
		b.actionExprOrigin[x] = t
	}
	return x, nil
}

func (b *coreBuilder) actionExprNode(t ast.ActionExpr, s *coreScope, env map[string]*core.Local) (core.ActionExpr, error) {
	sub := func(x ast.ActionExpr) (core.ActionExpr, error) { return b.actionExpr(x, s, env) }
	switch t := t.(type) {
	case *ast.IntLit:
		return &core.Const{Value: t.Value}, nil
	case *ast.StringLit:
		return &core.Const{Value: t.Value}, nil
	case *ast.BoolLit:
		return &core.Const{Value: t.Value}, nil
	case *ast.NilLit:
		return &core.Const{Value: nil}, nil
	case *ast.CaptureRef:
		if l, ok := env[t.Name]; ok {
			ref := *l
			return &ref, nil
		}
		slot, ok := s.lookup(t.Name)
		if !ok {
			return nil, fmt.Errorf("capture %s is not in scope %v", t.Name, s.names)
		}
		return &core.SlotRef{Slot: slot, Name: t.Name}, nil
	case *ast.VarRef:
		return &core.VarRef{Name: t.Name}, nil
	case *ast.FieldAccess:
		x, err := sub(t.X)
		if err != nil {
			return nil, err
		}
		field, _ := check.ProjectionField(t.Name)
		return &core.Member{X: x, Name: t.Name, Field: field}, nil
	case *ast.Constructor:
		if len(t.Args) != 0 {
			x, err := sub(t.Args[0])
			if err != nil {
				return nil, err
			}
			if b.chk == nil {
				return &core.Convert{NodeType: t.Type, X: x}, nil
			}
			n, ok := b.chk.NodeTypeOf(t.Type) // the type's own name, also for an alias of it
			if !ok {
				return nil, fmt.Errorf("%s is not a named node type", t.Type)
			}
			proven := b.rec != nil && b.rec.Proven[t]
			return &core.Convert{NodeType: n.Name, X: x, Proven: proven}, nil
		}
		name := t.Type
		var spec *ast.TypeDef
		if b.chk != nil {
			name, spec = b.chk.StructType(t.Type)
		}
		n := &core.New{Type: name, Final: ast.ActionExpr(t) == b.final}
		if b.chk != nil {
			for _, f := range check.DefFields(spec) {
				n.Declared = append(n.Declared, f.Name)
			}
		}
		for _, f := range t.Fields {
			v, err := sub(f.Value)
			if err != nil {
				return nil, err
			}
			n.Fields = append(n.Fields, core.FieldInit{Name: f.Name, Value: v})
		}
		return n, nil
	case *ast.ListConstructor:
		n := &core.Builtin{Func: "list"}
		for _, x := range t.Items {
			v, err := sub(x)
			if err != nil {
				return nil, err
			}
			n.Args = append(n.Args, v)
		}
		return n, nil
	case *ast.TupleLit:
		n := &core.Tuple{}
		for _, x := range t.Elems {
			v, err := sub(x)
			if err != nil {
				return nil, err
			}
			n.Elems = append(n.Elems, v)
		}
		return n, nil
	case *ast.Call:
		n := &core.Builtin{Func: t.Func}
		for _, a := range t.Args {
			v, err := sub(a)
			if err != nil {
				return nil, err
			}
			n.Args = append(n.Args, v)
		}
		return n, nil
	case *ast.Lambda:
		l := &core.Lambda{Params: t.Params}
		l.ParamNoScalar = b.rec.LambdaParamNoScalar(t)
		inner := make(map[string]*core.Local, len(env)+len(t.Params))
		for k, v := range env {
			inner[k] = v
		}
		for _, p := range t.Params {
			inner[p] = &core.Local{Kind: core.LocalParam, Name: p, Lambda: l}
		}
		body, err := b.actionExpr(t.Body, s, inner)
		if err != nil {
			return nil, err
		}
		l.Body = body
		return l, nil
	case *ast.Binary:
		l, err := sub(t.L)
		if err != nil {
			return nil, err
		}
		r, err := sub(t.R)
		if err != nil {
			return nil, err
		}
		return &core.Binary{Op: t.Op, L: l, R: r}, nil
	case *ast.Unary:
		x, err := sub(t.X)
		if err != nil {
			return nil, err
		}
		return &core.Unary{Op: t.Op, X: x}, nil
	case *ast.Cast:
		x, err := sub(t.X)
		if err != nil {
			return nil, err
		}
		line, col := b.prog.CastPos(t)
		// A cast to a type that every value fits has no check (Check nil); it stays an action expression, which a
		// target may charge for.
		var check any
		if c := b.prog.ResolveCheck(t.Type); c != nil {
			check = c
		}
		return &core.Cast{X: x, Check: check, Key: t, Line: line, Col: col}, nil
	}
	return nil, fmt.Errorf("unsupported action expression %T", t)
}

// EachSlot calls f with an accessor of every place of the rule's body where a node is: the body,
// the bodies of Operators Rule lines and the children of nodes.
func EachSlot(r *core.Rule, f func(at func() core.Node)) {
	var walk func(at func() core.Node)
	walk = func(at func() core.Node) {
		f(at)
		n := at()
		if o, ok := n.(*core.OperatorsRule); ok {
			for _, l := range o.Lines() {
				walk(func() core.Node { return l.Body })
			}
			return
		}
		for i := range core.Children(n) {
			walk(func() core.Node { return core.Children(n)[i] })
		}
	}
	walk(func() core.Node { return r.Body })
}
