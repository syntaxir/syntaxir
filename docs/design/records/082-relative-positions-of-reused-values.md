# 082. Relative Positions of Reused Values

<!-- former-mechanism R090: Superseded by R230, Shifted Document Values: moving reused trees in place changed the trees of earlier parses, which keep their positions -->

- **Status**: Accepted
- **Author**: @ornew
- **Date**: 2026-11-30

## Summary

A Document parse after a length-changing edit reuses the values of the text after the edit, and their positions
change by the length of the edit. Today every backend brings those positions up to date node by node: the engine and
generated Go move each node of a reused value in place, and generated typed Go and TypeScript copy it. That work is the
moved size M of [Bound of a Document Parse](../../../spec/runtime/documents.md#bound-of-a-document-parse). It grows
with the part of the tree after the edit, and it is the largest cost of a length-changing reparse that remains after
[record 081](081-incremental-list-actions.md).

This record removes M from every Document backend. A node keeps the range it was built with, in the coordinates of
the text of the parse that built it. A reuse that an edit shifted places the value under one **shift**, a small object
that holds the value and the distance its positions moved. A reader resolves a position on the way down from the root:
the range that a node holds plus the distances of the shifts on the path to it. The parse visits no node of a reused
value, and no later parse changes a node.

- **Work.** Bringing a reused value up to date is constant work per reuse: one shift for each memo hit, run part and
  kept part that an edit shifted. Item 3 of the bound loses the term M, and so does item 4 of record 081.
- **Units.** No event changes, so the units of every parse are those of today on every backend. Record 081 needs one
  correction of its reuse condition, independent of this record ([Amendment to Record 081](#amendment-to-record-081)).
- **Identity.** A node is a stored node together with a distance. One stored node can appear at two distances in one
  result, as two distinct nodes, exactly where a parse from scratch builds two nodes.
- **Results.** A tree that a parse returned keeps its positions after later parses (Decision 2).
- **Go.** A reader holds a value handle of a reference and a distance, and reads without allocating (Decision 1).
- **TypeScript.** A reader reads view objects whose positions are own properties.
- **Typed values.** A Document's typed result becomes a generated read-only view over the Node result, so typed
  Documents lose M and their separate typed memo (Decision 3). Typed values of ordinary parses stay plain data.
- **Snapshots** freeze the shifts of the live graph, so records that a length-changing edit shifted are shared with the
  previous snapshot. This supersedes the relative snapshot position overlays experiment.

## Motivation

[Reuse Model](../../../spec/runtime/documents.md#reuse-model) keeps a memo entry after an edit of [a, b) by δ when its
examined range ends at or before a, and shifts it by δ when the range starts at or after b and the evaluation is
position-free. A run resumes the recorded iterations after the edit shifted by δ under the same condition. The value
of a shifted entry or iteration is the same value with every range increased by δ.
[Work of a Document Parse](../../../spec/runtime/documents.md#work-of-a-document-parse) lets a backend move that value
or copy it, at one unit of work for each node and for each child and field:

- **The engine and generated Go `Parse`** move the nodes of a reused value in place. Each node carries the number of
  edits that its positions account for. A move replays the edits that a node does not account for, and copies every
  node that starts where it ends, since such a node at an insertion point can belong to a value before the insertion
  and to one after it at the same time.
- **Generated Go `Document.ParseValue`** copies a reused typed value whose positions moved, with the sharing within it.
  It keeps a typed memo and runs of its own, beside the Node history of `Parse`.
- **Generated TypeScript** copies a reused value at each reuse.

A length-changing edit near the start of a text shifts almost every value of the text, so M is about the size of the
whole tree. The measurements below come from the edit benchmark of the scoreboard at 100,000 lines of the
`settings_lines` grammar, 200 operations, with `-memprofilerate=1`:

| Backend | Edit | B/op | allocs/op | Mean | p50 |
|:--|:--|--:|--:|--:|--:|
| Closure engine | Same length | 0.98 MB | 48 | 17 ms | 1.7 ms |
| Closure engine | Length-changing | 0.96 MB | 42 | 25 ms | 5.7 ms |
| Generated Go | Same length | 23.3 MB | 47 | 114 ms | 41 ms |
| Generated Go | Length-changing | 54.7 MB | 1,338 | 670 ms | 530 ms |

The allocation profile of the generated Go Document attributes 28.7 MB per operation of its length-changing edits to
the moves of reused nodes. The closure engine moves in place and allocates little, but its p50 is 3.4 times that of a
same-length edit. On the Document latency row of the performance targets ([Strategy](../../strategy.md)), the 99th
percentile of a length-changing edit and reparse at 100,000 lines is 10.1 to 19.1 ms on the engine backends, 52 ms in
generated Go and 321 ms in generated typed Go on Minilang, against a stretch target of 2 ms for every backend. The
mechanism that the target names is "edits and reparses that do not grow with the document". After record 081 removes
the term R for a `Parse`, M is the term that still grows with it.

Moving nodes in place has two further costs:

- **Earlier trees change.** The specification leaves the positions of a tree from an earlier parse unspecified once
  a later parse has started ([Parsing](../../../spec/runtime/documents.md#parsing)). A reader that needs the old tree
  must `Clone` it before the next parse, and no reader can read a tree while the Document parses.
- **A generation in every node.** Each node of every parse carries the edit count of its positions, which only a
  Document reads.

## Goals

- **Work.** After any edit, the work of a Document parse contains no term that grows with the size of the values it
  reuses, on the three engine backends, generated Go `Parse` and `Document.ParseValue`, and generated TypeScript
  `parse` and `parseValue`. Bringing a reused value up to date costs constant work for each memo hit, resumed run part
  and kept part.
- **Same units.** No event of [Compute Units](../../../spec/runtime/parsing.md#compute-units) changes. The units stay
  exact and identical on every backend and under every [optimization
  setting](../../../spec/runtime/optimization-settings.md).
- **Same results.** Every parse returns what a parse of its text from scratch returns
  ([Reuse](../../../spec/runtime/documents.md#reuse)), and two nodes of a result are the same node only where they
  are at the same position.
- **Bounded reads.** Following one edge of a result costs constant time, plus one addition for each level of a
  chunked list of record 081 that `Elem` descends, at most eight.
- **Ordinary parses unchanged.** A parse outside a Document places no shift, builds the same nodes as today and is not
  measurably slower to read.
- **One model on every backend**, in the form that is natural to each host language.

## Non-Goals

- **Position-reading evaluations.** An evaluation that reads `.Start` or `.End` is still dropped by any edit that
  shifts it. Its result holds positions as numbers, which no shift can follow.
- **Readers that read everything.** A reader that reads every node after each parse does work in proportion to the
  tree, as reading any tree does.
- **Snapshot capture and change notifications.** Their work stays proportional to the graph they capture, outside the
  bounds ([Snapshots](../../../spec/runtime/documents.md#snapshots)).
- **Relative positions in the language.** An action that reads a length (`.End` minus `.Start`) is still
  position-reading. Deciding which reads are invariant under a shift is a separate question.

## Design

### Frames, Shifts and References

Every node is built by one parse and holds its range in the coordinates of the text of that parse: its **frame**. A
node is never changed after the evaluation that built it returns it. No node carries a generation.

A **shift** ⟨v, δ⟩ stands for v with every range of v, and of every value that v reaches, increased by δ. A
**reference** (x, d) is a stored node x and a distance d; it denotes the node x with every range increased by d.

- **Normal form.** A shift never holds a shift: building ⟨⟨v, δ₁⟩, δ₂⟩ gives ⟨v, δ₁ + δ₂⟩, and ⟨v, 0⟩ is v. Building a
  shift is constant work. The normal form holds per slot: a slot holds a node or one shift of a node.
- **Following an edge.** From a reference (x, d), the slot of an element or a field of x gives (y, d) when it holds a
  node y, and (y, d + δ) when it holds ⟨y, δ⟩. That is one addition per edge. A chunked list adds the distances on
  the path of its descent, one per level (see [Chunked Lists](#chunked-lists)).
- **Resolution.** The range of (x, d) is the range x holds plus d.
- **Identity.** Two references are the same node exactly when they have the same stored node and the same distance.

Shifts are placed by a reuse after an edit, and nowhere else:

- **A memo hit on a shifted entry.** The entry holds its value as it was when the entry was stored or last found, and
  the distance that the edits since then shifted it, which the Reuse Model already keeps. The hit returns ⟨v, δ⟩ and
  the entry keeps that shift, so that a later hit in the same parse returns the same one.
- **A resumed run part after the edit.** The part of the recorded iterations that a run reuses after the edit is
  placed under one distance, on the entry of the chunked list of record 081 that holds it. Its elements are not
  visited.
- **A kept part of an element-wise occurrence**, under the distance of the run part it follows
  ([Interaction with Record 081](#interaction-with-record-081)).
- **A value read from a shifted value by the parse.** An action that reads a member or an element of a shifted value
  receives the member under the same distance ([Runtime Representation](#runtime-representation)).

Wherever the Reuse Model keeps the shift of an entry, a run record or its parts, or a kept result, it keeps a pair: the
shift of its offsets, in the encoding of the input as [record 088](088-utf8-input-in-place.md) defines them (bytes for
UTF-8), which moves the keys and examined ranges, and the shift in the position unit, which is the distance that a
shift places on the value; where offsets are positions, as in the `Bytes` unit over UTF-8, the pair is one value.
(Amended 2026-12-03, with record 088.)

A parse outside a Document places no shift, so its graph has none.

### Example

A Document holds the lines of a settings file, one element of the top-level repetition for each line. The user
inserts one digit in line 1, so δ = 1. The reparse evaluates the start rule and line 1 again, and resumes the run of
lines 2 to 100,000 as one part after the edit.

| Value | Before (move) | After (shift) |
|:--|:--|:--|
| The list of lines | Built again; elements 2 to 100,000 shared | Built again; one entry holds elements 2 to 100,000 at distance 1 |
| Elements 2 to 100,000 and their nodes | Every node moved by 1 in place | Unchanged |
| `Start` of line 50 | The stored position, updated by the move | The stored position plus 1, added while descending |
| The tree that the previous parse returned | Positions after line 1 moved by 1 | Unchanged |

A second insertion of one digit in line 1 makes the distance of that part 2 when the run resumes again.

### Insertion Points

One stored node can be reached at two distances in one result. Let `ws` be a rule that matches the empty text without
examining any slot, memoized at p, and let K = `a ws` end at p and S = `ws b` start at p, so that both hold the node x
that `ws` built at p. An insertion at p keeps K, since its examined range ends at p, and shifts S by δ, since its
examined range starts at p. The result reaches x as (x, 0) through K and as (x, δ) through S.

A parse from scratch of the new text builds two nodes there: one at p, at the end of K, and one at p + δ, at the start of
S. The two references are distinct nodes by the rule of identity, at the positions of those two nodes. The move of
today reaches the same result by copying x for S. Lemma 3 of [Proof of the Work Bound](#proof-of-the-work-bound) shows
that only such nodes can appear at two distances: nodes whose every range is empty at the point of a pure insertion.

### Runtime Representation

Inside the parse, the engine, its virtual machines and the Go library hold values as references to stored nodes, as
today: a child slot holds a pointer to a node, and an action register or local holds a value in a variable of
interface type. A shift is represented within those forms:

- **Slots.** A shift is a stored object of a reserved node kind that holds the target and the distance, and a slot that
  holds a shift points to it. No slot grows, and no node of an ordinary parse changes; a Document parse allocates one
  shift object for each shift it places. The object is the size of a node, and the memory limit counts it as a node
  ([Memory](#memory)).
- **Action values.** An action register or local that holds a shifted value holds the shift object, a pointer like any
  other node value, so no new value type and no new instruction are needed. A member or element read of a shifted
  value follows the edge as above: it yields the target unchanged when its slot holds a shift whose distance cancels,
  and otherwise a new shift object of the child and the summed distance. That allocation is constant work per read.
- **Reading a slot.** Every reader of a slot, the runtime's and the public accessors, tests whether the slot holds a
  shift. The test compares the node's interned kind with the reserved one, which ordinary parses never meet. Its cost
  on ordinary parses is a measured acceptance criterion ([Measurement Plan](#measurement-plan)).
- **Bytecode.** No instruction and no module format changes. The virtual machines read node values through the runtime,
  whose member, element and `text` operations follow shifts. The instruction-set version does not change.
- **TypeScript.** A shift is a view object ([Reading Positions in TypeScript](#reading-positions-in-typescript)), and
  the runtime reads a view's target and distance from a private table, without reading the public properties.

A shift object is never reachable from a public accessor as a node: the Go handle and the TypeScript view resolve it.

### Identity Inside the Runtime

Since an action read makes a new shift object, two shift objects can stand for the same node, and pointer equality no
longer decides whether two values are one value. Every test of the runtime that decides by identity therefore decides
by the reference that a value denotes, the target and the summed distance (a value that is not a shift denotes itself
at distance 0), and every test that compares positions compares resolved ranges:

- **The growth comparison** in [Evaluations of Rules](../../../spec/runtime/parsing.md#evaluations-of-rules) treats two values as "one
  value, built once and held by both results" when they denote the same reference, and then does not look inside. A
  box is equal only to a value that denotes the same reference. A composite is compared with its range resolved. A
  shift object is not a composite and is not a pair: the comparison visits the pair of the composites it denotes, so
  the count toward the cap of 64 pairs is the one that the stored graph without shift objects gives.
- **Change notifications** compare graph sharing and alias topology by reference, and positions resolved.
- **Freezing** a snapshot maps references, as [Snapshots](#snapshots) describes.
- **Any other test** that asks whether a reused value is the same value, in the memo, in runs or in the kept results of
  record 081, compares references.

The reference control copies a reused value through one map per parse keyed by the stored node and the distance, so a
stored node that two reused values share is copied once, and its copies are one object exactly where the default
build has one reference. The two builds then find the same values equal, visit the same pairs and count the same units;
parity tests compare the units of growths whose results hold shifted values reached by several reads, and of results
that two reused values share. The growth comparison paragraph of the specification gains this rule
([Documents: Reuse, Work and Bound](#documents-reuse-work-and-bound)).

### Chunked Lists

Record 081 holds the list of a resumed run and the result of an element-wise occurrence as a balanced tree of chunks.
This record adds a distance to each entry of an inner chunk, which applies to every element below the entry. Leaves
hold element slots as other lists do, and a slot may hold a shift.

- **Placing a part.** The run's list joins its parts. The entry that holds the part after the edit takes the part's
  distance. Nothing below the entry is copied.
- **Splitting inside a shifted part.** A split copies the nodes on the path to the split point, as in record 081. A
  copied inner node copies its entries with their distances, and the two halves are reached by entries that carry the
  distance of the entry that reached the node they came from. The distance stays on the entries above; it is not pushed
  into the nodes below, which stay shared.
- **Joining and rebalancing.** When two nodes reached at different distances merge, or one takes entries from its
  sibling, the merged node is reached at one distance, and each entry that moves takes the difference of distances
  into its own distance: at most 32 additions per node. In a leaf, an element that moves takes the difference as a
  shift of its slot: at most 32 shift objects per leaf. Each split, join or rebalance touches a bounded number of nodes
  per level (record 081), so this is constant work per level.
- **Reading.** `Elem(i)` adds the distance of each entry on its path, one per level, at most eight levels for the
  largest input, and then follows the slot. Iterating the elements keeps the sum of the current path.

A flat list, in an ordinary parse or for a repetition that a Document does not record, has no entries, and its slots
may hold shifts only in a Document.

### Reading Positions in Go

How Go readers reach nodes is Decision 1. The decided form is a value handle.

- **The handle.** `value.Node` becomes a comparable value of a pointer to a stored node, a 32-bit distance and a 32-bit
  field index: 16 bytes on 64-bit hosts. Inputs are at most 2³¹ − 1 units long, so a stored position and its resolved
  position both lie in [0, 2³¹ − 1], and their difference, the distance, fits in 32 bits; the summed distance on any
  path is such a difference. Its zero value is invalid: it refers to no node and stands where a value is `nil`.
  `IsValid` reports whether a handle refers to a node. (Amended 2026-12-03.)
- **Accessors.** `Start` and `End` return the stored range plus the distance. `Elem`, `Elems`, `Field` and `Fields`
  follow the edge and return handles. None of them allocates.
- **Fields.** `Field(name)` returns a `Node`. A field that holds a node gives that node; a field that holds an `int`, a
  `string` or a `bool` gives a `KindValue` handle that refers to the holding node and the index of the field, whose
  `Value` returns the scalar as the node stores it, without allocating, and whose range is that of the holding node.
  A scalar in a field is stored inline and has no range of its own, so the handle reports the holding node's range. A scalar element of a list is different: it is a stored `KindValue` node with its own range, the build
  range or element range of [Value and Range Details](../../../spec/language/actions.md#value-and-range-details), and
  `Elem` returns its handle like any node's. An absent field and a nil field give the zero value. `Fields` yields name
  and `Node` pairs. A scalar field handle reads as a stored `KindValue` node holding the same scalar: `Kind`
  is `KindValue`, `Type` and `Rule` are those of such a node, `Len` is 0 and `Text` is empty. (Amended 2026-12-07.)
- **Why not `any`.** A 16-byte handle in an interface value allocates at every read, so the accessors return `Node`.
  A caller that stores a handle in an interface pays that allocation itself.
- **Identity.** Handles are equal exactly when they are the same node by the rule of identity. A handle is a valid map
  key.
- **Other readers.** `Walk` (whose `WalkVisit` reports `Node` handles), `Cursor`, `String` and `WriteJSON` read through
  handles. `Clone` returns a graph without shifts, with every range resolved, and preserves sharing by the rule of
  identity.
- **Generated Go.** The entry points of a generated parser, such as `Parse` and `Document.Parse`, return `Node`. The
  rule functions inside a generated parser keep pointers to stored nodes, and the Go library is the engine's runtime,
  so the protocol of the value representation that a generated copy of the library builds against changes.

The alternative keeps `*value.Node` pointers and answers a read below a shift with a **view node** allocated on the
first read. To keep identity, a map per result keyed by the stored node and its distance returns the same view for the
same node, published atomically so that concurrent readers stay safe. Decision 1 compares the two.

### Reading Positions in TypeScript

A TypeScript `Node` is a plain object whose `start` and `end` are own properties, and JavaScript has no value handles.
A node under a shift is therefore a **view object**:

- **Creation.** A shift that the parse places is a view object: it has the own properties of the node in the same key
  order, with `start` and `end` resolved. Making it is constant work. A view of a view composes the distances, so a
  view always targets a stored node.
- **Children and fields.** `children` and `fields` of a view are lazy own accessors, as `children` of a chunked list in
  record 081 (Decision 3 there): the first read builds the views of the elements or field values once, and the
  property becomes a data property that holds them (Decision 4).
- **Identity.** Each parse result keeps a map keyed by the stored node and the distance, so one node of the result has
  one view, and the two nodes of an insertion point have two. The map lives as long as the result.
- **The runtime's reads.** An action that reads a member of a view reads the target's slot and makes or finds the view
  of the child through the map, at constant expected cost. It does not trigger the lazy properties, which would cost
  in proportion to the children.
- **What can tell the difference.** As in record 081, `Object.getOwnPropertyDescriptor` and frozenness checks before
  the first read see an accessor. `JSON.stringify`, `Object.keys`, spread, `structuredClone` and deep-equality checks
  see the same keys and values as for a node built from scratch.

The copy at each reuse that generated TypeScript does today goes.

### Typed Values

Generated typed Go values are plain data: a struct embeds `input.Span{Start, End int}`, children are fields of Go
types such as `*Expr`, `[]*Stmt` or an interface for a join, and a reader reaches them by field access. Plain data
cannot follow a shift. A distance must come down the path, and a field access carries nothing down. A value that two
parents share, or the node of an insertion point that a result holds at two distances, cannot hold one position of its
own. This is why `Document.ParseValue` copies today, and why its length-changing reparse is the slowest of the row.

This record therefore changes what a typed Document returns (Decision 3). Its typed result becomes a **typed view**
over the Node result of the same Document:

- **Types.** For each Go type of the grammar's typed values, the generator writes a read-only view type: a comparable
  value that holds a `value.Node` handle. A struct view has a method per field, which returns the view of the field's
  type, or the Go scalar of an `int`, `string` or `bool` field. `Start`, `End` and `Span` return the resolved range. A
  list view has `Len`, `At` and an iterator. A join view has, for each member, a method that reports whether the value
  is that member and returns its view, so no interface value is built. A value of Go type `any` is read as a
  `value.Node`.
- **Reading.** A view method follows the same mapping of Node values to typed values that typed conversion uses, applied
  to one field when it is read. It allocates nothing, and costs constant time plus the descent of a chunked list.
- **Materializing.** `Materialize` on a view returns the plain typed value of its subtree, the value `ParseValue`
  returns outside a Document, in time proportional to the subtree. It replaces `CloneValue` for Document results.
- **One history.** `Document.ParseValue` is `Document.Parse` followed by the view of its root. The typed memo and typed
  runs of the Document go away, so the typed Document resumes runs as `Parse` does, which removes the limitation of
  record 081 for typed Go, and it keeps one history in memory instead of two. Its units are those of `Parse`, as the
  specification already requires, and its statistics are those of `Parse`.
- **Ordinary parses.** `ParseValue` outside a Document returns plain typed values as today, built directly by typed
  code.
- **TypeScript.** `parseValue` of a TypeScript Document returns lazy objects of the same interfaces, built by the
  mapping of the typed conversion when a reader first reads a property, with the lazy own accessors of Decision 4.
  Their shape is that of the interfaces of the types file, so the typed TypeScript API does not change, and the
  conversion in proportion to the tree after each parse goes.
- **The Node path is always there.** A grammar whose typed values a Document returns also has the Node path, since
  `-typed-only` is rejected with `-document`; `Document.Parse` exists in every such package, and the view reads its
  result. Outside a Document, the package's views can wrap the result of `Parse` as well, so the generator writes one
  view constructor over a `value.Node`.
- **Scalars.** A view's scalar field method returns the Go scalar, with no range, as the plain struct's field does. A
  list of scalars is a list of stored nodes in the Node result; its view's `At` returns the Go scalar, and the view
  of the list keeps the element's handle for code that asks for its range, as [Reading Positions in
  Go](#reading-positions-in-go) defines.

Stage 3 settled the names and the placement of the Go views (amended 2026-12-12 and 2026-12-14):

- **Placement.** The views are declared in the parser package, beside `Document`, and not in the types package:
  `Materialize` converts a `Node` with the converter of the parser package, which the types package cannot import.
- **Names.** The view of a grammar type `T` is `TView`, with the constructor `TViewOf(value.Node)`, which returns the
  zero view for a `Node` of another type. The owner decided the constructor name on 2026-12-14: a constructor named
  `NewTView` took the name of the view of a type `NewT`, so a grammar with both `T` and `NewT` (`Expression` and
  `NewExpression` in the TypeScript grammar of the corpus) could not have views. With every view type ending in
  `View` and every constructor in `ViewOf`, no constructor can take the name of a view, and no grammar type is
  rejected for it. The library's views are generic: `ListView[V]` for every list, of views,
  scalars or Nodes alike, `TupleNView[E0, ...]`, `TNodeOfView[V]` for a node of a tuple or a list value, and the views
  `TNodeView`, `ErrorView`, `MissingView` and `ErrorValueView` of the library's types. One `ListView[V]` serves the
  lists of scalars too, so no separate scalar list view exists; its elements dispatch on `V` without allocating.
- **Unnamed join members.** A join member without a type name of its own is read by a method named after its Go form:
  `TNode`, `AnyNode`, `ListNode`, `TupleNode` or `OtherNode`.
- **Method names.** A field named like a method that every view has (`IsValid`, `Node`, `Materialize`, `Start`, `End`,
  `Span`) is read by a method with `_` suffixes, as many as make the name differ from those methods and from the
  other fields, and an unnamed join member's method yields its name the same way to a member named by its type, so
  each method reads one field or member. A parser whose values have no ranges has no `Start`, `End` and `Span`
  on its views, but on those of error and missing values, as its plain values do.
- **Materializing.** `Materialize` is a method of the views without type parameters; a generic view cannot name the
  plain type of its elements. `MaterializeValue(view)`, a function of the package, materializes the view of any result,
  of a list type as well, and replaces `CloneValue`.
- **Reserved names.** A grammar type `List` or `TNodeOf`, whose view would have the name of a library view, is
  rejected by generation with `-types` and `-document`, with a message that names the type, as the names that the
  types package declares are.

Code written against the plain structs and code written against views do not share one shape. A generated read
interface that both implement was weighed and is not proposed:

- Go does not allow a method and a field of one name, so a plain struct could implement only differently spelled
  methods, such as `GetName`, beside its fields.
- An interface method returns its children as interface values, and a view in an interface value allocates: every read
  through the interface would allocate, which loses what views are for; joins would come back as interfaces too.
- Used as a generic constraint instead, the interface boxes nothing: a function with a type parameter constrained by it
  is instantiated with the view or the struct and calls its methods directly. But a method must name the type it
  returns, so a constraint that reaches children needs one type parameter for each typed type of the grammar that the
  code reads, and the plain struct still needs the differently spelled methods. That is a heavier shape for every
  reader than the one that already exists.
- Code that needs one shape for both kinds of parse already has one: views, since the view constructor wraps the
  result of an ordinary `Parse` as well as that of a Document, and `Materialize` turns a view into the plain value.
  That shape needs the Node path. A package generated with `-typed-only` has no `Parse`, so its ordinary parses
  return only plain values; code that wants views for ordinary parses as well generates the package without
  `-typed-only`, at the price of the Node rule functions and `Parse` in the package.

What changes for users of typed Go Documents is the kind of value: a read-only view with methods instead of a plain
struct with exported fields and slices. That is the subject of Decision 3. [Alternatives Considered](#alternatives-considered)
lists the other forms that were weighed.

### Snapshots

`Snapshot` freezes the live graph into immutable records and shares records with the previous snapshot when they are
equal, positions included. Today a length-changing edit changes the positions of every record after it, so those
records cannot be shared.

With shifts, freezing mirrors the live graph:

- **Identity map.** Freezing maps each stored node to one record, and each shift object to one shift record that holds
  the target's record and the distance. A record keeps the range of its node in its frame. A node that a result reaches
  at two distances has one record, reached through two shift records or directly.
- **Handles.** A `SnapshotNode` holds a record and the distance of its path, and resolves `Start` and `End` by one
  addition. Two handles are the same node by the rule of identity. `SnapshotNode` grows from 24 to 32 bytes on 64-bit
  hosts.
- **Sharing.** The records of a reused value are equal to those of the previous snapshot, since their frame ranges did
  not change, so the record sharing of today shares them after a length-changing edit as well.

The relative snapshot position overlays experiment stores, per snapshot version, a table of position deltas for the
shared records, and its handles point into that table. It is private, off by default, and was not adopted: indexed
reads after middle edits cost 25 to 38% more, and keeping only the newest version retained 4.4 to 7.6% more memory.
Shift records carry a distance on the path instead of a delta per record. The experiment is superseded when the
snapshot stage of the [Implementation Sequence](#implementation-sequence) lands: its build tag, its code and its
mechanism page are removed in that stage, and its optimization record is closed then. Whether shift records retain
less memory than today's snapshots over several versions is measured, not assumed.

### Units and Cost

No event of [Compute Units](../../../spec/runtime/parsing.md#compute-units) changes, and no item of
[Cost](../../../spec/runtime/parsing.md#cost) changes. Moves and copies of reused values are work of the Document
today, which no unit counts, and placing a shift is work of the Document as well.

The reads of a shifted value by an action are charged as every scalar operation of an action is: they count no unit,
and their number is bounded by the events of the action. An action body outside a lambda runs once for each
evaluation of its rule, which counts the call of the rule; a lambda body of `map`, `filter`, `foldl` or `foldr` runs
once for each element that the built-in visits, which counts 1 for the visit, the elements of a part that a run placed
under a distance included: a `map` over a shifted list visits and counts every element it applies `f` to, and the
elements of kept parts that it does not visit are not read. Each body is a fixed expression of the
grammar, so it reads at most a constant of the grammar of members and elements per run. A predicate runs within the
evaluation of its rule body in the same way. So the reads, and the shift objects they make, are at most
c · U.

The polls for cancellation and the memory limit count the steps of the Document's work
([Work of a Document Parse](../../../spec/runtime/documents.md#work-of-a-document-parse)), and a reuse no longer takes a
step for each node it moves. This changes the points at which a Document parse observes its context and memory, not
its units or its compute checks. The specification states only that a reuse counts toward the interval of those polls,
which stays true, and does not pin the points. The tests of the state package and the engine's mutants that
check the charging and the checkpoints of moves, and the move mutants of the Go library, check behavior that this
record removes; they are replaced by tests that a shift takes one step and that a reuse visits no node.

The text of the specification that names moves changes:

- **Compute Units, paragraph on Documents.** "moving or copying the values it reuses" becomes "bringing the positions
  of the values it reuses up to date".
- **Memory Limit.** It names shift objects among the node storage it counts ([Memory](#memory)).

### Amendment to Record 081

Record 081 keeps the result of an element-wise `map` on a reused span and takes it on later parses, moved by δ after a
length-changing edit. Its ranges are not always those of the element. By
[Value and Range Details](../../../spec/language/actions.md#value-and-range-details), the values that a `map` lambda
builds for an `int`, `string`, `bool` or `nil` element take the build range in effect where `map` is called: the range
of the rule body. A length-changing edit inside the list changes the end of that range, so neither keeping such a
value nor shifting it gives the value of a parse from scratch, before or after the edit. For
`map($xs, (v) => Bar{N: v})` over captured `int` elements, each `Bar` covers the rule body, and an insertion in one
element changes the end of every `Bar`. The length of the text is not the test: a same-length edit can move the end of
the rule body too, for example when it turns a trailing space into a character that the body's last `ws` stops before.

The correction belongs to record 081 and holds whether or not this record lands. An element-wise `map` occurrence
**reads the build range** when the type of its lambda's parameter admits an `int`, a `string`, a `bool` or `nil`. The
record of such an occurrence keeps the build range in effect when it built its result, resolved in the text of that
parse. The comparison is made per kept part: a part that the parse places under a distance d would give its values
that took the build range the recorded range shifted by d, so the parse takes the part only when the recorded range
plus d equals the build range in effect now, in the current text. Part 1 is compared with d = 0, and a part after an
edit before the rule with the δ of that edit, which shifts both ends of the build range alike. A part that fails the
comparison is evaluated again, `f` on each of its elements, and the occurrence records the new range for its result.
Each comparison is two integers per part, not per element.

A chunk of such a result carries a flag, **contains a build-range value**, set when one of its elements took the build
range, and its cached summary of ranges, such as the hull of its elements, leaves those values out. The hull of the
list is the hull of the chunks' summaries, joined with the build range in effect for the list when any chunk carries the
flag. All the values of one list that took the build range have that range, by the comparison above, so the hull is
exact, and a chunk shared with a part built under another build range carries no stale range. A `filter` returns
its elements as they are, so it never reads the build range; a lambda nested in a `map` over node elements uses the
range of the outer element and does not make the outer occurrence read it. The analysis of element-wise actions sets
the mark, the bytecode carries it beside the reads-positions bit, and load-time rule V3 checks it from the parameter
type. Record 081's expected Minilang units are unchanged, since its lists hold tuple nodes.

The units of a parse with such an occurrence differ from what record 081 first stated. Record 081 is amended
accordingly, and the correction lands in its units train.

### Documents: Reuse, Work and Bound

The specification changes as follows. Where an item depends on a decision, it says so.

[Parsing](../../../spec/runtime/documents.md#parsing), with Decision 2:

> Nodes that a parse returns are never changed by a later parse of the document. A later parse shares the nodes it
> reuses and places them at their new positions without changing them, so a tree from an earlier parse keeps the
> positions and the text of its revision, and it can be read, also from another goroutine, while the document edits
> and parses.

- The sentences that say that a later parse moves nodes in place, that a tree can be left partly moved, and that a tree
  must be cloned before the next parse to keep its positions, are removed.
- **No recycling.** No storage that a published result reaches is returned to a pool, reused by a later parse or
  written after publication. A string node holds its text, so `Text` of an earlier tree returns the text of its
  revision, and `Len` is the length that the node was built with. The lazy properties of TypeScript are written on
  first read in the single thread of their result; Go has no lazy property, and the chunked lists of record 081 are
  complete when they are published.
- **Typed Documents** (Decision 3): `Document.ParseValue` returns the typed view of the result of `Parse`; the text on
  its read-only shared values and `CloneValue` becomes the text on views and `Materialize`.

[Snapshots](../../../spec/runtime/documents.md#snapshots): `SnapshotNode` carries a distance; identity follows the
rule of identity; the field accessor reports a nil node field as a zero handle without a typed nil, since handles have
none; `Materialize` returns a `Node` graph. The sentence on freezing "shared node identities" refers to that rule.

[Change Notifications](../../../spec/runtime/documents.md#change-notifications): the sentence "`Parse` still returns
its mutable `Node`, which later parses of the document can change" becomes "`Parse` returns a `Node` that later parses
do not change, but which shares nodes with them". Output comparison compares sharing by the rule of identity.

[Reuse Model](../../../spec/runtime/documents.md#reuse-model): "every backend moves both" becomes "every backend brings
the positions of both up to date by placing the reused value under a shift".

[Work of a Document Parse](../../../spec/runtime/documents.md#work-of-a-document-parse): the paragraph **Moves** is
replaced by:

> **Shifts.** A lookup that finds an entry whose value an edit shifted places the value under one shift, at a constant
> number of units of work, and the entry keeps that shift. A run that reuses recorded iterations after the edit places
> the part that holds them under one distance, as part of the operation on the span. A parse visits no node of a
> reused value to bring its positions up to date. An action that reads a member or an element of a shifted value
> places the member under the same distance, at a constant number of units of work.

In the list of the operations of runs, "for an iteration after the edit, the move of its value" is removed.

[Bound of a Document Parse](../../../spec/runtime/documents.md#bound-of-a-document-parse):

- **M** is removed from the definitions and from item 3, which becomes c · (U + R + D + J). The sentence "M is at most
  c · U₀ (not implemented)" is removed.
- The paragraph after the items no longer names "a length-changing edit moves every later value that P reuses (M)".
- The list that follows "Until the bounds are implemented" loses the item on moves and the item on the TypeScript
  runtime, which copied a reused value at each reuse.
- With record 081, item 4 becomes c · (U + D + J + S · log₂(n + 2)), and its section on how the moves of kept parts
  count toward M is removed. The exclusion of generated Go `ParseValue` from item 4 is removed with Decision 3.

[Nodes and Values](../../../spec/runtime/nodes.md), with Decision 1 A:

- [The Go Type](../../../spec/runtime/nodes.md#the-go-type): the method set on `Node` values instead of pointers,
  `IsValid`, `Elem`, `Elems`, `Field` and `Fields` with `Node` results, and `Clone` returning `Node`. "A `*Node` is nil
  where a value is `nil`" becomes "the zero `Node` is invalid and stands where a value is `nil`".
- The `Field` and `Fields` rows: "A field value is a `*Node`, an `int`, a `string`, a `bool` or nil" becomes the
  field handles above.
- The `Clone` row loses the sentence on moved nodes, and gains: "a clone resolves every range and keeps sharing by
  identity".
- A new paragraph defines identity: a node of a result is a stored node with a distance; two `Node` values are equal
  exactly when both are equal; the same stored node at two distances is two nodes.
- [Traversal](../../../spec/runtime/nodes.md#traversal): `WalkVisit.Value` and `WalkVisit.Node` become one `Node`, and
  `Parent` a `Node`.

[Generated Parsers](../../../spec/runtime/generated-parsers.md): the Go entry points return `Node`; the TypeScript
Document no longer "returns a reused result whose position an edit moved in copies"; the typed Document as in
Decision 3.

[Evaluations of Rules](../../../spec/runtime/parsing.md#evaluations-of-rules), the growth comparison: "two values that
are one value, built once and held by both results" becomes "two values that denote the same node, a stored node at
the same distance"; a box is equal only to a value that denotes the same box; ranges are compared resolved; and a
shift that a Document places is not a composite and does not count toward the cap of 64 pairs
([Identity Inside the Runtime](#identity-inside-the-runtime)). The paragraph of change notifications on graph sharing
compares sharing by the same rule.

[Compute Units](../../../spec/runtime/parsing.md#compute-units) and
[Memory Limit](../../../spec/runtime/parsing.md#memory-limit): as in [Units and Cost](#units-and-cost) and
[Memory](#memory).

### Proof of the Work Bound

The proof is part of this record's requirement, and the paper proofs of the specification take it over with the
specification change.

**Setting.** P is a Document parse of text t after edits. A **kept value** is a value that the Document keeps for reuse:
the value of a memo entry, a recorded iteration of a run, or a part of a kept result of record 081. Each kept value
holds a stored value and a distance, and it is **current** for a text when resolving it gives the value that evaluating
again at its current position in that text gives.

**Lemma 1 (normal form).** Every slot holds a stored node or one shift of a stored node, and every inner chunk entry
holds a chunk. *Proof.* A shift is made only by the composition rule, which unwraps a shift before adding its distance,
and a stored node is never a shift. Splits, joins and rebalancing copy entries with their distances and wrap moved
leaf slots by the same rule. ∎

**Lemma 2 (containment).** Let an evaluation at p have examined range [l, h). Every range [s, e) of a node that its
value reaches, resolved in the text of the evaluation, satisfies l ≤ s ≤ e ≤ h. *Proof.* By induction on the
evaluation, over the ways a node enters the value:

- *Matched nodes:* string, tuple and list nodes, the nodes of a capture, and the unit. A node starts at a position the
  evaluation reached, at least p ≥ l. If it is not empty, the evaluation matched the character before its end, which
  examines that slot, so e ≤ h. If it is empty, e = s, which is at most the end of the evaluation, and that end is at
  most h because the last character the evaluation matched was examined, or the end is p ≤ h when it matched none.
- *Lookahead captures.* A lookahead is part of the evaluation and its examined slots are the evaluation's, so the
  matched case applies to the nodes it captures, although the evaluation does not advance over them.
- *Error values of `#recover`.* The value covers the input that the skip expression matched, whose characters the
  evaluation examined, so the matched case applies.
- *Missing-token insertions.* An insertion is an empty node at a position that the evaluation reached, within
  [p, end], so the empty case applies.
- *Values that actions build.* A struct, a value node or a list built by an action takes the build range, which is the
  range of the rule body or of a visited element ([Value and Range Details](../../../spec/language/actions.md#value-and-range-details)),
  or the hull of its node fields or elements. All of these are ranges of nodes that the evaluation reaches or of the
  evaluation itself. Variables hold only `int`, `string` and `bool` values, so no node enters through them.
- *Reused values.* A value that a call within the evaluation reused is the value of an evaluation whose examined range
  lies within [l, h), since the examined range of an evaluation includes that of every call within it. The induction
  applies to it. ∎

**Lemma 3 (current kept values).** At every point of P, every kept value that P can reuse is current for t, and every
reference reached from the root of the result of P resolves to the range of the corresponding node of the value that
evaluating again gives. *Proof.* By induction on the parses of the Document, and within P on the order in which values
are built.

- *Unchanged.* An edit of [a, b) by δ keeps an entry unchanged when h ≤ a. By Lemma 2 every range of its value lies at
  or before a, where t did not change, so the value is current without a distance.
- *Shifted.* The edit shifts an entry by δ when l ≥ b and the evaluation is position-free. By Lemma 2 every range of
  its value lies at or after b, where t moved by δ, and position-free means that no range is held as a number. Its
  definition also excludes an outcome with recovered errors, whose lines and columns depend on positions, so
  error values of `#recover` reach this case only as values kept unchanged or built again. The
  shift ⟨v, δ⟩ adds δ to the resolution of every reference below it, by the rule of following an edge, which is the
  shifted outcome of the Reuse Model. Kept values with older distances compose by the normal form.
- *Built.* A node that P builds holds its range in t, and nothing between it and the nodes P built above it is a
  shift. Its slots hold current values by the induction.
- *Two distances.* Suppose a stored node x is reached at two distances in one result. Take the first edit since x was
  built at which the two paths' distances differ: one path was kept and the other shifted by it. Both hold x, so by
  Lemma 2 every range of x and of what it reaches lies at or before a and at or after b. So a = b, the edit is a pure
  insertion, and every such range is empty at a. A parse from scratch of t builds one such node at the end of the kept
  value and one at the start of the shifted one, at positions that differ by δ, and the two references resolve to those
  positions. So the rule of identity gives exactly two nodes where the parse from scratch has two positions. ∎

**Lemma 4 (work of shifts).** P places at most one shift for each memo hit on a shifted entry, one distance for each run
part that it resumes after the edit, one for each kept part that it takes, and one shift object for each member or
element that an action reads from a shifted value, plus at most 32 shift objects and 32 additions for each node that a
split, join or rebalance of a chunked list copies. Each costs constant work. *Proof.* Memo hits count one unit each. A
resumed run has at most two parts and belongs to an evaluated rule body. The reads are at most c · U by
[Units and Cost](#units-and-cost). The operations on chunked lists are those of record 081, whose number is bounded by
its spans S, and Lemma 1's rules add a constant per copied node. So the work of shifts is at most c · (U + S), and
without record 081 at most c · (U + R), with one shift per resumed iteration after the edit. ∎

**Theorem.** On every Document backend, the work of P is at most c · (U + R + D + J), and, with record 081, for a
`Parse` without a snapshot or change notifications, at most c · (U + D + J + S · log₂(n + 2)).

*Proof.* The work of P is the work of today's bound less the moves and plus the shifts. The moves are removed entirely:
P visits no node of a kept value, no node carries a generation to replay, and no empty node is copied for a move. The
shifts are within c · (U + S) by Lemma 4, and the remaining terms are those of today's items 3 and 4. The application
of pending edits to an entry when a lookup finds it, at most 128 edits, is unchanged. For generated Go
`Document.ParseValue`, Decision 3 makes it `Parse` and a constant-time view, so the same bound holds. The constant c
depends on the grammar and the backend only. ∎

Reading after the parse is outside the bounds, as the first read of a TypeScript `children` is. Each accessor call
follows one edge, at constant cost plus the descent of a chunked list.

### Interaction with Record 081

- **Lists.** A part is placed under a distance on the entry that holds it ([Chunked Lists](#chunked-lists)).
- **Kept results.** A kept part of an occurrence that reads no position and does not read the build range is taken
  under the distance of the run part it follows. The values that `f` built from node elements take their ranges from
  the elements, so they follow them. Occurrences that read positions or the build range are reused only after a
  same-length edit, or for occurrences that read positions also on the part before the edit.
- **Moves in record 081.** Its section on how the move of a kept part counts toward M is removed: a kept part is placed
  under a distance and nothing in it is visited. Decision 4 of record 081, reusing moved elements after a
  length-changing edit, still holds.
- **Order.** This record does not need record 081 to land first. Before it, a resumed run places one shift per reused
  iteration after the edit, which is within R, and only item 3 holds without M. Item 4 and S exist only with record
  081's spans.

### Memory

Memory is accounted exactly. The memory limit counts, in both builds, the storage that a parse
takes into use as it takes it:

- **Default build.** Each shift object counts as one node of node storage, and each chunk entry's distance as part of
  the chunk it belongs to. Shifts are at most c · (U + S) per parse, by Lemma 4.
- **Reference build** (see [Classification](#classification)). Each copied node counts as node storage, the M copies
  included. They are real storage, and nothing bounds them by the units.
- **Retained bytes.** A Document counts the storage it retains as it does today, for the values that its entries and
  records reach, in the form each build holds them.

The two builds therefore count different bytes, and with a memory limit between their counts one can fail where the
other does not, or drop history at a different parse. The parity tests of the reference control run without a binding
memory limit; a separate test checks each build's count against its own allocation.

Other effects:

- **Nodes.** A node no longer carries the edit count of its positions. The saving depends on the layout and is
  measured.
- **Go handles** are 16 bytes on 64-bit hosts in the reader's variables. Stored graphs hold pointers, not handles.
- **TypeScript views.** One object per view that the parse places or a reader reads, and one map per parse result.
- **Typed Go Documents** keep one Node history instead of a Node history and a typed one.
- **Snapshots.** `SnapshotNode` grows from 24 to 32 bytes on 64-bit hosts.

### Classification

Under [record 080](080-optimization-management.md):

- **The specification part.** The rule of identity, the contract that earlier trees keep their positions (Decision 2),
  the typed view of a Document (Decision 3) and the bound without M are normative and have no setting.
- **R230, Shifted Document Values.** Shifts, chunk-entry distances, Go handles and TypeScript views are a runtime
  mechanism. (Amended 2026-12-07: the ID first written here, R200, was already assigned to another
  mechanism.)
  - **Classification:** optimization.
  - **Reach:** closure, recursive VM, iterative VM, Go Node, typed Go Document and TypeScript Documents, and the
    engine's snapshots.
  - **Control:** a reference control, the build tag `sxir_reference_document_copies`. It copies a reused value with its
    ranges resolved and its sharing kept, so it meets the same contract, including unchanged earlier trees. The tag
    selects the copying form in the engine, in the Go library and in the TypeScript library that the generator embeds.
  - **Parity:** printed configurations, results with their identities, statistics and units are compared across the
    two builds, without a binding memory limit ([Memory](#memory)).
  - **Why no setting:** the form is chosen inside the runtime libraries, and a setting would add a test on the path of
    every reuse.
- **R090, Moving Document Trees.** With Decision 2 A, in-place moves break the contract that earlier trees keep their
  positions, so R090 is removed, superseded by R230, and its evidence records stay. With Decision 2 B, R090 stays as
  the reference control of R230 instead of copies, which is cheaper to run and keeps the memory counts closer.
- **R160, Relative Snapshot Position Overlays.** Superseded when the snapshot stage lands: its record takes the status
  Rejected then, with the revisit condition "the snapshot graph no longer freezes the shifts of the live graph", and
  carries the ID.

### Compatibility and Backend Support

- **Go `Node` API.** With Decision 1 A, every Go caller that holds a `*value.Node` changes to `value.Node`, `n == nil`
  becomes `!n.IsValid()`, a field read changes from a type switch on `any` to a `Node`, and `WalkVisit` has one `Node`.
  Before the first release this is a breaking change like others. The first stage is that break on its own: it changes
  every caller, guide, cookbook recipe, tutorial lesson and example, the playground and the ready-made parsers, with a
  migration section in the Go API documentation that lists the old and new spellings.
- **Generated Go.** The entry points return `Node`, and the protocol of the value representation changes, so
  generated parsers and generated copies of the library must be regenerated.
- **Typed Go.** With Decision 3 A, `Document.ParseValue` returns views; `ParseValue` outside a Document is unchanged.
- **TypeScript.** The `Node` interface and the typed interfaces are unchanged. Nodes of a Document can be view objects
  with lazy `children` and `fields`, which differ only to readers of property descriptors (Decision 4).
- **Bytecode.** Unchanged ([Runtime Representation](#runtime-representation)).

### Measurement Plan

Deterministic, from the metrics program and tests, on the same source with and without the reference control:

- **Work counters.** The number of nodes that the Document's work visits to bring reused values up to date (0 after
  the change) and the number of shifts placed, at 25,000 and 100,000 lines for the same edit, so that independence
  from the size is shown, not inferred.
- **Allocations of a reparse** after same-length and length-changing edits, on every backend.
- **`Document` memory ÷ tree** on the settings, CSV and Minilang workloads, typed Minilang included.

Timed, in a measurement window, with the method of [Performance](../../performance.md):

- **Document edit latency.** Mean, p50 and p99 of the edit and reparse at 100,000 lines, same-length and
  length-changing, on the closure engine, both VMs, generated Go, generated typed Go and generated TypeScript, for
  CSV and Minilang. Acceptance: a length-changing p99 within the 2 ms stretch target on every backend, and a
  length-changing p50 and p99 at most 1.5 times those of a same-length edit on the same backend.
- **Readers.** A full walk that reads `Start` and `End` of every node, and a read of the nodes around the edit, after a
  length-changing edit, before and after the change; JSON encoding of the result; the same through typed views.
- **Ordinary parses.** The `Parse` rows of the scoreboard and a walk of the result. Acceptance: no slowdown beyond the
  noise of the window, which measures the cost of the slot test and of handles.
- **Snapshots.** The snapshot benchmarks and the retained-memory harness that measured the overlay experiment: capture
  after prefix and middle edits, indexed `Child(j).End()` reads, and retention windows of 1, 3 and all versions,
  against today's default.

The optimization record of R230 reports these numbers and decides its state.

## Decisions

These decisions were made on 2026-11-30. This section records the options considered and the reasons for the choices
made; each was decided as recommended.

### 1. The Go Reference to a Node

**Decided:** A (2026-11-30).

- **A, recommended: a value handle.** `value.Node` becomes a comparable 16-byte value (pointer, 32-bit distance, 32-bit field index).
  - No read allocates, field reads included, and a node has one handle value, so identity and map keys need no cache.
  - Concurrent reads are safe, since nothing is written on read.
  - It reads as `SnapshotNode` already does.
  - It changes the type of every node in the Go API, `nil` tests, and field reads from `any` to `Node`. A caller that
    puts a handle in an `any` allocates.
- **B: pointers with view nodes.** `*value.Node` stays.
  - No caller changes, and field reads stay `any`.
  - A read below a shift allocates a view on first access, and a map per result keyed by the stored node and the
    distance keeps one view per node, published atomically for concurrent readers.
  - A reader that walks a shifted tree pays an allocation and a map operation per node it reaches below a shift.

A gives the fastest reads and the simplest invariant at the cost of the largest API change. B keeps the API and puts an
allocation, a map and an atomic on the reader's path below shifts.

### 2. Earlier Trees Keep Their Positions

**Decided:** A (2026-11-30).

- **A, recommended: guarantee it.** A tree that a parse returned keeps its positions and its text after later parses,
  on every backend. Shifts give it at no cost; generated typed Go and TypeScript already copy instead of moving. A
  reader can keep and read the previous tree, from another goroutine too, while the Document parses, and needs no
  `Clone` for that. R090 is removed, and the reference control copies.
- **B: keep the positions unspecified**, as today. R090 can stay as the reference control, but readers keep cloning,
  and no backend needs the freedom.

### 3. The Typed Result of a Document

**Decided:** A (2026-11-30).

The property that changes is that typed Go Document results are plain data.

- **A, recommended: typed views for Documents.** `Document.ParseValue` returns generated read-only views over the Node
  result, with methods for fields, `Start`, `End` and `Materialize`; ordinary `ParseValue` keeps plain values.
  - Typed Documents meet the same bound and target as Node Documents, resume runs, and keep one history.
  - A typed Document result is no longer a struct with exported fields and slices; code that passes it to functions
    that take the plain types calls `Materialize`.
  - The generator writes a view type for each typed type of a grammar generated with `-document -types`. Such a
    grammar always has the Node path, since `-typed-only` is rejected with `-document`, and its views also wrap the
    result of an ordinary `Parse`.
  - Views and plain structs do not share a generated read interface: a field and a method cannot share a name in Go,
    and children returned through an interface allocate at every read
    ([Typed Values](#typed-values)). Code that wants one shape for both kinds of parse uses views.
  - A scalar field method returns the Go scalar without a range, as the plain field does; a scalar list element keeps
    its own range on the Node path. Each view holds one 16-byte handle with a 32-bit distance and field index.
- **B: typed views for every typed entry point.** One family of types per grammar, but ordinary `ParseValue` loses
  plain data and its direct typed building, which serves the batch and memory targets of typed parsing.
- **C: plain typed values with copies**, as today. It keeps the plain-data property, and typed Documents keep M and do
  not meet the latency target.

### 4. TypeScript View Objects

**Decided:** A (2026-11-30).

- **A, recommended: lazy own accessors**, extending Decision 3 of record 081 from the `children` of chunked lists to
  `children` and `fields` of every view and to the typed objects of a Document. Reparse work stays constant per shift,
  and every reader of values sees the keys and values of a node built from scratch. Readers of property descriptors can
  see the accessor before the first read, as record 081 already accepts.
- **B: eager views of children.** Each view builds the views of its children when it is made. Every view is then a
  plain data object, but a shift costs work in proportion to the children of the shifted node, which brings back work
  that grows with the document for wide nodes.

The correction of [Amendment to Record 081](#amendment-to-record-081), which changes the units of record 081 for one
class of occurrences, was agreed on 2026-11-30 and is applied to record 081.

## Alternatives Considered

- **Moving in place, as today.** Constant memory per node, but the work is M, and it changes earlier trees. Rejected.
- **Copying each reused value, as typed Go and TypeScript do.** It keeps earlier trees, but its work and allocation are
  also M. Kept as the reference control.
- **Lazy moves.** A shifted value records a pending distance and pushes it to its children when a reader reads them.
  Rejected: a read writes to the shared graph, so concurrent reads race; a node shared by two shifted parents needs a
  generation to avoid moving twice; and a node of an insertion point that a result holds at two distances cannot hold
  both.
- **Anchors that nodes point up to.** Each reused value gets an anchor, nodes hold positions relative to it, and anchors
  point to the anchor of their parent. Rejected: a value that a memo hit places in two parents needs two parents, and
  moving its anchor to the latest one breaks the other; a chain through an anchor of a parent that a later parse does
  not reuse resolves to a stale position.
- **Positions relative to pieces of the text.** A node holds its piece and its offset in it, as editors anchor marks
  in a piece tree. Rejected: every node of every Document parse must find its piece when it is built, a piece that an
  edit splits invalidates the offsets in it unless pieces are kept by their insertion with an index, every read costs
  a logarithmic search, and an empty node of an insertion point would need two anchors.
- **Offsets on every edge.** Each parent holds the offsets of its children relative to its own start. It handles
  sharing and needs no shifts, but every edge of every parse, ordinary ones included, gains an offset. Rejected: shifts
  carry the same information only where a reuse needs it.
- **Overlays per snapshot version.** The private experiment above. It leaves the live parse with M. Superseded.
- **Relative positions for the parse only, with absolute positions restored at publication.** Restoring them visits
  every node of the result, which is M again. Rejected.
- **For typed values, a Document-level table of offsets read by `Span` methods.** A typed value would hold its frame
  range and the parse that built it, and `Start` would map it through the edits since. Rejected: a value reached at two
  distances, at an insertion point or through two parents, has two positions that the value alone cannot tell apart; an
  earlier result would read the positions of the current text; and mapping a position through the edits since a parse
  costs in proportion to those edits, up to the length of the log.
- **For typed values, positions relative to the parent with generated `Start` and `End` methods.** A method needs the
  absolute position of the parent, so each value would point to one parent. Rejected: shared values have several, and
  passing the parent's position down is what a view does.
- **For typed values, plain structs materialized lazily per accessed subtree.** Go fields cannot be filled when they
  are first read, so a lazy subtree needs accessor methods, which is a view, and materializing on access allocates on
  every read. The views of Decision 3 keep `Materialize` for code that needs plain values.
- **For typed values, handle types in plain structs.** Child fields of a handle type, such as a reference to `Expr`,
  would carry the distance. It keeps exported fields but loses plain data as much as views do, and still needs the
  plain types for ordinary parses. Rejected in favor of views.

## Implementation Sequence

The main branch never states a contract that no backend implements. No unit changes, so there is no units train of this
record; the correction of record 081 lands in record 081's train.

1. **The Go node reference** (after Decision 1). A breaking change on its own: the public type, every caller, guide,
   example, generated entry point and ready-made parser change; no position or result changes, and the scoreboard's
   `Parse` and walk rows show no slowdown.
2. **Shifts in the Go runtime** that the engine and generated Go share: memo hits, run parts, chunk-entry distances and
   action reads (see [Interaction with Record 081](#interaction-with-record-081), Order); the per-node edit count, the
   replay of edits per node and the copies of empty nodes removed; the reference control added with its parity tests;
   the move tests replaced; the protocol of the value representation advanced. The stage lands only if the measured
   gate of ordinary parses holds: the `Parse` and walk rows of the scoreboard show no slowdown from the reserved-kind
   test of slots beyond the noise of the window ([Measurement Plan](#measurement-plan)); a slowdown sends the
   representation back to this record.
3. **Typed views of Go Documents** (after Decision 3): the generated view types, `Document.ParseValue` over `Parse`,
   the typed memo and runs of the Document removed. Implemented: the views of
   [Typed Views](../../../spec/runtime/generated-parsers.md#typed-views); the typed memo, its runs, moves and copies,
   and the operation of the Exec IR that counted its evaluations are removed. `MaterializeValue` and `Materialize`
   return the plain typed value on a bounded stack ([log 255](../../optimizations/logs/255-typed-views-of-go-documents.md)).
4. **TypeScript views**, with the identity map and the lazy accessors, for nodes and for typed objects; the copy at
   each reuse removed.
5. **The specification and the documents** listed above, and the Document item of the strategy. They land with stage
   4, the last backend, since the contract of Decision 2 and the bound without M hold only then. (Amended 2026-12-24:
   they land per stage instead, from stage 2 on. The specification states the shifts of the backends that place
   reused values under a shift and drops M, and lists what a later stage removes as work that exceeds the bound: the
   copies of the typed Go and TypeScript Documents until stages 3 and 4, and the reads of the elements of a shifted
   list and of the children of a shifted node until they take constant work. Decision 2 holds on every backend from stage 2 on, since the
   copying backends copy and change no stored node.)
6. **Snapshots**: shift records and handles with a distance; the overlay experiment's tag, code and page removed and
   its record closed as superseded.
7. **The optimization record of R230**, with the counts and the timing of the measurement plan.

Each stage keeps the comparison of every Document parse with a parse from scratch under random edits, and the edit
fuzzer.

## Testing

- **Results and identity.** Every Document parse against a parse from scratch, under seeded random edits and the edit
  fuzzer, on every backend, comparing ranges and identities.
- **Insertion points.** The grammar of [Insertion Points](#insertion-points), with an insertion at p: the result holds
  x at two distances, two distinct handles in Go and two views in TypeScript, at p and p + δ, as from scratch. Also
  values that end and start at an insertion point with empty nodes captured in a lookahead.
- **Earlier trees.** A tree kept across several length-changing edits and parses keeps its positions and texts on every
  backend; under the race detector, a goroutine reads the previous tree while the Document parses, and after
  `ResetHistory`.
- **Sharing.** A struct that holds one capture twice, a value captured in a lookahead and matched again, and a memo
  value that two reused values share at one position: equal handles in Go and one view in TypeScript.
- **Normal form.** No shift holds a shift, after repeated length-changing edits that reuse the same value. An
  insertion followed by a deletion of the same length before a reused value brings its distance back to 0: the value
  is reached as its bare stored node, and a node that one path reaches at distance 0 directly and another through
  shifts that cancel is one node.
- **Identity inside the runtime.** Growths whose recorded and new results hold the same shifted value through
  separate action reads find them equal without looking inside, and count the same units and the same pairs toward
  the cap of 64 as the reference build; a growth comparison near the cap with shifted composites; change
  notifications with shared shifted values; the same against the reference build with two reused values that share a
  stored node.
- **Actions.** An action evaluated again that reads `.Start`, `.End`, members, elements and `text` of a reused shifted
  value, and a `map` over a shifted list.
- **Chunked lists.** Splits, joins and rebalancing inside and across shifted parts, checked against a flat list.
- **Kept results.** `map($xs, (v) => Bar{N: v})` over captured `int` elements, with a length-changing edit inside
  the rule: the occurrence reads the build range, reuses nothing after the edit, and every `Bar` covers the new rule
  body; the same with a same-length edit that leaves the rule body's range unchanged, where it reuses its result; and
  a same-length edit that moves the end of the rule body, where it does not. A kept part of node elements under a
  part's distance.
- **Typed views.** Every view method against the plain value that `Materialize` and ordinary `ParseValue` give, after
  random edits; join views; `any` values; views of an earlier result after later parses.
- **Work.** The counter of nodes visited to bring reused values up to date is 0, and the number of shifts is the same at
  25,000 and 100,000 lines for the same edit.
- **Memory.** Each build's memory count against its own allocation, and the reference parity without a binding limit.
- **Snapshots.** Records of reused values shared after a prefix insertion; the two nodes of an insertion point as two
  handles; `Materialize` and handles resolve the ranges of the live graph.
- **Mutants that a test must kill:**
  - a shift not placed, or placed on a value kept unchanged before the edit;
  - a shift of a shift that adds a distance twice;
  - identity keyed by the stored node alone, which merges the two nodes of an insertion point;
  - a distance lost when a chunked list splits, joins or rebalances at a shifted part;
  - an entry that does not keep the shift it returned, so that a second hit returns a different one;
  - a kept result reused after a length-changing edit by an occurrence that reads the build range;
  - a kept result reused after a same-length edit that moves the end of the rule, by an occurrence that reads the
    build range;
  - an identity test by pointer instead of by reference, which finds two reads of one shifted value different;
  - a shift object counted as a pair toward the cap of the growth comparison;
  - a TypeScript view made twice for one node of one result, or an action read that triggers a lazy property;
  - a later parse that changes a node of an earlier tree.

## Limitations and Open Questions

- **Readers** that read the whole tree after each parse do work in proportion to it. Change notifications report that
  an outcome changed, not where; a consumer that wants to read only what changed has no such report yet.
- **Unified handles.** With Decision 1 A, a Document result and a `Snapshot` both read through handles, and the
  remaining difference is that a snapshot freezes field values and holds the text and the diagnostic together. Whether
  `Snapshot` can then share the live graph instead of freezing a copy is a question for a later record.
