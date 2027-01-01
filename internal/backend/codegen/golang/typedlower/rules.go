package typedlower

import (
	"fmt"
	"maps"
	"slices"
	"strconv"

	"syntaxir.dev/sxir/internal/ir/code"
	"syntaxir.dev/sxir/internal/ir/code/action"
	"syntaxir.dev/sxir/internal/ir/code/exec/prim"
	"syntaxir.dev/sxir/internal/ir/code/tval"
	"syntaxir.dev/sxir/internal/ir/core"
	"syntaxir.dev/sxir/internal/middleend/flowlower/lowerdata"
	"syntaxir.dev/sxir/internal/middleend/flowplan/plandata"
	"syntaxir.dev/sxir/internal/pass"
	"syntaxir.dev/sxir/internal/pass/pipe"
)

// PassRules is the name of the step typed-rules, and the other names are its counters: the rules that
// return a value of their static type, the registers of static types, the calls of tval.box and
// tval.unbox, the rules that gather the elements of lists on scratch stacks, those that return the range of the
// elements of their list there, the rules of string node types that return offsets, the held joins, and the
// captures of terminals, classes and #atomic expressions that keep the offsets of their matches. Operators Rules are
// among the first: their functions of their own hold their values in registers of the static type.
const (
	PassRules          = "typed-rules"
	CounterRules       = "rules"
	CounterRegisters   = "registers"
	CounterBoxes       = "boxes"
	CounterUnboxes     = "unboxes"
	CounterGathered    = "gathered"
	CounterListRules   = "list-rules"
	CounterStringRules = "string-rules"
	CounterHeldJoins   = "held-joins"
	CounterCaptures    = "string-captures"
	CounterOperators   = "operators-rules"
)

// Rules returns the step typed-rules, which runs after the step named after on a table at the Exec stage.
// In the typed table, a flat rule whose value has a static type returns it in that type if its body ends
// by evaluating an action that has a typed function (Actions), or by passing on the value of a register
// of such a type. A local that only values of one static type reach holds them in that type. Every other
// place takes the value of the runtime (tval.box), and a typed place that only such a value reaches takes
// tval.unbox. The step verifies the table that it made in every build (plandata.ExecTable), and the build fails
// where the verifier does. spanless names the parameter that leaves structs without ranges.
func Rules(after, spanless string) *pipe.Pass[*plandata.Table[code.Exec], *plandata.Table[code.Exec]] {
	return pipe.New(pipe.Def[*plandata.Table[code.Exec], *plandata.Table[code.Exec]]{
		Decl: pipe.Decl{Name: PassRules, Required: true, After: []string{after},
			Params: []string{TypedLowering, spanless}, Patterns: []string{TypedLowering},
			Counters:   []string{CounterRules, CounterRegisters, CounterBoxes, CounterUnboxes, CounterGathered, CounterListRules, CounterStringRules, CounterHeldJoins, CounterCaptures, CounterOperators},
			Obligation: "Every rule returns the value that it returned, in the form of its static type where its signature has one, after the same events."},
		In: plandata.ExecTable, Out: plandata.ExecTable,
		Run: func(c *pipe.Ctx[*plandata.Table[code.Exec]], t *plandata.Table[code.Exec]) (*plandata.Table[code.Exec], pass.PreservedSet, error) {
			if c.Value(TypedLowering) == 0 || !eligible(t) {
				return t, pass.PreserveAll(), nil
			}
			n, err := lower(t, c.Value(spanless) != 0, func(rule string) bool { return c.Allow(TypedLowering, RuleSite(rule)) })
			if err != nil || n.rules == 0 {
				return t, pass.PreserveAll(), err
			}
			// No other check of an ordinary build sees the registers, the calls and the scratch stacks of the table: the
			// pipeline verifies a table only after an optional pass. A wrong one would read elements that a cut dropped.
			if err := plandata.ExecTable.Verify(t); err != nil {
				return t, pass.PreserveNone(), fmt.Errorf("the lowered table does not hold its own conditions: %w", err)
			}
			c.Count(CounterRules, n.rules)
			c.Count(CounterOperators, n.operators)
			c.Count(CounterRegisters, n.registers)
			c.Count(CounterBoxes, n.boxes)
			c.Count(CounterUnboxes, n.unboxes)
			c.Count(CounterGathered, n.gathered)
			c.Count(CounterListRules, n.lists)
			c.Count(CounterStringRules, n.strings)
			c.Count(CounterHeldJoins, n.held)
			c.Count(CounterCaptures, n.captures)
			return t, pass.PreserveNone(), nil
		},
	})
}

