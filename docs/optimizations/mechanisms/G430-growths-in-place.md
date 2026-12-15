<!-- generated:facts -->
# G430: Growths in Place in TypeScript Parsers

- **Classification**: optimization ([design record 080](../../design/records/080-optimization-management.md))
- **Path scope**: The records, states and seeds of the left-recursion growths of a TypeScript parser, and the context states of its calls of rules of a cycle
- **An eligible subset, named under Scope, of**: TypeScript

| Control | Kind | Default | Profiles | State | Backends | Record |
|:--|:--|:--|:--|:--|:--|:--|
| `ts-growth-in-place` | setting (printer) | on | speed on, memory on, size on | adopted (speed, memory, size) | TypeScript | [204](../logs/204-growths-in-place-in-typescript-parsers.md) |
<!-- /generated:facts -->

A TypeScript parser reuses the records and states of its left-recursion growths, grows the seed of a growth outside a
context in place, and makes the context state of a call of a rule of a cycle only when the call is in a context.

## Mechanism and Invariants

A growth takes the record and the state of the last growth at its index in the stack of growths, which has ended, and
a new failed seed, since the result that the last growth returned stays unchanged. A step that grows a growth outside a
context overwrites its seed, which no table keeps; the seeds of a growth in a context stay new, since a table can keep
them. A call that is not in a context has the context state `noCtx`, which is the same as its own for every operation.

## Scope

Generated TypeScript parsers of grammars with left recursion: their growths, and the memoized calls of rules of a cycle
while a growth is in progress.

## Controls and Measurements

With `ts-growth-in-place` off, each growth, each grown step and each entered call makes its objects. On the
Arith_LeftRec workload the growths make 21,340 objects instead of 155,204. A timed run measured it together with the
other four settings of records 202 to 206; the ratios are in record
[204](../logs/204-growths-in-place-in-typescript-parsers.md).

## Evidence and Implementation

Record [204](../logs/204-growths-in-place-in-typescript-parsers.md). Source owners: the growths and the context entry of
the TypeScript library, and the printing of `ctx.enter` in the TypeScript backend. The Go library writes its records
in place in the same way (the context memo of the Go library).

[Optimization Catalog](../README.md)
