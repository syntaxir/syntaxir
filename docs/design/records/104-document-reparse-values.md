# 104. Values of Document Reparses

- **Status**: Accepted (2026-12-19: the owner chose that reparses allocate their values on their own, option A of
  the proposal, as a record of its own)
- **Author**: @ornew
- **Date**: 2026-12-19

## Summary

A generated Go Document keeps alive much more than its memo and repetition records hold, and on the Node form the
excess grows with every edit. On a 100,000-line Minilang document with one same-length edit and a reparse per step,
the live heap after a collection grows by about 186 KB per edit, without bound: 3.26 GB after 16,000 edits, against
about 0.5 GB that the same Document holds when no chunk is shared. The typed form stops growing once every edited
statement has been edited once, at 1.99 GB against 0.48 GB.

The cause is chunk allocation. Values come from chunks, and a chunk stays alive while any of its values is
referenced. A Document keeps the values of a reparse that later parses reuse, the elements of repetitions and the
results of rules, in its memo and run records. Those values share chunks with the parts of the reparse that the next
edit replaces: the root list, its kids array, the wrappers and spans above the reused elements. So a reused element
keeps alive the spine of the parse that built it, that spine references the elements it reused from earlier parses,
and their chunks keep the earlier spines. On the Node form this is a chain through every version. On the typed form,
whose spine references copies, it ends once the edited elements are all from parses after the first.

This record allocates each value of a Document parse that reuses an earlier parse's results on its own, outside the
chunks, in the generated Go Node and typed forms. A parse that starts without reusable history (the first parse, and
the first after the history is dropped) keeps the chunks. A chunk then holds only values of a parse that reused
nothing, so it references nothing older than itself, and the chain cannot form. Values, units, errors and limit
decisions do not change. In the typed form the rule covers both the library's arenas and the chunks of the generated
code, which takes a new library API, so the library protocol goes to version 80. On the measured workload the rule
costs 2.0% of the instructions of a Node reparse and 6.0% of a typed one; parses from scratch do not change.

## Motivation

### The Measurement

Probe: the 100,000-line Minilang input of the board (`inputs.MinilangInput(7693, 0)`), a seeded trace of 4,096
same-length edits that each replace one digit of a number in a statement, a reparse after each edit, and the live
heap read after `runtime.GC` at intervals (`GOGC=off`, `GOMAXPROCS=1`). The counts are deterministic.

| Form | After the first parse | After 4,096 edits | After 16,000 edits | Growth |
|:--|--:|--:|--:|:--|
| Node, as today | | | 3.26 GB | 186 KB per edit, linear |
| Node, one node per chunk (prototype) | | | 0.50 GB | none after the first cycle |
| Typed, as today | | 1.99 GB | 1.99 GB | until the trace's sites are all edited |
| Typed, typed slab settings off | | 1.99 GB | 1.99 GB | as today |
| Typed, every arena slice on its own (prototype) | | 0.48 GB | 0.48 GB | none after the first cycle |
| TypeScript Document | 845 MB | 840 MB (300 edits) | | none |

