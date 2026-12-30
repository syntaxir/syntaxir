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

Instructions retired per parse, with the collector off: the difference of a run of 40 parses and one of none, divided by 40,
twice, on an Apple M5 Max. The two runs of each arm differ by at most 0.2%. They are counts, not times.

Both settings against neither, with operator dispatch, in millions. `go/parser` takes 37.1 on the calculator's input.

| Operation | Neither | Both | Change |
|:--|--:|--:|--:|
| Calculator, `Parse` | 87.4 | 72.9 | -16.7% |
| Calculator, `Recognize` | 44.9 | 30.0 | -33.2% |
| Minilang, `Parse` | 97.4 | 92.0 | -5.6% |

The allocated bytes, the values and the compute units are equal.

The lines of the Operators Rules of the bundled grammars that lack each kind of state:

| Grammar | Lines | No cut | No binding | No recovery | No capture |
|:--|--:|--:|--:|--:|--:|
| calc | 7 | 7 | 7 | 7 | 6 |
| minilang | 17 | 17 | 17 | 17 | 11 |
| cel | 13 | 13 | 13 | 13 | 9 |
| cue | 17 | 17 | 17 | 17 | 2 |
| golang | 46 | 46 | 46 | 46 | 16 |
| python | 23 | 23 | 23 | 23 | 6 |
| duckdb | 78 | 78 | 78 | 78 | 27 |
| typescript | 62 | 30 | 62 | 62 | 27 |

## Limitations

With the carry, the match of an operator is still held whole, because the carry holds it whole. Only
`returned-operators` lets the functions hold it field by field.
