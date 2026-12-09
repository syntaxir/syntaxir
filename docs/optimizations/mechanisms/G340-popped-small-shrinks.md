<!-- generated:facts -->
# G340: Popped Small Shrinks of TypeScript Stacks

- **Classification**: optimization ([design record 080](../../design/records/080-optimization-management.md))
- **Path scope**: Truncations of the stacks of a TypeScript parse by at most four entries
- **An eligible subset, named under Scope, of**: TypeScript

| Control | Kind | Default | Profiles | State | Backends | Record |
|:--|:--|:--|:--|:--|:--|:--|
| `ts-pop-shrinks` | setting (printer) | on | speed on, memory on, size on | adopted (speed, memory, size) | TypeScript | [191](../logs/191-popped-small-shrinks-of-typescript-stacks.md) |
<!-- /generated:facts -->

`truncate` pops a shrink of at most four entries and stores the length of the array only for a longer one.

## Mechanism and Invariants

A parse truncates its stacks (trail, child values, recovered errors) at every backtracking point and rule
return. The shrink is mostly of none or a few entries, and V8 runs a store to the length of an array in its runtime,
while `pop` has an inlined fast path. `truncate` pops while the array is longer than n if the difference is at most
four, which for a difference of zero or less does nothing, and otherwise stores the length after the guard of
[G300](G300-guarded-typescript-stack-truncation.md). The result is the same array as the store makes.

## Scope

Generated TypeScript, in the library.

## Controls and Measurements

With `ts-pop-shrinks` off, the library is assembled without the popping line: `truncate` is the guarded store that
`ts-guarded-lengths` selects. Time is not yet measured in a window.

## Evidence and Implementation

Record [191](../logs/191-popped-small-shrinks-of-typescript-stacks.md). Source owner: `truncate` in the
TypeScript library and its assembly.

[Optimization Catalog](../README.md)