// lower lowers the table t, for the rules that allow allows, and returns what it counted. It lowers a copy of
// the module, which replaces the module only if a rule returns a value of its static type. It starts with every
// join in the form of its values, and starts again from the module as it was while the lowering leaves a reason
// to change it:
//
//   - A join that holds a string node type is the static type of no rule where a register of it would be boxed for
//     the runtime, which cannot read a published string node that the join may hold (Representation Selection
//     rule 1).
//   - A join of whose values a function may drop one (dropped) is held: its registers hold the offsets of the
//     matches of string nodes, of which nodes are made where a store or a box reads them (Representation
//     Selection rule 3). So is the join of an Operators Rule that would hold its values in registers of it
//     (operators), whose functions drop them.
func lower(t *plandata.Table[code.Exec], spanless bool, allow func(rule string) bool) (counts, error) {
	m := t.Module.Module()
	unread, held := map[string]bool{}, map[string]bool{}
	// The pass may ask about a site once: each run after the first takes the answers of the first.
	answers := map[string]bool{}
	allow = func(ask func(string) bool) func(string) bool {
		return func(rule string) bool {
			a, ok := answers[rule]
			if !ok {
				a = ask(rule)
				answers[rule] = a
			}
			return a
		}
	}(allow)
	for {
		l := &lowering{t: t, m: m.Clone(), spanless: spanless, unread: unread, held: held}
		n, err := l.run(allow)
		if err != nil || n.rules == 0 {
			return n, err
		}
		boxed, drops := nodeBoxes(l.m), map[string]bool(nil)
		if holdJoins {
			drops = l.dropped()
			maps.Copy(drops, l.hold)
		}
		if len(boxed) == 0 && len(drops) == 0 {
			*m = *l.m
			return n, nil
		}
		for name := range boxed {
			if unread[name] {
				return counts{}, fmt.Errorf("internal error: a register of %s, which no rule returns, is boxed", name)
			}
			unread[name] = true
		}
		for name := range drops {
			if held[name] {
				return counts{}, fmt.Errorf("internal error: a value of the held join %s is dropped in the form of its values", name)
			}
			held[name] = true
		}
	}
}

// holdJoins says whether the lowering holds the joins of which a function may drop a value. Only tests turn it off,
// to compare the lowering with one that holds no join.
var holdJoins = true

// eligible reports whether the step lowers the table t: a typed table with typed action functions, outside
// tables that keep the values of their calls for a later parse (Options.Resume; Documents parse with the Node
// table, so no typed table does) and the insertion program, whose values may be a missing token. A traced table
// records the examined input as a Document parse does (Options.Document), but keeps no runs or values
// (Options.Resume), so it is lowered as the table that it is a copy of.
func eligible(t *plandata.Table[code.Exec]) bool {
	return t.Plan != nil && t.Plan.Typed && t.IR != nil && !t.IR.Opts.Resume && !t.IR.Opts.Inserts && !t.IR.Opts.Suspend &&
		t.IR.Actions.Module() != nil && slices.Contains(t.IR.Actions.Module().Dialects, tval.Dialect)
}

// counts are the counters of a run.
type counts struct{ rules, registers, boxes, unboxes, gathered, lists, strings, held, captures, operators int }

// lowering is one run of typed-rules on a table.
type lowering struct {
	t        *plandata.Table[code.Exec]
	m        *code.Module
	spanless bool
	// typed holds the rules that return a value of their static type, by ID.
	typed map[int]*typedRule
	// variants holds the typed functions of the action sites that take values, and lists those that take elements
	// from scratch stacks.
	variants, lists map[int]*code.Func
	// lines holds the operand lines of the Operators Rules whose functions hold the values of the rule in registers
	// of its static type (operators), by their functions: each returns its value in that type.
	lines map[*code.Func]*typedRule
	// hold holds the joins that an Operators Rule would be typed with if their registers held offsets (operators).
	hold map[string]bool
	// listRules holds the rules that leave the elements of their list on a scratch stack (listRule), by ID.
	listRules map[int]*typedRule
	// committed holds the rules whose calls may reach a commit point (commits), by ID.
	committed map[int]bool
	// unread holds the joins of string node types that no rule returns, since a box would read them, and held
	// those whose registers hold offsets (lower).
	unread, held map[string]bool
	// captures counts the captures that keep the offsets of their matches (rewriter.list).
	captures int
}

