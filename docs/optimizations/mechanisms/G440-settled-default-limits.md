<!-- generated:facts -->
# G440: Settled Default Limits of TypeScript Parses

- **Classification**: optimization ([design record 080](../../design/records/080-optimization-management.md))
- **Path scope**: The default compute limit of a TypeScript parse, from the length of the input that its parser prepared
- **An eligible subset, named under Scope, of**: TypeScript

| Control | Kind | Default | Profiles | State | Backends | Record |
|:--|:--|:--|:--|:--|:--|:--|
| `ts-settled-limit` | setting (printer) | on | speed on, memory on, size on | adopted (speed, memory, size) | TypeScript | [205](../logs/205-settled-default-limits-of-typescript-parses.md) |
<!-- /generated:facts -->

A TypeScript parse under the default compute limit takes the length of its input from the parser's preparation of
the input instead of counting the input first.

## Mechanism and Invariants

The options of a parse leave the default compute limit at its floor and mark it to settle; the parser, once it has
prepared its input, raises the limit to the default limit of the length it prepared, in the parse's unit. The limit
rises before any unit is charged, so every parse sees the limit of its input, as with the count.

## Scope

Generated TypeScript parsers with limit controls, in a parse or a Document parse under the default compute limit. A
requested limit, an unlimited parse and a stream, whose limit rises with the input it demands, are unchanged.

## Controls and Measurements

With `ts-settled-limit` off, the options count the input in the parse's unit before the parse. With it on, a parse of
a string input reads it once less. A timed run measured it together with the other four settings of records 202 to
206; the ratios are in record [205](../logs/205-settled-default-limits-of-typescript-parses.md).

## Evidence and Implementation

Record [205](../logs/205-settled-default-limits-of-typescript-parses.md). Source owners: the resolution of the options
and the parser's preparation of its input in the TypeScript library, and `BudgetControl.settle`.

Related mechanisms: [G110](G110-one-pass-code-point-preparation.md).

[Optimization Catalog](../README.md)
