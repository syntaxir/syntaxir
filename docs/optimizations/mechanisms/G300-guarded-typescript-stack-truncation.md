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
when `a` is longer, and the printer prints calls of it. For `n <= a.length` the array after a truncation is the same with or without the
guard. For `n > a.length` the guard stores nothing where the bare store would pad the array with holes; that is safe
because every `n` passed is a length recorded earlier from the same array, and marks nest, so the array is never shorter than a live mark, so the
case does not occur. So values, errors and charged units do not change.

## Scope

Generated TypeScript, in the library and in printed code. The setting acts on the library being printed (embedded
or `-lib only`); a parser that imports its library (`LibImport`) carries none, so the setting does not change it.
Go truncates slices without a runtime call.

## Controls and Measurements

With `ts-guarded-lengths` off, the generator assembles the library with the bare store `a.length = n;` as the body
of `truncate`; the printed parser is the same text. Time is not measured.

## Evidence and Implementation

Record [184](../logs/184-guarded-typescript-stack-truncation.md). Source owners: the library assembly and the
printer of the TypeScript backend.

[Optimization Catalog](../README.md)
