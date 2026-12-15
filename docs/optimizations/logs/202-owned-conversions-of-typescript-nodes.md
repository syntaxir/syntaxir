# 202. Owned Conversions of TypeScript Nodes

- **Status**: Adopted
- **Date**: 2026-12-12
- **Mechanisms**: [G410](../mechanisms/G410-owned-node-conversions.md)
- **Flags**: `ts-owned-conversion`
- **Decides**: `ts-owned-conversion` adopted

## Problem and Mechanism

A rule whose type is a named node type (`type T = node[string]`) converts the node of its value to that type. The
generated TypeScript parsers made every conversion a copy: a node of 11 fields, and copies of its element list when
the node was fresh and of its field list when it had fields. The allocation profile of the generated parsers
(sampled with the inspector's heap profiler including collected objects, untimed, the inputs of the TypeScript
benchmarks) put the copy at 26% of the bytes that the CSV parse allocates and 13% of those of the JSON and XML
parses, and the collector at 10 to 22% of their self time.

The Go parsers convert a node that nothing else holds in place, in their library: the node that a
rule's value makes, without an action, is fresh until the rule ends, and no other value refers to it. The
TypeScript library now does the same. `finish` makes the value of a rule without an action or a splice
(`scopeResult`), and when that is a fresh string, tuple or list node and the rule has a named node type,
The conversion in place gives the node the type: the type name, the shape of the node it was (`base`) and the end of
its freshness. It has no rule name, as a copy has none, since a node takes the name of its rule only when its freshness
ends. Any other value is settled and copied as before.

A node of a named node type was an instance of the subclass `TypedNode`, which an object cannot become in place. The
library now records the shape in the field `base` of every `Node` (-1 for a node of no named node type), and the
checks of the type read it. `lib.ts` no longer exports `TypedNode`; the module of a parser, which exports `Node`, is
unchanged. The model of the memory limit counts the field in every node (`nodeBytes`, 12 fields) and no longer
counts it in the copy alone. Compute units do not change: a conversion is no event of a parse.

With `ts-owned-conversion` off, the library is assembled without the line of `finish` that converts in place, the
reference form, and every conversion copies.

## Applicability

| Execution profile | Applied / Partial / Not applied / Not applicable | Reason |
|:--|:--|:--|
| speed, memory, size | Applied | Fewer allocations, and a line and a short function of the library |

## Reproduction

An instrumented copy of the library, generated with `sxir gen -lang ts -types -recognize` with the setting on and off,
counted the conversions that copy and those in place in one `parse` of each input of the TypeScript benchmarks
(`internal/bench/inputs`, at the sizes of the TypeScript workloads of the benchmarks). The result of each parse,
written with `marshal`, has the same SHA-256 on and off and on the previous revision.

`go test ./internal/backend/codegen/typescript/print -run 'TestOwnedConversion'` pins the text of the library on
and off, and runs a corpus of conversions of every shape, of fresh nodes and of nodes that a memoized call shares, in
every mode and with source information, with the library changed in one way each: a conversion in place that does
not run, that converts a node another rule made, that records no shape or that keeps the rule's name each fail.

## Results

| Workload | Copies, off | Copies, on | Conversions in place, on | Uncertainty |
|:--|--:|--:|--:|:--|
| JSON | 31,098 | 0 | 31,098 | Exact count |
| CSV | 30,006 | 0 | 30,006 | Exact count |
| XML | 40,063 | 0 | 40,063 | Exact count |
| Arith_OperatorsRule | 20,000 | 0 | 20,000 | Exact count |
| Arith_LeftRec | 20,001 | 0 | 20,001 | Exact count |
| Minilang | 10,803 | 0 | 10,803 | Exact count |
| Outline | 0 | 0 | 0 | Exact count |
| Time of TypeScript Parse | not measured alone | not measured alone | | See Decision and Limits: the five settings together |

Every conversion of these workloads converts a fresh node. The embedded `lib.ts` of the JSON parser grows by 593
bytes with the setting on (the line and the function of the conversion in place); with it off, the library has
neither.

## Correctness and Tradeoffs

A node converted in place is the node the rule made, with the content and range it has when the rule ends, which is
what the copy holds; the rule that made it no longer changes it. A node that another value may refer to (one that a
rule returned, possibly from the memo, or that an action made) is not fresh and is copied. Every node carries the
field `base`, one field more than before for a node of no named node type.

## Decision and Limits

Adopted: on in every profile. The timed run of 2026-12-15 (M5 Max, Node 24, 6 to 20 rounds with an A/A control)
compared the parser with this setting and the other four of records 202 to 206 on against the same parser with all
five off. With the five on, the time is 0.886 of that without them for ParseValue of JSON (95% interval 0.854 to
0.959), 0.868 for ParseValue of Arith_LeftRec (0.823 to 0.947), 0.911 for ParseValue of Outline (0.897 to 0.935) and
0.929 for Parse of Minilang (0.896 to 0.987). No other workload gives a claim: its interval holds 1, its control is
noisy, or it had no control. The run measured the five together, so it gives no time for this setting alone.