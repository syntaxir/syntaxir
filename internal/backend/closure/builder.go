package closure

import (
	"slices"

	"syntaxir.dev/sxir/internal/frontend/check"
	"syntaxir.dev/sxir/internal/ir/code"
	ir "syntaxir.dev/sxir/internal/ir/core"
	"syntaxir.dev/sxir/internal/runtime/nodes"
	"syntaxir.dev/sxir/internal/runtime/program"
	"syntaxir.dev/sxir/internal/runtime/state"
	"syntaxir.dev/sxir/pkg/grammar/ast"
	"syntaxir.dev/sxir/pkg/runtime/value/impl"
)

// Builder builds the closure backend's form of a program from its Core IR (Build): a matcher per
// node, and the bodies, values and actions of the rules.
type Builder struct {
	prog *program.Program
	// checker resolves the types of the action programs (vmlower.ActionEnv).
	checker *check.Checker
	m       *ir.Module
	// sites numbers the action sites of m; actions is the Action module of m, and funcs its
	// function of each site by number (action.SiteFuncs).
	sites   *ir.ActionSites
	actions *code.Module
	funcs   map[int]*code.Func
	// fusedFields lowers the action programs with vmlower.ActionEnv.FusedFields.
	fusedFields bool
	// family is the rule set being built, which decides how the call sites call plain rules.
	family state.Family
	// static holds the static rules of the program, by ID: the rules and then their twins.
	static []*program.Rule
	// rules holds the rules the parser runs, by ID (staticRule.ID). They are made when a body or a
	// call needs them and get the facts of their static rules in Build.
	rules []*state.Rule
	// descs maps the expectations of the module (ir.Module.Exps) to those of the program
	// (program.Program.DescTable), which the parser records.
	descs []state.ExpID
	// accepts holds the membership test of each class of the module.
	accepts map[*ir.Class]func(*state.Parser, rune) bool
	// walked holds the classes that the closures test by a walk of their ranges (Module.ClassForms).
	walked map[*ir.Class]bool
	// cur is the static rule whose body is being built, and scope the capture scope of the node
	// being built.
	cur   *program.Rule
	scope *program.Scope
	// err is the first internal error of the build.
	err error
}

// rule returns the rule the parser runs for the static rule of the ID id.
func (b *Builder) rule(id int) *state.Rule {
	for len(b.rules) <= id {
		b.rules = append(b.rules, nil)
	}
	if b.rules[id] == nil {
		b.rules[id] = &state.Rule{}
	}
	return b.rules[id]
}

// ruleBody completes the rule sr, whose Core IR is cr, with its body m.
func (b *Builder) ruleBody(sr *program.Rule, cr *ir.Rule, m state.Matcher) error {
	r := b.rule(sr.ID)
	r.Kinds = valueimpl.NewRuleKinds(sr.Name)
	if sr.Splice {
		r.Value = func(_ *state.Parser, v *valueimpl.Node, _ int) *valueimpl.Node { return v }
	} else {
		r.Value = scopeValueOf(cr.Finish.Shape)
	}
	if hasMissing(cr.Body) {
		// An insertion is identified by its site, the start of the activation of the rule that
		// encloses it and its position (spec/language/pragmas.md#missing).
		m = state.MissingActivationScope(m)
	}
	r.Body = func(p *state.Parser, _ int) (*valueimpl.Node, bool) { return m(p) }
	if cr.Finish.Kind == ir.FinishAction {
		t, err := b.actionProgram(b.sites.OfRule(cr.ID))
		if err != nil {
			return err
		}
		r.SetAction(t)
	}
	return nil
}

// operatorsRule completes the Operators Rule sr, whose Core IR is cr, with its lines.
func (b *Builder) operatorsRule(sr *program.Rule, cr *ir.Rule, o *ir.OperatorsRule) error {
	r := b.rule(sr.ID)
	r.Kinds = valueimpl.NewRuleKinds(sr.Name)
	// The lines build the rule's value.
	r.Value = func(_ *state.Parser, v *valueimpl.Node, _ int) *valueimpl.Node { return v }
	pr := &state.OperatorsRule{}
	r.OperatorsRule = pr
	if o.Skip != nil {
		b.scope = scopeOf(o.Skip.Scope, false) // the skip opens no frame
		pr.Skip = b.node(o.Skip.Body)
	}
	for _, l := range o.Operands {
		pl, err := b.line(l)
		if err != nil {
			return err
		}
		pr.Operands = append(pr.Operands, pl)
	}
	for _, x := range o.Ops {
		pl, err := b.line(x.Line)
		if err != nil {
			return err
		}
		op := &state.OperatorsRuleOp{Id: x.ID, Kind: x.Kind, Assoc: x.Assoc, Level: x.Level, Line: pl}
		if x.Kind == ast.Prefix {
			pr.Prefix = append(pr.Prefix, op)
		} else {
			pr.Led = append(pr.Led, op)
		}
	}
	r.Body = func(p *state.Parser, min int) (*valueimpl.Node, bool) { return p.OperatorsRuleParse(r, min) }
	if cr.Finish.Kind == ir.FinishAction {
		// The whole-rule action runs once per call, after the fold (state.Parser.Finish).
		b.scope = scopeOf(nil, false)
		t, err := b.actionProgram(b.sites.OfRule(cr.ID))
		if err != nil {
			return err
		}
		r.SetAction(t)
	}
	return nil
}

