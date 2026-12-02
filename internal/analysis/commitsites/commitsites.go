// Package commitsites reports the commit sites of a grammar: the repetitions at whose iteration
// ends a parse from a reader may drop the input before, so that the parse keeps a bounded window of
// it (see spec/proofs/reader-input.md). The analysis is the compiler's
// (internal/middleend/corepass, ComputeCommits); this package states its result per repetition of
// the grammar as written, for sxir lint -commits.
package commitsites

import (
	"cmp"
	"slices"

	"syntaxir.dev/sxir/internal/cancel"
	"syntaxir.dev/sxir/internal/frontend"
	"syntaxir.dev/sxir/internal/middleend/checkfacts"
	"syntaxir.dev/sxir/pkg/grammar/ast"
)

// Report is the commit-site report of a grammar.
type Report struct {
	// Starts are the start rules, whose top calls are committed frames.
	Starts []string
	// Sites are the commit sites, and Refused the other repetitions, in the order of the source.
	Sites, Refused []Repetition
}

// Repetition is a repetition of the grammar.
type Repetition struct {
	Pos ast.Pos
	// Rule is the rule whose body holds the repetition, as written: the rule that holds an inline
	// action for the repetitions in it.
	Rule string
	// MinTested reports a commit site whose commit points are tested against the count of a
	// repetition with a minimum of 2 or more: the site itself or one around it.
	MinTested bool
	// Framed reports that the repetition's rule can run in a committed frame.
	Framed bool
	// Reason is why a repetition is not a commit site.
	Reason string
}

// Analyze checks g and reports its commit sites. A non-nil control polls for cancellation.
func Analyze(g *ast.Grammar, control *cancel.Control) (*Report, error) {
	res, err := frontend.RunDefault(g, checkfacts.Source{}, control)
	if err != nil {
		return nil, err
	}
	st := res.Structural
	c := checkfacts.Source{}.Commits(st.Analyses, st.Module, res.Model, control)
	names := res.InlineNames
	rule := func(r string) string {
		if holder, ok := names.Holder(r); ok {
			return holder
		}
		return r
	}
	out := &Report{Starts: slices.Clone(res.StartRules)}
	for e, guards := range c.Sites {
		out.Sites = append(out.Sites, Repetition{Pos: e.Diagnostic(), Rule: rule(c.Rules[e]), MinTested: len(guards) > 0, Framed: true})
	}
	for e, why := range c.Refused {
		r := c.Rules[e]
		out.Refused = append(out.Refused, Repetition{Pos: e.Diagnostic(), Rule: rule(r), Framed: c.Frames[r], Reason: names.Text(why)})
	}
	order := func(a, b Repetition) int {
		return cmp.Or(cmp.Compare(a.Pos.Line, b.Pos.Line), cmp.Compare(a.Pos.Col, b.Pos.Col), cmp.Compare(a.Rule, b.Rule))
	}
	slices.SortFunc(out.Sites, order)
	slices.SortFunc(out.Refused, order)
	return out, nil
}
