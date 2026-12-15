<!-- generated:facts -->
# A290: Reader Commit Points

- **Classification**: optimization ([design record 080](../../design/records/080-optimization-management.md))
- **Path scope**: Parses from readers of grammars with commit sites
- **An eligible subset, named under Scope, of**: recursive VM, iterative VM

| Control | Kind | Default | Profiles | State | Backends | Record |
|:--|:--|:--|:--|:--|:--|:--|
| `reader-commits` | setting (pass) | off | speed off, memory off, size off | experiment | recursive VM, iterative VM | [172](../logs/172-the-reader-commits-setting.md) |
<!-- /generated:facts -->

A parse from a reader reads its input in chunks as the parse demands it. Without commit points it keeps
every chunk it has read until the parse ends, so its memory grows with the input even where the grammar
never reads that input again.

## Mechanism and Invariants

The compiler finds the commit sites of the grammar: the repetitions and scans whose iteration ends no
evaluation can reset below, by the conditions of [design record 088](../../design/records/088-utf8-input-in-place.md)
on the Core module that the parser runs. At the end of each iteration of a commit site the parser marks
a commit point, below which it may drop the input except what its anchors keep: the starts of the
expressions on the paths to the commit sites and the input that the later alternatives of a choice on
those paths read before they fail. The calls on those paths are committed calls, which run their callee
in a committed frame. Only the top call of a parse from a reader runs in a committed frame, so every
operation of a commit point does nothing in a parse of a string. No evaluation of a parse from a reader
reads below a commit point except what the anchors keep
([reader-input proof](../../../spec/proofs/reader-input.md)), so the parse makes the steps of the parse
of its input as a string.

## Scope

The parses from readers of the virtual machines, of grammars with commit sites. A grammar without
commit sites builds the same parser with the setting on and off. The closure engine and the generated
parsers keep their whole input.

## Controls and Measurements

The setting `reader-commits` is an experiment, off in every profile: the virtual machines run the
operations of commit points, and a parse from a reader marks its commit points and anchors and drops
the input, the memo entries and the records below the window that they leave
([Window](../../../spec/runtime/parsing.md#window)). Record 172 holds the state and the measurements
to take.

## Evidence and Implementation

Record [172](../logs/172-the-reader-commits-setting.md) opens the experiment. The analysis lives in the
Core pass package, the pass that sets the commit points of each table in the Flow planning package, the
lowering emits the operations of commit points in Flow IR, and the bytecode has an instruction for each
([Bytecode](../../../spec/bytecode/README.md)), with the rule that a loaded module may not restore a
state saved before a commit except under an anchor that it still holds.

Related mechanisms: [Character Scan Loops](M040-character-scan-loops.md).

[Optimization Catalog](../README.md)
