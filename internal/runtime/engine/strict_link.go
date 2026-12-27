package engine

import (
	"fmt"
	"sync"

	"syntaxir.dev/sxir/internal/runtime/state"
)

// strictLinks records which rule sets of a program have their StrictID set (linkStrict): by backend
// (Closure, Bytecode, BytecodeIterative, less one) and family. A build that a parse's context
// cancels links nothing, and the next recovery pass links again.
type strictLinks struct {
	mu     sync.Mutex
	linked [3][2]bool
}

// linkStrict sets the StrictID of every rule that a recovery pass of prog runs on backend b in the
// family f to the ID of the same rule in strict, the program of the strict pass before it
// (state.LinkStrict), so that the pass reads the strict memo under the strict program's IDs
// (state.Parser.MemoLookup). It links each rule set once; a recovery pass calls it before it sets
// the parser's StrictMemo. The pass inserts exactly when prog is an insertion program, which decides
// which rules are pass-independent (program.Rule.PassIndependent). The Missing and Recovers facts
// of the rules are exact on every backend: a VM program takes them from the marks of its module
// (bytecode.RuleInfo), which a loader checks.
func (prog *Program) linkStrict(strict *Program, b Backend, f state.Family, c *state.BudgetControl) error {
	b = prog.backend(b)
	i := int(b) - int(Closure)
	if i < 0 || i >= 3 {
		return fmt.Errorf("unknown backend %d", b)
	}
	prog.links.mu.Lock()
	defer prog.links.mu.Unlock()
	if prog.links.linked[i][f] {
		return nil
	}
	rules, err := prog.ruleSet(b, f, c)
	if err != nil {
		return err
	}
	strictRules, err := strict.ruleSet(b, f, c)
	if err != nil {
		return err
	}
	state.LinkStrict(rules, strictRules, prog.insertion)
	prog.links.linked[i][f] = true
	return nil
}

// ruleSet returns the rules by ID that prog runs on the resolved backend b in the family f.
func (prog *Program) ruleSet(b Backend, f state.Family, c *state.BudgetControl) ([]*state.Rule, error) {
	if b == Closure {
		if prog.src == nil {
			return nil, errClosureNeedsSource
		}
		return prog.familyRules(f, c)
	}
	v, err := prog.prepareVM(b, f)
	if err != nil {
		return nil, err
	}
	return v.Rules(), nil
}

// keptRules reports which rules of its strict program the strict pass of a reader parse of prog with
// the options o keeps the entries of for the recovery pass (state.Parser.KeepForReread): those that
// are adoptable in the recovery pass (program.Rule.AdoptableIn), by name, since a rule and its
// value-free twin have the same fact. It reads the facts of prog, which are of both insertion modes,
// as the strict program of a compiled grammar has only those of the parses without insertion, and
// builds no program for a recovery pass that may not run. Under the mutants that read the entries of
// every pass-independent rule, it keeps those.
func (prog *Program) keptRules(o ParseOptions) func(*state.Rule) bool {
	inserts := prog.recoveryInserts(o)
	switch o.Tune.ShareMut {
	case state.ShareEveryRule, state.ShareContextKept, state.ShareDependent:
		return func(r *state.Rule) bool { return r.PassIndependent(inserts) }
	}
	i := 0
	if inserts {
		i = 1
	}
	k := &prog.kept[i]
	k.once.Do(func() { k.names = prog.AdoptableRules(inserts) })
	return func(r *state.Rule) bool { return k.names[r.Name] }
}
