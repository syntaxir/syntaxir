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
limits, for the setting alone. The median spread of the three readings is 0.1% and that of nine in ten rows at most 0.6%.
They were counted on 2026-12-31 on main at `963d79642a` with the fix of empty operator results and these settings.

| Grammar | `Parse` | added | `ParseValue` | added | `Recognize` | added | Program |
|:--|--:|--:|--:|--:|--:|--:|--:|
| Calculator | -17.9% | -21.6% | -0.1% | +0.1% | 0.0% | 0.0% | 0.0% |
| Calculator, left recursion | -7.6% | -8.1% | 0.0% | +0.1% | -0.7% | +0.5% | 0.0% |
| Minilang | -8.2% | -8.7% | -0.1% | 0.0% | 0.0% | 0.0% | +0.8% |
| JSON | -16.3% | -16.2% | +0.2% | 0.0% | 0.0% | 0.0% | 0.0% |
| JSON, Japanese text | -6.3% | -6.2% | 0.0% | -0.2% | 0.0% | -0.1% | 0.0% |
| CSV | -15.9% | -16.2% | 0.0% | 0.0% | -0.1% | -0.2% | 0.0% |
| XML | -15.7% | -16.1% | -1.3% | -1.4% | -5.6% | -5.7% | -0.8% |
| YAML | -3.9% | -3.9% | 0.0% | 0.0% | 0.0% | -0.1% | -0.3% |
| CEL | -9.0% | -9.4% | 0.0% | 0.0% | +0.1% | 0.0% | +0.4% |
| CUE | -5.1% | -5.0% | -0.1% | +0.1% | -0.1% | -0.2% | -0.5% |
| Go | -3.2% | -3.4% | 0.0% | -0.1% | -2.7% | -2.9% | -2.3% |
| Python | -3.0% | -2.9% | 0.0% | 0.0% | -2.5% | -2.7% | -2.7% |
| TypeScript | -4.6% | -4.6% | 0.0% | 0.0% | -3.4% | -3.5% | -3.8% |
| DuckDB | -2.5% | -2.6% | 0.0% | -0.1% | -0.1% | 0.0% | 0.0% |

The calculator with left recursion spreads up to 3.0%, and `ParseValue` of XML up to 3.2%. `ParseValue` of these parsers
runs no end, and `Recognize` runs one only where the parse reads a value.

All three settings together, against none of them, in each profile:

| Grammar | speed `Parse` | `ParseValue` | `Recognize` | memory `Parse` | `ParseValue` | `Recognize` | size `Parse` | `ParseValue` | `Recognize` |
|:--|--:|--:|--:|--:|--:|--:|--:|--:|--:|
| Calculator | -34.7% | -19.0% | -33.1% | -34.7% | -16.8% | -33.1% | -33.8% | -18.5% | -31.6% |
| Calculator, left recursion | -7.6% | +0.2% | 0.0% | -8.2% | -0.3% | +0.1% | -7.1% | -0.6% | -0.1% |
| Minilang | -13.7% | -6.5% | -10.2% | -13.6% | -6.3% | -10.2% | -13.3% | -6.1% | -9.8% |
| JSON | -16.3% | 0.0% | 0.0% | -16.2% | -0.2% | -0.1% | -15.6% | 0.0% | 0.0% |
| JSON, Japanese text | -6.2% | -0.1% | 0.0% | -6.2% | 0.0% | +0.1% | -6.1% | -0.1% | 0.0% |
| CSV | -15.8% | 0.0% | +0.1% | -16.0% | 0.0% | 0.0% | -14.7% | 0.0% | 0.0% |
| XML | -15.7% | -1.7% | -5.6% | -15.7% | -0.1% | -5.6% | -15.4% | +0.1% | -5.2% |
| YAML | -3.9% | +0.1% | 0.0% | -3.8% | 0.0% | 0.0% | -3.7% | +0.1% | 0.0% |
| CEL | -13.7% | -5.8% | -12.0% | -13.4% | -5.9% | -12.0% | -13.0% | -5.6% | -11.1% |
| CUE | -6.0% | -1.4% | -1.7% | -5.8% | -1.1% | -1.6% | -5.8% | -1.4% | -1.7% |
| Go | -3.7% | -0.9% | -3.3% | -3.8% | -0.8% | -3.3% | -3.7% | -0.7% | -3.3% |
| Python | -4.1% | -1.7% | -3.9% | -4.1% | -1.7% | -3.9% | -4.1% | -1.8% | -3.8% |
| TypeScript | -6.8% | -3.1% | -5.8% | -6.8% | -3.1% | -5.7% | -6.7% | -2.9% | -5.7% |
| DuckDB | -5.1% | -3.4% | -5.1% | -5.1% | -3.3% | -5.0% | -5.0% | -3.3% | -5.1% |

In the speed profile `Parse` executes 11.4% fewer instructions, `ParseValue` 3.2% and `Recognize` 6.2%, as geometric
means. The generated source with its limits shrinks by 0.2% to 8.9% but for CSV, which grows by 0.6%. `Memory` counts
the same or less on every grammar, 10.3% less on DuckDB.

With the setting off, a parser still pays the test in `Parser.Finish` that finds no end. In an earlier count, on main at
`d6410db1ee`, against a library without the
test, `Parse` executes 1.2 (CSV, Minilang) to 5.2 (XML) more instructions for each call of `Finish` on the grammars without
left recursion that make at least 25,000 calls, and 0.11% more over all grammars, 0.06% without the calculator with left
recursion. The grammars differ in both directions, from -0.11% (DuckDB) to +0.43% (XML) and +0.66% (the calculator with
left recursion), which is the size of the spread of the readings, so the counts bound the cost and do not measure it.
Avoiding the test would take a second `Finish` or an indirect call for every rule.

## Correctness and Tradeoffs

The end evaluates the function of the action that the closure of the rule table evaluated, with the same units. It
leaves out the record of a struct that is the result, so `Memory` may count a lower peak of that
record and never a higher one. The function of an operator line also builds no value for an operator that its action does
not read. The library builds one unless it is the text of the operator, and attaches the captures of the operator to it, so
`Memory` counts fewer nodes, fields and side records there, and never more. A parser has a function for each different end, and no closure for the action of a rule
that has one.

## Decision and Limits

On in every profile. The setting removes 2.5% to 17.9% of the instructions of `Parse` on every grammar, no operation of any
grammar executes more beyond the spread, and the programs of the larger grammars are smaller, so the `memory` and `size`
profiles have no reason to leave it off. With it off, a parser has the general end of the library, which the parity tests
and the isolation of a miscompilation use.

The times are of the three settings together. In the accepted run of 2026-12-30 the calculator's `Parse` takes 1.53 times
the time of `go/parser`, and Minilang's `Parse` 0.82 times the time of the same parser without the settings. No time
separates the settings.
