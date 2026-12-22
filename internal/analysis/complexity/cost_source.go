package complexity

import (
	"syntaxir.dev/sxir/internal/cancel"
	"syntaxir.dev/sxir/internal/ir/core"
	"syntaxir.dev/sxir/internal/middleend/corepass"
	"syntaxir.dev/sxir/pkg/grammar/ast"
)

// CostSource is what the cost view of a grammar is built from: the rules that the complexity
// classifier reads, their untyped Core IR module with its origin map, which gives the expression
// each node of the module is built from, and the facts of the module. Rule i of Rules is rule i of Module.
type CostSource struct {
	// Grammar is the grammar with inline actions lowered and attributes normalized.
	Grammar *ast.Grammar
	// Rules are the unique rules of Grammar.
	Rules  []*ast.RuleDef
	Module *core.Module
	Facts  *corepass.Facts
}

// NewCostSource returns the cost source of g, which must compile, as the front end checks it.
func NewCostSource(g *ast.Grammar, control *cancel.Control) (*CostSource, error) {
	in, err := checkedInput(g, control)
	if err != nil {
		return nil, err
	}
	st := in.structural
	return &CostSource{Grammar: st.Canonical.Grammar, Rules: st.Rules, Module: st.Module, Facts: corepass.FactsOf(st.Analyses, st.Module).WithControl(control)}, nil
}
