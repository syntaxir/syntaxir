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

A cell and the slots name records by number, so neither holds a pointer. The records come from chunks of 64 to 4,096. A
number is a block of 64 records and the place there, so that a walk of a chain finds a record by two loads, and only
the block needs a bounds check: the type of a block has its size, so every place of a number is in it.

A call gathers its result in a draft on the stack, and the store packs the draft into the cell with one write of each
word. Writing the cell in steps, as the call learned each part, cost a first parse of generated Minilang 8.7% more
instructions than the entries before, where the draft cost 2.3% (both on an earlier form of the slots). The store also
takes the cell itself instead of getting it from a function of its own, and a walk loads each key once. These changes brought generated Go below the entries before.

Most stores add a new entry that its cell holds, at a position that has a slot, while the chunks have a free record. A
function of its own takes these. It calls nothing, so it keeps what it needs in registers, and every other store goes
the general way. A typed call passes its result to it without a draft, and fills the draft only when that function
leaves the store or the result has recovered errors or examined input to record.

Only a parse of a text without pending edits tries it. After an edit it seldom takes an entry, and the general way then
did the work again: that cost an edit of generated Minilang 2.0% of its instructions, and the engine's edits of JSON 0.4%
to 0.9%. First parses take the same either way.

A distance does not change when an edit moves the entry, so an edit costs an entry only its count of edits, and a shift
for a value until the value is reused. A lookup applies the pending edits from the last back to the first, because it
knows where the entry is after all of them.

