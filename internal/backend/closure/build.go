package closure

import (
	"fmt"

	"syntaxir.dev/sxir/internal/frontend/check"
	"syntaxir.dev/sxir/internal/ir/code"
	"syntaxir.dev/sxir/internal/ir/code/action"
	ir "syntaxir.dev/sxir/internal/ir/core"
	"syntaxir.dev/sxir/internal/runtime/nodes"
	"syntaxir.dev/sxir/internal/runtime/program"
	"syntaxir.dev/sxir/internal/runtime/state"
	"syntaxir.dev/sxir/pkg/grammar/ast"
	valueimpl "syntaxir.dev/sxir/pkg/runtime/value/impl"
)

// Build builds the closure backend's form of the run-time program prog from the output of a closure
// target, mod: its Core IR and its Action module, whose functions are the action programs. It returns
// the rules of the family f that the parser runs, by ID; c resolves the types of the action programs
// (vmlower.ActionEnv). Build only reads mod, so the families of a program can be built from the same
// module, at different times. A failure is an
// internal error: the program compiled, so its action expressions build. The build runs when a
// parse first needs the family, outside the compilation, so no control interrupts it.
func Build(prog *program.Program, c *check.Checker, mod *Module, f state.Family) ([]*state.Rule, error) {
	m := mod.Core
	b, err := newBuilder(prog, c, m, mod.Actions.Module())
	if err != nil {
		return nil, err
	}
	if len(mod.ClassForms) != len(m.Classes) {
		return nil, fmt.Errorf("internal error: the forms of %d classes for %d classes", len(mod.ClassForms), len(m.Classes))
	}
	for i, cl := range m.Classes {
		if !mod.ClassForms[i] {
			b.walked[cl] = true
		}
	}
	b.family = f
	b.fusedFields = mod.FusedFields
	if len(b.static) != len(m.Rules) {
		return nil, fmt.Errorf("internal error: %d rules in Core IR, %d in the program", len(m.Rules), len(b.static))
	}
	for _, cr := range m.Rules {
		sr := b.static[cr.ID]
		b.cur = sr
		if o, ok := cr.Body.(*ir.OperatorsRule); ok {
			err = b.operatorsRule(sr, cr, o)
		} else {
			b.scope = scopeOf(cr.Scope, cr.FreshFrame)
			err = b.ruleBody(sr, cr, b.node(cr.Body))
		}
		if err == nil {
			err = b.err
		}
		if err != nil {
			return nil, fmt.Errorf("rule %s: %w", sr.Name, err)
		}
		r := b.rule(sr.ID)
		*state.StaticRuleOf(r) = *sr
		// The frame of the rule's captures has the slots of its Core IR scope.
		state.StaticRuleOf(r).Scope = scopeOf(cr.Scope, cr.FreshFrame)
		r.InitVals = prog.Vars.ValuesOf(sr.Vars)
		r.VarSlots = prog.Vars.Slots(sr.Vars)
		if sr.NodeType != "" {
			r.NodeKinds = nodes.NewNodeTypeKinds(sr.NodeType)
		}
		if sr.OpNodeType != "" {
			r.OpKinds = nodes.NewNodeTypeKinds(sr.OpNodeType)
		}
	}
	return b.rules, nil
}

// newBuilder returns the builder of the closure form of the module m of the run-time program prog,
// whose types c resolves, with actions, the Action module of m (nil for none, which has no action
// site).
func newBuilder(prog *program.Program, c *check.Checker, m *ir.Module, actions *code.Module) (*Builder, error) {
	b := &Builder{prog: prog, checker: c, m: m, sites: ir.ActionSitesOf(m), actions: actions, accepts: map[*ir.Class]func(*state.Parser, rune) bool{}, walked: map[*ir.Class]bool{}}
	if actions != nil {
		b.funcs, _, _ = action.SiteFuncs(actions)
	}
	b.static = append(append([]*program.Rule(nil), prog.RuleList...), prog.Twins...)
	ids := make(map[string]state.ExpID, len(prog.DescTable))
	for i, d := range prog.DescTable {
		if _, ok := ids[d]; !ok {
			ids[d] = state.ExpID(i)
		}
	}
	for _, d := range m.Exps {
		id, ok := ids[d]
		if !ok {
			return nil, fmt.Errorf("internal error: expectation %q is not in the program", d)
		}
		b.descs = append(b.descs, id)
	}
	return b, nil
}

