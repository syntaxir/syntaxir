# Scratch Match Cells

<!-- former-mechanism A330: A representation of typed values: a typed parse builds string nodes only as scratch cells of the parser and hands the result copies of those it publishes; a parser without it would need another value model, not a slower form of this one -->

A typed Go parse builds a string node for every match of a literal, a class, `.` or an `#atomic` expression, and
many of them never reach the result: alternatives fail, actions drop captures, and memo entries hold values that no
later call reads. The cells that hold these matches are scratch of the parser, and the result holds copies of only
the matches it receives.

## Design and Invariants

**Cells.** A match cell holds the text, the range as two 32-bit positions, the index of its named node type, the fresh
flag of the parse and a link to its published node; a parser whose values have no ranges uses a form of the cell without
the range. The positions fit in 32 bits because the input of every parse is at most 2^31−1 units. A cell is 40 bytes.
Cells come from an arena of the typed parser, a chunked allocator of one generic type that the parser also uses for its
tuple and list nodes. The arena's chunks of cells start at 256 cells and grow with the cells before them, by the ratio
of [typed chunk growth](../../optimizations/mechanisms/A280-typed-chunk-growth.md), whatever that setting: a small parse
counts one 256-cell chunk, and a large one allocates logarithmically many chunks. The size of a chunk depends only on
its place in the arena. A pooled parser keeps its arena chunks for the next parse within the budget that it keeps for
all its arenas, so the cells of a parse cost no allocation once the pool is warm.

**Publication.** Publication is the conversion that hands a string node to the result: a field of a struct, a list
element, the result itself, or the public form of an open value. It is the only way a match reaches the result. The
first publication of a cell allocates a published node, the public string node of 32 bytes (or, for a parser whose
values have no ranges, the string value without a range, of 16 bytes), copies the text and the range into it and records
the link in the cell. Every later publication of the cell returns the same node, so a match handed to the result twice
is one pointer there, and two matches are two pointers. A node of a named string node type is the published node seen as
that type.

**Ranges.** The range of a cell may change until its rule returns. Setting the range of a cell that has a published
node also sets the range of the node, so the order of publication and of the end of the rule does not matter.

**Storage of published nodes.** Published nodes come from the per-parse chunks of the generated code, which also hold
the parse's struct objects and lists, and they follow the same storage settings:
[typed object slabs](../../optimizations/mechanisms/A250-typed-object-slabs.md), the
[bootstrap of the typed output](../../optimizations/mechanisms/A070-typed-output-bootstrap.md) and
[typed chunk growth](../../optimizations/mechanisms/A280-typed-chunk-growth.md). The library reaches them through an
interface that the generated chunk owner implements and that the generated conversions pass to publication. A
publication without that owner, such as the conversion of a value that the library makes by itself, allocates the node
on its own. The library has no chunks of match cells of its own.

**Typed Documents.** A Document parse does not take a pooled parser, so the cells that its memo entries hold live as
long as those entries. When an edit moves a reused value, `ParseValue` copies the cells and the published nodes it reaches,
each once per parse through a map of its own, and leaves the stored ones unchanged. A moved cell links to the moved copy of its published node, and a
published node reached from a moved struct is the same moved node, so a node shared by a struct and a memo entry stays
one node after the move.

**Memory.** The `Memory` count counts the cells by the arena chunks in use and the published nodes by the chunks of the
generated code, as typed values. It is the same on every run of a parse and does not depend on what a pooled parser did
before. Compute units count no value that a parse builds, and publication is no event of the cost, so the units are
those of a parse without this design.

## Scope

Generated typed Go output, with the library imported or embedded, in both direct construction and Node conversion.
Node parsers, the engine backends and TypeScript build their values otherwise.

## Why It Is a Design

It is a representation of the typed values, which the owner decided are implementation designs: a parser without it
would need its cells in the result again, with the parse state in every node the result holds, which is another value
model, not a slower form of this one. The storage settings above keep their controls and apply to the published nodes.

## Evidence

[Record 090](../records/090-scratch-match-cells.md) measured the prototype of this design: the heap a result keeps fell
by 11 to 52% on the measured inputs, with the same result content and compute units as before, while the bytes a cold
parse allocates and its `Memory` count grew by the copies of the published nodes. The measurement of this
implementation is [log 183](../../optimizations/logs/183-scratch-match-cells.md).

Packages: `pkg/runtime/libgo` (the cells, the arena, publication and the moves of typed Documents) and
`internal/backend/codegen/golang/print` (the chunk owner of published nodes and the conversions that pass it).

Related: [Typed Go Printing](typed-go-printing.md), [Node Layout](node-layout.md).
