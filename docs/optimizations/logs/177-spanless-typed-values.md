# 177. Spanless Typed Values

- **Status**: Measured
- **Date**: 2026-12-04
- **Mechanisms**: [A300](../mechanisms/A300-spanless-typed-values.md)
- **Flags**: `spanless-values`
- **Decides**: `spanless-values` opt-in

## Problem and Mechanism

Every typed value that a generated Go parser returns carries `Span{Start, End int}`: 16 bytes in each struct and
in each node, so a `TNode[string]` is half range. A parser used for its values alone (configuration, data
extraction) pays for positions that it never reads.

The setting `spanless-values` generates the typed values without them, for the whole parser. A struct has no `Span`,
`TNode[T]` is `struct{ Value T }`, and `Error` and `Missing` keep theirs. It changes the API of the parser, so it
is an opt-in that no profile sets, and ranges stay in the values by default.

The mechanism is a second, smaller node type in the library, chosen by the generated code. `TNode[T]` is
`struct { Value T; Span }` and `TValue[T]` is `struct { Value T }`: a `*TNode` seen as a `*TValue` (`TView`) is
the same node without its range, since `Value` comes first. The library has the two string cells that its parse
builds, `TMatch` (a `TNode[string]` with its parse state) and `TMatchV` (a `TValue[string]` with it), and the
generated parser calls the constructors of the one it has. The types package declares its `TNode` as the library's
`TValue` and its hooks make public values from either cell. One library therefore serves a parser with ranges and
a parser without them, in one program. Tuple and list nodes keep their range while the parse runs, as before (an
action may read it), and are returned without it like every other node.

The language does not change: an action reads `.Start`, `.End` and `text` of any node as it does with ranges, and
`len` of a string node, which was the width of its range, is the length of its text in the position unit (the
input the node covers, counted as nothing as the width of a range is). A user who needs a position in the value
states it in the grammar (`Pos int` set from `$x.Start`).

An analysis of the actions decides the cells of each rule (the range-demand analysis of the codegen common package, used by the Go printer; the TypeScript printer will use the same analysis). The
string nodes of a rule are made in its body, and each use of a value that may hold one in the rule's actions is
local (the argument of `text` or `len`, which need no range), a read (the operand of `.Start` or `.End`) or an
escape (anything else: stored in a field or list, passed to a call or lambda, returned, or the value of a rule
without an action, which is the node it matched). A rule builds `TMatch` cells, which keep the range, if one of its
actions reads it, or if a value escapes and some action of the grammar reads a range anywhere; otherwise it builds
`TMatchV` cells. A rule with one `Pos: $t.Start` therefore does not cost the rules that only use `text`. If any
action reads a range, every node that the parser hands out is the `TView` of a node that keeps its range
(`TPubHooks.Ranged`), so a node that an action reads back from a field of a value (`TBack`) is returned with the
range its cell keeps; an escaping node is a `TMatch` whenever a read exists, so the only `TValue` that `TBack`
sees is the view of such a node. A flow that the analysis cannot bound (a field of an open type, a lambda over a
list of nodes, a value of unknown type) is an escape, so it keeps the range in the rules that make the node, never
a guess. The values returned to the user are the same either way. A typed Document moves the values of a parser
with `TMatch` cells by the edits' shift as before; a parser none of whose actions reads a range has no node to move.

## Applicability

| Execution profile | Applied / Partial / Not applied / Not applicable | Reason |
|:--|:--|:--|
| Typed Go, library embedded or imported | Applied | The values of the parser |
| Go Node, recognizer, engines | Not applicable | The Node tree keeps its ranges |
| TypeScript | Not applied | Not built yet |

## Reproduction

```sh
go test -run 'TestSpanlessValues' ./internal/backend/codegen/golang/print
go test ./internal/backend/codegen/golang/libsrc ./internal/pass/... ./internal/optcatalog/...
```

The deterministic bytes of the typed `ParseValue` of the language-grammar matrix are measured with
`go run ./bench/metrics` and the setting part of it; a timed run needs a measurement window.

## Results

Measured on the largest input of the language-grammar matrix, one typed `ParseValue` after a warm-up call, as
bytes and allocations of the call (`runtime.MemStats`, no timing). The input of the CEL, Python and DuckDB matrices
is a few hundred bytes, so a fixed cost dominates their bytes and they say nothing about the setting.

| Workload | Bytes with spans | Bytes without spans | Change | Allocations with / without |
|:--|--:|--:|--:|--:|
| JSON, 256 KiB | 7 490 216 | 6 577 840 | 0.878x | 382 / 384 |
| XML, 256 KiB | 17 539 736 | 16 659 528 | 0.950x | 451 / 441 |

The grammars of JSON, XML and CEL read no range, so all their cells are `TMatchV`; Python reads ranges in its actions
and keeps full cells in every rule that makes a node (77 sites), DuckDB in 895 sites and has `TMatchV` in 22. The
string cell shrinks from 48 to 32 bytes; the other bytes of a parse (memo entries, slabs of lists and structs)
are outside the node. Time is not measured here.

## Correctness and Tradeoffs

The typed values of every corpus grammar with the setting equal those without it with the ranges erased, on every
input of the matrix, and a typed `Document` after random edits returns the same values as without the setting.
A grammar that reads the range of a node generates and returns the same values, with its cells keeping the ranges
while the parse runs. A node that an action reads back from a field gets the range it had.

A parser with ranged hooks (some action reads a range) that also has `TMatchV` cells, which a rule that keeps no range
builds, pays for the guarantee that every node it hands out is the view of a node that keeps its range: publishing
a `TMatchV` allocates one extra cell of the size of a `TMatch` (a `TNode` for the value form), and a node published
twice gets two distinct pointers, so a user must not compare node pointers for identity. A parser with no read and a
parser with only full cells pay nothing. The cost is in publication, not in the parse.

The empty range of such a view is never read: the range demand analysis marks a rule that builds `TMatchV` cells as
one whose nodes no action reads, and a test compares the cells that the printer builds for each rule of the
spanless cases with the analysis (a rule with cells without a range must be one the analysis says keeps none), with a
mutation that forces a rule whose range is read to such cells and must be caught.

A cell without a range has no width either, which `len` of a string node needs in constant time. The cells that a `len`
reads keep it, in the padding of the cell; [A300](../mechanisms/A300-spanless-typed-values.md) has the rule.

## Decision and Limits

An opt-in. It is not adopted by a profile because it changes the generated API.

The layout of the public `TNode` changed from `{Span; Value}` to `{Value; Span}`, which a user sees in an unkeyed
composite literal or by reflection (release notes). TypeScript does not have the setting yet.
