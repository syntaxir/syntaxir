<!-- generated:facts -->
# A200: Stream Capture Frame Reuse

- **Classification**: optimization ([design record 080](../../design/records/080-optimization-management.md))
- **Path scope**: Streams of the engine
- **Every parser of**: closure, recursive VM, iterative VM

| Control | Kind | Default | Profiles | State | Backends | Record |
|:--|:--|:--|:--|:--|:--|:--|
| `sxir_reference_stream_frames` | reference build tag | — | — | — | closure, recursive VM, iterative VM | [085](../logs/085-reuse-stream-capture-frames.md) |
<!-- /generated:facts -->

An emitted stream element no longer needs its capture frames. Each commit gives
them back to the parse's capture-frame stack, so the next element takes the same
storage.

## Mechanism and Invariants

The engine keeps capture frames on one stack per parse, and every call gives back
the frames it took when it ends. The frames that a `#stream` repetition takes
for its elements belong to the start rule's call, which lasts the whole stream;
the commit rewinds the stack to its top when the repetition began, clearing the
slots of the frames given back, so the frames of the start rule and of what
encloses the repetition stay. Results copy their captures and never keep a frame,
and the commit truncates the trail, so no undo entry names a frame given back.
Nodes and child and field slices are owned separately and are never reused
through this operation. A nil callback keeps ordinary collected repetition
behavior.

## Scope

Engine streaming in closure and both VMs. Generated Go streams give back the
frames of their delivered elements at each commit in the same way, on the frame
stack of the runtime library (A080), which this control does not select;
generated TypeScript streams keep no frame slabs and leave their storage to the
JavaScript garbage collector.

## Controls and Measurements

The build tag leaves the frames of the delivered elements taken until the start
rule's call ends, without a runtime selector. It is independent of the text and
prefix cleanup controls.

## Evidence and Implementation

Record 085 measures same-source CSV stream allocated volume falling about 12–13
MB/op on each engine; closure allocations fall from 308,050 to 306,050. Median
time ratios are 0.988/0.994/1.000 and ranges overlap parity. Unicode stream
cases also lower allocated volume. These results support scratch reuse, not a
clear broad speedup or removal of input/capture-value copying.

Evidence records: [085](../logs/085-reuse-stream-capture-frames.md).

Source owner: the engine's state package, which keeps the capture-frame stack
and the commit.

The [comparison policy](../../design/records/024-optimization-mechanism-controls.md)
distinguishes same-source controls, historical changes and full checkpoints.

Related mechanisms: [A220](A220-stream-prefix-isolation.md).

Related designs: [Bounded Stream Storage](../../design/implementation/stream-storage.md).

[Optimization Catalog](../README.md)
