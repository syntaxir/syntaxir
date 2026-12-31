package common

import (
	"syntaxir.dev/sxir/internal/frontend/check"
	"syntaxir.dev/sxir/internal/middleend/flowplan/plandata"
	"syntaxir.dev/sxir/internal/runtime/program"
	"syntaxir.dev/sxir/pkg/grammar/ast"
)

// Program is a checked grammar as the generators read it: a view over the owners of its facts, not a
// record of its own. internal/driver/checked builds it (checked.Source.Generator), as it builds the
// source of the output schema export (checked.Source.Schema).
//
// Each field names its owner:
//   - Model, the grammar, its types, variables and start rules: the semantic model (check.Model).
//   - Checker, the types of the grammar's expressions and action expressions: the checker (check.Checker).
//   - Typed, the types the checker found for the grammar: the checker's result (check.TypeInfo).
//   - Run, the tables a parser runs (rules, expectations, sites, kinds): the run-time program
//     (program.Program).
//   - RuleList, Twins and ByName: the views of the rules of Run, in the same order (Rule).
//
// The view holds no input of the elaboration to Core IR: the printers read the Core IR of the tables
// they print from the tables, which the pipeline built.
type Program struct {
	*check.Model
	// Check is the checker of the grammar's types, which Checker returns.
	Check *check.Checker
	// Typed holds the types that the checker found, or nil if it did not run.
	Typed *check.TypeInfo
	// Run is the run-time program of the grammar.
	Run *program.Program
	// RuleList holds the views of Run.RuleList and Twins those of Run.Twins, index for index;
	// ByName holds RuleList by name.
	RuleList []*Rule
	Twins    []*Rule
	ByName   map[string]*Rule
}

// Checker returns the checker of the grammar's types.
func (p *Program) Checker() *check.Checker { return p.Check }

// StartRule returns the view of the start rule that name selects (program.Program.StartRule).
func (p *Program) StartRule(name string) (*Rule, error) {
	r, err := p.Run.StartRule(name)
	if err != nil {
		return nil, err
	}
	return p.RuleList[r.ID], nil
}

// StartRecovers reports whether a parse of the start rule name may run a recovery pass: in one of the
// programs progs of the parser, of which it leaves out the nil ones, the rule or a rule it calls has a
// #recover, or a #missing site, with or without insertion.
func StartRecovers(name string, progs ...*Program) bool {
	for _, p := range progs {
		if p == nil {
			continue
		}
		if r := p.ByName[name]; r != nil && (r.Recovers || r.Missing) {
			return true
		}
	}
	return false
}

// TopCallStreams reports whether the call that a parse makes of the start rule r runs the stream body of r
// in every form of a parse, a batch parse included: r has a #stream repetition, and either its parse may
// recover (recovers, StartRecovers), as the recovery pass resumes from the checkpoint of the strict pass
// (spec/runtime/streaming.md#recovery-in-a-stream), or a rule calls r again, as the parse's own call walks
// the repetition outside the run site that the nested calls walk (spec/runtime/parsing.md#run-sites).
// Without a nested call the one walk of a pass leaves the site cold, so the rule's own body does the same.
func TopCallStreams(r *Rule, recovers bool) bool {
	return r.Stream && (recovers || r.Rec)
}

// Rule is a rule as the generators read it. It embeds the rule of the run-time program (ID, name,
// memoization, left recursion, variables and the other facts a parser runs it with) and points to
// the rule's definition in the grammar; the facts that no other representation holds yet are
// copied from the checked program by the builder of the view.
type Rule struct {
	*program.Rule
	// Def is the rule's definition in the grammar of the semantic model.
	Def *ast.RuleDef
	// Action is the rule's action, nil if it has none: that of Def, or of the hidden rule of an
	// inline action.
	Action ast.ActionExpr
	// Captures is the scope of the rule's captures, in which the checker resolved its action expressions.
	Captures *check.Scope
	// Twin is the view of the value-free twin of the rule, if it has one. Copied: only the checked
	// program links a rule to its twin.
	Twin *Rule
}

// BodyExpr returns the expression the rule's body matches.
func (r *Rule) BodyExpr() ast.Expr { return r.Def.Expr }

// PlanRule returns what the plan of a table reads of the rule (plandata.Rule).
func (r *Rule) PlanRule() *plandata.Rule {
	return &plandata.Rule{ID: r.ID, Name: r.Name, Body: r.Def.Expr, Action: r.Action, Novalue: r.Novalue, Leader: r.Leader}
}
