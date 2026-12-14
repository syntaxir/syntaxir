# 201. Chunked Parse Storage

- **Status**: Implemented
- **Date**: 2026-12-13
- **Mechanisms**: none (the storage of a parse of the generated Go library:
  [Chunked Parse Storage of Generated Go](../../design/implementation/chunked-parse-storage.md))
- **Flags**: none

## Problem and Mechanism

The target for typed `ParseValue` is that its allocations grow no faster than the logarithm of the input. The owner
decided how it is measured: the doubling ratio at one, two and four times the benchmark input, and an exact count of the
allocations that are not chunks, whose growth has a constant ceiling. A measurement of every allocation site of a cold
parse at the three sizes found four sites that grew with the input:

1. The scratch arenas of the typed parser other than the match cells took fixed chunks of 512 elements, so a parser
   that started without kept chunks allocated one chunk for every 512 nodes, value lists, frames, fields or memo
   entries.
2. A rebind of a variable allocated each node of the environment that it copied on its own: about one allocation per
   rebind: a warm Outline parse allocated 1,831 objects at 1× and 6,768 at 4×.
3. A recovering parse allocated each syntax error, its lists, its text (through `fmt`) and its error or missing value
   on its own: about 4.5 allocations per error.
4. A scratch slice too large for a chunk, such as the value list of a node with many children, was allocated again in
   every parse, also by a pooled parser: about 86 KB per JSON parse.

The fixes are representations of the storage, which have no control: the arenas grow their chunks with the elements
before them by the ratio 32 of the typed value chunks; the environment nodes of rebinds come from chunks of the parse,
one for each node shape; the syntax errors and error values of a batch parse come from chunks of the parse, with their
texts built without formatting; and large scratch slices have the capacity of a power-of-two class and are kept across
parses within the scratch budget. Every chunk is allocated by one function, `newChunk`, so a measurement can tell the
chunks from the other allocations.

## Reproduction

Base 979bbc9cd, candidate the branch head; Go 1.27.1, darwin/arm64. The candidate figures come from

```sh
GOMAXPROCS=1 go run ./bench/typed-allocs
```

which prints, for each workload at one, two and four times its benchmark input, the objects and bytes of a cold
typed `ParseValue` as `internal/bench/allocs` counts them (two collections empty the pools, the collector is off
during the run, the least of three rounds after warm runs), the objects outside the library's chunks (`newChunk`),
and those of a warm parse, the third of three with the collector off, whose pooled parser keeps its scratch, with
the bytes over those of the standard library for JSON and XML. The base figures are the same cold and warm counts
taken at the base revision, which has no `newChunk` to tell the chunks apart. `bench/metrics` reports the rows
`parse-value-allocs`, `parse-value-doubling-allocs`, `parse-value-other-allocs` and `parse-value-other-growth`
from the same counts.

## Results

Objects of a cold typed `ParseValue` at 1×, 2× and 4×, and the ratio of the increments (c(4) − c(2)) / (c(2) − c(1)):

| Workload | Base | Candidate | Base ratio | Candidate ratio |
|:--|--:|--:|--:|--:|
| JSON | 488 / 722 / 1,101 | 460 / 615 / 800 | 1.62 | 1.19 |
| CSV | 409 / 621 / 958 | 374 / 500 / 643 | 1.59 | 1.13 |
| XML | 527 / 799 / 1,250 | 489 / 643 / 819 | 1.66 | 1.14 |
| Arith_OperatorsRule | 362 / 475 / 622 | 362 / 475 / 614 | 1.30 | 1.23 |
| Arith_LeftRec | 493 / 727 / 1,121 | 425 / 530 / 645 | 1.68 | 1.10 |
| Minilang | 982 / 1,661 / 2,965 | 650 / 833 / 1,069 | 1.92 | 1.29 |
| Recovery | 1,620 / 2,907 / 5,425 | 693 / 880 / 1,123 | 1.96 | 1.30 |
| Outline | 1,886 / 3,645 / 7,072 | 248 / 358 / 495 | 1.95 | 1.25 |

The ratios are above 1.0 because the chunks of the inputs at these sizes are still in the transition from their fixed
first sizes to geometric growth, as the owner's decision on the measurement anticipated. The objects other than chunks,
counted exactly, add at most 18 per doubling on every workload (JSON 102 / 110 / 119, Recovery 207 / 221 / 239, the
others between 80 and 185), within the ceiling of 32.

Bytes of a warm typed `ParseValue` over those of the standard library at the benchmark input: JSON 1.063 to 1.024
(`encoding/json` into `any`), XML 0.993 to 0.970 (`encoding/xml` tokens). Without large slices kept, JSON paid
about 86 KB per parse for them.

## Correctness and Tradeoffs

The memory count follows the storage: chunks are counted when taken, large slices by the capacity of their class, and
each count depends only on the parse. The error chunks are taken only by a batch parse: a stream drops reported errors
at its commits and a Document keeps errors in its memo across parses, and a chunk pinned by one kept error would exceed
what they count, so both allocate each error on its own as before. The texts of errors are byte for byte those of
`SyntaxError.Error`. The library protocol advanced to 59 for the new constructors of error and missing values.

A warm parse whose scratch exceeds the 16 MiB that a parser keeps allocates the rest again, so warm counts at four
times the XML, Arith_LeftRec, Minilang and Recovery inputs jump: XML allocates 188 / 266 / 671 objects warm. The cold
counts, which the metric uses, have no such step. The engine takes the nodes of its rebinds from chunks
too: without them, the objects that it allocates for more input on Outline were 1.51 to 2.03 times those of the generated
parser, past the 1.5 bound of `TestEngineAllocations`; with them, 1.05 to 1.11.

## Decision and Limits

Adopted as the storage of the generated Go library. The metric rows bound the doubling ratio by the linear ceiling and
the growth of the other objects by 32 per doubling; the target's doubling ratio of about 1.0 holds only once the
chunks are geometric, past the measured sizes. Revisit the scratch budget if warm parses of inputs of several MiB
matter.
