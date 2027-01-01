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
one processor, the least of three counts. The texts have 80,000 to 155,000
characters. An edit replaces, inserts or deletes one digit and parses. The
first edit is the first parse and the replacement of a digit after it,
together:

| Document | Parser | First parse | First edit | Digit replaced | Change | Inserted | Change | Deleted | Change |
|:--|:--|--:|--:|--:|--:|--:|--:|--:|--:|
| Settings | generated Go | −0.4% | −4.1% | 1,165 k → 124 k | −89.3% | 1,916 k → 143 k | −92.5% | 1,923 k → 136 k | −92.9% |
| Settings | closures | −0.3% | −2.8% | 1,433 k → 187 k | −87.0% | 2,321 k → 204 k | −91.2% | 2,330 k → 200 k | −91.4% |
| Settings | bytecode | −0.2% | −3.8% | 2,232 k → 196 k | −91.2% | 3,125 k → 217 k | −93.0% | 3,133 k → 211 k | −93.3% |
| CSV | generated Go | −0.9% | −1.7% | 1,413 k → 362 k | −74.3% | 2,157 k → 402 k | −81.3% | 2,161 k → 404 k | −81.3% |
| CSV | closures | −0.7% | −1.3% | 1,495 k → 248 k | −83.4% | 2,377 k → 272 k | −88.5% | 2,389 k → 288 k | −88.0% |
| CSV | bytecode | −0.6% | −1.4% | 2,310 k → 273 k | −88.2% | 3,191 k → 305 k | −90.4% | 3,206 k → 313 k | −90.2% |
| Minilang | generated Go | −0.4% | −0.4% | 1,454 k → 1,392 k | −4.3% | 1,206 k → 1,209 k | +0.2% | 1,348 k → 1,351 k | +0.2% |
| Minilang | closures | −0.4% | −0.4% | 1,872 k → 1,788 k | −4.5% | 1,478 k → 1,445 k | −2.3% | 1,673 k → 1,643 k | −1.8% |
| Minilang | bytecode | −0.4% | −0.4% | 2,579 k → 2,411 k | −6.5% | 1,983 k → 1,873 k | −5.5% | 2,261 k → 2,151 k | −4.9% |
| JSON | generated Go | −0.3% | −0.3% | 800 k → 684 k | −14.6% | 910 k → 922 k | +1.2% | 915 k → 925 k | +1.1% |
| JSON | closures | −0.2% | −0.3% | 856 k → 701 k | −18.1% | 972 k → 924 k | −4.9% | 971 k → 927 k | −4.6% |
| JSON | bytecode | −0.2% | −0.3% | 1,112 k → 829 k | −25.5% | 1,209 k → 1,030 k | −14.8% | 1,213 k → 1,033 k | −14.8% |

No action reads the list of the lines of Settings or the rows of CSV, so the
run and its list take work logarithmic in its length. The members of a JSON object or array and
the functions of a Minilang program are the arguments of an action that writes
their values out as a slice, which stays linear in the run and hides most of
the gain. In generated Go an insertion or a deletion takes more: 1.4% to 1.6% in JSON
and 0.8% to 1.2% in Minilang, over 2,000 edits of one Document and the least of seven
counts, where the table has 500 edits and three counts. An action that writes the list out makes a
shift object for each element that lies under a distance, also for those before
the edit, where the flat form kept the object of an earlier parse: an insertion
in JSON makes 645 in place of 322, and a deletion in Minilang 353 in place of
176. This and the paths of the two trees cost slightly more than the steps per
element that they replace, and more with the collector on, since such an edit
allocates about 40% to 60% more bytes.

Instructions of the same kinds of edits with the collector on (`GOGC=100`) and
one processor: the means of 25 Documents with 600 edits each, without their
first parses, the least of three counts. This is one measurement, and the work
of the collector differs from run to run by several percent of an edit, so the
changes are sizes, not exact figures:

