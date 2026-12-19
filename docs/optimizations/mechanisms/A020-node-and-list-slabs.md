<!-- generated:facts -->
# A020: Node and List Slabs

- **Classification**: optimization ([design record 080](../../design/records/080-optimization-management.md))
- **Path scope**: Nodes and child lists of the engine, and of generated Go Node parsers outside the Document parses that may reuse earlier values
- **Every parser of**: closure, recursive VM, iterative VM, Go Node
- **Controls**: none yet; a release needs a control on every backend the mechanism acts on
<!-- /generated:facts -->

Allocating each Node and child list individually creates many small heap
objects. Parser-owned chunks amortize those allocations and collect repetition
children before copying the published list once.

## Mechanism and Invariants

`newNode`, node-list and field allocators carve storage from chunks. A result
retains the chunk containing its storage; returned cells cannot be recycled
merely because matching has finished. The temporary child stack is separate from
published child slices, whose capacity is constrained to avoid appends
overwriting a neighbor. Slab ownership trades fewer allocation objects for
possible retention of unused siblings.

## Scope

In closure, both VMs and generated Go Node construction. Typed Go uses a
distinct typed allocation policy. TypeScript arrays/objects do not implement
these Go slabs.

A generated Go Document parse that may reuse values of earlier parses, every
parse but the first and the first after its history is dropped, takes no
slab: each node, side record and list is allocated on its own
([record 104](../../design/records/104-document-reparse-values.md)). A slab
there would hold values that later parses reuse beside values that the next
edit replaces, and keep those alive, with what they reference, for as long as
the reused ones live.

## Controls and Measurements

No independent same-source Node/list slab-disable control is maintained. Typed
object/list controls operate on typed output and do not disable Node chunks.

## Evidence and Implementation

Record 006 reports JSON allocation counts from about 940k to 250k and 5–10%
lower sampled timing for its combined node/list/frame change. Record 011 ports
the storage to generated Go among other changes. These are historical combined
results, not current slab-only effects or guarantees of low retained heap.

Evidence records:
[006](../logs/006-slab-allocation-for-nodes-child-lists-and-frames-5d03bf2.md).

Source owners: [`parser.newNode, nodes, fields and
kids`](../../../internal/runtime/state/runtime.go), [`generated ptrSlab and node/list
allocation`](../../../pkg/runtime/libgo/lib.go).

The [comparison policy](../../design/records/024-optimization-mechanism-controls.md)
distinguishes same-source controls, historical changes and full checkpoints.

Related mechanisms: [A250](A250-typed-object-slabs.md), [A260](A260-typed-list-slabs.md).

Related designs: [Node Layout](../../design/implementation/node-layout.md).

[Optimization Catalog](../README.md)
