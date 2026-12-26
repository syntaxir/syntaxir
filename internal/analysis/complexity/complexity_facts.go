package complexity

import (
	"syntaxir.dev/sxir/internal/cancel"
	"syntaxir.dev/sxir/internal/frontend/desugar"
	"syntaxir.dev/sxir/pkg/grammar/ast"
)

// ruleFacts are the rule facts that the classifier reads, by rule name. They are the facts of the
// structural Core IR module of the rules (internal/middleend/corepass), as a parse without token insertion
// has them, except nullable, which counts an insertion.
type ruleFacts struct {
	// an holds the nullable and always-succeeding rules, the left-recursion cycles and their
	// leaders, the rules that read positions and the rules whose values can hold a recovered error.
	an *ruleAnalysis
	// memo are the rules whose results every parse memoizes (memoized), by name of every rule;
	// members, the rules of left-recursion cycles that are memoized outside the growths of their
	// cycle.
	memo, members map[string]bool
	// memoWithoutInsertion are the rules whose results a parse without token insertion memoizes:
	// memo, and the rules that memo leaves out only because they may meet an insertion.
	memoWithoutInsertion map[string]bool
	// membersWithoutInsertion are members, and the rules that members leaves out only because
	// they may meet an insertion.
	membersWithoutInsertion map[string]bool
	// vars are the variables each rule reads, directly or through its callees, sorted; a rule
	// that reads none has no entry.
	vars map[string][]string
	// nullable are the rules that can succeed without consuming input when token insertion is
	// enabled.
	nullable map[string]bool
	// declared are the rules whose declarations keep them from being pure scan rules
	// (desugar.DeclaredBeyondScan): declarations stay with the grammar, not its module.
	declared map[string]bool
	// source is the structural Core IR module of the rules that the facts are of, which the cost view
	// is built from.
	source *Source
}

// sourceFacts returns the rule facts of rules, the rules of the module of src in order.
func sourceFacts(src *Source, rules []*ast.RuleDef, control *cancel.Control) *ruleFacts {
	f := src.Facts
	an := newRuleAnalysis(control)
	rf := &ruleFacts{source: src, an: an, memo: map[string]bool{}, members: map[string]bool{}, memoWithoutInsertion: map[string]bool{}, membersWithoutInsertion: map[string]bool{}, vars: map[string][]string{},
		nullable: map[string]bool{}, declared: map[string]bool{}}
	set := func(m map[string]bool, name string, v bool) {
		if v {
			m[name] = true
		}
	}
	for i, rd := range rules {
		control.Poll()
		r, name := &f.Rules[i], rd.Name
		set(an.Nullable, name, r.Nullable)
		set(an.Succeeding, name, r.Succeeds)
		set(an.Leaders, name, r.Leader)
		set(an.Cyclic, name, r.Cyclic())
		set(an.Positional, name, r.Positional)
		set(rf.nullable, name, r.NullableIns)
		set(rf.declared, name, desugar.DeclaredBeyondScan(rd))
		if r.Cyclic() {
			an.Cycle[name] = r.Cycle
		}
		if r.Recovering >= 0 {
			an.Recovering[name] = rules[r.Recovering].Name
		}
		if len(r.Vars) > 0 {
			rf.vars[name] = r.Vars
		}
		// A rule that may meet an insertion is not memoized when insertion is enabled, nor is
		// a transient rule; a member of a cycle is memoized only outside its growths.
		rf.memo[name] = r.Leader || !r.Cyclic() && !r.Transient && !r.Missing
		rf.memoWithoutInsertion[name] = r.Leader || !r.Cyclic() && !r.Transient
		rf.members[name] = r.Member && !r.Transient && !r.Missing
		rf.membersWithoutInsertion[name] = r.Member && !r.Transient
	}
	return rf
}
