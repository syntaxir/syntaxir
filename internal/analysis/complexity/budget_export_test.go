package complexity

// SetBudgetOperatorActivations sets whether the derived budget counts the parts of an Operators
// Rule for each activation of its operators (budgetOperatorActivationsOn), for the tests of package
// complexity_test, and returns a function that restores the default. The off setting is the
// mutant that counted them once for each evaluation of the body.
func SetBudgetOperatorActivations(on bool) func() {
	budgetOperatorActivationsOn = on
	return func() { budgetOperatorActivationsOn = true }
}

// SetBudgetVariants sets whether the derived budget counts the evaluations of a memoized rule for
// each variant and binding level (budgetVariantsOn), and returns a function that restores the
// default. The off setting is the mutant that counted two evaluations in all.
func SetBudgetVariants(on bool) func() {
	budgetVariantsOn = on
	return func() { budgetVariantsOn = true }
}

// SetBudgetCallerCover sets whether the derived budget counts a place that calls a rule that is
// not memoized as often as the body of the caller evaluates it (budgetCallerCoverOn), and returns
// a function that restores the default. The off setting is the mutant that counted it once.
func SetBudgetCallerCover(on bool) func() {
	budgetCallerCoverOn = on
	return func() { budgetCallerCoverOn = true }
}

// SetBudgetValues sets whether the derived budget counts the values that actions build by their
// sizes (budgetValuesOn), and returns a function that restores the default. The off setting is
// the mutant that counted 1 for each evaluation of an action.
func SetBudgetValues(on bool) func() {
	budgetValuesOn = on
	return func() { budgetValuesOn = true }
}

// SetBudgetRunSites sets whether the derived budget counts the keys and the suffix copies of the
// walks of run sites (budgetRunSitesOn), and returns a function that restores the default. The
// off setting is the mutant that counted nothing for them.
func SetBudgetRunSites(on bool) func() {
	budgetRunSitesOn = on
	return func() { budgetRunSitesOn = true }
}

// SetBudgetStreamText sets whether the derived budget counts a text in a grammar with #stream by
// the length of its result (budgetStreamTextOn), and returns a function that restores the
// default. The off setting is the mutant that counted texts as free, as outside a stream.
func SetBudgetStreamText(on bool) func() {
	budgetStreamTextOn = on
	return func() { budgetStreamTextOn = true }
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
