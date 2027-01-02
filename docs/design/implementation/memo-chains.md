# Memo Chains

<!-- former-mechanism R010: The memo structure that the complexity bounds rely on; every backend's memo, its keys and the Document reuse are built on it -->

The memo is indexed by the input position directly, so a lookup among the first 32 entries of a position hashes no key,
and an entry needs no heap allocation of its own. Rules that read variables still need keys that tell the values they
read apart.

## Design and Invariants

Each position owns a chain of entries. A key holds the rule, the recursion level and the values of the variables the
rule reads, in an order fixed at compile time. Entries and the expectations they keep live in chunk storage. When no
variable is defined, a shared empty key replaces a fresh one; it is never written. A missing variable stays distinct
from a defined value under the key comparison. A Document can splice the index of positions without changing a key.

In Go, one table serves the engine and the Node and typed parsers of generated Go. A Document keeps several
entries for each node of its tree, many of them without a value, so an entry takes storage only for what it holds:

- A cell of 16 bytes holds all of an entry that most entries need. A cell and the links of a chain name records by number
  and hold no pointer, so the garbage collector scans neither them nor the slots.
- A value has the place of its cell, in a block of 64 values beside the block of 64 cells. Cells of entries without a
  value are in blocks that have none. So no cell names a value or says that it has one.
- What does not fit goes to an extension of 48 bytes: the variables of the key and the hash of such a key, the shift of a value
  that edits moved, long distances, large expectation numbers, a present set beside an expectation. The errors recovered
  in the call and a set of several expectations go to a part of 32 bytes behind it.

The two words of a cell:

| Bits | Field | Reason for the width |
|--:|:--|:--|
| 35 | the next entry of the chain | 2^35 cells take 512 GiB |
| 29 | the rule (20), the binding level (8), whether tokens may be missing (1) | the whole key of a rule without variables; a wider one goes to the rare part |
| 7 | the outcome, silent, pinned, whether the unit before was examined, whether a seed was read, whether the examined input is not recorded, whether there is an extension | one for each |
| 17 | the edits that the entry accounts for | a Document drops its history at 65,536 |
| 16 | the expectation: none, one of 2^15 numbers less a few, or a present set below 4,096 | one expectation is the most that nearly all entries have; a quarter of the codes, which only messages with numbers above 2^14 would use, serve the other forms |
| 12 | the distance to the examined end | 4,095 |
| 6 | how far before the examined end the match ends | 63; the two gaps are small because a call looks a little past its match |
| 6 | how far before the examined end the farthest failure lies | 63, as above |

The last four take 40 bits. An extension holds these fields in full and takes the 40 bits for its number (35) and the form of
its expectations. A call that looked 64 characters or more past its match, or failed that far before the end of
what it looked at, has no room for an expectation in its cell: if it has neither a recorded one nor a present set,
the 12 bits of a present set hold the high bits of the two gaps instead. Then every gap fits that the examined end
allows. So two things send such a call to an extension: a recorded expectation, which only a parse has whose caller
asks for expectations, and a present set, which a rule of a left-recursion cycle can have in any parse. Every other call
needs an extension for its distances only when it examined 4,096 characters or more. The code of the expectation tells
the two readings apart without a branch.

Because the distances count from the position, an edit that moves an entry changes none of them.

## Scope

The closure engine, both VMs, generated Go Node and typed Go, and TypeScript. TypeScript indexes chains by position and
keys them by variables too, but allocates entries as JavaScript objects, not in Go slabs. A rule may defer or omit
ordinary memoization; left recursion and Documents have policies of their own.

## Why It Is a Design

The bounds on the work of a parse ([Conditions for Linear
Cost](../../../spec/runtime/parsing.md#conditions-for-linear-cost)) rely on memo lookups and stores that cost a
constant of the grammar for each event. Past the first 32 entries of a chain a lookup goes through an index by the
hash of the key, whose cost is bounded in expectation over the secret of the hash by the [search
factor](../../../spec/runtime/parsing.md#searches-by-hash), and a store there walks the chain to an entry that it
[replaces](../../../spec/runtime/parsing.md#replaced-entries). In a parse from a reader, a few calls walk the chain of
a position [below a commit point](../../../spec/runtime/parsing.md#entries-below-a-commit-point) without an index, at a
cost that the units bound in the sum over the parse. Moreover, the deferred memoization, the retirement of
entries, the member memo of left recursion and the reuse of Documents are built on this structure. A parser without it
would need another memo, not a slower form of this one.

## Evidence

Record 005 reports JSON going from about 130 to 85 ms with the per-position table. Record 012 removes the exponential
repeated evaluation of rules that read variables. Record 066 reports the allocations of a typed CUE configuration
falling from 128,458 to 3,006 with the shared key of undefined variables. These results concern distinct workloads and
revisions, not one combined ratio today.

How many entries a position reaches was counted on the engine, over the texts of the corpus grammars and the inputs of
the benchmarks. A parse from scratch reached at most 30 and hashed no key. A Document memoizes more rules and
keeps entries over its edits. The edits counted here insert a space, an `x` or a `(` at up to 40 places of a text and
remove it again, with a parse after each.

| Grammar | Parse from scratch | First Document parse | Document edits |
|---|---:|---:|---:|
| DuckDB | 25 | 185 | 256 |
| Python | 27 | 139 | 192 |
| Go | 30 | 91 | 100 |
| TypeScript | 26 | 57 | 110 |
| YAML | 18 | 61 | 65 |
| CUE | 15 | 51 | 65 |

The Documents of the other corpus grammars (CEL, CSV, JSON and XML) and of the benchmarks stayed at 27 entries or below.
An edit of a digit in the CSV and Minilang documents of the benchmarks hashed no key.

The first Document parse of a DuckDB query of 356 bytes hashes 3,605 keys, and that of a Python module of 602 bytes
2,043. Hashing with a secret, instead of the fixed hash used before, alone changed the instructions of these parses by:

| Text | Engine | Generated Go | Generated TypeScript |
|---|---:|---:|---:|
| DuckDB query | +2.5% | +4.3% | +2.5% |
| Python module | +1.4 to +1.7% | +2.2% | +4.3% |

Evidence records: [005](../../optimizations/logs/005-memo-table-with-per-position-chains-cf77e4f.md),
[012](../../optimizations/logs/012-memoizing-rules-that-read-variables.md),
[066](../../optimizations/logs/066-no-memo-key-allocated-for-variables-where-none-is-defined.md).

Packages: `internal/runtime/state` (the memo and the keys of calls), `internal/middleend/corepass` (the variables a rule
reads), `pkg/runtime/libgo` (the memo of generated Go parsers) and the TypeScript library.

Related: [deferred memoization](deferred-memoization.md), [memo entry retirement](memo-entry-retirement.md),
[variable environments](variable-environments.md), [variable read components](variable-read-components.md).