// line builds a line of an Operators Rule.
func (b *Builder) line(l *ir.OpLine) (*state.OperatorsRuleLine, error) {
	b.scope = scopeOf(l.Scope, l.FreshFrame)
	pl := &state.OperatorsRuleLine{Scope: b.scope, M: b.node(l.Body), Key: l, Span: l.Span, OpUnused: l.OpUnused}
	pl.Value, pl.Single, pl.Shape = scopeValueOf(l.Shape), check.SingleMode(l.Shape.Mode), shaper(l.Shape)
	if l.Action != nil {
		t, err := b.actionProgram(b.sites.Of(l))
		if err != nil {
			return nil, err
		}
		pl.Act = t.Eval
	}
	return pl, nil
}

func (b *Builder) literal(val string, fold bool, desc state.ExpID, build bool) state.Matcher {
	if fold {
		rs := foldedRunes([]rune(val))
		return func(p *state.Parser) (*valueimpl.Node, bool) {
			start := p.Pos
			if !p.MatchLiteralFold(rs) {
				p.Expect(start, desc)
				return nil, false
			}
			if !build {
				return nil, true
			}
			// The node holds the input as matched: its letters may differ in case from the literal.
			return p.NewNode(nodes.Data{Kind: valueimpl.MatchKind, Start: int32(start), End: int32(p.Pos), Text: p.Text(start, p.Pos), Terminal: true, Fresh: true}), true
		}
	}
	rs, bs := []rune(val), []byte(val)
	return func(p *state.Parser) (*valueimpl.Node, bool) {
		start := p.Pos
		if !p.MatchLiteral(rs, bs) {
			p.Expect(start, desc)
			return nil, false
		}
		if !build {
			return nil, true
		}
		return p.NewNode(nodes.Data{Kind: valueimpl.MatchKind, Start: int32(start), End: int32(p.Pos), Text: p.LiteralText(start, val), Terminal: true, Fresh: true}), true
	}
}

// call returns the matcher of a call of the rule of the ID id at binding level min. In the inlined
// family a call of a plain rule invokes it directly, which is what state.Parser.Call does for such a
// rule without its checks; every other call, and every call in the call-preserving family, goes
// through Call. The Core IR of the rule decides (core.Policy.Plain; a Matcher of a test may call a
// rule its module lacks: not plain). In the inlined family too, a call of a step rule of a direct left
// recursion and the left call at the start of its body (core.Policy.Step, core.Call.Left) take the
// direct calls of the parser, which make the events of Call.
func (b *Builder) call(id, min int, left bool) state.Matcher {
	r := b.rule(id)
	if b.family == state.Inlined && id < len(b.m.Rules) {
		switch pol := b.m.Rules[id].Policy; {
		case pol.Plain:
			return func(p *state.Parser) (*valueimpl.Node, bool) { return p.CallPlain(r, min) }
		case left && min == 0:
			return func(p *state.Parser) (*valueimpl.Node, bool) { return p.LeftAnswer(r) }
		case pol.Step && min == 0:
			return func(p *state.Parser) (*valueimpl.Node, bool) { return p.StepCall(r) }
		}
	}
	return func(p *state.Parser) (*valueimpl.Node, bool) { return p.Call(r, min) }
}

func (b *Builder) seq(ms []state.Matcher, flat, valued []bool, n int, build bool) state.Matcher {
	// The value is the tuple node of the elements, flattened through nested sequences.
	return func(p *state.Parser) (*valueimpl.Node, bool) {
		start := p.Pos
		var kids []*valueimpl.Node
		if build {
			kids = p.Nodes(n)[:0]
		}
		for i, m := range ms {
			v, ok := m(p)
			if !ok {
				return nil, false
			}
			if !build {
				continue
			}
			switch {
			case flat[i]:
				t, d := valueimpl.Follow(v, 0)
				kids = nodes.D(t).AppendElemsAt(kids, d, p.Shift)
			case valued[i]:
				kids = append(kids, v)
			}
		}
		if !build {
			return nil, true
		}
		nd := nodes.Data{Kind: valueimpl.SeqKind, Start: int32(start), End: int32(p.Pos), Fresh: true}
		nd.InitElems(kids)
		return p.NewNode(nd), true
	}
}

func (b *Builder) choice(alts []*ir.Alt, ms []state.Matcher, build bool) state.Matcher {
	guards := make([]firstGuard, len(alts))
	guarded := false
	for i, alt := range alts {
		if build {
			ms[i] = singleMatcher(alt.Body.Attrs().Shape, ms[i])
		}
		guards[i] = b.guard(alt.Guard)
		if alt.Guard != nil {
			ids, ok := ir.GuardCalls(b.m, alt.Body)
			guards[i].exact = ok
			for _, id := range ids {
				guards[i].calls = append(guards[i].calls, b.rule(id))
			}
		}
		guarded = guarded || guards[i].on
	}
	// The guards through trivia skip only in the inlined family, which runs no Document and no
	// observed parse.
	var trivia []*triviaGuard
	if b.family == state.Inlined {
		for i, alt := range alts {
			if alt.Trivia != nil {
				if trivia == nil {
					trivia = make([]*triviaGuard, len(alts))
				}
				trivia[i] = b.trivia(alt.Trivia)
				guarded = true
			}
		}
	}
	if guarded {
		return func(p *state.Parser) (*valueimpl.Node, bool) {
			m0 := p.Mark()
			var read state.ChoiceRead
			for i, m := range ms {
				if g := &guards[i]; g.on && p.Missing == nil && g.skips(p, &read) {
					p.Expect(p.Pos, g.desc) // what the alternative would record
					continue
				}
				if trivia != nil {
					if t := trivia[i]; t != nil && p.Missing == nil && p.Depth+t.depth <= p.MaxDepth && t.skips(p) {
						continue
					}
				}
				prevCut := p.Cut
				p.Cut = false
				v, ok := m(p)
				cut := p.Cut
				p.Cut = prevCut
				if ok {
					return v, true
				}
				p.Reset(m0)
				if cut {
					return nil, false
				}
			}
			return nil, false
		}
	}
	return func(p *state.Parser) (*valueimpl.Node, bool) {
		m0 := p.Mark()
		for _, m := range ms {
			prevCut := p.Cut
			p.Cut = false
			v, ok := m(p)
			cut := p.Cut
			p.Cut = prevCut
			if ok {
				return v, true
			}
			p.Reset(m0)
			if cut {
				return nil, false
			}
		}
		return nil, false
	}
}

