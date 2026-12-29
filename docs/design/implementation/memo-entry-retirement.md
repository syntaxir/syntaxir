# Memo Entry Retirement

<!-- former-mechanism R040: The stream contract bounds a stream's memory by its window, which needs the storage of dropped entries returned, and Documents report retired entries in their statistics -->

Removing the lookup slot of a memo entry is not enough while the slab that holds the entry still refers to its result.
Retirement clears those references and makes the storage of the entry reusable.

## Design and Invariants

When an entry is replaced, pruned or invalidated, retirement clears what it owns: the Node, the environment, the
recovered errors and the expectations. Pruning a stream keeps a seed that an active left-recursion frame still owns;
replacing a seed retires the old entry only after the frame has installed its next result. A free entry is reused
without changing any result already handed out. This bounds the storage of obsolete entries, not what results keep.

## Storage of the Values That Entries Keep

A Document also has to let go of the values that no entry refers to any more. The values that one parse builds have two
lifetimes. Those at the place of an edit stay in use until that place is edited again. The root, the lists above the
place and the other values that contain it are replaced after the next edit, wherever it is. In a common chunk, a value of
the first kind keeps the chunk, the chunk keeps the root of its parse, and the root keeps every value that later edits
replaced, so the storage grows with every edit. Taking new chunks for each parse, or smaller ones, does not help.

One property, fixed when a parse starts, therefore decides where its values go:

- **A parse from scratch** (every parse outside Documents, the first parse of a Document and the first after its history
  was dropped) takes values, lists, field lists, side records, sets of expectations and typed values from chunks, and its
  texts are parts of the text. A Document keeps the values of at most one such parse for each memo table.
- **A parse that starts with entries or run records of an earlier one** gives each of them an allocation of its own size,
  except the lists of a [run site](skip-run-records.md) that end at the same element (below).
  Only the code that would take a new chunk asks which kind of parse it is, so the path of a parse from scratch is the
  same.

A text of a parse of the second kind is a copy. Otherwise a token would keep the text that an edit made, or the text that
the caller inserted. A text of at most 64 bytes is copied on its own. A longer one is a part of a block of fewer than 16
times its length, which the parse makes once, so nested values that one parse builds, whose texts contain one another,
share their bytes; the blocks of one size overlap at most twice, and there are fewer than ten sizes, so a parse copies at
most a constant times the text. A parse shares no text that it takes itself with an earlier parse; a moved copy of a
value keeps the strings of that value.

The text itself keeps little of the strings that it came from. The engine copies the pieces of a string, the initial text
or an inserted one, of which less than a quarter is left. In generated Go the chunks of the initial text are parts of the
given string, and an edit gives each chunk that it makes a string of its own. Generated Go and TypeScript parse from a
buffer that grows with the text and does not shrink with it. A drop of the history lets go of a buffer, and in Go of the
given string, more than four times as long as the text; the next parse reads the whole text, so the copy adds only a
constant factor to it.

