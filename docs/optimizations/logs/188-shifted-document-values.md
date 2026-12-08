# 188. Shifted Document Values

- **Status**: Adopted
- **Date**: 2026-12-08
- **Mechanisms**: [R230](../mechanisms/R230-shifted-document-values.md)
- **Reference control**: `sxir_reference_document_copies`

## Problem and Mechanism

After an edit that changes the length of the text, a Document reuses the
results of rules after the edit at positions that the edit moved. The engines
and generated Go Node Documents brought such a result up to date by moving it
in place: the hit walked the reused tree, rewrote the range of each node,
stamped the generation of the parse on it, and replayed the edits for nodes
that another result had already moved. The work grew with the size of the
reused result, and a later parse changed the nodes of trees that earlier
parses had returned.

A reused value now stands under a shift ([design record
082](../../design/records/082-relative-positions-of-reused-values.md)): a hit
places the value under one shift object that carries the distance the edits
moved it, and the memo entry keeps the shifted value, so a later hit in the
same parse returns the same one. A repetition run that takes over an old
element after the edit places its value under the shift of the edit in the
same way. Readers follow a shift and add its distance to every range they
read. No node of a reused value is visited or changed, so reusing a result
costs one shift object whatever its size, and the trees of earlier parses keep
their positions. Placing a shift is one step of the Document's work, which no
Compute limit counts, and the shift object counts as a node toward the memory
limit.

## Why No Setting

The form is chosen inside the runtime libraries, on the path of every reuse;
a setting would add a test there. The reference control, the build tag
`sxir_reference_document_copies`, copies a reused value instead, with every
range resolved, through one map per parse keyed by the stored node and the
distance. A stored node that two reused values reach at one distance is
copied once, so the copies are one object exactly where the default build has
one reference, and the two builds find the same values equal, visit the same
pairs and count the same units. The two builds count different storage, so
their transcripts are compared without a binding memory limit.

## Reproduction

```sh
go test -run 'TestShiftResultCharge|TestDocMoveChargesOneStep|TestBudgetDocumentShiftIsOneStep' ./internal/runtime/state
go test -run 'TestDocumentEarlierTreesKeepTheirPositions|TestDocumentMove' ./pkg/runtime/libgo
hack/test-reference-tags.sh sxir_reference_document_copies
```
