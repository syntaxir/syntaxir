<!-- generated:facts -->
# M130: Short Literal Comparisons

- **Classification**: optimization ([design record 080](../../design/records/080-optimization-management.md))
- **Path scope**: Short literals of generated Go, compared in the parser; the others, compared in the library's match
- **An eligible subset, named under Scope, of**: Go Node, Go recognizer, typed Go

| Control | Kind | Default | Profiles | State | Backends | Record |
|:--|:--|:--|:--|:--|:--|:--|
| `inline-literals` | setting (flow pass) | 4 | speed 4, memory 4, size 0 | adopted (speed, memory) | Go Node, Go recognizer, typed Go | [136](../logs/136-measured-effect-of-the-generation-flags.md) |
| `sxir_reference_library_literals` | reference build tag | — | — | — | Go Node, Go recognizer, typed Go | [234](../logs/234-in-place-literals-in-the-library-match.md) |
<!-- /generated:facts -->

Generated direct Go rules can match common punctuation without calling the
general literal helper on the successful path.

## Mechanism and Invariants

Literals of at most four code points compare their UTF-8 bytes with the input
in place ([design record 088](../../design/records/088-utf8-input-in-place.md)).
A match advances by the length of the literal in bytes and counts its length
in the position unit. A miss records the literal's expectation directly where
`literal-misses` applies ([G560](G560-in-place-literal-misses.md)) and goes through the library's
match elsewhere, preserving the position, the expectation and the match of U+FFFD against an invalid
byte. Unicode literals and
one-to-five-point boundary tests prevent treating the byte length as the
character count.

A literal that the parser does not compare in place (longer than the setting, or every literal with
the setting at 0) calls the library's match: `MatchLiteralLogical` in a parser with the limit controls,
`MatchLiteral` in one without. For a literal without a value, in a parse that reads its whole input in
place and does not track it, the match makes the same comparison inside the library: the first byte,
then the rest, and a miss recorded directly as the expectation of the literal. With the limit controls it
counts as many units as the literal has code points, or bytes in the Bytes unit, which is the count of
the input over the match for any literal, U+FFFD included, since a literal's text is the encoding of its
code points. The parser then pays the call alone, not the general path's tests of tracking and streams
and its count of the input.

## Scope

Eligible generated Go Node and typed direct bodies, in both position units, compare short literals in
place. The library's match compares the others in place in batch parses of a string, in both position
units; streams, reader parses, Documents, observed parses, literals with a value and other backends keep
the general route.

## Controls and Measurements

The setting is the longest literal, in code points, that is compared in place; 0 generates the same grammar
with every literal going through the general matcher. With 0, parse time over the ten language grammars is
1.016 times that of the default and `parser.go` is 0.930 times its size (record 136), which is why the `size`
profile uses 0. The build tag `sxir_reference_library_literals` builds the library with the general route
of its match for every literal and the comparison through the standard library's prefix test, as before
record 234; its witnesses include parsers generated with every literal called, with and without the
limit controls, and the results are the same, so the comparison is same-source. Record 234 measures what the
in-place match gives the `size` profile.

## Evidence and Implementation

Historical record 062 measures typed JSON 3.34 to 3.16 ms, XML 3.89 to 3.80 ms
and Outline 2.14 to 1.97 ms. These do not establish current Node, Bytes or
all-literal effects.

Evidence records:
[062](../logs/062-comparing-short-literals-in-place-in-direct-rules.md),
[136](../logs/136-measured-effect-of-the-generation-flags.md),
[234](../logs/234-in-place-literals-in-the-library-match.md).

Source owners: [`the inline-literals Flow
pass`](../../../internal/middleend/flowpass/passes.go),
the library's matches [`Parser.MatchLiteral`](../../../pkg/runtime/libgo/lib.go) and
[`Parser.MatchLiteralLogical`](../../../pkg/runtime/libgo/units.go).

The [comparison policy](../../design/records/024-optimization-mechanism-controls.md)
distinguishes same-source controls, historical changes and full checkpoints.

Related mechanisms: [M080](M080-direct-code-point-access.md), [M030](M030-literal-matching.md).

[Optimization Catalog](../README.md)
