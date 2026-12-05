# 171. Chunked Document Lists and Run Records

- **Status**: Implemented
- **Date**: 2026-12-04
- **Mechanisms**: [R190](../mechanisms/R190-chunked-document-lists-and-run-records.md)

## Problem and Mechanism

A Document that reparses after an edit reuses the values of the repetition iterations that the
edit did not touch, but in work that grows with the repetition: it walks the old run to the place where
the new parse meets it again, and builds a flat array of all the values of the repetition. On a
repetition of 100,000 iterations, an edit of one character allocates 847 KB in the closure engine,
whatever the edit.

The old run is kept in a persistent tree of parts with summaries (`Parts`), which resyncs by search and
is replayed by spans, and the values are kept in a persistent chunked list that the resume joins
span by span ([design record 081](../../design/records/081-incremental-list-actions.md);
[R190](../mechanisms/R190-chunked-document-lists-and-run-records.md)). The closure engine takes both; the
VMs and the generated Go parsers take the tree and the span replay, and still hand out each value.

## Reproduction

```sh
go test -run 'TestParts|TestChunked' ./pkg/runtime/value/impl
go test -run 'TestRunQueue|TestChargeNodes|TestRunStateStaysSmall|TestRunReplay' ./internal/runtime/state
go test -run 'TestResumedListMatchesFreshParse|TestSpanReplay' ./internal/runtime/document
go test -tags sxir_reference_flat_document_runs ./pkg/runtime/value/... ./internal/runtime/... ./pkg/runtime/libgo
go test -run xxx -bench 'BenchmarkDocumentReparse/.*/.*/redundant=false' -benchtime=30x ./internal/runtime/document
hack/test-reference-tags.sh sxir_reference_flat_document_runs
```

## Axes Measured

All numbers are deterministic counts of allocations (`B/op`, `allocs/op`), taken at the base `2e8c5dc00`, with the
tag, and at the tip. No time is claimed: a measurement window times the change.

**An edit.** `BenchmarkDocumentReparse`, a one-character edit of a repetition of 100,000 iterations,
`redundant=false`, 30 iterations per row; `resumed/op` is 99,999 in every row.

| Backend, unit | Base: B/op, allocs/op | Flat tag: B/op, allocs/op | Tip: B/op, allocs/op |
|:--|:--|:--|:--|
| closure, code points | 847,645, 22 | 19,653,422, 100,029 | 96,420, 286 |
| closure, bytes | 847,629, 20 | 19,653,406, 100,027 | 96,404, 284 |
| recursive VM, code points | 1,646,205, 99,784 | 20,451,982, 199,791 | 1,692,621, 99,976 |
| recursive VM, bytes | 1,646,189, 99,782 | 20,451,966, 199,789 | 1,692,604, 99,974 |
| iterative VM, code points | 1,647,294, 99,792 | 20,453,070, 199,799 | 1,693,708, 99,984 |
| iterative VM, bytes | 1,647,277, 99,790 | 20,453,054, 199,797 | 1,693,692, 99,982 |

The closure engine allocates a few hundred objects for the edit, where it allocated one array of the repetition. The
VMs allocate about 190 objects and 46 KB more than at the base, which is +0.2% of their allocations and +2.8% of
their bytes: the tree operations of the replay and of the record of the new run, which joins the spans that the edit
left with the new elements, while the VMs still allocate the list of every iteration. The VMs use that tree
work (the record is the old run of the next parse), so none of it is skipped; the cost belongs to the tree and falls
against the allocation of every iteration, which the span-whole values of the later stage remove. The flat tag is the flat form of the new design, not the old code: it is linear
in work and allocations, so the transcript compares the tree and the chunked list with the simplest equivalent.

**A first parse, which builds a record for every run.** The first parse of a Document of 100,000 lines
(`reparseGrammar`, one repetition), and of the benchmark Documents of 100,000 lines of CSV and Minilang, in which
nearly every run is short. A plain `Parse` records no run: its allocations equal those of the base (1,376 on the closure
engine, 1,300,534 on the recursive VM, 1,300,539 on the iterative VM; the bytes differ by under 0.5 MB between two
runs of either build).

| Backend | Base: B/op, allocs/op | Tip: B/op, allocs/op | Change |
|:--|:--|:--|:--|
| closure | 111,237,392, 1,855 | 109,349,752, 14,765 | -1.7% B, +696.0% allocs |
| recursive VM | 131,257,798, 1,301,014 | 133,528,572, 1,307,476 | +1.7% B, +0.5% allocs |
| iterative VM | 131,259,222, 1,301,022 | 133,529,996, 1,307,484 | +1.7% B, +0.5% allocs |