// firstGuard tells when an alternative of a choice can be skipped (the guard of the alternative in
// Core IR).
type firstGuard struct {
	// on says whether the alternative has a guard and can be skipped; admits tests only a guard
	// that is on.
	on bool
	// lit says whether the alternative begins with a literal, whose first character r0 the guard
	// compares as the literal does, folded with fold; otherwise accept tests the decoded character.
	lit    bool
	fold   bool
	r0     rune
	accept func(*state.Parser, rune) bool
	desc   state.ExpID
	depth  int
	// calls are the calls that the evaluation of the alternative makes before it fails at its first
	// terminal, outermost first, and exact whether they are known (ir.GuardCalls): a skip under
	// limit controls makes their effects (state.Parser.SkipGuarded).
	calls []*state.Rule
	exact bool
}

// admits reports whether the next character, which the guards of the choice read through read, can
// begin the alternative. It is a method on the guard's data, not a function value, so that read
// stays in the frame of the choice: a read passed to a function value escapes, one allocation for
// every evaluation of a guarded choice.
func (g *firstGuard) admits(p *state.Parser, read *state.ChoiceRead) bool {
	if g.lit {
		return read.Literal(p, g.r0, g.fold)
	}
	ch, ok := read.Char(p)
	return ok && g.accept(p, ch)
}

// skips reports whether the guard skips its alternative, and then makes the effects of the calls
// that the evaluation makes before its terminal fails (state.Parser.SkipGuarded). A guard demands no
// input before those calls, which the evaluation makes before its terminal reads: where a demand can
// have an effect (state.Input.DemandsMatter), a guard with calls tests only the input that the parse
// holds, evaluates the alternative where that does not decide it, and after the calls demands the
// input that the terminal examines (spec/flow-ir/lowering.md#guards). A guard without calls reads as
// the terminal does, where the terminal would.
func (g *firstGuard) skips(p *state.Parser, read *state.ChoiceRead) bool {
	if len(g.calls) == 0 || !p.DemandsMatter() {
		return !g.admits(p, read) && p.Depth+g.depth <= p.MaxDepth && p.SkipGuarded(g.calls, g.exact)
	}
	if hit, held := g.admitsHeld(p); hit || !held || p.Depth+g.depth > p.MaxDepth || !p.SkipGuarded(g.calls, g.exact) {
		return false
	}
	g.demand(p)
	return true
}

// admitsHeld is admits on the input that the parse holds, which it neither demands nor reads more of:
// held reports whether that input decides it.
func (g *firstGuard) admitsHeld(p *state.Parser) (hit, held bool) {
	if g.lit {
		return p.MatchCharHeld(g.r0, g.fold)
	}
	ch, _, ok, held := p.DecodeHeld(p.Pos)
	return ok && g.accept(p, ch), held
}

// demand demands the input that the terminal of the guard examines at the position, as the terminal
// demands it when it fails there.
func (g *firstGuard) demand(p *state.Parser) {
	if g.lit {
		p.MatchChar(g.r0, g.fold)
	} else {
		p.Peek()
	}
}

// guard returns the test of the next character that the alternative guarded by f needs. The guard
// of a literal compares the literal's first character as the literal does (state.MatchChar), so
// that it examines no more than the literal would; the guard of a class decodes the character.
func (b *Builder) guard(f *ir.First) firstGuard {
	switch {
	case f == nil:
		return firstGuard{}
	case f.Lit:
		return firstGuard{on: true, lit: true, r0: f.Rune, fold: f.Fold, desc: b.desc(f.Exp), depth: f.Depth}
	}
	return firstGuard{on: true, accept: b.accept(f.Class), desc: b.desc(f.Exp), depth: f.Depth}
}

// triviaGuard is the guard of an alternative through leading trivia (ir.Alt.Trivia).
type triviaGuard struct {
	// scan tests a character of the run of the scan rule's class, whose expectation is desc.
	scan func(*state.Parser, rune) bool
	desc state.ExpID
	// terms test the first characters of the terminal after the run.
	terms []firstGuard
	// calls is the number of calls on the way, and depth the number of those of recursive rules.
	calls, depth int
	// walk is the walk of the scan site that the scan rule's repetition is, or nil if it is none.
	walk state.Matcher
}

