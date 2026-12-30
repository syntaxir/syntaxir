# 247. Rule Ends

- **Status**: Adopted
- **Date**: 2026-12-28
- **Mechanisms**: [G670](../mechanisms/G670-rule-ends.md)
- **Flags**: `rule-ends`
- **Decides**: `rule-ends` adopted
- **Design**: [Per-Rule Printed Node Constructors](../../design/records/101-per-rule-printed-node-constructors.md)

## Problem and Mechanism

The general end of a rule (`Parser.Finish`) reads the entry of the rule in the rule table to find what to do, runs the
action through a function value, checks the type of its result, and searches the structs that the action recorded for
the one to give the range of the rule. A struct literal first takes the range that covers its fields, which the range of
the rule then replaces. All of it but the test of the value itself is fixed by the grammar.

`rule-ends` gives each rule a function that does what is left, lowered from the Core IR of the rule. The general end calls
it where a rule has one, and the printed call of a plain rule calls it directly. The function takes the rule as a
parameter, so the rules whose ends do the same share one, in all tables of the parser.

An Operators Rule makes a value at each application of an operator, and the library makes it through a closure of the
line, a context and a deferred release. With `rule-ends`, one function of the rule applies its operators: it evaluates
the action of each line in place and finishes the result by its form, as a rule end does. An operand line has a
function too where its value has such a form.

A rule whose value is the text of its match, one with an `#atomic` body, needs no value from its body. The body of such
a rule runs without one, flat where a value-free rule would, and the end makes the node from the range with its final
kind. The fields of CSV, the strings and numbers of JSON and the names and character data of XML are such rules.

## Applicability

| Execution profile | Status | Reason |
|:--|:--|:--|
| Go Node | Partial | Every rule that makes a value. In an Operators Rule, 187 of the 192 operator lines of the bundled grammars; the other five read an operator whose value is not its text |
| Go recognizer | Partial | The rules whose values the parse itself reads, as a predicate does. The other rules make no value, and a recognizer without such a rule is the same text with and without the setting |
| Typed Go | Partial | The Node table that a parser has beside its typed table, for `Parse` and for the typed values converted from nodes. The typed table does not change: its flat rules hold their finish, and the others use the typed library. A typed-only parser without Node rules is the same text with and without the setting |
| TypeScript | Not applied | The stage of its printer follows |
| Closure engine, VMs | Not applied | They run the end of a rule from their programs |

## Reproduction

```sh
go test -run TestRuleEnds ./internal/backend/codegen/golang/print
```

## Results

Instructions retired per parse, with the collector off: the difference of a run of 40 parses and one of none, divided by 40,
twice, on an Apple M5 Max. The two runs of each arm differ by at most 0.2%. They are counts, not times.

The Operators Rules and the other rules together, with `returned-operators` and `operator-line-state` on in both arms, in
millions. `go/parser` takes 37.1 on the calculator's input.

| Operation | Off | On | Change |
|:--|--:|--:|--:|
| Calculator, `Parse` | 72.9 | 56.8 | -22.0% |
| Minilang, `Parse` | 92.0 | 84.0 | -8.7% |

`Recognize` makes no value on these grammars and does not change. The allocated bytes are equal on the calculator and
6.1% fewer on minilang. The values and the compute units are equal.

A program with the parser, its recognizer, its typed table and the limits, linked without symbols, in bytes, with this
setting alone. The first form of the ends named the entry of the rule in the rule table, so each rule had a function of
its own in each table:

| Grammar | Off | One function per rule and table | Shared |
|:--|--:|--:|--:|
| Python | 8,642,418 | 8,775,426 | 8,427,314 |
| Go | 7,820,722 | 7,820,530 | 7,638,034 |
| TypeScript | 10,971,170 | 10,938,418 | 10,556,674 |
| DuckDB | 15,576,306 | 15,825,474 | 15,559,234 |
| CUE | 6,219,858 | 6,253,282 | 6,186,690 |

In Python, 161 of the 425 ends were copies of another but for the table that they named, with 157 KB of code. The
instructions of `Parse`, `ParseValue` and `Recognize` on the calculator, JSON and Python do not differ between the two
forms beyond the spread of the readings.

The decision counts every benchmark grammar. Instructions retired per parse as above, the median of three readings, with
`-lib import`. "Added" is the change where the other two of `rule-ends`, `returned-operators` and `operator-line-state`
are already on. `Program` is the size of a linked program with the parser, its recognizer, its typed table and the
limits, for the setting alone. The median spread of the three readings is 0.1% and that of nine in ten rows at most 0.4%.

