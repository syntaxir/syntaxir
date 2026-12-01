# 170. The Lazy-Input-Count Setting

- **Status**: Adopted
- **Date**: 2026-12-01
- **Mechanisms**: [G120](../mechanisms/G120-lazy-input-count.md)
- **Flags**: `lazy-input-count`
- **Decides**: `lazy-input-count` adopted

## Problem and Mechanism

A generated Go parser reads its UTF-8 input in place in both position units
([design record 088](../../design/records/088-utf8-input-in-place.md)). The default compute budget of a parse
in code points depends on the number of code points of its input, which a parse that reads in place
does not have without counting the whole input before it starts.

The setting `lazy-input-count` starts such a parse with the budget of a lower bound of the count,
⌈L/4⌉ for L bytes, and counts the input once when the units pass that budget
([lazy input count](../mechanisms/G120-lazy-input-count.md)). Off, the parser counts it before the parse.

## Reproduction

```sh
go test -run 'TestLazyInputCount' ./pkg/runtime/libgo
go test -run 'TestOptimizationDisabledUnits/(lazy-input-count|all)$' ./internal/backend/codegen/golang/print
go test -tags sxir_long -run 'TestBackendClaims$/lazy-input-count' ./internal/testing/opttest
```

The library test runs inputs whose units straddle the budget of the lower bound and of the exact
count, in each unit, and checks that the decision and the limit error are those of the exact
budget, with the count made at most once.

## Axes Measured

| Axis | Workloads | Result |
|:--|:--|:--|
| Compute units, results | The library test and the flag-parity corpus | Equal with the setting on and off |
| Time | — | MEASUREMENT PENDING |

## Decision

Adopted in every profile. The setting keeps the decision and the error of every parse and removes a
pass over the input from the parses that end within the budget of the bound.
