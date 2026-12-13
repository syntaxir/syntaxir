<!-- generated:facts -->
# G470: Carry Fields of TypeScript Parsers

- **Classification**: optimization ([design record 080](../../design/records/080-optimization-management.md))
- **Path scope**: The carries of the Operators Rules of a TypeScript parser: fields of the parser, and locals where the library saves a carry
- **An eligible subset, named under Scope, of**: TypeScript

| Control | Kind | Default | Profiles | State | Backends | Record |
|:--|:--|:--|:--|:--|:--|:--|
| `ts-carry-fields` | setting (printer) | off | speed off, memory off, size off | experiment | TypeScript | [208](../logs/208-carry-fields-of-typescript-parsers.md) |
<!-- /generated:facts -->

A TypeScript parser holds the carry of an Operators Rule in fields of the parser, and the printed code of the
library saves a carry in locals, so that no carry is an object of its own.

## Mechanism and Invariants

The carry of the running activation is eight fields of the parser: the settled outcome, its position, nesting,
insertion, environment and cut failure, and the operator and minimum of a recorded failure. The position is -1 for
no carry, and the outcome, the environment and the operator are then null. Where a composition saves the carry, at
the start of an activation and before a right operand, the printed code copies the fields to locals, and gives the
carry back by copying them to the fields; keeping a carry, recording a failure and dropping the carry write the
fields.

## Scope

The Operators Rules of generated TypeScript parsers, in a parse, a Document parse and a stream.

## Controls and Measurements

With `ts-carry-fields` off, each carry is an object. With it on, a parse of the TypeScript benchmarks makes no carry
object. Time is not yet measured in a window.

## Evidence and Implementation

Record [208](../logs/208-carry-fields-of-typescript-parsers.md). Source owners: the carry of the TypeScript library's
`Parser` and the printing of the carry operations of the Exec IR (`opr.carry`, `opr.setCarry`).

[Optimization Catalog](../README.md)