| Grammar | `Parse` | added | `ParseValue` | added | `Recognize` | added | Program |
|:--|--:|--:|--:|--:|--:|--:|--:|
| Calculator | -18.2% | -22.2% | 0.0% | 0.0% | 0.0% | 0.0% | 0.0% |
| Calculator, left recursion | -8.1% | -6.2% | 0.0% | -0.6% | +0.5% | +1.0% | 0.0% |
| Minilang | -8.1% | -8.6% | +0.1% | +0.2% | 0.0% | 0.0% | +0.8% |
| JSON | -17.1% | -17.3% | +0.4% | +0.1% | +0.2% | -0.1% | -0.4% |
| JSON, Japanese text | -7.1% | -7.0% | 0.0% | +0.1% | +0.1% | 0.0% | 0.0% |
| CSV | -16.9% | -17.1% | 0.0% | -0.2% | -0.2% | 0.0% | 0.0% |
| XML | -17.0% | -16.9% | -0.3% | -0.2% | -5.8% | -5.8% | -0.8% |
| YAML | -3.8% | -3.6% | +0.1% | 0.0% | 0.0% | 0.0% | -0.3% |
| CEL | -9.0% | -9.7% | +0.2% | -0.2% | 0.0% | 0.0% | +0.4% |
| CUE | -4.8% | -4.8% | 0.0% | 0.0% | +0.1% | -0.1% | -0.5% |
| Go | -3.2% | -3.2% | 0.0% | 0.0% | -2.7% | -2.8% | -2.3% |
| Python | -2.9% | -2.9% | 0.0% | 0.0% | -2.5% | -2.6% | -2.7% |
| TypeScript | -4.5% | -4.5% | -0.1% | 0.0% | -3.5% | -3.5% | -3.8% |
| DuckDB | -2.5% | -2.5% | 0.0% | 0.0% | 0.0% | 0.0% | -0.1% |

The calculator with left recursion has no Operators Rule and spreads up to 3.9%: its `Recognize` with all three settings
on is 160.5 million instructions against 161.5 with them off in eleven further readings. `ParseValue` of these parsers
runs no end, and `Recognize` runs one only where the parse reads a value.

All three settings together, against none of them, in each profile:

| Grammar | speed `Parse` | `ParseValue` | `Recognize` | memory `Parse` | `ParseValue` | `Recognize` | size `Parse` | `ParseValue` | `Recognize` |
|:--|--:|--:|--:|--:|--:|--:|--:|--:|--:|
| Calculator | -36.3% | -21.1% | -35.5% | -36.3% | -18.8% | -35.5% | -35.4% | -20.6% | -33.9% |
| Calculator, left recursion | -8.1% | -0.7% | +1.2% | -8.3% | -0.9% | +0.8% | -7.6% | +1.3% | -0.3% |
| Minilang | -14.3% | -7.4% | -11.4% | -14.3% | -7.4% | -11.4% | -14.1% | -7.4% | -11.2% |
| JSON | -17.2% | +0.1% | +0.1% | -17.2% | +0.1% | 0.0% | -16.6% | +0.2% | -0.1% |
| JSON, Japanese text | -7.1% | +0.1% | 0.0% | -7.1% | +0.1% | 0.0% | -6.9% | -0.1% | +0.1% |
| CSV | -17.0% | -0.1% | 0.0% | -17.2% | 0.0% | 0.0% | -15.9% | +0.1% | +0.1% |
| XML | -17.1% | -0.3% | -5.8% | -16.7% | 0.0% | -5.8% | -16.2% | 0.0% | -5.4% |
| YAML | -3.7% | 0.0% | +0.1% | -3.7% | +0.1% | +0.1% | -3.9% | -0.1% | -0.1% |
| CEL | -14.1% | -6.5% | -13.0% | -13.9% | -6.5% | -13.0% | -13.2% | -6.1% | -11.9% |
| CUE | -5.7% | -1.4% | -1.7% | -5.9% | -1.3% | -2.0% | -5.8% | -1.4% | -2.0% |
| Go | -3.5% | -0.9% | -3.3% | -3.6% | -1.0% | -3.3% | -3.7% | -0.8% | -3.2% |
| Python | -4.3% | -2.0% | -4.0% | -4.1% | -1.9% | -4.0% | -4.3% | -1.9% | -4.0% |
| TypeScript | -7.3% | -4.0% | -6.4% | -7.4% | -3.9% | -6.4% | -7.2% | -3.5% | -6.4% |
| DuckDB | -5.7% | -3.8% | -6.1% | -5.6% | -3.8% | -6.2% | -5.6% | -3.7% | -6.1% |

In the speed profile `Parse` executes 12.0% fewer instructions, `ParseValue` 3.6% and `Recognize` 6.7%, as geometric
means. The generated source with its limits shrinks by 0.2% to 8.9% but for CSV, which grows by 0.6%. `Memory` counts
the same or less on every grammar, 10.3% less on DuckDB.

With the setting off, a parser still pays the test in `Parser.Finish` that finds no end. Against a library without the
test, `Parse` executes 1.2 (CSV, Minilang) to 5.2 (XML) more instructions for each call of `Finish` on the grammars without
left recursion that make at least 25,000 calls, and 0.11% more over all grammars, 0.06% without the calculator with left
recursion. The grammars differ in both directions, from -0.11% (DuckDB) to +0.43% (XML) and +0.66% (the calculator with
left recursion), which is the size of the spread of the readings, so the counts bound the cost and do not measure it.
Avoiding the test would take a second `Finish` or an indirect call for every rule.

## Correctness and Tradeoffs

The end evaluates the function of the action that the closure of the rule table evaluated, with the same units. It
leaves out the record of a struct that is the result, so `Memory` may count a lower peak of that
record and never a higher one. A parser has a function for each different end, and no closure for the action of a rule
that has one.

## Decision and Limits

On in every profile. The setting removes 2.5% to 18.2% of the instructions of `Parse` on every grammar, no operation of any
grammar executes more beyond the spread, and the programs of the larger grammars are smaller, so the `memory` and `size`
profiles have no reason to leave it off. With it off, a parser has the general end of the library, which the parity tests
and the isolation of a miscompilation use.

The times are of the three settings together. In the accepted run of 2026-12-30 the calculator's `Parse` takes 1.53 times
the time of `go/parser`, and Minilang's `Parse` 0.82 times the time of the same parser without the settings. No time
separates the settings.
