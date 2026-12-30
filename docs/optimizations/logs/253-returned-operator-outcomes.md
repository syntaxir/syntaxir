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

Not yet counted.

## Limitations

The match of an operator is still copied once when it is recorded and once when it is applied, with the fields that a
line without captures, cuts and recovery never sets.
