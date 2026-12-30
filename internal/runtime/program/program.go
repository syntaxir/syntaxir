// Package program holds the run-time program of a grammar: the tables that a parser runs, made by
// the compiler from a checked grammar or read back from a compiled grammar file. It names no
// grammar syntax and no compiler representation: a parser reads its rules, types, variables,
// expectations and site counts here, and the code it runs (closures, bytecode and the compiled
// action expressions) comes with the rules that the compiler builds for it.
package program

import (
	"syntaxir.dev/sxir/internal/runtime/nodes"
	"syntaxir.dev/sxir/pkg/bytecode"
	"syntaxir.dev/sxir/pkg/runtime/value/impl"
)

// Program is a grammar as a parser runs it. It is immutable once built and shared by the parses
// that run it.
type Program struct {
	// RuleList holds the rules by ID; Twins the value-free twins (Rule.Twin), whose IDs follow.
	RuleList []*Rule
	Twins    []*Rule
	// ByName holds the rules of RuleList by name.
	ByName map[string]*Rule
	// DescTable is the expectation table: FixedDescs followed by the descriptions of the grammar.
	DescTable []string
	// NSeen is the number of rules with Rule.Seen set (NumberSeen).
	NSeen int
	// Vars are the declared variables (nil if there are none).
	Vars *VarTable
	// StartRules holds the start rules in declaration order and DefaultStartRule the default one.
	StartRules       []string
	DefaultStartRule string
	// HasMissing reports that a rule of the grammar uses #missing: a parse with missing-token
	// insertion enabled runs the insertion program.
	HasMissing bool
	// RecordsSourceInfo reports that nodes record source information.
	RecordsSourceInfo bool
	// MakesDefaultValue reports that value actions and declared rule types were dropped.
	MakesDefaultValue bool
	// Types holds the declared struct and node types by name (not the aliases).
	Types map[string]*Type
	// TypeKinds holds the node kinds of the grammar's types, also under the names of aliases.
	TypeKinds map[string]*valueimpl.Kind
	// NodeKinds holds the kinds of the grammar's named node types, also under the names of the
	// aliases of them.
	NodeKinds map[string]*nodes.NodeTypeKinds
	// NumSkipSites, NumRunSites and NumScanSites are the numbers of the skip-run, run and scan
	// sites, numbered in that order.
	NumSkipSites, NumRunSites, NumScanSites int
	// EnvFreeSites[site] reports that the records of the run site are not keyed by the
	// environment.
	EnvFreeSites []bool
	// RunKeys holds, by site, the key of each run site that is not free of the environment.
	RunKeys map[int]RunKey
	// Bytecode is the module of a program loaded from a compiled grammar, nil for a program that
	// the compiler built.
	Bytecode *bytecode.Module
	// InsertionBytecode is the insertion module of a program loaded from a compiled grammar with
	// one, whose marks give the facts of recovery of the parses that insert (RecoveryFacts).
	InsertionBytecode *bytecode.Module
	// StructZero returns the zero descriptors of the fields of the struct type name, or nil.
	StructZero func(name string) *StructZero
}

// RunKey holds the variables that key the records of a run site that is not free of the
// environment. Vars are the variables that its element reads, directly or in the rules it calls,
// and those that the element binds itself, Bind: a walk from a position is a function of the
// position, the input and the values of Vars, and changes no variable but those of Bind, since a
// binding made in a called rule ends when the rule returns. A walk that takes a record sets the
// variables of Bind to the values that the walk of the record ended with. Keying by the bound
// variables as well makes a binding that leaves a value as it was the same as no binding, which a
// walk cannot tell apart. Both lists are sorted.
type RunKey struct {
	Vars, Bind []string
}

