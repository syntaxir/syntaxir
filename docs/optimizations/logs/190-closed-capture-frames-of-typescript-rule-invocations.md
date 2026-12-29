# 190. Closed Capture Frames of TypeScript Rule Invocations

- **Status**: Implemented
- **Date**: 2026-12-09
- **Mechanisms**: [G330](../mechanisms/G330-closed-capture-frames.md)
- **Flags**: `ts-frame-reuse`
- **Decides**: `ts-frame-reuse` adopted

## Problem and Mechanism

Every invocation of a rule with captures allocated a frame, an array of one slot per capture, and nothing
referred to it once the rule's value was made. The profile of the generated TypeScript parsers (untimed
`node --cpu-prof`, shared class, the benchmark inputs, on the stack that holds G300 and G310) put the opening of frames at
8.4% of the self time of the JSON parse and 3.4% of the CSV parse, and the collector at 14.9% and 16.8%.

`invoke` now ends with `frame.close` of its frame (spec/exec-ir/operations.md), which a target may implement as
a pool. The library keeps the closed frames of each size up to 16 slots, at most 256 of a size, each emptied when it is
closed, and the opening of a frame gives out a closed frame of the size if there is one. The counted memory of a frame is the
same whether it is new or reused, so units and limits do not change.

*Correction (2026-12-29):* the count held every opening of a frame, so a frame that served many calls was counted once
for each. The capture frames are a working stack, which counts at the most it has held at once
([record 066](../../design/records/066-limits-by-purpose.md)): the count now holds the frames in use at their peak, with the
setting on and off alike.

With `ts-frame-reuse` off, the library is assembled without the call of `freeFrame` and without the lookup of a
closed frame, the reference form. The printed parser is the same text either way.

## Why a Closed Frame Is Not in Use

`frame.close` requires that no trail entry and not the current frame refer to the frame. A trail entry refers to the
frame only if it was pushed while the frame was current, which is after the invocation took the length of the
trail at its start. `invoke` truncates the trail to that length and makes the caller's frame current before it
closes the frame, and the value of the rule holds the captures, not the frame. The frames that a repetition of the
printed parser opens are not closed. A test pins this with a debug library whose `freeFrame` asserts the
requirement: it holds in every parse of the corpus and of a grammar of nested frames whose actions read the frames, in every mode (plain, types,
observability, limits, Document) and in a stream, and it trips when `invoke` closes a frame with its trail entries kept,
while it is current, twice, or with its captures kept. A frame that is given out holding captures or to two
invocations at once is also seen in the results alone.

### Stream release

`stream.release` truncates the trail in the middle of the start rule's call, which stays active for the whole
stream. If it truncated to 0, a rule that encloses the release with a mark above 0 would put the entries of its
later captures below its mark, where its end does not drop them, and it would close a frame that the trail still
refers to. The library therefore keeps the length that the trail had when the repetition began (`streamStart`,
`trailFloor`) and truncates to it: the call of the start rule at depth 1, the only one that streams, began before
that length, so the mark of every invocation that encloses a release is at most the floor, and every entry above
the floor was made by a call that has returned. The entries below it are the start rule's own, which its end
drops. A stream test with captures before and after the repetition and in the elements runs the debug library.

## Applicability

| Execution profile | Applied / Partial / Not applied / Not applicable | Reason |
|:--|:--|:--|
| speed, memory, size | Applied | Fewer allocations; the pool is bounded and the code is small |

## Reproduction

Profile shares of one untimed run each of the JSON input (256 KiB) and the CSV input (5000 rows), on the stack
before this change: the opening of frames 8.4% (JSON) and 3.4% (CSV) of the self time, the collector 14.9% and 16.8%,
`truncate` 9.6% and 4.4%. These are shares of one sampled run, not timings; no timing window has run.

## Results

| Workload | Baseline | Candidate | Change | Uncertainty |
|:--|--:|--:|--:|:--|
| Share of the opening of frames in the self time, JSON | 8.4% | not measured | | Profile share of one run |
| Share of the opening of frames in the self time, CSV | 3.4% | not measured | | Profile share of one run |
| Time of TypeScript Parse | not measured | not measured | | The next window times the setting |

## Correctness and Tradeoffs

A closed frame is emptied, so a later frame never holds what an earlier one held. The pool keeps at most 256
frames of a size, so a deep recursion does not leave its frames behind. Tests pin the text of the library on and
off, and poison the reuse: a frame not emptied on close, closed twice, closed before its value is made, closed
with its trail entries, and closed while it is current each give results that differ from the engine's. The parity
test runs the corpus with the setting off.

## Decision and Limits

Adopted by default, pending a timing window: only profile shares are measured, and the gain is not. The frames of repetitions that the printed parser opens still allocate once per repetition.
