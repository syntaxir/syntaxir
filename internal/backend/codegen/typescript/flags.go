package typescript

import (
	"syntaxir.dev/sxir/internal/backend/codegen"
	"syntaxir.dev/sxir/internal/backend/codegen/typescript/print"
	"syntaxir.dev/sxir/internal/pass"
)

// The parameters that only the TypeScript printer reads, which print-ts declares.
const (
	// TSLiteralSharing shares the literal tables of a TypeScript parser, with
	// codegen.LiteralSharing.
	TSLiteralSharing = "ts-literal-sharing"
	SparseMemo       = "sparse-memo"
	// GuardedLengths truncates the stacks of a parse with a guarded store of their length.
	GuardedLengths = "ts-guarded-lengths"
	// SharedEmptyFields lets a node converted to a named type share the empty field list of its source.
	SharedEmptyFields = "ts-shared-empty-fields"
	// FrameReuse closes the capture frame of a rule's invocation for a later frame of its size.
	FrameReuse = "ts-frame-reuse"
	// PopShrinks pops a shrink of a stack of at most four entries instead of storing its length.
	PopShrinks = "ts-pop-shrinks"
	// DeepCalls runs the rule calls of a deep nesting of a TypeScript parser on a stack of generators on the heap.
	DeepCalls = "ts-deep-calls"
	// OwnedConversion gives a fresh node that a rule's value makes the rule's named node type in place.
	OwnedConversion = "ts-owned-conversion"
	// PackedFailures returns the value of an action expression and its failure as one value.
	PackedFailures = "ts-packed-failures"
	// SettledLimit sets the default compute limit from the length of the input that the parser prepared.
	SettledLimit = "ts-settled-limit"
	// GrowthInPlace reuses the records and states of left-recursion growths and makes a context state only for a
	// call in a context.
	GrowthInPlace = "ts-growth-in-place"
	// LazyFields makes the records of the fields of a node only when its fields are read.
	LazyFields = "ts-lazy-fields"
	// CarryFields holds the carry of an Operators Rule in fields of the parser, which the printed code saves in locals.
	CarryFields = "ts-carry-fields"
)

// libSettings returns the settings of the library's own code that the parameters give: each is on when its
// value is not zero and the step may apply it (pipe.Ctx Value and Allow).
func libSettings(value func(string) int, allow func(string) bool) print.LibSettings {
	on := func(name string) bool { return value(name) != 0 && allow(name) }
	return print.LibSettings{
		GuardedLengths:    on(GuardedLengths),
		SharedEmptyFields: on(SharedEmptyFields),
		FrameReuse:        on(FrameReuse),
		PopShrinks:        on(PopShrinks),
		DeepCalls:         on(DeepCalls),
		OwnedConversion:   on(OwnedConversion),
		PackedFailures:    on(PackedFailures),
		SettledLimit:      on(SettledLimit),
		GrowthInPlace:     on(GrowthInPlace),
		LazyFields:        on(LazyFields),
		CarryFields:       on(CarryFields),
		LibraryReads:      !on(codegen.DirectReads),
	}
}

// LibSettingsFor returns the settings of the library's own code under the settings s, as the steps that print
// the library and the parser give them when every decision is allowed.
func LibSettingsFor(s pass.Settings) print.LibSettings {
	return libSettings(s.Value, func(string) bool { return true })
}

