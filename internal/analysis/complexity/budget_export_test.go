package complexity

// SetMemoCount sets whether the evaluations of a memoized rule count three for each variant and
// binding level (memoCountOn), for the tests of package complexity_test, and returns a function
// that restores the default. The off setting is the mutant that counts two.
func SetMemoCount(on bool) func() {
	memoCountOn = on
	return func() { memoCountOn = true }
}
