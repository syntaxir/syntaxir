package common

import (
	"fmt"
	"slices"
	"strings"

	"syntaxir.dev/sxir/internal/frontend/check"
	"syntaxir.dev/sxir/internal/frontend/types"
	"syntaxir.dev/sxir/internal/ir/code"
	"syntaxir.dev/sxir/internal/ir/code/action"
	"syntaxir.dev/sxir/internal/ir/code/exec/prim"
	"syntaxir.dev/sxir/internal/ir/core"
	"syntaxir.dev/sxir/internal/middleend/flowplan/plandata"
	"syntaxir.dev/sxir/internal/runtime/limits"
	"syntaxir.dev/sxir/internal/runtime/program"
	valueimpl "syntaxir.dev/sxir/pkg/runtime/value/impl"
)

// Generator is the state that the Go and TypeScript generators share: the program and rule being
// printed, the generation switches both read, the expectation table, the shared names of
// literals, methods and field type variables, and the Exec IR of the rules printed from it.
type Generator struct {
	Observability bool
	// Logical counts logical compute units in every form (the ordinary form, or a Document's), which
	// a parser with limit controls does: loops keep their step,
	// which the printer prints as a check of the counter.
	Logical bool
	// Ordinary prints the bodies in their ordinary form (no budget controls and no Documents): the
	// helpers with an Ordinary form, no charges and inline class tests. The Flow passes choose the lean
	// forms of such functions (terminal programs, class runs and tables, guarded classes) that the
	// backend prints (PrimTarget).
	Ordinary bool
	Document bool
	// Traced reports the traced pass of a Go parser generated with observability: it prints the copies
	// of the rule tables that an observed parse runs (named with TracedSuffix), whose bodies report the
	// rule calls and record, in the primitives that read the input, how far each call examined it.
	Traced   bool
	PrintErr error // the first rule, line or stream body that the printer does not print, or the first internal error of the unread-variable check
	// Only exact emitted bodies with the same signature share a helper. Rule
	// wrappers, memo IDs, frame layouts and expectation IDs remain in the code.
	methodNames  map[generatedMethod]string
	literalNames map[string]string
	// shares counts the uses of each shared body and literal table that would share it, so that each
	// use is a site of its own (sharedUse).
	shares map[any]int
	// methods are the functions that MethodName named, in order, for ForgetMethods.
	methods     []namedMethod
	literalKeys []string
	// Params are the values of the parameters of the printing step that runs the generator.
	Params Params
	// Exec is the table being printed, at the Exec stage, or nil: its plan, its module and the Core
	// IR it was lowered from, which holds the rules, the expectations and the origin map (Core).
	Exec *plandata.Table[code.Exec]
	// sites numbers the action sites of sitesOf, the Core IR of the table last printed (ActionSite).
	sites   *core.ActionSites
	sitesOf *core.Module
	// funcs, inPlace, typedFuncs and listFuncs index the functions of the sites of funcsOf, the Action module of
	// the table last printed (SiteFunc, action.SiteFuncs, action.ListFuncs).
	funcs, inPlace, typedFuncs, listFuncs map[int]*code.Func
	funcsOf                               *code.Module
	Prog                                  *Program
	Table                                 string // the rule table being generated: rules, or recRules for Recognize
	Cur                                   *Rule  // the rule being generated
	Vars                                  strings.Builder
	Init                                  strings.Builder
	Methods                               strings.Builder
	n                                     int
	// Descs is the expectation table of the generated parser (descs in runtime); descIDs maps a
	// description to its ID.
	Descs   []string
	DescIDs map[string]program.ExpID
	// FieldTypes names the field type variable of each checked constructed field, result and cast (by
	// *ast.FieldInit or checkInfo.results key), numbered separately so that checks do not
	// rename other generated names (pkg/runtime/libgo/fieldcheck.go).
	FieldTypes map[any]string
	// fieldTypeKeys are the keys of fieldTypes in the order of their variables, for rollback.
	fieldTypeKeys []any
}

// FieldTypeVar returns the variable holding check type ft of key, declaring it with decl the
// first time.
func (g *Generator) FieldTypeVar(key any, ft types.Ty, decl func(v string, t *types.FieldType) string) string {
	v, ok := g.FieldTypes[key]
	if !ok {
		if g.FieldTypes == nil {
			g.FieldTypes = map[any]string{}
		}
		v = fmt.Sprintf("fieldType%d", len(g.FieldTypes)+1)
		g.FieldTypes[key] = v
		g.fieldTypeKeys = append(g.fieldTypeKeys, key)
		g.Vars.WriteString(decl(v, types.NewFieldType(ft)))
	}
	return v
}

