package typedlower

// SetHoldJoins sets whether the lowering holds the joins of which a function may drop a value, and returns the
// function that restores the setting.
func SetHoldJoins(on bool) func() {
	old := holdJoins
	holdJoins = on
	return func() { holdJoins = old }
}