A parse from scratch must not pay for what only a Document needs, and most of its lookups find nothing. So a parser
asks first, without a call and before it builds a key, whether the position has an entry, and only a table with chunks
looks for one there. A lookup then reads the first entry of the list, and takes it if its cell has the whole key. An
empty table keeps its storage in place for the next parse instead of being copied.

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
go test -run 'TestMemoTableBytesPerEntry|TestMemoTableFollowsEdits|TestMemoEntry|TestMemoPut' ./pkg/runtime/libgo
go test -run 'TestMemoTableMutants|TestMemoEntryMutants' ./pkg/runtime/libgo
```

## Results

The bytes that a Document of 100,000 lines keeps after its first parse, with its tree, in MB of 10^6 bytes, against
the same slots with the entries of record 196:

| Input | Tree | Before | After | Before / tree | After / tree |
|:--|--:|--:|--:|--:|--:|
| Settings | 23.30 | 71.41 | 59.61 | 3.06 | 2.56 |
| CSV | 46.20 | 121.83 | 87.20 | 2.64 | 1.89 |
| Minilang | 50.44 | 364.14 | 172.11 | 7.22 | 3.41 |

Minilang has 3,910,987 entries, whose cells take 93.9 MB; 923,162 of them have a value.

Instructions of one operation against the same slots with the entries of record 196, with the collector off and one
processor, the least of three counts. The texts have 80,000 to 155,000 characters. An edit replaces, inserts or deletes
one digit and parses; the last three columns are its change.

| Document | Parser | First parse, before | After | Change | Digit replaced | Inserted | Deleted |
|:--|:--|--:|--:|--:|--:|--:|--:|
| Settings | generated Go | 24.6 M | 24.6 M | −0.3% | +0.1% | 0.0% | +0.1% |
| Settings | closures | 48.2 M | 45.8 M | −5.0% | −9.4% | −6.2% | −6.3% |
| Settings | bytecode | 59.3 M | 56.9 M | −4.1% | −6.2% | −4.7% | −4.7% |
| CSV | generated Go | 112.9 M | 112.0 M | −0.8% | 0.0% | −0.2% | 0.0% |
| CSV | closures | 189.0 M | 182.2 M | −3.6% | −10.4% | −6.6% | −6.0% |
| CSV | bytecode | 262.5 M | 255.7 M | −2.6% | −6.9% | −5.3% | −4.5% |
| Minilang | generated Go | 421.9 M | 409.8 M | −2.9% | −1.0% | −1.6% | −1.1% |
| Minilang | closures | 669.7 M | 621.6 M | −7.2% | −16.6% | −16.9% | −17.3% |
| Minilang | bytecode | 930.5 M | 881.5 M | −5.3% | −14.1% | −14.8% | −14.8% |
| JSON | generated Go | 173.4 M | 169.8 M | −2.1% | −0.3% | −0.6% | −0.6% |
| JSON | closures | 280.0 M | 262.9 M | −6.1% | −19.7% | −18.2% | −17.9% |
| JSON | bytecode | 356.8 M | 339.8 M | −4.8% | −16.1% | −14.8% | −14.7% |

Parses from scratch of 15,000 to 84,000 characters, and of the examples of the two calculators, counted in the same way
against the entries and slots before:

| Text | Recognize | Nodes | Typed values | Closures | Bytecode |
|:--|--:|--:|--:|--:|--:|
| Left-recursive calculator | −8.8% | −4.3% | −3.7% | −4.2% | −2.7% |
| Its examples | −9.4% | −4.3% | −6.8% | −2.4% | −1.8% |
| Calculator | −0.4% | +0.1% | −0.5% | −0.1% | 0.0% |
| Its examples | −0.8% | −0.4% | −1.0% | +0.2% | −0.2% |
| Minilang | −6.9% | −3.9% | −4.0% | −2.1% | −1.3% |
| CSV | −0.3% | −0.1% | 0.0% | −0.1% | +0.1% |
| JSON | −0.2% | −0.1% | +0.2% | +0.1% | 0.0% |
| XML | −0.2% | −0.2% | −0.3% | −0.1% | 0.0% |
| Outline | 0.0% | +0.2% | 0.0% | −0.1% | 0.0% |

Two counts of one build differ by up to 0.6%. A parse allocates as much as before.

Typed values of the left-recursive calculator took 2.9% more at first, about 70 instructions for each of the 15,390
stores of that text, all of new entries with a value. The profile put them in the store: a draft in memory, and three
calls around it, each of which saves and loads what it needs. The store without a call removed the rise of a parser with
limits, but one generated without limits still took 2.4% more, which the draft alone explains: without it such a parser
takes 0.7% less than before.

The examples of the calculator, which store nothing, took up to 1.1% more at first: 110 to 285 instructions for each
parse. They were the copies of the parser at its release, which grew with the table. Cleared in place, it costs less
than before.

The time of the first parse of a Document of 10,000 lines on an Apple M5 Max, over 20 builds with the functions in other
places: the median of the paired changes and its 95% interval. The third column compares with the same slots and the
entries of record 196, the last one with these entries on slots in one buffer with a gap at the last edit, as they were
before the chunks. The chunks alone changed the geometric mean by −0.10% [−0.45, +0.23].

| Document | Parser | Against the same slots | Against slots in one buffer |
|:--|:--|--:|--:|
| CSV | closures | −4.02% [−4.71, −3.42] | −4.67% [−5.51, −3.79] |
| CSV | bytecode | −3.36% [−3.75, −2.55] | −4.55% [−5.73, −3.74] |
| CSV | generated Go | −2.36% [−3.72, −1.74] | −4.85% [−5.65, −3.99] |
| Minilang | closures | −6.40% [−7.25, −5.66] | −6.69% [−7.31, −5.30] |
| Minilang | bytecode | −5.19% [−5.47, −4.53] | −4.50% [−4.96, −4.24] |
| Minilang | generated Go | −5.82% [−7.08, −4.69] | −3.75% [−5.07, −2.90] |
| Minilang | typed generated Go | −5.94% [−6.36, −4.31] | −4.89% [−5.72, −3.28] |
| Geometric mean | | −4.61% [−4.86, −4.30] | −4.70% [−5.05, −4.43] |

The chunks alone made the first parse of generated Minilang slower, by 1.35% [+0.57, +3.14], and by 1.12% [+0.50, +3.23]
with typed values; with the compact entries every row is faster than on the one buffer.

The engine's edits also gain from a change of its text: the short pieces beside an edit are joined with it, by copying
their characters and offsets.

In a timed run of generated Go on a CSV text of 100,000 records, 1.50% of the edits that keep the length took more than
1.5 ms, against 1.00% before, and all but 2 of these 616 edits ran just before or while a garbage collection ended, so
their 99th percentile rose from 1.49 to 2.27 ms while the median stayed at 0.88 ms. The likely reason is that the
collector starts sooner on a smaller heap: an edit allocates as much as before, and 326 collections ran in place of 249.

## Correctness and Tradeoffs

Results, errors and compute units are the same.

The memory count falls with the storage: it holds the chunks in use by the size of their records, on every backend, so a
parse that failed at a memory limit before can now succeed.

In the engine the count of a very small text rises instead, so a parse close to its limit can now fail. The first chunk
of each kind has 64 records, where the chunks of the entries before started at one: 1,536 bytes of cells, 512 of values,
3,072 of extensions and 2,048 of the parts behind them. So the count of a memo table rises by less than 7,168 bytes; the
most in the tests is 6,880, for a text of 9 characters whose parse uses all four kinds. The rise depends on the entries,
not on the characters: it ends at 64 entries, where the four kinds take 9,216 bytes and the entries alone took 9,984
before, unless more than 63 entries need an extension. A text of 38 characters still counted 1,872 bytes more on
closures. The first chunk of generated Go had 256 entries before, so its count does not rise there.

A lookup stops at the entry that it finds and removes the stale entries in front of it only, where it removed those among
the first 32 entries before. So a Document can keep more stale entries, which no lookup returns, until a lookup that
passes them or a later edit removes them.

## Decision and Limits

Adopted. **Minilang misses the target of 3 times its tree**: it keeps 3.41 times. The test of retained bytes holds
settings and CSV to 3, and Minilang only to 3.45, just above what it reaches at 20,000 lines. Three in four of its
entries belong to calls without a value, and
[record 151](151-documents-without-value-less-lexical-entries.md) found that a Document without those of its lexical
rules reparses more at each edit.

It is a representation of the memo, so it has no setting (record 080), and the entries before are a former design. How a
number finds its record had other forms. With whole chunks as the unit of a number, a second check of the place cost up
to 2% more instructions on a first parse of generated Minilang. A form of these chunks without that check, by pointer
arithmetic, costs the same as the blocks, within the noise of the counts, so the blocks keep the memory safety of Go for
no work. They cost memory: a list with 8 bytes for each block, 0.4% of what a Document of Minilang keeps, and a first
chunk of 64 records where 8 were enough. A Document of one line allocates 2 to 3 KB more with its first parse.
