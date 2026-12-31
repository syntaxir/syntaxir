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

A run cuts the leaves of its record while it evaluates its elements: it holds at
most 64 of them in an array, and when another one comes, the first 32 become a
leaf with its summary. A row of 64 leaves, or of nodes above them, gives its
first 32 to a node of the next height in the same way. The end of the run puts
what the rows hold into the tree, in work logarithmic in the run. So the record
is a tree when the run ends, and no later parse converts a record of any length:
the run that takes a record over only refers to it. A record of at most 32
elements stays an array, and the first search in it makes its one leaf, once.

The list that a run returns stays flat when the run reused no element. The end of
such a run copies its values to the flat list, as in every parse, and, for more
than 32 elements, also to the chunked list of the record. These two copies are
the only work of the end that is linear in the evaluated elements.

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
characters. An edit replaces, inserts or deletes one digit and parses. The
first edit is the first parse and the replacement of a digit after it,
together:

| Document | Parser | First parse | First edit | Digit replaced | Change | Inserted | Change | Deleted | Change |
|:--|:--|--:|--:|--:|--:|--:|--:|--:|--:|
| Settings | generated Go | −0.5% | −3.9% | 1,170 k → 113 k | −90.3% | 1,918 k → 145 k | −92.4% | 1,921 k → 131 k | −93.2% |
| Settings | closures | −0.1% | −2.5% | 1,584 k → 331 k | −79.1% | 2,477 k → 353 k | −85.8% | 2,485 k → 353 k | −85.8% |
| Settings | bytecode | −0.5% | −3.7% | 2,383 k → 343 k | −85.6% | 3,275 k → 366 k | −88.8% | 3,287 k → 365 k | −88.9% |
| CSV | generated Go | −0.8% | −1.7% | 1,417 k → 360 k | −74.6% | 2,160 k → 401 k | −81.4% | 2,164 k → 398 k | −81.6% |
| CSV | closures | −0.7% | −1.4% | 1,667 k → 422 k | −74.7% | 2,547 k → 444 k | −82.6% | 2,538 k → 434 k | −82.9% |
| CSV | bytecode | −0.7% | −1.4% | 2,485 k → 445 k | −82.1% | 3,370 k → 475 k | −85.9% | 3,358 k → 460 k | −86.3% |
| Minilang | generated Go | −0.3% | −0.4% | 1,456 k → 1,392 k | −4.4% | 1,213 k → 1,207 k | −0.5% | 1,350 k → 1,353 k | +0.3% |
| Minilang | closures | −0.4% | −0.4% | 2,226 k → 2,144 k | −3.7% | 1,767 k → 1,734 k | −1.9% | 2,016 k → 1,980 k | −1.8% |
| Minilang | bytecode | −0.4% | −0.4% | 2,993 k → 2,828 k | −5.5% | 2,313 k → 2,195 k | −5.1% | 2,645 k → 2,534 k | −4.2% |
| JSON | generated Go | −0.3% | −0.2% | 799 k → 679 k | −15.1% | 909 k → 921 k | +1.4% | 916 k → 923 k | +0.7% |
| JSON | closures | −0.3% | −0.2% | 1,067 k → 914 k | −14.3% | 1,175 k → 1,125 k | −4.3% | 1,176 k → 1,128 k | −4.1% |
| JSON | bytecode | −0.1% | −0.4% | 1,319 k → 1,030 k | −21.9% | 1,415 k → 1,231 k | −13.0% | 1,417 k → 1,231 k | −13.1% |

No action reads the list of the lines of Settings or the rows of CSV, so the
run and its list take work logarithmic in its length. The members of a JSON object or array and
the functions of a Minilang program are the arguments of an action that writes
their values out as a slice, which stays linear in the run and hides most of
the gain.

A first parse cuts the leaves of its runs and takes no more instructions than with
flat arrays. The first edit after it finds the trees made. A form that gathered the flat array and made the tree in
the parse that first took the record over saved up to 1.4% more of a first parse,
but its first edit converted the whole record in one step, which no check of
the budget controls divides.

Bytes and objects that one edit of a Document of 100,000 lines allocates
with its parse, the means of 256 seeded edits:

| Document | Edits | Parser | Before | After |
|:--|:--|:--|--:|--:|
| CSV | same length | closures | 1,231,453 B, 83 | 460,314 B, 209 |
| CSV | same length | bytecode | 1,233,016 B, 88 | 462,074 B, 214 |
| CSV | same length | generated Go | 850,225 B, 54 | 79,204 B, 180 |
| CSV | length-changing | closures | 1,618,770 B, 23,552 | 90,491 B, 171 |
| CSV | length-changing | bytecode | 1,619,985 B, 23,556 | 91,840 B, 175 |
| CSV | length-changing | generated Go | 1,601,846 B, 23,531 | 73,663 B, 150 |
| Minilang | same length | closures | 368,807 B, 261 | 389,331 B, 353 |
| Minilang | same length | bytecode | 381,617 B, 306 | 403,565 B, 398 |
| Minilang | same length | generated Go | 180,929 B, 192 | 203,028 B, 284 |
| Minilang | length-changing | closures | 274,157 B, 1,991 | 292,007 B, 2,065 |
| Minilang | length-changing | bytecode | 280,997 B, 2,015 | 299,607 B, 2,089 |
| Minilang | length-changing | generated Go | 242,208 B, 1,948 | 260,895 B, 2,022 |

The flat copies of the CSV run are gone; what remains is the paths of the trees
that an edit rebuilds. In Minilang the copy of the list moves from the run to
the action, and the paths are added.

A Document of 100,000 lines keeps slightly more after its first parse, the inner
nodes, the summaries and the chunked lists of the runs: 73.2 MB in place of 71.4 for
Settings on closures, and in generated Go 123.6 in place of 121.9 for CSV and
367.2 in place of 367.1 for Minilang.

Timing waits for a measurement window.

## Correctness and Tradeoffs

Every Document parse is compared with a parse from scratch under random edits
on every backend, and the edit fuzzer runs. The reference build
`sxir_reference_flat_document_runs` keeps flat lists and record arrays and
observes the budget controls once for each reused element; its transcript of
trees, statistics and units equals the default build's. Mutants that drop the
span after the edit, drop its distance, drop the reused prefix, or advance the
count by one for a span each fail a run test.

Tests in the library and the engine hold what the leaves are for: a second run
that takes the same record over makes nothing, a parse canceled after it took a
record over keeps no record, and the work between two observations of the context
does not grow with the run in a first parse, at the end of a run or in the first
parse that resumes it. A mutant that cuts no leaf fails the last.

Flow opcode 89 changed its meaning from `RESUMENEXT` to `RESUMETAKE`, and
`RESUMELIST` was added, under instruction-set version 59, which refuses
modules of any other version.

## Decision and Limits

Adopted for the engines and generated Go Node. Generated TypeScript takes a
span with one observation but keeps array records and lists; a chunked
TypeScript runtime with part trees is the follow-up that makes its run work
logarithmic.