| Document | Parser | Digit replaced | Change | Inserted | Change | Deleted | Change |
|:--|:--|--:|--:|--:|--:|--:|--:|
| Minilang | generated Go | 1,671 k → 1,637 k | −2% | 1,504 k → 1,671 k | +11% | 1,635 k → 1,769 k | +8% |
| Minilang | generated typed Go | 1,668 k → 1,662 k | 0% | 1,536 k → 1,646 k | +7% | 1,627 k → 1,791 k | +10% |
| Minilang | closures | 2,173 k → 2,099 k | −3% | 1,855 k → 1,915 k | +3% | 2,029 k → 2,105 k | +4% |
| Minilang | bytecode | 3,051 k → 2,923 k | −4% | 2,524 k → 2,509 k | −1% | 2,784 k → 2,786 k | 0% |
| JSON | generated Go | 1,284 k → 1,210 k | −6% | 1,516 k → 1,764 k | +16% | 1,522 k → 1,752 k | +15% |
| JSON | generated typed Go | 1,276 k → 1,208 k | −5% | 1,535 k → 1,777 k | +16% | 1,534 k → 1,760 k | +15% |
| JSON | closures | 1,357 k → 1,255 k | −8% | 1,607 k → 1,760 k | +10% | 1,598 k → 1,751 k | +10% |
| JSON | bytecode | 1,757 k → 1,493 k | −15% | 1,975 k → 1,965 k | 0% | 1,974 k → 1,974 k | 0% |

The bytes and objects that an edit of them allocates in generated Go:

| Document | Edit | Bytes | Objects |
|:--|:--|--:|--:|
| Minilang | digit replaced | 45,651 → 56,976 | 253 → 307 |
| Minilang | inserted | 50,663 → 70,930 | 396 → 616 |
| Minilang | deleted | 50,096 → 70,303 | 418 → 652 |
| JSON | digit replaced | 49,455 → 68,144 | 110 → 171 |
| JSON | inserted | 61,549 → 97,276 | 441 → 852 |
| JSON | deleted | 60,135 → 94,951 | 445 → 854 |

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
| CSV | same length | closures | 840,233 B, 56 | 77,012 B, 189 |
| CSV | same length | bytecode | 841,817 B, 61 | 78,772 B, 195 |
| CSV | same length | generated Go | 850,460 B, 54 | 87,334 B, 187 |
| CSV | length-changing | closures | 1,581,987 B, 23,531 | 58,682 B, 154 |
| CSV | length-changing | bytecode | 1,583,201 B, 23,535 | 60,031 B, 159 |
| CSV | length-changing | generated Go | 1,602,157 B, 23,531 | 78,948 B, 155 |
| Minilang | same length | closures | 185,351 B, 234 | 210,201 B, 330 |
| Minilang | same length | bytecode | 198,162 B, 279 | 224,435 B, 375 |
| Minilang | same length | generated Go | 176,075 B, 191 | 202,500 B, 287 |
| Minilang | length-changing | closures | 234,052 B, 1,970 | 255,046 B, 2,047 |
| Minilang | length-changing | bytecode | 240,892 B, 1,994 | 262,646 B, 2,071 |
| Minilang | length-changing | generated Go | 239,900 B, 1,948 | 261,730 B, 2,025 |

The flat copies of the CSV run are gone; what remains is the paths of the trees
that an edit rebuilds. In Minilang the copy of the list moves from the run to
the action, and the paths are added.

A Document of 100,000 lines keeps slightly more after its first parse, the inner
nodes, the summaries and the chunked lists of the runs: 61.4 MB in place of 59.6 for
Settings on closures, and in generated Go 89.0 in place of 87.2 for CSV and
175.1 in place of 175.0 for Minilang.

Time of one edit with its parse, before and after, in a Document of 100,000 lines,
with the collector on (`GOGC=100`): 20 rounds of 1,024 edits, each round with
another layout of the binaries, beside a second copy of the build before as the
control. Times are in microseconds, and the interval is that of 95% for the
change of the mean. The means of the control are within 1.5% of the build before:

