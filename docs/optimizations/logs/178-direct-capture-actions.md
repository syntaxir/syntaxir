# 178. Direct Capture Actions

- **Status**: Adopted
- **Date**: 2026-12-05
- **Mechanisms**: [A310](../mechanisms/A310-direct-capture-actions.md)
- **Reference control**: `sxir_reference_action_direct`

## Problem and Mechanism

The engines run each rule action by evaluating its action program. Counted
on the benchmark workloads, many of those evaluations run the same two
instructions: an action that returns one of its captures (`=> $x`) lowers to
`TCap` of the capture's slot, then `TRet` of that register. Each such
evaluation sets up the evaluation context and takes and clears registers for
two instructions, and its result is the capture's value with its box opened.

The engine now recognizes that program when it sets a rule's action
(`Rule.SetAction`) and keeps the slot. When the rule finishes, it takes the
value from the slot and makes it the rule's value with `Parser.ActionValue`.
`ActionResult` uses the same function for an evaluated program, so the two
paths treat an absent capture, a node and a boxed value alike. The program
counts no units, makes no node and cannot fail, so skipping it changes no
result, unit, error or event. A boxed value, such as a number that a capture
holds, is boxed again with the range of the action's input, as the evaluated
program does.

The direct path takes no registers. The memory count includes the capacity of
the register files, so a parse whose other actions need fewer registers than
the capture action can count less memory.

The actions of the lines of an Operators Rule keep their evaluation. The
generated parsers print their actions as code and do not change.

## Reproduction

```sh
go test -run 'TestCapturedSlot' ./internal/runtime/state
go test -run 'TestCaptureAction' ./internal/runtime/engine
go test -tags sxir_reference_action_direct -run 'TestCaptureAction' ./internal/runtime/engine
hack/test-reference-tags.sh sxir_reference_action_direct
```

The counts below came from temporary counters in `ActionProgram.Eval` and in
its instruction loop, which are not part of the change. They parsed the full
benchmark inputs on each engine in the default and the reference build.

## Axes Measured

Evaluations and instructions of action programs in one parse of each full
benchmark input, the same on the closure engine and both VMs. "Direct" counts
the actions that finish from the capture slot.

| Workload | Evaluations (reference) | Evaluations | Direct | Instructions (reference) | Instructions |
|:--|--:|--:|--:|--:|--:|
| JSON | 46,648 | 26,211 | 20,437 | 281,216 | 240,342 |
| CSV | 5,002 | 5,002 | 0 | 80,023 | 80,023 |
| XML | 35,987 | 21,485 | 14,502 | 280,689 | 251,685 |
| Arith_OperatorsRule | 29,077 | 29,076 | 1 | 232,780 | 232,778 |
| Minilang | 22,807 | 12,004 | 10,803 | 127,240 | 105,634 |
| Outline | 21,612 | 19,959 | 1,653 | 138,141 | 134,835 |

| Axis | Workloads | Result |
|:--|:--|:--|
| Results, units | The corpus of the backend-claims test; the engine tests of capture actions | Identical; the transcript comparison runs in the reference-tag check |
| Allocations | `testing.AllocsPerRun` of a parse of each input above, per engine | Unchanged: the counts of the two builds differ by at most one object, as do repeated runs of one build; the direct path makes no allocation that the program did not make |
| Time | — | Not measured |

## Decision

Adopted, and on in the default build. It removes the evaluation of every
capture-returning rule action without changing what a parse returns or
counts. The reference build keeps the evaluation for comparison.

## Correction of 2026-12-29

The memory count holds the registers at the most slots that the running bodies had in use at once in each bank, not at
the capacity of the banks. So the registers that the direct path does not take count only where they would have raised
that peak.