// trivia returns the test of the alternative that g guards.
func (b *Builder) trivia(g *ir.TriviaGuard) *triviaGuard {
	t := &triviaGuard{scan: b.accept(g.Scan), desc: b.desc(g.Scan.Exp), calls: len(g.Calls), depth: g.Depth()}
	for i := range g.Terms {
		t.terms = append(t.terms, b.guard(&g.Terms[i]))
	}
	if g.Site != 0 {
		t.walk = b.scanSite(t.scan, t.desc, 0, g.Site)
	}
	return t
}

// skips reports whether the alternative is skipped, and then makes what its evaluation would make
// (spec/runtime/parsing.md#evaluations-of-rules): it reads the run of the scan's class from the
// position, as the scan reads it, and the character after it, as the terminal would, without
// advancing; where no term can begin there, it counts one unit for each call on the way, makes the
// walk of the run as the scan makes it, records the expectation of the class and of each term where
// the run stops, and leaves the position where it was. A run as long as the hot span of scan sites at
// a scan site is walked by the site's walk, which counts, looks up and makes records and keeps the
// state of the site as the evaluation's walk would; a shorter run touches no state of the site, so
// counting its position units is its walk. The caller has checked the nesting limit.
//
// Where a demand can have an effect (state.Input.DemandsMatter), it demands no input before the units
// of the calls, which the evaluation counts before it reads the run: it reads only the input that the
// parse holds (DecodeHeld, MatchCharHeld), evaluates the alternative where that does not decide the guard, and makes
// the demands of the evaluation after the units of the calls: each character of the run before its
// units, then the character that stops the run, then the input that each term examines. Elsewhere it reads as the evaluation reads.
func (t *triviaGuard) skips(p *state.Parser) bool {
	// A parse whose demands cannot have an effect reads as the evaluation reads, loading the input it
	// examines; only a demanding one confines the guard to the input it holds.
	demands := p.DemandsMatter()
	start, count := p.Pos, 0
	for {
		var ch rune
		var size int
		var ok bool
		if demands {
			var held bool
			if ch, size, ok, held = p.DecodeHeld(p.Pos); !held {
				p.Pos = start
				return false
			}
		} else {
			ch, size, ok = p.Peek()
		}
		if !ok || !t.scan(p, ch) {
			break
		}
		p.Pos += size
		count++
	}
	var read state.ChoiceRead
	for i := range t.terms {
		hit, held := false, true
		if demands {
			hit, held = t.terms[i].admitsHeld(p)
		} else {
			hit = t.terms[i].admits(p, &read)
		}
		if hit || !held {
			p.Pos = start
			return false
		}
	}
	if hot := t.walk != nil && count >= p.Tuning().ScanHotSpan(); hot || demands {
		// The skip walks the run after the units of the calls: through the scan site, with its records
		// and state, or demanding each character before it counts the character's units.
		end := p.Pos
		p.Pos = start
		p.SpendN(uint64(t.calls))
		if hot {
			t.walk(p)
		} else {
			for p.Pos < end {
				_, size, _ := p.Peek()
				p.Advance(size)
			}
			p.Peek() // the character that stops the run, as the scan reads it
			p.Expect(p.Pos, t.desc)
		}
		for i := range t.terms {
			p.Expect(p.Pos, t.terms[i].desc)
		}
		for i := 0; demands && i < len(t.terms); i++ {
			t.terms[i].demand(p)
		}
		p.Pos = start
		return true
	}
	p.Expect(p.Pos, t.desc)
	for i := range t.terms {
		p.Expect(p.Pos, t.terms[i].desc)
	}
	run := p.Pos - start
	p.Pos = start
	p.SpendN(uint64(t.calls + run))
	return true
}

func (b *Builder) optional(body ir.Node, m state.Matcher, build bool) state.Matcher {
	if build {
		m = singleMatcher(body.Attrs().Shape, m)
	}
	return func(p *state.Parser) (*valueimpl.Node, bool) {
		m0 := p.Mark()
		prevCut := p.Cut
		p.Cut = false
		v, ok := m(p)
		cut := p.Cut
		p.Cut = prevCut
		if ok {
			return v, true
		}
		p.Reset(m0)
		if cut {
			return nil, false
		}
		return nil, true
	}
}

func (b *Builder) and(m state.Matcher, site int) state.Matcher {
	if site == 0 {
		// A lookahead that leaves captures or bindings is no observation (Parser.LookBegin).
		site = -1
	}
	return func(p *state.Parser) (*valueimpl.Node, bool) {
		start, prevCut := p.Pos, p.Cut
		p.Silent++
		p.LookBegin(site)
		_, ok := m(p)
		p.LookEnd(ok)
		p.Silent--
		p.Cut = prevCut
		p.Pos = start
		return nil, ok
	}
}

func (b *Builder) not(m state.Matcher, site int) state.Matcher {
	return func(p *state.Parser) (*valueimpl.Node, bool) {
		m0 := p.Mark()
		prevCut := p.Cut
		p.Silent++
		p.LookBegin(site)
		_, ok := m(p)
		p.LookEnd(ok)
		p.Silent--
		p.Cut = prevCut
		p.Reset(m0)
		return nil, !ok
	}
}

func (b *Builder) atomic(m state.Matcher, build bool) state.Matcher {
	return func(p *state.Parser) (*valueimpl.Node, bool) {
		start := p.Pos
		if _, ok := m(p); !ok {
			return nil, false
		}
		if !build {
			return nil, true
		}
		return p.NewNode(nodes.Data{Kind: valueimpl.MatchKind, Start: int32(start), End: int32(p.Pos), Text: p.Text(start, p.Pos), Terminal: true, Fresh: true}), true
	}
}

