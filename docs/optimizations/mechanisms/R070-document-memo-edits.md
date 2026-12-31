<!-- generated:facts -->
# R070: Document Memo Edits

- **Classification**: optimization ([design record 080](../../design/records/080-optimization-management.md))
- **Path scope**: Document memo edits of the engine
- **Every parser of**: closure, recursive VM, iterative VM
- **Controls**: none yet; a release needs a control on every backend the mechanism acts on
<!-- /generated:facts -->

An edit should not walk and reposition every memo entry. The memo keeps the slots
of the positions in chunks, so an edit moves only slots of the chunks that it
touches and the starts of the chunks behind it, and lazy entry advancement
defers unaffected-entry checks until lookup.

## Mechanism and Invariants

The memo table splice decides on the entries at the edited positions, as far as an
earlier parse reached them, and updates the chunks. A chunk that a store adds holds 2,048
positions, or fewer at the end of the text, and edits keep each at 4,096 or fewer and
all but the first and the last at 512 or more. An edit costs its positions and their entries, the slots of a
constant number of chunks, and one step for each chunk behind it. That last part
still grows with the text, by one step for 512 positions or more. The end of a parse
packs each chunk that took its slots in that parse if at most a quarter of its positions
have entries: it then holds only their slots, with a mark for each position. A chunk
that stayed plain and loses its entries later stays plain until an edit makes it anew. Every
entry records the number of
edits it accounts for; the Exec IR composition `memoAdvance` applies the later ones when a
lookup finds the entry, from the last back to the first, since the lookup knows the entry's
position after all of them. An edit whose text the entry examined invalidates it. An entry
holds distances from its position, so an edit that moves it changes only the count.
Positional results, recovered errors and unfinished seed dependencies retain
conservative invalidation. Unused entries need no immediate result-tree walk.

A deletion that inserts nothing makes the positions at its two ends one. The splice then
compares the entries that stay at its start with those that move there from its end,
by the hash of the key that each entry keeps, and of two entries of one key it retires
one, by the rule of the `memo.splice` operation. So edits at one position do not make its
chain grow. An entry in a chain that no edit and no index read has no hash yet. In Go only
an entry with an extension keeps its hash, and every entry whose key holds the values of
variables has one. The hash of any other key costs a constant, and each edit and each index
that reads it computes it again where the entry has no extension.

This costs the edit one hash for each entry that it brings together and that has none yet, and at most 32 comparisons
of hashes for each entry where one side has at most 32. Longer sides meet through a map by their hashes, in
expectation at a constant times the [search factor](../../../spec/runtime/parsing.md#searches-by-hash) for each entry.
An edit that joins nothing pays nothing. With `main = (r "x")* r "."`, where `r` calls a rule `s` and both match
without reading, an insertion and a deletion at position 1 with a parse after each hash about two keys for each such
pair of edits, those of the new entries of `r` and `s`, where every entry keeps its hash, and in Go the short keys of the
two entries on each side. Without the join they hash none, but the chain gains two entries with each pair.

The hash of a key has 32 bits. The index of a chain uses the same 32 bits, where the engine and the
generated Go parsers used 64 before the join. The hash depends on a secret of the process, so nobody can choose a text
for keys that collide.

## Scope

Document memo management in closure and both VMs. Generated
Go/TypeScript have no editable memo API. Ordinary parse/stream lookups share
core machinery but not Document edits.

## Controls and Measurements

No maintained same-source eager-walk reference control exists. Historical source
comparisons are the available evidence.

## Evidence and Implementation

Records 020/056 trace in-place splice and later lazy advancement. They describe the
gap buffer that held the slots before the chunks did, and an edit then moved the slots
between the previous edit and it. Record 056
reports Minilang edit-plus-reparse 0.73 to 0.17 ms in closure and smaller costs
across VMs. Added entry-generation storage and lookup comparisons are part of
the historical change; current chunked input and other improvements must not be
attributed to that ratio.

Evidence records: [020](../logs/020-splicing-the-memo-table-on-document-edits.md),
[056](../logs/056-applying-a-document-edit-to-memo-entries-when-they-are-looked-up.md).

Source owners: the engine state package, and the [Exec IR composition rules](../../../spec/exec-ir/compositions.md#documents).

The [comparison policy](../../design/records/024-optimization-mechanism-controls.md)
distinguishes same-source controls, historical changes and full checkpoints.

Related mechanisms: [R230](R230-shifted-document-values.md).

Related designs: [Document Repetition Records](../../design/implementation/document-repetition-records.md).

[Optimization Catalog](../README.md)
