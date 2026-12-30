# 242. Compact Memo Table

- **Status**: Implemented
- **Date**: 2026-12-30
- **Mechanisms**: none (the representation of the memo of the engine and the generated Go library)
- **Flags**: none

## Problem and Mechanism

A Document keeps the results of its calls from one parse to the next, several entries for each node of its tree.
After [record 196](196-memo-entries-with-side-records.md) an entry took 72 bytes for nodes and 80 for typed values,
while [design record 091](../../design/records/091-node-value-representation.md) made the tree smaller. At
100,000 lines a Document of Minilang took 6.7 times the tree of its text.

Many of the entries of a language with a lexical grammar have no value: spaces, keywords and failed calls. They took as
much as the others. An entry also held absolute positions, which an edit before it had to change.

The table now stores an entry in parts:

| Part | Size | Holds | Which entries |
|:--|--:|:--|:--|
| Cell | 24 B | the key without variables, the outcome, the edits accounted for, the end, the examined end and the farthest failure as distances from the position, one expectation | all |
| Value | 8 B, typed 16 B | the value | those with a value |
| Extension | 48 B | variables of the key, the shift of a moved value, distances of 65,535 and more, expectation numbers past 15 bits, present sets past 5 bits | those that need one |
| Rare part | 32 B | recovered errors, a set of several expectations, a key past its bits | those that need one |

A cell and the slots name records by number, so neither holds a pointer. The records come from chunks of 8 to 4,096, and a
number is the chunk and the place there, so that a walk of a chain finds a record by two loads.

A call gathers its result in a draft on the stack, and the store packs the draft into the cell with one write of each
word. Writing the cell in steps, as the call learned each part, cost a first parse of generated Minilang 8.7% more
instructions than the entries before, where the draft cost 2.3% (both on an earlier form of the slots).

A distance does not change when an edit moves the entry, so an edit costs an entry only its count of edits, and a shift
for a value until the value is reused. A lookup applies the pending edits from the last back to the first, because it
knows where the entry is after all of them.

The engine and the Node and typed parsers of generated Go share the table. The heads of the chains are in the slots of
the Document. Where at most a quarter of the positions of a chunk have entries, it keeps slots for these positions
only; elsewhere it keeps one of 8 bytes for each position.

## Applicability

| Execution profile | Status | Reason |
|:--|:--|:--|
| Engine parses, recognitions, streams and Documents, every backend | Applied | Every memo entry |
| Generated Go parses, recognitions, typed parses, streams and Documents | Applied | Every memo entry |
| Generated TypeScript | Partial | Documents apply edits in the same order; entries stay objects of the JavaScript engine |

## Reproduction

```sh
go run ./bench/metrics collect -parts retained
go test -run 'TestMemoTableBytesPerEntry|TestMemoTableFollowsEdits|TestMemoEntry' ./pkg/runtime/libgo
go test -run 'TestMemoTableMutants|TestMemoEntryMutants' ./pkg/runtime/libgo
```

## Results

The bytes that a Document of 100,000 lines keeps after its first parse, with its tree, in MB of 10^6 bytes, against
the same slots with the entries of record 196:

| Input | Tree | Before | After | Before / tree | After / tree |
|:--|--:|--:|--:|--:|--:|
| Settings | 23.30 | 71.41 | 59.50 | 3.06 | 2.55 |
| CSV | 46.20 | 121.83 | 86.99 | 2.64 | 1.88 |
| Minilang | 53.34 | 367.00 | 174.21 | 6.88 | 3.27 |

Minilang has 3,910,987 entries, whose cells take 93.9 MB; 923,162 of them have a value.

Instructions of one operation against the same slots with the entries of record 196, with the collector off and one
processor, the least of three counts. The texts have 80,000 to 155,000 characters. An edit replaces, inserts or deletes
one digit and parses; the last three columns are its change.

| Document | Parser | First parse, before | After | Change | Digit replaced | Inserted | Deleted |
|:--|:--|--:|--:|--:|--:|--:|--:|
| Settings | generated Go | 26.2 M | 27.3 M | +4.2% | +0.1% | −0.2% | +0.1% |
| Settings | closures | 49.5 M | 48.6 M | −2.0% | −9.4% | −6.0% | −6.3% |
| Settings | bytecode | 60.7 M | 59.7 M | −1.7% | −6.4% | −4.7% | −4.7% |
| CSV | generated Go | 117.5 M | 120.4 M | +2.5% | 0.0% | 0.0% | 0.0% |
| CSV | closures | 192.5 M | 189.4 M | −1.6% | −10.3% | −6.8% | −6.2% |
| CSV | bytecode | 266.8 M | 263.4 M | −1.3% | −7.0% | −5.2% | −4.6% |
| Minilang | generated Go | 445.2 M | 457.7 M | +2.8% | +2.9% | +2.4% | +2.1% |
| Minilang | closures | 686.0 M | 660.5 M | −3.7% | −14.2% | −15.0% | −15.0% |
| Minilang | bytecode | 946.2 M | 919.4 M | −2.8% | −12.5% | −12.8% | −13.2% |
| JSON | generated Go | 184.2 M | 191.0 M | +3.7% | +1.4% | +0.4% | +0.7% |
| JSON | closures | 287.8 M | 281.1 M | −2.3% | −18.6% | −16.8% | −16.8% |
| JSON | bytecode | 364.7 M | 358.0 M | −1.8% | −15.1% | −13.9% | −13.6% |

The engine's edits also gain from a change of its text: the short pieces beside an edit are joined with it, by copying
their characters and offsets. Times were not measured.

## Correctness and Tradeoffs

Results and errors are the same. Compute units are too, but for one correction in generated Go. A result may lag behind
128 edits, and at the positions that an edit replaces, the engine and TypeScript count that edit. Generated Go did not,
and kept a result that lagged behind 129, so its next parse counted fewer units than theirs. The three now agree, and a
test compares them at 128 and 129 edits.

The memory count falls with the storage: it holds the chunks in use by the size of their records, on every backend, so a
parse that failed at a memory limit before can now succeed.

In generated Go an entry costs more instructions to store and to compare, since its fields are packed: a first parse
takes 2.5% to 4.2% more, and an edit of Minilang, whose positions have the longest chains, 2.1% to 2.9% more.

## Decision and Limits

Adopted. **Minilang misses the target of 3 times its tree**: it keeps 3.27 times. The test of retained bytes holds
settings and CSV to 3, and Minilang only to 3.3, just above what it reaches at 20,000 lines. Three in four of its
entries belong to calls without a value, and
[record 151](151-documents-without-value-less-lexical-entries.md) found that a Document without those of its lexical
rules reparses more at each edit.

It is a representation with no second form to choose, so it has no setting (record 080).
