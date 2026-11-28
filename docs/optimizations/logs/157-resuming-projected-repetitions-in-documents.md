# 157. Resuming Projected Repetitions in Documents

- **Status**: Adopted
- **Date**: 2026-11-28
- **Mechanisms**: none; projected repetitions, once E050, are an implementation design ([Projected Repetitions](../../design/implementation/projected-repetitions.md)), with the Document repetition records
- **Flags**: none

The change is adopted on the grounds of the units contract, independent of its timing, which is pending a
measurement window.

## Problem

A Document reparse resumes a long repetition at the element an edit touched and reuses the rest of its recorded
run. A projected repetition, a list that its action reads only as one field of each element, such as
`ss:(-ws s:stmt)* => map($ss, (x) => x.$s)`, was never resumed, while the same repetition written without the
projection was. On the top-level list of a Minilang file the reparse therefore looked up every unchanged element in
the memo, one memo hit each, and counted the calls of those lookups.

A projection is an optimization, so this made the outcome of a reparse depend on an optimization setting. The
compute units are the exact Cost of the grammar as written, the same on every backend and at every optimization
setting ([Compute Units](../../../spec/runtime/parsing.md#compute-units)), and the memo hits and resumed elements
are part of what a Document reports ([Statistics](../../../spec/runtime/documents.md#statistics)). The change is
required by that contract, independent of its timing.

## Mechanism

A projected repetition is now resumed exactly where the repetition as written is ([Document repetition
records](../../design/implementation/document-repetition-records.md)), with the same conditions on its
element (no predicate, no rule with variables, captures of its own) and the same fact of whether its values hold
positions. Its run records the projected value of each element, which the resuming walk gathers for the elements it
reuses; it evaluates the other elements in the one frame that the projected walk shares among its elements. The
engine closure backend, both VMs, generated Go and generated TypeScript resume it.

## Applicability

| Execution profile | Status | Reason |
|:--|:--|:--|
| Engine Documents (closure, recursive VM, iterative VM) | Applied | Projected repetitions with resumable elements |
| Generated Go Node Documents | Applied | Same |
| Generated TypeScript Documents | Applied | Same |
| Ordinary parses, streams, typed Go parses | Not applicable | Only Document parses resume runs |

## Results

Deterministic counts after one one-digit edit of an engine Minilang Document of 2,000 functions, identical on the
closure backend and both VMs:

| Program | Edit | Reparse units | Resumed | Memo hits |
|:--|:--|--:|--:|--:|
| Before, with projections | same length | 8,056 | 0 | 4,029 |
| Before, with projections | length-changing | 8,057 | 0 | 4,029 |
| Before, without projections | same length | 4,058 | 1,999 | 31 |
| Before, without projections | length-changing | 4,059 | 1,999 | 31 |
| After, either setting | same length | 4,058 | 1,999 | 31 |
| After, either setting | length-changing | 4,059 | 1,999 | 31 |

The first parse counts 361,807 units in every row.

Minilang Document of 100,000 lines (7,693 functions), 200 edits, averages per edit, identical on the engine closure
backend and the generated Go Document:

| Edit | Units before | Units after | Memo hits before | Memo hits after | Resumed after |
|:--|--:|--:|--:|--:|--:|
| Same length | 31,157.1 | 15,779.6 | 15,430.4 | 46.0 | 7,692 |
| Length-changing | 31,010.9 | 15,630.1 | 15,435.1 | 50.9 | 7,692 |

The units that remain grow with the length of the list. Compiled without actions, the 2,000-function reparse
counts 52 units instead of 4,058, and the 1,000-function one 52 instead of 2,058: the rest, two units for each
element of the list, is the action of the list rule, which the reparse evaluates again because its result spans
the edit. It visits every element with `map` and builds the list of their values, and both count one unit for each
element ([Compute Units](../../../spec/runtime/parsing.md#compute-units)). The resumed elements count nothing.

## Reproduction

The counts come from the engine's Document statistics and `WithComputeReport`, in tests that compile the grammar
with and without projections. `TestDocumentRunsAcrossProjections` requires, after every parse of a seeded series of
edits, the same statistics and units on every backend as the engine's Document of the program without projections.

(Amended 2026-11-29: a projection is no longer an optimization. The specification defines projected repetitions, and
the calls in their elements outside captures evaluate value-free twins, so a projection changes the units and the
memo hits of a parse ([record 158](158-the-projections-setting.md)). It still does not change which elements a
reparse resumes, which is what this change made true. The test now holds every backend to the closure engine's
Document of the program, and the resumed elements to those of the program without projections.)

## Timing

Pending a measurement window.
