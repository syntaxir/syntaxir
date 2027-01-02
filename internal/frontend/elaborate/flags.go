package elaborate

import "syntaxir.dev/sxir/internal/pass"

// The optimizations that the build of the Core IR decides register their flags under the names of
// their parameters (Decide).
func init() {
	pass.Register(
		pass.Flag{Name: PlainCalls, Kind: pass.KindBuild, Default: 1, Doc: "call a rule that is neither memoized nor captures without the call protocol",
			Tradeoff:  "A direct call of the body against the memo decision, capture frame and generic dispatch of every call",
			Mechanism: "M050", Record: 153, Backends: pass.Engines | pass.Generated,
			Witnesses: []string{"guards"}},
		pass.Flag{Name: EmptyScopes, Kind: pass.KindBuild, Default: 1, Doc: "share one empty frame among the frames of scopes without captures",
			Tradeoff:  "One frame that is never written against a frame of its own for each evaluation of a scope without captures",
			Mechanism: "A270", Record: 161, Backends: pass.Engines | pass.Generated,
			Witnesses: []string{"equal bodies"}},
		pass.Flag{Name: DirectLeftCalls, Kind: pass.KindBuild, Default: 1, Doc: "call the steps of a direct left recursion and answer their left calls without the call protocol",
			Tradeoff:  "A direct call of each step rule and a direct answer of its left call from the growth in progress, against the generic dispatch and the lookup of the growth",
			Mechanism: "M180", Record: 168, Backends: pass.Engines | pass.Generated,
			Witnesses: []string{"calculator, left recursion"}},
		pass.Flag{Name: OperatorTerminals, Kind: pass.KindBuild, Default: 1, Doc: "build the string node of an operator whose line is span-valued from its range when the operator is applied, and none where the line's action does not read $op",
			Tradeoff:  "The node of each applied operator built from the range of its attempt, against a node built by every match of the operator's line, applied or not",
			Mechanism: "M190", Record: 170, Backends: pass.Engines | pass.On(pass.BackendGoNode, pass.BackendTypedGo, pass.BackendTypeScript),
			Witnesses: []string{"calculator, Operators Rule"}},
		pass.Flag{Name: ThresholdStoreAll, Kind: pass.KindBuild, Default: 0, Experiment: true, Doc: "store the result of every evaluation of a threshold rule, as with a threshold of 0 position units, for the comparison of the threshold policy with memoizing at every call",
			Tradeoff:  "An entry and a marked start for every evaluation of a rule that calls no rule, against entries only for the evaluations that went far; the compute units and the Memory count differ from the language's, so it is compared within its own mode",
			Mechanism: "M222", Record: 235, Backends: pass.Engines | pass.Generated,
			Witnesses: []string{"threshold rules"}},
	)
}