// textValue returns the matcher of a text capture's body m, a call of the value-free twin of the rule
// of, whose value is the value of that rule built from the match (state.Parser.TextValue).
func (b *Builder) textValue(of int, m state.Matcher) state.Matcher {
	r := b.rule(of)
	return func(p *state.Parser) (*valueimpl.Node, bool) {
		start := p.Pos
		if _, ok := m(p); !ok {
			return nil, false
		}
		return p.TextValue(r, start), true
	}
}

func (b *Builder) discard(m state.Matcher) state.Matcher {
	return func(p *state.Parser) (*valueimpl.Node, bool) {
		_, ok := m(p)
		return nil, ok
	}
}

func (b *Builder) capture(n *ir.Capture, m state.Matcher, build bool) state.Matcher {
	slot := n.Slot
	if n.Project == "" && !n.Text {
		m = captureMatcher(n.Body.Attrs().Shape, m)
	}
	// A captured sequence carries the captures made inside it (spec/language/actions.md): those whose
	// writes to the frame since the body began the trail still holds, which backtracking inside the
	// body has not undone.
	var slots []int
	var carried *program.Scope
	if n.Project == "" && check.SingleMode(n.Body.Attrs().Shape.Mode) == check.SingleTuple {
		slots = n.Body.Attrs().Eff.Slots
		names := make([]string, len(slots))
		for i, s := range slots {
			names[i] = b.scope.Names[s]
		}
		carried = program.ScopeOf(names)
	}
	return func(p *state.Parser) (*valueimpl.Node, bool) {
		f, trail, start := p.Frame, len(p.Trail), p.Pos
		v, ok := m(p)
		if ok && len(slots) > 0 {
			v = attachMade(p, v, f, trail, slots, carried, start)
		}
		if ok {
			p.SetCapture(slot, v)
		}
		if !build {
			return nil, ok
		}
		return v, ok
	}
}

// attachMade returns v, matched from start, with the captures of the slots of the frame f that the
// writes on the trail from trail made attached, by the names of the scope s. The frame that collects
// them is given back once the value holds them.
func attachMade(p *state.Parser, v *valueimpl.Node, f *state.Frame, trail int, slots []int, s *program.Scope, start int) *valueimpl.Node {
	state.LiveFrame(f)
	top := p.FrameTop()
	made := p.NewFrame(len(slots))
	for _, u := range p.Trail[trail:] {
		if u.F != f {
			continue
		}
		if i := slices.Index(slots, u.Slot); i >= 0 {
			made.Vals[i] = f.Vals[u.Slot]
		}
	}
	v = p.AttachCaptures(v, s, made, start, p.Pos)
	p.RewindFrames(top)
	return v
}

func (b *Builder) cut() state.Matcher {
	return func(p *state.Parser) (*valueimpl.Node, bool) {
		p.Cut = true
		return nil, true
	}
}

func (b *Builder) empty() state.Matcher {
	// _ matches the empty input and has no value.
	return func(p *state.Parser) (*valueimpl.Node, bool) { return nil, true }
}

func (b *Builder) fail() state.Matcher {
	return func(p *state.Parser) (*valueimpl.Node, bool) { return nil, false }
}

func (b *Builder) anchor(kind ir.AnchorKind, desc state.ExpID) state.Matcher {
	switch kind {
	case ir.BeginInput:
		return anchor(func(p *state.Parser) bool { return p.AtInputStart() }, desc)
	case ir.EndInput:
		return anchor(func(p *state.Parser) bool { return p.AtEOF() }, desc)
	case ir.BeginLine:
		return anchor(func(p *state.Parser) bool { return p.AtLineStart() }, desc)
	}
	return anchor(func(p *state.Parser) bool { return p.AtLineEnd() }, desc)
}

func anchor(cond func(p *state.Parser) bool, desc state.ExpID) state.Matcher {
	return func(p *state.Parser) (*valueimpl.Node, bool) {
		if cond(p) {
			return nil, true
		}
		p.Expect(p.Pos, desc)
		return nil, false
	}
}

// single returns a matcher of one character that accept accepts.
func single(build bool, desc state.ExpID, accept func(*state.Parser, rune) bool) state.Matcher {
	return func(p *state.Parser) (*valueimpl.Node, bool) {
		ch, size, ok := p.Peek()
		if !ok || !accept(p, ch) {
			p.Expect(p.Pos, desc)
			return nil, false
		}
		start := p.Pos
		p.Advance(size)
		if !build {
			return nil, true
		}
		return p.NewNode(nodes.Data{Kind: valueimpl.MatchKind, Start: int32(start), End: int32(p.Pos), Text: p.Text(start, p.Pos), Terminal: true, Fresh: true}), true
	}
}

// ScanRepeat advances over the repetition without saving and restoring state per element.
// Expectations are recorded as for a general repetition (once, at the position that did not match
// last).
func (b *Builder) scanRepeat(n *ir.Scan) state.Matcher {
	accept, desc := func(*state.Parser, rune) bool { return true }, program.IDAny
	if n.Class != nil {
		accept, desc = b.accept(n.Class), b.desc(n.Class.Exp)
	}
	min, max, scan := n.Min, n.Max, n.Site
	if scan != 0 && max < 0 {
		return b.scanSite(accept, desc, min, scan)
	}
	return func(p *state.Parser) (*valueimpl.Node, bool) {
		count := 0
		for max < 0 || count < max {
			ch, size, ok := p.Peek()
			if !ok || !accept(p, ch) {
				p.Expect(p.Pos, desc)
				break
			}
			p.Advance(size)
			count++
		}
		return nil, count >= min
	}
}