// Matcher returns the matcher of the node n, in the capture scope scope, of the Core IR module m
// of the run-time program prog, whose types c resolves, in the inlined family. n has no action site:
// m has no Action module. It is for the tests of package engine, which check single closures.
func Matcher(prog *program.Program, c *check.Checker, m *ir.Module, n ir.Node, scope []ir.Slot) (state.Matcher, error) {
	b, err := newBuilder(prog, c, m, nil)
	if err != nil {
		return nil, err
	}
	b.cur, b.scope = &program.Rule{}, scopeOf(scope, false)
	f := b.node(n)
	return f, b.err
}

// scopeOf returns the capture scope of the Core IR slots s; fresh reports that its frames are their
// own although s is empty (Rule.FreshFrame, OpLine.FreshFrame, Repeat.FreshFrame).
func scopeOf(s []ir.Slot, fresh bool) *program.Scope {
	sc := program.NewScope()
	sc.Fresh = fresh
	for i, x := range s {
		sc.Names = append(sc.Names, x.Name)
		sc.Slots[x.Name] = i
	}
	return sc
}

// desc returns the expectation of the program that the module's expectation id is.
func (b *Builder) desc(id ir.ExpID) state.ExpID { return b.descs[id] }

// accept returns the membership test of the class c, in the form that the module chose for it
// (Module.ClassForms).
func (b *Builder) accept(c *ir.Class) func(*state.Parser, rune) bool {
	if f, ok := b.accepts[c]; ok {
		return f
	}
	cc := &ast.CharClass{Negated: c.Negated}
	for _, r := range c.Ranges {
		cc.Ranges = append(cc.Ranges, ast.CharRange{Lo: r.Lo, Hi: r.Hi})
	}
	f := ClassAccept(cc)
	if b.walked[c] {
		f = ClassWalk(cc)
	}
	b.accepts[c] = f
	return f
}

// fail records the first internal error of the build.
func (b *Builder) failf(format string, args ...any) state.Matcher {
	if b.err == nil {
		b.err = fmt.Errorf("internal error: "+format, args...)
	}
	return b.fail()
}

