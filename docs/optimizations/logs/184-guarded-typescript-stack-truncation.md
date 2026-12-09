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
array is longer than `n`, and the printer prints the same call. For `n` not above the length of `a`
(the only case in which a truncation changes an array), the result is the same array with or without the guard; for `n`
above the length the guard stores nothing and the bare store would have padded the array with holes, which no caller
relies on, because every `n` passed is a length recorded earlier from the same array, and marks nest, so the array is never shorter than a live mark and the case does not occur. So values, errors and units do not
change.

With `ts-guarded-lengths` off, the generator assembles the library with the
body of `truncate` as the bare store `a.length = n;`, the reference form. The
setting changes the body of `truncate` in the library and nothing else: a
parser that embeds its library differs in that body, and a parser that imports
its library is the same text either way.

## Applicability

| Execution profile | Applied / Partial / Not applied / Not applicable | Reason |
|:--|:--|:--|
| speed, memory, size | Applied | The guard is a comparison per truncation, on in every profile |

## Reproduction

The generated-code tests pin the text of both forms and the conformance suites run with each. No timing window has
run, so no time is claimed.

## Results

| Workload | Baseline | Candidate | Change | Uncertainty |
|:--|--:|--:|--:|:--|
| Time of TypeScript Parse | not measured | not measured | | No window has run |

## Correctness and Tradeoffs

Every truncation of a stack in the library and in printed code goes through `truncate`; a test pins that no bare
store of a length remains in the generated library and that the off setting assembles the bare body. The cost is one
comparison per truncation.

## Decision and Limits

Adopted by default. The gain is not measured yet.
