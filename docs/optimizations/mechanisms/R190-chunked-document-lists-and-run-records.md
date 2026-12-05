<!-- generated:facts -->
# R190: Chunked Document Lists and Run Records

- **Classification**: optimization ([design record 080](../../design/records/080-optimization-management.md))
- **Path scope**: Old runs and lists of repeated values that a Document reuses
- **Every parser of**: closure
- **An eligible subset, named under Scope, of**: recursive VM, iterative VM, Go Node, typed Go

| Control | Kind | Default | Profiles | State | Backends | Record |
|:--|:--|:--|:--|:--|:--|:--|
| `sxir_reference_flat_document_runs` | reference build tag | — | — | — | closure, recursive VM, iterative VM, Go Node, typed Go | [171](../logs/171-chunked-document-lists-and-run-records.md) |
<!-- /generated:facts -->

A Document that reparses after an edit reuses the values of the repetition iterations that the edit
did not touch. When it keeps those values in flat arrays, every reparse pays work in the length of
the repetition: it walks the old run to find where the new parse meets it again, and it builds a new
array of every value. A persistent tree of the old run, and a persistent chunked list of the values,
make both a function of the edit.

## Mechanism and Invariants

The old run of a repetition is kept in `valueimpl.Parts`, a persistent B-tree of the run elements.
Each subtree summarizes its count, its first and last start, the least `From`, the farthest
examined position and the expectation set, so that a shift of positions is one step on the root and
the searches for the first element examined past an edit, the first start at or after a position and
the first `From` below a bound each take a path of the tree. The resume of a repetition replays the
old run by spans: the elements that the edit did not move or touch are one span, whose bookkeeping
is aggregated, and only a span that moves positions is replayed in blocks. The compute units and the
results are those of the per-element replay. The observation steps are not: a span is one step at
which the parse observes its context and its memory limit, so a cancellation falls on a span or a block
and not on each reused element. The totals of the resumed and reused elements are equal.

The values of the run are kept in `valueimpl.Chunked`, a persistent chunked list with `Split`, `Join`
and `With`, and a builder. The record of a run carries it (`RunRecord.List`); the resume takes a
reused span of the old list whole, with one `Split` and one `Join`, also when the edit moved it: the
new record shares the old tree of the moved span, shifted at its root, and the old list shares its
chunks. Only the values that moving replaces by copies (nodes of an empty range, and every value of a
typed Document) are kept beside the take and replace their old ones, one splice for each or one
rebuild when they are many. One value is appended for each evaluated element. The node list of the repetition is then
the chunked list, and its memory count stays that of the flat list of the same length, since tree
nodes and summaries count nothing ([design record 081](../../design/records/081-incremental-list-actions.md)).
A run that a Document does not record, one of fewer elements than a record holds, keeps a flat list as
before, and a run that has taken no old run over carries no state for one.

## Scope

The closure engine takes both: the tree of the old run, the span replay and the chunked list. The two
VMs and the generated Go parsers (Go Node and typed Go) take the tree of the old run and the span replay
only: they hand out each value of a span one at a time and record no list, so taking their spans whole
needs operations in the Flow IR and the bytecode, which are a later stage of the same record. The
registry marks the closure engine as having the mechanism in full and the other four as in part.
The TypeScript library is a later stage: `lib.ts` replays each span element by element and has no control,
so the registry marks TypeScript with a dash.

## Controls and Measurements

The tag `sxir_reference_flat_document_runs` switches the mechanism off. `Parts` is a flat array with the
same API and results, searched and copied in linear work; the closure engine gathers the values of a
resumed repetition one at a time into a flat list; and a replayed span takes one step for each reused
element, in the engine and in the Go library, as the replay of single elements did. The two builds
therefore compute the same parts, spans, units and results, and differ in the representation, the work
and the observation steps. The reference-tag transcript compares them on the witnesses `document runs`,
`document runs same length`, `document runs moved` and `document runs deleted`, and the tests of `Parts` and of the replay run on both forms, with the
expectations that depend on the steps chosen by the form.

## Evidence and Implementation

Evidence records: [171](../logs/171-chunked-document-lists-and-run-records.md).

Source owners: the value implementation package (`Parts` and the chunked list with its builder) and the
engine state package (the resume of a repetition).
