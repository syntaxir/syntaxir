<!-- generated:facts -->
# A080: Generated Node Capture Scratch

- **Classification**: optimization ([design record 080](../../design/records/080-optimization-management.md))
- **Path scope**: Capture frames of generated Go Node parsers and recognizers
- **Every parser of**: Go Node
- **An eligible subset, named under Scope, of**: Go recognizer

| Control | Kind | Default | Profiles | State | Backends | Record |
|:--|:--|:--|:--|:--|:--|:--|
| `sxir_reference_node_frames` | reference build tag | — | — | — | Go Node, Go recognizer | [092](../logs/092-reuse-generated-node-capture-scratch.md) |
<!-- /generated:facts -->

Generated Node parsing creates temporary capture frames and slot arrays that
need to live through parsing but not with the returned result. Separate reusable
arenas reduce repeated scratch allocation.

## Mechanism and Invariants

Frame and slot arenas are stable and append-only during a parse; individual
frames are never recycled at ordinary rule return. At the end of a parse the
arenas keep their leading chunks within the parser's scratch keep budget
([A160](A160-whole-input-scratch-pooling.md)), clear only the kept chunks that
the parse used, and drop the others uncleared; undo and saved references are
cleared. Unusually large scopes use exact unretained allocations. Published Nodes
remain in independent result slabs. The budget bounds retained reusable scratch,
not peak parsing memory.

## Scope

Generated Go Node parsing, and recognition where a rule has captures: the recognizer takes its
frames from the same parser. Typed Go frames come from the typed parser's own pool, and engine/VM
execution and TypeScript retain their separate allocators.

## Controls and Measurements

The build tag `sxir_reference_node_frames` builds the Go library of generated parsers with the former
allocator: each parse takes its capture frames from a slab of its own, and the parser keeps no frame
scratch for its next parse. The default and reference builds parse the same generated source, so the
comparison is same-source; the reference keeps the parser field of the scratch, unused.

## Evidence and Implementation

Record 092 measures capture-heavy Node parsing medians around 0.86–0.95 of its
historical parent and lower allocation volume. An initial full XML sample is
slower despite 15–17% fewer allocated bytes; later same-source rechecks favor
scratch medians, with some ranges including parity. A field-layout control is
inconclusive. These scoped observations support reusable scratch while retaining
GC-sensitive uncertainty, rather than a general speed claim.

Evidence records: [092](../logs/092-reuse-generated-node-capture-scratch.md).

Source owners: [`node frame/slot scratch and parser
release`](../../../pkg/runtime/libgo/lib.go), [`capture scratch
checks`](../../../internal/backend/codegen/golang/print/gengo_frame_scratch_test.go).

The [comparison policy](../../design/records/024-optimization-mechanism-controls.md)
distinguishes same-source controls, historical changes and full checkpoints.

Related mechanisms: [A020](A020-node-and-list-slabs.md), [A160](A160-whole-input-scratch-pooling.md).

[Optimization Catalog](../README.md)
