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
		pass.Flag{Name: ValueFreeBodies, Kind: pass.KindBuild, Default: 1, Doc: "run value-free the body of a rule whose action reads only captures",
			Tradeoff:  "No value for the body that the action leaves unused against building it",
			Mechanism: "E010", Record: 154, Backends: pass.Engines | pass.On(pass.BackendGoNode, pass.BackendTypedGo, pass.BackendTypeScript),
			Witnesses: []string{"value-free bodies"}},
		pass.Flag{Name: ValueFreeLines, Kind: pass.KindBuild, Default: 1, Doc: "run value-free an operand line of an Operators Rule whose action reads only captures",
			Tradeoff:  "No value for the line that the action leaves unused against building it",
			Mechanism: "E030", Record: 155, Backends: pass.Engines | pass.On(pass.BackendGoNode, pass.BackendTypedGo, pass.BackendTypeScript),
			Witnesses: []string{"value-free lines"}},
		pass.Flag{Name: Projections, Kind: pass.KindBuild, Default: 1, Doc: "gather the one field that the action reads of the elements of a captured repetition",
			Tradeoff:  "No element records and no map over them against building the list as written",
			Mechanism: "E050", Record: 158, Backends: pass.Engines | pass.On(pass.BackendGoNode, pass.BackendTypedGo, pass.BackendTypeScript),
			Witnesses: []string{"projected repetitions"}},
	)
}
