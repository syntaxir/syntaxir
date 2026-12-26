package complexity

// SetActionCharges sets whether the budget charges each action by what it builds
// (actionChargesOn), for the tests of package complexity_test, and returns a function that restores
// the default. The off setting is the mutant that charges 1 for each action of a rule.
func SetActionCharges(on bool) func() {
	actionChargesOn = on
	return func() { actionChargesOn = true }
}

// SetMemoCount sets whether the evaluations of a memoized rule count three for each variant and
// binding level (memoCountOn), for the tests of package complexity_test, and returns a function
// that restores the default. The off setting is the mutant that counts two.
func SetMemoCount(on bool) func() {
	memoCountOn = on
	return func() { memoCountOn = true }
}

// SetBudgetOperatorActivations sets whether the derived budget counts the parts of an Operators
// Rule for each activation of its operators (budgetOperatorActivationsOn), for the tests of package
// complexity_test, and returns a function that restores the default. The off setting is the
// mutant that counted them once for each evaluation of the body.
func SetBudgetOperatorActivations(on bool) func() {
	budgetOperatorActivationsOn = on
	return func() { budgetOperatorActivationsOn = true }
}

// SetBudgetCallerCover sets whether the derived budget counts a place that calls a rule that is
// not memoized as often as the body of the caller evaluates it (budgetCallerCoverOn), and returns
// a function that restores the default. The off setting is the mutant that counted it once.
func SetBudgetCallerCover(on bool) func() {
	budgetCallerCoverOn = on
	return func() { budgetCallerCoverOn = true }
}

// SetBudgetRunSites sets whether the derived budget counts the keys and the suffix copies of the
// walks of run sites (budgetRunSitesOn), and returns a function that restores the default. The
// off setting is the mutant that counted nothing for them.
func SetBudgetRunSites(on bool) func() {
	budgetRunSitesOn = on
	return func() { budgetRunSitesOn = true }
}

// SetBudgetGrowthSteps sets whether the derived budget counts the steps of growths as Lemma 5
// amortizes them (budgetGrowthStepsOn), and returns a function that restores the default. The off
// setting is the mutant that counted two growths for each binding level, with a step for each rule
// of the cycle and one more.
func SetBudgetGrowthSteps(on bool) func() {
	budgetGrowthStepsOn = on
	return func() { budgetGrowthStepsOn = true }
}

// SetBudgetCommittingWord sets whether the derived budget counts the longest word by which a unit
// is committing once for each growth of a leader (budgetCommittingWordOn), and returns a function
// that restores the default. The off setting is the mutant that counted no growth activations
// before the first positions of the word.
func SetBudgetCommittingWord(on bool) func() {
	budgetCommittingWordOn = on
	return func() { budgetCommittingWordOn = true }
}
