# 171. Chunked Document Lists and Run Records

- **Status**: Implemented and timed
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
go test -run 'TestDocumentRunListUses|TestDocumentListReads' ./internal/runtime/document
go test -run TestDocumentListReads ./internal/backend/codegen/golang/print
go test -run '^$' -bench 'BenchmarkDocumentEdit$' -benchtime 256x -benchmem ./bench
hack/test-reference-tags.sh sxir_reference_flat_document_runs
```

## Results

Results, units and reuse statistics are the same as before in 57,600 parses
after random edits of Settings, CSV, Minilang and JSON texts, on closures,
bytecode and generated Go.

Instructions of one operation, before and after on the compact memo table of
[record 242](242-compact-memo-table.md), with the collector off and
one processor, the least of several counts. Each count is a new process that opens
one Document, so its heap only grows and no memory is used again. The texts have 80,000
(Settings), 154,997 (CSV), 118,234 (Minilang) and 97,245 (JSON) characters. An edit
replaces, inserts or deletes one digit at a place that goes through the whole text, and
parses; a row takes 500 edits of Settings and CSV and 2,000 of Minilang and JSON, all of
one kind. The first edit is the first parse and the replacement of a digit after it,
together:

| Document | Parser | First parse | First edit | Digit replaced | Change | Inserted | Change | Deleted | Change |
|:--|:--|--:|--:|--:|--:|--:|--:|--:|--:|
| Settings | generated Go | −0.7% | −4.2% | 1,173 k → 123 k | −89.5% | 1,923 k → 147 k | −92.4% | 1,934 k → 136 k | −93.0% |
| Settings | closures | −0.2% | −2.7% | 1,436 k → 193 k | −86.6% | 2,335 k → 210 k | −91.0% | 2,343 k → 201 k | −91.4% |
| Settings | bytecode | −0.3% | −4.0% | 2,239 k → 204 k | −90.9% | 3,148 k → 228 k | −92.8% | 3,152 k → 217 k | −93.1% |
| CSV | generated Go | −0.8% | −1.8% | 1,416 k → 367 k | −74.1% | 2,176 k → 412 k | −81.1% | 2,175 k → 410 k | −81.2% |
| CSV | closures | −0.8% | −1.5% | 1,499 k → 256 k | −82.9% | 2,395 k → 288 k | −88.0% | 2,408 k → 296 k | −87.7% |
| CSV | bytecode | −0.7% | −1.4% | 2,319 k → 286 k | −87.7% | 3,211 k → 312 k | −90.3% | 3,228 k → 327 k | −89.9% |
| Minilang | generated Go | −0.3% | −0.5% | 1,467 k → 1,403 k | −4.4% | 1,483 k → 1,495 k | +0.8% | 1,372 k → 1,382 k | +0.7% |
| Minilang | closures | −0.5% | −0.5% | 1,953 k → 1,867 k | −4.4% | 1,854 k → 1,830 k | −1.3% | 1,749 k → 1,724 k | −1.4% |
| Minilang | bytecode | −0.4% | −0.5% | 2,691 k → 2,526 k | −6.1% | 2,455 k → 2,354 k | −4.1% | 2,358 k → 2,254 k | −4.4% |
| JSON | generated Go | −0.2% | −0.2% | 809 k → 692 k | −14.5% | 1,048 k → 1,057 k | +0.9% | 946 k → 955 k | +0.9% |
| JSON | closures | −0.3% | −0.3% | 879 k → 729 k | −17.1% | 1,115 k → 1,065 k | −4.5% | 1,014 k → 964 k | −4.9% |
| JSON | bytecode | −0.2% | −0.4% | 1,138 k → 855 k | −24.9% | 1,358 k → 1,176 k | −13.4% | 1,259 k → 1,076 k | −14.6% |

No action reads the list of the lines of Settings or the rows of CSV, so the
run and its list take work logarithmic in its length. The members of a JSON object or array and
the functions of a Minilang program are read one by one by an action, which stays linear in
the run and hides most of the gain. In generated Go an insertion or a deletion takes more:
0.9% in JSON and 0.7% to 0.8% in Minilang. An action that reads every element makes a
shift object for each element that lies under a distance, also for those before
the edit, where the flat form kept the object of an earlier parse: an insertion
in JSON makes 645 in place of 322, and a deletion in Minilang 353 in place of
176. This and the paths of the two trees cost slightly more than the steps per
element that they replace, and more with the collector on, since such an edit
allocates about 35% to 50% more bytes.

The size of this loss depends on the state of the heap. An independent count of generated
Go, made before actions read the list in place, took other texts, JSON of 100,004 and
Minilang of 178,239 characters, with 2,000 insertions or 2,000 deletions, the collector off
and the least of seven counts:

| Condition | JSON inserted | JSON deleted | Minilang inserted | Minilang deleted |
|:--|--:|--:|--:|--:|
| A new process for each count | −0.1% | +0.5% | +0.1% | +0.1% |
| Seven Documents in one process | −2.4% | −1.9% | −1.2% | −1.2% |

Instructions of the same kinds of edits with the collector on (`GOGC=100`) and
one processor: the means of 25 Documents opened in turn in one process with 600 edits
each, without their first parses, the least of three counts. This is one measurement, and the work
of the collector differs from run to run by several percent of an edit, so the
changes are sizes, not exact figures:

| Document | Parser | Digit replaced | Change | Inserted | Change | Deleted | Change |
|:--|:--|--:|--:|--:|--:|--:|--:|
| Minilang | generated Go | 1,604 k → 1,558 k | −3% | 1,508 k → 1,523 k | +1% | 1,585 k → 1,685 k | +6% |
| Minilang | generated typed Go | 1,611 k → 1,554 k | −4% | 1,477 k → 1,575 k | +7% | 1,580 k → 1,679 k | +6% |
| Minilang | closures | 2,138 k → 2,068 k | −3% | 1,888 k → 1,937 k | +3% | 2,026 k → 2,071 k | +2% |
| Minilang | bytecode | 3,044 k → 2,866 k | −6% | 2,581 k → 2,465 k | −4% | 2,813 k → 2,745 k | −2% |
| JSON | generated Go | 1,273 k → 1,154 k | −9% | 1,515 k → 1,689 k | +11% | 1,524 k → 1,678 k | +10% |
| JSON | generated typed Go | 1,274 k → 1,139 k | −11% | 1,518 k → 1,694 k | +12% | 1,518 k → 1,695 k | +12% |
| JSON | closures | 1,356 k → 1,193 k | −12% | 1,595 k → 1,690 k | +6% | 1,581 k → 1,675 k | +6% |
| JSON | bytecode | 1,734 k → 1,423 k | −18% | 1,958 k → 1,897 k | −3% | 1,966 k → 1,887 k | −4% |

The bytes and objects that an edit of them allocates in generated Go:

| Document | Edit | Bytes | Objects |
|:--|:--|--:|--:|
| Minilang | digit replaced | 45,372 → 53,353 | 243 → 297 |
| Minilang | inserted | 50,463 → 67,427 | 388 → 608 |
| Minilang | deleted | 49,864 → 66,759 | 409 → 643 |
| JSON | digit replaced | 49,447 → 62,104 | 109 → 170 |
| JSON | inserted | 61,541 → 91,236 | 440 → 851 |
| JSON | deleted | 60,127 → 88,911 | 444 → 853 |

A Document here takes insertions alone or deletions alone, whose distances add up,
so most elements come to lie under one. An insertion and its deletion cancel out.

A first parse cuts the leaves of its runs and takes no more instructions than with
flat arrays. The first edit after it finds the trees made. A form that gathered the flat array and made the tree in
the parse that first took the record over saved up to 1.4% more of a first parse,
but its first edit converted the whole record in one step, which no check of
the budget controls divides.

Bytes and objects that one edit of a Document of 100,000 lines allocates
with its parse, the means of 256 seeded edits:

| Document | Edits | Parser | Before | After |
|:--|:--|:--|--:|--:|
| CSV | same length | closures | 840,233 B, 56 | 77,020 B, 189 |
| CSV | same length | bytecode | 841,817 B, 61 | 78,780 B, 195 |
| CSV | same length | generated Go | 850,467 B, 53 | 87,342 B, 186 |
| CSV | length-changing | closures | 1,581,984 B, 23,531 | 58,688 B, 154 |
| CSV | length-changing | bytecode | 1,583,198 B, 23,535 | 60,037 B, 159 |
| CSV | length-changing | generated Go | 1,602,163 B, 23,530 | 78,954 B, 154 |
| Minilang | same length | closures | 185,344 B, 234 | 144,778 B, 330 |
| Minilang | same length | bytecode | 198,154 B, 279 | 159,012 B, 375 |
| Minilang | same length | generated Go | 175,854 B, 182 | 136,855 B, 278 |
| Minilang | length-changing | closures | 234,046 B, 1,970 | 189,624 B, 2,047 |
| Minilang | length-changing | bytecode | 240,886 B, 1,994 | 197,224 B, 2,071 |
| Minilang | length-changing | generated Go | 239,734 B, 1,941 | 196,140 B, 2,018 |

The flat copies of the CSV run are gone; what remains is the paths of the trees
that an edit rebuilds. In Minilang the paths are added, but the action on the functions
reads them in place where it copied their list before, so an edit allocates less.

In generated Go, the edits of a JSON Document of 100,000 lines that are timed below
allocate, in the means of 1,024 edits:

| Edits | Before | After |
|:--|--:|--:|
| same length | 2,307,626 B, 117 | 1,592,704 B, 252 |
| length-changing | 3,055,783 B, 23,214 | 2,331,535 B, 23,316 |
| insertions alone | 3,822,005 B, 46,879 | 4,597,022 B, 93,454 |
| deletions alone | 3,804,008 B, 46,879 | 4,579,026 B, 93,453 |

A Document of 100,000 lines keeps slightly more after its first parse, the inner
nodes, the summaries and the chunked lists of the runs: 61.4 MB in place of 59.6 for
Settings on closures, and in generated Go 89.0 in place of 87.2 for CSV and
175.1 in place of 175.0 for Minilang.

Time of one edit with its parse, before (`3fc2e6097e`) and after (the change of
`b56bac65ed` and those before it, applied to `3fc2e6097e`), in a Document of 100,000
lines, with the collector on (`GOGC=100`): 20 rounds of 1,024 edits, each round with
another layout of the binaries, beside a second copy of the build before as the control.
Times are in microseconds, the medians over the rounds. Each change is the median of the
ratios within the rounds, with its interval of 95%, so it can differ from the ratio of
the two times:

| Document | Edits | Parser | Mean | Change | Control | 99th percentile | Change | Control |
|:--|:--|:--|--:|--:|--:|--:|--:|--:|
| CSV | same length | generated Go | 917.1 → 25.3 | −97.2% [−97.3, −97.2] | −0.1% [−1.0, +0.6] | 2,278.6 → 44.3 | −98.0% [−98.2, −97.8] | +0.3% [−3.6, +5.4] |
| CSV | length-changing | generated Go | 1,473.8 → 54.8 | −96.3% [−96.4, −96.2] | −1.0% [−1.5, +0.8] | 4,090.8 → 95.4 | −97.6% [−97.7, −97.6] | −2.0% [−4.3, +5.0] |
| CSV | same length | closures | 1,086.9 → 25.4 | −97.7% [−97.7, −97.6] | −0.1% [−0.8, +0.4] | 1,707.6 → 43.8 | −97.4% [−97.5, −97.3] | +1.1% [−1.4, +2.5] |
| CSV | length-changing | closures | 1,717.4 → 19.1 | −98.9% [−98.9, −98.9] | +1.0% [−0.2, +1.6] | 4,183.5 → 38.1 | −99.1% [−99.1, −99.0] | −0.3% [−5.5, +4.6] |
| Minilang | same length | generated Go | 150.0 → 88.2 | −41.2% [−41.8, −40.6] | −0.1% [−0.8, +1.7] | 194.8 → 129.0 | −33.7% [−36.4, −29.3] | −0.1% [−3.9, +2.2] |
| Minilang | length-changing | generated Go | 182.8 → 110.9 | −39.3% [−40.4, −39.1] | −1.2% [−1.8, −0.3] | 343.2 → 252.2 | −26.1% [−28.3, −25.2] | −1.3% [−4.8, +1.1] |
| Minilang | insertions alone | generated Go | 227.9 → 213.7 | −6.6% [−7.3, −6.3] | −0.4% [−2.2, +0.3] | 348.9 → 301.2 | −14.7% [−18.0, −9.1] | −0.5% [−5.9, +4.4] |
| Minilang | deletions alone | generated Go | 225.8 → 213.7 | −5.3% [−6.2, −4.0] | 0.0% [−1.1, +2.1] | 334.4 → 301.3 | −12.7% [−16.0, −0.8] | +1.2% [−2.3, +5.5] |
| JSON | same length | generated Go | 1,681.9 → 888.3 | −47.2% [−47.7, −46.7] | +0.3% [−0.9, +1.4] | 2,134.5 → 1,188.7 | −44.7% [−47.0, −43.1] | −0.6% [−3.8, +1.6] |
| JSON | insertions alone | generated Go | 2,517.7 → 2,453.9 | −3.2% [−3.9, −2.0] | −1.1% [−1.8, +0.7] | 4,245.2 → 4,323.5 | −2.4% [−9.9, +7.6] | +1.9% [−2.4, +6.2] |
| JSON | deletions alone | generated Go | 2,508.2 → 2,440.0 | −2.6% [−3.7, −0.8] | −0.1% [−1.4, +0.7] | 4,204.0 → 4,450.4 | +1.4% [−4.8, +10.7] | +3.4% [−6.0, +9.3] |

No mean and no 99th percentile is shown to rise. The interval of the control includes zero
in every row but the mean of the length-changing edits of Minilang, where it is off by 1.2%,
against a change of 39%.

Of the edits in generated Go, at most 1% may take longer than 1 ms if they keep the length
and longer than 2 ms if they change it. Before, 4.1% of the edits of CSV that keep the length
and 18.8% of those that change it took longer; now at most 0.01% do in CSV and in Minilang, so
all six rows of these two meet the target. JSON has none.

Insertions alone and deletions alone in JSON gain the least: 3.2% and 2.6% of the mean. Their
99th percentile changes by −2.4% [−9.9, +7.6] and +1.4% [−4.8, +10.7], so this run shows no
change there, and it can't exclude one of several percent either way. Such an edit allocates
more than before, since the action on the members, `concat` of a `map`, reads every one of them
and makes a shift object for each, and not only for those after the edit.

### Reads of a List in Chunks

An action reads the elements of a list in place, and no read writes the list out first. On closures
and both bytecode interpreters the nodes placed and the bytes allocated by a parse
after an edit are about the same for a list of 1,000 and one of 16,000 elements, if the
action returns the list, puts it into another value, takes its length, reads its first
or last element, or casts it to `[]_`. `map`, `filter`, `foldl`, `foldr` and a cast that examines the
elements place each element at the visit that counts it. They walk the chunks with a
cursor, at one descent for a walk from either end, so a visit takes a constant number of steps on
average. `concat` checks that every argument is a list and then copies them, which its result counts.
So the work of a read that fails at an element grows with the elements before it, and
with the units counted. Generated Go reads the lists in the same way.

This matters where a parse evaluates such an action often. A predicate whose `map` fails at
the first element, evaluated for each of the n results of a left-recursive rule over a moved list of
n elements, counted 4,032 units for n = 500 and 8,032 for n = 1,000, and the build before
allocated 10.7 MB and 41.5 MB on closures. Now it allocates 0.71 MB and 1.42 MB.

An action in generated TypeScript reads in place too, but there the end of the resumed run itself
builds the array of the whole list, which no unit counts.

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
parse that resumes it, and for a run with a list in the parse that resumes it;
its first parse copies the values at once at the end of the run, as every parse
does. A mutant that cuts no leaf fails the last, and so do mutants that make the
list of a long run at a take over.

A part of a tree keeps nothing of what a cut leaves out: every element and node
outside it is garbage when the whole is dropped. Pasting a large element into a
long list and deleting it, at 60 places, leaves the live heap as it was. A mutant
that lets a node refer to a part of a longer array fails the first, for each
place that makes nodes from a part of one.

Flow opcode 89 changed its meaning from `RESUMENEXT` to `RESUMETAKE`, and
`RESUMELIST` was added, under instruction-set version 59, which refuses
modules of any other version.

## Decision and Limits

Adopted for the engines and generated Go Node. An action that visits every element of a
moved list makes an object for each, which its units count. Generated TypeScript takes a
span with one observation but keeps array records and lists; a chunked
TypeScript runtime with part trees is the follow-up that makes its run work
logarithmic.
