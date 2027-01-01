package typedlower

// SetHoldJoins sets whether the lowering holds the joins of which a function may drop a value, and returns the
// function that restores the setting.
func SetHoldJoins(on bool) func() {
	old := holdJoins
	holdJoins = on
	return func() { holdJoins = old }
}

// SetCutStacks sets whether the rules cut the scratch stacks where they leave, and returns the function that restores
// the setting.
func SetCutStacks(on bool) func() {
	old := cutStacks
	cutStacks = on
	return func() { cutStacks = old }
}
