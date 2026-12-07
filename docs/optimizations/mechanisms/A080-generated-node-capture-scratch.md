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

Generated Node parsing takes capture frames and slot arrays that live while
their call runs but not with the returned result. A stack of reusable chunks,
which the parser keeps for its next parse, reduces repeated scratch allocation.

## Mechanism and Invariants

The library keeps the capture frames of a parse on one stack, as the engines
do, and every call gives back the frames it took when it ends, whether it
matched or not: the rule invocation, the plain invocation and the plain calls
that generated code prints. A frame is dead by then: the value copies the
captures it keeps, the call cuts the trail back to where it began, and an
Operators Rule's carry ends with its activation. Giving frames back clears them
and their slots, so the next call takes the same storage and the stack keeps no
value of an earlier frame alive. Chunks never move while a frame is live; a
frame of more slots than a chunk takes a chunk of its own, which a later larger
frame may replace once nothing above the top lives in it. The memory count holds
the stack by its capacity, and a parse with a finite memory limit starts from an
empty stack. At the end of a parse the stack keeps its leading chunks within the
parser's scratch keep budget ([A160](A160-whole-input-scratch-pooling.md)) and
drops the others uncleared; a parse that ended early clears the kept chunks up
to the top it left, and undo and saved references are cleared. Published Nodes
remain in independent result slabs. The budget bounds retained reusable scratch,
not peak parsing memory.

## Scope

Generated Go Node parsing, and recognition where a rule has captures: the recognizer takes its
frames from the same parser. Typed Go frames come from the typed parser's own pool, and engine/VM
execution and TypeScript retain their separate allocators.

## Controls and Measurements

The build tag `sxir_reference_node_frames` builds the Go library of generated parsers with the former
allocator: each parse takes its capture frames from a slab of its own, gives none back, and the parser keeps
no frame scratch for its next parse. The default and reference builds parse the same generated source, so the
comparison is same-source; in the reference build the marks and rewinds of the calls do nothing.

The test build `sxir_frame_poison` checks that the frames given back are dead, as it does for the engines: each
frame is storage of its own, a frame given back is marked dead and its slots hold a value that no parse builds,
and the library panics where it uses such a frame, reads such a value or rewinds to a mark above the top of
the stack. The tests of the generated parsers build them against a copy of the library with the poisoning on
and compare them with the engine where frames stay live across calls: an Operators Rule's carry and its failed
operator parts, left recursion, recovery, missing tokens, actions that read captures after calls, and a
stream's commits beside the calls' own rewinds. A negative control gives a call's frames back before its value
is built, which the reuse of the default build can hide, and requires the poisoned parsers to fail.

## Evidence and Implementation

Record 092 measures capture-heavy Node parsing medians around 0.86–0.95 of its
historical parent and lower allocation volume. An initial full XML sample is
slower despite 15–17% fewer allocated bytes; later same-source rechecks favor
scratch medians, with some ranges including parity. A field-layout control is
inconclusive. These scoped observations support reusable scratch while retaining
GC-sensitive uncertainty, rather than a general speed claim. Record 092 measured
append-only scratch, which kept every frame until the parse returned; giving
frames back at the end of each call has no measurement of its own yet.

Evidence records: [092](../logs/092-reuse-generated-node-capture-scratch.md).

Source owners: [`node frame/slot scratch and parser
release`](../../../pkg/runtime/libgo/lib.go), [`capture scratch
checks`](../../../internal/backend/codegen/golang/print/gengo_frame_scratch_test.go).

The [comparison policy](../../design/records/024-optimization-mechanism-controls.md)
distinguishes same-source controls, historical changes and full checkpoints.

Related mechanisms: [A020](A020-node-and-list-slabs.md), [A160](A160-whole-input-scratch-pooling.md).

[Optimization Catalog](../README.md)
