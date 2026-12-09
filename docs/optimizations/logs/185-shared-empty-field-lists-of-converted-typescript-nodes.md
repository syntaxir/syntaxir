# 185. Shared Empty Field Lists of Converted TypeScript Nodes

- **Status**: Implemented
- **Date**: 2026-12-08
- **Mechanisms**: [G310](../mechanisms/G310-shared-empty-field-lists.md)
- **Flags**: `ts-shared-empty-fields`
- **Decides**: `ts-shared-empty-fields` adopted

## Problem and Mechanism

A rule that returns a named node type converts the node it matched into a node of that type, a copy with the
same range and content. The profile of the generated TypeScript parsers (untimed `node --cpu-prof`, shared
class, the benchmark inputs) put the library's `retypeNode` at 16.8% of the self time of the CSV parse and
8.3% of the JSON parse, the largest cost after the collector. Each copy also copied the field list of its source,
and for a node without fields that is a new empty array. The library now gives the copy the shared empty list
`noFields` when the source has it. `setField` replaces that list rather than changing it, so no node can see a field
of another. The memory the parse counts is the same, as `allocRetyped` counts the copy by lengths.

With `ts-shared-empty-fields` off, the library is assembled with the copy of the field list, the reference form.
The setting changes one expression of `retypeNode` in the library and nothing else: a parser that embeds its
library differs in that expression, and a parser that imports its library is the same text either way.

## Applicability

| Execution profile | Applied / Partial / Not applied / Not applicable | Reason |
|:--|:--|:--|
| speed, memory, size | Applied | Fewer allocations and no code of its own |

## Reproduction

An instrumented copy of the library, run on the CSV benchmark input (5000 rows), counted 30,006 calls of
`retypeNode`, all of them converting a node without fields (the shared `noFields`) that was neither fresh nor
typed; each therefore allocated one empty array that the setting no longer allocates. No timing window has run
and no allocation byte figure is stated: the heap statistics of Node.js vary by 20% between runs.

## Results

| Workload | Baseline | Candidate | Change | Uncertainty |
|:--|--:|--:|--:|:--|
| Empty arrays allocated by conversions, CSV input | 30,006 | 0 | -30,006 | Exact count |
| Time of TypeScript Parse | not measured | not measured | | The next window times the setting |

## Correctness and Tradeoffs

Two nodes share the empty list until one sets a field, and `setField` then gives that node a list of its own.
A test pins the text of the library on and off and that the setting changes nothing else, and the parity test runs the
corpus with the setting off.

## Decision and Limits

Adopted by default. The converted node itself, a 12-slot object, is still allocated; shrinking it is a larger design.
