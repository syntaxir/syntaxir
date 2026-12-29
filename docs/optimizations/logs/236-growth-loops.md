# 236. Growth Loops

- **Status**: Experiment
- **Date**: 2026-12-19
- **Mechanisms**: [M223](../mechanisms/M223-growth-loops.md)
- **Flags**: `growth-loops`
- **Decides**: `growth-loops` experiment

## Problem and Mechanism

A left-recursive rule written as a choice of step rules and base alternatives, as each level of the left-recursive
calculator (`expr = add / term`, `add = l:expr ws op:("+" / "-") #atomic r:term => Binary{...}`), grows through the
general growth of the library: a framed evaluation of the leader's body for each step, the step rule called through its
own frame, and the left call answered by a lookup of the growth in progress
([design record 103](../../design/records/103-growth-loops.md)).

The setting `growth-loops` makes the build mark such leaders, and the plan of the generated Go tables gives each a
growth-loop function: the leader's body in a loop, with the step rules lowered in place and the left call read from the
current result. In the Node table each evaluation made in place has a frame of the runtime
([Growth Loops](../mechanisms/M223-growth-loops.md)). The leader's call keeps its memo door and runs the loop in place of the growth when the parse takes direct calls.

## Applicability

| Execution profile | Status | Reason |
|:--|:--|:--|
| Generated Go recognizer, typed and Node parses | Partial | Leaders of the step shape whose body reaches no recovery and no binding |
| Documents, observed parses, parses that insert missing tokens | Not applied | They take the growth, as for `direct-left-calls` |
| Closure engine, VMs, TypeScript | Not applicable | Not built yet; they grow every leader |

## Reproduction

```sh
go run ./bench/value-instructions -workloads calclr,calc,json -compare growth-loops
go test -run 'TestGrowthLoops' ./internal/backend/codegen/golang/print
go test -run 'TestVerifyModule' ./internal/ir/code/flow
```

## Results

Instructions retired per input byte, with the collector off, on the workloads of `bench/value-instructions` (the
calculators on 2,000 operands, JSON on 256 KiB), with limit controls, off and on:

| Workload | Unit | `ParseValue`, off | On | Change | `Recognize`, off | On | Change |
|:--|:--|--:|--:|--:|--:|--:|--:|
| Calculator, left recursion | code points | 1415.3 | 1117.3 | −21.1% | 1148.0 | 876.5 | −23.7% |
| Calculator, left recursion | bytes | 1410.3 | 1112.1 | −21.1% | 1143.1 | 871.8 | −23.7% |
| Calculator, Operators Rule | code points | 687.8 | 688.2 | +0.06% | 395.7 | 395.7 | 0 |
| Calculator, Operators Rule | bytes | 683.0 | 683.0 | 0 | 395.8 | 395.9 | +0.03% |
| JSON | code points | 292.5 | 291.9 | −0.21% | 161.5 | 161.5 | 0 |
| JSON | bytes | 264.5 | 263.2 | −0.49% | 161.4 | 161.3 | −0.06% |

Without limit controls, the left-recursive calculator goes from 1304.7 to 1001.5 (−23.2%) in `ParseValue` and from
1060.0 to 782.9 (−26.1%) in `Recognize`, in code points. The grammars without an eligible leader generate the same parser with the setting on, so
their changes, at most 0.5%, are differences between runs. Time and generated code size are not measured.

These counts are of a loop that did not clear the captures before each evaluation of a body, which a grammar with an
optional capture in a step needs. The clears add a few stores to each step and are not counted yet.

The typed loop still holds the current result as a dynamic value; the typed register of the design record is a later
stage.

## Correctness and Tradeoffs

The loop evaluates the leader's body as the growth does, step by step, with the same calls in the same states
([Growth Loop](../../../spec/proofs/left-recursion.md#theorem-3-growth-loop)). `TestGrowthLoops` compares the
generated parsers with the setting on with the engine, in values, errors and compute units, on the left-recursive
calculator with 40 random expressions and a corruption of each (400 in the long tier), and the calculator's inputs of the equal-units corpus, and on grammars with steps in place, value-free leaders
and a leader that a predicate calls. `TestGrowthLoopsLimits` compares the parsers with the setting on and off under
expectations, in bytes, observed, with a sweep of compute limits and with depth limits 1 to 12.

With the setting off, the generated parser is the same as before apart from the library, whose calls test for a
growth loop, so an embedded copy of it differs.

## Decision and Limits

An experiment, off in every profile, until a window times it and the engines and TypeScript have the loop.
