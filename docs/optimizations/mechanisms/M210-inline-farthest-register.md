<!-- generated:facts -->
# M210: Inline Farthest Register

- **Classification**: optimization ([design record 080](../../design/records/080-optimization-management.md))
- **Path scope**: Farthest failure position of every parse
- **Every parser of**: closure, recursive VM, iterative VM, Go Node, Go recognizer, typed Go, TypeScript

| Control | Kind | Default | Profiles | State | Backends | Record |
|:--|:--|:--|:--|:--|:--|:--|
| `sxir_reference_inline_farthest` | reference build tag | — | — | — | closure, recursive VM, iterative VM, Go Node, Go recognizer, typed Go | [210](../logs/210-inline-farthest-register.md) |

No control reaches it yet on: TypeScript.
<!-- /generated:facts -->

A parse that does not record expectations, such as a recognition, still has to
know its farthest failure position, which its error reports. It used to keep
that position in the record of expectations, with a placeholder entry, so a
failure at a new farthest position reset the record and added the entry
again. The position is now one register of the parse, the same in every
parse, and the record behind it holds entries only in a parse that records
expectations.

## Mechanism and Invariants

The farthest failure position of a record is -1 when nothing failed in it. A
failure before the position changes nothing; in a parse that does not record
expectations, a failure at or past it only moves it. A lookahead saves the
position, sets it past every position for its body (`exp.silence`), and
restores it at its end (`exp.unsilence`), so no failure inside it moves the
position or records an expectation. An isolation starts a record with no
failure, also inside a lookahead, where its own position moves but no
expectation is recorded. Without recording, an isolation's end, a merge and a
memo hit therefore reduce to the maximum of two positions; a merge past the
position moves it even when it brings no expectation. The label of an
`@error` and a recovery report their error at the farthest failure inside them
when that is past their start.

The position is the one that the specification defines for every parse: the
expectations recorded at it are a function of the failures at it, and taking
that function away leaves the maximum (the projection lemma in
`spec/proofs/errors.md`). No unit changes: the expectation record charges
none.

## Scope

Every backend that prints the Exec IR library and every engine: the closure
engine, both VMs, generated Go Node, recognizer and typed parsers, and
TypeScript. The Flow IR operations `flow.silence` and `flow.unsilence` and the
VM instructions `SILENCE` and `UNSILENCE` carry the lookahead's save and
restore.

## Controls and Measurements

The build tag `sxir_reference_inline_farthest` builds the engine and the Go
library of generated parsers so that a parse without expectations records
them as a recording parse does, and drops them when it makes its error. The
positions, results and units are those of the default build; the comparison
is same-source and measures the record work that the mechanism removes.
TypeScript has no control.

## Evidence and Implementation

Evidence records: [210](../logs/210-inline-farthest-register.md).

Source owners: the Exec IR `expect`, `mergeKept` and `mergeExpected`
compositions and the record operations they use, the Flow IR lowering of
lookaheads, labels and recoveries, the generated Go library (the libgo
package), the engine's runtime state package, which hold the control, and the
TypeScript library.

Related designs: [Expectation Sets](../../design/implementation/expectation-sets.md).

[Optimization Catalog](../README.md)
