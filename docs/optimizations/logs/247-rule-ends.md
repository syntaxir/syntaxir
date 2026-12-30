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
it where a rule has one, and the printed call of a plain rule calls it directly.

A rule whose value is the text of its match, one with an `#atomic` body, needs no value from its body. The body of such
a rule runs without one, flat where a value-free rule would, and the end makes the node from the range with its final
kind. The fields of CSV, the strings and numbers of JSON and the names and character data of XML are such rules.

## Applicability

| Execution profile | Status | Reason |
|:--|:--|:--|
| Go Node | Applied | Every rule that makes a value, except Operators Rules |
| Go recognizer | Not applied | Its rules make no value |
| Typed Go | Not applied | Its flat rules hold their finish, and the others use the typed library |
| TypeScript | Not applied | The stage of its printer follows |
| Closure engine, VMs | Not applied | They run the end of a rule from their programs |

## Reproduction

```sh
go test -run TestRuleEnds ./internal/backend/codegen/golang/print
```

## Results

Not measured yet.

## Correctness and Tradeoffs

The end evaluates the function of the action that the closure of the rule table evaluated, with the same units. It
leaves out the record of a struct that is the result, so `Memory` may count less capacity of that record and never more.
A parser has one more function for each rule that makes a value, and no closure for its action.

## Decision and Limits

The setting stays off until counts and timed runs decide its value in each profile.
