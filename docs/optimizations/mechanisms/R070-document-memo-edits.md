<!-- generated:facts -->
# R070: Document Memo Edits

- **Classification**: optimization ([design record 080](../../design/records/080-optimization-management.md))
- **Path scope**: Document memo edits of the engine
- **Every parser of**: closure, recursive VM, iterative VM
- **Controls**: none yet; a release needs a control on every backend the mechanism acts on
<!-- /generated:facts -->

An edit should not walk and reposition every memo entry. A gap-buffer position
index moves the nearby slot region, and lazy entry advancement defers
unaffected-entry checks until lookup.

## Mechanism and Invariants

`memoTable.splice` updates the edited positions and gap. Entries record the edit
generation they account for; the edit log keeps a composed shift index of its edits, one point for
each edit at its start as the later edits moved it, and the Exec IR composition `memoAdvance` decides
all the later edits of an entry at once when it is looked up, with queries of the index whose
steps grow with the logarithm of the log, invalidating examined-overlap results or shifting eligible
positions. Positional results and unfinished seed dependencies retain conservative invalidation when
an edit before them changes the length of the text, and results with recovered errors when any edit
lies before them. An insertion keeps a movable result that examined nothing at its point on both
sides of the inserted text. Two results that an edit brings to one position under one key are joined
as a store joins them: the one computed outside a lookahead if only one is, and otherwise the one from
the lower position, with the present sets of both. Unused entries need no immediate result-tree walk.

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

Source owners: [`memoTable.splice`](../../../internal/runtime/state/memo.go),
[`memoAdvance`](../../../spec/exec-ir/compositions.md#documents), [`callBegin edit
advancement`](../../../internal/runtime/state/runtime.go).

The [comparison policy](../../design/records/024-optimization-mechanism-controls.md)
distinguishes same-source controls, historical changes and full checkpoints.

Related mechanisms: [R230](R230-shifted-document-values.md).

Related designs: [Document Repetition Records](../../design/implementation/document-repetition-records.md).

[Optimization Catalog](../README.md)
