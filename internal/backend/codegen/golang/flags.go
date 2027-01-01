package golang

import (
	"syntaxir.dev/sxir/internal/backend/codegen/golang/print"
	"syntaxir.dev/sxir/internal/pass"
)

// The parameters that only the Go printer reads, which print-go declares.
const (
	TypedObjectSlabs     = "typed-object-slabs"
	TypedListSlabs       = "typed-list-slabs"
	TypedOutputBootstrap = "typed-output-bootstrap"
	TypedChunkGrowth     = "typed-chunk-growth"
	SpanlessValues       = "spanless-values"
)

// TypedDirectRules is the parameter of the decision of a Go parser (Target.Decide), which the split
// of its tables declares: on, the typed entry points of a rule whose every value has a Go type of its
// own build the values directly with the typed library; off, they convert the Node result of the
// rule. Each such rule is one site, a TypedEntry.
const TypedDirectRules = "typed-direct-rules"

// TypedEntry is a site of TypedDirectRules: the name of a typed rule that a typed entry point enters,
// which names the site in the label of the decision.
type TypedEntry string

// SiteLabel names the site by its rule.
func (e TypedEntry) SiteLabel() string { return string(e) }

func init() {
	pass.Register(
		pass.Flag{Name: TypedObjectSlabs, Kind: pass.KindStorage, Default: 1, Doc: "allocate typed objects in slabs (typed Go)",
			Tradeoff:  "Fewer allocations against memory: an object that escapes keeps the unused objects of its chunk",
			Mechanism: "A250", Record: 136, Backends: pass.On(pass.BackendTypedGo),
			Witnesses: []string{"guards"}},
		pass.Flag{Name: TypedListSlabs, Kind: pass.KindStorage, Default: 1, Doc: "allocate typed lists in slabs (typed Go)",
			Tradeoff:  "Fewer allocations against memory, as for objects",
			Mechanism: "A260", Record: 136, Backends: pass.On(pass.BackendTypedGo),
			Witnesses: []string{"guards"}},
		pass.Flag{Name: TypedOutputBootstrap, Kind: pass.KindStorage, Default: 1, Doc: "size the first slab of the typed output from the input (typed Go)",
			Tradeoff:  "A small parse keeps little memory, against a few allocations before the slabs start",
			Mechanism: "A070", Record: 136, Backends: pass.On(pass.BackendTypedGo),
			Witnesses: []string{"guards", "typed text fields"}, ActsWith: []string{TypedObjectSlabs, TypedListSlabs}},
		pass.Flag{Name: TypedChunkGrowth, Kind: pass.KindStorage, Default: 1, Doc: "grow the slabs of typed values with the values allocated before them (typed Go)",
			Tradeoff:  "Allocations that grow with the logarithm of the output against an unused tail of at most 1/33 of the values",
			Mechanism: "A280", Record: 139, Backends: pass.On(pass.BackendTypedGo),
			Witnesses: []string{"guards", "typed text fields"}, ActsWith: []string{TypedObjectSlabs, TypedListSlabs}},
		pass.Flag{Name: TypedDirectRules, Kind: pass.KindBackend, Default: 1, Doc: "build the typed values of an entry point's rule directly while parsing, for a rule whose every value has a Go type of its own (typed Go)",
			Tradeoff:  "A typed table beside the Node rules against a Node tree and a conversion walk of it: far fewer allocations, more memory retained by the values; a typed-only parser is smaller with it",
			Mechanism: "A060", Record: 160, Backends: pass.On(pass.BackendTypedGo),
			Witnesses: []string{"guards"}},
		pass.Flag{Name: SpanlessValues, Kind: pass.KindPrinter, Default: 0, ChangesOutput: true, Doc: "return typed values without input ranges: no Span on structs and no range on any returned node, tuple and list nodes included; Error and Missing keep theirs (typed Go)",
			Tradeoff:  "Smaller retained and allocated typed output (16 bytes less per struct and per string or value node; tuple and list nodes keep their range only while the parse runs) against an API without positions: a position must be stated in the grammar",
			Mechanism: "A300", Record: 177, Backends: pass.On(pass.BackendTypedGo),
			Witnesses: []string{"guards"}},
		pass.Flag{Name: StaticOperators, Kind: pass.KindBackend, Default: 1, Doc: "run each Operators Rule through functions of its own, the library's compositions built for its table: the lines tried in declaration order without the table walk, each by a direct call (Go)",
			Tradeoff:  "Faster Operators Rules against a larger generated file: six to seven functions per Operators Rule and table",
			Mechanism: "G550", Record: 219, Backends: pass.GeneratedGo,
			Witnesses: []string{"equal bodies"}},
		pass.Flag{Name: ReturnedOperators, Kind: pass.KindBackend, Default: 1, Doc: "leave the outcome that ends a level of an Operators Rule to the level that called it, in place of a carry that every level saves and restores, in a rule whose operands and operators always consume input (Go)",
			Tradeoff:  "Fewer copies of the match of an operator at each level, against a second form of the functions of an Operators Rule",
			Mechanism: "G700", Record: 253, Backends: pass.GeneratedGo, ActsWith: []string{StaticOperators},
			Witnesses: []string{"equal bodies"}},
		pass.Flag{Name: OperatorLineState, Kind: pass.KindBackend, Default: 1, Doc: "save, restore and pass on only the state that the lines of an Operators Rule can change: the cut flag, the variables, the recovered errors and the captures, each where a line has it (Go)",
			Tradeoff:  "Fewer copies of state that no line changes, against functions that differ with the lines of a rule",
			Mechanism: "G710", Record: 254, Backends: pass.GeneratedGo, ActsWith: []string{StaticOperators},
			Witnesses: []string{"equal bodies"}},
		pass.Flag{Name: print.DirectReads, Kind: pass.KindPrinter, Default: 1, Doc: "read the next character of a code-point input in place, and the ASCII stretch of a scan loop, with the library's read as the fallback (Go)",
			Tradeoff:  "A read inlined into the body against a call of the library's read: faster parsing, a larger binary",
			Mechanism: "M080", Record: 152, Backends: pass.GeneratedGo,
			Witnesses: []string{"guards"}},
		pass.Flag{Name: print.LazyInputCount, Kind: pass.KindPrinter, Default: 1, Doc: "count the code points of the input for the default compute budget only when the parse spends the budget of a lower bound of them (Go)",
			Tradeoff:  "No pass over the input before the parse, against one count of it when a parse spends more than 256 units per byte; the decision and the limit error are those of the exact count",
			Mechanism: "G230", Record: 175, Backends: pass.GeneratedGo,
			Witnesses: []string{"guards"}},
		pass.Flag{Name: print.FastTier, Kind: pass.KindBackend, Default: 1, Doc: "give Recognize, Parse and ParseValue a fast tier whose functions keep the position in a local and leave out the diagnostics, run first on a host parser, with the exact tier for a parse it does not complete (Go)",
			Tradeoff:  "A second copy of the code of the recognizer, of the rules that build nodes and of the typed rules against the call protocol, the expectations and the position in memory on every successful parse: on JSON, XML and CSV, less than half the instructions for trees and about a quarter fewer for typed values, against source of up to twice the size. A failing parse runs twice: up to 1.83 times the instructions and 1.85 times the allocated bytes on those grammars, so turn it off for a caller that mostly parses invalid input. A parse with a finite Memory limit does not use it. It is off in the `size` profile",
			Mechanism: "G480", Record: 212, Backends: pass.GeneratedGo,
			Witnesses: []string{"class tables"}},
	)
}
