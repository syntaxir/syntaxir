<!-- generated:facts -->
# G380: Guard Helpers

- **Classification**: optimization ([design record 080](../../design/records/080-optimization-management.md))
- **Path scope**: First-character guards on one or two characters in generated Go parsers
- **An eligible subset, named under Scope, of**: Go Node, Go recognizer, typed Go

| Control | Kind | Default | Profiles | State | Backends | Record |
|:--|:--|:--|:--|:--|:--|:--|
| `guard-helpers` | setting (printer) | off | speed off, memory off, size on | adopted (size) | Go Node, Go recognizer, typed Go | [198](../logs/198-guard-helpers.md) |
<!-- /generated:facts -->

The Go printer prints the first-character guard of an alternative, and the expectation that its failure
records, as one call of the library.

## Mechanism and Invariants

The guard of an alternative tests the character that was read against the characters that can begin
the alternative, and, when it fails, records the expectation at the parser's position and jumps over
the alternative; the nesting limit keeps the guard from failing where the alternative would not run.
`GuardRunes` performs the test, the limit check and the recording, and returns whether the guard fails;
`RejectRunes` does the same for the test of a class of one or two characters that ends a loop or a
branch; `GuardCharOrdinary` is the guard on the first character of a literal. The expectation, the
position and the limit are those of the printed form, so the units, the expectations and the result of
a parse are equal with the setting on and off.

## Scope

Generated Go Node, recognizer and typed parsers: a guard on one or two characters, a class of one or two
single characters, and, with ordinary reads, a guard on a literal's first character. Guards on classes
with ranges or on more characters and the message expectations of `@error` keep their full form. The engines and TypeScript are not affected.

## Controls and Measurements

`guard-helpers` is on in the size profile and off otherwise. Record [198](../logs/198-guard-helpers.md)
holds the size and the equality of the units.

## Evidence and Implementation

The printer is `guardIf` of the Go primitive printer, which the Exec printer calls for each `if`; the
library functions are in `pkg/runtime/libgo`. The success path of `GuardRunes` and `RejectRunes`
inlines into the generated code; their failure is a call.

[Optimization Catalog](../README.md)