// typedRule is a rule that returns a value of its static type.
type typedRule struct {
	// f is the function of the rule's body, or of an operand line of an Operators Rule (lowering.lines); nil for
	// a typed Operators Rule, whose body the functions of the rule's own run (operators).
	f *code.Func
	// static is the static type, and end the form of the end of the body.
	static *code.StaticType
	end    ending
	// lists is the function of the action that takes the elements of lists from scratch stacks, or nil. If the
	// rule gathers them there (gather), parts holds the locals of the ranges by their captures, scratch is the local
	// of the storage, and cuts are the statements after the end that drop the elements.
	lists   *code.Func
	parts   map[string]string
	scratch string
	cuts    []code.Stmt
	// list reports a list rule: static is the type of the list, and the rule returns the range of its elements.
	list bool
}

// ending is the end of the body of a flat rule that gives the value: the statements from at, which
// evaluate an action whose typed function is action, or pass on the value of the local pass.
type ending struct {
	at     int
	action *code.Func
	eval   *code.Call
	// drop is the statement that drops the structs that the action created, or nil.
	drop code.Stmt
	pass string
	// match is the local of the position at which the body of a rule of a string node type was entered, whose
	// value is the match of the body (matchEnd).
	match string
}

// run lowers the table, for the rules that allow allows, and returns what it counted. It changes nothing
// if no rule returns a static value.
func (l *lowering) run(allow func(rule string) bool) (counts, error) {
	act := l.t.IR.Actions.Module()
	for _, s := range act.Statics {
		x := *s
		x.Fields = slices.Clone(s.Fields)
		for i, f := range x.Fields {
			if f.Type.Kind == code.KHandle {
				x.Fields[i].Type = code.THandle(prim.TValue)
			}
		}
		if s.Elem.Kind == code.KHandle {
			x.Elem = code.THandle(prim.TValue)
		}
		x.Held = l.held[x.Name]
		l.m.Statics = append(slices.Clip(l.m.Statics), &x)
	}
	for _, f := range l.m.Funcs {
		unsetSaves(f)
	}
	l.candidates(act, allow)
	l.operators(allow)
	for l.settle() {
	}
	if len(l.typed) == 0 {
		l.m.Statics = nil
		return counts{}, nil
	}
	l.m.Ops = slices.Clone(l.m.Ops)
	for i, o := range l.m.Ops {
		if o.Name == prim.OpCallRule {
			l.m.Ops[i] = tval.CallRule(o)
		}
	}
	l.m.Dialects = append(slices.Clone(l.m.Dialects), tval.Dialect)
	slices.Sort(l.m.Dialects)
	tval.Declare(l.m, prim.TValue, prim.TCtx)
	byFunc := map[*code.Func]*typedRule{}
	for _, r := range l.typed {
		if r.f != nil {
			byFunc[r.f] = r
		}
	}
	for f, r := range l.lines {
		byFunc[f] = r
	}
	plans := l.settleLists()
	for _, r := range l.listRules {
		byFunc[r.f] = r
	}
	for r, w := range plans {
		w.commit(r)
	}
	for _, f := range l.m.Funcs {
		if err := l.rewrite(f, byFunc[f]); err != nil {
			return counts{}, err
		}
	}
	n := l.count()
	n.gathered, n.lists = len(plans)-len(l.listRules), len(l.listRules)
	return n, nil
}

// candidates sets the typed rules to every flat rule that has the end of one, whose calls all have the
// shape of a call that leaves where it fails, and which allow allows.
func (l *lowering) candidates(act *code.Module, allow func(rule string) bool) {
	l.typed, l.listRules = map[int]*typedRule{}, map[int]*typedRule{}
	_, _, l.variants = action.SiteFuncs(act)
	l.lists = action.ListFuncs(act)
	for i, s := range l.t.Plan.Funcs {
		if s.Form != lowerdata.Flat || s.Key != (plandata.Key{Use: plandata.RuleBody, Rule: s.Key.Rule}) {
			continue
		}
		r := l.t.IR.M.Rules[s.Key.Rule]
		static := l.m.Static(r.Static)
		if static != nil && l.unread[static.Name] {
			continue
		}
		f := l.m.Funcs[i]
		a := prim.AttrsOf(f)
		if a == nil || a.Frame || a.Resumable || r.Policy.Leader || r.Policy.NoValue {
			continue
		}
		if _, ok := r.Body.(*core.OperatorsRule); ok {
			continue
		}
		if static != nil && static.String {
			if t := l.stringRule(r, static, f, a); t != nil {
				l.typed[s.Key.Rule] = t
			}
			continue
		}
		if static != nil && l.m.Offsets(static.Name) && !l.holdsOffsets(f) {
			continue // a join of the offsets form, which f may not hold (Representation Selection rule 2)
		}
		if static == nil {
			if t := l.listRule(s.Key.Rule, f); t != nil {
				l.listRules[s.Key.Rule] = t
			}
			continue
		}
		if end, ok := endOf(f, a, l.variants); ok && (end.action == nil || action.SiteOf(end.action).Static == static.Name) {
			t := &typedRule{f: f, static: static, end: end}
			if end.action != nil {
				t.lists = l.lists[action.SiteOf(end.action).Site]
			}
			l.typed[s.Key.Rule] = t
		}
	}
	for _, f := range l.m.Funcs {
		for _, r := range loose(f) {
			delete(l.typed, r)
			delete(l.listRules, r)
		}
	}
	for i := range l.t.IR.M.Rules {
		if (l.typed[i] != nil || l.listRules[i] != nil) && !allow(l.t.IR.M.Rules[i].Name) {
			delete(l.typed, i)
			delete(l.listRules, i)
		}
	}
}

