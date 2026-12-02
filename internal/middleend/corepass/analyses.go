package corepass

import (
	"syntaxir.dev/sxir/internal/cancel"
	"syntaxir.dev/sxir/internal/ir/core"
	"syntaxir.dev/sxir/internal/pass"
)

// The analyses of a Core IR module that the front end, the passes and the tools share through an
// AnalysisManager (internal/pass), so that each is computed once per module while it stays valid.

// FactsKey is the analysis of the rule facts of a module (Compute). The facts are a function of
// the rules' structure; the Core passes rewrite the bodies of a typed module after the facts are
// taken, and preserve no fact.
var FactsKey = pass.NewAnalysisKey("rule-facts", func(m *core.Module, am *pass.AnalysisManager[*core.Module]) (*Facts, error) {
	var control *cancel.Control
	if ctx := am.Context(); ctx != nil {
		control = cancel.New(ctx)
	}
	return Compute(m, control), nil
})

// NewAnalyses returns a manager of the analyses of a module for work under control, which may be
// nil.
func NewAnalyses(control *cancel.Control) *pass.AnalysisManager[*core.Module] {
	if control == nil {
		return pass.NewAnalysisManager[*core.Module](nil)
	}
	return pass.NewAnalysisManager[*core.Module](control.Ctx)
}

// FactsOf returns the rule facts of m through am: those am holds, or new ones that it keeps.
func FactsOf(am *pass.AnalysisManager[*core.Module], m *core.Module) *Facts {
	f, err := pass.Get(am, m, FactsKey)
	if err != nil {
		panic(err) // Compute does not fail
	}
	return f
}

// CommitsKey is the analysis of the commit sites of a module (ComputeCommits), with the rule facts
// of the module (FactsKey). The analysed module is the one that a backend runs: the module of a
// table after the Core passes, whose nodes key the result.
var CommitsKey = pass.NewAnalysisKey("commit-sites", func(m *core.Module, am *pass.AnalysisManager[*core.Module]) (*Commits, error) {
	var control *cancel.Control
	if ctx := am.Context(); ctx != nil {
		control = cancel.New(ctx)
	}
	return ComputeCommits(m, FactsOf(am, m), control), nil
})

// CommitsOf returns the commit sites of m through am: those am holds, or new ones that it keeps.
func CommitsOf(am *pass.AnalysisManager[*core.Module], m *core.Module) *Commits {
	c, err := pass.Get(am, m, CommitsKey)
	if err != nil {
		panic(err) // ComputeCommits does not fail
	}
	return c
}
