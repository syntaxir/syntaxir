package conform

// RuleCaseOps are the operations besides those of the rules that the cases of the rules call: the
// nesting depth and the recovered errors, which an evaluation of a body changes.
var RuleCaseOps = []string{"depth.enter", "depth.exit", "depth.current", "rec.mark", "rec.truncate"}

// RuleMissingOps are the operations of the missing-token mode that the cases of the rules in the mode
// call, so that they run only on a target that has the mode.
var RuleMissingOps = []string{"missing.active", "missing.mark"}
