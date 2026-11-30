<!-- generated:facts -->
# M170: Placeholder Expectation Advance

- **Classification**: optimization ([design record 080](../../design/records/080-optimization-management.md))
- **Path scope**: Failures past the farthest position in parses without expectations
- **Every parser of**: closure, recursive VM, iterative VM, Go Node, Go recognizer, typed Go, TypeScript

| Control | Kind | Default | Profiles | State | Backends | Record |
|:--|:--|:--|:--|:--|:--|:--|
| `sxir_reference_expect_advance` | reference build tag | — | — | — | closure, recursive VM, iterative VM, Go Node, Go recognizer, typed Go | [166](../logs/166-placeholder-expectation-advance.md) |

No control reaches it yet on: TypeScript.
<!-- /generated:facts -->

A parse that does not record expectations keeps one placeholder entry in
the record of its farthest failure. It fails at a new farthest position at
nearly every token, and each of those failures used to reset the record and
add the placeholder again.

## Mechanism and Invariants

`expect` asks `exp.advances` before the record path. When the parse does not
record expectations and the current record holds the placeholder, a failure
at or past the farthest position only moves that position (`exp.advance`):
the entries stay, so the record equals the one that a reset and a new
placeholder build. Any other failure, and every failure of a parse that
records expectations, takes the record path. `exp.advances` may always answer
false, which is what the reference build does. No unit changes: the
expectation record charges none.

## Scope

The `expect` composition of every backend that prints the Exec IR library:
the engines, the generated Go library and the generated TypeScript library.
The Go backends have the reference control; TypeScript always takes the
short path.

## Controls and Measurements

The build tag `sxir_reference_expect_advance` builds the engine and the Go
library of generated parsers with `exp.advances` always false: every failure
at or past the farthest position resets the record and adds the placeholder,
as before the mechanism. The comparison is same-source.

## Evidence and Implementation

Evidence records: [166](../logs/166-placeholder-expectation-advance.md).

Source owners: [`expect composition`](../../../internal/ir/code/exec/compose/core.go),
[`exp.advances` and `exp.advance`](../../../internal/ir/code/exec/parsing.go),
[`generated Go library control`](../../../pkg/runtime/libgo/expect_advance.go),
[`engine control`](../../../internal/runtime/state/expect_advance.go).

Related designs: [Expectation Sets](../../design/implementation/expectation-sets.md).

[Optimization Catalog](../README.md)
