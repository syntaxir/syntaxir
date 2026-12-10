# 091. Node Value Representation

- **Status**: Proposed
- **Author**: @ornew
- **Date**: 2026-12-10

## Summary

Every node that the engines and the generated Go Node parsers build is a `valueimpl.Data` of 104 bytes on a 64-bit
build. It has room for every kind of payload at once: a string (16 bytes), a slice of elements (24), a slice of fields
(24) and a boxed value (16). A node holds one of them. The shape of a node, which its kind fixes, says which one. On
the largest JSON input of the scaling workloads, nodes are 47% of the 622 MB that a parse allocates. The parse builds
about as many values as `encoding/json` does, which allocates 102 MB. The difference is bytes per node, not the number
of nodes.

This record proposes one payload slot shared by the shapes, a kind index in place of the kind pointer, and field lists
that keep values only when the kind fixes the names and their order. A node is then 32 bytes, and a struct field 16
bytes instead of 32. On the JSON input, an estimate from the measured counts puts the saving at about 230 MB a parse
(37%). `value.Node` keeps its methods and what they return. The representation is internal: the library protocol of
the generated Go parsers changes and those parsers are regenerated.

## Motivation

### Nodes Today

The value implementation package (`valueimpl`) defines the node:

| Field | Bytes | Holds |
|:--|--:|:--|
| `Kind *Kind` | 8 | The interned pair of type and rule names, and the base that fixes the shape |
| `Start, End int32` | 8 | The range, in the position unit of the parse |
| `Text string` | 16 | The value of a string node |
| `children []*N` | 24 | The elements of a tuple or list; nil when the list is chunked |
| `Fields Fields` | 24 | The fields of a struct, the message of an error value, the captures of a labeled node |
| `Fresh, Terminal, Labeled, chunked bool` | 4 | Flags |
| `Mark uint32` | 4 | The Document's edit stamp |
| `Box any` | 16 | The value of a box node, or the tree of a chunked list |

The shape (`ShapeOfKind`) is a function of the kind and the terminal flag, and each shape reads one payload:
string nodes `Text`; tuples, lists and their values `children` or, when chunked, `Box`; structs and error values
`Fields`; boxes `Box`. Only a node with source information (`Labeled`) holds two: its captures in `Fields` beside its
own payload.

The parser state allocates nodes from slabs of 256, element slices from slabs of 1,024 pointers, and field lists from
slabs of 256 entries. `NodeField` is a name and a value, 32 bytes.

### Measurements

