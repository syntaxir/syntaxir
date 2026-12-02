# 172. The Reader-Commits Setting

- **Status**: Experiment
- **Date**: 2026-12-03
- **Mechanisms**: [A290](../mechanisms/A290-reader-commit-points.md)
- **Flags**: `reader-commits`
- **Decides**: `reader-commits` experiment

## Problem and Mechanism

A parse from a reader keeps every chunk of its input that it has read until it ends
([design record 088](../../design/records/088-utf8-input-in-place.md)). The setting `reader-commits` sets
the commit points that the analysis of the grammar finds on the bytecode of the virtual machines: at the
end of each iteration of a commit site, a parse from a reader marks a commit point below which no
evaluation reads its input again, except what its anchors keep
([reader commit points](../mechanisms/A290-reader-commit-points.md)).

The virtual machines run the operations of commit points. A parse from a reader runs its top call in a
committed frame and marks its commit points and anchors; it does not yet drop the input below them, so
the setting changes no result, no unit and no read of the input.

## Reproduction

```sh
go test -run 'TestRestoreAcrossReaderCommit|TestUnguardedReaderCommit|TestReaderCommitValidation|TestFlowBody' ./pkg/bytecode
go test -run 'TestReaderCommits' ./internal/runtime/engine
go test -tags sxir_long -run 'TestBackendClaims$/reader-commits' ./internal/testing/opttest
```

The bytecode tests check the load-time rule of the commits: a reset after an unguarded commit reads only
a state saved under an anchor that is still held at the commit, and a guarded commit reads a guard that
a comparison of the counts wrote. The engine tests compile a grammar for each form that holds an anchor
and the cases of the commit-site analysis with the setting on, check that the bytecode holds the
operations of its commit points and passes the load-time validation, that the setting off leaves none,
that a parse from a reader gives what the parse of the string gives, and that it marks its commit
points and releases its anchors.

## Axes Measured

| Axis | Workloads | Result |
|:--|:--|:--|
| Results, units | The cases of the commit-site analysis, read from readers and as strings | Equal with the setting on and off |
| Time of a parse of a string | — | MEASUREMENT PENDING |
| Memory of a parse from a reader | — | MEASUREMENT PENDING |

## Decision

An experiment, off in every profile, until the parse drops the input below its commit points and the
cost of the operations on parses of strings is measured.