// scanSite is ScanRepeat for the scan site scan (state/scan_sites.go): a walk that reaches its
// ScanHotSpan-th character looks for the record of its start, if the site is hot, and otherwise
// reports itself to the cold state of the site.
func (b *Builder) scanSite(accept func(*state.Parser, rune) bool, desc state.ExpID, min int, site int) state.Matcher {
	return func(p *state.Parser) (*valueimpl.Node, bool) {
		start, span := p.Pos, p.Tuning().ScanHotSpan()
		count := 0
		for count < span {
			ch, size, ok := p.Peek()
			if !ok || !accept(p, ch) {
				p.Expect(p.Pos, desc)
				return nil, count >= min
			}
			p.Advance(size)
			count++
		}
		hot, hit := p.ScanHot(site), false
		hw0 := p.Hw
		p.Hw = 0
		if hot {
			var rec state.ScanRecord
			if rec, hit = p.ScanLookup(site, start); hit {
				p.ScanJump(rec)
				count = rec.Count()
			}
		}
		for {
			ch, size, ok := p.Peek()
			if !ok || !accept(p, ch) {
				p.Expect(p.Pos, desc)
				break
			}
			p.Advance(size)
			count++
		}
		p.FinishScan(site, start, count, hot, hit, hw0)
		return nil, count >= min
	}
}

// scanSiteList is Repeat for the scan site scan whose walks build a list of the elements (see
// scanSite). The element is a single character, matched by m, so it captures nothing and cuts nothing.
func (b *Builder) scanSiteList(m state.Matcher, elemValue func(*state.Parser, *valueimpl.Node, int) *valueimpl.Node, rs *state.RunSite, min int, build bool, site int) state.Matcher {
	return func(p *state.Parser) (*valueimpl.Node, bool) {
		if rs != nil && p.Runs != nil && p.Silent == 0 {
			return p.ResumeRepeat(rs)
		}
		start, span := p.Pos, p.Tuning().ScanHotSpan()
		base := len(p.KidStack)
		var (
			hot, hit bool
			rec      state.ScanRecord
			hw0      int
		)
		count := 0
		for n := 0; ; n++ {
			if n == span {
				hot = p.ScanHot(site)
				hw0 = p.Hw
				p.Hw = 0
				if hot {
					if rec, hit = p.ScanLookup(site, start); hit {
						p.ScanJump(rec)
						count = rec.Count()
					}
				}
			}
			m0 := p.Mark()
			v, ok := m(p)
			if !ok {
				p.Reset(m0)
				break
			}
			count++
			if build {
				p.KidStack = append(p.KidStack, elemValue(p, v, m0.Pos))
			}
			if p.Pos == m0.Pos {
				break
			}
		}
		if count < min {
			if count >= span {
				p.Hw = max(hw0, p.Hw)
			}
			p.TruncateKids(base)
			return nil, false
		}
		if !build {
			if count >= span {
				p.FinishScan(site, start, count, hot, hit, hw0)
			}
			return nil, true
		}
		if count >= span {
			return p.FinishScanList(site, start, base, count, hot, hit, rec, hw0), true
		}
		nd := nodes.Data{Kind: valueimpl.ListKind, Start: int32(start), End: int32(p.Pos), Fresh: true}
		nd.InitElems(p.Kids(base))
		return p.NewNode(nd), true
	}
}

// SkipRepeat is Repeat for the skip-run site skip, value-free and without a scope, whose walks
// record the rest of them from each position and reuse the records (state/skip_runs.go).
func (b *Builder) skipRepeat(min int, m state.Matcher, skip int) state.Matcher {
	keyEnv := !b.prog.EnvFree(skip)
	return func(p *state.Parser) (*valueimpl.Node, bool) {
		p.SkipBegin(skip, keyEnv)
		count := 0
		for {
			if count >= min && p.SkipHit() {
				break
			}
			p.SkipVisit()
			m0 := p.Mark()
			prevCut := p.Cut
			p.Cut = false
			_, ok := m(p)
			p.Cut = prevCut
			if !ok {
				p.Reset(m0)
				break
			}
			count++
			if p.Pos == m0.Pos {
				// Stop a repetition that consumes no input.
				break
			}
		}
		p.SkipEnd()
		return nil, count >= min
	}
}

// runRepeat is Repeat for the run site run (middleend/corepass/sites.go): the walks of its iterations
// record the rest of them from each position and reuse the records (state/skip_runs.go). The
// iterations have a scope of their own where they capture; build says whether they have values,
// which the walk gathers in a list.
func (b *Builder) runRepeat(min int, m state.Matcher, elemValue func(*state.Parser, *valueimpl.Node, int) *valueimpl.Node, elemScope *program.Scope, ownScope, build bool, run int) state.Matcher {
	keyEnv := !b.prog.EnvFree(run)
	return func(p *state.Parser) (*valueimpl.Node, bool) {
		start := p.Pos
		if build {
			p.SkipBeginList(run, keyEnv)
		} else {
			p.SkipBegin(run, keyEnv)
		}
		count := 0
		for {
			if count >= min && p.SkipHit() {
				break
			}
			p.SkipVisit()
			m0 := p.Mark()
			prevCut, prevFrame := p.Cut, p.Frame
			p.Cut = false
			var f *state.Frame
			if ownScope {
				f = p.ScopeFrame(elemScope)
				p.Frame = f
			}
			v, ok := m(p)
			p.Cut, p.Frame = prevCut, prevFrame
			if !ok {
				p.Reset(m0)
				break
			}
			if build {
				v = elemValue(p, v, m0.Pos)
				if ownScope {
					v = p.AttachCaptures(v, elemScope, f, m0.Pos, p.Pos)
				}
				p.SkipValue(v)
			}
			count++
			if p.Pos == m0.Pos {
				// Stop a repetition that consumes no input.
				break
			}
		}
		if count < min {
			p.SkipEndList(start, false)
			return nil, false
		}
		v := p.SkipEndList(start, build)
		return v, true
	}
}

