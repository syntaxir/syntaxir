<!-- generated:facts -->
# R220: Position Cursor

- **Classification**: optimization ([design record 080](../../design/records/080-optimization-management.md))
- **Path scope**: Positions of offsets less than a block after the last conversion, in valid UTF-8
- **An eligible subset, named under Scope, of**: Go Node, Go recognizer, typed Go

| Control | Kind | Default | Profiles | State | Backends | Record |
|:--|:--|:--|:--|:--|:--|:--|
| `sxir_reference_position_cursor` | reference build tag | — | — | — | Go Node, Go recognizer, typed Go | [176](../logs/176-position-conversion-controls.md) |
<!-- /generated:facts -->

The index that converts offsets to positions in code points
([design record 088](../../design/records/088-utf8-input-in-place.md)) finds the count of the block of
an offset and counts the characters from the block's start to the offset. A parse that builds a tree
converts mostly at its frontier, in increasing offsets a few bytes apart, and a node often starts
where the one before it ended, so most conversions count bytes that the conversion before them
counted.

## Mechanism and Invariants

The index keeps the offset and the position of its last conversion in a block of valid UTF-8. A
conversion at or after that offset and less than a block past it, whose block and the cursor's hold
valid UTF-8, counts the lead bytes from the cursor instead of from its block's start, a word at a
time; any other conversion counts from its block. In valid UTF-8 the characters that start between
two boundaries are the bytes between them that are not continuation bytes, whichever boundary the
count starts from, so both give the same position. The parser takes the position of an offset equal
to the cursor's without a call, in the method that a node's construction inlines.

## Scope

Generated Go parses in code points that convert offsets past the ASCII prefix of a string or Document
input. Streams and reader parses keep a cursor of their own over the marks of their window.

## Controls and Measurements

The build tag `sxir_reference_position_cursor` builds the Go library of generated parsers without the
cursor: every conversion counts from the start of its block. The default and reference builds parse
the same generated source.

## Evidence and Implementation

Record [176](../logs/176-position-conversion-controls.md) registers the control and measures the
conversions with and without the cursor.

The position index of the Go library holds the cursor, and the parser of the same library reads it
before it calls the index.

Related mechanisms: [R200](R200-ascii-prefix-positions.md), [R210](R210-position-index-build-ahead.md).

[Optimization Catalog](../README.md)
