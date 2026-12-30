# 253. Returned Operator Outcomes

- **Status**: Experiment
- **Date**: 2026-12-29
- **Mechanisms**: [G700](../mechanisms/G700-returned-operator-outcomes.md)
- **Flags**: `returned-operators`
- **Decides**: `returned-operators` experiment

## Problem and Mechanism

The functions of an Operators Rule keep the settled outcome of an iteration in a carry. The carry holds the attempt, its
position, the nesting, the newest insertion, the environment, the cut failure and a recorded failure. An iteration
copies the attempt into it and out of it, a level copies the whole carry before each right operand, and an activation
copies the carry of its caller.

With `returned-operators`, a level leaves the outcome that ends it in one register of the parser, and the level around
it reads the operator there. It copies the attempt only when it applies the operator. The form needs a rule whose
operands and infix operators always consume input, in which an iteration takes the carry exactly when it follows a right
operand or the operand of a prefix operator.

## Applicability

| Execution profile | Applied / Partial / Not applied / Not applicable | Reason |
|:--|:--|:--|
| Generated Go, Node, recognizer and typed tables | Partial | The Operators Rules that meet the condition: 27 of the 28 of `testdata/grammars`, `examples` and `sxir.sxir`, all but `rule_expr` of `sxir.sxir`, whose juxtaposition matches without input |
| Generated TypeScript | Not applied | The TypeScript library keeps the carry |
| Engine and VMs | Not applied | The engine keeps the carry, which is the contract's own form |

## Reproduction

Baseline: the default. Candidate: `-opt returned-operators`, at the same revision. The workload is the calculator on
`ArithInput(20000)`: generated `Parse`, typed `ParseValue` and `Recognize`.

## Results

Instructions retired per parse, with the collector off: the difference of a run of 40 parses and one of none, divided by 40,
twice, on an Apple M5 Max. The two runs of each arm differ by at most 0.2%. They are counts, not times.

The setting alone, on a revision without operator dispatch, in millions:

| Operation | Off | On | Change |
|:--|--:|--:|--:|
| Calculator, `Parse` | 95.3 | 91.1 | -4.4% |
| Calculator, typed `ParseValue` | 91.9 | 87.7 | -4.6% |
| Calculator, typed `ParseValue` with `typed-lowering` | 70.9 | 66.5 | -6.2% |
| Calculator, `Recognize` | 52.9 | 48.6 | -8.1% |
| Minilang, `Parse` | 116.6 | 115.1 | -1.3% |

With [`operator-line-state`](254-operator-line-state.md), which this setting lets hold the match of an operator field by
field, record 254 has the counts of both together.

## Limitations

The match of an operator is still copied once when it is recorded and once when it is applied, with the fields that a
line without captures, cuts and recovery never sets.
