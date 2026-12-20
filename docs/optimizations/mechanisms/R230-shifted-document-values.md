<!-- generated:facts -->
# R230: Shifted Document Values

- **Classification**: optimization ([design record 080](../../design/records/080-optimization-management.md))
- **Path scope**: Values that a Document reuses
- **Every parser of**: closure, recursive VM, iterative VM, Go Node, TypeScript

| Control | Kind | Default | Profiles | State | Backends | Record |
|:--|:--|:--|:--|:--|:--|:--|
| `sxir_reference_document_copies` | reference build tag | — | — | — | closure, recursive VM, iterative VM, Go Node, TypeScript | [188](../logs/188-shifted-document-values.md) |
<!-- /generated:facts -->

A Document reuses a value that an edit moved by placing it under a shift,
which carries the distance, instead of moving or copying its nodes.

## Mechanism and Invariants

A shift object is a stored node of a reserved kind that holds its target, a
stored node that is not a shift, and a distance; it stands for the target with
every range increased by the distance. Shifts are in normal form: no shift
targets a shift, and a distance of 0 gives the stored node itself. Identity is
by reference, the stored node and the summed distance, so the two nodes that a
parse from scratch builds at an insertion point are two references to one
stored node. A hit places one shift that the memo entry keeps; a run places
one per element it takes over after the edit. No stored node changes, so trees
of earlier parses keep their positions. A field read from a shifted node is read
at the node's distance, including the nodes in a slice that a graph built by
hand stores in a field.

A run does not yet place the part it resumes after the edit under one distance
on the entry of the chunked list that holds it: that needs the records of runs
as trees of parts, stage 3 of
[design record 081](../../design/records/081-incremental-list-actions.md#implementation-sequence).
Until then a run places one shift per element it takes over, within the work
that the resumed iterations already cost.

## Scope

Engine Documents in the closure engine and both VMs, generated Go Node
Documents and generated TypeScript Documents. Generated typed Go Documents
copy a reused value that an edit moved.

In TypeScript a shift is a view: an object with the own properties of its
target in the same key order, whose start and end are moved and whose
children and field values are own accessors until first read. A table of
the library, keyed by the stored node and the distance and holding each view
by a weak reference, gives one view for each reference. The runtime reads a
view's slots through its target, and places each value it reads, so that an
action never triggers the accessors.

## Controls and Measurements

The reference control `sxir_reference_document_copies` copies a reused value
with its ranges resolved and its sharing kept; its transcript of trees,
identities, statistics and units must equal that of the default build.

## Evidence and Implementation

The reference transcripts of the Document sessions that move, run, insert,
share captures, grow and read members of shifted values agree between the
two builds. On every backend in scope, a reused result costs one shift object
and one step of the Document's work, which no unit counts, whatever its size,
where a move visited every node of the result; the engine and generated Go
also count the step toward their polls, which TypeScript does not have. The
copies of generated typed Go Documents take no poll; their steps follow with
the typed views, stage 3 of
[design record 082](../../design/records/082-relative-positions-of-reused-values.md#implementation-sequence).

Evidence records: [188](../logs/188-shifted-document-values.md).

Source owners: the Document operations of the engine's state package, the
Document of the Go library, the shift objects of the value representation
package, and the views of the TypeScript library.

Related mechanisms: [R070](R070-document-memo-edits.md), [R130](R130-document-snapshot-record-sharing.md).

[Optimization Catalog](../README.md)
