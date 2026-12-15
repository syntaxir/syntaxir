<!-- generated:facts -->
# G420: Packed Failures of TypeScript Actions

- **Classification**: optimization ([design record 080](../../design/records/080-optimization-management.md))
- **Path scope**: The results of the actions of a TypeScript parser and of the compositions of its library that can fail
- **An eligible subset, named under Scope, of**: TypeScript

| Control | Kind | Default | Profiles | State | Backends | Record |
|:--|:--|:--|:--|:--|:--|:--|
| `ts-packed-failures` | setting (printer) | on | speed on, memory on, size on | adopted (speed, memory, size) | TypeScript | [203](../logs/203-packed-failures-of-typescript-actions.md) |
<!-- /generated:facts -->

A TypeScript parser returns the value of an action expression, or of a composition of its library that can fail, and
its failure as one value instead of an array of the two.

## Mechanism and Invariants

The printer of Exec IR prints a pair of a result and a failure as the result when the failure is null and as the
failure otherwise. A failure that is not null is an `ActFailure`, which no value of an action expression or result of
a composition is, so a test of the class tells the two apart. The failure of a pair that a statement binds reads as
that test, and a result that is returned with a failure reads and writes no state.

## Scope

Generated TypeScript: the action functions of a parser, its predicates and bindings, and the compositions of the
library that can fail.

## Controls and Measurements

With `ts-packed-failures` off, actions and compositions return arrays, and the library reads them. Every array that
the actions and compositions of the TypeScript benchmark workloads returned is gone with the setting on. A timed run
measured it together with the other four settings of records 202 to 206; the ratios are in record
[203](../logs/203-packed-failures-of-typescript-actions.md).

## Evidence and Implementation

Record [203](../logs/203-packed-failures-of-typescript-actions.md). Source owners: the printer of Exec IR (pairs with a
failure), the action printing and the library assembly in the TypeScript backend.

[Optimization Catalog](../README.md)
