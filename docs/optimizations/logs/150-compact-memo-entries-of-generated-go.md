# 150. Compact Memo Entries of Generated Go

- **Status**: Adopted
- **Date**: 2026-11-27
- **Mechanisms**: none (the representation of the generated Go library's memo entries)
- **Flags**: none

## Problem and Mechanism

A memo entry of the generated Go library took 144 bytes, of which 64 held what it keeps beside its value: the errors
recovered in the call as two pointers (one error, or a list of them), and the expectations at the farthest failure and
the values of the rule's variables (the memo key) as two slices of three words each. A Document keeps an entry for
every memoized result of its last parse; after records 147 to 149, the entries were most of what a Document of the
edit-latency texts retains beyond its tree.

The library now keeps those in 32 bytes, in the libgo package:

- the expectations and the key as a pointer to their first element and a 32-bit length each, which share the arrays
  the slices had, so that an entry keeps the same memory alive;
- the errors as one pointer, to an error or to a list, which the top bit of the expectation count tells apart: an
  expectation set holds distinct expectations, numbered by 32-bit integers, so its length never reaches that bit.

Node entries and typed entries take 112 bytes instead of 144. The memory limit counts entries at their size, so a
parse that stores entries counts 32 bytes less for each; the memo keys, the expectation arrays and the error lists are
counted as before. Units and results are unchanged.

## Applicability

| Execution profile | Status | Reason |
|:--|:--|:--|
| Generated Go parses, recognitions, typed parses and streams | Applied | Every memo entry |
| Generated Go Node and typed Documents | Applied | Every memo entry the Document keeps |
| Engine | Applied | Its entries have the library's layout and chunks (see the amendment below) |
| Generated TypeScript | Not applicable | Objects of the JavaScript engine |

## Reproduction

Timed with the `go` part of `cmd/timed` of the bench repository (`8ea663e`) in a measurement window on an Apple M3 Max
on AC power, 20 interleaved rounds with an A/A arm, the commit of this record against its parent:

```sh
go run ./cmd/timed -main <checkout> -parts go -rounds 20 -head <commit> -base <parent> -bench 'DocumentEdit/(CSV|Minilang)/.*/generated$'
```

Deterministic numbers come from `go run ./bench/metrics collect` and `compare` at both commits, and the retained memory
from `bench/document-retained` (`GOGC=off GOMAXPROCS=1`, 100,000 lines).

## Results

Head against its parent; A/A geomean 0.9960, accepted:

| Workload | Mean | Ratio | Median ratio | p99 ratio |
|:--|--:|--:|--:|--:|
| CSV, same length | 1.15 ms | 0.974 | 1.003 | noisy |
| CSV, length-changing | 3.68 ms | no difference | no difference | noisy |
| Minilang, same length | 0.92 ms | 0.938 | 0.957 | 0.931 |
| Minilang, length-changing | 6.33 ms | no difference | 1.026 | 0.951 |

No resolved mean or p99 is worse; the p99 of both CSV workloads is too noisy to resolve. Two medians are slower, by
0.3% (CSV, same length) and 2.6% (Minilang, length-changing).

The retained memory of a Document over its tree (`document-memory-permille`) falls from 2.49 to 2.28 on CSV and from
4.76 to 4.05 on Minilang: the Documents retain 25.6 MB and 130 MB less. A batch parse allocates 4 to 18% fewer bytes
on the benchmark grammars that memoize (Arith_LeftRec, Minilang, Recovery), and 0.1 to 0.3% fewer on XML.

The library grows by 2.1 KB (0.37%), and generated binaries by 64 bytes to 16.5 KB. Generating a parser allocates 1,671
more objects (60 KB) whatever the size of the grammar. A memory profile of one generation step (a synthetic grammar of
40 rules), compared between the two commits, puts four fifths of the added objects in parsing the embedded library
source before pruning it, almost all of them under function declarations, and the rest in printing the doc comments of
the declarations kept. The declarations that cost it are the new ones: the entry's side record, its error-list marker
constant and its six accessors (recursion records, expectations and environment key, each read and set), with the
memo store and hit paths of the batch and typed calls now going through those accessors. The cost is per generation,
not per parse.

The retained bytes of a tree alone, without a Document, and of Document clones and snapshots grow by a constant 24 to
48 KB, the same at 1, 1,000 and 100,000 lines, with the same number of objects. The difference is in the heap before
the parse, not after it: heap profiles at both points show the heaps after the parse equal to within 0.4 KB, while the
heap before it holds 48 KB less with the compact entries. That heap still holds the typed memo arenas of the
generated grammar parser that compiled the benchmark grammars, whose entries are smaller now, and the collection
after the parse frees them. The measurement subtracts a smaller baseline; what a parse keeps does not grow.

## Correctness and Tradeoffs

The pointer and length of a slice keep the slice's array alive as the slice did, and its capacity is its length: the
library never appends to the expectations or the key of an entry, and counts their bytes by their lengths.
`TestMemoSideKeepsWhatItIsGiven` checks that an entry gives back the errors, the expectations and the key it was given,
over the same arrays, with each of the others absent, empty or set and in either order of the setters, and that setting
the errors again replaces the kind of their pointer. The conformance tests
of the library's Exec IR operations, the Document memory tests, which pin the entry sizes and the bytes the limit
counts, and the tests that a pooled parser keeps no state of an earlier parse, hold the new form.

## 32-bit Positions

The normative maximum input of 2^31 − 1 position units bounds the positions an entry keeps. Its end and its farthest
failure are positions of the input, from 0 to 2^31 − 1. The start of the input its call examined is one too, or −1
when a line start test at the beginning of the input examined the unit before it. A second step keeps these three
as signed 32-bit integers, which hold −1 to 2^31 − 1. The end of the examined input is one past the last unit the result depends on, so a
call that read the end of the longest input examined up to 2^31, one more than a signed 32-bit integer holds; the step
keeps it as an unsigned 32-bit integer, which holds 0 to 2^31 exactly. Node and typed entries take 96 bytes instead of
112, and the memory limit counts 16 bytes less for each stored entry.
Units and results are unchanged, and the conformance tests and the Document memory tests, which pin the new size, hold.

Measured with `bench/document-retained` as above, against the compact entries: a Document over 100,000 lines retains
254.0 MB instead of 271.2 MB on CSV (6.3% less) and 656.4 MB instead of 743.4 MB on Minilang (11.7% less); the trees
alone retain the same, up to the constant offset explained above. This step was not timed; it changes the width of
four fields and the conversions where the library reads and writes them.

Superseded for the engine: the first measurement of the engine's entries, a Settings Document over 100,000 lines with
the same bytes at either width, did not allocate the entries in chunks sized to the allocator. The amendment below
supersedes it.

## Decision and Limits

Adopted, with no setting. The layout is the representation of the library's memo, not a separable optimization
(record 080, criterion 2): there is no second form to choose, and the 32 bytes it saves on each entry cost nothing
else that the measurements show.
The 32-bit positions are adopted the same way: the maximum input makes them the positions' representation, with no
input they cannot hold.

## Correction of 2026-11-30

The retained memory above was measured after one collection. A collection moves the values of a `sync.Pool` to a
victim cache, which stays live until the next collection, so the figures counted the scratch memory that a parser
keeps in a pool for its next parse as memory that the parse retains. The measurement now collects until the pools are
empty (`LiveHeap` of `internal/bench/allocs`, [record 160](160-the-typed-direct-rules-setting.md)). Measured that way
on `46c8cd728`, the tree of a 100,000-line CSV text keeps 110.6 MB instead of 119.2 MB, the tree of the engine's
`settings` grammar 58.0 MB instead of 74.7 MB, and the Minilang tree within 0.1 MB of the figure of one collection,
while a Document keeps 0.2 MB more, which the heap before the parse no longer holds. So the ratios of a CSV Document
to its tree here are about 8% low (2.30 times instead of 2.13 on that tree), the Minilang ratios are not affected, and
the Document figures and their differences between the commits compared here change by that 0.2 MB only. The constant
offset of 24 to 48 KB explained above is the same effect of the heap before the parse.

## Amendment of the Engine Claim

The engine's state VM now keeps its memo entries in the same form as the library: a 104-byte entry with the errors,
the expectations and the key behind one side record, 32-bit positions, and the presence set as a 32-bit
word. The section above, which said the 32-bit positions retain nothing less in the engine, is superseded: with the
entries of the engine allocated in chunks sized to the allocator (geometric, each a size class of the allocator or a whole
number of pages, from 112 bytes to 106,496 bytes), the smaller entries save the bytes that the allocator would round up.
The engine's memory is charged by the bytes its chunks take, so the saving is counted exactly. An entry allocated on its
own (`new(MemoEntry)` in the kept result of a call that is not a growth leader) is not charged through `memoBytes`: only the slab chunks
satisfy charged equals allocated, and the individually allocated entries are outside the accounting.

Measured on the kill cases of the Document memory benchmark (state VM, one edit, 1 MB and 4 MB inputs), retained
bytes per input byte before and after:

| Case | 1 MB before | 1 MB after | 4 MB before | 4 MB after |
|:--|--:|--:|--:|--:|
| json-long-line-edit | 925.5 | 645.1 | 925.1 | 644.7 |
| json-long-line-insert | 926.0 | 645.7 | 925.6 | 645.2 |
| go-long-line-edit | 2394.7 | 1778.0 | 2390.8 | 1773.8 |
| csv-long-line-edit | 204.9 | 177.0 | 204.6 | 176.6 |

Entries per input byte are unchanged (json 5.00, go 11.00, csv 0.50): the change is the size of an entry, not their count.
Total bytes allocated by a one-shot parse of a 1 KB input (state VM, a count, not a timing): json 194,184 to 185,000 (−4.7%),
go 1,385,608 to 1,161,448 (−16.2%), csv 200,968 to 200,856 (−0.1%).

The chunk table and its charge are pinned by `TestMemoChunkIsAllocatedExactly`, which measures the allocator's size of
every chunk size rather than a constant. The budget tests that count the memo's first chunk carry literals that the
new table sets.

## Superseded Layout

[Record 196](196-memo-entries-with-side-records.md) moves the record of a Document's edits and the rare fields of an
entry, in the engine and in the library, behind one pointer to side records. The sizes above are those before it: an
engine entry now takes 72 bytes, and a library entry 72 bytes for nodes and 80 for typed values.
