<!-- generated:facts -->
# R220: Position Cursor

- **Classification**: optimization ([design record 080](../../design/records/080-optimization-management.md))
- **Path scope**: Positions of offsets past the ASCII prefix that follow the last conversion ahead with characters of one byte between
- **An eligible subset, named under Scope, of**: Go Node, Go recognizer, typed Go

| Control | Kind | Default | Profiles | State | Backends | Record |
|:--|:--|:--|:--|:--|:--|:--|
| `sxir_reference_position_cursor` | reference build tag | — | — | — | Go Node, Go recognizer, typed Go | [176](../logs/176-position-conversion-controls.md) |
<!-- /generated:facts -->

The index that converts offsets to positions in code points
([design record 100](../../design/records/100-lazy-positions.md)) answers in constant time, but the
conversion is too large to inline. A parse that builds a tree converts mostly at its frontier, in
increasing offsets a few bytes apart, so most conversions would pay a call for an offset whose
distance from the one before is also its distance in characters.

## Mechanism and Invariants

The parser keeps a run of offsets at each of which a character starts, all with the same difference
between offset and position. A conversion of an offset in the run is a comparison and a subtraction,
which a node's construction inlines, and the inverse conversion takes a position in the run the same
way. Until the first conversion past the ASCII prefix the run is the prefix
([R200](R200-ascii-prefix-positions.md)).

A conversion past the end of the run finds the starts next to its offset that follow one another with
no gap, from the mask of the block, with two counts of zero bits. If the difference there is that of
the run, every character between them is one byte long, and the run extends to the last of those
starts; otherwise they become the run. A conversion behind the run leaves it where it is: a parse
converts the start of a node after the ends of its children, and then goes on at the frontier.

The run holds offsets of blocks that a conversion of the parse has counted, so it changes no count of
memory, and the conversions of a trace do not move it. When a stream discards input before a commit
point, it cuts the offsets before that point from the run.

## Scope

Generated Go parses in code points that convert offsets past the ASCII prefix of a string, Document,
stream or reader input. A Document takes the run from the masks of its chunks, and from the whole of
a chunk of ASCII text.

## Controls and Measurements

The build tag `sxir_reference_position_cursor` builds the Go library of generated parsers without the
cursor: the run holds only the ASCII prefix, and every other conversion goes through the index. The
default and reference builds parse the same generated source.

## Evidence and Implementation

Record [176](../logs/176-position-conversion-controls.md) registers the control and measures the
conversions with and without the cursor. Record [225](../logs/225-position-run-kept-ahead.md) keeps the
run ahead of a conversion behind it.

The parser of the Go library holds the run and reads it before it converts through the index, the
chunks of a Document or the index of a stream's window.

Related mechanism: [R200](R200-ascii-prefix-positions.md).

[Optimization Catalog](../README.md)
