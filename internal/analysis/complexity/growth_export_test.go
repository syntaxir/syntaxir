package complexity

import "fmt"

// SetGrowthHook sets one of the rules by which the classifier follows what a growth or another
// recursion evaluates after a unit failed, for the tests of package complexity_test, and returns a
// function that turns it on again. The off setting is the classifier that called quadratic grammars
// linear:
//
//   - "steps" and "around" go on at the end of the body of an entered leader only after the call
//     (grownEndOn);
//   - "later" skips the later alternatives that examine the input before their left call
//     (laterLeftCallsOn);
//   - "reads" lets an alternative that runs again at a later position read what comes before it
//     (endedReadsOn, startReadsOn);
//   - "copies" lets a unit and its continuation copy the same shared input (sharedCopiesOn);
//   - "actions" drops the action of a rule that a path looks into (actionMarksOn).
func SetGrowthHook(name string, on bool) func() {
	set := func(on bool) {
		switch name {
		case "steps", "around":
			grownEndOn = on
		case "later":
			laterLeftCallsOn = on
		case "reads":
			endedReadsOn, startReadsOn = on, on
		case "copies":
			sharedCopiesOn = on
		case "actions":
			actionMarksOn = on
		default:
			panic(fmt.Sprintf("unknown hook %q", name))
		}
	}
	set(on)
	return func() { set(true) }
}
