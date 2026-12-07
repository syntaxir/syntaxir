package typescript

import "syntaxir.dev/sxir/internal/pass"

// The parameters that only the TypeScript printer reads, which print-ts declares.
const (
	// TSLiteralSharing shares the literal tables of a TypeScript parser, with
	// codegen.LiteralSharing.
	TSLiteralSharing = "ts-literal-sharing"
	SparseMemo       = "sparse-memo"
	// GuardedLengths truncates the stacks of a parse with a guarded store of their length.
	GuardedLengths = "ts-guarded-lengths"
)

func init() {
	pass.Register(
		pass.Flag{Name: TSLiteralSharing, Kind: pass.KindPrinter, Default: 0, Doc: "share literal tables in TypeScript parsers",
			Tradeoff:  "Smaller code against speed: a small cold parse measured about 1.5 times slower",
			Mechanism: "G130", Record: 136, Backends: pass.On(pass.BackendTypeScript),
			Witnesses: []string{"recovery"}},
		pass.Flag{Name: SparseMemo, Kind: pass.KindStorage, Default: 1, Doc: "keep the first-call table of large TypeScript parsers sparse",
			Tradeoff:  "Memory in proportion to the positions visited against a page lookup per check",
			Mechanism: "R030", Record: 136, Backends: pass.On(pass.BackendTypeScript),
			Witnesses: []string{"many memoized rules"}},
		pass.Flag{Name: GuardedLengths, Kind: pass.KindPrinter, Default: 1, Doc: "truncate the stacks of a TypeScript parse by storing their length only when they are longer",
			Tradeoff:  "A comparison per truncation against a store that V8 runs in its runtime even when the length is unchanged",
			Mechanism: "G300", Record: 184, Backends: pass.On(pass.BackendTypeScript),
			Witnesses: []string{"recovery", "capture frames"}},
	)
}
