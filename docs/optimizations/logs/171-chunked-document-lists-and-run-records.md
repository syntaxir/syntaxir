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
evaluated elements, and the old parts after the edit under one shift. A
repetition that builds a list builds it from the run (`flow.resumeList`, Flow
opcode `RESUMELIST`) as a chunked list that shares the same spans, the part
after the edit under one distance. The memory count of such a list is that of
the flat list of its length.

A run that evaluated all its elements, as every run of a first parse does, is
recorded as the flat array that the parse gathered, and its list is flat; the
record shares the values of the list. The first later run that takes the record
over puts its elements into the tree and its values into a chunked list, once.
A parse that no edit follows builds neither.

A split makes only the half that the run takes, and the evaluated elements go
into the leaf that the split cuts, so an edit rebuilds each path once.

Units, results and statistics are unchanged: a reused element counted no unit
before, and a reused span counts none now.

## Applicability

| Execution profile | Status | Reason |
|:--|:--|:--|
| Closure engine, recursive VM, iterative VM | Applied | Shared run state of the engine |
| Generated Go Node | Applied | The library's run state is the engine's |
| Generated TypeScript | Partial | One observation per span; records and lists stay arrays, scanned and moved element by element |
| Generated typed Go | Applied | Its Documents parse with the Node library and read the result through views |
| Go recognizer | Not applicable | No Documents |

## Reproduction

```sh
go test -run 'TestBudgetDocument|TestRunResync|TestDocumentShift' ./internal/runtime/state
go test -run 'TestDocument(ResumesRuns|ResumedRunObservesCancellation|RunResyncsOnlyAtElementStarts|RecordsRunsInTextOrder|ShiftIsOneStep)' ./pkg/runtime/libgo
go test -run 'TestFlowBodyDocumentRuns|TestCompiledDocumentRunsRefuseEarlierISA' ./internal/runtime/engine
go test -run TestDocumentActionsReadMovedLists ./internal/backend/codegen/common
go test -run '^$' -bench 'BenchmarkDocumentEdit$' -benchtime 256x -benchmem ./bench
hack/test-reference-tags.sh sxir_reference_flat_document_runs
```

## Results

Results, units and reuse statistics are the same as before in 57,600 parses
after random edits of Settings, CSV, Minilang and JSON texts, on closures,
bytecode and generated Go.

Instructions of one operation, before and after, with the collector off and
one processor, the least of three counts. The texts have 80,000 to 155,000
characters. An edit replaces, inserts or deletes one digit and parses:

| Document | Parser | First parse | Digit replaced | Change | Inserted | Change | Deleted | Change |
|:--|:--|--:|--:|--:|--:|--:|--:|--:|
| Settings | generated Go | −0.3% | 1,169 k → 117 k | −90.0% | 1,918 k → 142 k | −92.6% | 1,922 k → 136 k | −92.9% |
| Settings | closures | −0.2% | 1,584 k → 334 k | −78.9% | 2,476 k → 357 k | −85.6% | 2,488 k → 355 k | −85.7% |
| Settings | bytecode | −0.3% | 2,383 k → 348 k | −85.4% | 3,279 k → 365 k | −88.9% | 3,287 k → 366 k | −88.8% |
| CSV | generated Go | −1.7% | 1,414 k → 363 k | −74.3% | 2,164 k → 404 k | −81.3% | 2,164 k → 401 k | −81.5% |
| CSV | closures | −1.4% | 1,668 k → 420 k | −74.8% | 2,548 k → 444 k | −82.6% | 2,543 k → 436 k | −82.8% |
| CSV | bytecode | −1.2% | 2,486 k → 446 k | −82.1% | 3,365 k → 480 k | −85.7% | 3,356 k → 460 k | −86.3% |
| Minilang | generated Go | −0.9% | 1,454 k → 1,391 k | −4.3% | 1,214 k → 1,206 k | −0.6% | 1,351 k → 1,352 k | +0.1% |
| Minilang | closures | −0.7% | 2,235 k → 2,147 k | −3.9% | 1,773 k → 1,727 k | −2.6% | 2,013 k → 1,981 k | −1.6% |
| Minilang | bytecode | −0.7% | 2,992 k → 2,821 k | −5.7% | 2,311 k → 2,193 k | −5.1% | 2,646 k → 2,530 k | −4.4% |
| JSON | generated Go | −0.6% | 799 k → 681 k | −14.8% | 913 k → 915 k | +0.2% | 916 k → 924 k | +0.9% |
| JSON | closures | −0.4% | 1,067 k → 918 k | −13.9% | 1,179 k → 1,126 k | −4.5% | 1,176 k → 1,128 k | −4.1% |
| JSON | bytecode | −0.5% | 1,314 k → 1,030 k | −21.6% | 1,410 k → 1,223 k | −13.2% | 1,414 k → 1,233 k | −12.8% |

No action reads the list of the lines of Settings or the rows of CSV, so the
run and its list take work logarithmic in its length. The members of a JSON object or array and
the functions of a Minilang program are the arguments of an action that writes
their values out as a slice, which stays linear in the run and hides most of
the gain.

A first parse builds no tree for a run. Building the parts of every recorded
run and its chunked list during the parse took 3.2% more instructions than
before for Settings and 1.8% more for CSV in generated Go. A first parse
and one edit after it, which turns the runs that it takes into trees, together
take from 3.5% fewer to 0.3% more instructions than before.

Bytes and objects that one edit of a Document of 100,000 lines allocates
with its parse, the means of 256 seeded edits:

| Document | Edits | Parser | Before | After |
|:--|:--|:--|--:|--:|
| CSV | same length | closures | 1,231,453 B, 83 | 497,296 B, 259 |
| CSV | same length | bytecode | 1,233,016 B, 88 | 499,056 B, 265 |
| CSV | same length | generated Go | 850,225 B, 54 | 116,185 B, 231 |
| CSV | length-changing | closures | 1,618,770 B, 23,552 | 127,475 B, 222 |
| CSV | length-changing | bytecode | 1,619,985 B, 23,556 | 128,824 B, 226 |
| CSV | length-changing | generated Go | 1,601,846 B, 23,531 | 110,646 B, 201 |
| Minilang | same length | closures | 368,807 B, 261 | 392,236 B, 357 |
| Minilang | same length | bytecode | 381,617 B, 306 | 406,470 B, 401 |
| Minilang | same length | generated Go | 180,929 B, 192 | 205,933 B, 288 |
| Minilang | length-changing | closures | 274,157 B, 1,991 | 295,148 B, 2,069 |
| Minilang | length-changing | bytecode | 280,997 B, 2,015 | 302,748 B, 2,093 |
| Minilang | length-changing | generated Go | 242,208 B, 1,948 | 264,036 B, 2,026 |

The flat copies of the CSV run are gone; what remains is the paths of the trees
that an edit rebuilds. The means include the trees that the first edit makes of
the runs that it takes. In Minilang the copy of the list moves from the run to
the action, and the paths are added.

A Document of 100,000 lines of generated Go keeps slightly less after its
first parse: 70.6 MB in place of 71.4 for Settings, 121.0 in place of 121.9 for
CSV and 367.0 in place of 367.1 for Minilang. With every recorded run in a tree
it keeps up to 1.0 MB more than before: 72.4, 122.9 and 367.1 MB.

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
`RESUMELIST` was added, under instruction-set version 59, which refuses
modules of any other version.

## Decision and Limits

Adopted for the engines and generated Go Node. Generated TypeScript takes a
span with one observation but keeps array records and lists; a chunked
TypeScript runtime with part trees is the follow-up that makes its run work
logarithmic.