The typed slab settings (`typed-object-slabs`, `typed-list-slabs`) leave this figure as it is: on this workload the
chunks that keep the dropped values are the library's arenas. A reparse of the probe builds at most three values of
each generated type, which the generated chunks allocate on their own anyway (`typed-output-bootstrap`); a reparse
that builds more values of one type puts them in a shared generated chunk, which then retains in the same way
([Testing](#testing)). The TypeScript Document builds its values
as objects and has no chunks, and retains nothing that its memo and runs do not reference.

### Why It Matters

- **Long-lived documents.** An editor keeps a Document open for hours. Growth per edit makes its memory a function of
  the session's length, not of the document.
- **The memory limit does not see it.** `Memory` counts what the Document retains as its memo table, repetition
  records, edits and stacks ([Documents](../../../spec/runtime/documents.md)). The values those hold, and the chunks
  that keep them, are not in the count. A Document under a limit that every parse respects still grows without bound.
- **The typed form is bounded, but by the wrong quantity.** Its excess is one spine per edited site, so it grows with
  the document's size times the number of distinct edit sites, up to the square of the document's size.

## Goals

- What a Document keeps alive between parses is what its memo, run records, edit log and stacks reference, plus at
  most the chunks of one parse per form that reused nothing.
- No observable change: values, positions, errors, compute units, limit decisions and `Memory` decisions stay
  exactly as they are, except as [Memory](#memory) states.
- A cost bounded by the reparse's own allocations, not by the document.

## Non-Goals

- **Parses that are not Document parses.** A `Parse` or `ParseValue` of a parser, a stream, or a fragment parse builds
  values that its result alone keeps; chunks retain only that result's siblings, which die with it.

- **TypeScript.** It has no chunks.
- **The live size of what the memo holds.** The record removes retention beyond the memo; it does not make the memo
  smaller.

## Design

### The Rule

A Document parse **reuses history** when it starts with anything of an earlier parse of the same form that it may
reuse: a non-empty memo table or run records for a Node parse, a typed memo cache for a typed parse. A parse that
reuses history allocates every value it builds on its own. A parse that does not reuse history allocates from chunks,
as every other parse does.

A parse starts without reusable history:

| Situation | Node form | Typed form |
|:--|:--|:--|
| The first parse of a new Document | yes | yes |
| The first parse after `ResetHistory` | yes | yes |
| The first parse after the edit log reached its capacity (65,536 edits since the history was last dropped) | yes | yes |
| The first parse after the retained history alone exceeded `Memory`, which drops it as `ResetHistory` does | yes | yes |
| The first parse after a parse that stopped (a limit, the context, a panic), which drops that form's history | yes | yes |
| The first typed parse of a Document that only Node parses parsed, and the reverse | yes | yes |
| A parse after a parse that ended with a syntax error | no: the failed parse completed and keeps its memo and runs | no |
| A parse after an edit that invalidates every memo entry | no: the run records of the last parse are kept for one resumption | no |

So a parse from scratch happens again without `ResetHistory`: after a stop, after the memory limit drops the
history, after 65,536 edits, and on the other form's first parse. Each such parse builds only fresh values, so its
chunks reference nothing older than the parse. The last row is conservative: such a parse allocates on its own though
it may end up reusing nothing. It is correct either way, and the cost is that of one reparse.

### Why the Rule Bounds Retention

A chunk keeps alive the values in it and what they reference. Under the rule:

1. A chunk holds only values of a parse that reused nothing, so everything its values reference is in chunks of the
   same parse.
2. A value allocated on its own keeps alive only itself and what it references.

So the live heap is what the memo, the runs, the edit log, the stacks and the caller's results reference, plus the
unused slots of the chunks of at most one parse per form that reused nothing and still has a referenced value: the
last parse from scratch. Nothing chains across parses.

### Generated Go, Node Form

The parser gets one field for the parse, `valueShift`, which `Document.Parse` sets to log2 of the node chunk size when
the parse reuses history, before the first value is built. A node or side chunk is then `nodeChunk >> valueShift`
values long, one value, and the pointer, field and value allocators (`Nodes`, `fields`, `values`) allocate each list
on its own. The node allocators that generated code inlines (`NewTerminal`, `NewBranch`, their ordinary forms and
the node builder they share) keep their inlining budget: their refill branch makes the chunk at the shifted size and counts the
chunk, and the bytes of the node chunks are derived from that count where the memory limit reads them, instead of
being added in the branch. Reused values that a parse places at a new position are rebuilt by the same
allocators. A parse without history runs the same code as before.

### Generated Go, Typed Form

Typed values come from two places, and the rule covers both:

1. **The library's arenas** (`TParser`): the sequences, values, fields, memo entries and match cells. Each arena
   gets a mode in which `slice` allocates every slice on its own, set by `TypedDocumentParse` when the typed cache
   exists. The mode leaves the arena with no free room, so every slice reaches the branch that would take a new
   chunk, and only that branch reads the flag: the path of a parse in chunks is unchanged. Memo entries are included: an entry that an edit drops is unlinked, not cleared, so an entry chunk shared
   with a live entry would keep the dropped entry's value alive.
2. **The generated chunks** (`tslabs`): the published values of the parse, one `Chunk` per struct and list type, the
   published string nodes, and the copies of moved values. Later parses reuse these values
   through the memo. `Chunk` gets `OneByOne`, after which `Alloc` and `AllocSlice` allocate on their own, and the
   generated store gets `ReuseHistory`, which calls it on every chunk of the values and of the moved copies.
   `OneByOne` empties the chunk, so its flag too is read only where a chunk would be refilled. The Node form's lists
   follow the same pattern.
   `TypedDocumentParse` takes the store as a `TypedDocumentStore` and calls `ReuseHistory` before the parse
   allocates. The local chunk helpers of the measurement references (typed slab and growth settings turned off)
   follow the same flag.

Generated code calls `OneByOne`, and `TypedDocumentParse` requires `ReuseHistory`, so the library protocol goes to
version 80: a parser generated for it does not build against an older library, and an older parser does not build
against it.

### Memory

`Memory` counts the element count of each buffer a parse takes into use times its element size
([Memory Limit](../../../spec/runtime/parsing.md#memory-limit)). A parse that allocates a value on its own takes a
buffer of one element into use, so its count is the sizes of the values it builds, where a chunked parse counts
whole chunks. A reparse therefore counts at most what it counts today, and less by the unused tail of its last chunks.
The specification already lets counts depend on the generated artifact; they also depend, for a Document, on the
history the parse starts with, which the count of a Document parse already does through the retained bytes. The
sentence "for a given artifact, input and options they are the same on every run, whatever an earlier parse left in
a reused parser" stays true: the history is the Document's, not a reused parser's.

[Documents](../../../spec/runtime/documents.md) gains one normative sentence after the retained-bytes paragraph: a
Document keeps alive no value of an earlier parse that its memo, its repetition records, its kept stacks and the
caller's results do not reference, beyond the storage of the last parse from scratch of each form, `Parse` and
`ParseValue`: each form keeps its own history, so each can hold the chunks of one such parse. The rules of the count
do not change; what a reparse counts follows them and can only shrink, as above.

### Backends

| Backend | Effect |
|:--|:--|
| Generated Go, Node form | Reparses that reuse history allocate values on their own |
| Generated Go, typed form | Same, in the library's arenas and the generated chunks; protocol 80 |
| Reference engine | Reparses that reuse history allocate values on their own, in the second stage ([Reference Engine](#reference-engine)) |
| TypeScript | None: no chunks, and no retention measured |

### Reference Engine

The reference engine's Documents grow the same way. On a 20,000-line Minilang document with same-length edits, the
live heap after a collection:

| Backend | First parse | 500 edits | 1,000 edits | 2,000 edits | 4,000 edits |
|:--|--:|--:|--:|--:|--:|
| Closure | 85.7 MB | 126.0 MB | 166.4 MB | 242.5 MB | 386.1 MB |
| Recursive VM | 86.1 MB | 126.5 MB | 166.8 MB | 243.0 MB | 386.5 MB |
| Iterative VM | 86.3 MB | 126.7 MB | 167.0 MB | 243.2 MB | 386.7 MB |
| Generated Go, Node form | 84.6 MB | 126.1 MB | 166.5 MB | 243.7 MB | 391.9 MB |
| Generated Go, typed form | 106.6 MB | 210.0 MB | 286.9 MB | 379.6 MB | 456.1 MB |

The node and pointer chunks of the engine's parser state hold the subtrees that a reparse copies
beside the values it builds, so the same rule applies there: a Document parse that reuses history allocates every
value on its own. The engine has no library protocol, and its values reach callers as nodes, so the change is
internal to the parser state.

The record is implemented in two stages: first generated Go, with protocol 80, then the reference engine under the
same rule, with engine cases in the long-tier test.

### Relation to Other Records

- **[Record 012](012-typed-values.md) and the chunk growth of typed values (`typed-chunk-growth`).** Geometric chunks
  up to a ratio of 32 stay the allocation of every parse that does not reuse history. The ratio was chosen for parses
  whose values die together; this record takes reparses, whose values do not, out of its scope.
- **`typed-object-slabs` and `typed-list-slabs`.** Unchanged as settings: they select how the values of a parse
  without history are allocated. With either off, the local helpers that replace the library's chunks follow the
  same flag.
- **[Record 091](091-node-value-representation.md).** The node representation and its slabs are unchanged. Side
  records follow the flag like nodes.
- **Stream element boundaries.** The reference engine splits its chunks at stream elements so that delivered elements
  do not chain to the parser's state. A Document cannot use a split: its spine is built after the elements it reuses
  and references them, so a split leaves the spine in a chunk with the last new elements, and the chain goes on through
  them.

## Alternatives Considered

- **Chunks per Document, kept across parses.** A Document-wide allocator would not end the chain: chunks would still
  mix values of different lifetimes.
- **Split chunks at repetition elements**, as streams do. Bounds the waste per element group, but the spine shares a
  chunk with the last group of each parse (above), and every split loses a chunk tail.
- **Copy reused values into the new parse's chunks.** Makes every reparse proportional to the reused size, which is
  what incremental parsing avoids.
- **Exact allocation everywhere.** Costs more allocations on every parse to fix a Document-only retention.
- **Count the retained values in `Memory`.** Makes the limit see the growth but not end it.
- **An amendment of record 091** instead of a record. Possible; the decision is about allocation lifetime across
  parses, which 091 does not address.

## Testing

- **Long tier: bounded live heap.** `TestDocumentLiveHeapBounded` (generated Go, `minilangdoc` and `minilangtdoc`, in
  `pkg/runtime/libgo`) runs four cases on each form. Each is a cycle of edits with a reparse after each edit, and the test reads the live heap after a collection. After one cycle the live heap is at most 1.5 times that
  after the first parse, and three more cycles grow it by at most an eighth.
  - *statement*: a 10,400-line document, 256 edits per cycle, each in a different statement. Its reparses rebuild
    a few values per type, so its retention runs through the Node chunks and the library's arenas.
  - *loop*: a document of 200 functions, 200 edits per cycle, each in the loop of a different function.
  - *alternate*: a document of 20 functions, 400 edits per cycle, in the loops of two functions in turn. A typed
    reparse allocates the first list of statements it builds on its own and takes the function's body and the list
    of the 20 functions from one generated chunk. The body, which later parses reuse until the function is edited
    again, keeps alive the list of the functions of the parse that built it, and through it the other function's body
    of that parse with its chunk: a chain through every parse, through the generated chunks alone.
  - *shift*: the document of *statement*, 256 sites per cycle, each an insertion of a digit before that of a
    statement with a reparse, then its deletion. The other cases edit in place; this one shifts the text after each
    edit, so the reparse moves the values after it (the Node form rebuilds the shifted nodes, the typed form copies
    them into the generated store's chunks of moved values). A copy references only copies of the same move, so
    copies in chunks form no chain, but the functions that later parses keep, each from a different move, would keep
    alive the chunks of those moves with the copies of the rest of the document in them: with the moved copies in
    chunks the typed live heap after one cycle is 6.7 times that after the first parse (371 MB against 55 MB), against
    1.3 times with the rule.

  Before the rule the first four fail:

  | Case | First parse | One cycle | Four cycles |
  |:--|--:|--:|--:|
  | Node, statement | 43.9 MB | 61.3 MB | 106.8 MB |
  | Typed, statement | 55.3 MB | 104.2 MB | 112.6 MB |
  | Node, loop | 12.5 MB | 23.3 MB | 51.1 MB |
  | Typed, loop | 15.4 MB | 47.6 MB | 46.2 MB |
- **Mutants.** `TestDocumentLiveHeapBoundedMutantsFail` builds the library with one part of the rule removed and
  expects the case that part protects to fail: the Node chunks (`statement`, Node form), the library's arenas
  (`statement`, typed form) and `OneByOne` of the generated chunks (`alternate`, typed form). Two more mutants edit the
  generated typed parser: one leaves the chunks of the moved copies out of `ReuseHistory`, the other skips their
  `OneByOne` calls; each fails `shift`, typed form. Each mutant is a source edit applied through a build overlay.
- **The first-parse rule.** `TestDocumentParsesFromChunksOnlyWithoutHistory` and its typed counterpart assert, per row
  of [The Rule](#the-rule), whether the parse allocated from chunks; `TestReusingParsesTakeNoArenaChunk` asserts that an
  arena in the mode allocates exact slices outside its chunks, also after an earlier slice has started a chunk, and
  counts them.
- **Memory counts.** `TestNodeChunksCharged` asserts that every node allocator counts its chunk, and that a parse under
  the flag counts one node's size per node.
- **Parity.** The existing Document parity tests (values, units, errors, limits across the engine and generated Go)
  run unchanged.

## Performance and Results

The implementation against the library before it, on a 20,000-line Minilang document (instructions retired per
operation, garbage collection off, one P; each figure the mean of two runs, whose difference is at most 0.16%). A
plain parse and the first parse of a Document allocate from chunks as before, and the checks of the rule sit only
where a chunk would be taken, so their counts stay within the difference between runs. A reparse, here one edit
and one reparse, pays for the allocations of its values one by one:

| Operation | Before | With the rule | Change |
|:--|--:|--:|--:|
| Node, plain parse | 690.14M | 689.91M | −0.03% |
| Typed, plain parse | 606.07M | 605.65M | −0.07% |
| Node, first Document parse | 1,763.33M | 1,762.76M | −0.03% |
| Typed, first Document parse | 1,711.66M | 1,712.20M | +0.03% |
| Node, Document reparse | 1.853M | 1.891M | +2.0% |
| Typed, Document reparse | 2.121M | 2.249M | +6.0% |

The reparse cost is that of the allocations the rule adds, nothing else. Per reparse the Node form allocates 355
objects instead of 60 and the typed form 1,117 instead of 123, each about 128 instructions, which is the whole
difference on both forms (295 × 128 ≈ 38k, 994 × 128 ≈ 127k). The bytes allocated per reparse fall, from 110 KB to
79 KB on the Node form and from 404 KB to 279 KB on the typed form, since a reparse no longer starts chunks it fills
only in part. A reparse could only allocate fewer objects by building fewer values, which is not a matter of this
record.

The prototype, measured on another workload, the probe of [The Measurement](#the-measurement) (instructions retired
per edit and reparse, garbage collection off, one P, deterministic), showed a smaller reparse cost; the workloads
differ, so the two tables are not compared row by row:

| Form | Chunks | One by one | Change | Allocations per reparse |
|:--|--:|--:|--:|:--|
| Node | 4.091M | 4.104M | +0.3% | 61 → 260 |
| Typed | 5.34M | 5.41M | +1.3% | 125 → 1,160 |

### Bounded Live Heap

The live heap after a collection with the rule, on a 20,000-line Minilang document and a trace of 4,096 same-length
edits at distinct sites, repeated, with a reparse after each edit:

| Form | First parse | 1,000 edits | 2,000 edits | 4,000 edits | 8,000 edits | 16,000 edits |
|:--|--:|--:|--:|--:|--:|--:|
| Node, before the rule | 84.6 MB | 166.5 MB | 243.7 MB | 391.9 MB | | |
| Node | 84.6 MB | 101.5 MB | 110.9 MB | 118.6 MB | 119.0 MB | 119.1 MB |
| Typed, before the rule | 106.6 MB | 286.9 MB | 379.6 MB | 456.1 MB | | |
| Typed | 106.6 MB | 142.1 MB | 151.2 MB | 151.9 MB | 151.7 MB | 151.9 MB |

The live heap still rises while the trace reaches new sites and stops once every site has been edited. What a
Document keeps alive is the storage of the last parse from scratch of each form, whose chunks stay as long as any
value in them is reused, plus one live copy of the values that replace each edited region. Neither depends on the
number of edits.

## Limitations

- A reparse after an edit that invalidates everything allocates on its own though it reuses nothing.
- The typed Document's reparses allocate about 1 MB per edit for its kept kids stack, which is a separate cost of
  the typed form and not changed here.
