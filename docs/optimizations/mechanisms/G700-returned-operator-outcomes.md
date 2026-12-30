<!-- generated:facts -->
# G700: Returned Operator Outcomes

- **Classification**: optimization ([design record 080](../../design/records/080-optimization-management.md))
- **Path scope**: Operators Rules of generated Go parsers whose operands and operators always consume input
- **An eligible subset, named under Scope, of**: Go Node, Go recognizer, typed Go

| Control | Kind | Default | Profiles | State | Backends | Record |
|:--|:--|:--|:--|:--|:--|:--|
| `returned-operators` | setting (backend) | on | speed on, memory on, size on | adopted (speed, memory, size) | Go Node, Go recognizer, typed Go | [253](../logs/253-returned-operator-outcomes.md) |
<!-- /generated:facts -->

Each level of an Operators Rule ends at an operator that it does not apply, and the level around it goes on with that
operator. The levels share it through a carry, whose key every iteration compares and which every level saves around a
right operand. Where every operand and operator consumes input, the place in the loop already says when the outcome is
known, and this mechanism passes it on directly.

## Mechanism and Invariants

A level records the outcome that ends it, the longest operator match or none, in a register of the parser. The level
around it takes that outcome in the iteration after its right operand, or in its first iteration after a prefix
application, without a test. An iteration after an operand line or a postfix operator evaluates the trivia and the
operators and records what it finds. A failed right operand records that no operator applies. The carry is neither
read nor written.

The parse makes the same matches in the same order, so results, errors, expectations, compute units and memory counts
are those of the form with the carry. [Design record
087](../../design/records/087-operator-terminals-and-selection.md#returned-outcomes) gives the argument.

## Scope

Operators Rules of generated Go parsers that run through functions of their own
([G550](G550-operators-rules-printed-per-rule.md)), in the Node, recognizer and typed tables. The rule needs an infix or
postfix operator, and no operand and no infix operator may match without consuming input, also when tokens are inserted.
Captures, cuts, variables and recovery in the lines do not matter.

## Controls and Measurements

The setting `returned-operators` is on in every profile. With it off, the levels share the carry. Record 253 counts
instructions on every benchmark grammar; no time separates it from `rule-ends` and `operator-line-state`.

## Evidence and Implementation

Record [253](../logs/253-returned-operator-outcomes.md). Source owners: `StaticOperators.Returned` in
internal/ir/code/exec/compose, and the condition in the step `go-operators` of the Go backend.

[Optimization Catalog](../README.md)
