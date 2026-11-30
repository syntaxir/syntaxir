# 082. Relative Positions of Reused Values

- **Status**: Proposed
- **Author**: @ornew
- **Date**: 2026-11-30

## Summary

A Document parse after a length-changing edit reuses the values of the text after the edit, and their positions
change by the length of the edit. Today every backend brings those positions up to date node by node: the engine and
generated Go move each node of a reused value in place, and generated TypeScript copies it. That work is the moved size
M of [Bound of a Document Parse](../../../spec/runtime/documents.md#bound-of-a-document-parse). It grows with the part of
the tree after the edit, and it is the largest cost of a length-changing reparse that remains after
[record 081](081-incremental-list-actions.md).

This record removes M from the Node backends. A node keeps the range it was built with, in the coordinates of the text
of the parse that built it. A reuse that an edit shifted places the value under one **shift**, a record of the value
and the distance that its positions moved. A position is resolved on the way down from the root: it is the range that
the node holds plus the shifts on the path to it. The parse visits no node of a reused value, and no later parse
changes a node.

- **Work.** Bringing a reused value up to date is constant work per reuse: one shift for each memo hit, run part and
  kept part that an edit shifted. Items 3 and 4 of the bound lose the term M on every Node backend.
- **Units.** No event changes. The units of every parse are what they are today, on every backend.
- **Results.** A tree that a parse returned keeps its positions after later parses (Decision 2).
- **Readers.** A Go reader resolves positions through a value handle (Decision 1); a TypeScript reader reads view
  objects whose positions are own properties. A reader pays for what it reads, as with any tree.
- **Typed values** of generated Go stay plain data with position fields, and their Document copies what it moves, as
  today (Decision 3).
- **Snapshots** freeze the shifts of the live graph, so records that a length-changing edit shifted are shared with the
  previous snapshot. This replaces the relative snapshot position overlays experiment, whose code is removed.

## Motivation

[Reuse Model](../../../spec/runtime/documents.md#reuse-model) keeps a memo entry after an edit of [a, b) by δ when its
examined range ends at or before a, and shifts it by δ when the range starts at or after b and the evaluation is
position-free. A run resumes the recorded iterations after the edit shifted by δ under the same condition. The value
of a shifted entry or iteration is the same value with every position increased by δ.
[Work of a Document Parse](../../../spec/runtime/documents.md#work-of-a-document-parse) lets a backend move that value
or copy it, at one unit of work for each node and for each child and field:

- **The engine and generated Go `Parse`** move the nodes of a reused value in place. Each node carries the number of
  edits that its positions account for. A move replays the edits that a node does not account for, and copies every
  node that starts where it ends, since such a node at an insertion point can belong to a value before the insertion
  and to one after it at the same time.
- **Generated Go `Document.ParseValue`** copies a reused typed value whose positions moved, with the sharing within it.
- **Generated TypeScript** copies a reused value at each reuse.

A length-changing edit near the start of a text shifts almost every value of the text, so M is about the size of the
whole tree. The measurements below are those of the edit benchmark of the scoreboard at 100,000 lines of the
`settings_lines` grammar, 200 operations, with `-memprofilerate=1`:

| Backend | Edit | B/op | allocs/op | Mean | p50 |
|:--|:--|--:|--:|--:|--:|
| Closure engine | Same length | 0.98 MB | 48 | 17 ms | 1.7 ms |
| Closure engine | Length-changing | 0.96 MB | 42 | 25 ms | 5.7 ms |
| Generated Go | Same length | 23.3 MB | 47 | 114 ms | 41 ms |
| Generated Go | Length-changing | 54.7 MB | 1,338 | 670 ms | 530 ms |

The allocation profile of the generated Go Document attributes 28.7 MB per operation of its length-changing edits to
the moves of reused nodes; the closure engine moves in place and allocates little, but its p50 is 3.4 times that of a
same-length edit. On the Document latency row of the performance targets ([Strategy](../../strategy.md)), the 99th
percentile of a length-changing edit and reparse at 100,000 lines is 10.1 to 19.1 ms on the engine backends, 52 ms in
generated Go and 321 ms in generated typed Go on Minilang, against a stretch target of 2 ms. The mechanism that the
target names is "edits and reparses that do not grow with the document". After record 081 removes the term R for a
`Parse`, M is the term that still grows with it.

Moving nodes in place has two further costs:

- **Earlier trees change.** The specification leaves the positions of a tree from an earlier parse unspecified once
  a later parse has started ([Parsing](../../../spec/runtime/documents.md#parsing)). A reader that needs the old tree
  must `Clone` it before the next parse, and no reader can read a tree while the Document parses.
- **A generation in every node.** Each node of every parse carries the edit count of its positions, which only a
  Document reads.

## Goals

- **Work.** After any edit, the work of a Document `Parse` contains no term that grows with the size of the values it
  reuses. Bringing a reused value up to date costs constant work for each memo hit, resumed run part and kept part,
  on the three engine backends, generated Go `Parse` and generated TypeScript `parse`.
- **Same units.** No event of [Compute Units](../../../spec/runtime/parsing.md#compute-units) changes. The units stay
  exact and identical on every backend and under every [optimization
  setting](../../../spec/runtime/optimization-settings.md).
- **Same results.** Every parse returns what a parse of its text from scratch returns, including which nodes are
  shared ([Reuse](../../../spec/runtime/documents.md#reuse)).
- **Constant reads.** Reading a position, an element or a field costs constant time on every backend, apart from the
  descent of a chunked list of record 081.
- **Ordinary parses unchanged.** A parse outside a Document builds the same nodes as today and reads them as fast.
- **One model on every backend.** The engine, generated Go and generated TypeScript resolve positions the same way,
  in the form that is natural to each host language.

## Non-Goals

- **Typed values.** Typed values of generated Go and TypeScript keep absolute positions in plain fields. Generated Go
  `Document.ParseValue` keeps copying the values it shifts (Decision 3).
- **Position-reading evaluations.** An evaluation that reads `.Start` or `.End` is still dropped by any edit that
  shifts it. Its result holds positions as numbers, which no shift can follow.
- **Readers that read everything.** A reader that reads the positions of every node after each parse does work in
  proportion to the tree, as reading any tree does. The work moves from the parse to the reader; it does not vanish.
- **Snapshot capture and change notifications.** Their work stays proportional to the graph they capture, outside the
  bounds ([Snapshots](../../../spec/runtime/documents.md#snapshots)).
- **Relative positions in the language.** An action that reads a length (`.End` minus `.Start`) is still
  position-reading. Deciding which reads are invariant under a shift is a separate question.

## Design

### Frames and Shifts

Every node is built by one parse and holds its range in the coordinates of the text of that parse: its **frame**. A
node is never changed after the evaluation that built it returns it. No node carries a generation.

A **shift** ⟨v, δ⟩ is a value that stands for v with every position of v, and of every value that v reaches,
increased by δ. A shift is a slot of the graph, not a node: it appears where a child, an element, a field or a part of
a list holds a value, and it is never returned as a node.

- **Normal form.** A shift never holds a shift: building ⟨⟨v, δ₁⟩, δ₂⟩ gives ⟨v, δ₁ + δ₂⟩, and ⟨v, 0⟩ is v. Building a
  shift is constant work.
- **Resolution.** A node reached from a root along a path has the range it holds plus the sum of the distances of the
  shifts on the path. By the normal form, at most one shift lies between two nodes of a path, so following one edge
  adds at most one distance.
- **Path independence.** Every path from a root that the Document publishes or keeps to a node resolves to the same
  range (proved below). So a node has one position in a result, whichever way a reader reaches it.

Shifts are placed by a reuse after an edit, and nowhere else:

- **A memo hit on a shifted entry.** The entry holds its value as it was when the entry was stored or last found,
  and the distance that the edits since then shifted it (the Reuse Model already keeps it). The hit returns ⟨v, δ⟩ and
  the entry keeps that shift, so that a later hit in the same parse returns the same one.
- **A resumed run part after the edit.** The part of the recorded iterations that a run reuses after the edit is
  placed under one shift, as one slot of the chunked list of record 081. Its elements are not visited.
- **A kept part of an element-wise occurrence.** The part of a kept result that follows a shifted run part is placed
  under the same distance. The values that `f` built take their ranges from the element
  ([Value and Range Details](../../../spec/language/actions.md#value-and-range-details)), so they follow it.
- **A value read from a shifted value by the parse.** An action that reads a member or an element of a shifted value
  receives the member under the same shift. That is constant work per read, and the read belongs to an evaluated
  action.

A parse outside a Document places no shift, so its graph has none.

### Example

A Document holds the lines of a settings file, one element of the top-level repetition for each line. The user
inserts one digit in line 1, so δ = 1. The reparse evaluates the start rule and line 1 again, and resumes the run of
lines 2 to 100,000 as one part after the edit.

| Value | Before (move) | After (shift) |
|:--|:--|:--|
| The list of lines | Built again; elements 2 to 100,000 shared | Built again; one part holds elements 2 to 100,000 |
| Elements 2 to 100,000 and their nodes | Every node moved by 1 in place | Unchanged; the part is held under ⟨part, 1⟩ |
| `Start` of line 50 | The stored position, updated by the move | The stored position plus 1, added while descending |
| The tree that the previous parse returned | Positions after line 1 moved by 1 | Unchanged |

The work of the parse no longer depends on the number of lines after the edit, apart from the descent of the chunked
list. A second insertion of one digit in line 1 composes the distance of the part to 2 when the run resumes again.

### Reading Positions in Go

How Go readers reach nodes is Decision 1. The recommended form, a value handle, works as follows.

- **The handle.** `value.Node` becomes a comparable value: a reference to a node and the distance that applies to it.
  Its zero value is the nil value. `Start` and `End` return the range of the node plus the distance. `Elem`, `Elems`,
  `Field` and `Fields` return handles whose distance is the handle's plus the distance of a shift in the slot they
  read. Nothing is allocated.
- **Fields.** `Field` returns a `Node`, and a scalar field is a `KindValue` node, as a scalar element of a list
  already is. A handle in an `any` would allocate at every read.
- **Identity.** Two handles are equal when they refer to the same node with the same distance. By path independence,
  every path to a node in one result gives equal handles, so sharing is what a parse from scratch gives, and a handle
  is a valid map key.
- **Inside the runtime.** The engine, its VMs and the Go library keep plain references while they parse. The handle is
  the public form, built when a result is published or read.
- **Other readers.** `Walk`, `Cursor`, `Clone`, `String` and `WriteJSON` read through handles. `Clone` returns a graph
  without shifts, with every range resolved.
- **Generated Go.** The Go library is the engine's runtime, so generated `Parse` and `Document.Parse` return the same
  handles. The node representation changes, so the protocol of the value representation that a generated copy of the
  library builds against changes too.

The alternative, which keeps `*value.Node` pointers, answers a read below a shift with a **view**: a node allocated on
the first read, holding the target and the distance, cached so that later reads return the same pointer. The cache
must give one view to a node however it is reached, so that sharing matches a parse from scratch, and it must be
published atomically, so that concurrent readers stay safe. It is a map per result, filled as readers read.

### Reading Positions in TypeScript

A TypeScript `Node` is a plain object whose `start` and `end` are own properties, and JavaScript has no value handles.
A reused node under a shift is therefore seen through a **view object**:

- **Creation.** A shift that the parse places is a view object: it has the own properties of the node in the same key
  order, with `start` and `end` resolved. Making it is constant work.
- **Children and fields.** `children` and `fields` of a view are lazy own accessors, as `children` of a chunked list in
  record 081 (Decision 3 there): the first read builds the views of the elements or field values once, and the
  property becomes a data property that holds them. A view of a view composes the distances, so a view always targets
  a node that holds its own range.
- **Identity.** Each parse result keeps a map from a target node to its view. A node reached through two shifts of one
  result has one view, so sharing is what a parse from scratch gives. The map lives as long as the result.
- **What can tell the difference.** As in record 081, `Object.getOwnPropertyDescriptor` and frozenness checks before
  the first read see an accessor. `JSON.stringify`, `Object.keys`, spread, `structuredClone` and deep-equality checks
  see the same keys and values as for a node built from scratch.

The copy at each reuse that generated TypeScript does today goes.

### Typed Values

Generated Go typed values embed `input.Span{Start, End int}`, and their children are fields of Go types such as
`*Expr` and `[]*Stmt`. A reader reaches them by field access, so no handle can carry a distance down to them, and an
anchor that a value points up to cannot serve a value that two parents share (see
[Alternatives Considered](#alternatives-considered)). Record 081 kept typed lists as plain slices for the same
reason: typed values are plain Go data that users index, range over and pass on.

- **Generated Go `Document.ParseValue`** keeps copying a typed value that an edit shifted, with the sharing within it,
  as today. Its work after a length-changing edit keeps the term M (Decision 3).
- **Generated TypeScript `parseValue`** of a Document converts the Node result, as today. The conversion reads
  positions through views, so its values are the same, and its cost stays proportional to the tree, as in record 081.

### Snapshots

`Snapshot` freezes the live graph into immutable records and shares records with the previous snapshot when they are
equal, positions included. Today a length-changing edit changes the positions of every record after it, so those
records cannot be shared.

With shifts, freezing keeps a shift of the live graph as a shift of the snapshot graph, and each record keeps the range
of its node in its frame. The records of a reused value are then equal to those of the previous snapshot, and the
existing record sharing shares them, whatever the edit did to the length of the text. A `SnapshotNode` handle carries
the distance of its path, as `value.Node` does, and resolves `Start` and `End` by one addition.

The experiment that this replaces stores, per snapshot version, a table of position deltas for the shared records,
and its handles point into that table. It is private, off by default, and was not adopted: indexed reads after middle
edits cost 25 to 38% more, and keeping only the newest version retained 4.4 to 7.6% more memory. The shifts of this
record carry a distance on the path instead of a delta per record. Its build tag, its code and its mechanism page are
removed when this record is implemented, and its optimization record is closed as rejected, superseded by this one.

`SnapshotNode` grows by the distance it carries, from 24 to 32 bytes on 64-bit hosts, as the experiment's handle did.

### Units and Cost

No event of [Compute Units](../../../spec/runtime/parsing.md#compute-units) changes, and no item of
[Cost](../../../spec/runtime/parsing.md#cost) changes. Moves and copies of reused values are work of the Document
today, which no unit counts; placing a shift is work of the Document as well. A member or element read by an action
is a scalar operation, which counts nothing, whether or not its operand is shifted. The units of every parse on every
backend are therefore those of today, and the claim that units are exact Cost, the same on every backend and setting,
holds unchanged.

What changes is the work that the polls for cancellation and the memory limit count
([Checks and Interruptions](../../../spec/runtime/parsing.md#checks-and-interruptions)): a reuse no longer takes a
step for each node it moves. Like every other difference of work between backends, this moves the points at which a
parse observes its context and its memory, not its units.

The text of the specification that names moves changes:

- **Compute Units, paragraph on Documents.** "moving or copying the values it reuses" becomes "bringing the positions
  of the values it reuses up to date".
- **Memory Limit.** A shift is storage of the Document's work, at most one for each reuse that an edit shifted. It
  counts nothing, as a move counts nothing today. The reference control (see [Classification](#classification))
  copies instead, and its copies count nothing by the same rule, so the two builds count the same and drop history
  on the same parse. The storage of shifts is at most a constant times the units and spans of the parse, so leaving it
  out keeps the count within a constant of the storage.

### Documents: Reuse, Work and Bound

[Parsing](../../../spec/runtime/documents.md#parsing), if Decision 2 is adopted:

> Nodes that a parse returns are never changed by a later parse of the document. A later parse shares the nodes it
> reuses and places them at their new positions without changing them, so a tree from an earlier parse keeps the
> positions of its text, and it can be read while the document edits and parses.

The sentences that say a later parse moves nodes in place, and that a tree must be cloned before the next parse to keep
its positions, are removed, and so is the remark on moved nodes under `Node.Clone` in
[Nodes and Values](../../../spec/runtime/nodes.md#the-go-type). [Change
Notifications](../../../spec/runtime/documents.md#change-notifications) stops calling the `Node` of `Parse` mutable.

[Reuse Model](../../../spec/runtime/documents.md#reuse-model): "every backend moves both" becomes: every backend
brings the positions of both up to date; the Node backends place the value under a shift, and generated Go
`Document.ParseValue` copies a typed value that the edits shifted.

[Work of a Document Parse](../../../spec/runtime/documents.md#work-of-a-document-parse): the paragraph **Moves** is
replaced by:

> **Shifts.** A lookup that finds an entry whose value an edit shifted places the value under one shift, at a constant
> number of units of work, and the entry keeps that shift. A run that reuses recorded iterations after the edit places
> the part that holds them under one shift, as part of the operation on the span. A Node backend visits no node of a
> reused value to bring its positions up to date. A typed Document of generated Go copies a typed value that edits
> shifted, at one unit for each value and for each child and field it copies, and copies a value that the parse
> reaches twice once.

In the list of the operations of runs, "for an iteration after the edit, the move of its value" is removed.

[Bound of a Document Parse](../../../spec/runtime/documents.md#bound-of-a-document-parse):

- **M** is defined only for `Document.ParseValue` of generated Go: the sum of one plus the number of fields and
  elements of each distinct typed value that P copies. On every other backend M is 0, and items 3 and 4 are stated
  without it.
- The sentence "M is at most c · U₀ (not implemented)" applies to `Document.ParseValue` alone.
- The paragraph after the items no longer names "a length-changing edit moves every later value that P reuses (M)"
  for the Node backends.
- The list that follows "Until the bounds are implemented" loses the item on moves and the item on the TypeScript
  runtime, which copied a reused value at each reuse.

### Proof Sketch of the Work Bound

Let P be a Document parse and t its text. The paper proof belongs with the proofs of the specification; it is not
part of this record.

**Lemma 1 (normal form).** Every shift holds a node or a list part, never a shift. Building a shift from a shift adds
the distances, and a shift by 0 is its value. Every path therefore alternates nodes and at most one shift between two
nodes.

**Lemma 2 (a reused value moves as a whole).** If P reuses a value V of an entry or of recorded iterations across
edits since V's positions were last current, every position held by V or reached from it changes by the same
distance δ_V, the sum of the δ of those edits that shifted the entry.

- The Reuse Model keeps an entry across an edit of [a, b) only when its examined range [l, h) satisfies h ≤ a (kept)
  or l ≥ b and the evaluation is position-free (shifted).
- Every range of a node that the evaluation built or reused lies within [l, h]: a node starts at or after the position
  of the evaluation, which is at least l, and ends at or before the last slot it matched, which the evaluation
  examined, so at most h.
- A kept entry has every position at most a, where the text did not change. A shifted entry has every position at
  least b, where the text moved by δ. So every position of V moves by the same amount at each edit.
- The position-free condition excludes positions held as numbers, which a shift cannot follow; recovered errors are
  excluded by the same condition.
- The same holds for recorded iterations after the edit, whose examined ranges start at or after b, and for kept parts
  of element-wise results, whose ranges are those of their elements.

The ambiguity that makes a move copy empty nodes does not arise: the distance is decided once for V, by V's examined
range, and never from the range of a single node.

**Lemma 3 (path independence and correctness).** For every node x reachable from a value that P returns, every path
from the root to x resolves to the range of x in t. The proof is by induction on the parses of the Document and,
within P, on the order in which values are built:

- A node built by P holds its range in t, and nothing between it and the fresh nodes above it is a shift.
- A value reused unchanged holds ranges that are correct in t by the induction hypothesis.
- A value reused across shifting edits is placed under ⟨V, δ_V⟩. By the induction hypothesis, every path inside V
  resolved to the ranges of the text in which V was last current; by Lemma 2 adding δ_V gives the ranges in t.
- A node shared by two reused values is correct in t along both, so the two paths agree.

**Lemma 4 (work).** P places at most one shift for each memo hit on a shifted entry, each run part that it resumes
after the edit, each kept part that it takes, and each member or element that an action reads from a shifted value.
Memo hits and actions are events that count at least one unit; run parts and kept parts are spans, at most two per
resumed run, counted by S in item 4 of record 081. Placing a shift is constant work; splicing it into a chunked list is
part of the span's operation. So the work of shifts is at most c · (U + S). P visits no node of a reused value, so the
term M is gone. The application of pending edits to an entry when a lookup finds it, at most 128 edits, is unchanged.
The replay of edits per node, and the copies of empty nodes, are removed with the moves.

**Bound.** With Lemma 4, items 3 and 4 hold without M for the Node backends:

- item 3: the work of P is at most c · (U + R + D + J);
- item 4, for a `Parse` without a snapshot or change notifications: at most c · (U + D + J + S · log₂(n + 2)).

The constant c depends on the grammar and the backend only, as before. Reading positions after the parse is outside
the bounds, like the first read of a TypeScript `children`: it is the work of the reader, constant per accessor call.

### Interaction with Record 081

Record 081 makes the lists of resumed runs and of element-wise results chunked trees of parts, and it records a shift
of the iterations after the edit once for their part. This record uses that part as the place of the shift:

- **Lists.** A chunked list holds a shift as the slot of a part. Splits and joins that copy the path to a part keep
  its shift on the copied slots, at a constant cost per level. `Elem(i)` adds the shifts on the path of its descent,
  at most one per level.
- **Kept results.** A kept part of an occurrence that reads no position is taken under the distance of the run part it
  follows. The rule of record 081 that an occurrence that reads positions reuses only parts before the edit, or after
  a same-length edit, is unchanged.
- **Moves in record 081.** The section of record 081 on how the move of a kept part counts toward M no longer applies
  to the Node backends: a kept part is placed under a shift and nothing in it is visited. Decision 4 of record 081,
  reusing moved elements after a length-changing edit, still holds.
- **Order.** This record does not need record 081 to land first. Before it, a resumed run places one shift per reused
  iteration after the edit, which is within the term R that item 3 already contains; after it, one shift per part.

### Memory

- **Nodes.** A node no longer carries the edit count of its positions, which every node of every parse holds today.
  The saving depends on the layout and is measured, not assumed.
- **Shifts.** At most one per reuse that an edit shifted, and at most one per slot of the graph. A shift holds a
  reference and a distance.
- **Go handles.** A handle is two words instead of one pointer, in the reader's variables. Nodes store references, not
  handles, so a stored graph does not grow.
- **TypeScript views.** One object per view that the parse places or a reader reads, and one map per parse result that
  holds them. A tree read in full after a length-changing edit holds a view per shifted node it read, which today's
  copies hold as well.
- **Snapshots.** `SnapshotNode` grows from 24 to 32 bytes on 64-bit hosts. Records of reused values are shared after
  length-changing edits, so retaining several snapshots costs less, as the experiment measured for its overlays.

### Classification

Under [record 080](080-optimization-management.md):

- **The specification part.** The contract that earlier trees keep their positions (Decision 2), the removal of M from
  the bound of the Node backends, and the definition of M for typed Go are normative. They have no setting.
- **R200, Shifted Document Values.** Shifts, handles and views are a runtime mechanism.
  - **Classification:** optimization.
  - **Reach:** closure, recursive VM, iterative VM, Go Node and TypeScript Documents, and the engine's snapshots.
  - **Control:** a reference control, the build tag `sxir_reference_document_copies`. It copies a reused value with
    its positions resolved and its sharing kept, as typed Go does today, so it satisfies the same contract, including
    unchanged earlier trees. The tag selects the copying form in the engine, in the Go library and in the TypeScript
    library that the generator embeds.
  - **Parity:** printed configurations, results with their sharing, statistics and units are compared across the two
    builds.
  - **Why no setting:** the form is chosen inside the runtime libraries, and a setting would add a test on the path
    of every reuse.
- **R090, Moving Document Trees, is removed**, superseded by R200. In-place moves cannot meet the contract of Decision
  2, and copies serve as the reference form. Its evidence records stay.
- **R160, Relative Snapshot Position Overlays, is rejected**: its code and tag are removed, and its record carries the
  ID. Revisit when the snapshot graph no longer freezes the shifts of the live graph.

### Compatibility and Backend Support

- **Go `Node` API.** With Decision 1 as recommended, every Go caller that holds a `*value.Node` changes to
  `value.Node`, `n == nil` becomes a test of the zero value, and `Field` returns a `Node`. Before the first release,
  this is a breaking change like others; the guides, the cookbook, the tutorial and the examples change with it, and a
  migration section in the Go API documentation lists the old and new spellings.
- **Generated Go.** The protocol of the value representation changes, so generated copies of the library build only
  against the new representation. Generated parsers must be regenerated.
- **TypeScript.** The `Node` interface is unchanged. Nodes of a Document after a length-changing edit can be view
  objects with lazy `children` and `fields`, which differ only to readers of property descriptors (Decision 4).
- **Typed APIs.** Unchanged.
- **Bytecode.** Unchanged: shifts are a runtime representation, and no instruction or module format changes.
- **The ready-made parsers** are regenerated with the new library.

### Measurement Plan

Deterministic, from the metrics program and tests, before and after on the same source with the reference control:

- **Work counters.** The number of nodes that the Document's work visits to bring reused values up to date (0 on the
  Node backends after the change) and the number of shifts placed, at 25,000 and 100,000 lines, so that independence
  from the size is shown, not inferred.
- **Allocations of a reparse** after same-length and length-changing edits, on every backend.
- **`Document` memory ÷ tree** on the settings, CSV and Minilang workloads, for the removal of the per-node edit count
  and the cost of shifts.

Timed, in a measurement window, with the method of [Performance](../../performance.md):

- **Document edit latency.** Mean, p50 and p99 of the edit and reparse at 100,000 lines, same-length and
  length-changing, on the closure engine, both VMs, generated Go, generated typed Go and generated TypeScript, for
  CSV and Minilang. The acceptance target is a length-changing p99 within the stretch target of 2 ms on the Node
  backends, and a length-changing reparse within a small factor of a same-length one.
- **Readers.** A full walk that reads `Start` and `End` of every node, and a read of the nodes around the edit, after a
  length-changing edit; JSON encoding of the result. The full walk shows what moved from the parse to the reader.
- **Ordinary parses.** The `Parse` rows of the scoreboard and a walk of the result, to show that handles cost
  nothing measurable outside a Document.
- **Snapshots.** The snapshot benchmarks and the retained-memory harness that measured the overlay experiment:
  capture after prefix and middle edits, indexed `Child(j).End()` reads, and retention windows of 1, 3 and all
  versions, against today's default.

The optimization record of R200 reports these numbers and decides its state.

## Decisions

These decisions depend on product values and need the owner. Each lists its options and the recommendation.

### 1. The Go Reference to a Node

- **A, recommended: a value handle.** `value.Node` becomes a comparable value of a reference and a distance.
  - Reads allocate nothing, and a node has one handle value however it is reached, so sharing and map keys work
    without any cache.
  - Concurrent reads are safe, since nothing is written on read.
  - It is the form that `SnapshotNode` already has, so the two read the same way.
  - It changes the type of every node in the Go API, and `Field` returns a `Node` so that a read does not box a handle.
- **B: pointers with views.** `*value.Node` stays.
  - No caller changes.
  - A read below a shift allocates a view on first access, and a map per result keeps one view per node so that
    sharing matches a parse from scratch, published atomically for concurrent readers.
  - A reader that walks a shifted tree pays an allocation and a map operation per node, which can make a full walk
    slower than today's move followed by the walk.

A gives the fastest reads and the simplest invariant at the cost of the largest API change. B keeps the API and puts
an allocation, a map and an atomic on the reader's path below shifts.

### 2. Earlier Trees Keep Their Positions

- **A, recommended: guarantee it.** A tree that a parse returned keeps its positions after later parses, on every
  backend. Shifts give it at no cost; generated typed Go and TypeScript already copy instead of moving. A reader can
  keep and read the previous tree, from another goroutine too, while the Document parses, and `Clone` is no longer
  needed for that. The reference control must then copy rather than move in place.
- **B: keep the positions unspecified**, as today. It allows a backend to move in place again later, but no backend
  needs to, and readers keep cloning.

### 3. Positions of Typed Go Document Values

- **A, recommended: keep plain fields and copy.** Typed values keep `Span` fields with absolute positions, and
  `Document.ParseValue` keeps copying shifted values. Its length-changing reparse keeps the term M and does not reach
  the 2 ms target from this record. Typed values remain plain Go data, as record 081 decided for typed lists.
- **B: typed positions through accessors.** `Span` would become methods, and every typed child field would become a
  handle type such as a reference to `Expr`, so that a distance can travel down. It changes every typed type and every
  field access, and loses the plain-data property that typed values exist for.

### 4. TypeScript View Objects

- **A, recommended: lazy own accessors**, extending Decision 3 of record 081 from the `children` of chunked lists to
  `children` and `fields` of every view. Reparse work stays constant per shift, and every reader of values sees the
  keys and values of a node built from scratch. Readers of property descriptors can see the accessor before the first
  read, as record 081 already accepts.
- **B: eager views of children.** Each view builds the views of its children when it is made. Every view is then a
  plain data object, but a shift costs work in proportion to the children of the shifted node, and a node with many
  children brings back work that grows with the document.

## Alternatives Considered

- **Moving in place, as today.** Constant memory per node, but the work is M, the size of what an edit shifts.
  Rejected: it is the term that this record removes, and it changes earlier trees.
- **Copying each reused value, as typed Go and TypeScript do.** It keeps earlier trees, but its work and allocation are
  also M. Kept as the reference control.
- **Lazy moves.** A shifted value records a pending distance and pushes it to its children when a reader reads them.
  Rejected: a read writes to the shared graph, so concurrent reads race; a node shared by two shifted parents needs a
  generation to avoid moving twice, and a node that lags behind its parent needs the replay of the edit log by its own
  range, which is ambiguous for empty nodes and bounded only by the length of the log.
- **Anchors that nodes point up to.** Each reused value gets an anchor, nodes hold positions relative to it, and
  anchors point to the anchor of their parent. Rejected: a value that a memo hit places in two parents needs two
  parents, and moving its anchor to the latest one breaks the other. A chain through an anchor of a parent that a
  later parse does not reuse resolves to a stale position. Positions would be correct only under conditions on the
  history of sharing that are hard to state and harder to prove.
- **Positions relative to pieces of the text.** A node holds its piece and its offset in it, as editors anchor marks
  in a piece tree. Rejected: every node of every Document parse must find its piece when it is built, a piece that an
  edit splits invalidates the offsets in it unless pieces are kept by their insertion with an index, and every read of
  a position costs a logarithmic search.
- **Offsets on every edge.** Each parent holds the offsets of its children relative to its own start, as some
  incremental parsers do. It handles sharing and needs no shifts, but every edge of every parse, ordinary ones
  included, gains an offset and every builder computes it. Rejected: shifts carry the same information only where a
  reuse needs it.
- **Overlays per snapshot version.** The private experiment above. It leaves the live parse with M and adds a
  per-record table to snapshots. Rejected in favor of shifts.
- **Relative positions for the parse only, with absolute positions restored at publication.** Rejected: restoring them
  visits every node of the result, which is M again.

## Implementation Sequence

The main branch never states a contract that no backend implements. No unit changes, so there is no units train, but
the contract of Decision 2 and the bound without M are normative and land with the last backend that meets them.

1. **The Go node reference** (separate landing, after Decision 1). The public type changes, with every caller, guide
   and example; no position or result changes, and the scoreboard's `Parse` and walk rows show no slowdown.
2. **Shifts in the Go runtime** that the engine and generated Go share: memo hits, run parts and kept parts; the
   per-node edit count, the replay of edits per node and the copies of empty nodes removed; the reference control
   added with its parity tests; the protocol of the value representation advanced.
3. **TypeScript views**, with the identity map and the lazy accessors; the copy at each reuse removed.
4. **The specification and the documents**: Parsing, Reuse Model, Work, Bound, Change Notifications, Nodes and
   Values, Generated Parsers, the Compute Units and Memory Limit paragraphs, and the Document item of the strategy.
   They land with stage 3, the last backend.
5. **Snapshots**: shifts frozen into the snapshot graph and handles with a distance; the overlay experiment's tag,
   code and page removed, its record closed.
6. **The optimization record of R200**, with the counts and the timing of the measurement plan.

Each stage keeps the comparison of every Document parse with a parse from scratch under random edits, and the edit
fuzzer.

## Testing

- **Results and sharing.** Every Document parse against a parse from scratch, under seeded random edits and the edit
  fuzzer, on every backend, comparing positions and which nodes are shared.
- **Earlier trees.** A tree kept across several length-changing edits and parses keeps its positions on every backend;
  under the race detector, a goroutine reads the previous tree while the Document parses.
- **Insertion points.** Values that end at an insertion point and values that start there, with empty nodes on both
  sides, including empty nodes captured in a lookahead: the case for which moves copy empty nodes.
- **Sharing.** A struct that holds one capture twice, a value captured in a lookahead and matched again, and a memo
  value that two reused values share: equal handles in Go and one view in TypeScript.
- **Normal form.** No shift holds a shift, after repeated length-changing edits that reuse the same value.
- **Actions.** An action evaluated again that reads `.Start`, `.End`, members and `text` of a reused shifted value.
- **Record 081.** Shifted parts of chunked lists across splits and joins; kept parts under a part's distance; an
  occurrence that reads positions after a length-changing edit.
- **Work.** The counter of nodes visited to bring reused values up to date is 0 on the Node backends, and the number
  of shifts is the same at 25,000 and 100,000 lines for the same edit.
- **Memory.** With a memory limit near the retained bytes, the default and the reference control drop history on the
  same parse and report the same units.
- **Snapshots.** Records of reused values shared after a prefix insertion; `Materialize` and handles resolve the same
  positions as the live graph.
- **Mutants that a test must kill:**
  - a shift not placed, or placed on a value kept unchanged before the edit;
  - a shift of a shift that adds a distance twice;
  - a distance lost when a chunked list splits or joins at a shifted part;
  - an entry that does not keep the shift it returned, so that a second hit returns a different one;
  - a TypeScript view made twice for one node of one result;
  - a later parse that changes a node of an earlier tree.

## Limitations and Open Questions

- **Typed Go Documents** keep the term M (Decision 3), and generated typed Go does not reach the length-changing
  target from this record.
- **Typed TypeScript** conversion of a Document result stays proportional to the tree, as in record 081.
- **Readers** that read the whole tree after each parse do work in proportion to it. Change notifications report that
  an outcome changed, not where; a consumer that wants to read only what changed has no such report yet.
- **Unified handles.** With Decision 1 A, a Document result and a `Snapshot` both read through handles, and the
  remaining difference is that a snapshot freezes the dynamic types of fields and holds the text and the diagnostic
  together. Whether `Snapshot` can then share the live graph instead of freezing a copy is a question for a later
  record.
