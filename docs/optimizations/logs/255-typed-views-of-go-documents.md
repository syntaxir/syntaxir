# 255. Typed Views of Go Documents

- **Status**: Implemented
- **Date**: 2026-12-30
- **Mechanisms**: [R230](../mechanisms/R230-shifted-document-values.md)
- **Controls**: none; the baseline is the revision before the change

## Problem and Mechanism

A generated Go Document kept two memos when it was generated with `-types`: one of nodes, whose reused values a
shift places at their new positions ([188](188-shifted-document-values.md)), and one of typed values. A typed value
is a plain Go struct with its range in it, and the caller owns it, so `Document.ParseValue` moved or copied every
typed value that it reused behind a length-changing edit. The work of an edit grew with the text after it.

`Document.ParseValue` now runs `Document.Parse` and returns a typed view of the root: a small value that holds the
`Node` and reads each field from it when it is called ([record 082](../../design/records/082-relative-positions-of-reused-values.md),
Decision 3). The typed memo of a Document, its runs, moves and copies are removed, and a Document keeps the one memo of
nodes. `MaterializeValue` returns the plain typed value for a caller that needs it, at the cost of the value's size.

`MaterializeValue` converts nested values on the stack to a depth of 256 and leaves deeper ones for a loop. A
converter that recursed over the whole value took about 110 bytes of stack per level of a left-recursive
expression, so a text of some 10 MB would have ended the process at the default limit of the goroutine stack.

## Applicability

| Execution profile | Applied / Partial / Not applied / Not applicable | Reason |
|:--|:--|:--|
| Generated Go Documents with typed values | Applied | Every `Document.ParseValue` |
| Generated Go, `ParseValue` and `ParseRuleValue` without a Document | Not applied | They build plain typed values; the generated code of the parsers of the bench changes only in the protocol constant. A parser whose join has the member `node[_]` now gives its nodes as `*TNode[any]`, as the specification says; one that converts nodes to typed values remembers each once per form |
| Generated Go Node Documents | Not applicable | They return nodes |
| Generated TypeScript Documents | Not applied | Stage 4 of record 082 |
| Engine and VMs | Not applicable | They have no static types |

## Reproduction

Baseline `937ba3915`; candidate `d4dc1c36d`. Go 1.27.1, Apple M5 Max, darwin/arm64. Raw outputs are kept outside the
repository.

- Instructions and allocations per edit: `BenchmarkDocumentEdit` in `bench`, each row at 8 and at 72 edits with
  `GOMAXPROCS=1` and `GOGC=off`; the difference of the retired instructions over 64 edits.
- Ordinary parses: `go run ./bench/value-instructions` at both revisions.
- `MaterializeValue`: the difference of the retired instructions of processes that call it once and five times, with
  `GOMAXPROCS=1` and `GOGC=off`, before and after the revision that gave each form its map.

## Results

An edit of one digit with its reparse, 100,000 lines. Instructions are the mean of two runs:

| Document, edit | Instructions, before | After | Bytes allocated, before | After | Allocations, before | After |
|:--|--:|--:|--:|--:|--:|--:|
| Typed Minilang, length-changing | 298.7 M | 4.04 M | 32.6 MB | 0.52 MB | 297,420 | 1,621 |
| Typed Minilang, same length | 4.24 M | 3.01 M | 0.94 MB | 0.20 MB | 168 | 80 |
| Node Minilang, length-changing | 4.44 M | 4.35 M | 0.52 MB | 0.52 MB | 1,621 | 1,621 |
| Node CSV, length-changing | 38.8 M | 38.6 M | 2.05 MB | 2.05 MB | 20,039 | 20,039 |

Two runs of one binary differ by up to 11% in the rows of about 4 M instructions, so the Node rows are level, and a
length-changing typed edit costs what a Node edit costs.

What a Document of typed Minilang of 100,000 lines keeps, and the least `Memory` limit that lets a parse of a text of
400 functions through:

| | Before | After |
|:--|--:|--:|
| Heap after `ParseValue` | 415 MB | 365 MB |
| After 256 edits more | 444 MB | 370 MB |
| Heap after `ParseValue` and `Parse` | 883 MB | 370 MB |
| After 256 edits more | 888 MB | 371 MB |
| Least `Memory` of a first `ParseValue` | 21.5 MB | 18.0 MB |
| Least `Memory` of `ParseValue` after `Parse`, `ParseValue` and an edit | 33.9 MB | 15.7 MB |

Change of the instructions of `ParseValue` from scratch, without a Document:

| Workload | Limits, code points | Limits, bytes | No limits, code points | No limits, bytes |
|:--|--:|--:|--:|--:|
| JSON | −0.1% | −0.1% | 0.0% | +0.1% |
| CSV | +0.1% | −0.1% | −0.1% | no result |
| XML | 0.0% | −0.2% | 0.0% | −0.3% |
| calc | −0.1% | −0.1% | 0.0% | −0.1% |
| calc, left-recursive | −5.3% | −5.3% | −1.4% | −1.4% |
| Minilang | −2.3% | −2.3% | −0.7% | −0.7% |

The generated code of these parsers is the same but for the protocol constant, so the reductions on Minilang and the
left-recursive grammar come from the shared library, whose typed calls no longer serve a Document. One cell has no
result: two counts of that parse differ by 0.92%, over the 0.5% that the tool accepts.

`MaterializeValue` of Minilang of 100,000 lines takes 1,178 M instructions and allocates 162 MB. It remembers each
node once per form in which a field holds it, so that two fields never get two values for one node; with one map for
all forms, which did not give that, it took 1,081 M and 141 MB.

## Correctness and Tradeoffs

After every edit of seeded traces, the view of a Document is compared with the typed parse of the edited text from
scratch: every field, list, text, range and identity (`viewcheck`), on the grammars of the bench and of the Document
sessions. Views that a caller keeps read the same values and positions after later edits and parses.
`TestGeneratedTypedDocumentMaterializeDeep` materializes values of up to 300,000 levels on a stack of 1 MiB, for
right-recursive values at and past the default nesting limit, left-recursive ones, nodes of a recursive named type and
values without a static type; with a converter that recurses it fails with a stack overflow.

The API changes: `Document.ParseValue` returns a view, not a pointer to a struct, and `MaterializeValue` replaces
`CloneValue`. A caller that materializes the whole result after every edit pays for its size each time.

## Decision and Limits

Adopted as the only form of typed Documents. The counts above are not times.
