<!-- generated:facts -->
# A270: Shared Empty Capture Frame

- **Classification**: optimization ([design record 080](../../design/records/080-optimization-management.md))
- **Path scope**: Scopes without captures
- **An eligible subset, named under Scope, of**: closure, recursive VM, iterative VM, Go Node, Go recognizer, typed Go, TypeScript

| Control | Kind | Default | Profiles | State | Backends | Record |
|:--|:--|:--|:--|:--|:--|:--|
| `empty-scopes` | setting (build) | on | speed on, memory on, size on | adopted (speed, memory, size) | closure, recursive VM, iterative VM, Go Node, Go recognizer, typed Go, TypeScript | [161](../logs/161-the-empty-scopes-setting.md) |
<!-- /generated:facts -->

A scope with no capture slots needs no frame storage of its own. One empty frame,
which nothing writes, can stand for all of its frames.

## Mechanism and Invariants

The frame is shared only for scopes without slots and is never written. Captured
scopes keep their own slot arrays and rollback. A plain call opens no frame and
leaves the caller's frame current, while a call through the call protocol, an
Operators Rule line and a repetition element with a scope of its own open the
shared frame when their scope has no slots. Complete layout collectors must count
required dead or nil slots before deciding that a scope is empty. A recognizer's
repetition element can have an empty scope, since it keeps no captures.

## Scope

Capture-free scopes in the closure engine, both VMs, generated Go Node,
recognition and typed Go, and TypeScript. A function that keeps its captures in
locals instead of frames opens no frame, so the mechanism does not reach it.

## Controls and Measurements

`empty-scopes` off makes the build of the Core IR mark each scope without slots
that opens a frame (`FreshFrame`), so that each of its evaluations opens a frame
of its own. The rule table of a compiled module, the scope table entries of its
`NEWFRAME` instructions and the tables of the generated parsers carry the mark;
the generated code of an unmarked scope is unchanged. Bisection asks about each
such scope, labeled by its rule and part (`rule`, `rule/lineN`, `rule/repeatN`).
Record 161 lists where the mark is read while a parser runs and measures the
setting within each profile. The engines and generated Go Node parsers and
recognizers take their frames from a stack that reuses the frames of ended
calls, so there the setting trades the frames a parse holds at once and the
work of taking and clearing them, not allocations; in typed Go, which reuses
only frames with slots, and in TypeScript, it still trades the frame storage of
each evaluation.

## Evidence and Implementation

Record 001 lists the empty-frame mechanism among combined changes; 019 measures
a broader capture-free call path. Record 161 compares the setting on and off
from the same source.

Evidence records:
[001](../logs/001-value-free-rule-bodies-value-free-twins-transient-rules-0b2c903.md),
[019](../logs/019-a-plain-call-path-for-unmemoized-rules-without-captures.md),
[161](../logs/161-the-empty-scopes-setting.md).

Source owners: the decision in the build of the Core IR (the front end's
elaborate package), [`EmptyFrame`](../../../internal/runtime/state/runtime.go),
[`ScopeFrame`](../../../internal/runtime/state/alloc.go), [`OpenFrame` and
`FreshFrame` of the generated library](../../../pkg/runtime/libgo/lib.go),
[`Parser.openFrame`](../../../internal/backend/codegen/typescript/lib/lib.ts).

The [comparison policy](../../design/records/024-optimization-mechanism-controls.md)
distinguishes same-source controls, historical changes and full checkpoints.

Related mechanisms: [M050](M050-plain-rule-calls.md), [A180](A180-typed-frame-reuse.md).

[Optimization Catalog](../README.md)