// GeneratedMaxDepth returns the maximum depth that a generated parser enforces: o.MaxDepth, or the
// default depth when it is zero.
func GeneratedMaxDepth(o GenOptions) int {
	if o.MaxDepth == 0 {
		return limits.DefaultMaxDepth
	}
	return o.MaxDepth
}

// sharedUse is the site of a decision to share: the n-th use (from 1) of the body or literal table
// key, the first one excluded, that would share it, in the generator g.
type sharedUse struct {
	g   *Generator
	key any
	n   int
}

// sharedUse returns the site of the next use of key that would share it.
func (g *Generator) sharedUse(key any) sharedUse {
	if g.shares == nil {
		g.shares = map[any]int{}
	}
	g.shares[key]++
	return sharedUse{g, key, g.shares[key]}
}

type generatedMethod struct {
	signature string
	body      string
}

// MethodName returns an existing exact helper or reserves the next name.
// The signature keeps Node, typed Go and TypeScript functions distinct. Each body that it would
// share is one decision of the parameter MethodSharing (Params.Decide); a skipped one gets a name of
// its own, as with the parameter off.
func (g *Generator) MethodName(signature, body string) (string, bool) {
	if !g.Params.MethodSharing {
		return g.newMethod(generatedMethod{}, false), false
	}
	key := generatedMethod{signature, body}
	if name, ok := g.methodNames[key]; ok {
		if !g.Params.Decide(MethodSharing, g.sharedUse(key)) {
			return g.newMethod(generatedMethod{}, false), false
		}
		return name, true
	}
	if g.methodNames == nil {
		g.methodNames = make(map[generatedMethod]string)
	}
	name := g.newMethod(key, true)
	g.methodNames[key] = name
	return name, false
}

// A namedMethod is a function that MethodName named, with the key under which later bodies share it
// if keyed.
type namedMethod struct {
	name  string
	key   generatedMethod
	keyed bool
}

// newMethod names a new function, shared under key if keyed.
func (g *Generator) newMethod(key generatedMethod, keyed bool) string {
	name := g.Name("e")
	g.methods = append(g.methods, namedMethod{name, key, keyed})
	return name
}

// MethodMark returns the mark of the functions that MethodName has named so far, for ForgetMethods.
func (g *Generator) MethodMark() int { return len(g.methods) }

// ForgetMethods forgets the functions that MethodName named since mark, whose code the caller
// discards: no later body shares one of them, since none is printed. It returns their names, which
// the printed code must not refer to.
func (g *Generator) ForgetMethods(mark int) []string {
	var names []string
	for _, m := range g.methods[mark:] {
		if m.keyed {
			delete(g.methodNames, m.key)
		}
		names = append(names, m.name)
	}
	g.methods = g.methods[:mark]
	return names
}

// LiteralName shares immutable literal tables by decoded text. Descriptions
// belong to each matcher, so spellings with different expectations stay distinct. Each table that it
// would share is one decision of the parameter LiteralSharing (Params.Decide); a skipped one gets a
// table of its own, as with the parameter off.
func (g *Generator) LiteralName(value string) (string, bool) {
	if !g.Params.LiteralSharing {
		return g.Name("lit"), false
	}
	if name, ok := g.literalNames[value]; ok {
		if !g.Params.Decide(LiteralSharing, g.sharedUse(value)) {
			return g.Name("lit"), false
		}
		return name, true
	}
	if g.literalNames == nil {
		g.literalNames = make(map[string]string)
	}
	name := g.Name("lit")
	g.literalNames[value] = name
	g.literalKeys = append(g.literalKeys, value)
	return name, false
}

// SeedDescs starts the table of expectation descriptions with the fixed ones.
func (g *Generator) SeedDescs() {
	if g.DescIDs != nil {
		return
	}
	g.DescIDs = map[string]program.ExpID{}
	for i, d := range core.FixedDescs {
		g.Descs = append(g.Descs, d)
		g.DescIDs[d] = program.ExpID(i)
	}
}

// Desc returns the expectation ID of description s, adding it to the table.
func (g *Generator) Desc(s string) program.ExpID {
	g.SeedDescs()
	if id, ok := g.DescIDs[s]; ok {
		return id
	}
	id := program.ExpID(len(g.Descs))
	g.Descs = append(g.Descs, s)
	g.DescIDs[s] = id
	return id
}

