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
			Witnesses: []string{"guards"}},
		pass.Flag{Name: SpanlessValues, Kind: pass.KindPrinter, Default: 0, ChangesOutput: true, Doc: "return typed values without input ranges: no Span on structs and no range on any returned node, tuple and list nodes included; Error and Missing keep theirs (typed Go)",
			Tradeoff:  "Smaller retained and allocated typed output (16 bytes less per struct and per string or value node; tuple and list nodes keep their range only while the parse runs) against an API without positions: a position must be stated in the grammar",
			Mechanism: "A300", Record: 177, Backends: pass.On(pass.BackendTypedGo),
			Witnesses: []string{"guards"}},
		pass.Flag{Name: print.DirectReads, Kind: pass.KindPrinter, Default: 1, Doc: "read the next character of a code-point input in place, with the library's read as the fallback (Go)",
			Tradeoff:  "A read inlined into the body against a call of the library's read: faster parsing, a larger binary",
			Mechanism: "M080", Record: 152, Backends: pass.GeneratedGo,
			Witnesses: []string{"guards"}},
		pass.Flag{Name: print.LazyInputCount, Kind: pass.KindPrinter, Default: 1, Doc: "count the code points of the input for the default compute budget only when the parse spends the budget of a lower bound of them (Go)",
			Tradeoff:  "No pass over the input before the parse, against one count of it when a parse spends more than 256 units per byte; the decision and the limit error are those of the exact count",
			Mechanism: "G230", Record: 175, Backends: pass.GeneratedGo,
			Witnesses: []string{"guards"}},
	)
}
