<!-- generated:facts -->
# A300: Spanless Typed Values

- **Classification**: optimization ([design record 080](../../design/records/080-optimization-management.md))
- **Path scope**: Typed Go output
- **Every parser of**: typed Go

| Control | Kind | Default | Profiles | State | Backends | Record |
|:--|:--|:--|:--|:--|:--|:--|
| `spanless-values` | setting (printer) | off | speed off, memory off, size off | opt-in | typed Go | [177](../logs/177-spanless-typed-values.md) |
<!-- /generated:facts -->

The typed values a parser returns carry no input range on their nodes and structs. The parser keeps a range only
where an action can read one, so the string nodes it builds are a third smaller (16 bytes instead of 24) and the result retains less memory.

## Mechanism and Invariants

The library has the string cells `TMatch` (with its range) and `TMatchV` (without) and the nodes `TNode` and
`TValue`, which is `TNode` without its range and a layout prefix of it. A parser generated with the setting calls
the constructors of `TMatchV` in each rule whose nodes no action can reach a range read with (the range-demand analysis of the codegen common package), and the types package declares its
`TNode` as `TValue`. Invariants: the values returned equal those of the parser without the setting with the ranges
erased, for every grammar; `Error` and `Missing` keep their `Span`; every node that a parser with `Ranged` hooks hands
out is the view of a node that keeps its range; `len` of a string node takes constant time.

The last one needs a number that a cell without a range does not have. Counting the characters of the text would take
time for its length at every evaluation of the action, and a rule that runs many times over one long match would take
time for their product. So the analysis follows the argument of each `len` back to the captures and rule values that
hold the match, and the printer makes just those cells with `NewMatchSizedV`, which keeps the width. The width fits in
the padding of `TMatchV`, so no cell grows. Where the argument cannot be followed (a field, a variable, an element of a list), the
`len` counts as a read of the range. A parser with no such `len` is printed as without the analysis.

## Scope

Typed Go output, direct and converting, batch and Document. The Node tree, the recognizer and TypeScript are
unchanged.

## Controls and Measurements

Off (the default) generates the ordinary parser. The generator test `TestSpanlessValues` builds the parsers of
several grammars with and without it, with the Node conversion, and compares their values and Documents under random
edits with the ranges erased. `TestSpanlessLenCountsNoText` counts the bytes of the texts whose characters the library
counts for `len`, which must be none, and its control, a library whose cells forget the width, must count them.
[Record 177](../logs/177-spanless-typed-values.md) has the bytes.

## Evidence and Implementation

The Go runtime library (`pkg/runtime/libgo`) has the cells, nodes and hooks; the demand analysis is in the codegen common
package, and the Go printer has the declarations, constructors and converters.

[Optimization Catalog](../README.md)
