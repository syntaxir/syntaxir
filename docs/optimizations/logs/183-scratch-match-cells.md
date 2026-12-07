# 183. Scratch Match Cells

- **Status**: Implemented
- **Date**: 2026-12-07

## Problem and Mechanism

A typed Go parse kept its match cells in chunks of the library, and every string node of the result was a cell of
those chunks. A result that held one string node therefore kept the whole chunk, with the cells of every match that
the parse built and dropped beside it, and each node carried 8 bytes of parse state.
[Record 090](../../design/records/090-scratch-match-cells.md) measured 0.8 to 2.9 MB of such dead cells per 256 KiB
input of the language grammars.

The cells are now scratch of the parser, in an arena that a pooled parser keeps from one parse to the next, and the
result holds a 32-byte copy of each cell it receives, made on the first publication from the per-parse chunks of the
generated code and linked from the cell, so a match published twice is one node. The design is the implementation
design [Scratch Match Cells](../../design/implementation/scratch-match-cells.md). It is a representation of typed
values and has no control: this log compares it with the commit before it.

## Reproduction

```sh
go test -run 'TestMatchPublicationIdentity|TestMatchRangeAfterPublication|TestDeadMatchCellsUnreachable|TestMatchCellsInArena|TestMatchCellsFirstChunk|TestTypedMove' ./pkg/runtime/libgo
go test -race -run 'TestTypedParsesConcurrent|TestTypedResultsOutliveTheParser' ./pkg/runtime/libgo
go test -run 'TestGeneratedMatchCellsScratch|TestTypedChunkGrowthControl|TestGeneratedTypedOutputRetentionFixture' ./internal/backend/codegen/golang/print
```

The first set checks that a cell publishes once and as a copy, that a range set after the publication reaches the
published node in a batch parse and on the moved copy of a Document parse, that the arena chunk of the cells is
collected while the published nodes stay reachable, and that the cells count as arena storage from a first chunk of 256
cells, whatever an earlier parse of a pooled parser used. The race run parses JSON, XML and CSV on eight goroutines at
once and compares each result with a parse alone; it also checks every string node of a result against its range of the
input, and a deep copy of the result against the result after the parser has parsed other inputs, which a library whose
published nodes were the cells themselves fails. The second set builds a typed parser under every storage setting, in
direct construction and in conversion. On a grammar whose memo entries hold the cell of a word for an alternative that
fails after it, as the `python` grammar does for its identifiers, it checks that a result holding one string node of a
parse of 2^17 such cells keeps at most 64 KB, that a match published into two fields is one node, and that the match
that a call stores in the memo and the memo hit of a later call at its position, published into two fields, are one
node.

## Results

The generated parsers of the corpus and of the benchmark workloads give the same results as before, and the same
compute units on the inputs with limits; the comparisons of the typed routes with the engine, the Document
comparisons and the unit comparisons run unchanged. Parses of one typed parser on many goroutines, under the race
detector, give the results of the same parses run alone.

The deterministic figures below compare the commit before with this one on the typed `ParseValue` of the benchmark
parsers, on inputs of the benchmark generators (`JSONInput(256 KiB)`, `CSVInput(4000)`, `XMLInput(256 KiB)`) and a
21-byte JSON document. Retained is the live heap that the result keeps after collections that empty the parser pools.
Allocations are those of a parse after such collections, so the parse finds no pooled parser and allocates its arena
chunks too, the least of seven counts with the collector off. Memory is the least `Memory` limit that the parse passes.
They were taken with `LiveHeap`, `Least` and `Count` of `internal/bench/allocs`. Each figure was the same in two runs, but for retained bytes, which varied by under 100 bytes.

| Input | Retained before | Retained after | Allocations before | Allocations after | Allocated bytes before | Allocated bytes after | Memory before | Memory after |
|:--|--:|--:|--:|--:|--:|--:|--:|--:|
| JSON | 2,499,520 | 2,239,472 (−10.4%) | 381 | 472 | 7,487,640 | 8,593,216 (+14.8%) | 6,811,984 | 7,825,136 (+14.9%) |
| CSV | 1,447,152 | 1,270,608 (−12.2%) | 262 | 343 | 4,620,872 | 5,461,744 (+18.2%) | 4,172,396 | 4,940,588 (+18.4%) |
| XML | 2,717,720 | 2,457,720 (−9.6%) | 430 | 521 | 17,152,056 | 18,257,664 (+6.4%) | 12,152,212 | 13,165,364 (+8.3%) |
| JSON, 21 bytes | 11,080 | 552 (−95%) | 25 | 30 | 74,928 | 75,528 | 64,456 | 64,808 |

The result keeps the published nodes instead of the chunks of cells: 260 KB less on the 256 KiB inputs, which have
few dead cells, and a few published nodes instead of a 256-cell chunk on the small document. The `Memory` count and the
bytes of a parse without a pooled parser grow by the published nodes, about 32 bytes each, as record 090 estimated
(+15%, +18% and +8%). The allocations of such a parse grow by the chunks of published nodes, which start small; with a
pooled parser, whose arena of cells needs no allocation, a memory profile of ten JSON parses counts 216 allocations per
parse against 209 before. Parse time is not measured here.

The forms of the generated code that print local chunk helpers instead of the library's, the measurement references
of the storage settings, count no typed value toward `Memory`, as before; their published nodes follow that rule, and
the cells are still counted as arena storage, as the match chunks were. On the JSON input their count is 5,746,312
bytes with `typed-object-slabs` off, as before, and with `typed-chunk-growth` off, against 5,728,072 before, where the
fixed 256-cell match chunks left a smaller unused tail than the growing chunks of the arena.
