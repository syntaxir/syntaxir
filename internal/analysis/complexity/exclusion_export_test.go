package complexity

// ExclusionHooks is a setting of the test hooks of the exclusion analysis, for the tests of
// package compile_test. The zero value turns the analysis off: the classifier without decided
// units, trivia rules or the memo of trivia rules.
type ExclusionHooks struct {
	Decided, Trivia, Memo bool
}

// Set sets the hooks, with decided units at k = 3, and returns a function that restores the
// defaults. The hooks are package variables, so the tests that set them do not run in parallel.
func (h ExclusionHooks) Set() func() {
	restoreExclusionDefaults()
	decidedUnitsOn = h.Decided
	triviaOn, triviaMemo = h.Trivia, h.Memo
	return restoreExclusionDefaults
}

// restoreExclusionDefaults sets the hooks of the exclusion analysis to what the classifier uses:
// decided units at k = 3 and trivia rules on, the memo of trivia rules and cut prefixes off.
func restoreExclusionDefaults() {
	cutPrefixesOn, decidedUnitsOn, decidedUnitsK, deadPathsOn, copyStopsOn = false, true, 3, true, true
	triviaOn, triviaOnly, triviaMemo = true, nil, false
	emptyUndecidedOn = true
	freshMemoOn = true
}

// SetFreshMemo sets whether the strict analysis takes a call of a rule that the parse memoizes, in
// a lookahead that only the continuation evaluates, as a constant when it reaches a scanning
// source (the off setting of freshMemoOn), and returns a function that restores the defaults.
// Taking it so is the mutant.
func SetFreshMemo(constant bool) func() {
	restoreExclusionDefaults()
	freshMemoOn = !constant
	return restoreExclusionDefaults
}

// SetCopyStops sets whether the strict analysis ends a path at a copying operation that is a
// scanning source (copyStopsOn), for the tests of package complexity_test, and returns a function
// that restores the defaults. The off setting is the mutant that passes over such a copy.
func SetCopyStops(on bool) func() {
	restoreExclusionDefaults()
	copyStopsOn = on
	return restoreExclusionDefaults
}

// NeverFailHooks is a setting of the conditions of the proof that an Operators Rule cannot fail
// (neverFailSwitches), for the tests of package complexity_test. The zero value turns every
// condition off; DefaultNeverFail is what the classifier uses.
type NeverFailHooks struct {
	SelfOperand, CutAfter, LooseCut, EmptyCut, SkipGate, PostfixFree, SkipFree bool
	SelectionLoss, OverrunGate                                                 bool
}

// DefaultNeverFail returns the setting with every condition on.
func DefaultNeverFail() NeverFailHooks {
	return NeverFailHooks{true, true, true, true, true, true, true, true, true}
}

// Set sets the conditions and returns a function that restores the setting that was in effect. The
// hooks are package variables, so the tests that set them do not run in parallel.
func (h NeverFailHooks) Set() func() {
	prev := nfOn
	nfOn = neverFailSwitches{h.SelfOperand, h.CutAfter, h.LooseCut, h.EmptyCut, h.SkipGate, h.PostfixFree, h.SkipFree, h.SelectionLoss, h.OverrunGate}
	return func() { nfOn = prev }
}
