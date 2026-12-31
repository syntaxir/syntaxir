<!-- generated:facts -->
# R190: Chunked Document Lists and Run Records

- **Classification**: optimization ([design record 080](../../design/records/080-optimization-management.md))
- **Path scope**: Repetition runs that a Document resumes
- **Every parser of**: closure, recursive VM, iterative VM, Go Node
- **An eligible subset, named under Scope, of**: TypeScript

| Control | Kind | Default | Profiles | State | Backends | Record |
|:--|:--|:--|:--|:--|:--|:--|
| `sxir_reference_flat_document_runs` | reference build tag | — | — | — | closure, recursive VM, iterative VM, Go Node | [171](../logs/171-chunked-document-lists-and-run-records.md) |

No control reaches it yet on: TypeScript.
<!-- /generated:facts -->

A Document resumes a repetition run by spans: the record of a resumed run is a
persistent tree of parts with summaries, and the list of its values is a
chunked list whose spans the record and the lists of later parses share. A run
cuts the leaves of its record while it evaluates its elements, so no parse
converts a record of any length.

## Mechanism and Invariants

A run gathers the elements that it evaluates in an array of at most 64. When
another one comes, the first 32 become a leaf with its summary, and a row of 64
leaves or nodes gives its first 32 to a node above in the same way. The end of
the run puts what the rows hold into the tree, in work logarithmic in the run.
A record of at most 32 elements stays an array until the first search in it,
which makes its one leaf. A run that evaluated all its elements returns a flat
list, and its record keeps a chunked list of the values, copied at the end of the
run; a record of at most 32 elements shares the flat list.

The elements are a balanced tree of parts. Each part
holds the summary of its elements: the farthest examined input, the earliest
position read before them, the farthest failure and the expectations kept
there. A reparse finds the reused prefix, the element where the run comes back
in step after the edit, and the end of the reusable tail by descending these
summaries, and replays each reused span in one step: it observes the budget
controls once, adds the span's summary to the call, and advances the count of
the repetition by the span's length. The new record joins the old parts before
the edit, the elements that the parse evaluated, and the old parts after the
edit under one shift of positions, so it shares every part that it does not
change.

The list of a run that reused elements is built in the same way: the old
values before the edit, the values evaluated, and the old values after the edit
under one distance (a shifted span), in the order of the elements. The memory
count of the list is that of the flat list of its length, so it does not depend
on how the list was shared. Units, results and statistics are those of the
element-wise form: a reused span counts no unit, as a reused element does not.

## Scope

Engine Documents in the closure engine and both VMs, and generated Go Node
Documents. Generated TypeScript Documents take a reused span with one
observation of the budget controls, but keep their records and lists as arrays:
they scan the old run for the prefix, the resync point and the summary of a
span, and move a span element by element. Generated typed Go Documents parse with
the Node library, so their runs are those of Go Node.

## Controls and Measurements

The reference control `sxir_reference_flat_document_runs` keeps flat lists of
values and observes the budget controls once for each reused element after the
first, as an element-wise replay does; its transcript of trees, statistics and
units must equal that of the default build.

## Evidence and Implementation

Evidence records: [171](../logs/171-chunked-document-lists-and-run-records.md).
