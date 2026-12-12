# 166. Placeholder Expectation Advance

- **Status**: Removed: superseded by [record 210](210-inline-farthest-register.md), after which a parse without expectations keeps no entry to advance
- **Date**: 2026-11-30
- **Mechanisms**: M170 (retired; superseded by [M210](../mechanisms/M210-inline-farthest-register.md))
- **Reference control**: `sxir_reference_expect_advance`

## Problem and Mechanism

A parse that does not record expectations, such as a recognition, keeps the
placeholder entry in the record of its farthest failure. Such a parse fails
at a new farthest position at nearly every token end. Each of those failures
went through the full record path of `expect`: it reset the record and added
the placeholder again. In generated Go that path is the cold function that
the inlined guard of `Expect` calls. In a CPU profile of the generated Go
recognizer on the 256 KB JSON input of the benchmarks, that function held
about 11% of the flat samples.

The `expect` composition now asks `exp.advances` first. When the parse does
not record expectations and the record holds the placeholder, the failure
only moves the farthest position (`exp.advance`). The record is the one the
full path builds. Units do not change. The reference interpreter, the
conformance cases with three mutants, and the Go engine, Go library and
TypeScript printers implement both operations. The conformance accepts
`false` from `exp.advances` where the model answers `true`, because the full
path reaches the same record.

The reference build tag `sxir_reference_expect_advance` makes
`exp.advances` false in the engines and the generated Go library. Its
witnesses are the corpus cases `capture frames` and `many memoized rules`,
whose failing inputs reach the farthest position many times.

## Reproduction

```sh
go test -run 'Exp' ./internal/ir/code/exec/... ./internal/runtime/state ./pkg/runtime/libgo ./internal/backend/codegen/common
hack/test-reference-tags.sh sxir_reference_expect_advance
```

## Axes Measured

| Axis | Workloads | Result |
|:--|:--|:--|
| Results, units | Conformance cases; the corpus of the backend-claims test | Identical; the transcript comparison runs in the reference-tag check |
| Time | Generated `Recognize`, JSON (`BenchmarkRecognize/JSON/generated`) | Not established. Alternating rounds against `47f172ea6` on a loaded machine (load average 15–36) gave about 2.98–3.02 ms before, and about 2.61–2.76 ms with this mechanism and record 165 together. A measurement window times it |

## Decision

Adopted, and on in the default build. It removes the record work that a
parse without expectations repeats at nearly every token.