// settle drops the typed rules that pass on a local which the typed rules do not give a static type that
// the rule's type holds, and reports whether it dropped one.
func (l *lowering) settle() bool {
	dropped := false
	for id, r := range l.typed {
		if r.end.pass == "" {
			continue
		}
		t := l.m.Static(l.locals(r.f, r)[r.end.pass])
		if t == nil || !r.static.Holds(t) {
			delete(l.typed, id)
			dropped = true
		}
	}
	return dropped
}

// endOf returns the end of the body of the flat rule f that gives the rule's value, which must be the
// only place that assigns it, given the typed functions of the action sites.
func endOf(f *code.Func, a *prim.Attrs, variants map[int]*code.Func) (ending, bool) {
	stmts := f.Body.Stmts
	assigned := 0
	code.Walk(f.Body, func(s code.Stmt) {
		if set, ok := s.(*code.Set); ok {
			for _, d := range set.Dst {
				if !d.Reg && d.Name == a.Result {
					assigned++
				}
			}
		}
	}, nil)
	for at := len(stmts) - 1; at >= 0 && at >= len(stmts)-4; at-- {
		rest := stmts[at+1:]
		if x := assignedLocal(stmts[at], a.Result); x != nil {
			// The value of the rule is that of its body.
			if len(rest) != 1 || assigned != 1 {
				return ending{}, false
			}
			if d := doneCall(rest[0]); d == nil || d.Callee != prim.OpUnfresh {
				return ending{}, false
			}
			return ending{at: at, pass: x.Name}, true
		}
		c := assignedCall(stmts[at], a.Result)
		if c == nil {
			continue
		}
		switch c.Callee {
		case prim.OpEval:
			end := ending{at: at, eval: c, action: variants[c.Imm.(prim.Action).Action]}
			if at < 2 || end.action == nil || len(rest) > 1 {
				return ending{}, false
			}
			use, where := assignedCall(stmts[at-2], a.Ctx), doneCall(stmts[at-1])
			if use == nil || use.Callee != prim.OpUseCtx || where == nil || where.Callee != prim.OpSetWhere {
				return ending{}, false
			}
			want := 1
			if len(rest) == 1 {
				if fin := assignedCall(rest[0], a.Result); fin != nil && fin.Callee == prim.OpCtxFinish {
					// The finish of a value that the action only passes on does nothing to a struct.
					if tval.ReadsContext(end.action) {
						return ending{}, false
					}
					want = 2
				} else if d := doneCall(rest[0]); d != nil && d.Callee == prim.OpDropCreated {
					end.drop = rest[0]
				} else {
					return ending{}, false
				}
			}
			end.at = at - 2
			return end, assigned == want
		}
	}
	return ending{}, false
}

// assignedCall returns the call whose one result the statement s assigns to the local name, or nil.
func assignedCall(s code.Stmt, name string) *code.Call {
	c, _ := assignedValue(s, name).(*code.Call)
	return c
}

// assignedLocal returns the local whose value the statement s assigns to the local name, or nil.
func assignedLocal(s code.Stmt, name string) *code.Local {
	x, _ := assignedValue(s, name).(*code.Local)
	return x
}

// assignedValue returns the one value that the statement s assigns to the local name alone, or nil.
func assignedValue(s code.Stmt, name string) code.Expr {
	set, ok := s.(*code.Set)
	if !ok || len(set.Dst) != 1 || len(set.Values) != 1 || set.Dst[0].Reg || set.Dst[0].Name != name {
		return nil
	}
	return set.Values[0]
}

