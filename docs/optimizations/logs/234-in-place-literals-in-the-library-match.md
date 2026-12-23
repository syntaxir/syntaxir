# 234. In-Place Literals in the Library's Match

- **Status**: Adopted
- **Date**: 2026-12-23
- **Mechanisms**: [M130](../mechanisms/M130-short-literal-comparisons.md)
- **Controls**: `sxir_reference_library_literals` (reference build tag)

## Problem and Mechanism

A generated Go parser compares a literal of at most four code points in place (`inline-literals`) and
calls the library's match for the others: every literal of a parser generated in the `size` profile,
which sets `inline-literals` to 0, and the longer literals of the other profiles. With the limit
controls that match is `MatchLiteralLogical`. It tested whether the parse tracks the input it examines,
called `MatchLiteralOrdinary`, which tested for a stream and compared through the standard library's
prefix test, and then counted the units of the input over the match again. Without the limit controls
it is `MatchLiteral`, which tested for a stream, compared the same way and recorded the input it examined
for a Document. In the `size` profile the parser pays that path at every literal it tries, and the
profile missed its speed check against `speed`. Instructions per byte of a typed `ParseValue` attribute
the whole gap to `inline-literals`: `class-tables` at 5 alone changes them by less than 0.3% on JSON,
CSV and XML.

`MatchLiteralLogical` and `MatchLiteral` now make, for a literal without a value in a parse that reads
its whole input in place and does not track it (`Parser.UntrackedInPlace`), the comparison that a parser
prints for a short literal: the first byte, then the rest, in a test that inlines into the match, and a
miss recorded directly as the literal's expectation. `MatchLiteralLogical` counts as many units as the
literal has code points, or bytes in the Bytes unit (`len(rs) + (len(text)-len(rs))&WideMask`). Every
other literal match of the library compares through the same test. The generated code and the protocol
between it and the library are unchanged.

The count is the general count of the input over the match for every literal: read in place, it counts the
bytes in the Bytes unit and the code points in code points, the matched text is the literal's text, and
the text of a literal is the encoding of its code points, one each, U+FFFD included. The generator gives
a literal with U+FFFD the match of its own (`MatchLiteralReplacementLogical`), which keeps its general
path and only compares through the new test.

The build tag `sxir_reference_library_literals` builds the library as before this record: the general
path of the matches for every literal and the standard library's prefix test.

## Applicability

| Execution profile | Applied / Partial / Not applied / Not applicable | Reason |
|:--|:--|:--|
| Generated Go, with and without the limit controls | Partial | Literals the parser does not compare in place, without a value, in batch parses of a string; not Document, observed, stream or reader parses. `MatchLiteralOrdinary`, which a parser without the limit controls calls for a literal it compares in place and misses, gains only the comparison |
| Generated TypeScript, engine and VMs | Not applicable | Other matchers |

## Reproduction

Baseline `c7675157f`; first candidate `a2270ac88`, the baseline with the in-place path of
`MatchLiteralLogical` alone. Go 1.27, Apple M5 Max,
darwin/arm64. Raw outputs are kept outside the repository.

- Instructions: `go run ./bench/value-instructions -workloads json,csv,xml` with no profile and with
  `-optimize size`, and with `-no-opt inline-literals` and `-opt class-tables=5` for the attribution, at
  both revisions, as shared heavy jobs (counts, not times).
- Time: syntaxir/bench `e00bdde`, `go run ./cmd/profilematrix -root <candidate> -variant speed=
  -variant "size=-optimize size" -control -rounds 20`, under the exclusive benchmark lock. The time of a
  row is the minimum over 20 rotated rounds.

## Results

Instructions per byte at the first candidate, typed `ParseValue` with the limit controls, code points:

| Workload | `speed`, baseline | `speed`, candidate | `size`, baseline | `size`, candidate |
|:--|--:|--:|--:|--:|
| JSON | 291.9 | 292.4 | 342.3 | 309.6 |
| CSV | 219.3 | 219.4 | 252.4 | 231.6 |
| XML | 319.1 | 318.9 | 352.0 | 334.4 |

The `speed` rows of both units, with and without the limit controls, differ by at most 0.7 per byte
between the revisions. The `size` profile's `Recognize` rows move too: 211.9 to 179.2 (JSON), 100.2
to 80.2 (CSV) and 234.3 to 216.9 (XML). Without the limit controls the `size` rows barely move (JSON
301.1 to 300.8), since those parsers call `MatchLiteral`, which this candidate did not yet change.

Time of the `size` profile against `speed` at that candidate, over the twelve rows of `profilematrix`
(A/A control geometric mean 0.997, worst 1.010):

| Row | `size` ÷ `speed` |
|:--|--:|
| json | 1.038 |
| csv | 1.029 |
| xml | 1.027 |
| yaml | 1.015 |
| cel | 1.069 |
| cue | 1.038 |
| golang | 1.019 |
| python | 1.017 |
| typescript | 1.019 |
| duckdb | 1.006 |
| csv-incremental | 0.998 |
| csv-stream | 1.004 |
| Geometric mean, twelve rows | 1.023 |
| Geometric mean, ten language grammars | 1.028 |

The control's geometric mean over the ten language grammars is 0.998. Its csv-stream row is 0.983,
past the 1.5% bound of a quiet control, so that row supports no claim. Bytes and allocations are
unchanged (geometric means 1.000), and `parser.go` is 0.893 times the size of the `speed` one, a
stripped program 0.985 times.

This method departs from the check of record 136 (`cmd/timed -base`) in three ways: it times one
revision with `profilematrix`, the `size` profile against `speed` in the same run, instead of the
baseline and candidate revisions; a row's time is the minimum over the rounds; and the rows are those
of `profilematrix`, including the two CSV session rows, which the ten-grammar mean leaves out.

## Correctness and Tradeoffs

`TestLiteralMatchesInPlace` compares the in-place path of both matches with the general one (the same
parse with `UntrackedInPlace` off) on the end, the units, the farthest position and the recorded set of
expectations, and holds it to the literal's prefix test and the count of the input over the match. Its
literals are of ASCII, of two-, three- and four-byte characters, a byte order mark and U+FFFD, after
ASCII, wide characters and invalid bytes, in both units, on matches, misses and shortened inputs.
`TestLiteralInPlaceMutantsFail` (long tier) shows that it fails with a charge without the `WideMask`
term, with a charge in bytes, with the general path's count in bytes, and with a comparison of the first
byte alone. In the generated parsers the in-place charge is held by the multi-byte mutants of the print
package. The reference build tag runs the witnesses of its control with the general path alone, and the
results are the same: cases of literals, of outlined keywords and of multi-byte positions, generated
as the default does and with every literal called (`inline-literals` at 0, as the `size` profile
generates them), with and without the limit controls, so that every literal of the latter goes through
both changed matches. The change adds no code to the generated parsers.

## Decision and Limits

Adopted as the implementation of the match. The `size` profile meets the geometric-mean bound of record
136 (1.03); CEL is 1.069 times `speed`, above that record's 6% bound
for a single grammar. What remains is the call of each literal that the profile does not print in place.
