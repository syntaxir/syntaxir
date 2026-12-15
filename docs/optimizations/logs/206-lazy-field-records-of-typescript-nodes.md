# 206. Lazy Field Records of TypeScript Nodes

- **Status**: Adopted
- **Date**: 2026-12-12
- **Mechanisms**: [G450](../mechanisms/G450-lazy-field-records.md), [G310](../mechanisms/G310-shared-empty-field-lists.md)
- **Flags**: `ts-lazy-fields`
- **Decides**: `ts-lazy-fields` adopted

## Problem and Mechanism

A node of a TypeScript parse kept its struct fields and captures as an array of records, one object `{ name, value }`
per field, made when the parse set the field. A parse makes many nodes with fields and reads few of their records:
the library and the typed conversion read a field by its name, and only a consumer of `fields` reads the records.

With `ts-lazy-fields`, a node keeps its fields as a layout, the names in the order they were set, and an array of
their values. Layouts are shared: the layout of a node's fields followed by one more name is looked up from the
layout it extends, in a one-entry cache of its last extension and then a map, so that the nodes of one shape share
one layout, as in the Go runtime (design record 091). The name lists of the layouts that the library keeps hold at
most 65,536 names in all: a grammar's nodes have few and short shapes, but a program that builds nodes can give
them any number of names, and a node of `k` fields extends `k` layouts of up to `k` names. An extension past the
bound is not kept, and only the nodes that have it hold it. The count is of the module and never falls, so one
input whose nodes have very many subsets of the fields of a grammar can use the bound up for every later parse: the
nodes of shapes that are not kept then build layouts of their own, which hold the same values in more memory, and
the Memory limit does not count layouts. A field is read by its index in the layout. The records of `fields` are
made on its first read and kept on the node: every read returns the same array, and a field that the parse sets
after that read updates the record of its name or appends one. A node copied by a Document to move its positions
makes its own records when they are read. The library builds the nodes of operator applications without an action,
and the nodes it converts to a named node type, from a layout and values directly.

With `ts-lazy-fields` off, a node makes the records of its fields as soon as it has fields, and keeps them as they
are set, the reference form; the layout and the values are kept in both forms. The Memory count of the fields follows
the form: the array of values on, and with it the array of records and a record of two properties per field off.

## Applicability

| Execution profile | Applied / Partial / Not applied / Not applicable | Reason |
|:--|:--|:--|
| speed, memory, size | Partial | Nodes with fields of generated TypeScript parsers |

## Reproduction

Each bundle of the TypeScript benchmarks (`sxir gen -lang ts -types -recognize`, the grammars and inputs of
the TypeScript workloads of the benchmarks) parsed its input on this revision and on the previous one; the
results, written with `marshal`, have the same SHA-256, and the `fields` of every node of the results deep-equal the
records of the previous revision, and a second read of `fields` returns the same array. The records were counted by
instrumenting the bundles' library.

`go test ./internal/backend/codegen/typescript/print -run 'TestLazyFields'` pins the forms of the library on and off,
and runs a corpus whose fields share a first name and differ in the second, set a field twice and are read through
a Document whose edits move them. The parsers give the results of the engine and every read of `fields` holds; with
the layout cache returning its last extension for another name, a field set again left unchanged, the records made
on every read, or a moved node keeping the records of the node it copies, they do not.

## Results

| Workload | Field records, previous revision | Field records, on | Arrays of fields or values (both) | Uncertainty |
|:--|--:|--:|--:|:--|
| JSON | 37,318 | 0 | 21,325 | Exact count |
| XML | 34,850 | 0 | 12,490 | Exact count |
| Arith_OperatorsRule | 64,875 | 0 | 22,438 | Exact count |
| Arith_LeftRec | 64,877 | 0 | 22,439 | Exact count |
| Minilang | 21,604 | 0 | 11,103 | Exact count |
| CSV | 5,002 | 0 | 5,002 | Exact count |
| Outline | 10,000 | 0 | 5,000 | Exact count |
| Time of TypeScript Parse | not measured alone | not measured alone | | See Decision and Limits: the five settings together |

The counted records are those of a parse alone; a consumer that reads `fields` makes them once per node it reads. A
node has two more properties (its layout and its records), so the Memory count of a node rises from 120 to 136 bytes.

## Correctness and Tradeoffs

`fields` keeps its type and its contents: the records of the fields in the order they were set. Its records are made
from the node's values, so assigning to the `value` of a returned record no longer changes what `field` returns; the
records are the node's view of its fields, as their `readonly` array type states. `fields` is now an accessor of
the class rather than a property of each node: a copy of a node's own properties (`{ ...node }`, `Object.keys`,
`Object.assign`) no longer has it, and has the internal properties of the layout, the values and the records instead. Nodes of one shape share their
layout, which is immutable, so no node's fields change another's.

## Decision and Limits

Adopted: on in every profile. The timed run of 2026-12-15 (M5 Max, Node 24, 6 to 20 rounds with an A/A control)
compared the parser with this setting and the other four of records 202 to 206 on against the same parser with all
five off. With the five on, the time is 0.886 of that without them for ParseValue of JSON (95% interval 0.854 to
0.959), 0.868 for ParseValue of Arith_LeftRec (0.823 to 0.947), 0.911 for ParseValue of Outline (0.897 to 0.935) and
0.929 for Parse of Minilang (0.896 to 0.987). No other workload gives a claim: its interval holds 1, its control is
noisy, or it had no control. The run measured the five together, so it gives no time for this setting alone.