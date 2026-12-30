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
word. Writing the cell in steps, as the call learned each part, cost generated Minilang 8.7% more instructions for a
first parse than the entries before, instead of 2.3%.

A distance does not change when an edit moves the entry, so an edit costs an entry only its count of edits, and a shift
for a value until the value is reused. A lookup applies the pending edits from the last back to the first, because it
knows where the entry is after all of them.

The engine and the Node and typed parsers of generated Go share the table. The heads of the chains are in the slots of
the Document, which it holds for the positions with entries only.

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
| Settings | 23.30 | 71.95 | 60.05 | 3.09 | 2.58 |
| CSV | 46.20 | 123.65 | 88.85 | 2.68 | 1.92 |
| Minilang | 53.34 | 358.86 | 168.38 | 6.73 | 3.16 |

Minilang has 3,910,987 entries, whose cells take 93.9 MB; 923,162 of them have a value.

Instructions of one operation, with the collector off and one processor, the least of three counts. An edit replaces one
character by itself and parses. The rows with CJK have Japanese text in comments, fields or strings.

| Document | First parse, before | After | Change | Edit, before | After | Change |
|:--|--:|--:|--:|--:|--:|--:|
| Minilang, generated Go | 474.8 M | 485.9 M | +2.3% | 1.696 M | 1.728 M | +1.9% |
| Minilang with CJK, generated Go | 485.0 M | 496.6 M | +2.4% | 1.622 M | 1.645 M | +1.4% |
| CSV, generated Go | 129.4 M | 131.5 M | +1.6% | 1.414 M | 1.413 M | −0.1% |
| CSV with CJK, generated Go | 141.9 M | 144.0 M | +1.5% | 1.483 M | 1.482 M | −0.1% |
| JSON, closures | 308.3 M | 301.0 M | −2.4% | 1.176 M | 0.968 M | −17.7% |
| JSON with CJK, closures | 119.5 M | 116.7 M | −2.4% | 0.797 M | 0.598 M | −25.0% |
| JSON, bytecode | 386.6 M | 378.9 M | −2.0% | 1.426 M | 1.219 M | −14.5% |
| JSON with CJK, bytecode | 149.8 M | 147.2 M | −1.7% | 0.940 M | 0.745 M | −20.8% |

The engine's edits also gain from a change of its text: the short pieces beside an edit are joined with it, by copying
their characters and offsets. Times were not measured.

## Correctness and Tradeoffs

Results and errors are the same. Compute units are too, but for one correction in generated Go. A result may lag behind
128 edits, and at the positions that an edit replaces, the engine and TypeScript count that edit. Generated Go did not,
and kept a result that lagged behind 129, so its next parse counted fewer units than theirs. The three now agree, and a
test compares them at 128 and 129 edits.

The memory count falls with the storage: it holds the chunks in use by the size of their records, on every backend, so a
parse that failed at a memory limit before can now succeed.

The events of an observed parse are corrected too. A guard that skips an alternative stores the failure entries of the
calls that it skips, and such an entry held no record of the input that the call examined. A call that found one, and the
calls around it, reported an examined end at their own position, one character short. The entry now holds that end, in
generated Go and TypeScript.

In generated Go an entry costs more instructions to store and to compare, since its fields are packed. Minilang pays the
most, whose positions have the longest chains.

## Decision and Limits

Adopted. **Minilang misses the target of 3 times its tree**: it keeps 3.16 times. The test of retained bytes holds
settings and CSV to 3, and Minilang only to 3.2, just above what it reaches at 20,000 lines. Three in four of its
entries belong to calls without a value, and
[record 151](151-documents-without-value-less-lexical-entries.md) found that a Document without those of its lexical
rules reparses more at each edit.

It is a representation with no second form to choose, so it has no setting (record 080).
