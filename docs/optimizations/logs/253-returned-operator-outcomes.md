# 253. Returned Operator Outcomes

- **Status**: Adopted
- **Date**: 2026-12-29
- **Mechanisms**: [G700](../mechanisms/G700-returned-operator-outcomes.md)
- **Flags**: `returned-operators`
- **Decides**: `returned-operators` adopted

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

Baseline: `-no-opt rule-ends,returned-operators,operator-line-state`. Candidate:
`-no-opt rule-ends,operator-line-state`, at the same revision. The workload is the calculator on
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

The decision counts every benchmark grammar. Instructions retired per parse as above, the median of three readings, with `-lib import`. "Added" is the change where
the other two of `rule-ends`, `returned-operators` and `operator-line-state` are already on. `Program` is the size of a
linked program with the parser, its recognizer, its typed table and the limits, for the setting alone. The median spread
of the three readings is 0.1% and that of nine in ten rows at most 0.6%.
They were counted on 2026-12-31 on main at `963d79642a` with the fix of empty operator results and these settings.

| Grammar | `Parse` | added | `ParseValue` | added | `Recognize` | added | Program |
|:--|--:|--:|--:|--:|--:|--:|--:|
| Calculator | -4.9% | -10.2% | -5.4% | -9.4% | -9.5% | -18.1% | -0.5% |
| Calculator, left recursion | -0.6% | 0.0% | +0.2% | +0.2% | +0.6% | -0.3% | 0.0% |
| Minilang | -1.5% | -1.2% | -1.8% | -1.0% | -2.3% | -3.3% | 0.0% |
| JSON | 0.0% | -0.1% | 0.0% | 0.0% | 0.0% | 0.0% | 0.0% |
| JSON, Japanese text | 0.0% | -0.1% | 0.0% | -0.1% | 0.0% | 0.0% | 0.0% |
| CSV | 0.0% | +0.1% | 0.0% | 0.0% | +0.1% | 0.0% | 0.0% |
| XML | +0.2% | 0.0% | -2.2% | -0.4% | 0.0% | 0.0% | 0.0% |
| YAML | -0.1% | +0.1% | +0.1% | +0.1% | 0.0% | -0.1% | 0.0% |
| CEL | -1.7% | -2.4% | -2.1% | -2.5% | -4.1% | -6.5% | 0.0% |
| CUE | -0.2% | -0.4% | -0.5% | -0.3% | -0.4% | -0.5% | 0.0% |
| Go | -0.1% | -0.1% | -0.2% | -0.1% | 0.0% | -0.1% | -0.2% |
| Python | -0.2% | -0.3% | -0.3% | -0.4% | -0.2% | -0.3% | -0.2% |
| TypeScript | -0.5% | -0.5% | -0.5% | -0.7% | -0.4% | -0.6% | -0.2% |
| DuckDB | -0.4% | -0.3% | -0.6% | -0.3% | -0.6% | -0.8% | -0.2% |

The calculator with left recursion has no Operators Rule and spreads up to 3.0%: its parser is the same
text with and without this setting. JSON, CSV, XML and YAML have no Operators Rule either, and `ParseValue` of XML
spreads up to 3.2%.

## Decision and Limits

On in every profile. It removes instructions where a parse applies operators, most on the calculator, and is within the spread
on Go and on the grammars without an Operators Rule, whose parsers do not change. Its value grows with
`operator-line-state`, which it lets hold the match field by field. The programs are the same size or smaller, and
record 247 has the three settings together in the `memory` and `size` profiles, where the picture is the same. No time
separates this setting from the other two.

With it off, the levels share the carry, as they do in the rules that do not meet the condition.

## Limitations

The match of an operator is still copied once when it is recorded and once when it is applied, with the fields that a
line without captures, cuts and recovery never sets.
