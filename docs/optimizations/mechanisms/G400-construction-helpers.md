<!-- generated:facts -->
# G400: Construction Helpers

- **Classification**: optimization ([design record 080](../../design/records/080-optimization-management.md))
- **Path scope**: Action contexts and string cells of rule text in typed Go parsers
- **An eligible subset, named under Scope, of**: typed Go

| Control | Kind | Default | Profiles | State | Backends | Record |
|:--|:--|:--|:--|:--|:--|:--|
| `construction-helpers` | setting (printer) | off | speed off, memory off, size on | adopted (size) | typed Go | [200](../logs/200-construction-helpers.md) |
<!-- /generated:facts -->

The Go printer prints the context of an action, the string cell of the text of a rule and the value of a
rule as one call of the library each.

## Mechanism and Invariants

An action runs in the context of the rule: the parser, the rule's start and end offsets and the number
of values created before it. `UseCtxFrom(start)` places that context in the parser, as the composite
literal that it replaces does, and returns it. The string cell of a token holds the text of the input
from the start of the rule to the position, which `NewMatchText(start)` takes with `Text` and gives to
the same cell constructor, in the same order, as the printed call does. A rule without an action takes the value of its scope and
marks a node as no longer fresh, so that no later match changes it; `RuleValue` does both. The units,
the values and the positions of a parse are equal with the setting on and off.

## Scope

Typed Go parsers: the context of an action printed with `UseCtx`, and the cell whose text is read from
the start of the rule to the position, in each form of the cell (with and without ranges, ordinary
reads), and the value of a rule whose scope attaches no captures. Contexts that carry a frame, cells of other texts and the Node library keep their
full form. The engines and TypeScript are not affected.

## Controls and Measurements

`construction-helpers` is on in the size profile and off otherwise. Record
[200](../logs/200-construction-helpers.md) holds the size and the equality of the units.

## Evidence and Implementation

The printer prints the forms for the operations `useCtx` and `newMatch`, and for `scopeValue`
followed by `unfresh`, of the Go primitive printer; the library functions are `UseCtxFrom`,
`NewMatch...Text` and `RuleValue` of `pkg/runtime/libgo`.

[Optimization Catalog](../README.md)