// doneCall returns the call that the statement s makes for its effects, or nil.
func doneCall(s code.Stmt) *code.Call {
	if d, ok := s.(*code.Do); ok {
		return d.Call
	}
	return nil
}

// ruleCall returns the call of a rule whose results the assignment s takes, or nil.
func ruleCall(s *code.Set) *code.Call {
	if s == nil || len(s.Values) != 1 || len(s.Dst) != 2 {
		return nil
	}
	if c, ok := s.Values[0].(*code.Call); ok && c.Callee == prim.OpCallRule {
		return c
	}
	return nil
}

// checked returns the call of a rule that the branch s makes and leaves the code after it where the call
// fails: if x, ok = call; !ok { ... leave }. Otherwise it returns nil.
func checked(s *code.If) *code.Call {
	c := ruleCall(s.Init)
	if c == nil || s.Else != nil || s.Then == nil || len(s.Then.Stmts) == 0 || s.Init.Dst[0].Reg {
		return nil
	}
	not, ok := s.Cond.(*code.Unary)
	if !ok || not.Op != "!" {
		return nil
	}
	if v, ok := not.X.(*code.Local); !ok || v.Name != s.Init.Dst[1].Name {
		return nil
	}
	switch s.Then.Stmts[len(s.Then.Stmts)-1].(type) {
	case *code.Exit, *code.Break, *code.Continue, *code.Return:
		return c
	}
	return nil
}

// loose returns the rules that f calls for their value other than as checked does.
func loose(f *code.Func) []int {
	ok := map[*code.Call]bool{}
	code.Walk(f.Body, func(s code.Stmt) {
		switch s := s.(type) {
		case *code.If:
			if c := checked(s); c != nil {
				ok[c] = true
			}
		case *code.Set:
			if c := ruleCall(s); c != nil && s.Dst[0].Name == "" {
				ok[c] = true
			}
		}
	}, nil)
	var out []int
	code.Walk(f.Body, nil, func(e code.Expr) {
		if c, isCall := e.(*code.Call); isCall && c.Callee == prim.OpCallRule && !ok[c] {
			out = append(out, c.Imm.(prim.RuleCall).Rule)
		}
	})
	return out
}

// callType returns the name of the static type that the rule call c returns, or "".
func (l *lowering) callType(c *code.Call) string {
	if r := l.typed[c.Imm.(prim.RuleCall).Rule]; r != nil {
		return r.static.Name
	}
	return ""
}

// locals returns the static types of the locals of f, whose typed rule is r or nil: those of the value
// locals that only values of static types reach, in the one type they have or in the type of r where that
// holds each of them, and which are assigned on every way to each of their reads.
func (l *lowering) locals(f *code.Func, r *typedRule) map[string]string {
	const dynamic = "\x00"
	a := prim.AttrsOf(f)
	if a == nil {
		return nil
	}
	types := map[string]string{}
	candidate := map[string]bool{}
	for _, p := range f.Locals {
		if p.Type == code.THandle(prim.TValue) && p.Name != a.Result && slices.Contains(a.Vars, p.Name) {
			candidate[p.Name] = true
		}
	}
	meet := func(name, t string) bool {
		old, seen := types[name]
		switch {
		case !seen || old == t:
		case old == dynamic:
			return false
		case t != dynamic && r != nil && !r.list && r.static.Holds(l.m.Static(old)) && r.static.Holds(l.m.Static(t)):
			t = r.static.Name
		default:
			t = dynamic
		}
		types[name] = t
		return !seen || old != t
	}
	// A capture of a terminal, a class or an #atomic expression is a node of the plain string node type, which a
	// local holds as the offsets of its match where the function may hold offsets (Representation Selection
	// rules 2 and 3).
	plain := l.m.Static(core.PlainString) != nil && l.holdsOffsets(f)
	sources := func() {
		for changed := true; changed; {
			changed = false
			code.Walk(f.Body, func(s code.Stmt) {
				set, ok := s.(*code.Set)
				if !ok {
					return
				}
				c := ruleCall(set)
				for i, d := range set.Dst {
					if d.Reg || !candidate[d.Name] {
						continue
					}
					t := dynamic
					switch {
					case c != nil && i == 0:
						if s := l.callType(c); s != "" {
							t = s
						}
					case i == 0 && plain && capturedMatch(set) != nil:
						t = core.PlainString
					case len(set.Dst) == 1 && isNull(set.Values[0]):
						continue
					case len(set.Values) == len(set.Dst):
						if x, ok := set.Values[i].(*code.Local); ok && candidate[x.Name] {
							from, seen := types[x.Name]
							if !seen {
								continue
							}
							t = from
						}
					}
					changed = meet(d.Name, t) || changed
				}
			}, nil)
		}
	}
	for {
		sources()
		typed := map[string]bool{}
		for name, t := range types {
			if t != dynamic {
				typed[name] = true
			}
		}
		drop := unassigned(f, typed)
		// A local keeps the offsets of a string node, also in a join, only if its one read stores the value, where
		// the node is made. Any other local holds the value of the runtime, made where the local is assigned, so
		// that each of its reads reads one value (Representation Selection rule 3).
		for name := range typed {
			if t := types[name]; l.m.Offsets(t) && (!l.storedOnce(f, r, name, t) || l.commits(f)) {
				drop[name] = true
			}
		}
		// The match cell of a capture is fresh, as the runtime makes it, but the cell that a box makes of offsets is
		// that of a rule's value, which the rule's end has made not fresh. A local of the plain string node type
		// that a local of the runtime copies keeps the value of the runtime, so that no box makes one.
		code.Walk(f.Body, func(s code.Stmt) {
			set, ok := s.(*code.Set)
			if !ok || len(set.Values) != len(set.Dst) {
				return
			}
			for i, d := range set.Dst {
				if x, ok := set.Values[i].(*code.Local); ok && types[x.Name] == core.PlainString && (d.Reg || !typed[d.Name]) {
					drop[x.Name] = true
				}
			}
		}, nil)
		if len(drop) == 0 {
			break
		}
		// A read that a path without an assignment reaches reads null, which no static type has.
		for name := range drop {
			types[name] = dynamic
		}
	}
	for name, t := range types {
		if t == dynamic {
			delete(types, name)
		}
	}
	return types
}

