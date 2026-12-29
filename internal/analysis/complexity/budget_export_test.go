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

// SetKeyBytes sets whether a key counts the bytes of the strings in it (keyBytesOn), for the tests of
// package complexity_test, and returns a function that restores the default. The off setting is the mutant
// that counts one unit for each variable of a key.
func SetKeyBytes(on bool) func() {
	keyBytesOn = on
	return func() { keyBytesOn = true }
}

// SetWrittenBodies sets whether the budget counts the events of the rules as written (writtenBodiesOn),
// for the tests of package complexity_test, and returns a function that restores the default. The off
// setting is the mutant that counts the events of the cost view.
func SetWrittenBodies(on bool) func() {
	writtenBodiesOn = on
	return func() { writtenBodiesOn = true }
}
