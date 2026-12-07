# 184. Guarded TypeScript Stack Truncation

- **Status**: Implemented
- **Date**: 2026-12-07
- **Mechanisms**: [G300](../mechanisms/G300-guarded-typescript-stack-truncation.md)
- **Flags**: `ts-guarded-lengths`
- **Decides**: `ts-guarded-lengths` adopted

## Problem and Mechanism

A generated TypeScript parser truncates its trail, its recovered errors and
other stacks at every backtracking point and at every rule return, where the
stack mostly has the length already. In V8 a store to the length of an array is a
call into its runtime even when it keeps the length. The library now truncates
through one function, `truncate(a, n)`, which stores the length only when the
array is longer than `n`, and the printer prints the same call. The result of a
truncation is the same array either way, so values, errors and units do not
change.

With `ts-guarded-lengths` off, the generator assembles the library with the
body of `truncate` as the bare store `a.length = n;`, the reference form. The
printed parser is unchanged by the setting.

## Applicability

| Execution profile | Applied / Partial / Not applied / Not applicable | Reason |
|:--|:--|:--|
| speed, memory, size | Applied | The guard is a comparison per truncation, on in every profile |

## Reproduction

A microbenchmark of 5e7 truncations that keep the length (Node.js on Apple M-series, diagnostic only, loaded
machine) took 2.8 to 3.7 s as a bare store and 0.4 to 0.56 s behind the guard. A second run of 2e7 rounds of
two pushes and two truncations gave 0.62 s for the guard written inline and 0.61 s for the call of `truncate`,
so the helper costs nothing over the inline guard. A CPU-time comparison of guarded generated code against its base
(loaded machine) gave JSON 0.84, Operators Rule arithmetic 0.51 and Minilang 0.60 of the base time. No timing
window has run.

## Results

| Workload | Baseline | Candidate | Change | Uncertainty |
|:--|--:|--:|--:|:--|
| Time of TypeScript Parse | not measured | not measured | | The diagnostic figures above were taken on a loaded machine; the next window times the setting |

## Correctness and Tradeoffs

Every truncation of a stack in the library and in printed code goes through `truncate`; a test pins that no bare
store of a length remains in the generated library and that the off setting assembles the bare body. The cost is one
comparison per truncation.

## Decision and Limits

Adopted by default; the exact gain is for the next measurement window to state.