// isNull reports whether e is the null value.
func isNull(e code.Expr) bool {
	c, ok := e.(*code.Const)
	return ok && c.Value == nil && c.Type.Kind == code.KHandle
}

// rewriter rewrites one function with the static types of its locals.
type rewriter struct {
	l     *lowering
	f     *code.Func
	a     *prim.Attrs
	types map[string]string
	next  int
	// typed holds the reads of typed locals that take the static value; every other read is boxed.
	typed map[*code.Local]bool
	// unwritten holds the locals of values of the runtime that a read may reach after a failed call of a typed rule
	// into them (unwritten).
	unwritten map[string]bool
}

// rewrite gives the calls, the locals and the end of f their static types, where r is the typed rule of
// f or nil.
func (l *lowering) rewrite(f *code.Func, r *typedRule) error {
	a := prim.AttrsOf(f)
	if a == nil {
		return nil
	}
	w := &rewriter{l: l, f: f, a: a, types: l.locals(f, r), typed: map[*code.Local]bool{}}
	dynamic := map[string]bool{}
	for _, p := range f.Locals {
		if p.Type == code.THandle(prim.TValue) && w.types[p.Name] == "" {
			dynamic[p.Name] = true
		}
	}
	w.unwritten = unwritten(f, dynamic, func(c *code.Call) bool { return l.callType(c) != "" })
	for i, p := range f.Locals {
		if t := w.types[p.Name]; t != "" {
			f.Locals[i].Type = l.register(t)
		} else if r != nil && p.Name == a.Result {
			f.Locals[i].Type = l.register(r.static.Name)
			if r.list {
				f.Locals[i].Type = code.TRange(r.static.Name)
			}
		}
	}
	if r != nil && r.end.match != "" {
		w.strEnd(r)
	} else if r != nil {
		if err := w.end(r); err != nil {
			return err
		}
	}
	code.EachList(f.Body, w.list)
	code.RewriteExprs(f.Body, func(e code.Expr) code.Expr {
		if x, ok := e.(*code.Local); ok && w.types[x.Name] != "" && !w.typed[x] {
			w.typed[x] = true
			return code.C(tval.OpBox, x)
		}
		return e
	})
	return nil
}

