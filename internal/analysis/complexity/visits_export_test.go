package complexity

// SetVisitRule turns the rule of the named test hook on or off, for the tests of package
// complexity_test, and returns a function that turns it on again. The off setting is the mutant
// without the rule.
func SetVisitRule(hook string, on bool) func() {
	var v *bool
	switch hook {
	case "foldVisits":
		v = &foldVisitsOn
	case "castVisits":
		v = &castVisitsOn
	case "foldStepFloor":
		v = &foldStepFloorOn
	case "convertSize":
		v = &convertSizeOn
	default:
		panic("unknown hook " + hook)
	}
	*v = on
	return func() { *v = true }
}
