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

- A cell of 24 bytes holds the rule, the binding level, the outcome, the number of edits the entry accounts for, the
  end, the examined end and the farthest failure as distances from the position, and one expectation. A cell and the
  links of a chain name records by number and hold no pointer, so the garbage collector scans neither them nor the slots.
- An entry with a value takes one more slot, of the size of a value.
- What does not fit goes to an extension of 48 bytes: the variables of the key and the hash of such a key, the shift of a value
  that edits moved, long distances, large expectation numbers. The errors recovered in the call and a set of several
  expectations go to a part of 32 bytes behind it.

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
