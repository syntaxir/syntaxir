<!-- generated:facts -->
# G300: Guarded TypeScript Stack Truncation

- **Classification**: optimization ([design record 080](../../design/records/080-optimization-management.md))
- **Path scope**: Truncations of the trail, recovered errors and other stacks of a TypeScript parse
- **An eligible subset, named under Scope, of**: TypeScript

| Control | Kind | Default | Profiles | State | Backends | Record |
|:--|:--|:--|:--|:--|:--|:--|
| `ts-guarded-lengths` | setting (printer) | on | speed on, memory on, size on | adopted (speed, memory, size) | TypeScript | [184](../logs/184-guarded-typescript-stack-truncation.md) |
<!-- /generated:facts -->

A generated TypeScript parser shortens its stacks only when they are longer, because V8 runs every store to an
array's length in its runtime, even one that keeps the length.

## Mechanism and Invariants

V8 runs every store to the length of an array in its runtime, even a store that keeps the length. A TypeScript
parse truncates its trail, recovered errors and other stacks at every backtracking point and rule return, where
they mostly have the length already. The library truncates through `truncate(a, n)`, which stores the length only
when `a` is longer, and the printer prints calls of it. The array after a truncation is the same with or without the
guard, so values, errors and charged units do not change.

## Scope

Generated TypeScript, in the library and in printed code. Go truncates slices without a runtime call.

## Controls and Measurements

With `ts-guarded-lengths` off, the generator assembles the library with the bare store `a.length = n;` as the body
of `truncate`; the printed parser is the same text. Time is not yet measured in a window.

## Evidence and Implementation

Record [184](../logs/184-guarded-typescript-stack-truncation.md). Source owners: the library assembly and the
printer of the TypeScript backend.

[Optimization Catalog](../README.md)
