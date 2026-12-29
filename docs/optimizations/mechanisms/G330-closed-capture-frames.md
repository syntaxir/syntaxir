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
closed, so a frame that is given out holds nothing of its former use. A frame that a repetition or a line of an
Operators Rule opens is not closed, so no later frame reuses it. A stream's release of the trail keeps the entries
below the length that the trail had when the repetition began, so the call of the start rule, which encloses every
release, does not end with entries of its frame above its mark.

The memory count holds the capture frames as a working stack: the frames in use, at the most they have been at
once ([Memory Limit](../../../spec/runtime/parsing.md#memory-limit)). A call takes the level of the stack before it opens a
frame (`frame.top`) and restores it when it ends (`frame.rewind`), which gives back every frame that it opened,
those of its repetitions and operator lines included; a stream restores the level at each release to that at the
start of its repetition. Calls one after another count the frame of one, and nested calls count one for each
level. The level counts frames as they are opened and not as they are closed or reused, so the parse's units and
limits do not depend on the setting. The closed frames that the library keeps are bounded for each size by itself,
whatever the nesting: at most 4,096 frames of 34,816 slots together, a constant that the count leaves out.

## Scope

Generated TypeScript, in the library: the invocations of rules with captures, in every mode (the
resumable form closes at its end too).

## Controls and Measurements

With `ts-frame-reuse` off, the library is assembled without the call of `freeFrame` and without the lookup of a
closed frame, the reference form. Time is not yet measured in a window.

## Evidence and Implementation

Record [190](../logs/190-closed-capture-frames-of-typescript-rule-invocations.md). Source owners: `invoke` in
internal/ir/code/exec/compose, the printing of `frame.close` and the library assembly in the TypeScript
backend, the frame pool in its library. The Go typed runtime does the same
([A180](A180-typed-frame-reuse.md)).

[Optimization Catalog](../README.md)
