# 254. Operator Line State

- **Status**: Adopted
- **Date**: 2026-12-29
- **Mechanisms**: [G710](../mechanisms/G710-operator-line-state.md)
- **Flags**: `operator-line-state`
- **Decides**: `operator-line-state` adopted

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

Baseline: `-no-opt rule-ends,returned-operators,operator-line-state`. Candidates: the same without
`operator-line-state` in the list, and without both settings of the operators, at the same revision. The workload is the calculator on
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

The decision counts every benchmark grammar. Instructions retired per parse as above, the median of three readings, with `-lib import`. "Added" is the change where
the other two of `rule-ends`, `returned-operators` and `operator-line-state` are already on. `Program` is the size of a
linked program with the parser, its recognizer, its typed table and the limits, for the setting alone. The median spread
of the three readings is 0.1% and that of nine in ten rows at most 0.6%.
They were counted on 2026-12-31 on main at `963d79642a` with the fix of empty operator results and these settings.

| Grammar | `Parse` | added | `ParseValue` | added | `Recognize` | added | Program |
|:--|--:|--:|--:|--:|--:|--:|--:|
| Calculator | -9.2% | -15.3% | -10.6% | -14.4% | -18.3% | -26.1% | -0.5% |
| Calculator, left recursion | 0.0% | +0.8% | 0.0% | +0.3% | +1.4% | -0.4% | 0.0% |
| Minilang | -4.4% | -4.4% | -5.4% | -4.8% | -7.1% | -8.0% | 0.0% |
| JSON | -0.1% | 0.0% | 0.0% | 0.0% | 0.0% | 0.0% | 0.0% |
| JSON, Japanese text | 0.0% | 0.0% | +0.1% | -0.1% | 0.0% | 0.0% | 0.0% |
| CSV | 0.0% | 0.0% | +0.1% | 0.0% | 0.0% | -0.1% | 0.0% |
| XML | -0.2% | -0.2% | -1.4% | -1.2% | 0.0% | -0.1% | 0.0% |
| YAML | 0.0% | 0.0% | 0.0% | 0.0% | 0.0% | -0.1% | 0.0% |
| CEL | -2.3% | -3.3% | -3.4% | -3.6% | -5.9% | -8.2% | -0.4% |
| CUE | -0.6% | -0.6% | -1.0% | -0.9% | -1.1% | -1.3% | 0.0% |
| Go | -0.4% | -0.3% | -0.7% | -0.8% | -0.3% | -0.4% | -0.2% |
| Python | -0.8% | -1.0% | -1.3% | -1.4% | -0.9% | -0.9% | -0.2% |
| TypeScript | -1.9% | -2.0% | -2.4% | -2.5% | -1.8% | -1.9% | -0.2% |
| DuckDB | -2.2% | -2.2% | -3.2% | -2.9% | -4.4% | -4.5% | -0.3% |

The calculator with left recursion has no Operators Rule and spreads up to 3.0%: its parser is the same
text with and without this setting. JSON, CSV, XML and YAML have no Operators Rule either, and `ParseValue` of XML
spreads up to 3.2%.

## Decision and Limits

On in every profile. It removes 0.3% to 26% of the instructions of each operation on every grammar whose expressions are
an Operators Rule, and is within the spread on the others. Every program is the same size or smaller. Record 247 has the
three settings together in the `memory` and `size` profiles, where the picture is the same. No time separates this
setting from the other two.

## Limitations

With the carry, the match of an operator is still held whole, because the carry holds it whole. Only
`returned-operators` lets the functions hold it field by field.