// Rule is a rule of the run-time program: what a parser needs to know to call it.
type Rule struct {
	// Where names the rule in the message of a failed action, if not Name (WhereName).
	Where string
	// Splice reports that the rule makes no node of its own: a hidden rule without an action, whose
	// elements are those of the sequence that calls it.
	Splice bool
	ID     int
	Name   string
	// Scope holds the capture slots of the rule's frame.
	Scope *Scope
	// NodeType, if not "", is the named node type the rule's value is converted to.
	NodeType string
	// OpNodeType, if not "", is the named node type every operator node of an Operators Rule is
	// converted to.
	OpNodeType string
	Memo       bool
	// Missing reports that this rule or a callee contains #missing.
	Missing bool
	// Recovers reports that this rule or a callee has a #recover whose expression can fail by the
	// analysis of the recovery program without insertion, so that a parse from it without insertion
	// has recovery enabled; RecoversIns is the same fact by the analysis of the recovery program with
	// insertion (state.RecoveryEnabled).
	Recovers, RecoversIns bool
	// Adoptable reports that a recovery pass without insertion of a batch parse or a stream may take
	// the strict pass's result of the rule in place of an evaluation, with every later step of the
	// pass unchanged; AdoptableIns is the same fact for a pass with insertion (AdoptableIn).
	Adoptable, AdoptableIns bool
	// AnswersDeferred reports that such a pass may take the strict pass's result for a call that it
	// evaluates without storing the result too: the rule is Adoptable, and it is Novalue or the
	// grammar has no left-recursion cycle in the pass; AnswersDeferredIns is the same fact for a pass
	// with insertion (AnswersDeferredIn).
	AnswersDeferred, AnswersDeferredIns bool
	Leader                              bool
	// Member reports that the rule belongs to a left-recursion cycle and is not its leader.
	Member bool
	// Cycle numbers the left-recursion cycle of a leader or member from 1, and is 0 for any other
	// rule.
	Cycle int
	// LeaderIndex numbers the leaders of each cycle from 0, and CycleLeaders is the number of
	// leaders of the cycle of a leader (NumberLeaders): they number its growths (GrowthNumber).
	LeaderIndex, CycleLeaders int
	// Stream reports that the top level of the rule body has a #stream repetition.
	Stream bool
	// Positional reports that the result may depend on position values.
	Positional bool
	// Vars are the variables that the rule or the rules it calls read, sorted.
	Vars []string
	// Transient reports that the rule is memoized only by the incremental Document.
	Transient bool
	// Seen is the rule's index among the rules whose memoization is deferred to the second call at
	// a position, or -1 (NumberSeen).
	Seen int
	// Rec reports that the rule is on a cycle of the call graph: only such rules count against the
	// nesting limit.
	Rec bool
	// Novalue reports that this is a value-free rule (its value is always nil).
	Novalue bool
}

// WhereName returns the name of the rule in the message of a failed action.
func (r *Rule) WhereName() string {
	if r.Where != "" {
		return r.Where
	}
	return r.Name
}

// EntryDepth returns the nesting levels that a call of the rule adds: one for a recursive rule, none
// for any other.
func (r *Rule) EntryDepth() int {
	if r.Rec {
		return 1
	}
	return 0
}

// Defers reports whether a first call of a rule with these facts may defer its memoization
// (Rule.Seen).
func Defers(memo, transient, leader bool) bool { return memo && !transient && !leader }

// NumberSeen numbers the rules whose memoization a first call may defer (Rule.Seen) and returns
// their count.
func NumberSeen(lists ...[]*Rule) int {
	n := 0
	for _, rules := range lists {
		for _, r := range rules {
			r.Seen = -1
			if Defers(r.Memo, r.Transient, r.Leader) {
				r.Seen = n
				n++
			}
		}
	}
	return n
}

// MaxGrowthBits is the number of growths of a cycle that have a bit in present sets: those whose
// GrowthNumber is below it. It is the width of present sets, the same on every backend, so that
// every backend memoizes the same results and charges the same units. It fits the 32-bit
// operations of JavaScript with the sign bit left clear, and the bit above the set's bits tags
// the identity of a set with a growth that has none.
const MaxGrowthBits = 31

// NumberLeaders numbers the leaders of each cycle of rules, in order (Rule.LeaderIndex), and gives
// each leader the number of leaders of its cycle (Rule.CycleLeaders).
func NumberLeaders(rules []*Rule) {
	n := map[int]int{}
	for _, r := range rules {
		r.LeaderIndex, r.CycleLeaders = 0, 0
		if r.Leader {
			r.LeaderIndex = n[r.Cycle]
			n[r.Cycle]++
		}
	}
	for _, r := range rules {
		if r.Leader {
			r.CycleLeaders = n[r.Cycle]
		}
	}
}

// GrowthNumber returns the number of the growth of the leader with the index k among the n leaders
// of its cycle at the binding level min, which identifies the growth among those of the cycle at
// a position: k + n*min, so that every leader and binding level of a cycle has its own number and
// the growths at binding level 0 have the numbers 0 to n-1. A present set has a bit for each of
// the growths numbered below MaxGrowthBits.
func GrowthNumber(k, n, min int) int { return k + n*min }

// Type is a declared struct or node type.
type Type struct {
	Name string
	// Fields are the names of the declared fields of a struct type, in order; nil for a node type.
	Fields []string
}

// HasField reports whether the type declares the field name.
func (t *Type) HasField(name string) bool {
	for _, f := range t.Fields {
		if f == name {
			return true
		}
	}
	return false
}

// StructZero holds the zero descriptors of the fields of a struct type: Names in declaration
// order, and the descriptor of each by name.
type StructZero struct {
	Names []string
	Zeros map[string]string
}

// TypeKind returns the node kind of the type typ.
func (p *Program) TypeKind(typ string) *valueimpl.Kind {
	if k := p.TypeKinds[typ]; k != nil {
		return k
	}
	return valueimpl.KindOf(typ, "")
}

// EnvFree reports that the records of the run site are not keyed by the environment.
func (p *Program) EnvFree(site int) bool { return site < len(p.EnvFreeSites) && p.EnvFreeSites[site] }

// StructZeroOf returns the zero descriptors of the struct type name, or nil.
func (p *Program) StructZeroOf(name string) *StructZero {
	if p.StructZero == nil {
		return nil
	}
	return p.StructZero(name)
}