// end rewrites the end of the body of the typed rule r.
func (w *rewriter) end(r *typedRule) error {
	if r.list && r.end.action == nil {
		return nil // gather made the end
	}
	stmts := w.f.Body.Stmts[:r.end.at:r.end.at]
	if r.end.pass != "" {
		w.f.Body.Stmts = append(stmts, code.Assign(w.a.Result, w.convert(code.L(r.end.pass), w.types[r.end.pass], r.static.Name)))
		return nil
	}
	act := r.end.eval.Imm.(prim.Action)
	ctx, start := code.Null(code.THandle(prim.TCtx)), code.Expr(code.Int(0))
	if tval.ReadsContext(r.end.action) {
		stmts = append(stmts, w.f.Body.Stmts[r.end.at], w.f.Body.Stmts[r.end.at+1])
		ctx = code.L(w.a.Ctx)
	} else if !w.l.spanless && tval.Makes(r.end.action) {
		start = code.L(w.a.Start)
	}
	reads := tval.Captures(r.end.action)
	args := []code.Expr{ctx, start}
	caps := r.end.eval.Args[1:]
	if len(caps) != len(act.Names) {
		return fmt.Errorf("internal error: %s: %d captures for the %d names of its action", w.f.Name, len(caps), len(act.Names))
	}
	types := make([]string, len(caps))
	for i, x := range caps {
		if p := r.parts[act.Names[i]]; p != "" {
			args = append(args, code.L(p))
			continue
		}
		from := ""
		if v, ok := x.(*code.Local); ok {
			from = w.types[v.Name]
		}
		types[i] = reads[act.Names[i]]
		if v, ok := x.(*code.Local); ok && from == types[i] && from != "" && w.l.m.Offsets(from) {
			// The function stores the node into a struct: it is made once, before the action, where printed
			// targets that put the arguments in place of the captures would otherwise make one per read.
			n := w.node(from)
			stmts = append(stmts, code.Assign(n, w.store(v, from, from)))
			args = append(args, code.L(n))
			continue
		}
		args = append(args, w.value(x, from, types[i]))
	}
	eval := tval.Eval{Action: act, Type: r.static.Name, Captures: types}
	if r.parts != nil {
		eval.Lists = tval.Lists(r.end.action)
		args = append(args, code.L(r.scratch))
	}
	var value code.Expr = code.CI(tval.OpEval, eval, args...)
	if !r.list && w.l.m.Offsets(r.static.Name) {
		value = code.C(tval.OpHold, value)
	}
	stmts = append(stmts, code.Assign(w.a.Result, value))
	stmts = append(stmts, r.cuts...)
	if r.end.drop != nil && tval.ReadsContext(r.end.action) {
		stmts = append(stmts, r.end.drop)
	}
	w.f.Body.Stmts = stmts
	return nil
}

// register returns the type of a register that holds a value of the static type t: the offsets form of a
// string node type or a join that holds one (code.Module.Offsets), or the value.
func (l *lowering) register(t string) code.Type {
	if l.m.Offsets(t) {
		return code.TStr(t)
	}
	return code.TStatic(t)
}

// convert returns the value x of the static type from, or of the runtime if from is empty, as a value of
// the static type to, or of the runtime if to is empty, each in the form of its register (register).
func (w *rewriter) convert(x code.Expr, from, to string) code.Expr {
	if v, ok := x.(*code.Local); ok && from != "" {
		w.typed[v] = true
	}
	if from != "" && to != "" && from != to && w.l.m.Offsets(from) && !w.l.m.Offsets(to) {
		// A store into a register of another type, which holds the node.
		x = code.C(tval.OpStr, x)
	}
	switch {
	case from == to:
		return x
	case to == "":
		return code.C(tval.OpBox, x)
	case from != "" && w.l.m.Static(to).Holds(w.l.m.Static(from)):
		x = code.CI(tval.OpUp, tval.Type(to), x)
		if !w.l.m.Offsets(from) && w.l.m.Offsets(to) {
			x = code.C(tval.OpHold, x)
		}
		return x
	case from != "":
		x = code.C(tval.OpBox, x)
	}
	return code.CI(tval.OpUnbox, tval.Type(to), x)
}

// value returns the value x of the static type from, or of the runtime if from is empty, as the value of the
// static type to that a store keeps: that of convert, made a node or a value of the join where convert gives it
// in the offsets form (tval.str), which a value of the runtime unboxed to a string node type is not.
func (w *rewriter) value(x code.Expr, from, to string) code.Expr {
	x = w.convert(x, from, to)
	if to != "" && w.l.m.Offsets(to) && (from != "" || !w.l.m.Static(to).String) {
		return code.C(tval.OpStr, x)
	}
	return x
}

// store returns the value x of the static type from as the value of the static type to that a store keeps
// (value).
func (w *rewriter) store(x *code.Local, from, to string) code.Expr {
	return w.value(x, from, to)
}

