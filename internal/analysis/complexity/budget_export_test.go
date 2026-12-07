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
