<!-- generated:facts -->
# G560: In-Place Literal Misses

- **Classification**: optimization ([design record 080](../../design/records/080-optimization-management.md))
- **Path scope**: Literals compared in place by generated Go parsers, without U+FFFD
- **An eligible subset, named under Scope, of**: Go Node, Go recognizer, typed Go

| Control | Kind | Default | Profiles | State | Backends | Record |
|:--|:--|:--|:--|:--|:--|:--|
| `literal-misses` | setting (flow pass) | on | speed on, memory on, size on | adopted (speed, memory, size) | Go Node, Go recognizer, typed Go | [220](../logs/220-in-place-literal-misses.md) |
<!-- /generated:facts -->

A generated Go parser that missed a literal compared in place called the library's literal match, which
tests the parse's tracking and stream again before it records the literal's expectation. This mechanism
records the expectation in the parser itself where the parse reads its whole input in place and tracks
nothing, for literals without U+FFFD.

## Mechanism and Invariants

A generated Go parser compares a short literal in place before it calls the library's match
(`inline-literals`, [M130](M130-short-literal-comparisons.md)). When the comparison misses, the library's
match decides again: it tests whether the parse tracks the input it examines and whether it reads a stream,
compares the literal again, scans the literal for U+FFFD and only then records the literal's expectation.
In a parse that reads its whole input in place and tracks nothing, and for a literal without U+FFFD, the
miss of the comparison already decides that the literal does not match, so the parser records the
expectation itself and fails as the match fails. A literal with U+FFFD can match an invalid byte of the
input, which the comparison in place does not find; it keeps the library's match.

The parser reads the decision from one field of the library, `Parser.UntrackedInPlace`, which the library
sets wherever it sets the input or the tracking of a parse. A Document parse, an observed parse, a
stream and a reader parse keep the library's match. The expectation recorded, the units counted (none)
and the position after the failure are those of the library's match.

## Scope

Literals of at most the `inline-literals` count of code points, without U+FFFD, in the functions of a
generated Go parser that compare in place: every function but the traced copies.

## Controls and Measurements

With `literal-misses` off, a missed comparison calls the library's match, the reference form. It acts only
while `inline-literals` is on.

## Evidence and Implementation

Record [220](../logs/220-in-place-literal-misses.md). Source owners: the Flow pass `literal-misses` in
internal/middleend/flowpass, the operation `flow.untrackedInPlace`, and the field
`Parser.UntrackedInPlace` of the Go library.

[Optimization Catalog](../README.md)