// list rewrites the assignments of a statement list: the calls of typed rules and the assignments of typed
// locals.
func (w *rewriter) list(stmts []code.Stmt) []code.Stmt {
	out := make([]code.Stmt, 0, len(stmts))
	for _, s := range stmts {
		switch s := s.(type) {
		case *code.Do:
			if c := s.Call; c.Callee == tval.OpPush {
				elem := w.l.m.Static(string(c.Imm.(tval.Type))).Elem
				if x, ok := c.Args[1].(*code.Local); ok && elem.Kind == code.KStatic && w.types[x.Name] != "" {
					if from := w.types[x.Name]; from == elem.Handle && w.l.m.Static(from).String {
						// The stack holds the offsets, of which the take of the list makes the node.
						c.Args[1] = w.convert(x, from, from)
					} else {
						c.Args[1] = w.store(x, from, elem.Handle)
					}
				}
			}
		case *code.If:
			out = append(out, s)
			if c := ruleCall(s.Init); c != nil {
				to := s.Init.Dst[0].Name
				if after := w.call(s.Init, c); after != nil {
					out = append(out, after)
					if w.unwritten[to] {
						// The call assigned the place where it failed too, and a read reaches that value.
						s.Then.Stmts = slices.Insert(s.Then.Stmts, 0, code.Stmt(code.Assign(to, code.Null(code.THandle(prim.TValue)))))
					}
				}
			}
			continue
		case *code.Set:
			if c := ruleCall(s); c != nil {
				w.call(s, c)
				break
			}
			if len(s.Dst) == 1 && !s.Dst[0].Reg && w.types[s.Dst[0].Name] != "" && isNull(s.Values[0]) {
				continue // every read is after an assignment of a value
			}
			if o := capturedMatch(s); o != nil && w.types[s.Dst[0].Name] == core.PlainString {
				// The capture keeps the offsets of its match, of which a store makes the node.
				s.Values[0] = o
				w.l.captures++
				break
			}
			if len(s.Values) != len(s.Dst) {
				break
			}
			for i, d := range s.Dst {
				x, ok := s.Values[i].(*code.Local)
				if ok && !d.Reg && w.types[d.Name] != "" && !w.typed[x] {
					s.Values[i] = w.convert(x, w.types[x.Name], w.types[d.Name])
				}
			}
		}
		out = append(out, s)
	}
	return out
}

// call names the static type of the call c of a rule, whose results s assigns, and returns the statement
// that assigns the place of its value after it from a new local where the place has another type, or nil.
func (w *rewriter) call(s *code.Set, c *code.Call) code.Stmt {
	t := w.l.callType(c)
	if t == "" {
		return nil
	}
	imm := c.Imm.(prim.RuleCall)
	imm.Static = t
	c.Imm = imm
	to := s.Dst[0].Name
	if to == "" || w.types[to] == t {
		return nil
	}
	tmp := w.local(t)
	s.Dst[0].Name = tmp
	return code.Assign(to, w.convert(code.L(tmp), t, w.types[to]))
}

// local declares a new local of the static type t.
func (w *rewriter) local(t string) string {
	for {
		w.next++
		name := "t" + strconv.Itoa(w.next)
		if !slices.ContainsFunc(w.f.Locals, func(p code.Param) bool { return p.Name == name }) {
			w.f.Locals = append(w.f.Locals, code.P(name, w.l.register(t)))
			w.a.Vars = append(w.a.Vars, name)
			return name
		}
	}
}

// node declares a new local that holds a node of the string node type t, and returns its name.
func (w *rewriter) node(t string) string {
	name := w.local(t)
	w.f.Locals[len(w.f.Locals)-1].Type = code.TStatic(t)
	return name
}

// count returns the counters of the lowered module.
func (l *lowering) count() counts {
	n := counts{rules: len(l.typed), captures: l.captures, operators: l.operatorsRules()}
	for _, h := range l.held {
		if h {
			n.held++
		}
	}
	for _, r := range l.typed {
		if r.static.String {
			n.strings++
		}
	}
	for _, f := range l.m.Funcs {
		for _, p := range f.Locals {
			if p.Type.Kind == code.KStatic || p.Type.Kind == code.KStr {
				n.registers++
			}
		}
		code.Walk(f.Body, nil, func(e code.Expr) {
			if c, ok := e.(*code.Call); ok {
				switch c.Callee {
				case tval.OpBox:
					n.boxes++
				case tval.OpUnbox:
					n.unboxes++
				}
			}
		})
	}
	return n
}
