// Package program holds the run-time program of a grammar: the tables that a parser runs, made by
// the compiler from a checked grammar or read back from a compiled grammar file. It names no
// grammar syntax and no compiler representation: a parser reads its rules, types, variables,
// expectations and site counts here, and the code it runs (closures, bytecode and the compiled
// action expressions) comes with the rules that the compiler builds for it.
package program

import (
	"fmt"
	"slices"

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
	Leader  bool
	// Member reports that the rule belongs to a left-recursion cycle and is not its leader.
	Member bool
	// Cycle numbers the left-recursion cycle of a leader or member from 1, and is 0 for any other
	// rule.
	Cycle int
	// LevelCalls are the binding levels other than 0 at which the grammar calls the rule, ascending:
	// the minimum level of each of its level-restricted calls that names a level other than the
	// loosest. A call without a level, a call that names the loosest level and the start of a parse
	// have the level 0.
	LevelCalls []int
	// GrowBase is the number, in its cycle, of the first identity of the growths of a leader
	// (NumberGrowths): its growth at level 0 has the number GrowBase, and its growth at
	// LevelCalls[i] the number GrowBase+1+i (GrowIndex).
	GrowBase int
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

// MaxGrowthBits is the number of growth identities of a cycle that have a bit (Rule.GrowIndex): the
// width of present sets, the same on every backend, so that every backend memoizes the same results
// and charges the same memory. It fits the 32-bit operations of JavaScript with the sign bit left
// clear, and the bit above the set's bits tags the identity of a set with more growths.
const MaxGrowthBits = 31

// NumberGrowths numbers the growth identities of each cycle of rules (Rule.GrowBase): the leaders
// of a cycle in order, and the levels of each leader in the order of GrowIndex. The insertion state
// of a growth takes no number of its own: only a leader that reaches #missing has growths that
// differ in it, and then so does every rule of its cycle, as the rules of a cycle call each other.
// A parse with insertion answers no call of such a rule from the memo and keeps none of its results
// in a context, so it compares no present set in which the state could differ.
func NumberGrowths(rules []*Rule) {
	n := map[int]int{}
	missing := map[int]bool{}
	for _, r := range rules {
		if r.Cycle != 0 {
			if m, ok := missing[r.Cycle]; ok && m != r.Missing {
				panic(fmt.Sprintf("internal error: rule %s of cycle %d differs from the other rules of the cycle in reaching #missing", r.Name, r.Cycle))
			}
			missing[r.Cycle] = r.Missing
		}
		r.GrowBase = 0
		if r.Leader {
			r.GrowBase = n[r.Cycle]
			n[r.Cycle] += 1 + len(r.LevelCalls)
		}
	}
}

// GrowIndex returns the number, in the leader's cycle, of the identity of its growth at the binding
// level min (NumberGrowths). It panics on a level at which the grammar does not call the rule.
func (r *Rule) GrowIndex(min int) int {
	return GrowIndex(r.GrowBase, r.LevelCalls, min)
}

// GrowIndex returns the number of the identity of the growth at the binding level min of a leader
// whose first identity is base and whose level-restricted calls have the levels levels (Rule.GrowIndex).
func GrowIndex(base int, levels []int, min int) int {
	if min == 0 {
		return base
	}
	for i, l := range levels {
		if l == min {
			return base + 1 + i
		}
	}
	panic(fmt.Sprintf("internal error: no growth identity at binding level %d", min))
}

// LevelCalls returns the binding levels other than 0 of the calls in calls, ascending and without
// repeats (Rule.LevelCalls), or nil if there are none.
func LevelCalls(calls []int) []int {
	var out []int
	for _, l := range calls {
		if l != 0 && !slices.Contains(out, l) {
			out = append(out, l)
		}
	}
	slices.Sort(out)
	return out
}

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