| Grammar | Backend | Base: B/op, allocs/op | Tip: B/op, allocs/op | Change |
|:--|:--|:--|:--|:--|
| CSV | closure | 522,518,976, 1,142,431 | 520,631,376, 1,155,343 | -0.4% B, +1.1% allocs |
| CSV | recursive VM | 862,524,909, 8,174,145 | 864,795,682, 8,180,607 | +0.3% B, +0.1% allocs |
| CSV | iterative VM | 862,527,288, 8,174,158 | 864,798,088, 8,180,620 | +0.3% B, +0.1% allocs |
| CSV | generated Go Node | 355,852,490, 11,068 | 358,124,037, 17,530 | +0.6% B, +58.4% allocs |
| Minilang | closure | 1,206,769,282, 4,507,413 | 1,206,798,960, 4,508,417 | +0.0% B, +0.0% allocs |
| Minilang | recursive VM | 1,819,086,744, 20,166,429 | 1,819,251,773, 20,166,933 | +0.0% B, +0.0% allocs |
| Minilang | iterative VM | 1,819,111,672, 20,166,513 | 1,819,276,722, 20,167,017 | +0.0% B, +0.0% allocs |
| Minilang | generated Go Node | 760,885,893, 38,516 | 761,052,469, 39,020 | +0.0% B, +1.3% allocs |
| Minilang | generated typed Go | 676,005,101, 23,546 | 676,113,581, 24,050 | +0.0% B, +2.1% allocs |

Two measures keep a first parse from paying for the tree: the state of a run that has taken no old run over is as
small as it was (`RunState` stays within 288 bytes, and a test holds it; the VMs allocate one for each run, about 890,000 on
CSV by the allocation profile, and a version that kept the state of the old run in every `RunState` doubled them, +204 MB on CSV), and a run
of fewer elements than a Document records keeps a flat list, as before (a chunked list for every run added 400,000
allocations to the closure engine on CSV). What remains is the record of the runs of at least 16 elements. The generated Go
parsers, which record those runs in a tree, add 6,000 to 500 allocations and +0.02% to +0.6% of bytes.
The per-edit counts follow below.

An edit and its reparse, measured at 1,000, 2,000 and 4,000 lines of CSV (`TestDocumentEditAllocationsAreLogarithmic`,
objects of an insertion and the removal of one digit near the start, so that every later element moves; exact counts,
`internal/bench/allocs`):

| Row | Base | A version that copies each moved element into the record | Moved spans shared |
|:--|:--|:--|:--|
| closure, same length | 78, 78, 78 | 338, 408, 408 | 276, 346, 346 |
| closure, length-changing | 76, 76, 76 | 586, 868, 1,390 | 306, 407, 469 |
| generated Go, same length | 70, 70, 70 | 258, 294, 294 | 196, 232, 232 |
| generated Go, length-changing | 130, 130, 134 | 372, 514, 780 | 260, 358, 482 |

The version in the middle column copied every moved old element into the record of the new run and rebuilt the
record and the list of the elements after the edit; its length-changing edits grew with the text after the edit. In the
last column a span that the edit moves shares the old tree and the old list: the tree is shifted at its root, a value that
moving changes (a node of an empty range, a typed value) is kept in a short list beside the take, and the list
splices the old chunks. The growth of the last column is that of the trees, a level for each doubling. The bound of the
test is 128 more objects for each doubling and the same growth from 2x to 4x as from 1x to 2x (a linear cost doubles
it); the VMs, whose objects grow with the document on the base too, and the typed length-changing edits, whose
values are copied by design (record 082, Decision 3), are not held to it. The test also fails on the middle column and
passes only for the last: its negative control is a run of the same test on that version, and a parse of the whole
text, which it flags on every row.

| Axis | Workloads | Result |
|:--|:--|:--|
| Results, units | Corpus and Document sessions `document runs`, `document runs same length`, `document runs moved`, `document runs deleted` | Identical with the tag and without |
| Observation steps | The replay tests, on both builds | Differ as the form says: a span or a block of 256 is one step, and the tag takes a step for each element |
| Memory counted by the parse | Randomized sequences of nodes against the flat count | Equal |
| Time | — | Not measured; a window times the change |

## Decision

Implemented, on in the default build. It is not marked Adopted: the VMs and the generated parsers pay a small
cost in allocations for a tree that they do not yet take whole lists from, and the decision to adopt it waits for the numbers
above.