func (b *Builder) repeat(n *ir.Repeat, m state.Matcher, elemScope *program.Scope, ownScope, build, stream bool) state.Matcher {
	min, max, site, shiftable, in, run := n.Min, n.Max, n.Resume, n.Shiftable, b.cur, n.Run
	// A repetition that delivers stream elements is no scan site; one that builds values uses the
	// site's second number.
	scan := 0
	if !stream && n.ScanSite != 0 {
		scan = n.ScanSite
		if build {
			scan++
		}
	}
	elemValue := scopeValueOf(n.Body.Attrs().Shape)
	// A run site walks as a plain repetition until its walks overlap, and keeps records after.
	var hot state.Matcher
	if run != 0 {
		hot = b.runRepeat(min, m, elemValue, elemScope, ownScope, build, run)
	}
	var rs *state.RunSite
	if site != 0 {
		rs = &state.RunSite{Id: site, M: m, Scope: elemScope, OwnScope: ownScope, Build: build, Min: min, Max: max, Shiftable: shiftable, Value: elemValue}
	}
	inID, inRec := in.ID, in.Rec
	if scan != 0 && !stream && !ownScope && max < 0 && run == 0 {
		return b.scanSiteList(m, elemValue, rs, min, build, scan)
	}
	return func(p *state.Parser) (*valueimpl.Node, bool) {
		if rs != nil && p.Runs != nil && p.Silent == 0 {
			return p.ResumeRepeat(rs)
		}
		if run != 0 && p.RunHot(run) {
			return hot(p)
		}
		start := p.Pos
		base := len(p.KidStack) // collect the element values
		if stream && p.StreamsIn(inID, inRec) {
			p.MarkStreamFrames()
			if state.StreamPrefixIsolation {
				p.StartStreamChunks()
			}
		}
		count := 0
		for n := 0; max < 0 || n < max; n++ {
			m0 := p.Mark()
			prevCut, prevFrame := p.Cut, p.Frame
			p.Cut = false
			var f *state.Frame
			if ownScope {
				f = p.ScopeFrame(elemScope)
				p.Frame = f
			}
			v, ok := m(p)
			cut := p.Cut
			p.Cut, p.Frame = prevCut, prevFrame
			if !ok {
				p.Reset(m0)
				if cut {
					p.TruncateKids(base)
					return nil, false
				}
				break
			}
			if build {
				v = elemValue(p, v, m0.Pos)
				if ownScope {
					v = p.AttachCaptures(v, elemScope, f, m0.Pos, p.Pos)
				}
			}
			count++
			if stream && p.StreamsIn(inID, inRec) {
				// Elements of the start rule's #stream are passed on without being retained, and committed.
				p.EmitStream(v, p.Pos)
				if p.Pos == m0.Pos {
					break
				}
				continue
			}
			if build {
				p.KidStack = append(p.KidStack, v)
			}
			if p.Pos == m0.Pos {
				// Stop a repetition that consumes no input.
				break
			}
		}
		if count < min {
			p.TruncateKids(base)
			return nil, false
		}
		if run != 0 && p.Pos-start >= p.Tuning().RunHotSpan() {
			p.RunWalked(run, start)
		}
		if !build {
			return nil, true
		}
		nd := nodes.Data{Kind: valueimpl.ListKind, Start: int32(start), End: int32(p.Pos), Fresh: true}
		nd.InitElems(p.Kids(base))
		return p.NewNode(nd), true
	}
}

// ProjectRepeat gathers the values of a capture of the elements of the projected repetition rep,
// which share one capture frame: nothing refers to an element's frame once its value is taken. A
// Document parse resumes it (rep.Resume) as it does the repetition as written, keeping the
// projected values in its run.
func (b *Builder) projectRepeat(rep *ir.Repeat, m state.Matcher, slot, n int) state.Matcher {
	min, max := rep.Min, rep.Max
	var rs *state.RunSite
	if rep.Resume != 0 {
		rs = &state.RunSite{Id: rep.Resume, M: m, Build: true, Min: min, Max: max, Shiftable: rep.Shiftable, Projected: true, Frame: n, Field: slot}
	}
	return func(p *state.Parser) (*valueimpl.Node, bool) {
		if rs != nil && p.Runs != nil && p.Silent == 0 {
			return p.ResumeRepeat(rs)
		}
		start := p.Pos
		base := len(p.KidStack)
		f := p.NewFrame(n)
		count := 0
		for i := 0; max < 0 || i < max; i++ {
			state.LiveFrame(f)
			clear(f.Vals)
			m0 := p.Mark()
			prevCut, prevFrame := p.Cut, p.Frame
			p.Cut, p.Frame = false, f
			_, ok := m(p)
			cut := p.Cut
			p.Cut, p.Frame = prevCut, prevFrame
			if !ok {
				p.Reset(m0)
				if cut {
					p.TruncateKids(base)
					return nil, false
				}
				break
			}
			count++
			p.KidStack = append(p.KidStack, f.Vals[slot])
			if p.Pos == m0.Pos {
				break
			}
		}
		if count < min {
			p.TruncateKids(base)
			return nil, false
		}
		nd := nodes.Data{Kind: valueimpl.ListKind, Start: int32(start), End: int32(p.Pos), Fresh: true}
		nd.InitElems(p.Kids(base))
		return p.NewNode(nd), true
	}
}

