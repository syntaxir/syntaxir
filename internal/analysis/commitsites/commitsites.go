// Package commitsites reports the commit sites of a grammar: the repetitions at whose iteration
// ends a parse from a reader may drop the input before, so that the parse keeps a bounded window of
// it (see spec/proofs/reader-input.md). The analysis is the compiler's, on the Core IR module that
// the backends run (internal/middleend/corepass, CommitsKey); this package states its result per
// repetition of the grammar as written, for sxir lint -commits, for the program that the default
// settings build.
package commitsites

import (
	"cmp"
	"slices"

	"syntaxir.dev/sxir/internal/cancel"
	"syntaxir.dev/sxir/internal/frontend"
	"syntaxir.dev/sxir/internal/frontend/elaborate"
	"syntaxir.dev/sxir/internal/ir/core"
	"syntaxir.dev/sxir/internal/middleend/checkfacts"
	"syntaxir.dev/sxir/internal/middleend/corepass"
	"syntaxir.dev/sxir/internal/pass"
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
	// repetition with a minimum of 2 or more: the site itself or one around it, in some copy.
	MinTested bool
	// Framed reports that the repetition's rule can run in a committed frame: the rule of some
	// copy, for a site, and of the first copy that is not a site, for a refused repetition.
	Framed bool
	// Reason is why a repetition is not a commit site: that of its first copy that is not one.
	Reason string
}

// Analyze checks g and reports its commit sites. A non-nil control polls for cancellation.
//
// The analysis runs on the Core module of the program that the default settings build, after the
// Core passes, where a repetition of the grammar can have several copies: one in a rule and one in
// its value-free twin, or a scan that the pass scans put in its place. A repetition is reported as
// a commit site when every copy is one, and otherwise with the reason of the first copy, in the
// order of the module's rules, that is not.
func Analyze(g *ast.Grammar, control *cancel.Control) (*Report, error) {
	res, err := frontend.RunDefault(g, checkfacts.Source{}, control)
	if err != nil {
		return nil, err
	}
	m, err := Executed(res, control)
	if err != nil {
		return nil, err
	}
	c := corepass.CommitsOf(corepass.NewAnalyses(control), m)
	names := res.InlineNames
	rule := func(r string) string {
		if holder, ok := names.Holder(r); ok {
			return holder
		}
		return r
	}
	type verdict struct {
		rep  Repetition
		site bool
	}
	byExpr := map[*ast.Repeat]*verdict{}
	var order []*ast.Repeat
	for _, r := range m.Rules {
		if r == nil {
			continue
		}
		core.Walk(r.Body, func(x core.Node) {
			switch x.(type) {
			case *core.Repeat, *core.Scan:
			default:
				return
			}
			e, ok := m.Origin.Of(x).(*ast.Repeat)
			if !ok {
				return
			}
			v := byExpr[e]
			if v == nil {
				v = &verdict{rep: Repetition{Pos: e.Diagnostic(), Rule: rule(r.Name)}, site: true}
				byExpr[e] = v
				order = append(order, e)
			}
			if s, ok := c.Sites[x]; ok {
				if v.site {
					v.rep.Framed = true
					v.rep.MinTested = v.rep.MinTested || len(s.Guards) > 0
				}
				return
			}
			if v.site {
				v.site = false
				v.rep = Repetition{Pos: e.Diagnostic(), Rule: rule(r.Name), Framed: c.Frames[r.ID], Reason: names.Text(c.Refused[x])}
			}
		})
	}
	out := &Report{Starts: slices.Clone(res.StartRules)}
	for _, e := range order {
		v := byExpr[e]
		if v.site {
			out.Sites = append(out.Sites, v.rep)
		} else {
			out.Refused = append(out.Refused, v.rep)
		}
	}
	sortReps := func(a, b Repetition) int {
		return cmp.Or(cmp.Compare(a.Pos.Line, b.Pos.Line), cmp.Compare(a.Pos.Col, b.Pos.Col), cmp.Compare(a.Rule, b.Rule))
	}
	slices.SortStableFunc(out.Sites, sortReps)
	slices.SortStableFunc(out.Refused, sortReps)
	return out, nil
}

// Executed builds the Core module of the Node table of res that the default settings run: the
// elaboration with its origin map and every optimization of the build, then the Core passes, as
// the pipeline of a compilation runs them (internal/driver, elaborate and core-passes).
func Executed(res *frontend.Result, control *cancel.Control) (*core.Module, error) {
	return executed(res, control, pass.Settings{})
}

// executed is Executed with the Core passes run under settings.
func executed(res *frontend.Result, control *cancel.Control, settings pass.Settings) (*core.Module, error) {
	m, err := elaborate.CoreControlled(res, true, true, control)
	if err != nil {
		return nil, err
	}
	core.Analyze(m)
	elaborate.DecideSteps(m, nil)
	m, _, err = corepass.Run(m, corepass.RunOptions{Settings: settings})
	return m, err
}
