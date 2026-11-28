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
	)
}
