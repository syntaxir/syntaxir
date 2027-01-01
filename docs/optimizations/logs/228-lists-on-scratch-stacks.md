# 228. Lists on Scratch Stacks

- **Status**: Adopted with [record 256](256-typed-value-registers-by-default.md)
- **Date**: 2026-12-18
- **Mechanisms**: [A360](../mechanisms/A360-typed-value-registers.md)
- **Flags**: `typed-lowering`
- **Decides**: `typed-lowering` adopted

## Problem and Mechanism

[Record 227](227-typed-value-registers.md) left the lists of the typed table in their dynamic form. A repetition pushes
each element as `any` on the kid stack, copies them into a dynamic list, the action gathers that list again with the
elements beside it, and the constructor converts the result into the slice of the field.

With `typed-lowering`, a rule whose action makes a struct now pushes the elements of its lists on a stack of their Go
type and copies each list once, at its exact size, into the storage of the result. A single element waits in a register
and goes on the stack just before the action, unless elements that a repetition or a captured list pushes must lie above
it. A rule whose list only such rules read returns the range of its elements on the stack. This is the second stage of
[design record 102](../../design/records/102-typed-lowering.md); string nodes keep their dynamic form until they are
pushed or stored.

## Applicability

| Execution profile | Status | Reason |
|:--|:--|:--|
| Generated Go typed parses, observed or not | Partial | Lists of the structs that flat rules make, gathered from repetitions, captures, captured lists, `concat`, `list`, and `map` with a projection |
| Generated Go typed Documents, and parses that insert missing tokens | Not applied | As for structs |
| Closure engine, VMs, Go Node, Go recognizer, TypeScript | Not applicable | Their actions build values without typed constructors |

A memoized list rule, a repetition that a later evaluation may resume, `filter`, folds, a `map` that computes, a list
whose range an action reads, and parts that do not follow each other on the stack keep the dynamic form. So do all
lists of a struct when one of its fields is not such a list, for example the empty `list()`. A list field that the
struct leaves out does not matter.

## Reproduction

```sh
go run ./bench/value-instructions -compare typed-lowering
go test -run 'TestTypedLowering|TestTypedStacks' ./internal/backend/codegen/golang/print
go test -run 'TestCheckStacks' ./internal/ir/code/tval
go test -run 'Stack' ./internal/ir/code/exec/conform
go test -run 'TestLibExecConformance' ./pkg/runtime/libgo
```

The counts are those of [record 227](227-typed-value-registers.md), with the same command on the same machine: Go
1.27.4, Apple M5 Max. The setting off is the form before both stages.

The tests of record 227 cover the lists as well: the grammars written for the mechanism have lists of structs, lists
that rules return, several on one stack, and alternatives that fail after elements were pushed. `TestTypedLoweringShape`
checks that these rules return ranges. In the long tier, a list that counts its elements otherwise, a range that starts
at the bottom of the stack, a failed alternative that leaves its elements, and a list without its last element must be
caught. `TestTypedLoweringStorage` compares the parsers with the setting on and off for each form of the storage, with
the embedded library, and for streams. `TestCheckStacks` gives the verifier functions that break each rule of the
stacks, and the conformance cases of the scratch stacks run the library in lock-step with a model. Further tests parse
with one parser again after a limit stopped it, and check that the pool keeps no pointer to a finished parse.

## Results

`ParseValue` with limit controls, in instructions per input byte, and the instructions per value built,
(`ParseValue` − `Recognize`) / values. The two counts of a row differ by at most 0.25%.

