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
committed frame and marks its commit points and anchors, and each commit point moves its watermark: the
window drops the input below it except the unit before it and what the anchors keep, and once the
commit point is 1024 units past the base of the memo, the memo and the records are pruned below it,
with the entries at the anchors' positions moved into the anchors. Every access below the floor goes
through the anchors or ends the parse with the error of invalid bytecode. The setting changes no
result and no unit.

## Reproduction

```sh
go test -run 'TestRestoreAcrossReaderCommit|TestUnguardedReaderCommit|TestReaderCommitValidation|TestFlowBody' ./pkg/bytecode
go test -run 'TestReaderCommits|TestReaderWatermark|TestReaderFloor|TestReaderAnchorsDepth' ./internal/runtime/engine
go test -run 'TestReaderAnchor(Keeps|Stores)Memo' ./internal/runtime/state
go test -run '^$' -bench 'BenchmarkReaderAnchors' -count 6 -benchmem ./internal/runtime/engine
go test -tags sxir_long -run 'TestBackendClaims$/reader-commits' ./internal/testing/opttest
```

The bytecode tests check the load-time rule of the commits: a reset after an unguarded commit reads only
a state saved under an anchor that is still held at the commit, and a guarded commit reads a guard that
a comparison of the counts wrote. The engine tests compile a grammar for each form that holds an anchor
and the cases of the commit-site analysis with the setting on, check that the bytecode holds the
operations of its commit points and passes the load-time validation, that the setting off leaves none,
that a parse from a reader gives what the parse of the string gives, and that it marks its commit
points and releases its anchors. The watermark tests parse inputs long enough to prune from readers
with the dropped input overwritten by a poison unit, and check that the result, the units, and the
evaluations and memo hits of the rules equal those of the string parse, that the floor has passed half
of the input, and that each of three mutants of the drop (one unit too many, no kept units, no memo
entries at the anchors) makes some parse differ.

The benchmark parses one grammar whose top rule nests 1, 4 or 16 captures of sequences at one position
around a repetition of 349,525 items (1 MiB), with the setting off and on, as a string and from a reader,
on the bytecode virtual machine. The timed run used the benchmark command above (`-count 6`, the median
of the six runs), with the test binary built at commit a8d3ee81d, alone on an Apple M5 Max.

## Axes Measured

| Axis | Workloads | Result |
|:--|:--|:--|
| Results, units | The cases of the commit-site analysis, read from readers and as strings | Equal with the setting on and off |
| Results, units, evaluations, memo hits | The watermark forms, read from readers with the dropped input poisoned | Equal to the string parse; each mutant of the drop is caught |
| Time of a parse of a string | The benchmark, depths 1, 4, 16 | 111.7 to 113.2 ms off and on: +0.6% to +1.3%, within the spread of the runs (±0.4% to ±1.8%) |
| Time of a parse from a reader | The benchmark | 122.2 to 122.8 ms off, 128.3 to 129.8 ms on: +4.5% to +6.2% |
| Memory of a parse from a reader | The benchmark | The window holds the whole input (1,048,576 units) off and 3 units on; the bytes allocated per parse fall by 0.5% to 1.5%, as the tree of the items dominates them |
| Anchors at one position | The benchmark | 4, 10 and 34 anchors held at depths 1, 4 and 16 with the setting on (1 off); the time of the reader parse grows by 1.2% from depth 1 to 16, near the spread of the runs |

## Decision

An experiment, off in every profile. A parse from a reader with the setting on keeps a window bounded by
its commit points instead of its whole input, at about 5% of the time of the parse; a parse of a
string pays no measurable cost. The anchors of expressions nested at one position grow with the depth
of the nesting, not with the input, and cost nothing measurable, so one anchor per expression stays.
