# 175. The Lazy-Input-Count Setting

- **Status**: Implemented
- **Date**: 2026-12-01
- **Mechanisms**: [G230](../mechanisms/G230-lazy-input-count.md)
- **Flags**: `lazy-input-count`
- **Reference controls**: `sxir_reference_eager_input_count`
- **Decides**: `lazy-input-count` adopted

## Problem and Mechanism

A generated Go parser reads its UTF-8 input in place in both position units
([design record 088](../../design/records/088-utf8-input-in-place.md)). The default compute budget of a parse
in code points depends on the number of code points of its input, which a parse that reads in place
does not have without counting the whole input before it starts.

The setting `lazy-input-count` starts such a parse with the budget of a lower bound of the count,
⌈L/4⌉ for L bytes, and counts the input once when the units pass that budget
([lazy input count](../mechanisms/G230-lazy-input-count.md)). Off, the parser counts it before the parse.

The engines decode a string before the parse and know its length. A reader parse of a source with a
size does not: it reads the source as the parse demands it, and an exact count before the parse
would read the whole source once more. The engines start such a parse in code points under the
default budget with the budget of the same lower bound and count the source when the units pass it.
The engines take no settings from the pipeline: one runtime runs the parsers of every grammar, so
the eager count is their reference control `sxir_reference_eager_input_count`, which counts the
source before the parse.

## Reproduction

```sh
go test -run 'TestLazyInputCount' ./pkg/runtime/libgo
go test -run 'TestOptimizationDisabledUnits/(lazy-input-count|all)$' ./internal/backend/codegen/golang/print
go test -tags sxir_long -run 'TestBackendClaims$/lazy-input-count' ./internal/testing/opttest
go test -run 'TestReader(LazyCount|DefaultBudget)' ./internal/runtime/engine
hack/test-reference-tags.sh sxir_reference_eager_input_count
```

The library test runs inputs whose units straddle the budget of the lower bound and of the exact
count, in each unit, and checks that the decision and the limit error are those of the exact
budget, with the count made at most once. The engine tests check that a reader parse that fails at
its first byte reads only what it demands, and that one whose units pass the bound counts its source
and decides as the string parse; the transcript of the reference control compares both forms on
the reader witness.

## Axes Measured

| Axis | Workloads | Result |
|:--|:--|:--|
| Compute units, results | The library test and the flag-parity corpus | Equal with the setting on and off |
| Time | — | Not measured: it waits for a timing window on the reference machine |

## Decision

On in every profile until a timing window measures it. The setting keeps the decision and the error
of every parse and removes a pass over the input from the parses that end within the budget of the
bound, so it is on by default without a measurement of time; the decision to adopt it, or to turn it
off where the count it defers costs more than the pass it saves, waits for that measurement.
