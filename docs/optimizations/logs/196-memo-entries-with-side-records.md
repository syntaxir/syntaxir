# 196. Memo Entries with Side Records

- **Status**: Implemented
- **Date**: 2026-12-10
- **Mechanisms**: none (the representation of the memo entries of the engine and the generated Go library)
- **Flags**: none

## Problem and Mechanism

After [record 150](150-compact-memo-entries-of-generated-go.md), an engine memo entry took 104 bytes, and a memo entry
of the generated Go library 88 for nodes and 96 for typed values. Every entry carried the fields that only some entries use: the record of a Document's
edits (the edits the entry accounts for and the shift of its value since then),
and, behind one pointer, the errors recovered in the call and a set of more than one expectation. A batch parse never
writes the first, and most entries have no error and at most one expectation. The engine entry also kept its
position, which is the slot that holds it.

An entry now keeps in place what every entry uses and refers to the rest through one pointer:

- in place: the value, the next entry at the position, the memo key's variables, the end, the examined input, the
  farthest failure, the rule and binding level, the outcome flags, the one expectation at the farthest failure when
  there is one, and the present set of left recursion when its leaders are among the first 16 of their cycles; a form
  byte says where the expectations and the present set are;
- in a record of edits, taken by the first entry that a Document parse stores, looks up or moves: the
  edit count and the shift;
- in a rare part behind that record: the errors, a set of more than one expectation, and a present set of
  other leaders.

| Layout | Entry | Record of edits | Rare part |
|:--|--:|--:|--:|
| Engine, before | 104 B | in the entry | 32 B |
| Engine, after | 72 B | 24 B | 24 B |
| Go library node entry, before | 88 B | in the entry | 32 B |
| Go library node entry, after | 72 B | 16 B | 24 B |
| Go library typed entry, before | 96 B | in the entry | 32 B |
| Go library typed entry, after | 80 B | 16 B | 24 B |

The engine entry drops its position. The engine's record of edits is 8 bytes larger than the library's: it also keeps
the edits at which the entry was last current in a parse, which the library keeps elsewhere.

An entry without a record reads each of its fields as zero, and a setter that writes zero to an absent record takes
none. The records come from chunks of the table that double from one record up to the table's largest chunk, as the
entries' chunks do. The engine counts each chunk by the bytes the allocator takes for it, its size class or its whole
pages, as it counts the chunks of entries since [record 150](150-compact-memo-entries-of-generated-go.md) (a chunk of
32 records of 24 bytes counts 896 bytes); the library counts each chunk by its capacity times the record's size. A
record that an entry outside a table needs comes from the heap and is not counted, as such entries are not. The
entries of a typed Document of the library belong to no table between parses: an edit that gives one of them a
record takes it from the heap, and the next parse counts it with the entry in what the Document retains, one
record's size for each. An entry keeps its records, cleared, when the table retires it or stores another result in
it, so that a reused entry takes no new record.

The slot array of a table grows by doubling, as before, and now stops at the number of positions of the whole input
when the input is all loaded, so that the last growth of a long input does not reserve up to twice the slots it can
use. The memory limit still counts the slots by their length. Sizing the array to the whole input up front was
rejected: a parse that memoizes only near its start, such as the 2^31-unit input test of the Document, would reserve
gigabytes, and the count of the slots would grow with the input instead of with the memoized positions.

The layout is the same on every backend of the engine (closure, bytecode, iterative bytecode) and in the library's
node and typed parses and Documents, through the printer that generates both.

## Applicability

| Execution profile | Status | Reason |
|:--|:--|:--|
| Engine parses, recognitions and streams, every backend | Applied | Every memo entry |
| Engine Documents | Applied | Every memo entry; the record of edits on the entries a Document touches |
| Generated Go parses, recognitions, typed parses and streams | Applied | Every memo entry |
| Generated Go Node and typed Documents | Applied | Every memo entry; the record of edits on the entries a Document touches |
| Generated TypeScript | Not applicable | Objects of the JavaScript engine |

## Reproduction

The counted bytes are the smallest memory limit under which a parse succeeds, found by bisecting `Limits.Memory` on
the `Used` of the limit error, with the engine's bytecode and closure backends, before and after this change, on the `go` grammar over a 2,096,912-byte Go source and the `json` grammar over a 16,776,958-byte JSON
text. They are counts of the memory model, not timings.

The tests that hold the layout:

```sh
go test -run 'TestMemoEntryKeepsWhatItIsGiven|TestMemoEntrySizes' ./internal/runtime/state
go test -run 'TestMemoSideKeepsItsRecords|TestMemoSideMutants|TestDocumentCountsTheTrueSizes|TestTypedSpliceCountsTheRecordsItCreates' ./pkg/runtime/libgo
go test -tags sxir_long -run 'TestMemoRecordMutantsFail|TestDocumentReuseMutantsFail|TestCallProtocolMutantsFail' ./internal/runtime/engine
```

## Results

Counted bytes of one parse, before and after:

| Grammar, backend | Input | Before | After | Change |
|:--|--:|--:|--:|--:|
| go, bytecode | 2,096,912 B | 439,671,572 B | 379,411,636 B | −13.7% |
| go, closure | 2,096,912 B | 439,634,788 B | 379,374,852 B | −13.7% |
| json, bytecode | 16,776,958 B | 566,982,152 B | 566,982,152 B | none |
| json, closure | 16,776,958 B | 566,957,608 B | 566,957,608 B | none |

The `json` grammar memoizes no result of this parse: a memory profile of it shows no allocation of the engine's memo
table, so its count is the same to the byte. The `go` grammar stores memo entries without records, and saves 32 bytes
on each.

Compute units and results are unchanged: the conformance tests of both machines and the budget tests that pin units
hold without a new value.

## Correctness and Tradeoffs

The memory limit counts entries and records at their sizes and chunks at their capacities, so the counts move with the
layout. A parse that stores entries without records counts 32 bytes less for each engine entry and 16 less for
each library entry, so a parse that failed `LimitMemory` before can now succeed at the same limit. A parse whose
entries carry errors, wide present sets or sets of more than one expectation takes a record of edits and a rare part
for each such entry and can count more than before: the recovery tests of the engine's left recursion count 48 bytes
more on each backend, from the first chunks of records of their recovered entries. The budget tests pin the new
counts.

`TestMemoEntryKeepsWhatItIsGiven` and `TestMemoSideKeepsItsRecords` check that an entry without a record gives back
every part a setter gave it, that clearing it reads every part as zero while it keeps its records, and that setting it
again takes no new chunk. `TestMemoSideMutants` and `TestMemoRecordMutantsFail` change the record accessors one at a
time (a record dropped on clear, a setter that writes nothing, a getter that reads zero, a moved entry whose record of
edits is not updated) and require a test to fail on each. A conformance binding that compares the expectation set of an
entry by identity compares it with the set it gave the entry, since a set of one expectation is now the entry's own
field.

## Decision and Limits

A representation of the memo with no second form to choose, so it has no setting (record 080). Not timed; the time
of the smaller entries and of the indirection on a Document's records is for a measurement window.
