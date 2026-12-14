<!-- generated:facts -->
# G330: Closed Capture Frames of TypeScript Rule Invocations

- **Classification**: optimization ([design record 080](../../design/records/080-optimization-management.md))
- **Path scope**: Capture frames of the rules of a TypeScript parser
- **An eligible subset, named under Scope, of**: TypeScript

| Control | Kind | Default | Profiles | State | Backends | Record |
|:--|:--|:--|:--|:--|:--|:--|
| `ts-frame-reuse` | setting (printer) | on | speed on, memory on, size on | adopted (speed, memory, size) | TypeScript | [190](../logs/190-closed-capture-frames-of-typescript-rule-invocations.md) |
<!-- /generated:facts -->

The capture frames of a TypeScript parser are on a stack of frames of each size, which each rule's call gives
back to when it ends. With the reuse, a frame given back is taken again for the next frame of its size, emptied,
instead of a new array.

## Mechanism and Invariants

`invoke` and `invokePlain`, printed from the Exec IR functions of the same names, and the printed plain calls
take the mark of the stack (`frame.top`) when they begin and give back the frames taken since
(`frame.rewind`) when they end (spec/exec-ir/operations.md): the rule's own frame, and those of the repetition
elements and operator lines that its body opened. The operation requires that no trail entry and no current
frame refer to those frames, and the call has made both true by then: it dropped the trail entries of the call,
made the caller's frame current, and made the value of the rule, which copies the captures it keeps. A frame is
emptied when it is given back, so a frame that is taken again holds nothing of its former use. A stream gives
back, at each release, the frames that its delivered elements took, down to the mark of the stack when its
repetition began, and keeps the trail entries below the trail's length then, so the call of the start rule,
which encloses every release, keeps its own frames and entries. The stack itself is the contract: the frames of
each size are counted by the memory limit as a working stack by its capacity, the most frames of the size open
at once, whether a frame is new or reused, so the parse's units and limits do not depend on the setting.

## Scope

Generated TypeScript, in the library and the printed calls: the frames of rules, repetition elements and
operator lines, in every mode (the resumable form gives back at its end too).

## Controls and Measurements

With `ts-frame-reuse` off, the library is assembled with the reference form of `takeFrame`, which makes a new
frame in the place of a frame given back instead of taking it again; the stack and its count are the same. Time
is not yet measured in a window for the stack of frames.

## Evidence and Implementation

Record [190](../logs/190-closed-capture-frames-of-typescript-rule-invocations.md), and design record
[094](../../design/records/094-explicit-frames-for-nested-rule-calls.md) for the stack. Source owners: `invoke`
in internal/ir/code/exec/compose, the printing of `frame.top` and `frame.rewind` and the library assembly in
the TypeScript backend, the stack of frames in its library. The Go typed runtime reuses its frames
([A180](A180-typed-frame-reuse.md)).

[Optimization Catalog](../README.md)
