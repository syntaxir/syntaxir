<!-- generated:facts -->
# A280: Typed Chunk Growth

- **Classification**: optimization ([design record 080](../../design/records/080-optimization-management.md))
- **Path scope**: Typed Go output
- **Every parser of**: typed Go

| Control | Kind | Default | Profiles | State | Backends | Record |
|:--|:--|:--|:--|:--|:--|:--|
| `typed-chunk-growth` | setting (storage) | on | speed on, memory on, size on | adopted (speed, memory, size) | typed Go | [139](../logs/139-geometric-typed-value-chunks.md) |
<!-- /generated:facts -->

The slabs of typed objects ([A250](A250-typed-object-slabs.md)), of typed lists
([A260](A260-typed-list-slabs.md)), which also hold the string nodes published to the result
([scratch match cells](../../design/implementation/scratch-match-cells.md)), stop at a fixed size without this mechanism, so their number, and the allocations of a typed `ParseValue`, grow linearly with the
output. With it they keep growing with the values their owner has handed out, and their number grows with the
logarithm of the output.
The library's own chunks grow by the same ratio whatever the setting, since they are a representation of the parse's
storage, not this mechanism ([chunked parse storage](../../design/implementation/chunked-parse-storage.md)): every
scratch arena of a typed parser, of nodes, value lists, capture frames, fields and memo entries from a 512-element
first chunk and of match cells from a 256-cell one, which a pooled parser keeps and the result holds none of; and the
chunks of the environment nodes that rebinds copy.

## Mechanism and Invariants

A slab may reach the larger of its fixed limit (256 cells, 1,024 list elements) and 1/32 of
the values its owner had allocated before it; each slab is still at most twice the one before it. An owner
counts every value it hands out, including the bootstrap values of [A070](A070-typed-output-bootstrap.md) and
the lists above the small-list limit, which are allocated on their own: a large list therefore raises the size
that the later slabs of its owner may reach, by doubling at most from one slab to the next.

Once an owner has handed out 32 times the fixed limit, its slabs grow geometrically. A retained value pins at
most one slab, of at most the larger of the fixed limit and 1/32 of the owner's earlier allocations, and the
unused tail of the last slab is at most the larger of the fixed limit and 1/33 of the owner's total. The
`Memory` limit counts the real size of every slab.

## Scope

Generated Go typed output, with the library imported or embedded, in both direct construction and Node
conversion. Where object or list slabs are off ([A250](A250-typed-object-slabs.md),
[A260](A260-typed-list-slabs.md)) it acts only on the slabs that remain. Ordinary
Node parses, the engine backends and TypeScript are unchanged.

## Controls and Measurements

With the setting off, every slab stays at its fixed limit: the parser prints the local chunk helpers with the fixed
limit, which also hold its published string nodes.

## Evidence and Implementation

Record [139](../logs/139-geometric-typed-value-chunks.md) measured it: typed `ParseValue` allocations fall by 12–37%
on the workloads that build their values directly, the doubling ratio of the allocations falls from about 2.0
(linear) to 1.26–1.71, and the bytes allocated rise by at most 1.02% (deterministic metrics). A ratio of 8
halved the allocations again but cost about 7% more bytes, the unused tail of each type's last slab.

Related mechanisms: [A070](A070-typed-output-bootstrap.md), [A250](A250-typed-object-slabs.md),
[A260](A260-typed-list-slabs.md).

[Optimization Catalog](../README.md)
