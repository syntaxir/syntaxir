<!-- generated:facts -->
# G330: Closed Capture Frames of TypeScript Rule Invocations

- **Classification**: optimization ([design record 080](../../design/records/080-optimization-management.md))
- **Path scope**: Capture frames of the rules of a TypeScript parser
- **An eligible subset, named under Scope, of**: TypeScript

| Control | Kind | Default | Profiles | State | Backends | Record |
|:--|:--|:--|:--|:--|:--|:--|
| `ts-frame-reuse` | setting (printer) | on | speed on, memory on, size on | adopted (speed, memory, size) | TypeScript | [190](../logs/190-closed-capture-frames-of-typescript-rule-invocations.md) |
<!-- /generated:facts -->

The invocation of a rule with captures closes its capture frame when it ends, and the next frame of the same
size is that frame, emptied, instead of a new array.

## Mechanism and Invariants

`invoke`, printed from the Exec IR function of the same name, ends with `frame.close` of the frame it opened
(spec/exec-ir/operations.md). The operation requires that no trail entry and no current frame refer to the
frame, and `invoke` has made both true by then: it dropped the trail entries of the invocation, made the
caller's frame current, and made the value of the rule from the frame, which copies the captures. The
library keeps the closed frames of each size up to 16 slots, at most 256 of a size, each emptied when it is
closed, so a frame that is given out holds nothing of its former use. A frame that a repetition of the printed
parser opens is never closed and keeps its text. A stream's release of the trail keeps the entries below the length that the trail had when the
repetition began, so the call of the start rule, which encloses every release, does not end with entries of its
frame above its mark. The frames of each size are counted by the memory limit as a working stack by its
capacity, the most frames of the size open at once, whether a frame is new or reused, so the parse's units and
limits do not depend on the setting.

## Scope

Generated TypeScript, in the library: the invocations of rules with captures, in every mode (the
resumable form closes at its end too).

## Controls and Measurements

With `ts-frame-reuse` off, the library is assembled without the keeping of a closed frame in `freeFrame` and
without the lookup of one in `slotFrame`, the reference form; invocations still close their frames, which the
count follows. Time is not yet measured in a window.

## Evidence and Implementation

Record [190](../logs/190-closed-capture-frames-of-typescript-rule-invocations.md). Source owners: `invoke` in
internal/ir/code/exec/compose, the printing of `frame.close` and the library assembly in the TypeScript
backend, the frame pool in its library. The Go typed runtime does the same
([A180](A180-typed-frame-reuse.md)).

[Optimization Catalog](../README.md)
