# 171. Chunked Document Lists and Run Records

- **Status**: Implemented; timing waits for a measurement window
- **Date**: 2026-12-13
- **Mechanisms**: [R190](../mechanisms/R190-chunked-document-lists-and-run-records.md)
- **Reference control**: `sxir_reference_flat_document_runs`

## Problem and Mechanism

A reparse of a Document resumes the runs of long repetitions: it reuses the
elements before an edit and, once the run is back in step, the elements after
it. Each reused element was still one iteration of the repetition: one step of
the budget controls, one copy of its record entry into the new record, and one
slot of a flat list of values that the parse built anew. A one-digit edit of a
100,000-line CSV Document therefore copied the 100,000 entries and list slots
of the top-level run, whatever the edit.

Stage 3 of [design record
081](../../design/records/081-incremental-list-actions.md#implementation-sequence)
makes the run work logarithmic in the run. The record of a run is a persistent
tree of parts whose summaries (examined input, least read start, farthest
failure and kept expectations) let the reparse find the reused prefix, the
resync point and the end of the tail by descent. A reused span is one Flow
operation (`flow.resumeTake`, Flow opcode `RESUMETAKE`): it replays the span's
summary, observes the budget controls once, and advances the repetition's count
by the span's length. The new record joins the old parts before the edit, the
evaluated elements, and the old parts after the edit under one shift. A Node
repetition that builds a list builds it from the run (`flow.resumeList`, Flow
opcode `RESUMELIST`) as a chunked list that shares the same spans, the part
after the edit under one distance. The memory count of such a list is that of
the flat list of its length.

Units, results and statistics are unchanged: a reused element counted no unit
before, and a reused span counts none now.

## Applicability

| Execution profile | Status | Reason |
|:--|:--|:--|
| Closure engine, recursive VM, iterative VM | Applied | Shared run state of the engine |
| Generated Go Node | Applied | The library's run state is the engine's |
| Generated TypeScript | Partial | One observation per span; records and lists stay arrays, scanned and moved element by element |
| Generated typed Go | Not applied | Typed runs hand out each reused value (`flow.resumeNext`) |
| Go recognizer | Not applicable | No Documents |

## Reproduction

Baseline 979bbc9cd, candidate the commit of this log; Go 1.27.1, GOMAXPROCS=4,
`GOGC=off` for the allocation counts. The workload is record 157's: 200 seeded
edits of one digit of the 100,000-line Minilang Document and of the
100,000-row CSV Document, same-length and length-changing, each edit followed
by a `Parse`, then the same edits twice more for the allocation counts
(600 parses).

```sh
go test -run 'TestBudgetDocument|TestRunResync|TestDocumentShift' ./internal/runtime/state
go test -run 'TestDocument(ResumesRuns|ResumedRunObservesCancellation|RunResyncsOnlyAtElementStarts|RecordsRunsInTextOrder|ShiftIsOneStep)' ./pkg/runtime/libgo
go test -run 'TestFlowBodyDocumentRuns|TestCompiledDocumentRunsRefuseEarlierISA' ./internal/runtime/engine
hack/test-reference-tags.sh sxir_reference_flat_document_runs
```

## Results

Deterministic counts per reparse are identical in the baseline and the
candidate on the closure engine, the recursive VM and generated Go Node:

| Workload | Units (mean) | Evaluated (mean) | Reused (mean) | Memo hits (mean) | Resumed |
|:--|--:|--:|--:|--:|--:|
| Minilang, same length | 15,769 | 197 | 7,731 | 39 | 7,692 |
| Minilang, length-changing | 15,622 | 104 | 7,737 | 45 | 7,692 |
| CSV, same length | 50 | 5 | 100,003 | 4 | 99,999 |
| CSV, length-changing | 44 | 4 | 100,004 | 5 | 99,999 |

The budget controls are observed once for each reused span instead of once for
each reused element (the state and library run tests pin both counts; the
reference build keeps the element-wise count).

Allocations per reparse, bytes and objects:

| Workload | Profile | Baseline | Candidate |
|:--|:--|--:|--:|
| CSV, same length | closure | 1,064,854 B, 67 | 325,058 B, 315 |
| CSV, same length | recursive VM | 1,066,841 B, 74 | 327,266 B, 322 |
| CSV, same length | Go Node | 866,228 B, 36 | 126,881 B, 283 |
| CSV, length-changing | closure | 1,826,053 B, 151 | 203,968 B, 258 |
| CSV, length-changing | recursive VM | 1,827,473 B, 156 | 205,546 B, 263 |
| CSV, length-changing | Go Node | 1,798,458 B, 128 | 176,817 B, 233 |
| Minilang, same length | closure | 433,375 B, 163 | 476,473 B, 350 |
| Minilang, same length | recursive VM | 453,777 B, 234 | 499,111 B, 421 |
| Minilang, same length | Go Node | 215,489 B, 68 | 261,823 B, 254 |
| Minilang, length-changing | closure | 354,101 B, 117 | 390,951 B, 274 |
| Minilang, length-changing | recursive VM | 364,660 B, 154 | 402,659 B, 311 |
| Minilang, length-changing | Go Node | 310,088 B, 61 | 348,664 B, 217 |

The flat copies of the CSV run (8 bytes a slot and a record entry for each of
the 100,000 rows) are gone; what remains is the paths of the part trees that a
reparse rebuilds, a few hundred small objects. The Minilang Document has a
top-level list of 7,693 functions whose action reads its elements as a slice,
so the action materializes the chunked list that the run now shares: the
bytes of that copy move from the run to the action, and the path objects of
the trees are added. Element-wise actions that read a chunked list without
materializing it are the next stage of record 081.

Timing waits for a measurement window.

## Correctness and Tradeoffs

Every Document parse is compared with a parse from scratch under random edits
on every backend, and the edit fuzzer runs. The reference build
`sxir_reference_flat_document_runs` keeps flat lists and record arrays and
observes the budget controls once for each reused element; its transcript of
trees, statistics and units equals the default build's. Mutants that drop the
span after the edit, drop its distance, drop the reused prefix, or advance the
count by one for a span each fail a run test.

Flow opcode 89 changed its meaning from `RESUMENEXT` to `RESUMETAKE`, and
`RESUMELIST` was added, under instruction-set version 53, which refuses
modules of any other version.

## Decision and Limits

Adopted for the engines and generated Go Node. Generated TypeScript takes a
span with one observation but keeps array records and lists; a chunked
TypeScript runtime with part trees is the follow-up that makes its run work
logarithmic. Generated typed Go keeps the element-wise hand-out.
