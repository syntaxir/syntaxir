# 189. Direct List Fields

- **Status**: Adopted
- **Date**: 2026-12-08
- **Mechanisms**: [A350](../mechanisms/A350-direct-list-fields.md)
- **Flags**: `go-list-fields`
- **Decides**: `go-list-fields` adopted

## Problem and Mechanism

A typed Go action that ends in a struct literal with a list field, such as `Object{Members: concat($ms)}` in the JSON
grammar, made a list value of the elements (`hull`: a sequence node from the arena, with its range and the logical
units of its elements) and then converted that list value into the Go slice of the field. When the struct is the
result of its rule, nothing else reads that list value. In a CPU profile of the typed JSON parser on a 256 KiB
document, `ActionHullLogical` took 5.2% of the samples, all of it for such lists (objects 41%, members 41%, arrays
12%, elements 5%); in the XML parser it took 2.3%, all for the element rule.

The Action pass `go-list-fields` (mechanism [A350](../mechanisms/A350-direct-list-fields.md)) gives the elements of
such a list to the struct's constructor in place of the list value and removes the `hull`. In a parse that counts
logical units, it charges the units the hull charged, `units.since` on the mark of the elements, at the point where
the hull charged them. The printer converts a list field whose range the struct does not keep straight from the
elements into its slice, through a constructor that takes those fields as elements. Any other marked field is given
the list value of its elements, made as `hull` makes it but charging nothing.

## Applicability

| Execution profile | Status | Reason |
|:--|:--|:--|
| typed Go | Applied | List fields of the final struct literals of actions |
| closure, VMs, Go Node, Go recognizer, TypeScript | Not applicable | Their actions build values without typed constructors |

## Reproduction

```sh
go test -run 'TestTypedListFields|TestTypedListFieldsShape|TestTypedListFieldsLimitBoundary|TestOptimizationsHaveTests' ./internal/backend/codegen/golang/print
go test -tags sxir_long -run 'TestTypedListFields$' ./internal/backend/codegen/golang/print
```

`TestTypedListFields` compares the typed parsers of the cases `typed list fields`, `typed list fields in another
order` and `typed list fields of an inner struct` with the engine, values and compute units, with the pass on and
off. In the long tier it also builds the parsers without the charges that the pass leaves, which must disagree with
the engine. `TestTypedListFieldsLimitBoundary` finds, for each input, the least compute limit under which
`ParseValue` succeeds with the pass on and off. The limits must be equal. Both parsers succeed at that limit and fail
one unit below it with the same `LimitError`, and they fail alike at limits spread below it.
`TestTypedListFieldsShape` checks that, without logical units, the pass leaves no charge. It also checks that a field
whose range an action reads gets the list value, and that the output with the pass off has no trace of the pass. A
grammar that the pass does not change prints the same, byte for byte, with the pass on and off.

## Results

With the pass off, the generated typed parsers of the benchmark workloads are the same, byte for byte, as those of
the commit before it. With the pass on, the typed parsers of the corpus and of the benchmark workloads return the same
values as before and charge the same compute units.

The figures below are shares of CPU profile samples of the typed `ParseValue` of the benchmark parsers, before and
after the pass. They were taken on `JSONInput(256 KiB)` (3,000 parses) and `XMLInput(256 KiB)` (2,000 parses), on a
machine that ran other jobs at the same time, so they show where the time goes and not how much the parse saves.
Parse time is not measured here.

| Parser | Function (cumulative) | Before | After |
|:--|:--|--:|--:|
| JSON | `ActionHullLogical` | 5.8% | 1.8% |
| JSON | `Kids` | 4.1% | 2.6% |
| JSON | constructor of `Object` (`tmk_Object`, `tmk_Object_e1`) | 1.7% | 1.8% |
| XML | `ActionHull` (of which `ActionHullLogical`) | 4.7% (2.9%) | 0.9% (none) |
| XML | constructor of `Element` (`tmk_Element`, `tmk_Element_e4`) | 8.0% | 6.8% |
| XML | sequence nodes from the arena (`arena.slice`) | 2.0% | 0.6% |

The hulls that remain in the JSON parser are those of the `members` and `elements` rules, which return their lists.
Those lists are not fields of a final struct, so the pass does not apply to them. In the XML parser, the hull that
remains makes the list values of the library's own list nodes (`listNode`). The constructors now include the
conversion of the elements, which the converters from list values did before.

## Correctness and Tradeoffs

The values, their ranges, the compute units and the points where they are charged are those of the parser without
the pass. A constructor that takes elements is printed once for each struct and set of fields that some action needs.
The parser has one more converter for each list type that such a field converts.

## Decision and Limits

Adopted, on by default for typed Go. A list that a rule returns, a field of a struct that is not final, a tuple, and
a list read from a capture keep their list values.