Revision 3d902fbf9 plus the G320 branch; untimed runs in the shared class, `GOGC=100` without a memory limit (the
board's method). The input is the largest rung of the scaling workloads: JSON records of 16,776,958 bytes and Go
functions of 2,096,912 bytes. The engine was run in its recursive VM; on JSON the closure engine allocates the same.

| Measure | JSON | Go |
|:--|--:|--:|
| Bytes a parse allocates (`TotalAlloc`) | 622 MB | 531 MB (VM run) |
| Heap still live after a GC, held by the result | 489 MB | — |
| Nodes the result reaches | 2,807,571 | 537,037 |
| String nodes | 1,539,589 (55%) | 205,337 (38%) |
| List values (`(list)`) | 241,521 (9%) | 120,044 (22%) |
| Structs | 1,026,461 (37%) | 211,656 (39%) |
| Box nodes, chunked lists, fields on non-struct nodes | 0 | 0 |
| Struct fields | 1,811,401 (1.76 per struct; capacity equal to length) | 483,333 (2.28 per struct) |
| Elements of list values | 996,169 | 170,588 |
| `encoding/json` into `any`, same input | 102 MB in 2,789,237 objects | — |

By allocation site on JSON (an alloc_space profile, share of the parse's bytes): nodes 44–49%, the up-front decode of
the input into code points and offsets 28–32%, field lists 8–9%, the first-call bitmap of the memo 4%, element slices
3–4%, captures 1.5%. The nodes that a parse allocates are within the sampling error of the nodes that the result
reaches, so the slabs waste almost nothing: at most the unused tail of the last slab, 26 KB.

On a fresh process, one parse of the JSON input with GC on spends 52% of its CPU profile in the allocation of nodes, mostly the
page faults of the first write to new slabs, and 21% in `madvise`. Warm runs spend 10% and 10%. A warm parse and a
fresh one take about the same time, so this cost is paid by a single parse in a program, not only by a benchmark
loop. Time is not claimed here: these were untimed runs.

The decode of the input is the subject of [record 088](088-utf8-input-in-place.md), which removes it for the engines
in its own stage. This record is about the nodes and the field lists.

## Goals

- **Smaller nodes.** A node holds the payload of its shape and nothing else, with the payload of a labeled node's
  captures beside it only when it is labeled.
- **Smaller struct fields** where the kind fixes the names and their order.
- **No change that a program can observe** through `value.Node`: the methods return the same results, `Fields`
  yields the same names in the same order, `Clone`, JSON and `String` produce the same output.
- **The same results and compute units** on every backend. The `Memory` count changes with the bytes the nodes take,
  as it counts storage by its capacity.
- **One representation** for the engines and the generated Go Node parsers, as today.

## Non-Goals

- **The decode of the input.** Record 088 removes it.
- **Typed Go and TypeScript values.** Typed Go builds its own structs, and the TypeScript parsers their own objects.
  Neither uses `valueimpl.Data`.
- **Fewer nodes.** The count matches `encoding/json`. Spanless values ([#37](#interaction-with-other-records)) and
  the first-call bitmap are separate levers.
- **A new public API.** `value.Node` keeps its methods.

## Design

### Payload Slot

The node gets one payload of two words in place of `Text`, `children`, `Fields` and `Box`:

```go
// Proposal.
type Data[N any] struct {
	p          unsafe.Pointer // the payload: string bytes, element array, field array, *Chunked, *any, *labeled
	n          uint32         // its length
	kind       uint32         // index of the interned Kind (KindOf)
	Start, End int32
	Mark       uint32
	flags      uint8 // Fresh, Terminal, Labeled, chunked, boxed
}
```

That is 8 + 4 + 4 + 8 + 4 + 1 bytes, 32 after alignment. The pointer comes first so that no padding falls between
the 4-byte fields. What `p` and `n` hold depends on the shape:

| Shape | `p` | `n` |
|:--|:--|:--|
| String | `unsafe.StringData(text)` | `len(text)` |
| Tuple, list, their values (flat) | the first element of the slice | the number of elements |
| Tuple, list, their values (chunked) | `*Chunked[N]` | 0 |
| Struct, error value | the first entry of the field array | the number of fields |
| Box | `*any`, a cell of its own | 0 |
| Any shape, labeled | `*labeled[N]`, which holds the payload above and the captures | 0 |

`p` is an `unsafe.Pointer`, so the collector traces it to whichever object it points into, as it does for the slices
and strings today. Interior pointers into slabs and into the input keep those alive as they do now.

The element accessors of `valueimpl` already own every write of the element slice (`InitElems`, `SetElems`, the chunked
setters). Text, fields and boxes get the same: setters that write `p` and `n` together, and readers that rebuild the
string or slice with `unsafe.String` and `unsafe.Slice`. The engine, `state`, `document`, `value` and the library read
and write `Text`, `Fields`, `Box` and `Kind` directly today; the first stage moves them to the accessors.

**Capacity.** A slice in the slot has no capacity. Elements are never appended to in place: the setters replace the
slice. A field list is appended to by `SetField` while an action fills a struct, up to the size the action declared
when it took the list. The slot keeps the array of that declared size, and `n` its length: the action that builds the
struct knows its capacity, and an append beyond it, which today reallocates, reallocates in the setter. Which of the
27 `SetField` sites can append past the declared size is an implementation question that the first stage answers
with a check that fails on such an append in the reference build.

**Kind index.** `KindOf` interns kinds already. The node keeps the index into the interned table, 4 bytes instead of
8, and `Kind()` reads the table. The table grows under its lock and is read without one through an atomic pointer to
the current array, so a reader never sees a slot that is not yet written.

**Labeled nodes.** A node with source information holds its own payload and its captures. Such nodes exist only when
the caller asks for source information, so they take one more allocation, a `labeled[N]` that holds both, and the
`Labeled` flag tells the readers to go through it.

**Boxes.** No node of the measured workloads is a box. A box keeps its value in an `any` of its own, one allocation,
so that the common shapes do not pay 16 bytes for it.

### Text and Ranges

The text of a string node is a substring of the input for matches and a string that an action built otherwise. On the
Go input every string node's text is the source between its byte offsets. On JSON the measurement compared the text
with the bytes between the node's code-point positions and found most texts different, because the input is not ASCII
and the positions are in code points. So the measurement does not settle how many JSON texts are source text.

Deriving the text from the range would need a handle on the source in every node, or in the tree, and byte offsets.
[Record 088's lazy positions](#interaction-with-other-records) keep byte offsets in nodes until publication. Even
then, the payload slot already holds the text in the 12 bytes of `p` and `n`, the same 12 bytes that a derived
text would need for its source handle and length. So deriving text saves nothing once the payload is shared. This
record keeps the text in the slot.

### Values-Only Fields

A struct's fields are pairs of a name and a value. When the kind of the struct fixes its field names and the order an
action writes them in, the names belong on the kind, and the node keeps a 16-byte value per field. That is the case
for a struct literal whose fields are all written, which the compiler can tell. It is not the case for an action that
writes fields conditionally, or in an order that depends on the path. `Fields()` yields the fields in the order the
action wrote them, which is public.

The proposal is a layout on the kind: the names in order, set once by the compiler for kinds whose every construction
writes the same names in the same order. A node of such a kind keeps values only. Other kinds keep pairs. A flag on
the kind, not on the node, chooses, so the readers branch once per struct.

Whether a field that the action sets to `nil` and a field it never writes are told apart by `Fields()` today decides
whether a layout needs a presence mask. In the current code `SetField` appends a pair for a `nil` value, so a written
`nil` is yielded and an unwritten field is not. A layout must keep that: kinds with an unwritten field on some path
keep pairs. The compiler's analysis has to prove it. Where it cannot, pairs stay, and nothing is lost but the saving.

### Memory Accounting

`Memory` counts the storage a parse takes into use, by capacity ([parsing.md](../../../spec/runtime/parsing.md#memory-limit),
record 066). The parser state counts a node and a field entry by their sizes in Go, so the count follows the new
sizes without other change. A labeled node adds its `labeled[N]` and a box its cell, each counted when
allocated, as an element slice is now. The count of a parse goes down by the bytes the nodes and fields no longer take.
Tests that pin a `Memory` figure change with it. No figure in the specification depends on the node size.

### Compute Units

Unchanged. Units count logical events (record 076): building a value of n elements costs what it costs today, whatever
the bytes.

### Backends

| Backend | Effect |
|:--|:--|
| Closure, recursive VM, iterative VM | Build nodes through `state` and `valueimpl`; follow the representation |
| Generated Go Node parsers | The library (`pkg/runtime/libgo` and its embedded copy) reads `Start`, `End`, `Mark`, `Fields`, `Kind`, `Fresh`, the elements and the chunked lists through `D(n)`. Those reads move to accessors. The library protocol version changes (`valueimpl.ProtocolN`), so a generated parser built against the old one does not build against the new core and is regenerated |
| Typed Go | Not affected: typed values are structs of the generated parser |
| TypeScript | Not affected: the runtime builds its own objects |
| Documents | `Mark`, ranges and the moves of reused nodes are unchanged. A Document's snapshot reads `Box` today, which moves to the accessor |

### Public API

`value.Node` keeps every method and its results. `valueimpl` is documented as not an API and not stable, and its
exported fields (`Kind`, `Text`, `Fields`, `Box`, the flags) become accessors. The representation golden
(`pkg/runtime/value/impl/testdata/representation.golden`) changes with the protocol. A program that imported
`valueimpl` and read its fields stops building. The package says no program should, but it is under `pkg/`, so the
owner should confirm the change.

### Interaction with Other Records

- **Record 088, lazy positions.** Nodes keep byte offsets until publication. This record keeps `Start` and `End` as
  two `int32` fields and does not depend on which unit they are in. If lazy positions need a flag, it fits in the
  spare bytes after `flags`.
- **#37, spanless values.** The output of values carries no span, and ranges stay internal where they are read. If a
  later stage drops the range of value nodes, those nodes could lose 8 bytes. With the 32-byte layout that does not
  reach a smaller size class without moving `Mark` too, so this record keeps the range in every node. Spanless
  values stay an output decision.
- **Record 082, relative positions of reused values.** The `(byte, unit)` shift of a reused value and the view types
  read `Start`, `End` and `Mark` through the node; the layout keeps all three.
- **Record 090, scratch match cells.** Typed Go only, and so separate.
- **Representations and controls.** The owner ruled that a representation needs no control under record 080. This
  is one, so it has no reference build tag. The tests below compare with the base revision instead.

### Implementation Sequence

1. Accessors for every field outside `valueimpl`: the engine, `state`, `document`, `value` and the library read and
   write through them. No layout change. The golden is unchanged except for the new accessors. This is a mechanical
   change, checked by its invariants.
2. The payload slot and the kind index, with the protocol change and the regenerated library copy. The reference
   build checks the `SetField` capacity rule.
3. Values-only fields: the layout on the kind, the compiler analysis that sets it, and the readers.
4. Measurement: allocated bytes, live bytes and a timing window against the base revision.

## Alternatives Considered

- **Keep the layout and reduce the count.** The count already matches `encoding/json`. Fewer nodes would need
  semantic changes, such as values without nodes for punctuation, which are outside a representation change.
- **Elements as an offset and a length into the pointer slab, 8 bytes.** This saves 16 bytes of the 24, but a node
  would need to find its slab, which means a parse-wide table and a lookup on every read. The shared payload saves the
  24 bytes whole, and the strings and fields with them.
- **Text derived from the range.** See [Text and Ranges](#text-and-ranges): it saves nothing once the payload is
  shared, and needs a source handle.
- **A side pointer for the rare payloads only** (fields, boxes and action text behind one pointer; text and elements in
  place). This gives about 56 bytes a node. The union gives 32, with the same single pointer for labeled nodes.
- **A boxed `any` in place in the payload** (its two words in `p` and `n`). That depends on the runtime layout of an
  interface, which the Go specification does not fix. A separate cell costs one allocation per box, and the
  measured workloads have none.

## Testing

- The `value` package tests, the engine, VM, Document and generated Go conformance suites, unchanged, in every stage.
- A test that builds a node of every shape, with and without labels, chunked and flat, and checks every accessor and
  `Clone`, JSON and `String` against the base revision's output.
- The transcripts of the witnesses in `internal/testing/reftest` compared with the base revision.
- A reference-build check on every `SetField` that the append stays within the declared capacity.
- A test that every kind with a values-only layout gets constructions that write exactly its names in order, over the
  grammar corpus.
- `Memory` figures re-pinned where tests state them, with the change of each explained by the node and field sizes.

## Performance and Results

### Expected

From the counts above, JSON:

| Change | Bytes a parse saves |
|:--|--:|
| Payload slot and kind index: 104 → 32 bytes per node | 72 × 2,807,571 ≈ 202 MB |
| Values-only fields: 32 → 16 bytes per field, if every struct kind qualifies | 16 × 1,811,401 ≈ 29 MB |
| Together | ≈ 231 MB of 622 MB (37%) |

Go: about 39 MB and 8 MB of 531 MB. Go's bytes are spent more on the parse state than on its 537,037 nodes, so the
saving there is about 9%.

### Measurement Plan

- **Allocations and live bytes.** `TotalAlloc` and the heap live after a GC for one parse, on the scaling workloads
  and the board's grammars, before and after each stage. These are counted figures and need no timing window.
- **Time.** A measurement window that times the base revision and each stage on the board's workloads, fresh
  process and warm, with the board's method. The record reports allocations always, and time only from a window.
- **No regression on small inputs**, where nodes are a small share: the board's small rungs and the conformance
  workloads in the same window.

## Limitations and Open Questions

1. **Values-only fields** depend on an analysis that proves the order and completeness of a kind's constructions.
   If it proves few kinds, the 29 MB on JSON shrinks. Stage 3 reports how many kinds and fields qualify before it is
   built.
2. **The `SetField` capacity rule** may find sites that append past the declared size. Those get the size they need
   from the compiler, or their nodes keep a capacity in the labeled side record.
3. **The public status of `valueimpl`** under `pkg/` is for the owner to confirm.
4. **The first-call bitmap** of the memo (4% of the JSON parse's bytes) grows with positions times
   rules. Sparse pages, or bits only for the rules whose first call is tracked, would reduce it. It is a separate
   follow-up on the memo, not part of this record.
