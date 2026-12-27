<!-- generated:facts -->
# R200: ASCII-Prefix Positions

- **Classification**: optimization ([design record 080](../../design/records/080-optimization-management.md))
- **Path scope**: Positions of offsets in the ASCII prefix of a code-point input
- **An eligible subset, named under Scope, of**: Go Node, Go recognizer, typed Go

| Control | Kind | Default | Profiles | State | Backends | Record |
|:--|:--|:--|:--|:--|:--|:--|
| `sxir_reference_ascii_positions` | reference build tag | — | — | — | Go Node, Go recognizer, typed Go | [176](../logs/176-position-conversion-controls.md) |
<!-- /generated:facts -->

A generated Go parse reads its UTF-8 input in place and converts an offset to a position in code
points where it reports one, through the index of
[design record 100](../../design/records/100-lazy-positions.md). Much input starts with ASCII,
and in ASCII an offset is its position.

## Mechanism and Invariants

The index tracks the end of the blocks at the start of the input that are all ASCII as it builds
them, and the window of a stream or of a reader parse the end of the ASCII bytes it has loaded from
its start. A Document finds it from the chunks of its text. The parser keeps that end (`posFast`): an offset
below it is its own position. Until a conversion past the prefix, the parser's run of inline
conversions ([R220](R220-position-cursor.md)) is the prefix, so that such an offset takes no call;
after it, the call compares the offset with the end before it converts. Above the end the conversion
goes through the index of the input or of the stream's window, or the chunks of a Document, which give
the same position, since an ASCII block counts its bytes.

## Scope

Generated Go parses in code points: conversions of the offsets of nodes, errors, action ranges,
typed spans and traces, the inverse conversion and the test of valid text. A parse in the `Bytes`
unit converts nothing. The engines and TypeScript decode their input and convert nothing.

## Controls and Measurements

The build tag `sxir_reference_ascii_positions` builds the Go library of generated parsers without the
prefix: the index and the window track none, and every offset of a code-point input converts. The
default and reference builds parse the same generated source.

## Evidence and Implementation

Record [176](../logs/176-position-conversion-controls.md) registers the control and measures the
conversions with and without the prefix.

The position index of the Go library and the stream reads of the same library hold the prefix.

Related mechanisms: [R210](R210-position-index-build-ahead.md), [R220](R220-position-cursor.md).

[Optimization Catalog](../README.md)
