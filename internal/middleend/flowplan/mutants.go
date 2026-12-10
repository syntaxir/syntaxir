package flowplan

// BreakResumable is for the tests that show a break of the analysis fails a test. It breaks the analysis of the deep tables until the returned function runs: mutate, if not nil, changes
// the seeds of the marking, and skipCheck turns the check of the cycles off.
func BreakResumable(mutate func(seed []bool), skipCheck bool) (restore func()) {
	oldMutate, oldSkip := mutateSeed, skipCycleCheck
	mutateSeed, skipCycleCheck = mutate, skipCheck
	return func() { mutateSeed, skipCycleCheck = oldMutate, oldSkip }
}
