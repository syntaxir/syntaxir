# 254. Operator Line State

- **Status**: Experiment
- **Date**: 2026-12-29
- **Mechanisms**: [G710](../mechanisms/G710-operator-line-state.md)
- **Flags**: `operator-line-state`
- **Decides**: `operator-line-state` experiment

## Problem and Mechanism

The functions of an Operators Rule save and restore, around every line, all that a line could change: the cut flag, the
variables, the recovered errors and the captures. They pass each match of an operator on with all of it. The lines of
an arithmetic grammar change nothing but the position.

With `operator-line-state`, each function keeps only the state that the lines it runs can change. Each kind of state is
judged for each line alone.

## Applicability

| Execution profile | Applied / Partial / Not applied / Not applicable | Reason |
|:--|:--|:--|
| Generated Go, Node, recognizer and typed tables | Partial | The Operators Rules with a line that lacks a kind of state |
| Generated TypeScript | Not applied | The TypeScript library runs the lines |
| Engine and VMs | Not applied | The engine keeps the whole state, which is the contract's own form |

## Reproduction

Baseline: the default, and `-opt returned-operators`. Candidates: `-opt operator-line-state`, and
`-opt returned-operators,operator-line-state`, at the same revision. The workload is the calculator on
`ArithInput(20000)`: generated `Parse`, typed `ParseValue` and `Recognize`.

## Results

Not yet counted.

## Limitations

With the carry, the match of an operator is still held whole, because the carry holds it whole. Only
`returned-operators` lets the functions hold it field by field.
