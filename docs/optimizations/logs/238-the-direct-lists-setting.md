# 238. The direct-lists Setting

- **Status**: Experiment
- **Date**: 2026-12-29
- **Mechanisms**: [A370](../mechanisms/A370-direct-list-building.md)
- **Flags**: `direct-lists`
- **Decides**: `direct-lists` experiment

## Problem and Mechanism

A list of the form `first (sep item)*` is built by `concat(list($first), map($rest, (e) => e.$r))`. The repetition makes a
list that only this action reads: a node and a copy of the elements that are dropped with the rule. With `direct-lists`,
the elements stay on the working stack until the action has read them. The same holds where the list of the
`map` is no part of a `concat`, as in `Element{Attrs: map($as, (x) => x.$a)}`. Where the
argument of `concat($ms)` is a list that another rule's action made of nodes, the value is that list, not a copy.
Where the two can differ in their range, as for the content of an XML element, `concat($cs)` with the value of a repetition,
the list is a node of its own that holds the elements of its argument without a copy. These are the
two parts of Direct List Building in [design record 101](../../design/records/101-per-rule-printed-node-constructors.md).

## Applicability

| Execution profile | Status | Reason |
|:--|:--|:--|
| Closure engine, both VMs and Go Node, parses outside Documents | Partial | Captures of a repetition that the final action reads once, as the list of a `map` |
| Both VMs, Go Node and TypeScript, parses outside Documents | Partial | Calls of `concat` of one argument, but for those that `concat-fusion` fuses |
| Closure engine, calls of `concat` | Not applied | Its actions serve Documents too |
| Documents | Not applied | A Document keeps the lists of repetitions for its reuse, and its lists can be chunked or shifted |
| Closure engine and Go Node, parses that observe rule calls | Not applied | They run rules of their own, which keep every list |
| Typed Go | Not applied | Its lists of structs have a mechanism of their own ([record 228](228-lists-on-scratch-stacks.md)) |
| Go recognizer | Not applicable | It builds no value |
| TypeScript, held lists | Not applied | Its library does not hold lists |

## Reproduction

```sh
go test -run 'TestDirectLists' ./internal/testing/opttest
go test -run 'TestDirectLists' ./internal/backend/codegen/golang/print
go test -run 'TestDirectLists' ./internal/backend/codegen/typescript/print
go test -tags sxir_long -run 'TestDirectListsMutantsFail' ./internal/testing/opttest
go test -run 'TestHeld' ./internal/runtime/state ./internal/ir/core ./internal/frontend/elaborate
```

`TestDirectListsKeepTheEngines` compares results, errors, compute units and Document statistics with the setting on and
off, on grammars that hold lists and on the corpus of the optimization settings, and `TestDirectListsComputeLimit` does so
at the least compute limit that a parse needs and one unit below it. `TestDirectListsOfStream` compares streams, and
`TestDirectListsReuseTheScratch` parses that follow one that a limit ended. The test build `sxir_frame_poison` fills the
elements of a dropped list with a node that no parse builds.

`TestDirectListsMutantsFail` drops the conditions of the analysis one at a time.

## Results

Not measured.

## Correctness and Tradeoffs

The elements are the same nodes in the same order, and the action counts the same units for them. The parser gains a node
for each list held at once. The working stack holds the elements until the rule ends, which can make its array larger.

## Decision and Limits

An experiment, off in every profile until a measurement decides it.
