<!-- generated:facts -->
# A250: Typed Object Slabs

- **Classification**: optimization ([design record 080](../../design/records/080-optimization-management.md))
- **Path scope**: Typed Go output, except the Document parses that may reuse earlier values
- **Every parser of**: typed Go

| Control | Kind | Default | Profiles | State | Backends | Record |
|:--|:--|:--|:--|:--|:--|:--|
| `typed-object-slabs` | setting (storage) | on | speed on, memory off, size on | adopted (speed, size) | typed Go | [136](../logs/136-measured-effect-of-the-generation-flags.md) |
<!-- /generated:facts -->

After small-result bootstrap allocations, typed struct objects and the string
nodes published to the result
([scratch match cells](../../design/implementation/scratch-match-cells.md)) use
chunks to amortize per-object allocation.

## Mechanism and Invariants

Each typed owner starts slabs at 8 cells and doubles them up to 256 cells;
[A280](A280-typed-chunk-growth.md) lets them grow further with the cells the
owner has allocated. Fresh owner state avoids reusing returned cells. One
escaped cell can retain unused siblings in its chunk, so a retained value pins
at most one slab. Bootstrap and optional liveness cleanup are separate policies.
Direct construction and Node conversion use the same object allocator.

## Scope

Generated Go typed output only. Node slabs, engine values and TypeScript
objects use different allocation policies.

A typed Document parse that may reuse values of earlier parses, every parse but the first and the first
after its history is dropped, takes no slab: each value and each list is allocated on its own
([record 104](../../design/records/104-document-reparse-values.md)).

## Controls and Measurements

With the setting off, the parser allocates each object on its own while list slab policy stays independently
selectable. It is not the bootstrap control ([A070](A070-typed-output-bootstrap.md)); the `memory` profile
turns it off to trade allocations for retained memory.

## Evidence and Implementation

Records 048/074 describe typed construction and smaller first chunks; 098 adds
independent early allocations. Retained-output controls preserve spans, sharing
and field pointers. Slab allocation can reduce object counts while increasing
retained siblings; current broad speedup is not established by the individual
allocator controls.

Evidence records: [048](../logs/048-a-typed-runtime-for-parsevalue.md),
[074](../logs/074-smaller-first-chunks-for-generated-typed-values.md),
[098](../logs/098-bootstrap-generated-typed-output-allocations.md); the growth past 256 cells is
[A280](A280-typed-chunk-growth.md)'s.

Source owners: [`astNew generation`](../../../internal/backend/codegen/golang/print/types.go),
[`disableTypedObjectSlabs`](../../../internal/backend/codegen/golang/print/generator.go),
[`objects/individual
controls`](../../../internal/backend/codegen/golang/print/gengo_typed_output_retention_test.go).

The [comparison policy](../../design/records/024-optimization-mechanism-controls.md)
distinguishes same-source controls, historical changes and full checkpoints.

Related mechanisms: [A070](A070-typed-output-bootstrap.md), [A260](A260-typed-list-slabs.md), [A280](A280-typed-chunk-growth.md).

Related rejected attempt: [record 094](../logs/094-generated-typed-output-liveness.md).

[Optimization Catalog](../README.md)
