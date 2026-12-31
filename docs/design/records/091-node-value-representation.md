# 091. Node Value Representation

- **Status**: Accepted
- **Author**: @ornew
- **Date**: 2026-12-10

## Summary

Every node that the engines and the generated Go Node parsers build is a `valueimpl.Data` of 104 bytes on a 64-bit
build. It has room for every kind of payload at once: a string (16 bytes), a slice of elements (24), a slice of fields
(24) and a boxed value (16). A node holds one of them, except a node that also carries captures. The shape of a node,
which its kind and terminal flag fix, says which one. On the largest JSON input of the scaling workloads, nodes are 47%
of the 622 MB that a parse allocates. The parse builds about as many values as `encoding/json` does, which allocates
102 MB. The difference is bytes per node, not the number of nodes.

This record proposes one payload slot shared by the shapes, with a side record for a node that has both a payload and
captures, the form of the payload kept in the flags byte, and field lists that keep values only when the kind's identity
includes the names in the order they were written. A node is then 32 bytes, a node with captures 56, and a struct field
16 bytes instead of 32. On the JSON input, an estimate from the measured counts puts the saving at most at about 230 MB
of the bytes a parse allocates (37%) and 47% of the heap that the result keeps. `value.Node` keeps its methods and what
they return. The `Memory` count of a parse goes down with the bytes, so a parse that a memory limit stops today can
finish. The representation is internal: the library protocol of the generated Go parsers changes and those parsers
are regenerated.

## Motivation

### Nodes Today

The value implementation package (`valueimpl`) defines the node:

| Field | Bytes | Holds |
|:--|--:|:--|
| `Kind *Kind` | 8 | The interned pair of type and rule names, and the base that fixes the shape |
| `Start, End int32` | 8 | The range, in the position unit of the parse |
| `Text string` | 16 | The value of a string node |
| `children []*N` | 24 | The elements of a tuple or list; nil when the list is chunked |
| `Fields Fields` | 24 | The fields of a struct, the message of an error value, the captures of a node |
| `Fresh, Terminal, Labeled, chunked bool` | 4 | Flags, followed by 4 bytes of padding |
| `Box any` | 16 | The value of a box node, or the tree of a chunked list |

The shape is a function of the kind and the terminal flag: a terminal whose kind has no reserved base is a string. Each
shape reads one payload: string nodes `Text`; tuples, lists and their values the elements or, when chunked, `Box`;
structs and error values `Fields`; boxes `Box`.

Captures are the second payload. When a rule with captures ends, the parser attaches them to its fresh value as
fields, whether or not the caller asked for source information, and then sets `Labeled` to say whether they are
public. The same happens to the node of an Operators Rule. An action reads a capture of a node through these fields
without source information. So a tuple, list or string node can hold its own payload and fields at once. A struct
that receives captures merges their names into its own fields.

The parser state allocates nodes from slabs of 256, element slices from slabs of 1,024 pointers, and field lists from
slabs of 256 entries. `NodeField` is a name and a value, 32 bytes. The kinds are interned in one table of the process,
keyed by the type and rule names, and shared by every grammar loaded in it.

### Measurements

