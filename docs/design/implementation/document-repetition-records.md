# Document Repetition Records

<!-- former-mechanism R100: The Document contract makes a resumed element no event, neither performed nor counted, and reports resumed elements in its statistics -->
<!-- former-mechanism R110: Part of the repetition records that a Document keeps for its whole text between parses, which the Document contract requires -->

A long repetition would spend its reparse looking up every unchanged element. A Document keeps records of the runs of
long repetitions, so a reparse reuses the prefix of a run, matches again around an edit, and splices in the unchanged
suffix.

## Design and Invariants

Repetitions of at least 16 elements record the positions, examined ranges, expectations and values of their elements.
After an edit, a resumption restarts near the affected element and rejoins the record where the new and old boundaries
of elements align. Reused Nodes move under the Document contract; the eligibility of captures, variables and errors
stays conservative. A list whose elements use left recursion is recorded like any other; only a
[seeded repetition](#seeded-repetitions) needs a run in which no call read a growing result. A projected repetition, a list that its action reads only as one field of each element, is resumed
as the repetition as written: its records hold the projected value of each element, so the projection changes neither
the elements a reparse reuses nor its units. Several edits without a parse between them, an aborted parse and a reset
or rollover of the edit log invalidate the saved runs. The VMs find the run sites of their bytecode from the module.

Only an edit advances the generation of the runs. A parse without an edit since the last parse keeps the map of runs
of that parse, and a rebuilt repetition can replace a record in it; a parse after an edit makes the next map. No record
and no map is copied when nothing changed.

### Seeded Repetitions

A run is reusable where its elements depend on nothing but the input that they examined. The result of a growing left
recursion is another dependency: it changes with each step of the growth. A growth that starts and ends inside an
element is part of that element, which reads the same results from the same input. Only a growth that was open when the
run started can answer an element differently the next time. It is open at the start of the run, so an element can read
it only if the rule of the repetition is on the cycle of that recursion and can reach the repetition before it consumes
input, and if the element makes a left call into the same cycle. The grammar decides this, so the Core IR marks such a
repetition `seeded` once, and every backend reads the mark.

Two other conditions were weighed:

- To refuse every run in which a call read a growing result needs no analysis, but it refuses each list of statements
  that contain left-recursive expressions, the main case that the records serve: a reparse then looks up every element.
- To count, in a seeded repetition, only the reads of the leaders of its own cycle would record a few more runs. It
  needs each memo entry to name the cycles that its evaluation read, not one bit, which is memory and work for every
  call of a Document in exchange for repetitions that a left recursion itself starts with.

A list of n statements `1+2+3;` shows what the condition is worth. Its grammar is

```
rule main = stmt* $$
rule stmt = expr ";"
rule expr = expr "+" term / term
rule term = [0-9]+
```

The reparse follows the replacement of one digit in the middle statement. "Seeded" is the condition above; "all runs" was
measured on a build that refuses every run in which a call read a growing result, whatever its repetition. The units are
the same in the closure engine and both VMs. The bytes are those of the closure engine: "retained" is
`CacheStats.EstimatedBytes` after the first parse, the capacity of the records and tables that the Document keeps times
the size of their elements, not the live heap; the limit is the least memory limit that the first parse accepts.

| Statements | Units of the first parse, both | Units of the reparse, all runs | Units of the reparse, seeded | Retained bytes, all runs | Retained bytes, seeded | Least memory limit, both |
|---:|---:|---:|---:|---:|---:|---:|
| 100 | 2,006 | 119 | 20 | 43,128 | 51,296 | 110,820 |
| 1,000 | 20,006 | 1,019 | 20 | 425,144 | 498,904 | 967,072 |
| 10,000 | 200,006 | 10,019 | 20 | 4,184,496 | 4,905,392 | 9,482,856 |

The reparse becomes independent of n. The records cost about 72 to 82 bytes for each element, 17% to 19% of what the
Document retains without them. This command prints the seeded columns and checks the units:

```sh
go test ./internal/runtime/document -run '^TestDocumentSeededRunCosts$' -v
```

The [Documents proof](../../../spec/proofs/documents.md) shows that a run recorded under the condition is reused only
with the result of a parse from scratch.

## Scope

The Documents of every backend.

## Why It Is a Design

The [Document contract](../../../spec/runtime/documents.md#reuse-model) defines runs as one of the two kinds of reuse,
which the statistics report (`ResumedElements` of [Statistics](../../../spec/runtime/documents.md#statistics)), and a
resumed element neither performs nor counts the elements it reuses
([Compute Units](../../../spec/runtime/parsing.md#compute-units)). A Document keeps its repetition records for its
whole text between parses ([Memory](../../../spec/runtime/parsing.md#memory)). A Document without runs would count and
report differently, so it is not a maintained form of the same contract.

## Evidence

Record 054 measures the reparse of a 100,000-line closure Document after an insertion and a deletion going from 11.0 to
5.1 ms, and a long CSV from 15.1 to 8.4 ms. Saved runs cost about 80 bytes for each element; Minilang Documents, whose
repetitions are short, cost about 2% more in that sample. Record 059 adds resumption to the VMs. Record 070 keeps the
runs across a parse without an edit: on a 100,000-line fixture with such a parse before the edit, 99,999 elements are
resumed again, and the closure engine goes from 6.90 to 0.778 ms and from 48.83 to 1.15 MB; without that parse, the
timing ranges overlap and allocations are the same. The benefit depends on the length of runs and on chances to rejoin.

Evidence records: [054](../../optimizations/logs/054-resuming-long-repetitions-in-a-document.md),
[059](../../optimizations/logs/059-resuming-long-repetitions-in-the-vms.md),
[070](../../optimizations/logs/070-keep-repetition-records-across-unchanged-document-parses.md),
[157](../../optimizations/logs/157-resuming-projected-repetitions-in-documents.md).

Packages: `internal/runtime/state` (run records and resumption), `internal/runtime/vm` (the run sites of the VMs),
`internal/runtime/document` (saved runs, their generations and eligibility), `pkg/runtime/libgo` (the Documents of
generated Go parsers) and the TypeScript library.

Related: [Document VM value stack](../../optimizations/mechanisms/A100-document-vm-value-stack.md),
[skip-run records](skip-run-records.md).
