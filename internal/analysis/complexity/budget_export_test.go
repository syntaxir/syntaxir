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

// SetThresholdKeys sets whether the keys of the threshold rules count (thresholdKeysOn), for the tests
// of package complexity_test, and returns a function that restores the default. The off setting is the
// mutant that counts the keys of the memoized rules only.
func SetThresholdKeys(on bool) func() {
	thresholdKeysOn = on
	return func() { thresholdKeysOn = true }
}
