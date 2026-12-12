# Chunked Parse Storage of Generated Go

The library of generated Go parsers takes the storage that a parse builds from chunks, so that the allocations of a
parse grow with the logarithm of its input rather than with the input: the scratch arenas of a typed parse, the
environment nodes of rebinds, and the syntax errors and error values of a batch parse. The typed values of the result
come from the chunks of the generated code, under their own storage settings.

## Design and Invariants

**Scratch arenas.** A typed parser keeps its scratch in arenas of one element type each: the tuple and list nodes, the
value lists, the capture frames, the fields, the memo entries and the match cells
([Scratch Match Cells](scratch-match-cells.md)). An arena's first chunk is 512 elements (256 for match cells), and each
later chunk is the larger of that size and 1/32 of the elements of the chunks before it, the ratio of the typed value
chunks. The size of a chunk depends only on its place in the arena, so a parser that starts without kept chunks
allocates logarithmically many chunks for a large parse, and a chunk kept from an earlier parse has the size this parse
would have given it.

**Large slices.** A request longer than a quarter of the first chunk, such as the value list of a node with many
children, is allocated on its own with the capacity of its class: the least power of two that holds it. An arena keeps
the slices of each class from one parse to the next as it keeps its chunks, and a later parse takes a kept slice of the
class before it allocates one.

**Keeping scratch.** When a pooled parser ends its parse, its arenas keep their leading chunks and then their large
slices, smallest class first, as long as they fit the budget of the scratch that a parser keeps (16 MiB for all its
scratch). A kept chunk or slice is cleared only where the parse used it; one that does not fit is dropped uncleared. A
parse whose scratch exceeds the budget allocates the rest again on the next parse, which is still logarithmically many
chunks.

**Environment nodes.** The nodes that a rebind copies come from chunks of the parse that are never reused
([Variable Environments](variable-environments.md)).

**Syntax errors of a batch parse.** A recovering parse builds a syntax error, its lists of expected entries and
messages, its text and, in a typed parse, an error or missing value for each recovery. A batch parse takes them from
chunks of the parse, one for each type: the errors, the strings of their lists, the bytes of their texts, the error
values and the missing values. The first value of each chunk is allocated on its own, at its size, so a parse that fails
with one error takes no chunk for it; later chunks grow by doubling and then with the values before them, as the typed
value chunks do. The text of an error is built without formatting, with the same content as the error's `Error()`. The
chunks are never reused, since the errors and the values made from them belong to the result. A retained error keeps at
most its chunk and the chunks of the strings and the text that it points into. A stream and a Document allocate each error on its own: a stream drops the errors it reported at its
commits and a Document keeps errors in its memo across parses, so a chunk would keep more than they count.

**Memory.** The `Memory` count counts an arena by the chunks in use and the large slices the parse took, by the
capacity of their class; the environment nodes and the error chunks by the chunks they take. Each count depends only on
the parse, not on what a pooled parser did before. Compute units count none of this storage.

## Scope

Generated Go output, Node and typed, with the library imported or embedded. The engine backends and TypeScript allocate
their scratch otherwise.

## Why It Is a Design

The storage of a parse is a representation: the target that the allocations of a typed `ParseValue` grow with the
logarithm of the input holds only if every structure that a parse builds in proportion to its input comes from chunks.
A parser without this storage would not be a slower form of the same contract but one whose allocations grow with the
input.

## Evidence

[Log 201](../../optimizations/logs/201-chunked-parse-storage.md) measures the allocations at one, two and four times the
benchmark inputs before and after this storage, and the bytes against the standard library.

Packages: `pkg/runtime/libgo` (the arenas, the environment chunks and the error chunks).

Related: [Scratch Match Cells](scratch-match-cells.md), [Variable Environments](variable-environments.md).