// node builds the matcher of the Core IR node n in the current scope.
func (b *Builder) node(n ir.Node) state.Matcher {
	want, own := n.Attrs().Want, n.Attrs().Own
	switch n := n.(type) {
	case *ir.Lit:
		return b.literal(n.Text, n.Fold, b.desc(n.Exp), want, own)
	case *ir.ClassNode:
		return single(want, own, b.desc(n.Class.Exp), b.accept(n.Class))
	case *ir.Any:
		return single(want, own, program.IDAny, func(*state.Parser, rune) bool { return true })
	case *ir.Call:
		return b.call(n.Rule, n.Level, n.Left)
	case *ir.Seq:
		ms := make([]state.Matcher, len(n.Items))
		flat := make([]bool, len(n.Items))
		valued := make([]bool, len(n.Items))
		for i, it := range n.Items {
			ms[i] = b.node(it)
			sh := it.Attrs().Shape
			flat[i] = sh.Elems
			valued[i] = !flat[i] && sh.K == 1
		}
		return b.seq(ms, flat, valued, n.Attrs().Shape.K, want, own)
	case *ir.Choice:
		ms := make([]state.Matcher, len(n.Alts))
		for i, a := range n.Alts {
			ms[i] = b.node(a.Body)
		}
		return b.choice(n.Alts, ms, want, own)
	case *ir.Opt:
		return b.optional(n.Body, b.node(n.Body), want, own, n.Attrs().Shape.Scope == ir.ScopeOwn)
	case *ir.Repeat:
		return b.reach(n.Max, b.repeatNode(n, false))
	case *ir.Stream:
		return b.reach(n.Repeat.Max, b.repeatNode(n.Repeat, true))
	case *ir.Scan:
		return b.reach(n.Max, b.scanRepeat(n))
	case *ir.Look:
		m := b.node(n.Body)
		if n.Neg {
			return b.not(m, n.Site)
		}
		return b.and(m, n.Site)
	case *ir.Text:
		return b.atomic(b.node(n.Body), want, own)
	case *ir.Drop:
		return b.discard(b.node(n.Body))
	case *ir.Capture:
		if n.Text {
			return b.capture(n, b.textValue(n.Of, b.node(n.Body)), want)
		}
		if n.Project == "" {
			return b.capture(n, b.node(n.Body), want)
		}
		rep, ok := n.Body.(*ir.Repeat)
		if !ok {
			return b.failf("projected capture %s of %T", n.Name, n.Body)
		}
		outer := b.scope
		b.scope = scopeOf(rep.Scope, rep.FreshFrame)
		slot, ok := b.scope.Slots[n.Project]
		m := b.node(rep.Body)
		b.scope = outer
		if !ok {
			return b.failf("projected field %s is not captured", n.Project)
		}
		return b.capture(n, b.reach(rep.Max, b.projectRepeat(rep, m, slot, len(rep.Scope))), want)
	case *ir.Cut:
		return b.cut()
	case *ir.Succeed:
		return b.empty()
	case *ir.FailNode:
		return b.fail()
	case *ir.Anchor:
		switch n.Kind {
		case ir.BeginInput:
			return b.anchor(n.Kind, program.IDBeginInput)
		case ir.EndInput:
			return b.anchor(n.Kind, program.IDEndInput)
		case ir.BeginLine:
			return b.anchor(n.Kind, program.IDBeginLine)
		}
		return b.anchor(n.Kind, program.IDEndLine)
	case *ir.Pred:
		t := b.actionSite(b.sites.Of(n))
		return func(p *state.Parser) (*valueimpl.Node, bool) { return nil, predicate(p, t) }
	case *ir.BindNode:
		slot, t := b.prog.Vars.Index(n.Var), b.actionSite(b.sites.Of(n))
		return func(p *state.Parser) (*valueimpl.Node, bool) { return nil, bind(p, slot, t) }
	case *ir.Label:
		m := b.node(n.Body)
		if n.Diagnostic {
			return diagnosticAttr(m, b.desc(n.Exp))
		}
		msg := state.MsgBit | b.desc(n.Exp)
		m = errorAttr(m, msg)
		if n.MissingScope {
			m = state.MissingErrorScope(m, msg)
		}
		return m
	case *ir.Recover:
		body, skip := b.node(n.Body), b.node(n.Skip)
		if b.cur.Threshold {
			// The skip of a #recover is tested where it ends (state.Parser.ThrReach).
			plain := skip
			skip = func(p *state.Parser) (*valueimpl.Node, bool) {
				v, ok := plain(p)
				if ok {
					p.ThrReach(1)
				}
				return v, ok
			}
		}
		return b.recover(n.Body, body, skip, want && n.Attrs().Shape.K > 0, own, n.Attrs().Shape.Scope == ir.ScopeOwn)
	case *ir.Missing:
		return state.MissingLiteral(b.node(n.Body), n.Site, n.Lit.Text, want, own)
	}
	return b.failf("Core IR node %T in a closure program", n)
}

// actionSite makes the action program of the action site i, a predicate or binding.
func (b *Builder) actionSite(i int) *actionSite {
	prog, err := b.actionProgram(i)
	if err != nil {
		if b.err == nil {
			b.err = err
		}
		return &actionSite{}
	}
	return &actionSite{prog: prog}
}

// reach returns the matcher m of a repetition of at most max iterations with the test of the threshold
// policy: in a threshold rule, a repetition without an upper bound that consumed input is tested where
// it stops (state.Parser.ThrReach), whether or not it then matches. A repetition that fails leaves the
// position where its last iteration ended.
func (b *Builder) reach(max int, m state.Matcher) state.Matcher {
	if max >= 0 || !b.cur.Threshold {
		return m
	}
	return func(p *state.Parser) (*valueimpl.Node, bool) {
		start := p.Pos
		v, ok := m(p)
		p.ThrReach(p.Pos - start)
		return v, ok
	}
}

// repeatNode builds the repetition n; stream reports that it delivers stream elements.
func (b *Builder) repeatNode(n *ir.Repeat, stream bool) state.Matcher {
	if n.Site != 0 {
		return b.skipRepeat(n.Min, b.node(n.Body), n.Site)
	}
	outer, elem := b.scope, b.scope
	if n.Scope != nil {
		elem = scopeOf(n.Scope, n.FreshFrame)
	}
	b.scope = elem
	m := b.node(n.Body)
	b.scope = outer
	return b.repeat(n, m, elem, n.Scope != nil, n.Attrs().Want, n.Attrs().Own, stream)
}
