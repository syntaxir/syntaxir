# 191. Popped Small Shrinks of TypeScript Stacks

- **Status**: Implemented
- **Date**: 2026-12-09
- **Mechanisms**: [G340](../mechanisms/G340-popped-small-shrinks.md)
- **Flags**: `ts-pop-shrinks`
- **Decides**: `ts-pop-shrinks` adopted

## Problem and Mechanism

After the guard of [record 184](184-guarded-typescript-stack-truncation.md), the profile of the generated
TypeScript parsers (untimed `node --cpu-prof`, shared class, the benchmark inputs, on the stack that holds G300 and
G310) still put `truncate` at 9.6% of the self time of the JSON parse and 4.4% of the CSV parse, the largest cost of the
library after the collector. What remains are the truncations that shrink the array: a store to the length of an array
that shortens it, which V8 runs in its runtime. `truncate` now pops a shrink of at most four entries, which V8
inlines, and stores the length only of a longer one, after the guard of record 184.

With `ts-pop-shrinks` off, the library is assembled without the popping line, the reference form. The printed
parser is the same text either way.

## Applicability

| Execution profile | Applied / Partial / Not applied / Not applicable | Reason |
|:--|:--|:--|
| speed, memory, size | Applied | One line of the library, no allocation |

## Reproduction

Profile shares of one untimed run each of the JSON input (256 KiB) and the CSV input (5000 rows): `truncate` 9.6%
(JSON) and 4.4% (CSV) of the self time. They are shares of one sampled run, not timings. The distribution of the
sizes of the shrinks is not measured, and no timing window has run: whether the pops are faster than the store, and
the limit of four, are to be decided by the window.

## Results

| Workload | Baseline | Candidate | Change | Uncertainty |
|:--|--:|--:|--:|:--|
| Share of `truncate` in the self time, JSON | 9.6% | not measured | | Profile share of one run |
| Share of `truncate` in the self time, CSV | 4.4% | not measured | | Profile share of one run |
| Time of TypeScript Parse | not measured | not measured | | The next window times the setting |

## Correctness and Tradeoffs

The popping loop leaves the array with the first n entries, as the store does, and does nothing for an array that is
not longer than n. A shrink of more than four entries pays a comparison more than before. Mutants of the conformance
suite change the number of pops and the return of the line, and the parity test runs the corpus with the setting off.

## Decision and Limits

Adopted by default, pending a timing window: the evidence is the profile and the mechanism of V8, and the gain is not measured; the limit of four
is a guess to be tuned by it.