// ResolveStart returns the rule name selects: name, or the default start rule when name is
// empty.
func (p *Program) ResolveStart(name string) string {
	if name == "" {
		return p.DefaultStartRule
	}
	return name
}

// CheckStart reports an error unless name selects a start rule: it is the name of a start rule,
// or empty for the default start rule.
func (p *Program) CheckStart(name string) error {
	return CheckStartName(p.StartRules, p.DefaultStartRule, p.definesRule, name)
}

// StartRule returns the start rule name selects.
func (p *Program) StartRule(name string) (*Rule, error) {
	if err := p.CheckStart(name); err != nil {
		return nil, err
	}
	return p.ByName[p.ResolveStart(name)], nil
}

// RecoveryFacts returns the facts of recovery of the start rule that name selects, which must be
// one (CheckStart): whether it or a rule it calls contains #missing (Rule.Missing), and whether it or
// a rule it calls has a #recover that can recover without insertion (Rule.Recovers) and with it
// (Rule.RecoversIns). A program loaded from a compiled grammar lists no rules, and reads them from
// the marks of the rule in its module, and the last from those in its insertion module
// (InsertionBytecode), which are of the parses that insert.
func (p *Program) RecoveryFacts(name string) (missing, recovers, recoversIns bool) {
	name = p.ResolveStart(name)
	if r := p.ByName[name]; r != nil {
		return r.Missing, r.Recovers, r.RecoversIns
	}
	mark := func(m *bytecode.Module) (missing, recovers bool) {
		for _, i := range m.Starts {
			if r := &m.Rules[i]; m.Strings[r.Name] == name {
				return r.Missing, r.Recovers
			}
		}
		return false, false
	}
	if p.Bytecode == nil {
		return false, false, false
	}
	missing, recovers = mark(p.Bytecode)
	recoversIns = recovers
	if p.InsertionBytecode != nil {
		_, recoversIns = mark(p.InsertionBytecode)
	}
	return missing, recovers, recoversIns
}

// AdoptableRules returns the names of the rules that are adoptable in a recovery pass that inserts
// missing tokens or not, as inserts says (Rule.AdoptableIn); a value-free twin has the fact of its
// rule. A program loaded from a compiled grammar lists no rules, and reads them from the marks of
// its module or, for a pass that inserts, of its insertion module (InsertionBytecode).
func (p *Program) AdoptableRules(inserts bool) map[string]bool {
	names := map[string]bool{}
	if len(p.RuleList) > 0 {
		for _, r := range p.RuleList {
			if r.AdoptableIn(inserts) {
				names[r.Name] = true
			}
		}
		return names
	}
	m := p.Bytecode
	if inserts && p.InsertionBytecode != nil {
		m = p.InsertionBytecode
	}
	if m == nil {
		return names
	}
	for i := range m.Rules {
		if m.Rules[i].Adoptable {
			names[m.Strings[m.Rules[i].Name]] = true
		}
	}
	return names
}

// definesRule reports whether the grammar defines the rule name, without preparing a backend.
func (p *Program) definesRule(name string) bool {
	if p.Bytecode == nil {
		return p.ByName[name] != nil
	}
	m := p.Bytecode
	for _, r := range m.Rules {
		if m.Strings[r.Name] == name {
			return true
		}
	}
	return false
}

// PassIndependent reports whether the rule is pass-independent in a recovery pass that inserts
// missing tokens or not, as inserts says: neither the rule nor a rule it calls, through the calls of
// skips too, has a #recover whose expression can fail in that pass (Recovers, or RecoversIns when
// it inserts), nor, when the pass inserts, a #missing literal (Missing). The strict pass and such a
// recovery pass give its calls the same outcomes (spec/proofs/strict-first.md, Lemma 2), so the
// recovery pass may reuse the strict pass's entries of the rule (state.Rule.StrictID).
func (r *Rule) PassIndependent(inserts bool) bool {
	if inserts {
		return !r.RecoversIns && !r.Missing
	}
	return !r.Recovers
}

// AdoptableIn reports whether the rule is adoptable in a recovery pass of a batch parse or a stream
// that inserts missing tokens or not, as inserts says: it is pass-independent there, the pass
// memoizes it, and its evaluation leaves nothing behind but its own entry. A Document does not read
// it: its recovery passes answer the calls of every pass-independent rule from the strict memo.
func (r *Rule) AdoptableIn(inserts bool) bool {
	if inserts {
		return r.AdoptableIns
	}
	return r.Adoptable
}

// AnswersDeferredIn reports whether a recovery pass of a batch parse that inserts missing tokens or
// not, as inserts says, may answer a deferred call of the rule from the strict memo, storing nothing.
// Only an adoptable rule may (AdoptableIn).
func (r *Rule) AnswersDeferredIn(inserts bool) bool {
	if inserts {
		return r.AnswersDeferredIns
	}
	return r.AnswersDeferred
}
