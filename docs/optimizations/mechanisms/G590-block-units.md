<!-- generated:facts -->
# G590: Block Units

- **Classification**: optimization ([design record 080](../../design/records/080-optimization-management.md))
- **Path scope**: The logical compute units of the input that terminals advance over
- **An eligible subset, named under Scope, of**: Go Node, Go recognizer, typed Go

| Control | Kind | Default | Profiles | State | Backends | Record |
|:--|:--|:--|:--|:--|:--|:--|
| `block-units` | setting (printer) | on | speed on, memory on, size on | adopted (speed, memory, size) | Go Node, Go recognizer, typed Go | [224](../logs/224-block-units.md) |
<!-- /generated:facts -->

A parser with limit controls counts the logical compute units of its parse. Each terminal adds the
position units of the input it advances over to the counter, which is one add after nearly every
character class and literal of the hot paths, although the counter is read only at checks: calls of
recursive rules, loop iterations, sized events, demands of a stream and the end of the parse.

## Mechanism and Invariants

The counter keeps the units of the advanced input in the position. It is `Units + Pos - Adj`:

- `Units` is the base, which every event other than the input of a terminal adds to as before: a
  call, a key, an entry of a recovered error, a sized event.
- `Pos` is the byte offset, which a terminal advances.
- `Adj` is the bytes that the position advanced over and that count no unit. In code points a
  terminal over a character of k bytes adds k - 1. A literal that fails after matching part of its
  input, and leaves the position there, adds that part. In the `Bytes` unit only
  failed literals add to it.

A terminal adds nothing to `Units`. Every other move of the position (a backtrack, the end of a
memoized answer, a reused record of a walk, the return to the start of a growth, a guard's return to
its start) goes through `Jump(t)`, which adds `Pos - t` to the base: the distance back to `t`, or less
than zero for a move forward. The counter does
not change on such a move, as it does not under per-event counting. A check computes the counter from
the three fields, so every check sees the count of per-event counting, and the totals, the reports
and the decision of the compute limit are the same.

A literal that a stream matches demands its input while it matches. Its demands compare the counter
at the literal's start, since the literal counts its input only when it has matched.

What may change is the point where a parse stopped by the compute limit stops: a check placed
elsewhere finds the limit exceeded at another count, so `Used` and `Hotspot` may differ between
settings and backends within the overshoot (spec/runtime/parsing.md, Checks and Interruptions).

## Scope

Generated Go parsers with limit controls: the Node and recognizer tables, typed Go, Documents and
streams. The library is shared by both forms and reads the form of the parser from its grammar. The
engines and TypeScript count each event.

## Controls and Measurements

`block-units` off prints a terminal's add of its units and an assignment for each move of the
position, the per-event counting of the logical units. The decision is one for the parser: the
library and every function share the form of the counter, so the setting is not decided per function.
The per-event references of the logical tests (the `*event` parsers of the benchmarks) are generated
with it off.

## Evidence and Implementation

The design is design record 099. The Go printer prints the forms, and the counter, `Jump` and the
checks of the Go library read the form that the grammar declares.

[Optimization Catalog](../README.md)