An edit that keeps less than a quarter of the longest text since the last drop, when that text has at least 4,096 units,
drops the whole history, so a Document never keeps the storage of a text more than four times as long as its own. Without
the drop a replacement of a whole text kept the values of the old one beside the new ones: the new values are allocated
one by one, since a parse after an edit takes no shared chunks, and the old table is walked to retire its entries. The
parse after the drop is one from scratch and takes chunks again. The rule compares the units that the edit keeps, not the
length after it, so a replacement by a text of the same length drops the history, and it compares them with the longest
text and not with the one before the edit, so many small deletions drop it as one large deletion does. The inserted and
deleted units pay for the parse from scratch ([Drops of the History](../../../spec/proofs/documents.md#lemma-8-drops-of-the-history)).
The decision is one Exec IR function, printed for the engine, the library of generated Go and the TypeScript runtime.
Texts below 4,096 units keep their history whatever an edit does, since a whole history of such a text is small. A batch
drops the history always, so the rule is applied to single edits only.

The storage that a Document keeps is then at most the values that its entries, runs and results reach, the values and text
of one parse from scratch, the memo table and the log of at most 65,536 edits (24 bytes for each in the engine and 16 in
generated Go, at most about 2 MB). A value that one edit leaves in use keeps only itself and its own parts.

The bound fails today in two cases. Values nested D deep can keep up to D times what a parse from scratch builds, when
edits change the levels one after another from the inside out, so that each level was last built, moved or captured by a
parse of its own:

- A backend that brings a reused value up to date by copying it copies everything inside it. The entry that was looked up
  takes the copy, and the entries of the values inside keep the ones they had.
- A text captured at each level is copied in the parse that built the level, with the texts of all levels inside it.

The other case needs no nesting. The lists of a run site that end at the same element are parts of one array within a
parse, and each parse makes an array of its own. When edits change the elements from the last to the first, the entry of
each element can keep the array of another parse, up to one array for each element: in the engine, a Document of 800
elements went from 0.7 MB to 6.3 MB, and one of 400 from 0.4 MB to 1.9 MB. An entry that lags more than 128 edits
behind is dropped when a lookup passes it, but that does not limit the arrays where every parse looks up every list: each
entry is then brought up to date and stays. Separate storage for each list would not help: one parse can build a list from
every element to the end, in time and storage proportional to the number of elements only because the lists share it.

A change notification compares with the last snapshot. Snapshots share the records of nodes that did not change. A
snapshot that shares none holds its records in one array; in every other one, a new record is an allocation of its own.
Besides its own records, the last snapshot therefore keeps at most the array of one earlier snapshot. A snapshot after a
drop of the history shares nothing with one from before it, whose text it would keep.

In the engine and in the library of generated Go, one function drops the whole history, and storage that a Document gains
belongs there. A Document of generated Go has one memo, of nodes, which `Parse` and `ParseValue` share.

Outside these two cases the storage still rises while edits reach new places, ever more slowly, until an edit drops the
history. In a CSV text of 10,000 lines it went from 17 MB to 22 MB in the first 16,384 edits and to
26 MB in 65,000. An entry takes a record of 24 bytes when an edit first moves it and keeps the record when it is
reused, so there is at most one for each entry, and the values that parses build at new places come beside the chunks
of the first parse, which stay while any value in them is in use.

The price is one allocation for each value that a parse after an edit builds. Such a parse builds the values at the place
of the edit and those that contain them.

The memory limit counts the table, the runs, the edits and the stacks that a Document keeps, not the values and texts that
the entries refer to, so it reports less than is kept.

## Scope

The memo storage of the engine, shared by the closure engine and both VMs, in streams and Documents in particular. The
stream runtimes of generated Go and TypeScript keep their own account of the storage that each commit lets go of.

## Why It Is a Design

A stream returns the storage of the elements it has delivered, so its memory count bounds its window, not its length
([Memory Limit](../../../spec/runtime/parsing.md#memory-limit)); an entry that is unlinked but still holds its result
would keep that storage. A Document reports the retired entries it keeps for reuse (`RetiredMemoEntries` of its
[statistics](../../../spec/runtime/documents.md#statistics)). A memo that did not retire entries would break the first
and change the second, so it is not a maintained form of the same contract.

## Evidence

Record 067 measures the retention growth of discarded streams falling from tens or hundreds of MiB to 34–137 KiB, and
fewer allocated bytes on streams that memoize and grow left recursion. Batch timing stayed within about 4%. The result
bounds obsolete ownership on those workloads; it is not a bound on the total heap.

Evidence records: [067](../../optimizations/logs/067-retire-memo-entries-when-their-lookup-slots-are-removed.md).

Packages: `internal/runtime/state` (the memo, the ownership of left-recursion seeds and the storage of values),
`pkg/runtime/libgo` (the storage of the values of generated Go) and `internal/runtime/document`
(the invalidation of entries by edits).

Related: [left-recursion growth](../../optimizations/mechanisms/M060-left-recursion-growth.md),
[bounded stream storage](stream-storage.md),
[Document memo edits](../../optimizations/mechanisms/R070-document-memo-edits.md).
