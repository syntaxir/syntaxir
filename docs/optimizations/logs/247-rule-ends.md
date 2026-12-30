# 247. Rule Ends

- **Status**: Implemented, off by default
- **Date**: 2026-12-28
- **Mechanisms**: [G670](../mechanisms/G670-rule-ends.md)
- **Flags**: `rule-ends`
- **Decides**: `rule-ends` opt-in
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

## Correctness and Tradeoffs

The end evaluates the function of the action that the closure of the rule table evaluated, with the same units. It
leaves out the record of a struct that is the result, so `Memory` may count a lower peak of that
record and never a higher one. A parser has a function for each different end, and no closure for the action of a rule
that has one.

## Decision and Limits

The setting stays off until counts and timed runs decide its value in each profile.
