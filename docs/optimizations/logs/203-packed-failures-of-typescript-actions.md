# 203. Packed Failures of TypeScript Actions

- **Status**: Adopted
- **Date**: 2026-12-12
- **Mechanisms**: [G420](../mechanisms/G420-packed-action-failures.md)
- **Flags**: `ts-packed-failures`
- **Decides**: `ts-packed-failures` adopted

## Problem and Mechanism

An action expression and a composition of the library that can fail (`index`, `binary`, `length`, `text` and the
others of the action component) return two results in Exec IR: the value and the failure, null when there is none.
The TypeScript printer returned them as an array of two, so every action that a parse ran allocated an array, and so
did every call of such a composition. The allocation profile of the generated parsers (sampled with the inspector's
heap profiler including collected objects, untimed, the inputs of the TypeScript benchmarks) put the action functions
among the larger allocation sites of the JSON, CSV and calculator parses.

With `ts-packed-failures`, the printer prints such a pair as one value, as it prints the pair of a rule's result and
its success: the value when the failure is null, and the failure otherwise. A failure that is not null is an
`ActFailure`, which holds the text of the failure and which no value of an action expression is. The failure of a
pair that a statement binds reads as a test of the value (`x instanceof ActFailure`), and inside the branch that
found it not null as the value itself. An action (`Action` of the library) returns `Value | ActFailure`, and the
library reports the failure from its message. An operation that makes a failure (`val.fail` and the failure of a
cast) makes an `ActFailure`. A result that is returned with a failure must read and write no state, because only the
failure is evaluated then; the printer fails on any other.

With `ts-packed-failures` off, the printer and the library keep the arrays, the reference form.

## Applicability

| Execution profile | Applied / Partial / Not applied / Not applicable | Reason |
|:--|:--|:--|
| speed, memory, size | Applied | One array less per action and per call of a composition that can fail, and shorter code |

## Reproduction

A copy of each bundle, generated with `sxir gen -lang ts -types -recognize`, counted the arrays that its actions and
the compositions that can fail return, in one `parse` of each input of the TypeScript benchmarks
(`internal/bench/inputs`, at the sizes of the TypeScript workloads of the benchmarks). The result of each parse,
written with `marshal`, has the same SHA-256 with the setting on as on the previous revision.

`go test ./internal/backend/codegen/typescript/print -run 'TestPackedFailures'` pins the forms of the bundle and the
library on and off, and runs a corpus of actions, predicates and a binding that fail through compositions and a cast,
in every mode, with the code changed in one way each: an action's failure that is not reported, a predicate or a
binding that takes the value of a failing action, a failure of a composition that an action does not check and a
failure made as its text each fail.

## Results

| Workload | Arrays, off | Arrays, on | Uncertainty |
|:--|--:|--:|:--|
| JSON | 46,648 | 0 | Exact count |
| CSV | 5,003 | 0 | Exact count |
| XML | 72,832 | 0 | Exact count |
| Arith_OperatorsRule | 29,077 | 0 | Exact count |
| Arith_LeftRec | 55,723 | 0 | Exact count |
| Minilang | 24,008 | 0 | Exact count |
| Outline | 48,223 | 0 | Exact count |
| Time of TypeScript Parse | not measured alone | not measured alone | See Decision and Limits: the five settings together |

The embedded `lib.ts` of the JSON parser grows by 289 bytes (the class `ActFailure`), and its `parser.ts` shrinks by
64 bytes.

## Correctness and Tradeoffs

A pair packs only where its value is never an `ActFailure`, which holds for every value of an action expression and
every result of a composition. The value of a composition that fails is not read: its callers return the failure.
Compute units do not change: the arrays were no event of a parse. The equality of two values (`equal`), whose pair is
a result and a flag of whether the pair has an equality, is not a failure and stays an array.

The alternative kept the failure apart from the value, in a field of the parser that an action sets and its caller
reads and clears. That saves the arrays too, but leaves a state that every caller must clear and that a nested
composition could overwrite before it is read. The packed value carries its failure along every return, so no state
outlives a call, and it costs one type test where the field cost a read and a write.

## Decision and Limits

Adopted: on in every profile. The timed run of 2026-12-15 (M5 Max, Node 24, 6 to 20 rounds with an A/A control)
compared the parser with this setting and the other four of records 202 to 206 on against the same parser with all
five off. With the five on, the time is 0.886 of that without them for ParseValue of JSON (95% interval 0.854 to
0.959), 0.868 for ParseValue of Arith_LeftRec (0.823 to 0.947), 0.911 for ParseValue of Outline (0.897 to 0.935) and
0.929 for Parse of Minilang (0.896 to 0.987). No other workload gives a claim: its interval holds 1, its control is
noisy, or it had no control. The run measured the five together, so it gives no time for this setting alone.