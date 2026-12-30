<!-- generated:facts -->
# R070: Document Memo Edits

- **Classification**: optimization ([design record 080](../../design/records/080-optimization-management.md))
- **Path scope**: Document memo edits of the engine
- **Every parser of**: closure, recursive VM, iterative VM
- **Controls**: none yet; a release needs a control on every backend the mechanism acts on
<!-- /generated:facts -->

An edit should not walk and reposition every memo entry. A position index in chunks
moves the slots of the chunk that holds the edit, and lazy entry advancement defers
unaffected-entry checks until lookup.

## Mechanism and Invariants

The memo table splice decides the entries at the edited positions at once. Every entry records the number of edits
it accounts for; the Exec IR composition `memoAdvance` applies the later ones when a lookup finds the entry, from the last
back to the first, since the lookup knows the entry's position after all of them. An edit whose text the entry examined
invalidates it. An entry holds distances from its position, so an edit that moves it changes only the count.
Positional results, recovered errors and unfinished seed dependencies retain
conservative invalidation. Unused entries need no immediate result-tree walk.

## Scope

Document memo management in closure and both VMs. Generated
Go/TypeScript have no editable memo API. Ordinary parse/stream lookups share
core machinery but not Document edits.

## Controls and Measurements

No maintained same-source eager-walk reference control exists. Historical source
comparisons are the available evidence.

## Evidence and Implementation

Records 020/056 trace in-place splice and later lazy advancement. Record 056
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
