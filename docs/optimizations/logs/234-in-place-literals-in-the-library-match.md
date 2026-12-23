# 234. In-Place Literals in the Library's Match

- **Status**: Adopted
- **Date**: 2026-12-23
- **Mechanisms**: [M130](../mechanisms/M130-short-literal-comparisons.md)
- **Flags**: none (an implementation of the library's literal match)

## Problem and Mechanism

A generated Go parser compares a literal of at most four code points in place (`inline-literals`) and
calls the library's match for the others: every literal of a parser generated in the `size` profile,
which sets `inline-literals` to 0, and the longer literals of the other profiles. With the limit
controls that match is `MatchLiteralLogical`. It tested whether the parse tracks the input it examines,
called `MatchLiteralOrdinary`, which tested for a stream and compared through `strings.HasPrefix`, and
then counted the units of the input over the match again. In the `size` profile the parser
pays that path at every literal it tries, and the profile missed its speed check against `speed`.
Instructions per byte of a typed `ParseValue` attribute the whole gap to `inline-literals`:
`class-tables` at 5 alone changes them by less than 0.3% on JSON, CSV and XML.

`MatchLiteralLogical` now makes, for a literal without a value in a parse that reads its whole input in
place and does not track it (`Parser.UntrackedInPlace`), the comparison that a parser prints for a short
literal: the first byte, then the rest, in a test that inlines into the match, a miss recorded
directly as the literal's expectation, and as many units as the literal has code points, or bytes in
the Bytes unit (`len(rs) + (len(text)-len(rs))&WideMask`). `MatchLiteralOrdinary` compares through
the same test. The generated code and the protocol between it and the library are unchanged.

The count is the general count of the input over the match for every literal: read in place, it counts the
bytes in the Bytes unit and the code points in code points, the matched text is the literal's text, and
the text of a literal is the encoding of its code points, one each, U+FFFD included. The generator gives
a literal with U+FFFD the match of its own (`MatchLiteralReplacementLogical`), which this record leaves
as it was.

## Applicability

| Execution profile | Applied / Partial / Not applied / Not applicable | Reason |
|:--|:--|:--|
| Generated Go with the limit controls | Partial | Literals the parser does not compare in place, without a value, in batch parses of a string; not Document, observed, stream or reader parses |
| Generated Go without the limit controls | Partial | The comparison of `MatchLiteralOrdinary` only; it keeps its call and its stream test |
| Generated TypeScript, engine and VMs | Not applicable | Other matchers |

## Reproduction

Baseline `c7675157f`, candidate `a2270ac88` (the baseline with this change), Go 1.27, Apple M5 Max,
darwin/arm64. Raw outputs are kept outside the repository.

- Instructions: `go run ./bench/value-instructions -workloads json,csv,xml` with no profile and with
  `-optimize size`, and with `-no-opt inline-literals` and `-opt class-tables=5` for the attribution, at
  both revisions, as shared heavy jobs (counts, not times).
- Time: syntaxir/bench `e00bdde`, `go run ./cmd/profilematrix -root <candidate> -variant speed=
  -variant "size=-optimize size" -control -rounds 20`, under the exclusive benchmark lock. The time of a
  row is the minimum over 20 rotated rounds.

## Results

Instructions per byte, typed `ParseValue` with the limit controls, code points:

| Workload | `speed`, baseline | `speed`, candidate | `size`, baseline | `size`, candidate |
|:--|--:|--:|--:|--:|
| JSON | 291.9 | 292.4 | 342.3 | 309.6 |
| CSV | 219.3 | 219.4 | 252.4 | 231.6 |
| XML | 319.1 | 318.9 | 352.0 | 334.4 |

The `speed` rows of both units, with and without the limit controls, differ by at most 0.5 per byte
between the revisions. `Recognize` in the `size` profile falls from 211.9 to 179.2 (JSON), 100.2 to
80.2 (CSV) and 234.3 to 216.9 (XML). Without the limit controls the `size` rows barely move (JSON 301.1
to 300.8).

Time of the `size` profile against `speed` at the candidate, over the twelve rows of `profilematrix`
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
| Geometric mean | 1.023 |

Before the change the same check gave a geometric mean of 1.040 (worst CSV 1.106, XML 1.074, JSON
1.073). Bytes and allocations are unchanged (geometric means 1.000), and `parser.go` is 0.893 times the
size of the `speed` one, a stripped program 0.985 times.

## Correctness and Tradeoffs

`TestMatchLiteralLogicalInPlace` compares the in-place path with the general one (the same parse with
`UntrackedInPlace` off), with the literal's prefix test and with the general count of the input, for literals of ASCII, of
two-, three- and four-byte characters, a byte order mark and U+FFFD, after ASCII, wide characters and
invalid bytes, in both units, on matches, misses and shortened inputs. A count without the `WideMask`
term fails it in the Bytes unit, and a comparison of the first byte alone fails it on a literal whose
later bytes differ. The change adds no code to the generated parsers.

## Decision and Limits

Adopted as the implementation of the match. The `size` profile meets the geometric-mean bound of record
136 (1.03); CEL, the grammar with the most literals, is 1.069 times `speed`, above that record's 6% bound
for a single grammar. What remains is the call of each literal that the profile does not print in place.
