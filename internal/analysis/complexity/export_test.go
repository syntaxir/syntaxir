package complexity

import (
	"slices"

	"syntaxir.dev/sxir/internal/cancel"
	"syntaxir.dev/sxir/pkg/grammar/ast"
)

// NormalView returns the grammar that the compiler runs for g, with inline actions lowered and
// attributes normalized, and with the bodies of its rules replaced by those of their view with
// opts (Build), and the view. The zero Options give the view that the complexity classifier reads;
// with Labels and Inline the view also drops labels and inlines the calls that P1 allows, and keeps
// only what a parse matches and where it ends (≡E), which is what an analysis of matching, such as
// the exclusion of alternatives, needs. g must compile.
func NormalView(g *ast.Grammar, opts Options, control *cancel.Control) (*ast.Grammar, *View, error) {
	cs, err := NewCostSource(g, control)
	if err != nil {
		return nil, nil, err
	}
	v := Build(&Source{Module: cs.Module, Facts: cs.Facts}, opts, control)
	rules, err := v.Grammar(cs.Rules)
	if err != nil {
		return nil, nil, err
	}
	byName := map[string]*ast.RuleDef{}
	for _, r := range rules {
		byName[r.Name] = r
	}
	out := *cs.Grammar
	out.File.Decls = slices.Clone(cs.Grammar.File.Decls)
	for i, d := range out.File.Decls {
		if r, ok := d.(*ast.RuleDef); ok {
			out.File.Decls[i] = byName[r.Name]
		}
	}
	return &out, v, nil
}
