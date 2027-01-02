# 242. Compact Memo Table

- **Status**: Implemented
- **Date**: 2026-12-30; cells of 16 bytes 2027-01-02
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
| Cell | 16 B | the key without variables, the outcome, the edits accounted for, the end, the examined end and the farthest failure as distances, one expectation or a present set | all |
| Value | 8 B, typed 16 B | the value | those with a value |
| Extension | 48 B | variables of the key, the shift of a moved value, distances, expectation numbers and present sets past the bits of the cell, a present set beside an expectation | those that need one |
| Rare part | 32 B | recovered errors, a set of several expectations, a key past its bits | those that need one |

A cell and the slots name records by number, so neither holds a pointer. The records come from chunks of 64 to 4,096. A
number is a block of 64 records and the place there, so that a walk of a chain finds a record by two loads, and only
the block needs a bounds check: the type of a block has its size, so every place of a number is in it.

The cell took 24 bytes at first, and the results below are of that form up to [Cells of 16
Bytes](#cells-of-16-bytes), which says what changed.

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
go test -run 'TestMemoTableBytesPerEntry|TestMemoTableFollowsEdits|TestMemoEntry|TestMemoPut|TestMemoCellForms|TestEntriesKeepTheirValues' ./pkg/runtime/libgo
go test -run TestLongLooksMemoBytes ./internal/runtime/document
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

### Cells of 16 Bytes

A cell of 24 bytes spent 35 bits on the reference to a value, which three in four entries of Minilang do not have, and 16
bits on each of three distances that lie close together. Now the value stands beside its cell, in a block at the same
place, and the cell packs the examined end in 12 bits and how far before it the match ends and the farthest failure
lies in 6 each. [Memo chains](../../design/implementation/memo-chains.md) gives every field and the reason for its
width.

Over the corpus grammars and the benchmark inputs, at most 0.023% of the entries that had no extension have one of
these distances past its bits, counted with the end of the match in the field of 12. Other splits of the 24 bits fit as well: 12, 5 and 7 bits left out up to 0.13%, 13, 6 and 5
up to 0.023%, 14, 5 and 5 up to 0.12%. Three distances of 8 bits that do not build on one another left out up to 1.3%.

The bytes that a Document keeps, and the instructions of the first parse and of an edit with its parse, against
the cells of 24 bytes. The edits are 1,024 that replace a digit. Single runs, with the collector off and one processor;
the calculator's first parse and the edits of CSV, Go and the generated Settings are the least of six, as runs of one
binary differ there by more than the change. "Per tree" is what the Document keeps for each byte of its tree.

| Generated Go | Kept | After the edits | Per tree, before | After | First parse | Edit |
|:--|--:|--:|--:|--:|--:|--:|
| Calculator | −11.4% | −7.9% | 2.20 | 1.95 | +0.2% | −2.3% |
| Left-recursive calculator | −17.0% | −13.0% | 3.53 | 2.93 | −0.6% | −1.5% |
| CEL | −9.4% | −8.2% | 1.34 | 1.21 | −0.6% | −2.1% |
| CSV | −7.2% | −6.7% | 1.93 | 1.79 | −0.1% | −0.1% |
| CUE | −14.1% | −13.6% | 8.51 | 7.31 | −4.6% | −2.8% |
| DuckDB | −14.4% | −13.5% | 3.75 | 3.21 | −4.0% | −6.2% |
| Go | −16.1% | −14.7% | 2.69 | 2.26 | −0.6% | −1.8% |
| JSON | −16.0% | −15.1% | 3.61 | 3.03 | −0.1% | −0.3% |
| Minilang | −17.9% | −16.9% | 3.41 | 2.80 | −0.4% | −1.0% |
| Minilang, typed values | −17.9% | −16.9% | 7.67 | 6.30 | −0.4% | −1.0% |
| Outline | −7.2% | −6.3% | 2.62 | 2.43 | −1.9% | −4.7% |
| Python | −9.2% | −9.6% | 6.99 | 6.34 | −4.5% | −4.2% |
| Settings | −5.4% | −4.8% | 1.96 | 1.86 | −0.1% | −0.4% |
| TypeScript | −9.8% | −9.6% | 3.69 | 3.33 | −3.7% | −3.7% |
| XML | −12.3% | −11.5% | 2.71 | 2.37 | 0.0% | −0.4% |
| YAML | −8.3% | −7.9% | 6.56 | 6.02 | −4.4% | −9.6% |

| Closures | Kept | After the edits | Per tree, before | After | First parse | Edit |
|:--|--:|--:|--:|--:|--:|--:|
| Calculator | −9.7% | −6.9% | 1.34 | 1.21 | +0.2% | −1.4% |
| Left-recursive calculator | −15.2% | −12.0% | 2.01 | 1.71 | −0.9% | −1.1% |
| CEL | −8.1% | −7.2% | 1.27 | 1.17 | −0.4% | −1.3% |
| CSV | −5.3% | −5.0% | 2.59 | 2.45 | −0.2% | −0.2% |
| CUE | −11.9% | −11.6% | 6.85 | 6.03 | −3.5% | −1.1% |
| DuckDB | −12.2% | −11.6% | 2.83 | 2.48 | −3.0% | −4.9% |
| Go | −11.5% | −10.8% | 1.61 | 1.43 | −0.5% | −1.2% |
| JSON | −14.0% | −13.4% | 4.03 | 3.47 | −0.1% | −0.3% |
| Minilang | −15.9% | −15.2% | 3.59 | 3.02 | −0.2% | −0.9% |
| Outline | −6.1% | −5.5% | 2.91 | 2.73 | −1.1% | −3.5% |
| Python | −8.3% | −8.7% | 3.58 | 3.28 | −3.2% | −3.3% |
| Settings | −4.0% | −3.2% | 2.62 | 2.51 | −0.1% | −0.1% |
| TypeScript | −8.0% | −7.7% | 3.29 | 3.03 | −2.2% | −2.7% |
| XML | −10.6% | −10.0% | 3.03 | 2.71 | 0.0% | −0.3% |
| YAML | −7.9% | −7.6% | 5.77 | 5.31 | −2.9% | −8.2% |

Compute units are equal in every row. A parse without a Document takes −1.7% to +0.3% instructions, and counts up to 9.5%
less memory.

Part of the change in instructions is not of the cell. An entry that needs an extension now fills it in one step, where
it moved there what the cell held and then set each field. That alone, on the cells of 24 bytes, changed the first parse of
CUE by −2.9%, DuckDB −1.1%, Outline −1.5%, Python −2.0%, TypeScript −2.6% and YAML −3.7% in generated Go, the other first
parses by at most 0.1% and the edits by −1.1% to +0.1%, with the same memory.

An earlier form of these cells made the edits of Outline and YAML 2.7% slower and those of CUE 2.4%: the functions that read
a distance had grown past what the compiler inlines, so every check of an entry after an edit made calls, and every
store tried the wider forms of the expectation. The functions now find the extension by its number in place, and a
store tries the plain form first.

**The worst case of the cell** is a call that looked 64 characters or more past its match, or failed that far before the
end of what it looked at, and has a recorded expectation or a present set. It takes an extension: 72 bytes with its value,
where it took 32. Only a parse whose caller asks for expectations records them, but a call of a rule in a left-recursion
cycle can have a present set in any parse. A call with neither stays in its cell.

A grammar whose every item matches one word and then fails 25 words later has such an expectation in three of four entries
(`TestLongLooksMemoBytes`). With a left-recursion cycle around the same item, a quarter of the entries have a present
set and look that far:

    rule main = (e+ ";")* $$
    rule e = q "-"?
    rule q = &"z" e "-" / t
    rule t = w ("abc " … 25 times … "!")?
    rule w = [a-z]+ " "

On 20 times 400 words and a semicolon the engine's memo of 32,085 entries, without its slots, takes 1,181,696 bytes where it
took 1,048,576 (+12.7%), with no expectations asked for. With them it takes 1,970,176 where it took 1,053,696 (+87%).

A smaller extension for these calls would make each read of an extension ask which kind it is, and up to 62% of the
entries of a text have one for the variables of their key.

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

Cells of 16 bytes change these numbers: the first chunk takes 1,024 bytes for cells without a value, and 1,536 for cells
with one and their values. So a memo that has entries of both kinds counts 2,560 bytes at first where it counted 2,048, and
one without values 1,024 where it counted 1,536.

A lookup stops at the entry that it finds and removes the stale entries in front of it only, where it removed those among
the first 32 entries before. So a Document can keep more stale entries, which no lookup returns, until a lookup that
passes them or a later edit removes them.

## Decision and Limits

Adopted. With cells of 24 bytes Minilang missed the target of 3 times its tree, at 3.41 times. With cells of 16 bytes it
keeps 2.80 times on generated Go, and the test of retained bytes holds settings, CSV and Minilang to 3. On closures it
keeps 3.02 times. Three in four of its entries belong to calls without a value, and
[record 151](151-documents-without-value-less-lexical-entries.md) found that a Document without those of its lexical
rules reparses more at each edit.

It is a representation of the memo, so it has no setting (record 080), and the entries before are a former design. How a
number finds its record had other forms. With whole chunks as the unit of a number, a second check of the place cost up
to 2% more instructions on a first parse of generated Minilang. A form of these chunks without that check, by pointer
arithmetic, costs the same as the blocks, within the noise of the counts, so the blocks keep the memory safety of Go for
no work. They cost memory: a list with 8 bytes for each block, 0.4% of what a Document of Minilang keeps, and a first
chunk of 64 records where 8 were enough. A Document of one line allocates 2 to 3 KB more with its first parse.
