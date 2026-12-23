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

Baseline `c7675157f`; candidate `8d4306c45`, the baseline with this change. Go 1.27, Apple M5 Max,
darwin/arm64. Raw outputs are kept outside the repository.

- Instructions: `go run ./bench/value-instructions -workloads json,csv,xml` with no profile and with
  `-optimize size` at both revisions, and at the baseline with `-no-opt inline-literals` and
  `-opt class-tables=5` for the attribution, as shared heavy jobs (counts, not times).
- Time: syntaxir/bench `e00bdde`, `go run ./cmd/profilematrix -root <revision> -variant speed=
  -variant "size=-optimize size" -control -rounds 20`, at the baseline and then at the candidate in one
  window under the exclusive benchmark lock. The time of a row is the minimum over 20 rotated rounds.

This method departs from the check of record 136 (`cmd/timed -base`) in three ways: each run times the
`size` profile against `speed` within one revision, and the two revisions are compared through those
ratios rather than timed against each other; a row's time is the minimum over the rounds; and the rows
are those of `profilematrix`, including the two CSV session rows, which the ten-grammar means below
leave out.

## Results

Instructions per byte, typed `ParseValue`, code points:

| Workload | Limit controls | `speed`, baseline | `speed`, candidate | `size`, baseline | `size`, candidate |
|:--|:--|--:|--:|--:|--:|
| JSON | with | 291.9 | 292.2 | 342.3 | 310.5 |
| CSV | with | 219.3 | 219.7 | 252.4 | 232.2 |
| XML | with | 319.1 | 319.6 | 352.0 | 334.9 |
| JSON | without | 274.6 | 275.4 | 301.1 | 292.3 |
| CSV | without | 215.3 | 215.7 | 234.6 | 228.4 |
| XML | without | 309.6 | 310.7 | 326.8 | 324.7 |

The `speed` rows of both units differ by at most 1.5 per byte (0.6%) between the revisions, the
largest in a row that the tool marks unstable. The `size` profile's `Recognize` rows with the limit
controls fall from 211.9 to 179.5 (JSON), 100.2 to 79.9 (CSV) and 234.3 to 217.3 (XML).

Time of the `size` profile against `speed`, over the rows of `profilematrix`:

| Row | Baseline | Candidate |
|:--|--:|--:|
| json | 1.127 | 1.041 |
| csv | 1.113 | 1.031 |
| xml | 1.053 | 1.010 |
| yaml | 1.007 | 1.005 |
| cel | 1.062 | 1.032 |
| cue | 1.023 | 1.025 |
| golang | 1.033 | 1.018 |
| python | 1.036 | 1.006 |
| typescript | 1.030 | 1.025 |
| duckdb | 1.028 | 1.002 |
| csv-incremental | 0.999 | 1.024 |
| csv-stream | 0.991 | 0.994 |
| Geometric mean, ten language grammars | 1.051 | 1.019 |
| Worst language grammar | 1.127 | 1.041 |

The A/A control's geometric mean over the ten language grammars is 0.996 at the baseline and 1.000
at the candidate. Its worst rows are python 1.036 and csv-incremental 0.956 at the baseline, and
csv-incremental 1.025 at the candidate. Those rows are past the 1.5% bound of a quiet control and
support no claim; csv-incremental is one of them in both runs. Bytes and allocations of the `size`
profile are those of `speed` (geometric means 1.000), and its `parser.go` is 0.893 times the size of
the `speed` one, a stripped program 0.986 times.

An earlier candidate (`a2270ac88`) changed `MatchLiteralLogical` alone. Its run of the same method,
without a baseline run in the window, gave the `size` profile 1.028 over the ten language grammars and
CEL 1.069, since the parsers of CEL and the other grammars generated without the limit controls call
`MatchLiteral`.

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

Adopted as the implementation of the matches. With it the `size` profile meets the bounds of record
136 against `speed`: 1.019 over the ten language grammars (at most 1.03), every grammar within 6%
(worst JSON 1.041), and `parser.go` smaller by more than 1% on all ten. CEL goes from 1.062 to 1.032.
What remains is the call of each literal that the profile does not print in place.