// Name returns a fresh name: prefix followed by a number unique within the generator.
func (g *Generator) Name(prefix string) string {
	g.n++
	return fmt.Sprintf("%s%d", prefix, g.n)
}

// Core returns the Core IR that the table being printed (Exec) was lowered from.
func (g *Generator) Core() *core.Module { return g.Exec.IR.M }

// Plain reports whether the Core IR of the table being printed makes the rule r plain
// (core.Policy.Plain): whether its calls leave out the call protocol. The build of the Core IR decides
// it (elaborate.PlainCalls); the program only says that the rule may be plain.
func (g *Generator) Plain(r *Rule) bool { return g.Core().Rules[r.ID].Policy.Plain }

// Direct reports whether the rule r is a threshold rule whose printed calls may evaluate its body
// directly inside the threshold call (core.Policy.Direct).
func (g *Generator) Direct(r *Rule) bool { return g.Core().Rules[r.ID].Policy.Direct }

// FreshFrame reports whether the Core IR of the table being printed gives the invocations of the rule r
// frames of their own although its scope has no slots (core.Rule.FreshFrame), rather than the shared
// empty frame. The build of the Core IR decides it (elaborate.EmptyScopes).
func (g *Generator) FreshFrame(r *Rule) bool { return g.Core().Rules[r.ID].FreshFrame }

// ActionSite returns the action site numbered i in the Core IR of the table being printed, which
// the operations of predicates, bindings and actions name (core.ActionSites).
func (g *Generator) ActionSite(i int) core.ActionSite {
	g.actionSites()
	return g.sites.Sites[i]
}

// actionSites numbers the action sites of the Core IR of the table being printed (sites).
func (g *Generator) actionSites() {
	if m := g.Core(); g.sitesOf != m {
		g.sites, g.sitesOf = core.ActionSitesOf(m), m
	}
}

// Tables returns the tables of the module of the table being printed (Exec), which the immediates
// of its operations index: its expectations and its classes.
func (g *Generator) Tables() *prim.Tables { return prim.TablesOf(g.Exec.Module.Module()) }

// RuleOf returns the rule of the program with the ID id, value-free twins included.
func (g *Generator) RuleOf(id int) *Rule {
	if id < len(g.Prog.RuleList) {
		return g.Prog.RuleList[id]
	}
	return g.Prog.Twins[id-len(g.Prog.RuleList)]
}

// RuleSite returns the number of the action site of the action of the rule r, the action expression
// that its value is made of, or -1 if it has none or the table has no Core IR.
func (g *Generator) RuleSite(r *Rule) int {
	if g.Exec == nil || r.ID >= len(g.Core().Rules) {
		return -1
	}
	cr := g.Core().Rules[r.ID]
	if cr == nil || cr.Finish.Kind != core.FinishAction {
		return -1
	}
	g.actionSites()
	return g.sites.OfRule(r.ID)
}

// LineSite returns the number of the action site of the action of the line l of an Operators Rule, or
// -1 if l is nil.
func (g *Generator) LineSite(l *core.OpLine) int {
	if l == nil {
		return -1
	}
	g.actionSites()
	return g.sites.Of(l)
}

// SiteFunc returns the Action module of the table being printed (plandata.TableIR.Actions) and the
// function of its action site i: the function that returns the value and the failure, or, if
// inPlace, the function in place of a rule's action (action.Site.Result). A site without the function,
// a negative one included, is an internal error.
func (g *Generator) SiteFunc(i int, inPlace bool) (*code.Module, *code.Func) {
	m := g.Exec.IR.Actions.Module()
	if m == nil {
		panic(fmt.Errorf("internal error: the table %s has no Action module", g.Table))
	}
	if g.funcsOf != m {
		g.funcs, g.inPlace, g.typedFuncs = action.SiteFuncs(m)
		g.listFuncs = action.ListFuncs(m)
		g.funcsOf = m
	}
	f := g.funcs[i]
	if inPlace {
		f = g.inPlace[i]
	}
	if f == nil {
		panic(fmt.Errorf("internal error: rule %s: no function of the action site %d (in place: %t)", g.Cur.Name, i, inPlace))
	}
	return m, f
}