Untimed runs in the shared class, `GOGC=100` without a memory limit (the board's method), on the recursive VM. The
JSON and Go inputs are the largest rungs of the scaling workloads. The XML, calculator and minilang inputs are those of
the benchmark suite at larger sizes, chosen because their grammars capture. "Allocated" is `TotalAlloc` over one parse,
the first of its program for the last three. "Live" is the heap after a GC with the result held.

| Measure | JSON | Go | XML | Calculator | Minilang |
|:--|--:|--:|--:|--:|--:|
| Input bytes | 16,776,958 | 2,096,912 | 4,194,397 | 1,335,537 | 897,832 |
| Bytes allocated | 610–622 MB | 531–675 MB | 344 MB | 108 MB | 135 MB |
| Live heap with the result | 489 MB | 241 MB | — | — | — |
| Nodes the result reaches | 2,807,571 | 537,037 | 1,008,106 | 649,500 | 261,002 |
| String nodes | 1,539,589 | 205,337 | 494,706 | 424,750 | 141,000 |
| Tuples, lists and their values | 241,521 | 120,044 | 314,554 | 0 | 27,001 |
| Structs (fields) | 1,026,461 (1,811,401) | 211,656 (483,333) | 198,846 (554,972) | 224,750 (649,499) | 93,001 (198,001) |
| Boxes, chunked lists | 0 | 0 | 0 | 0 | 0 |
| Non-struct nodes in the result with captures | 0 | 0 | 0 | 0 | 0 |
| String texts equal to the input between their byte offsets | all | all | all | all | all |
| `encoding/json` into `any`, same input | 102 MB in 2,789,237 objects | — | — | — | — |

Go's bytes vary between 531 and 675 MB with how much of the memo table an earlier parse left. The counts cover the
nodes the result reaches. Nodes with captures that an action reads and drops are not counted: the counter of
[Testing](#testing) adds them.

By allocation site on JSON (an alloc_space profile, share of the parse's bytes): nodes 44–49%, the up-front decode of
the input into code points and offsets 28–32%, field lists 8–9%, the first-call bitmap of the memo 4%, element slices
3–4%, captures 1.5%. The nodes that a parse allocates are within the sampling error of the nodes that the result
reaches, so the slabs waste almost nothing: at most the unused tail of the last slab, 26 KB.

On a fresh process, one parse of the JSON input with GC on spends 52% of its CPU profile in the allocation of nodes,
mostly the page faults of the first write to new slabs, and 21% in `madvise`. Warm runs spend 10% and 10%. A warm
parse and a fresh one take about the same time, so this cost is paid by a single parse in a program, not only by a
benchmark loop. Time is not claimed here: these were untimed runs.

The decode of the input is the subject of [record 088](088-utf8-input-in-place.md), which removes it for the engines
in its own stage. This record is about the nodes and the field lists.

## Goals

- **Smaller nodes.** A node holds the payload of its shape and nothing else, and a node with captures holds them in a
  side record.
- **Smaller struct fields** where the kind's identity fixes the names and their order.
- **No change to values that a program can observe** through `value.Node`: the methods return the same results,
  `Fields` yields the same names in the same order, `Clone`, JSON and `String` produce the same output.
- **The same results and compute units** on every backend.
- **A lower `Memory` count**, which is observable. `Memory` counts storage by its size, so the count of a parse goes
  down with the bytes the nodes take, and a parse that `LimitMemory` stops today at a given limit can finish after
  the change. This follows the rule that the count follows `Sizeof` and capacity.
- **One representation** for the engines and the generated Go Node parsers, as today.

## Non-Goals

- **The decode of the input.** Record 088 removes it.
- **Typed Go and TypeScript values.** Typed Go builds its own structs, and the TypeScript parsers their own objects,
  which TypeScript counts by its own model. Neither uses `valueimpl.Data`.
- **Fewer nodes.** The count matches `encoding/json`. Spanless values and the first-call bitmap are separate levers.
- **Dropping ranges.** Ranges stay in every node. Removing them is the 24-byte follow-up in
  [Interaction with Other Records](#interaction-with-other-records).
- **A new public API.** `value.Node` keeps its methods.

## Design

### Payload Slot

The node gets one payload of two words in place of `Text`, `children`, `Fields` and `Box`:

```go
type Data[N any] struct {
	p          unsafe.Pointer // the payload: see the table below
	kind       *Kind          // the interned kind, as today
	n          uint32         // the length of the payload
	Start, End int32
	spare      uint16 // the capacity of a field array beyond n
	flags      Flags  // Fresh, Terminal, Labeled, the form of the payload, side
}
```

That is 8 + 8 + 4 + 8 + 2 + 1 bytes, 32 after alignment, and nodes stay in slabs of 256. The pointers come first so
that no padding falls between the 4-byte fields.

The flags byte holds the three flags in bits 0 to 2, the form of the payload in bits 3 to 5, and `side` in bit 6. The
form says what `p` and `n` hold:

| Form | `p` | `n` |
|:--|:--|:--|
| none | nil | 0 |
| text | `unsafe.StringData(text)` | `len(text)` |
| elements (flat) | the first element | the number of elements |
| chunked | `*Chunked[N]` | the number of elements |
| fields | the first entry of the field array | the number of fields |
| box | `*any`, a cell that holds a non-nil value | 0 |
| target, a shift object | the stored node it targets | 0 |

With `side`, `p` points to a side record, which holds the payload of the form and the fields
([Captures](#captures)). Every reader of the payload decides by the form alone, never by the kind or the shape: the
kind is rewritten after a node is built, the payload is not ([Form](#form)).

**Zero length.** A text or elements of length 0 read as no payload: the readers return the empty value of the shape,
whatever `p` holds, and the setters store no payload for them. `p` is never a pointer one past the end of an array,
as Go's slicing and `unsafe.StringData` never make one. Stage 1 pins that no reader tells a nil element slice from an
empty one, which the parser state uses both of today.

**Text length.** `n` is 32 bits, and the text of a string node is at most 2^32−1 bytes. The text of a string node is
always text of the input, which the input limit keeps at most 2^31−1 bytes, or text that a node-building helper sets
outside a parse. A string that an action builds is a value, held in a box or a field, never the text of a string node,
and an error value keeps its message in a field. So no parse can build a longer text, and no form holds one: the
setter of the text panics past 2^32−1 bytes, and the helpers say so. The form code 6 stays unused. `n` also counts
the elements of a list and the values of a values-only struct; their setters panic past 2^32−1 the same way, and so do
the constructors that the generated parsers call for every string and list they build. An action can build a list
longer than its input, so the bound is checked where the count is stored, not argued from the input limit. The panic
value is the refused length as an integer, which keeps the check small enough for the library's node builders to stay
inlinable; a test pins them inlinable.

**Boxes.** A box that holds nil is not a box today (`IsBox` needs a non-nil value). The setter keeps that: a nil value
sets no cell and leaves the node without a box. The measured workloads build no box, so the one allocation for the
cell costs them nothing.

**Collector.** `p` is an `unsafe.Pointer`. The collector traces it to whichever object it points into, as it does
for slices and strings today, and interior pointers into slabs and into the input keep those alive as now. Stage 2
runs its tests under `-race` and `-d=checkptr`.

### Captures

A node that has both a payload and captures sets `side`, and `p` points to a side record:

```go
type Side struct {
	p      unsafe.Pointer // the node's own payload, in the form of the node's flags
	fields unsafe.Pointer // the fields
	fn     uint32         // the number of fields
	fcap   uint32         // the capacity of the field array
}
```

The length of the payload stays in the node. The record is 24 bytes and comes from a slab of its own, so a captured
node is 32 + 24 = 56 bytes plus its field array, against 104 plus the same array today. Attaching captures to a node
with a payload moves its payload into a new side record. A node without a payload, a struct or error value, keeps its
fields, captures included, as its payload in the fields form, as today, and needs no side record. A side record is
never changed once a node points to it, because a copy of the node's data shares it: a setter that changes the
payload or the fields makes a new one. `side` means "has a payload and fields"; `Labeled` keeps its meaning, whether
the captures are public.

### Field Lists

`SetField` appends to a field list by name, or overwrites a field of that name. Generated parsers call it at hundreds
of sites, through the library. The parser allocates a list with the size its action declares. Attaching captures then
appends beyond that size. The slot has no capacity, so the rule is that the setter reallocates whenever the list grows:
to the declared size when an action starts a struct, and by the number of captures at once when captures are attached.
Appending one field at a time beyond the declared size reallocates each time. That case does not occur in the measured
workloads, and a counter shows it if it does; `Memory` counts each new list by its capacity.

The node keeps the capacity of its field array beyond its length in `spare`, and a side record in `fcap`, so a list
that a parser allocated with room for its fields is appended to in place, as its slice was before. `spare` is 16 bits
and saturates at 65535: a list that has used that much room grows by reallocating, which the counter and `Memory` count, even if
its array has room left. The readers return the fields with no room beyond their length, and a list that grows goes
back through the setters.

### Values-Only Fields

A struct's fields are pairs of a name and a value. When the names and the order in which they were written are known,
the names can live outside the node, and the node keeps a 16-byte value per field.

The kinds are interned in one table for the whole process, so a layout cannot be attached to a kind. Two grammars that
both declare a struct `Foo` with different field orders would share it. Instead, the layout becomes part of the kind's
identity: the kinds are interned by the triple of the type name, the rule name and an interned list of field names
(keyed by each name with its length before it, so no two lists share a key, and the loader rejects a layout name with a
NUL byte, as no grammar name has one), and a
kind with a layout is a different kind from the one of the same names without one. The node reaches the layout
through its kind pointer, as it reaches its names. `Type()` and `Rule()` return the same strings for both kinds, and code
that compares kinds of user types compares those names. Stage 4 checks this in the places that compare kinds by
pointer today. One of them decides memo hits: the comparison of node values that context equality makes in the memo,
in the parser state and in the library, requires equal kinds today. With layouts in the identity, a values-only node
and the same value converted to pairs have different kinds, so a context that is equal today would no longer be, and
memo hits would change. That comparison compares the type and rule names, and the field names and values in their
written order, not the kind pointer; a test pins equal memo hit counts, not only equal results, against the base
revision. The reserved kinds have no layout and stay what they are.

The setter keeps the rule correct without a proof from the compiler. A values-only node holds a prefix of its layout.
Writing the next name of the layout appends a value. Writing a name already written overwrites its value in place.
Writing any other name converts the node to pairs, in the order written so far, and switches its kind to the
kind of the same names without a layout. That covers captures merged into a struct, conditional writes and writes out
of order. `Fields()` therefore yields the names in the order they were written in either form, and a field never
written is never yielded, as today. A field written as nil is kept and yielded, as today. The setters report a
conversion to the parser state and the library, which count the pair list it allocates in `Memory` by its size and
count the conversion per parse, as they count a list that grows.

The compiler chooses a layout for a struct literal: its fields in the order the literal writes them. The choice
decides only how often nodes stay values-only, not what they hold. Stage 4 reports, over the grammar corpus, how many
struct constructions stay values-only, before it is adopted.

### Form

The node keeps its kind as the pointer to the interned kind, as today, so `Type()`, `Rule()` and the comparisons of
reserved kinds (`k == MatchKind`) do not change. The readers of the payload do not read the kind: they read the form
in the flags byte, which the setters of the payload write. The kind and the terminal flag are rewritten after building:
a rule's result takes the rule's named kind in the parser state, its Operators Rule and the library, and the library
converts kinds to their base kinds. What the slot holds does not change with them, so the form is a fact about the
payload, not about the kind, and no setter of the kind or the flag touches it. The shape is still computed from the
kind and the terminal flag where it is asked for (`Shape()`), and the setters that accept a payload only for some
shapes, a chunked list for a list, check it there. Generated parsers build nodes through library constructors instead of
`Data{Kind: …}` literals, as stage 1 made them.

### Text and Ranges

On all five measured grammars, the text of every string node in the result is the input between the node's byte
offsets. So text could be derived from a range in bytes and a handle on the source. [Record 088's lazy
positions](#interaction-with-other-records) keep byte offsets in nodes until publication. With the shared slot,
deriving the text saves nothing, because `p` and `n` hold the text in the 12 bytes that a source handle and a length
would take. It pays only together with element slices that shrink to an offset and a length, which
[Alternatives Considered](#alternatives-considered) prices. This record keeps the text in the slot.

### Memory Accounting

`Memory` counts the storage a parse takes into use, by its size
([Memory Limit](../../../spec/runtime/parsing.md#memory-limit), record 066). The parser state counts a node and a field
entry by their sizes in Go, so those counts follow the new sizes. The side records and box cells
are new storage. The parser state and the library allocate side records from slabs, which `Memory` counts per slab,
and count a box cell when they box a value, the pair list of a struct converted from values to pairs by its size, and
the new list of a field list or a list of values that grows by reallocating by its capacity, as `Memory` counts
working stacks. Each parse counts the side records, the box cells, the field lists that grow by reallocating, the
conversions and the bytes of those lists, and a process-wide hook of the parser state and of the library reports them
for the tests. The rest of a parse's `Memory` depends on the backend, as the specification allows, so the tests compare
these counts rather than the whole figure. TypeScript counts by its own model and does not change.

(Amended 2027-01-01: the record first had generated Go count the same as the engine in every setting.) The tests of
the engines and of generated Go with budget controls pin these counts for each input:

- Every engine backend counts the same, and so does generated Go without `rule-ends`.
- Generated Go with `rule-ends`, the default, counts the same box cells, grown field lists, conversions and bytes of
  those lists, and the same side records for a grammar without an Operators Rule. For one with such a rule it counts at
  most as many: its function for a line of the rule does not build the value of an operator that the action of the line
  does not read
  ([record 101](101-per-rule-printed-node-constructors.md#operator-lines)). The engine builds that value and attaches
  the captures of the operator to it, which takes a side record.

`Memory` counts what a parse holds, so a value that is not built is not counted. The results, the errors and the
compute units do not depend on it.

The count of a parse goes down by the bytes the nodes and fields no longer take, so a parse that `LimitMemory` stops
today at a given limit can finish. That is the intended consequence of counting by size. The tests that pin `Memory`
figures are re-pinned with their generators or update flags. No figure in the specification depends on the node size.

### Compute Units

Unchanged. Units count logical events (record 076): building a value of n elements costs what it costs today, whatever
the bytes.

### Backends

| Backend | Effect |
|:--|:--|
| Closure, recursive VM, iterative VM | Build nodes through the parser state and `valueimpl`; follow the representation |
| Generated Go Node parsers | The library reads and writes the node through accessors and constructors instead of fields. The library protocol version changes, so a parser generated against the old one does not build against the new core |
| Typed Go | Not affected: typed values are structs of the generated parser |
| TypeScript | Not affected: the runtime builds its own objects and counts its own memory |
| Documents | Ranges and the shifts of reused values are unchanged. The in-place writes of field values that Documents make stay valid in both field forms. A Document's snapshot reads `Box`, which moves to the accessor |

### Compatibility

- **`value.Node`** keeps every method and its results.
- **`valueimpl`** is not a stable API ([releasing](../../releasing.md)): it is judged by the library protocol version.
  Its exported fields become accessors, the representation golden changes, and the protocol constant is replaced by
  the next one.
- **Regeneration.** Everything that embeds or imports the library is regenerated with the protocol change, in the
  same change: the committed generated parsers of the benchmarks, the self-hosted grammar parser and the
  specification's internal parsers, the embedded library copy of the generator, and the alpha-parsers and bench
  repositories. Both `sxir gen` library modes, embedded and `-lib import`, are built in the stage's tests.
- **`Memory`.** The count of a parse is lower, as stated in [Goals](#goals). A limit tuned to today's counts lets more
  parses finish.

### Interaction with Other Records

- **Record 088, lazy positions.** Nodes keep byte offsets until publication. This record keeps `Start` and `End` as
  two `int32` fields and does not depend on which unit they are in.
- **#37, spanless values, and the 24-byte node.** Without `Start` and `End` the node is 8 + 8 + 4 + 2 + 1 = 23 bytes,
  24 after alignment. That saves another 8 bytes per node, 22 MB (3.6%) on the JSON input.
  #37 keeps ranges internally where they are read, and record 088 keeps byte offsets, so dropping the range is a
  decision of #37, not of this record.
- **Record 082, relative positions of reused values.** The `(byte, unit)` shift of a reused value and the view types
  read `Start` and `End` through the node; the layout keeps both.
- **Record 090, scratch match cells.** Typed Go only, and so separate.
- **Representations and controls.** The owner ruled that a representation needs no control under record 080. This is
  one, so it has no reference build tag. Each stage is compared with the revision before it.

### Implementation Sequence

Each stage lands on its own, with its counted bytes measured on the five workloads above, and only when the saving
matches its estimate.

1. **Accessors.** Every reader and writer outside `valueimpl`, including the library, goes through accessors and
   constructors, and the fields of `valueimpl.Data` that hold the kind, text, fields, flags and box become unexported.
   The three flag bools become one byte in their padding, which the constructors store as they take it, so that the
   library's node constructors stay within the inlining budget; the size is unchanged. It changes the protocol: the
   accessors are methods, which the representation golden records, and a field and a method of a type cannot share a
   name, so generated code that names a field no longer builds. Checked by its invariants as a mechanical change, plus the test that pins nil and empty element slices as equal.
2. **Payload form.** The flags byte records the form of the payload, which every reader of the payload decides by,
   instead of the shape. It changes no size on its own, so it is not a landing of its own: stages 2 and 3 land
   together.
3. **Payload slot and side records.** The shared slot, the side records for captures and box
   cells, their memory counters, the setter rule for field lists, and the per-parse counter of side records.
4. **Values-only fields.** Layouts in the kind identity, the setter's conversion to pairs, the memo comparison by names
   and values, and the corpus report of how many constructions stay values-only.

The library protocol is bumped once per landing that changes it: one for stage 1, one for stages 2 and 3 together,
and one for stage 4. Each bump regenerates, in the same landing, the committed generated parsers of the benchmarks, the
self-hosted grammar parser, the specification's internal parsers and the embedded library copy, and the alpha-parsers
and bench repositories are regenerated against it before they next build against the core.

Stages 2 to 4 need a timing window: the payload form and the payload slot must keep the hot readers at least as fast as
today. The bar is [decision 4](#decisions).

## Alternatives Considered

- **Keep the layout and reduce the count.** The count already matches `encoding/json`. Fewer nodes would need
  semantic changes, such as values without nodes for punctuation, which are outside a representation change.
- **Elements as an offset and a length into the pointer slab.** Alone, it saves 16 of 24 bytes for lists only, and a
  node must find its slab, through a table of the parse and a lookup on every read. The shared slot saves all 24.
- **Offsets with derived text, a 24-byte node.** Elements as an offset and a length into a parse-wide pointer table,
  and text derived from byte offsets and a source handle, shrink the payload to 8 bytes and the node to 24. It saves
  8 bytes more per node, 22 MB on the JSON input. Its costs: a parse-wide table that every element read indexes; the
  table and the source must live as long as any node of the parse, including nodes that a Document reuses across
  parses and edits; strings that actions build need a store of their own; and a node read outside its parse needs a
  handle to both. That is a second representation change of the size of this one, for 3.6% of the bytes, and not
  proposed.
- **Captures in the element slab.** Storing the capture fields after a node's elements would avoid the side record
  for tuples, but elements are node pointers and fields are name–value pairs, the slab would hold two types, and
  strings have no elements. The side record costs 24 bytes per captured node.
- **A fields slot in every node.** Keeping a 16-byte field pointer beside the payload slot makes every node 48 bytes
  to spare the captured nodes a side record. None of the measured results has such a node.
- **A layout per program.** Putting layouts in the program instead of the kind's identity needs the node to reach its
  program, 8 more bytes per node, or every reader to be given the program, which `value.Node`'s methods are not.
- **A boxed `any` in place in the payload.** That depends on the runtime layout of an interface, which the Go
  specification does not fix.
- **A shape byte.** Keeping the shape, computed from the kind and the terminal flag, in a byte would make the readers
  decide by the kind, which is rewritten after the payload is set, so every setter of the kind or the flag would
  recompute it. The form is what the readers need, it is set only with the payload, and it fits in the flags byte,
  which leaves the byte for the spare capacity of field arrays.
- **A kind index in place of the kind pointer.** A 4-byte index into an append-only table of kinds behind an atomic
  pointer. It saves no bytes: the node is 8 + 4 + 4 + 8 + 2 + 1 = 27 bytes, 32 after alignment, as with the pointer, and
  the 24-byte node of #37 is 24 bytes either way. It would add a table load to `Type()` and `Rule()` and turn the
  comparisons of reserved kinds into index comparisons.

## Testing

- The `value` package tests, the engine, VM, Document and generated Go conformance suites, unchanged, in every stage,
  and generated Go in both library modes.
- A test that builds a node of every shape, flat and chunked, with and without captures, public and not, a box of a
  value and of nil, and an empty string, and checks every accessor and `Clone`, JSON and `String` against the
  base revision's output.
- A test of the setter's values-only rule: writes in layout order, out of order, a name outside the layout, an
  overwrite, a nil value, and captures merged into a struct, each yielding the base revision's `Fields()`.
- Two grammars in one process with a struct of the same name and different field orders, parsed alternately.
- The transcripts of the witnesses compared with the base revision.
- Stage 2 and 3 tests under `-race` and `-d=checkptr`.
- Every form read through every accessor after every rewrite of the kind or the terminal flag, to the kinds that a
  rule's named kind, an Operators Rule's and the library's conversion to base kinds give, and to the reserved kinds.
- A field list that has used up the 16-bit spare capacity, grown once more: it keeps every field and the counter
  counts its reallocation.
- Every form that a reader of the payload tells apart is one that a setter writes.
- Memo hit counts of the engines and generated Go equal to the base revision's on the conformance workloads and on a
  grammar whose contexts hold struct values, values-only and converted to pairs.
- Counters in the parser state and the library for side records, box cells, field-list reallocations,
  conversions to pairs and the bytes of the grown and converted lists, with unit tests that pin those bytes in
  `Memory`. A long-tier test parses the samples of the grammar corpus, and prefixes of them, on every
  engine backend and with generated Go, and pins no conversion and equal counts for each input, but for the fewer
  side records of generated Go with `rule-ends` ([Memory Accounting](#memory-accounting)). Generated Go
  without budget controls can evaluate more than the engine and build more nodes, so for it the test pins no
  conversion and the outcome only.
- The setters and the constructors of text, elements and values panic past 2^32−1, checked on the length alone.
- `Memory` figures re-pinned where tests state them, with the change of each explained by the sizes.

## Performance and Results

### Expected

Upper bounds from the counts above, assuming every struct construction stays values-only:

| Workload | Nodes: 104 → 32 bytes | Fields: 32 → 16 bytes | Share of bytes allocated |
|:--|--:|--:|--:|
| JSON | 202 MB | 29 MB | 37% of 622 MB; 47% of the 489 MB live heap |
| Go | 39 MB | 8 MB | 7–9% |
| XML | 73 MB | 9 MB | 24% |
| Calculator | 47 MB | 10 MB | 53% |
| Minilang | 19 MB | 3 MB | 16% |

A captured node saves 48 bytes instead of 72. Go's bytes are spent more on the memo than on its nodes, so the saving
there is small.

### Measurement Plan

- **Allocations and live bytes.** `TotalAlloc`, the heap live after a GC, and the new counters for one parse, on the
  five workloads above and the board's grammars, before and after each stage. These are counted figures and need no
  timing window.
- **Time.** A measurement window that times each stage against the revision before it on the board's workloads, fresh
  process and warm, with the board's method. The record reports allocations always, and time only from a window.
- **No regression on small inputs**, where nodes are a small share: the board's small rungs and the conformance
  workloads in the same window.

## Decisions

The owner decided the questions of the proposal as recommended:

1. **The `Memory` shift.** Counts follow the smaller sizes, and some parses that a limit stopped now finish. The
   release notes state it. Rejected: counting nodes at 104 bytes, which breaks the rule that the count follows sizes.
2. **Captures.** A 24-byte side record from a slab for a node with a payload and captures, 56 bytes per captured node.
   Rejected: a fields slot in every node (48 bytes each), and captures in the element slab.
3. **Where the field layout lives.** In the kind's identity, interned with the type and rule names, with the setter
   converting a node to pairs when a write leaves the layout. Rejected: layouts in the program (8 bytes per node to
   reach it), and no values-only fields. Interned kinds are never freed, so a long-lived process that loads many
   grammars grows by one kind per distinct type, rule and layout, beside the kind without a layout.
4. **The time bar of the payload form and the payload slot.** Stages 2 and 3 land only if the window shows no regression
   beyond its noise on the board's VM and generated Node workloads. Rejected: accepting up to 2% for the bytes. The
   node keeps the kind pointer (owner decided 2026-12-11). Rejected: a kind index, which saves no bytes at 32 or at 24
   bytes per node.
5. **The 24-byte node.** Dropping ranges is left to #37, after this record. Rejected: including it here, and offsets
   with derived text.

The cadence of protocol bumps is one per landing that changes the protocol: stage 1, stages 2 and 3 as one landing,
and stage 4 ([Implementation Sequence](#implementation-sequence)). Stage 1 bumps too, because its accessors are
methods that the representation golden records and because they take the names of the fields they replace.
(Amended 2026-12-10: the record first had stage 1 change no protocol.)

(Amended 2026-12-11: the node has no `Mark` field since a Document places a reused result under one shift instead
of moving its nodes, so the sizes are computed without it. Without it a kind index saves no bytes, and the node keeps
the kind pointer; the record first proposed the index.)

(Amended 2026-12-11: the flags byte records the form of the payload, which the readers decide by, in place of a shape
byte, and the node keeps the spare capacity of its field array in 16 bits; the record first proposed a shape byte, and
a field array without capacity.)

(Amended 2026-12-11: the payload has no long-string form. The record first gave a string node of 2^32 bytes or more
a form of its own, on the premise that an action can build such a string node; an action builds strings as values, not
string nodes, so no parse reaches the form. The setter of the text refuses such a string instead. No size changes.)

## Limitations and Open Questions

- **Captured nodes that the result does not reach** are not counted yet. Stage 3 counts the side records each parse
  takes, per parse, in the parser state and in the library beside the parse's other memory counts, whether the result
  reaches the node or not; it measures them on a capture-heavy grammar before the side record's cost is final.
- **Values-only fields** stay a benefit only where constructions write the layout in order. Stage 4 reports how many
  do before it is adopted.
- **The first-call bitmap** of the memo (4% of the JSON parse's bytes) grows with positions times rules. Sparse pages,
  or bits only for the rules whose first call is tracked, would reduce it. It is a separate follow-up on the memo, not
  part of this record.
