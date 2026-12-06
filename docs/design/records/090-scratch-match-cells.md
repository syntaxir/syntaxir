# 090. Scratch Match Cells and Published String Nodes

- **Status**: Proposed
- **Author**: @ornew
- **Date**: 2026-12-06

## Summary

A typed `ParseValue` of a generated Go parser builds every string node in a match cell: the node (range and text,
32 bytes) and the parse state that the typed library keeps with it, 40 bytes in all. The cells come from chunks, and
the result points into them. A chunk stays reachable while the result reaches any cell in it. So the result keeps
nearly every cell that the parse built, including the cells of matches that it does not hold, and 8 bytes of parse
state in each cell that it holds. On the language grammars the parse builds 1.4 to 15 times as many cells as the result
holds. A Python input of 256 KiB keeps about 1.7 MB of such dead cells, and a YAML one about 2.9 MB.

This record proposes that match cells become parse scratch, as the typed library's tuple and list nodes already are.
When a match is first handed to the result, the result gets a 32-byte copy of its string node from storage of its
own, and the cell remembers the copy, so a match handed out twice is one value in the result. The result then holds
exactly the string nodes it reaches, at 32 bytes each, whatever made the other cells dead. A prototype keeps the
results and compute units of the base. It reduces the heap that a result keeps by 11 to 52% and the bytes that a
pooled parse allocates by 9 to 54%. It costs one copy for each string node in the result. On the inputs whose
matches nearly all reach the result (JSON, CSV, XML), that copy makes the `Memory` count grow by 8 to 18% and a cold
parse allocate 7 to 19% more. Two questions in [Decisions Needed](#decisions-needed) need the owner.

## Motivation

### Match Cells Today

With the setting `typed-direct-rules` ([A060](../../optimizations/mechanisms/A060-direct-typed-output-construction.md))
a typed entry point builds the values of its rule while it parses. A string node, the value of a literal, a class,
`.` or an `#atomic`, is a cell of the typed library: the node, whether the value is still fresh (its rule may still
set its range), and the index of its named node type. The library takes cells from chunks of at least 256 cells that
grow with the cells before them ([A280](../../optimizations/mechanisms/A280-typed-chunk-growth.md)). A chunk belongs
to one parse, because the result points into it. Handing a string node to the result is a conversion: the
generated converters of the fields, list elements and result, and the library's function for the public form of an
open value. Both return a pointer to the node inside the cell.

Typed objects and lists follow another rule. Struct objects and list backing come from the per-parse chunks of the
generated code ([A250](../../optimizations/mechanisms/A250-typed-object-slabs.md),
[A260](../../optimizations/mechanisms/A260-typed-list-slabs.md)). Those chunks start with values allocated one by one
([A070](../../optimizations/mechanisms/A070-typed-output-bootstrap.md)) and can be turned off. Tuple and list nodes,
which the result never holds as they are, come from scratch arenas. The pooled parser keeps those arenas for the
next parse.

[Record 034](034-typed-output-liveness.md) studied the retention of returned values by their chunks, and
[record 160](../../optimizations/logs/160-the-typed-direct-rules-setting.md) attributed most of the retained-memory
gap between the direct route and the conversion route to match chunks. On `xml`, about 510 KB were dead cells that
live cells of the same chunk kept reachable, and about 250 KB were the parse state of the live cells.

### Measurements

The counts come from current main (`71e07c1d6`, Go 1.27.4, Apple M5 Max). The parsers are generated with the options
of `testdata/grammars/generate.txt`. Their library, imported rather than embedded, reports each chunk, each cell with
the function that made it, each value stored in the typed memo, and each match handed to the result. A walk of the
value that `ParseValue` returns then finds the cells it reaches. The inputs are the language-grammar matrix
(the `.txt` inputs of each grammar and the generated inputs of `json`, `csv` and `xml`, 211 to 262 KB). For the
typed-only grammars and `yaml`, whose inputs are small, each input that parses is also repeated to about 256 KiB.
Inputs that are syntax errors return no value and are left out. The counts are deterministic. The instrumentation and
the commands are on the branch `perf/match-publication-prototype` (commit `9748ddb06`).

| Grammar (inputs that parse) | Cells built | Reached by the result | Dead | Dead held by a memo entry | Dead handed to the result | Dead cells kept by a live chunk |
|:--|--:|--:|--:|--:|--:|--:|
| `json` (2) | 31,110 | 31,110 | 0 | 0 | 0 | 0 |
| `csv` (2) | 30,019 | 30,019 | 0 | 0 | 0 | 0 |
| `xml` (3) | 31,132 | 31,131 | 1 | 0 | 1 | 1 |
| `xml`, `text-captures` off (3) | 40,129 | 31,131 | 8,998 | 0 | 1 | 8,998 (359 KB) |
| `python`, repeated (3) | 178,714 | 52,238 | 126,476 | 52,699 | 0 | 126,476 (5,059 KB) |
| `typescript`, repeated (2) | 136,099 | 97,372 | 38,727 | 19,338 | 3 | 38,727 (1,549 KB) |
| `duckdb`, repeated (2) | 163,962 | 50,656 | 113,306 | 21,488 | 0 | 113,306 (4,532 KB) |
| `cue`, repeated (2) | 246,466 | 113,350 | 133,116 | 3,568 | 1 | 133,116 (5,324 KB) |
| `yaml`, repeated (3) | 356,575 | 23,782 | 332,793 | 5,142 | 2,573 | 218,274 (8,730 KB) |

The other 114,519 dead cells of `yaml` are in chunks that hold no live cell, which the collector frees. Every cell
that the result reaches went through one of the conversions above, on every input.

The table shows four things.

- **XML no longer has the problem that record 160 measured.** The setting `text-captures`
  ([M200](../../optimizations/mechanisms/M200-text-captures.md)) reads the end-tag name as a range. That name was the
  source of every dead cell. With the setting off, the same inputs build 8,998 dead cells of the rule `name` again.
- **The language grammars have it at a larger scale.** The result reaches 7 to 72% of the cells. A dead cell is
  almost never one that was handed to the result: no more than 3 of the 38,727 to 133,116 dead cells of each grammar
  except `yaml` (2,573 of 332,793, under 1%). Those few went into struct objects or lists that the result does not
  reach.
- **The causes are many, and no single analysis removes them.** A memo entry held 1.5 to 50% of the dead cells:
  values of memoized calls that no later use handed to the result. The largest sites show the rest:
  - `ident` of `python` makes 41% of its dead cells. It is memoized, so its callers run the value-reading form even
    where they read no value, such as `identifier = (ident) #atomic`.
  - `plain_node` of `yaml` captures an inline `#atomic` that its action reads only as text. Text captures cover
    calls, not inline groups.
  - `ws` of `cue` and of `duckdb` builds whitespace nodes into rule values that the actions drop.
  - `indentation` of `python` builds captures that the predicates of its callers read only through their lengths.
  - `identifierName` of `typescript` is a mixed site: 65,262 of its cells reach the result and 18,126 do not.
- **The parse state of live cells is the second cost.** It is 8 bytes in every cell that the result reaches: 248 KB
  for `json`, 249 KB for `xml`, 240 KB for `csv` and 778 KB for the two repeated `typescript` inputs.

Small parses have a third cost. Their first chunk is 256 cells (10 KB), whatever the result holds. The eight `cel`
inputs that parse keep eight such chunks (81 KB) for 105 live cells.

Clearing the dead cells of a kept chunk, as record 034's sweep does for objects, frees nothing here. A chunk is one
allocation, so clearing a cell does not release its bytes, and the text of a string node is a substring of the input,
which the result keeps anyway.

## Goals

- The result of a typed parse keeps the string nodes it reaches, at the size of the public string node (32 bytes),
  and nothing of the cells it does not reach, whatever made them dead: backtracking, memo entries, values that
  actions drop, or values built where none is read.
- Results, errors, compute units and expectations stay those of the base on every route, with the direct and the
  conversion route still equal. Identity within a result stays as it is: a match handed to the result twice is one
  pointer there.
- Typed Documents keep their contract: results share storage with the Document and earlier results, and edits move
  values as they do now.
- The `Memory` count stays the storage the parse takes into use by capacity, for parse cells and published nodes
  alike.
- No regression of parse time on the match-heavy typed workloads (`json`, `csv`, `xml`, minilang) beyond the A/A
  spread of a timed window, and lower retained heap and pooled bytes per parse beyond that spread.

## Non-Goals

- Dead struct objects and lists in their slabs (A250, A260). They are the few dead cells handed to the result
  above, and a separate question.
- The parse-time size of a cell. The cell keeps its 40 bytes (below), and making parsing faster through a smaller
  cell is separate work.
- Removing the causes of dead cells one by one (more value-free calls, inline text captures). That work saves
  building cells, and stays useful beside this design, which only stops keeping them.
- The Node route, the engines and TypeScript. TypeScript allocates each value by itself, so it has no chunks.

## Design

### Two Places for a String Node

A **match cell** holds a string node while the parse works on it: its range, its text, whether it is fresh, the index
of its named node type, and a link to its published node, empty until it has one. Match cells are parse scratch. An
ordinary parse takes them from an arena of the typed parser, which the pool keeps for the next parse and which is
cleared for it, as the arenas of tuple and list nodes are.

A **published string node** is what the result holds: the public string node, a range and a text, 32 bytes. It comes
from storage that belongs to the parse's result, the per-parse chunks of the generated code, under the same storage
settings as the struct objects.

**Publication** is the conversion that hands a string node to the result: a field, a list element, the result
itself, or the public form of an open value. The first publication of a cell allocates a published node, copies the
node into it and records the link. A later publication of the same cell returns the same node. So the identity within
a result is that of today: the repeated `yaml` inputs publish 11,845 cells more than once, and each of them is one
value in the result, as now.

Nothing else hands a match to the result: the conversions above are the only functions that turn a typed value into
a public one, and the measurement found every reached cell published. The tests below pin that invariant.

### Ranges

A fresh cell's range may still change until its rule returns. Publication happens in the conversions of actions and
results, after the rules of their values have returned, so the copy sees the final range. None of the measured
parses set a range after the publication. The design still makes the order irrelevant: setting the range of a cell
with a published node sets the node's range too, a check on a path that runs once per rule value.

### Cell Layout

The input limit of every parse is 2^31−1 units, so a position fits in 32 bits. A cell with two 32-bit positions,
the text, the link, the type index and the fresh flag is 40 bytes, the size of today's cell. The prototype keeps
today's 64-bit range and so has 48-byte cells; the figures below say where that matters.

### Storage of Published Nodes

All string node types share one layout, so one chunk owner of the generated code's per-parse chunks serves every
string node type. It follows the storage settings of struct objects. With `typed-object-slabs` on, published nodes come
from slabs that start with the values of `typed-output-bootstrap` and grow under `typed-chunk-growth`. With it off,
as in the `memory` profile, each published node is allocated by itself. The special chunks of match cells, their
growth and the mask that keeps them fixed under `typed-chunk-growth` off go away. A small parse then keeps a few
published nodes instead of a 256-cell chunk.

### Typed Documents

A Document parse does not take a pooled parser. Its memo entries hold cells, which therefore live as long as the
entries that reach them, as tuple and list nodes in memo entries do now. When an edit moves a reused value, the
move copies cells and published nodes as two maps. A moved cell links to the moved copy of its published node. A
published node reached from a moved struct maps to the same moved node. So a node shared by a struct and a memo
entry stays one node after the move, and results keep sharing storage with the Document as the contract states.

### Compute Units

Compute units count no value that a parse builds, and publication is no event of the
[cost](../../../spec/runtime/parsing.md#compute-units), so the units are unchanged, on every backend and setting. The
prototype gives the base's units on the `json`, `csv`, `xml` and `yaml` inputs (the typed-only grammars are generated
without limits and report none).

### Memory

The `Memory` count counts match cells as storage of the typed arenas, by the capacity of the arena's chunks in use,
and published nodes as typed values, by the capacity of their chunks. The specification already lists both kinds and
states that counts depend on the generated artifact, so its text does not change. The count of a parse grows by 32
bytes for each published node, less the unused tail of today's match chunks, because the cells are still built:
publication adds storage and removes none during the parse. With 40-byte cells this is about +995 KB (+15%) for the
`json` input, +961 KB (+18%) for `csv` and +996 KB (+8%) for `xml`. The prototype's 48-byte cells add 8 bytes per
cell more (+18%, +23%, +10%, and +1 to +3% for `yaml`). The arena's first chunk should be no larger than today's first
match chunk, so a small parse counts that chunk as today, and its few published nodes beside it.

### Control

This is a change of the representation of typed values, which is an implementation design under
[record 080](080-optimization-management.md). It gets no setting, no reference control and no mechanism ID, as the
owner decided on 2026-12-04 for data representations, the typed match-cell slab among them, and is described in the
implementation design pages. The existing storage settings keep their meaning and extend to published string nodes
as above. Their pages and records name match chunks today and change with the code.

## Prototype Results

The prototype (`perf/match-publication-prototype`, commit `581187779`) makes cells in an arena of the pooled parser
and copies them into a chunk of published nodes. It keeps that chunk in a package variable, so it is correct for one
parse at a time only, and it does not adapt typed Documents. On every input below its results have the same
content hash as the base, and on the inputs with limits the same compute units.

The heap that one result keeps is measured after collections that empty the pools. Pooled bytes are the mean of ten
parses with the collector off, so the pooled parser keeps its arenas. Cold bytes are one parse after the pools were
emptied. The `Memory` count is the smallest limit under which the parse succeeds. All figures are deterministic up to
the collector's timing and are not timed.

| Grammar | Input | Retained (KB) | Pooled bytes per parse (KB) | Cold bytes (KB) | Allocations per parse | `Memory` count (KB) |
|:--|:--|--:|--:|--:|--:|--:|
| `json` | generated | 2,526 → 2,217 (−12%) | 2,586 → 2,326 (−10%) | 7,503 → 8,904 (+19%) | 206 → 214 | 6,811 → 8,056 (+18%) |
| `csv` | generated | 1,858 → 1,574 (−15%) | 1,941 → 1,689 (−13%) | 5,759 → 7,121 (+24%) | 142 → 150 | 5,219 → 6,422 (+23%) |
| `xml` | generated | 2,717 → 2,424 (−11%) | 2,776 → 2,516 (−9%) | 17,157 → 18,563 (+8%) | 183 → 191 | 12,152 → 13,396 (+10%) |
| `python` | `match.txt` | 5,445 → 3,432 (−37%) | 12,914 → 10,915 (−15%) | 82,302 → 83,392 (+1%) | 308,705 → 308,666 | — |
| `python` | `module.txt` | 6,579 → 4,266 (−35%) | 16,649 → 14,345 (−14%) | 118,140 → 119,036 (+1%) | 331,662 → 331,603 | — |
| `python` | `strings.txt` | 6,409 → 4,813 (−25%) | 10,357 → 8,794 (−15%) | 83,384 → 85,128 (+2%) | 148,899 → 148,885 | — |
| `typescript` | `asi.txt` | 7,990 → 6,730 (−16%) | 8,928 → 7,726 (−13%) | 160,739 → 163,255 (+2%) | 15,540 → 15,539 | — |
| `typescript` | `declarations.txt` | 6,583 → 5,266 (−20%) | 7,403 → 6,136 (−17%) | 96,867 → 99,179 (+2%) | 35,651 → 35,648 | — |
| `duckdb` | `query.txt` | 8,705 → 4,631 (−47%) | 8,837 → 4,787 (−46%) | 146,511 → 148,643 (+1%) | 5,667 → 5,628 | — |
| `duckdb` | `statements.txt` | 6,323 → 5,024 (−21%) | 6,771 → 5,495 (−19%) | 125,589 → 126,914 (+1%) | 10,841 → 10,824 | — |
| `cue` | `expressions.txt` | 11,022 → 7,657 (−31%) | 11,827 → 8,553 (−28%) | 160,395 → 165,124 (+3%) | 7,628 → 7,620 | — |
| `cue` | `strings.txt` | 6,464 → 3,118 (−52%) | 8,014 → 4,691 (−41%) | 41,949 → 43,795 (+4%) | 34,756 → 34,719 | — |
| `yaml` | `document.txt` | 9,222 → 4,593 (−50%) | 17,050 → 12,432 (−27%) | 54,158 → 55,883 (+3%) | 209,613 → 209,544 | 60,583 → 61,882 (+2%) |
| `yaml` | `flow.txt` | 18,932 → 14,138 (−25%) | 55,066 → 50,289 (−9%) | 188,751 → 190,587 (+1%) | 1,131,786 → 1,131,726 | 196,373 → 197,760 (+1%) |
| `yaml` | `scalars.txt` | 1,721 → 1,721 (0%) | 9,009 → 4,137 (−54%) | 32,997 → 34,248 (+4%) | 59,344 → 59,227 | 29,473 → 30,364 (+3%) |

The non-`json`, `csv` and `xml` rows are the matrix inputs repeated to about 256 KiB. Pooled bytes depend on the
pool keeping its parser. With the collector on, a collection that empties the pool between two parses makes the
next parse allocate its arenas again: `csv` then measured 2,232 KB per parse instead of 1,689 KB, more than the
base's 1,941 KB. The base reallocates its match chunks on every parse anyway, so it does not have this effect.

The cold column and the `Memory` count carry the copy: 32 bytes for each published node, plus 8 bytes for each cell
from the prototype's wider range. With 40-byte cells the cold growth of `json`, `csv` and `xml` is about 15, 19 and
7%. Parse time is not measured. The design adds one allocation from a chunk and a 32-byte copy for each published
node, and a link check for each publication.

## Alternatives Considered

- **Keep the chunks as they are.** No cost on the match-heavy inputs. The result keeps 0.8 to 2.9 MB of dead cells
  per 256 KiB input of the language grammars, and 8 bytes of parse state in each of its string nodes.
- **Clear unreachable cells at publication (record 034).** It frees nothing for match cells: a chunk is one
  allocation, and the text of a cell is part of the input.
- **Reuse the cells of discarded matches.** A free list, or rolling the chunk back when an alternative fails and no
  value made since has escaped. It cannot take back the cells that memo entries hold, 1.5 to 50% of the dead cells,
  until the parse ends. A value that an action drops is not known to be dead without tracking every place that
  can hold it: memo entries, capture frames, the trail and the kid stack. The rollback adds a check to every failed
  alternative and to every place a value can escape, and it keeps the 8 bytes of parse state.
- **Shrink the cell to the public string node.** Moving the fresh flag and the type index out of the cell gives
  every node 32 bytes, so the 8 bytes per live cell go away. Every dead cell stays kept. It needs a new model of typed
  values, which would hold a named node type in the dynamic type of a value and the fresh state in the rule that
  builds it. With this design the result's nodes are 32 bytes already, so that change only affects parse speed.
- **Allocate each string node by itself.** No cell is kept by another one, but each match is one more allocation:
  31,110 for the `json` input against 206 today. Here the `memory` profile gets that form for published nodes only,
  through `typed-object-slabs`.
- **Choose the place of each match-building site statically.** Sites whose matches always reach the result would
  build published nodes in place, and the others scratch cells. This saves the copy where it is not needed, but it
  needs an analysis of where values go, and mixed sites such as `identifierName` of `typescript` fit neither class.
  The nodes built in place also need the parse state, so they stay 40 bytes unless the value model changes as in
  the alternative above. It is a possible refinement if the timed window shows a loss on the match-heavy inputs
  (Decision 2).
- **Remove the causes one by one.** Text captures removed the XML case. Inline text captures, value-free forms of
  memoized rules and others would remove more, but the owner rejected memo entries shared between a rule and its
  value-free twin (2026-11-29), because they change units. Dropped tuple parts and memo alternatives remain in any
  case. This work saves building cells, so it complements the design.

## Testing

- The direct and conversion routes of the generated parsers compare as now, on the corpus of the generator tests and
  the language-grammar matrix. Tests also compare pointer identity: a match published twice (a capture read into two
  fields, a memo hit published from two places) is one pointer, and two matches are two pointers.
- A test sets a range after a publication and checks the published node.
- Typed Documents: edits that move reused values keep the identity of nodes shared between structs and memo entries,
  and the results equal those of a parse from scratch. The existing Document comparisons run unchanged.
- Units: the per-setting unit comparison against the engine, unchanged, on the corpus grammars.
- Memory: the count of a parse is the same on every run and does not depend on what a pooled parser did before. A
  pooled parser with an arena of an earlier, larger parse counts only the chunks in use.
- Retention: a test of the deterministic metrics checks that the heap a result keeps on a grammar with dead cells
  (a witness built like the `python` `identifier` case) is at most its published nodes and the unused tail of their
  chunks.
- Concurrency: parses of one parser on many goroutines under the race detector, each result checked against a
  sequential parse.

## Implementation Sequence

1. The typed library: match cells in a scratch arena with 32-bit positions and the link, publication in the library's
   conversions, the range check, the `Memory` count of both kinds, and the removal of the match chunks and their
   mask.
2. The Go printer: the chunk owner of published nodes in the per-parse chunks of the generated code. The generated
   converters pass it to the library's publication. The storage settings apply to it.
3. Typed Documents: moves of cells and published nodes as above.
4. Docs: the implementation design page of typed Go printing, the prose of A250, A280 and M200, and the guide's note
   on retained memory if it names match chunks.
5. Measurement: the deterministic metrics, and a timed window of the typed workloads against the base with the
   criterion of the Goals.

Steps 1 to 3 land together, because publication changes the library and the generated code at once.

## Decisions Needed

### 1. Accept the Copy on Match-Heavy Inputs

Publication adds a 32-byte copy for each string node of the result while the cell still exists. On inputs whose
matches all reach the result, the `Memory` count grows by about 8 to 18% and the bytes of a cold parse by 7 to 19%
(`xml`, `json` and `csv`, with 40-byte cells). The retained heap and the pooled bytes fall on every input.

- **Recommended: adopt it for every profile.** The result holds what it reaches, and nothing else, on every grammar.
  The losses are bounded by 32 bytes per published node, and the gains grow with the share of dead cells: up to half
  the retained heap on the language grammars.
- Adopt it only in the `memory` profile, and keep cells in the result in the others. That needs both forms of the
  library and of the generated code, which the 2026-12-04 decision on representations rules out. It would also
  leave the default with the dead cells.
- Do not adopt it, and remove the causes one by one instead. The memo-held and dropped values stay kept.

### 2. The Rule If the Timed Window Shows a Loss

Parse time is not measured yet. The copy and the arena may cost time on `json`, `csv` and `xml`, where nothing is
dead.

- **Recommended: land the design if retained heap and pooled bytes fall beyond the spread and time stays within it.
  If time is slower beyond the spread on the match-heavy inputs, add the static placement of the alternatives above
  as a follow-up record, rather than giving up the design.**
- Land it whatever the time, since retained memory is the goal of this work.
- Make time within the spread a hard condition with no follow-up, and keep the chunks otherwise.

## Limitations and Open Questions

The prototype is not the design. It keeps 64-bit ranges, holds the chunk of published nodes in a package variable,
and does not adapt typed Documents or regenerate the embedded copy of the library. Its figures support the record,
but they are not the figures of the landing. The time cost is unknown until the timed window. The causes of dead
cells stay, and so does the work of building them. Removing them saves that work and stays worth doing.
