# Variable Environments

<!-- former-mechanism R050: The compute units bound every other piece of work by a constant of the grammar for each event; an environment that kept every binding would make a read walk the bindings of a repetition -->

Repeated bindings neither keep every shadowed binding nor make a read walk the history of bindings. A persistent
environment keeps one current binding for each name.

## Design and Invariants

Variables are numbered at compile time and held in a persistent vector: a flat copy-on-write array for up to 16
variables, and a 16-way trie above. Replacing a value copies one path and shares the rest, so saved environments keep
the state of rule scopes and backtracking. Binding a scalar equal to the current value reuses the environment. Live
snapshots and memo keys still keep the values their contracts need. This bounds the history of bindings, not the size
of user values.

**Storage of the copies.** The engine and the library of generated Go parsers take the nodes that a replacement
copies from chunks of the parse, one for each node shape: the leaves of one to four variables, each one node with its
values, and the nodes and value lists of wider leaves and of the levels above. A chunk grows by doubling. In generated
Go it then grows with the nodes allocated before it, by the ratio of the typed value chunks, so the allocations of a
parse grow with the logarithm of its replacements, not with their number; the engine's chunks stop at a fixed size, as
its node chunks do. The chunks are never reused within a parse, since an
environment stays referenced after the parse has moved on: by a saved position (`Mark`), by the carried outcome and the
attempts of an operator line, and by the environment that a rule scope restores when it returns. A memo key holds the
values of the variables, not their nodes. A retained node keeps at most its chunk. The `Memory` count counts
the chunks it takes. A stream starts new chunks where its commits let go of the node chunks, so a chunk does not chain the
elements it delivered to the parser, and counts the environment in use apart from them. So does a parse of the engine
whose memory limit counts from zero.

## Scope

The closure engine, both VMs, generated Go Node and typed Go, and TypeScript.

## Why It Is a Design

The [compute units](../../../spec/runtime/parsing.md#compute-units) bound every piece of work that is not an event by a
constant of the grammar for each event. A read in an environment that appended every binding would walk the bindings
that a repetition made, which grows with the input, so a parser with such an environment would break that bound.

## Evidence

Record 069 measures a stream with three names keeping three bindings instead of growing to 180,001, with nearly flat
retained growth and faster reads of outer variables. Record 128 removes the walk over names and the copy of the prefix.
Do not infer a universal reduction of allocation or time.

Evidence records: [069](../../optimizations/logs/069-bound-persistent-variable-binding-histories.md),
[128](../../optimizations/logs/128-indexed-variable-environments.md).

Packages: `internal/runtime/state` (lookup, replacement and the engine's chunks), `pkg/runtime/libgo` (the environments of generated Go
parsers) and the TypeScript library.

Related: [memo chains](memo-chains.md), [variable read components](variable-read-components.md).
