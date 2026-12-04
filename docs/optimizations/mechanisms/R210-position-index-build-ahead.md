<!-- generated:facts -->
# R210: Position Index Build-Ahead

- **Classification**: optimization ([design record 080](../../design/records/080-optimization-management.md))
- **Path scope**: Building the index of positions of a code-point input
- **An eligible subset, named under Scope, of**: Go Node, Go recognizer, typed Go

| Control | Kind | Default | Profiles | State | Backends | Record |
|:--|:--|:--|:--|:--|:--|:--|
| `sxir_reference_index_ahead` | reference build tag | — | — | — | Go Node, Go recognizer, typed Go | [176](../logs/176-position-conversion-controls.md) |
<!-- /generated:facts -->

The index that converts offsets to positions in code points
([design record 088](../../design/records/088-utf8-input-in-place.md)) is built on demand, block by
block of 64 bytes, up to the highest offset converted so far. A parse that builds a tree converts at
its frontier, one block after another, and building one block per call pays the call and its checks
for each block.

## Mechanism and Invariants

When a conversion needs a block that is not built, the index builds through that block and 64 blocks
after it, as far as the input goes. A block's count and flags depend only on the input before and in
it, so a block built ahead holds what it would hold when built on demand; the index never builds past
the input, so a parse that converts nothing still builds nothing, and one that converts near the
start builds at most 4 KB past it.

## Scope

Generated Go parses in code points that convert offsets past the ASCII prefix of a string or Document
input. Streams and reader parses convert through the marks of their window.

## Controls and Measurements

The build tag `sxir_reference_index_ahead` builds the Go library of generated parsers with an index
that builds through the block of each conversion only. The default and reference builds parse the
same generated source.

## Evidence and Implementation

Record [176](../logs/176-position-conversion-controls.md) registers the control and measures the
conversions with and without the build-ahead.

The position index of the Go library builds ahead.

Related mechanisms: [R200](R200-ascii-prefix-positions.md), [R220](R220-position-cursor.md).

[Optimization Catalog](../README.md)
