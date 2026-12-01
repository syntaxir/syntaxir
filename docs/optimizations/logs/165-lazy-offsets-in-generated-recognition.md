# 165. Lazy Offsets in Generated Recognition

- **Status**: Superseded by [design record 088](../../design/records/088-utf8-input-in-place.md): generated Go reads its input in place and builds no offset table, so the recognition this record measures has no table to defer
- **Date**: 2026-11-30
- **Mechanisms**: [R080](../mechanisms/R080-lazy-code-point-offsets.md)
- **Reference control**: `sxir_reference_lazy_offsets`

## Problem and Mechanism

A parse in code points decodes its input into code points. A parse that takes token text also needs the
byte offset of each code point, so that a text slices the source. The engines build that table only
when the parse will take text: a recognition prepares its input without it, and its first text, if a
predicate reads one, builds it then (record 030). The generated Go recognizer prepared its input as
`Parse` does: every `Recognize` call wrote a table of four bytes per code point that a value-free parse
never read. On the 256 KB JSON input of the benchmarks, that is 1 MB of writes per call, besides the
1 MB of decoded code points.

The generated Go library now does what the engines do. `Recognize` prepares its input without the
table, and the first text of the parse builds it (the source decoding of the Go library, which already built it for an input
with invalid UTF-8). That build reuses the table buffer of an earlier parse from the pool, as an eager
build would. `Parse`, `ParseValue` and Documents prepare their input as before. The units of a parse do
not change: input preparation counts no unit (spec/runtime/parsing.md, Compute Units).

The mechanism had no control. The reference build tag `sxir_reference_lazy_offsets` now builds the
table while decoding for every code-point input, in the engines and in the generated Go library. Its
witness is the corpus case `capture frames` of the backend-claims test. The case's predicate reads the
text of a capture in a recognition, so the lazy table is built during the parse, over inputs with and
without characters beyond ASCII.

## Reproduction

```sh
go test -run 'TestRecognitionOffsetsOnFirstText|TestTextDecodes' ./pkg/runtime/libgo
hack/test-reference-tags.sh sxir_reference_lazy_offsets
```

## Axes Measured

| Axis | Workloads | Result |
|:--|:--|:--|
| Results, units | The corpus of the backend-claims test | Identical in the reference build |
| Allocations | Generated `Recognize`, JSON | Unchanged: the pool keeps both buffers |
| Time | Generated `Recognize`, JSON (`BenchmarkRecognize/JSON/generated`) | Not established. Three alternating one-second rounds against `47f172ea6` on a loaded machine (load average 15–36) gave 2.98–3.02 ms before and 3.01–3.14 ms after, within the noise of that load. A CPU profile of the same benchmark puts the input preparation at 9.2% of the samples before and 7.1% after. A measurement window times it |

## Decision

Adopted, and on in the default build. It removes work that a recognition did not use, and it brings
generated Go to what the engines already do.
