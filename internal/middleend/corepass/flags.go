package corepass

import "syntaxir.dev/sxir/internal/pass"

// The Core passes register their flags under the names of the passes, and that of the lowering of
// actions that one of them reads.
func init() {
	pass.Register(
		pass.Flag{Name: PassGuards, Kind: pass.KindCorePass, Default: 1, Doc: "skip an alternative when the next character cannot start it",
			Tradeoff:  "One read of the next character per choice against the attempts of alternatives that cannot match, and a little more code per choice",
			Mechanism: "M010", Record: 136, Backends: pass.Engines | pass.Generated,
			Witnesses: []string{"guards"}},
		pass.Flag{Name: PassScans, Kind: pass.KindCorePass, Default: 1, Doc: "a value-free repetition of a class or of any character runs as a scan",
			Tradeoff:  "A loop against the general repetition",
			Mechanism: "M040", Record: 136, Backends: pass.Engines | pass.Generated,
			Witnesses: []string{"scans"}},
		pass.Flag{Name: PassTriviaGuards, Kind: pass.KindCorePass, Default: 1, Doc: "skip an alternative when the terminal after its leading trivia cannot start after the run of the trivia",
			Tradeoff:  "A read of the run of the trivia's class and of the character after it, without advancing, against the calls of the alternative and of its trivia rule",
			Mechanism: "M010", Record: 169, Backends: pass.Engines | pass.Generated,
			Witnesses: []string{"calculator, left recursion"}},
		pass.Flag{Name: PassOperatorDispatch, Kind: pass.KindCorePass, Default: 1, Doc: "run only the operators of an Operators Rule that the next character can begin",
			Tradeoff:  "One read of the next character per longest match against the attempts of the operators that cannot match, and a table of 130 rows per operator list",
			Mechanism: "M220", Record: 230, Backends: pass.Engines | pass.Generated,
			Witnesses: []string{"calculator, Operators Rule"}},
		pass.Flag{Name: PassDirectLists, Kind: pass.KindCorePass, Default: 0, Experiment: true, Doc: "keep the elements of a repetition that only a fused concat reads on the working stack until the action copies them into its list, and take a list as it is where a concat of it alone would make an equal one",
			Tradeoff:  "A list less for each such capture and concat, against a node of the parser for each list held at once; the first acts only where concat-fusion does, and neither in Documents",
			Mechanism: "A370", Record: 238, Backends: pass.Engines | pass.On(pass.BackendGoNode, pass.BackendTypeScript),
			Witnesses: []string{"held lists", "lists as they are"}},
		pass.Flag{Name: ConcatFusion, Kind: pass.KindActionPass, Default: 1,
			Doc:       "push the elements of the list, map and concat arguments of a concat call as they are made, without their lists",
			Tradeoff:  "Fewer lists built and copied by actions, and smaller parsers; no measured cost",
			Mechanism: "E060", Record: 159, Backends: pass.Engines | pass.Generated,
			Witnesses: []string{"concat fusion"}},
	)
}