| Workload | Unit | Per byte, off | On | Change | Per value, off | On | Ratio |
|:--|:--|--:|--:|--:|--:|--:|--:|
| JSON | code points | 291.9 | 247.0 | −15.4% | 652.5 | 428.0 | 0.656 |
| JSON | bytes | 263.5 | 221.8 | −15.8% | 511.4 | 302.9 | 0.592 |
| CSV | code points | 219.1 | 185.9 | −15.1% | 922.9 | 722.5 | 0.783 |
| CSV | bytes | 176.0 | 146.9 | −16.5% | 663.0 | 487.3 | 0.735 |
| XML | code points | 318.9 | 255.8 | −19.8% | 706.4 | 326.7 | 0.462 |
| XML | bytes | 287.5 | 229.0 | −20.4% | 637.4 | 285.2 | 0.447 |
| Calculator, Operators Rule | code points | 688.4 | 688.1 | −0.05% | 601.8 | 601.1 | 0.999 |
| Calculator, Operators Rule | bytes | 682.7 | 683.1 | +0.05% | 590.2 | 590.8 | 1.001 |
| Calculator, left recursion | code points | 1415.4 | 1415.6 | +0.01% | 551.1 | 551.4 | 1.001 |
| Calculator, left recursion | bytes | 1409.8 | 1409.9 | +0.01% | 548.8 | 549.1 | 1.001 |
| Minilang | code points | 1239.0 | 1231.7 | −0.59% | 1656.6 | 1628.0 | 0.983 |
| Minilang | bytes | 1217.3 | 1211.0 | −0.52% | 1575.9 | 1551.3 | 0.984 |

A change within 0.25% is none. The first count of CSV in bytes differed by 0.53% between its two runs; the row is from a
second run. Time is not measured.

The deciding ratio of the design record compares the cost of the values alone, (`ParseValue` with the setting on −
skeleton) / values, with the cost beyond `Recognize` with it off. It is 0.86 (code points) and 0.85 (bytes) for JSON,
and 0.75 and 0.68 for CSV.

The skeleton has the control path of the generated parser and builds no value. It takes 135.3 (code points) and 135.0
(bytes) instructions per input byte for JSON, and 72.0 in both units for CSV. It was made from the parser that record
227 generates with the setting on: a script removed the calls that make or copy a value (the actions, the constructors
of structs and string nodes, the pushes and the list conversions). The skeleton was then counted by
`go run ./bench/value-instructions -opt typed-lowering=1` in place of the generated parser, with the inputs of the
table. The script and the edited parsers are not in the repository, so the command under Reproduction does not give
these three counts.

Memory of one parse in code points, off and on:

| Input | Least `Memory` limit | Bytes allocated | Allocations | Retained heap |
|:--|--:|--:|--:|--:|
| CSV, 5,000 records | 3,887,784 → 2,480,728 | 1,376,712 → 1,294,856 | 151 → 150 | 1,293,880 → 1,293,880 |
| JSON, 256 KiB | 4,845,790 → 3,113,982 | 1,894,168 → 1,808,184 | 215 → 212 | 1,807,176 → 1,807,176 |
| XML, 256 KiB | 9,733,405 → 6,523,549 | 2,157,896 → 2,100,936 | 192 → 190 | 2,098,552 → 2,098,552 |

Inputs of 4 KiB, and 50 records of CSV, allocate up to 1% more bytes in as many allocations, with a lower `Memory`.

The steps, as `sxir gen -stats` counts them:

| Workload | Rules that gather | Rules that return ranges |
|:--|--:|--:|
| JSON | 2 | 2 |
| CSV | 2 | 0 |
| XML | 7 | 2 |

## Correctness and Tradeoffs

The elements go on the stack in the form that the slice holds, in the order of the list, and the slice copies them, so
the field is the one that the conversion gave ([Typed Direct Route](../../../spec/proofs/typed-direct.md)). Each event
of the compute units that depends on a length keeps its own call, so the totals and the points where a limit stops a
parse stay. With the setting off, the generated parser is the same as before, byte for byte. The library gains the
stacks, so an embedded copy of it differs.

The elements of a `-stream` parser are converted from nodes with the setting on as well: `ParseStreamValue` and
`IterateValue` do not run the typed table. `ParseValue` of such a parser does, and gathers its lists.

The list is stored as the parser stores its other values, with every storage setting (`typed-chunk-growth`,
`typed-list-slabs`, `typed-object-slabs`, `typed-output-bootstrap`) and in the memory profile. Where the parser prints
its own storage, `Memory` counts the stacks but not the typed values, which it does not count with the setting off
either.

The stacks are storage that a parser keeps between parses, up to the bound that its other stacks have.

## Decision and Limits

This stage stayed off in every profile. With the stage for string nodes, the setting is on in every profile ([record
256](256-typed-value-registers-by-default.md)). The large grammars of the corpus keep many lists in the dynamic form,
for the reasons under Applicability.