// libParams are the parameters of the library's own code that only the TypeScript backend has; the settings of
// the library (libSettings) are those and codegen.DirectReads.
var libParams = []string{GuardedLengths, SharedEmptyFields, FrameReuse, PopShrinks, DeepCalls, OwnedConversion, PackedFailures, SettledLimit, GrowthInPlace, LazyFields, CarryFields}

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
		pass.Flag{Name: SharedEmptyFields, Kind: pass.KindPrinter, Default: 1, Doc: "a node converted to a named type in a TypeScript parser shares the empty field list of its source",
			Tradeoff:  "One array less per conversion of a node without fields, against a field list that two nodes share until one of them sets a field",
			Mechanism: "G310", Record: 185, Backends: pass.On(pass.BackendTypeScript),
			Witnesses: []string{"capture frames", "typed text fields"}},
		pass.Flag{Name: FrameReuse, Kind: pass.KindPrinter, Default: 1, Doc: "a rule's invocation in a TypeScript parser closes its capture frame, which a later frame of its size reuses",
			Tradeoff:  "One array less per invocation of a rule with captures, against a pool of closed frames that the parser keeps (at most 256 of a size) and the emptying of each frame at its close",
			Mechanism: "G330", Record: 190, Backends: pass.On(pass.BackendTypeScript),
			Witnesses: []string{"capture frames", "recovery"}},
		pass.Flag{Name: PopShrinks, Kind: pass.KindPrinter, Default: 1, Doc: "a TypeScript parser pops a shrink of a stack of at most four entries instead of storing the length of the array",
			Tradeoff:  "A loop of pops that V8 inlines against a store to the length that it runs in its runtime, and a comparison more for a shrink of more than four entries",
			Mechanism: "G340", Record: 191, Backends: pass.On(pass.BackendTypeScript),
			Witnesses: []string{"recovery", "capture frames"}},
		pass.Flag{Name: DeepCalls, Kind: pass.KindPrinter, Default: 1, Doc: "a TypeScript parser runs the rule calls of a deep nesting on a stack of generators on the heap, not on the host stack",
			Tradeoff:  "A second printed form of the rules on a cycle of the rule call graph and a comparison of the nesting in each recursive rule's call, against the host stack's limit on the nesting that a parse can reach",
			Mechanism: "G350", Record: 192, Backends: pass.On(pass.BackendTypeScript),
			Witnesses: []string{"recovery"}},
		pass.Flag{Name: OwnedConversion, Kind: pass.KindPrinter, Default: 1, Doc: "a TypeScript parser gives a fresh node that a rule's value makes the rule's named node type in place instead of copying it",
			Tradeoff:  "One node and its lists less per conversion of a node that nothing else holds, against a check of the node's freshness and shape at the end of each rule with a named node type",
			Mechanism: "G410", Record: 202, Backends: pass.On(pass.BackendTypeScript),
			Witnesses: []string{"capture frames", "typed text fields"}},
		pass.Flag{Name: PackedFailures, Kind: pass.KindPrinter, Default: 1, Doc: "a TypeScript parser returns the value of an action expression or of a composition of the library and its failure as one value, the failure an ActFailure, instead of an array of the two",
			Tradeoff:  "One array less per action and per composition that can fail, against a test of the class of the value where the failure is checked",
			Mechanism: "G420", Record: 203, Backends: pass.On(pass.BackendTypeScript),
			Witnesses: []string{"capture actions", "struct literals"}},
		pass.Flag{Name: SettledLimit, Kind: pass.KindPrinter, Default: 1, Doc: "a TypeScript parse with limit controls takes the length of the input for its default compute limit from the parser's prepared input instead of counting the input before the parse",
			Tradeoff:  "One pass less over an input of more than 1024 units, against a check of the limit when the parser has prepared its input",
			Mechanism: "G440", Record: 205, Backends: pass.On(pass.BackendTypeScript),
			Witnesses: []string{"capture frames", "recovery"}},
		pass.Flag{Name: GrowthInPlace, Kind: pass.KindPrinter, Default: 1, Doc: "a TypeScript parser reuses the record and the state of each left-recursion growth from the last growth at its depth, overwrites the seed of a growth outside a context in place, and makes the context state of a memoized call only when the call is in a context",
			Tradeoff:  "Fewer allocations per growth, per step of a growth and per call of a rule of a cycle, against the records and states of the deepest nesting of growths kept until the parse ends",
			Mechanism: "G430", Record: 204, Backends: pass.On(pass.BackendTypeScript),
			Witnesses: []string{"capture frames"}},
		pass.Flag{Name: LazyFields, Kind: pass.KindPrinter, Default: 1, Doc: "a TypeScript node keeps the values of its fields with a layout of their names shared by the nodes whose fields were set in the same order, and makes the records of its fields on the first read of fields instead of with each field it sets",
			Tradeoff:  "No record per field set and no array of records per node, against records made, and kept, on the first read of fields of a node",
			Mechanism: "G450", Record: 206, Backends: pass.On(pass.BackendTypeScript),
			Witnesses: []string{"capture actions", "struct literals"}},
		pass.Flag{Name: CarryFields, Kind: pass.KindPrinter, Default: 0, Experiment: true, Doc: "a TypeScript parser holds the carry of an Operators Rule in fields of the parser, which the printed code saves in locals and gives back from them, instead of an object for each carry",
			Tradeoff:  "No object for each iteration of the loop of an Operators Rule that matches its operators, against eight fields copied to locals where the carry is saved: at each activation and before each right operand",
			Mechanism: "G470", Record: 208, Backends: pass.On(pass.BackendTypeScript),
			Witnesses: []string{"capture frames", "capture actions", "equal bodies"}},
	)
}
