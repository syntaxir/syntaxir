<!-- generated:facts -->
# A160: Whole-Input Scratch Pooling

- **Classification**: optimization ([design record 080](../../design/records/080-optimization-management.md))
- **Path scope**: Scratch of a whole-input parse in Go
- **Every parser of**: closure, recursive VM, iterative VM, Go Node, Go recognizer, typed Go

| Control | Kind | Default | Profiles | State | Backends | Record |
|:--|:--|:--|:--|:--|:--|:--|
| `sxir_reference_scratch_pools` | reference build tag | — | — | — | closure, recursive VM, iterative VM, Go Node, Go recognizer, typed Go | [057](../logs/057-pooling-the-scratch-memory-of-whole-input-parses.md) |
<!-- /generated:facts -->

Repeated batch parses can reuse decoded input, position index, memo and
collection buffers that no returned result references.

## Mechanism and Invariants

Engine Programs and generated Go runtimes acquire/release cleared scratch
through `sync.Pool`. Result Node/list/field storage is detached from pooled
scratch; token strings may still retain source text. What a parser keeps fits
one keep budget of 16 MiB: at the end of a parse it decides each buffer, in
order of benefit, before clearing anything, keeps a buffer whole or the leading
chunks of a chunked one, clears only the part of a kept buffer that the parse
used, and drops the rest uncleared for the collector. The work between the end
of a parse, a cancellation included, and its return is therefore bounded by the
budget, not by what the parse used. Recognition may use another engine Program
pool or a generated shared pool with rule-table counters reset. A pool may be
cleared by GC and is not persistent result ownership.

## Scope

Closure/VM whole-input parsing and generated Go Node/recognition/typed
parsing. Documents and streams keep their own state; TypeScript creates an
invocation-owned parser with no cross-call pool.

## Controls and Measurements

The build tag `sxir_reference_scratch_pools` builds the engine and the Go library of generated parsers
without the pools: every whole-input parse and recognition allocates its own scratch, and its end
keeps nothing for a later one. The release step that clears scratch for reuse is skipped with the
pool, so the reference does no work that only reuse needs. Both builds parse the same source; the
controls of the frame scratch and of sparse seen positions are separate, since each replaces one
representation and leaves the pools in place.

## Evidence and Implementation

Records 057/058 report lower allocation volume and workload-specific time
reductions; JSON generated Parse remains within noise. Typed pooling is also
described in 048. These historical results do not promise a warmed pool or zero
allocation for every invocation.

Evidence records:
[057](../logs/057-pooling-the-scratch-memory-of-whole-input-parses.md),
[058](../logs/058-pooling-the-scratch-memory-of-generated-parse-and-recognize.md).

Source owners: [`acquirePooledParser and
releaseScratch`](../../../internal/runtime/state/input.go),
[`sharedProgram.scratch`](../../../internal/runtime/state/runtime.go), [`generated parser
pool`](../../../pkg/runtime/libgo/lib.go), [`typed pool and
release`](../../../pkg/runtime/libgo/typed.go).

The [comparison policy](../../design/records/024-optimization-mechanism-controls.md)
distinguishes same-source controls, historical changes and full checkpoints.

Related mechanisms: [A080](A080-generated-node-capture-scratch.md), [A100](A100-document-vm-value-stack.md).

[Optimization Catalog](../README.md)