func (b *Builder) recover(body ir.Node, m, skip state.Matcher, build bool) state.Matcher {
	if build {
		m = captureMatcher(body.Attrs().Shape, m)
	}
	return recoverAttr(m, skip, build)
}

func errorAttr(m state.Matcher, msg state.ExpID) state.Matcher {
	return func(p *state.Parser) (*valueimpl.Node, bool) {
		v, ok, far, expected := state.Tracked(p, m)
		if ok {
			p.MergeExpected(far, expected)
			return v, true
		}
		p.Expect(far, msg)
		return nil, false
	}
}

// diagnosticAttr names ordinary expectations of a failure at the expression boundary.
// Explicit messages and the tracked failure position remain unchanged.
func diagnosticAttr(m state.Matcher, name state.ExpID) state.Matcher {
	return func(p *state.Parser) (*valueimpl.Node, bool) {
		v, ok, far, expected := state.Tracked(p, m)
		if ok {
			p.MergeExpected(far, expected)
			return v, true
		}
		p.MergeExpected(far, state.RenamedExpected(p, expected, name))
		return nil, false
	}
}

// recoverAttr records an error when the expression fails, skips the input matched by skip, and
// returns an Error node. If skip fails or skips no characters, it fails without recovering.
func recoverAttr(m, skip state.Matcher, build bool) state.Matcher {
	return func(p *state.Parser) (*valueimpl.Node, bool) {
		m0 := p.Mark()
		v, ok, far, expected := state.Tracked(p, m)
		if ok {
			p.MergeExpected(far, expected)
			return v, true
		}
		expected = p.Keep(expected) // keep them while skip runs
		p.Reset(m0)
		if _, ok := skip(p); !ok || p.Pos == m0.Pos {
			p.Reset(m0)
			p.MergeExpected(far, expected)
			return nil, false
		}
		e := p.RecoveryError(far, expected)
		p.PushRecovered(e)
		if !build {
			return nil, true
		}
		return p.NewNode(nodes.Data{Kind: valueimpl.ErrorKind, Start: int32(m0.Pos), End: int32(p.Pos), Fields: valueimpl.Fields{{Name: "message", Value: p.RecoveryErrorText(e)}}, Fresh: true, Terminal: true}), true
	}
}

// singleMatcher returns a matcher of the value of e where it takes one element (an alternative or
// the operand of ?), from the building matcher m of e. Without a value the result is nil.
// shaper returns the runtime's shaper of a value of the shape s.
func shaper(s ir.Shape) check.Shaper {
	return check.Shaper{Elems: s.Elems, Shared: s.Shared, K: s.K}
}

func singleMatcher(s ir.Shape, m state.Matcher) state.Matcher {
	mode, sh := check.SingleMode(s.Mode), shaper(s)
	if mode == check.SinglePass && !sh.Elems {
		return m
	}
	return func(p *state.Parser) (*valueimpl.Node, bool) {
		start := p.Pos
		v, ok := m(p)
		if !ok {
			return nil, false
		}
		v, _ = state.ShapeSingle(p, sh, mode, v, start)
		return v, true
	}
}

func captureMatcher(s ir.Shape, m state.Matcher) state.Matcher {
	mode, sh := check.SingleMode(s.Mode), shaper(s)
	if mode == check.SinglePass && !sh.Elems {
		return m
	}
	return func(p *state.Parser) (*valueimpl.Node, bool) {
		start := p.Pos
		v, ok := m(p)
		if !ok {
			return nil, false
		}
		if v, ok = state.ShapeSingle(p, sh, mode, v, start); !ok {
			v = p.NewNode(nodes.Data{Kind: valueimpl.SeqKind, Start: int32(start), End: int32(p.Pos), Fresh: true})
		}
		return v, true
	}
}

func scopeValueOf(s ir.Shape) func(p *state.Parser, v *valueimpl.Node, start int) *valueimpl.Node {
	sh := shaper(s)
	if s.Tuple {
		return func(p *state.Parser, v *valueimpl.Node, start int) *valueimpl.Node {
			return state.ShapeTuple(p, sh, v, start)
		}
	}
	return func(p *state.Parser, v *valueimpl.Node, _ int) *valueimpl.Node {
		if x, ok := sh.OneFlat(v); ok {
			return x
		}
		return sh.One(v, p.Shift)
	}
}

// foldedRunes returns rs with state.FoldASCIIRune applied to each rune.
func foldedRunes(rs []rune) []rune {
	out := make([]rune, len(rs))
	for i, r := range rs {
		out[i] = state.FoldASCIIRune(r)
	}
	return out
}

// hasMissing reports whether the node n contains a #missing literal.
func hasMissing(n ir.Node) bool {
	found := false
	ir.Walk(n, func(n ir.Node) {
		if _, ok := n.(*ir.Missing); ok {
			found = true
		}
	})
	return found
}
