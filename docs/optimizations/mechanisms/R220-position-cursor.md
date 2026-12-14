<!-- generated:facts -->
# R220: Position Cursor

- **Classification**: optimization ([design record 080](../../design/records/080-optimization-management.md))
- **Path scope**: Positions of offsets in the ASCII run after a conversion, or less than a block after the last one in valid UTF-8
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

The parser keeps the ASCII run after its last conversion: the offset and position of that conversion
and the number of ASCII bytes that follow it, which the conversion finds a word at a time, reading at
most 256 bytes. An offset in that run, up to its end, is the run's position plus its distance from
the run's start, since each ASCII byte is one character; the parser takes it without a call, in the
method that a node's construction inlines, and the inverse conversion takes a position in the run
the same way. Until the first conversion past the ASCII prefix the run is the prefix
([R200](R200-ascii-prefix-positions.md)). A conversion behind the run's start leaves the run where it
is: a parse converts the start of a node after the ends of its children, and a run moved back to that
start would miss the next conversion ahead, which would rescan the run from there.

Past the run, the index keeps the offset and the position of its last conversion in a block of valid
UTF-8. A conversion at or after that offset and less than a block past it, whose block and the
cursor's hold valid UTF-8, counts the lead bytes from the cursor instead of from its block's start,
a word at a time; any other conversion counts from its block. In valid UTF-8 the characters that
start between two boundaries are the bytes between them that are not continuation bytes, whichever
boundary the count starts from, so both give the same position.

## Scope

Generated Go parses in code points that convert offsets past the ASCII prefix of a string, Document
or reader input. A Document converts through the chunks of its text instead of an index, and a
stream or reader parse through the marks of its window; both keep the ASCII run, which a stream
takes from the bytes of its window.

## Controls and Measurements

The build tag `sxir_reference_position_cursor` builds the Go library of generated parsers without the
cursor: the run holds only the ASCII prefix, and every other conversion counts from the start of its
block, its chunk or its mark. The default and reference builds parse
the same generated source.

## Evidence and Implementation

Record [176](../logs/176-position-conversion-controls.md) registers the control and measures the
conversions with and without the cursor. Record [225](../logs/225-position-run-kept-ahead.md) keeps the
run ahead of a conversion behind it.

The parser of the Go library holds the run and reads it before it converts through the index, the
chunks of a Document or the window of a stream; the position index holds its own cursor.

Related mechanisms: [R200](R200-ascii-prefix-positions.md), [R210](R210-position-index-build-ahead.md).

[Optimization Catalog](../README.md)
