package complexity

// SetOtherLeaderSeeds sets whether withoutReentry looks through a left call of another leader of
// the cycle (otherLeaderSeedsOn), for the tests of package complexity_test, and returns a function
// that restores the default. The off setting compares the call as a whole.
func SetOtherLeaderSeeds(on bool) func() {
	otherLeaderSeedsOn = on
	return func() { otherLeaderSeedsOn = true }
}