// TypedSiteFunc returns the Action module of the table being printed and the typed function of its
// action site i (action.Site.Typed): the one that takes values or, if lists, the one that takes the elements of
// lists from scratch stacks (action.Site.Lists). A site without it is an internal error.
func (g *Generator) TypedSiteFunc(i int, lists bool) (*code.Module, *code.Func) {
	m, _ := g.SiteFunc(i, true)
	f := g.typedFuncs[i]
	if lists {
		f = g.listFuncs[i]
	}
	if f == nil {
		panic(fmt.Errorf("internal error: rule %s: no typed function of the action site %d", g.Cur.Name, i))
	}
	return m, f
}

// Unprintable records that the printer does not print a part of a table, which fails the generation: every
// table is printed from Exec IR and has no other route.
func (g *Generator) Unprintable(what string) {
	if g.PrintErr == nil {
		g.PrintErr = fmt.Errorf("the printer does not print %s", what)
	}
}

// IRTable is the name of the table being generated in the dumps of the IR: "typed" for the typed
// rules, as Core IR names it, "insTyped" for those of the insertion program, and the name of the table
// otherwise; with TracedSuffix in the traced pass.
func (g *Generator) IRTable() string {
	switch g.Table {
	case "trules":
		return "typed" + g.TracedSuffix()
	case "insTrules":
		return "insTyped" + g.TracedSuffix()
	}
	return g.Table + g.TracedSuffix()
}

// TracedSuffix is the suffix of the names that the traced pass allocates (Traced), and "" otherwise.
func (g *Generator) TracedSuffix() string {
	if g.Traced {
		return "Traced"
	}
	return ""
}

// RecordsExamined reports whether the bodies being lowered record how far each call examines the
// input in the primitives that read it: those of a build with Documents, and the traced bodies.
func (g *Generator) RecordsExamined() bool { return g.Document || g.Traced }

// FrameScope returns the scope of the frame whose slots are names.
func FrameScope(names []string) *check.Scope {
	s := check.NewScope()
	for _, name := range names {
		s.Slot(name)
	}
	return s
}

// NodeJoin reports whether the join u has a Go interface and a TypeScript union of its own: every
// member is a struct type, a named node type, an unnamed node type, error or missing, and no two unnamed
// node members admit nodes of one kind (types.NodeKinds), which the checker reports for a join
// written so. A value of such a join converts to the member that its run-time type selects
// (JoinNodeMembers).
func NodeJoin(u types.JoinTy) bool {
	seen := map[string]bool{}
	for _, a := range u.Alts {
		switch a := a.(type) {
		case types.NamedTy:
			if a.Kind != 's' && a.Kind != 'c' {
				return false
			}
		case types.NodeTy:
			if a.Name != "" {
				continue
			}
			for _, k := range types.NodeKinds(a) {
				if seen[k] {
					return false
				}
				seen[k] = true
			}
		case types.BasicTy:
			if a != types.TyErr {
				return false
			}
		default:
			return false
		}
	}
	return true
}

// JoinNodeMembers returns the unnamed node members of the node join u (NodeJoin) by the kinds of
// node they take: valueimpl.TypeString, TypeTuple and TypeList, in that order, each with its
// member. Open is the member node[_] (or node[unknown]) if u has it: it takes every node that no
// other member takes by its name.
func JoinNodeMembers(u types.JoinTy) (kinds []KindMember, open bool) {
	for _, a := range u.Alts {
		n, ok := a.(types.NodeTy)
		if !ok || n.Name != "" {
			continue
		}
		if n.Value == types.TyTop || n.Value == types.TyAny {
			open = true
		}
		for _, k := range types.NodeKinds(n) {
			kinds = append(kinds, KindMember{k, n})
		}
	}
	slices.SortStableFunc(kinds, func(a, b KindMember) int { return kindOrder(a.Kind) - kindOrder(b.Kind) })
	return kinds, open
}

// KindMember is an unnamed node member of a join with a kind of node it takes.
type KindMember struct {
	Kind   string // valueimpl.TypeString, TypeTuple or TypeList
	Member types.NodeTy
}

func kindOrder(k string) int {
	switch k {
	case valueimpl.TypeString:
		return 0
	case valueimpl.TypeTuple:
		return 1
	}
	return 2
}

// NamedNodeKind returns the kind of the nodes of the named node type whose underlying node type is
// under, and whether it has exactly one: a node of a named node type that is no member of a join
// converts to the unnamed node member of its kind, the member it is assignable to.
func NamedNodeKind(under types.NodeTy) (string, bool) {
	ks := types.NodeKinds(under)
	if len(ks) != 1 {
		return "", false
	}
	return ks[0], true
}
