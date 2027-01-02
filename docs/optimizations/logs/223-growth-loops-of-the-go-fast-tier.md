# 223. Growth Loops of the Go Fast Tier

- **Status**: Adopted with [record 212](212-the-go-fast-tier-setting.md)
- **Date**: 2026-12-28
- **Mechanisms**: [G480](../mechanisms/G480-two-tier-go-recognize.md)
- **Flags**: `go-fast-tier`

## Problem and Mechanism

The fast tier of generated Go recognizers left out left recursion, so a grammar that writes its binary
operators as left-recursive rules parsed with the exact tier only
([design record 098](../../design/records/098-fast-tier-left-recursion-and-predicates.md)). In the exact
tier, every growth goes through the call protocol.

The fast tier now grows an eligible leader in a loop in the leader's call function. A local holds the end
of the current result, or -1 for the failure that the first step reads. Each step counts its unit,
checks the counter, and evaluates the leader's body against the nesting limit. A left call counts its
unit and reads the local. The growth stops at the first step that fails or does not end past the
current result, which is stored through the memo doors. The final step evaluates the base alternatives
again, because the memo and the records of sites can answer them at other units than in the first step.

## Reproduction

```sh
go test -run 'TestGrowthShapes' ./internal/ir/core
go test -run 'TestFastTierCases|TestLeaders' ./internal/middleend/fastsubset
go test -tags sxir_long -run 'TestFastTierGrowth$|TestFastTierMutants|TestFastTierCasesMatchEngine' ./internal/backend/codegen/golang/print
go test -tags sxir_long -run 'TestFastTierGrowthRandom|TestFastTierParityCases' ./internal/backend/codegen/golang/print
```

The growth tests compare the fast tier with the exact tier on the left-recursive calculator, with written
and sampled inputs, and on small grammars that each hold one case of the growth: errors, compute units,
every compute limit up to the units of an accepted input, the depth limit at the deepest nesting and one
below it, and the memo. Whether each input is accepted is also compared with a reference evaluator that
reads the grammar without the compiler's intermediate representations. Leaders that are not eligible must
keep the exact tier only. Seven mutants must each fail these checks: they leave out the unit or the check
of a step or of a left call, replay the first step's units in the later steps, return the end of the step
that stopped the growth, or do not store the result.

## Axes Measured

| Axis | Workloads | Result |
|:--|:--|:--|
| Time of Recognize | The left-recursive calculator | Not measured |
| Instructions of Recognize | The left-recursive calculator | Not measured |
| Size of the generated code | The left-recursive calculator's recognizer | Not measured |

## Decision

The growth loops are kept as a part of `go-fast-tier`, whose state and profile values
[record 212](212-the-go-fast-tier-setting.md) decides.