| Document | Edits | Parser | Mean | Change | Median | 99th percentile |
|:--|:--|:--|--:|--:|--:|--:|
| CSV | same length | generated Go | 907.6 → 26.3 | −97.1% [−97.2, −97.1] | 882.1 → 23.9 | 2,207.0 → 46.3 |
| CSV | length-changing | generated Go | 1,474.6 → 54.1 | −96.3% [−96.4, −96.2] | 1,200.1 → 53.3 | 4,119.9 → 97.3 |
| CSV | same length | closures | 1,084.8 → 25.2 | −97.7% [−97.7, −97.7] | 1,066.2 → 24.5 | 1,737.7 → 42.8 |
| CSV | length-changing | closures | 1,736.7 → 19.2 | −98.9% [−98.9, −98.9] | 1,525.1 → 20.2 | 4,506.7 → 38.3 |
| Minilang | same length | generated Go | 153.2 → 95.2 | −37.2% [−37.9, −36.0] | 153.3 → 95.9 | 196.0 → 138.0 |
| Minilang | length-changing | generated Go | 185.2 → 115.5 | −37.4% [−39.2, −36.8] | 162.7 → 85.5 | 345.6 → 255.5 |
| Minilang | insertions alone | generated Go | 234.1 → 223.1 | −5.0% [−6.6, −2.4] | 227.6 → 214.4 | 357.0 → 325.0 |
| Minilang | deletions alone | generated Go | 233.3 → 218.4 | −6.2% [−7.7, −2.9] | 228.0 → 212.9 | 352.1 → 304.4 |
| JSON | same length | generated Go | 1,698.1 → 930.1 | −45.3% [−46.4, −43.7] | 1,635.8 → 876.6 | 2,527.0 → 1,541.5 |
| JSON | insertions alone | generated Go | 2,539.2 → 2,521.2 | −0.5% [−1.0, +1.6] | 2,456.9 → 2,354.0 | 5,399.7 → 6,279.9 |
| JSON | deletions alone | generated Go | 2,528.8 → 2,524.4 | −0.1% [−0.9, +2.1] | 2,447.3 → 2,357.3 | 4,994.3 → 6,242.1 |

Before, 4.0% of the edits of CSV in generated Go that keep the length took longer than
1 ms, and 18.6% of those that change it longer than 2 ms; now at most 0.01% do.

Insertions alone and deletions alone in JSON are the loss: the mean stays, and the 99th
percentile rises by 14% [+7, +17] and 29% [+21, +41]. Such an edit allocates 5.35 MB in
93,454 objects in place of 3.82 MB in 46,879, since the action that writes the members
out makes a shift object for every member and not only for those after the edit. It is
`concat` of a `map` over the members, which reads every one of them, so an index or a
cast that reads its one element in place (`list.at`) does not change these figures. The
live heap is the same, about 720 MB, so the collector runs about 8 times in 1,024
edits in place of 6.

The slowest edits are those that a collection overlaps. In four further rounds of each
kind, which recorded every edit beside the collections, 71 of the 80 slowest edits, ten a
round, overlapped one, and 60 of 80 before. About 14 edits in 1,024 overlap a collection
in place of 12, so in both builds the 99th percentile falls among them. With a collection
target of 400% in place of 100%, two collections remain in 1,024 edits, and 20 of the 80
slowest edits overlap one. The other edits have a part in the loss: before, only an edit
near the start of the text moved almost every member, and now every edit allocates as
much as that one did.

### Reads of a List in Chunks

What an action reads of the list decides whether the list is written out. On closures
and both bytecode interpreters the nodes placed and the bytes allocated by a parse
after an edit are about the same for a list of 1,000 and one of 16,000 elements, if the
action returns the list, puts it into another value, takes its length, reads its first
or last element, or casts it to `[]_`. `map`, `concat` and a cast that examines the
elements grow with the list, and count at least one unit for each element. Generated Go
places the elements that an index or a cast reads and no others. An action in generated
TypeScript places nothing for them either, but there the end of the resumed run itself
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

Adopted for the engines and generated Go Node. The cost of an action that writes a
moved list out remains until actions read a chunked argument in place, which is a
later stage of the design record. Generated TypeScript takes a
span with one observation but keeps array records and lists; a chunked
TypeScript runtime with part trees is the follow-up that makes its run work
logarithmic.
