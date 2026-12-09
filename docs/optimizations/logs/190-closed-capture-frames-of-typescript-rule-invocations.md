# 190. Closed Capture Frames of TypeScript Rule Invocations

- **Status**: Implemented
- **Date**: 2026-12-09
- **Mechanisms**: [G330](../mechanisms/G330-closed-capture-frames.md)
- **Flags**: `ts-frame-reuse`
- **Decides**: `ts-frame-reuse` adopted

## Problem and Mechanism

Every invocation of a rule with captures allocated a frame, an array of one slot per capture, and nothing
referred to it once the rule's value was made. The profile of the generated TypeScript parsers (untimed
`node --cpu-prof`, shared class, the benchmark inputs, on the stack that holds G300 and G310) put `slotFrame` at
8.4% of the self time of the JSON parse and 3.4% of the CSV parse, and the collector at 14.9% and 16.8%.

`invoke` now ends with `frame.close` of its frame (spec/exec-ir/operations.md), which a target may implement as
a pool. The library keeps the closed frames of each size up to 16 slots, at most 256 of a size, each emptied when it is
closed, and `slotFrame` gives out a closed frame of the size if there is one. The counted memory of a frame is the
same whether it is new or reused, so units and limits do not change.

With `ts-frame-reuse` off, the library is assembled without the call of `freeFrame` and without the lookup of a
closed frame, the reference form. The printed parser is the same text either way.

## Why a Closed Frame Is Not in Use

`frame.close` requires that no trail entry and not the current frame refer to the frame. A trail entry refers to the
frame only if it was pushed while the frame was current, which is after the invocation took the length of the
trail at its start. `invoke` truncates the trail to that length and makes the caller's frame current before it
closes the frame, and the value of the rule holds the captures, not the frame. The frames that a repetition of the
printed parser opens are not closed. A test pins this with a debug library whose `freeFrame` asserts the
requirement: it holds in every parse of the corpus and of a grammar of nested frames, and it trips when
`invoke` closes a frame with its trail entries kept or while it is current.

## Applicability

| Execution profile | Applied / Partial / Not applied / Not applicable | Reason |
|:--|:--|:--|
| speed, memory, size | Applied | Fewer allocations; the pool is bounded and the code is small |

## Reproduction

Profile shares of one untimed run each of the JSON input (256 KiB) and the CSV input (5000 rows), on the stack
before this change: `slotFrame` 8.4% (JSON) and 3.4% (CSV) of the self time, the collector 14.9% and 16.8%,
`truncate` 9.6% and 4.4%. These are shares of one sampled run, not timings; no timing window has run.

## Results

| Workload | Baseline | Candidate | Change | Uncertainty |
|:--|--:|--:|--:|:--|
| Share of `slotFrame` in the self time, JSON | 8.4% | not measured | | Profile share of one run |
| Share of `slotFrame` in the self time, CSV | 3.4% | not measured | | Profile share of one run |
| Time of TypeScript Parse | not measured | not measured | | The next window times the setting |

## Correctness and Tradeoffs

A closed frame is emptied, so a later frame never holds what an earlier one held. The pool keeps at most 256
frames of a size, so a deep recursion does not leave its frames behind. Tests pin the text of the library on and
off, and poison the reuse: a frame not emptied on close, closed twice, closed before its value is made, closed
with its trail entries, and closed while it is current each give results that differ from the engine's. The parity
test runs the corpus with the setting off.

## Decision and Limits

Adopted by default. The frames of repetitions that the printed parser opens still allocate once per repetition.
