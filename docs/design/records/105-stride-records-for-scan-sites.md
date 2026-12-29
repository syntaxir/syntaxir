# 105. Stride Records for Scan Sites

- **Status**: Accepted (2026-12-20: the owner decided the five questions as recommended; amended 2026-12-22: no control, and a first crossing at the hot span; see [Decisions](#decisions))
- **Author**: @ornew
- **Date**: 2026-12-20

## Summary

A [scan site](../../../spec/runtime/parsing.md#scan-sites) keeps one record for each walk, at the
start of the walk, and none for the positions inside it. A walk that begins inside a run of the class
that an earlier walk covered therefore finds no record and walks the rest of the run again. When a
failed alternative or a failed lookahead makes the site walk again from each position of a run, the
walks cost the square of the run's length. A repetition of a one-character literal is a run site
instead, whose records cover every position a walk visits, and it stays linear in the same shapes:

| Control | Repetition | Cost at n = 250 / 500 / 1000 | Slopes |
|:--|:--|:--|:--|
| E1 `main = (a / "a")* $$`, `a = X "c"` | `"a"*` | 1498 / 2998 / 6004 | 1.00 1.00 |
| E1 | `[a]*` | 31936 / 126592 / 503296 | 1.99 1.99 |
| E9 `main = ("a" !rest)* "a"* $$`, `rest = X "c"` | `"a"*` | 1492 / 2992 / 5992 | 1.00 1.00 |
| E9 | `[a]*` | 31648 / 125824 / 501760 | 1.99 2.00 |

(Compute units of the complexity test harness on main with the default build tags and compile options,
over the inputs a^n, identical on the closure, bytecode and iterative backends. `X` is the repetition
of the second column.)

The planned change that scans a repetition of a one-character literal as its class, so that `"a"*`
and `[a]*` are the same site, would turn the first rows into the second. That change waits for this
record.

This record replaces the start records of scan sites with **stride records**, rather than making
single-character repetitions run sites:

- A **stride position** is a character boundary at which a walk crosses a multiple of a constant `S`
  of position units. Every walk through a run of the class crosses the same stride positions, whatever
  its start.
- A walk of a hot site, once it has matched `T` characters, looks up the record of each stride
  position it reaches. A record holds the rest of a walk from that position. Every walk records the
  stride positions it crossed after its first `T` characters, whether it took a record or not.
- Every walk then takes a record within `T` characters plus `S` units for each crossing that it is the
  first to record. Over a parse, the walks of a site cost the input length plus a
  constant per walk, in every order of their starts. The records of a run take one entry for each `S`
  units.

The alternative, making a restartable repetition of one character a
[run site](../../../spec/runtime/parsing.md#run-sites), adds no mechanism. But 55 of the 58 scan sites
in the grammar corpus (counted per rule and flag) are restartable, so it would give up the scan loop (mechanism M040) for almost
every trivia rule, and it keeps a record for each position.

## Motivation

### Where the Walks Go Again

The walk of a scan site from a position `r` ends at `end(r)`, the first position at or after `r`
that holds no character of the class. That end is the same for every start inside one run: for
`s ≤ r < end(s)`, `end(r) = end(s)`. The rest of the walk from `r` (its end, its examined range, the
elements after `r`) is therefore a part of what the walk from `s` already found
([Scan Sites](../../../spec/proofs/run-sites.md#scan-sites) of the Run Sites proof). Today's records
cannot give it, because a record is keyed by the start of the walk that made it, and a walk looks up
only its own start, after `T` characters.

E1 walks `[a]*` from 0, fails `"c"`, matches `"a"` at 0, then walks `[a]*` from 1, and so on. Each
walk starts at a new position, so none finds a record, and the `n` walks cost `n²/2` tests. E9 makes
the same walks inside the lookahead `!rest`. Starts can also go backwards:

```sxir
rule r = "a" r "b" / w "c"
rule w = [a]*
```

On a^n, `r` at 0 descends to `n` through its first alternative. Each level then fails and walks
`[a]*` from its own position, at `n`, `n − 1`, …, `0`, and the walk from `i` costs `n − i`. (The
class sits in its own rule because a scan site is in a rule that calls no rule.) This is the control
E-desc in [Testing](#testing). On main it costs 32128, 126753, 503503 and 2007003 units at
n = 250, 500, 1000 and 2000: each doubling multiplies it by about 3.97, as for E1.

[Lemma 5](../../../spec/proofs/run-sites.md#lemma-5-cost-of-scan-records) bounds each walk with
records against the same walk without them. Of walks from different starts, it says: "Walks from
different starts each pay their own length, which this lemma does not bound."

### Why Run Sites Do Not Have the Gap

A walk of a run site that starts recording records every position it visited, and a later walk looks
up the slot of each position it reaches ([Skip Runs](../../../spec/runtime/parsing.md#skip-runs)). A
walk from inside a recorded run therefore stops at its first iteration. That is what keeps the
`"a"*` rows linear. Run sites exclude a repetition of a single character, which "an implementation
scans without records", so `[a]*` falls to the scan site. A scan site is faster per character, but it
lacks the interior records.

### What Is at Stake

- Grammars that write a class pay a quadratic cost in these shapes, which the literal form avoids.
  No linear claim breaks: the classifier claims polynomial cost for E1 and unknown cost for E9.
- Scanning `"a"*` as its class extends the gap to the literal form, so that change waits for this one.

## Goals

- `"a"*` and `[a]*` are linear in E1, E9 and E-desc on every backend (closure, recursive and iterative
  bytecode machine, generated Go, generated TypeScript), with equal compute units across backends.
- Records stay exact: a walk that takes one leaves what the walk without records leaves (R1 of the
  [linear-cost proof](../../../spec/proofs/linear-cost.md)).
- The walks of a site cost the input they cover plus a constant per walk, in any order of starts.
- The memory of a site's records is the input its hot walks cover divided by `S`, plus a constant per
  run, plus, for walks with values, one element sequence per run, at most twice the length of the
  positions its walks covered. Like the records of run sites, these last one parse. A
  [Document](../../../spec/runtime/documents.md) retains none of them between parses. The
  retention rules of record 104 (a Document keeps alive no value of an earlier parse beyond what its
  memo, repetition records and stacks reference) are unchanged. Within one Document parse, a memoized
  list that shares a run's sequence keeps the whole sequence alive, at most twice the run, as a
  shared suffix of a run site's elements does today.
- The new cost outside the walks is named: a recognition whose scan site turns hot builds the 088
  index up to the furthest converted offset, which it builds today only to report an error.

## Non-Goals

- Changing the classifier: E1 and E9 keep their classes. Claiming linear cost for them is a later
  step, once the proof covers the stride records.
- Records for repetitions of several characters at scan sites, a separate open item.
- Repetitions that a Document resumes, which keep no records, as today.

## Design

### Positions, Offsets and Character Boundaries

Under [record 088](088-utf8-input-in-place.md), the parser keeps **offsets** in the encoding of its
input (UTF-8 bytes in Go and the engines, UTF-16 indices for a JavaScript string). The specification's
**positions** count the position unit. Units must be identical on every backend, and where a walk
takes a record decides how many characters it tests before it does. Two choices follow:

1. **Strides in positions.** A stride position is defined in the position unit, the same on every
   backend. A walk needs the position of its offset once, when it reaches `T` characters, and gets it
   from the 088 index. After that it advances its position by the width of each character it matches,
   which under 088 the walk already counts as units ("the walk of a run or scan site count the
   characters they advance over"). The extra cost:
   - one index conversion for each hot walk that reaches `T` characters, constant time once the
     index is built;
   - building the index up to the highest converted offset. That is one pass that classifies eight
     bytes at a time and keeps 4 bytes for each 64 bytes of input. A recognition that reports no error
     builds no index today, and would build one once a scan site turns hot;
   - nothing in the `Bytes` unit over UTF-8, where offsets are positions;
   - per character, a comparison of the unit count against the next stride, which replaces the
     `count == T` comparison. Whether that leaves the per-character cost of the loop unchanged is not
     measured; [Testing](#testing) lists the timed run.
2. **Strides in offsets.** No conversion. But a JavaScript string and UTF-8 bytes put the multiples of
   `S` at different characters of the same input, so the two backends would take records at different
   characters and count different units. That breaks identical units.

The record takes the first. The **crossings** of a walk are the position it has reached when it has
matched `T` characters, its **first crossing**, and every character boundary `c` that it reaches after
that with `prev < m·S ≤ c` for some integer `m`, where `prev` is the boundary before `c` in the walk.
(Amended 2026-12-22: the accepted text had no crossing at the `T`-th character, so that a walk again
from one start tested up to `S` units past its `T` characters before it met a record, where a start
record answered at `T`; see [Decisions](#decisions).)

**Premise: starts are character boundaries.** Every position where a walk of a scan site starts is
one where the parser reads a character. Decoding is a function of the input from a boundary on, so
decoding from a start and decoding from an earlier boundary that passes through it find the same
boundaries after it. That includes invalid UTF-8. Each invalid byte is one character of one unit
([Input and Positions](../../../spec/runtime/parsing.md#input-and-positions)), and decoding resumes
at the next byte. So two walks inside one run cross the same stride positions after the first crossing of the later
one, and two walks from one start have the same first crossing.
A position inside a multi-byte character is never a start: the parser moves only to boundaries, to
the end of a terminal, or back to a mark taken at a boundary.

### Records

A site keeps a table of **stride records**, one table for walks that build a value and one for walks
that do not. Each table is shared by walks inside and outside lookaheads, as today. Start records go.
A walk again from one start takes the record of its first crossing, at its `T`-th character, as it
took the start record (Lemma 6 in [Proofs](#proofs)). A stride record at `c` holds:

- the **run**, an object that every record made by walks of one run of the class shares. It holds
  `end(c)`, which is the same for every position of the run, and, for walks with values, the run's
  elements ([Elements](#elements));
- the number of characters from `c` to the end;
- the end of the input that the rest of a walk from `c` examines.

A run object costs a constant per run, and a record a pointer and two integers.

The examined end belongs to the record and not to the run (an amendment of the accepted text, which
kept one examined end for the run). The test of a character can examine input past the end of the
run: the bytes of an invalid UTF-8 sequence inside the run can reach further than the test that ends
the run. A walk that takes the record of a crossing after that character never made its test, so it
must not examine what that test examined, or Documents and reader parses would see an examined range
that the parse without records does not have. Each record therefore holds the furthest end that the
tests from its own crossing on examined. A record holds no number of units either: no backend
converts the count of a walk to units, and the end of the run is an offset.

### Walks

A walk of a scan site from `r` runs as today for its first `T` characters. If the site is hot when it
reaches `T`, the walk converts its offset to a position, which is its first crossing, computes its
next one, and goes on:

1. At each crossing `c` it reaches, it looks up the record of `c`. If there is one, it moves to the
   recorded end, adds the recorded characters to its own, examines the recorded range, and
   ends with the test that fails there, which makes the expectation, as with today's records.
2. It pushes the offset and the character count of each crossing it passes without a
   record onto a stack, with the end of the input it examined since the crossing before. There is one stack per parser, because a scan site has one walk in progress
   at a time.
3. When it ends, with or without a record, it stores a record for each crossing on its stack that
   lies at or above the parse's base ([Streams and Readers](#streams-and-readers)). A walk that took
   the record of `c` stores the others with the run of `c`, each with its own count to `c` plus the
   record's count. A walk that took none makes a new run.

So every crossing that a walk passes, from its first at `T` characters on, is recorded when the walk
ends.

Looking up, storing, the run objects and the characters a record skips count no compute units, as
looking up and storing count none today. A walk counts the characters it tests, as today. What
changes is where it stops testing: at its first crossing with a record, rather than at the end of the
run.

### Exactness

For a crossing `c`, `Rest(c)` is a function of `c` and the input alone
([Scan Sites](../../../spec/proofs/run-sites.md#scan-sites) of the Run Sites proof). A record holds
`Rest(c)` without the failure, whichever walk made it. A walk from `r` that reaches `c` would go on to
`end(c)` and match `Rest(c)`'s characters, so taking the record leaves what that walk leaves. The
count is the walk's own count to `c` plus the recorded count, never a difference of positions. So it
is exact for characters of any width, and so is the check of the minimum. The start of the walk plays
no part, so a hit from a start other than the recording walk's is exact too.
[Lemma 4](../../../spec/proofs/run-sites.md#lemma-4-exactness-of-scan-records) is restated with this
argument.

### Cost

**Claim.** In one table of a site, a walk that reaches `T` characters at a hot site tests at most `T`
characters plus `S` units for each record it stores. So `W` such walks over an input
of `n` units test at most `(T + S)·W + n` characters, besides the test that ends each of them, in every order of their starts. Add a cold term
of at most `2n` characters, and fewer than `T` for each walk, for each lookahead state: the walks of
`T` characters or more that a site makes while it is cold.

*Sketch.* A walk is at its first crossing when it has matched `T` characters, it reaches the next
within `S` units, and consecutive crossings are at most `S` units apart: a character is at least one unit, and the first
boundary at or after `m·S` is the one that crosses it. The walk stops at the first crossing with a
record. Every crossing before that one had none, and the walk records it when it ends. A crossing is
recorded at most once per table. So a walk tests `T` characters and, after each crossing it records, at
most `S` more, to the next crossing or to its end. The records of a table
at stride positions number at most `n / S`, and those at first crossings at most `W`, which gives the
total. A walk from a start that an earlier hot walk left takes the record of its first crossing and
tests `T` characters.

In E-desc, the walk from `i` passes at most one crossing that the walk from `i + 1` did not pass: the
one in `(i + T, i + 1 + T]`, if there is one, besides its first crossing at `i + T`. It records those
and takes the next record.

**Cold phase.** While a site is cold in a lookahead state, a walk of at least `T` characters that
walks `T` positions below the furthest end of the earlier such walks turns the site hot (the rule of
today, unchanged). That walk is itself cold, since a walk decides once, at its `T`-th character: it
costs at most `n`, once per lookahead state. Every other cold walk of at least `T` characters walks
fewer than `T` positions below that furthest end, and the rest of it is input that none of the earlier
ones covered, so these walks cost at most `n` together and fewer than `T` characters more for each.
Walks shorter than `T` characters cost fewer than `T` each in every phase and do not move the furthest
end.

The full proof replaces the disclaimer after Lemma 5 and Lemma 5's per-walk bound
([Proofs](#proofs)).

### Elements

A walk with values that takes the record of `c` needs its own elements from `r` to `c`, followed by
the elements of `Rest(c)`. An element depends on its character and its position alone, so every walk
of a run builds equal elements for a position. A run keeps one **sequence** of elements for the
positions `[lo, end)` that its walks covered, aligned to the end of the run. The element of a crossing
`c` is at index `len − k(c)`, where `k(c)` is the recorded count of characters from `c`.

- If `lo ≤ r`, the walk's list is the sequence from index `len − k(c) − k_own`, where `k_own` is the
  walk's own count to `c`. The list shares the sequence without a copy, and the walk drops the
  elements it gathered.
- If `r < lo`, the walk puts its gathered elements for `[r, lo)` in front of the sequence and sets `lo`
  to `r`. The sequence keeps room before its first element and grows backwards geometrically.
  Putting elements in front copies none while there is room. When the room runs out, the sequence
  moves once into a buffer twice as long. Lists made before keep the old buffer, whose elements are
  final and equal.

A walk that falls short of the minimum of its repetition makes no list, but its records keep the
elements it gathered, in the sequence of the run, as those of any other walk do. A walk that starts
earlier in the run can take one of these records and reach the minimum with the characters of both.

So no list copies a recorded suffix element by element. The only copies are the geometric growths of
one sequence per run, at most twice its final length in total. Whether those moves count compute
units, as the suffix copies of run sites do (one per copied element), or none, as a capacity growth
does, is Decision 4. Either way the Run Sites proof needs an explicit lemma, bounding the moves, and
also the units if they count.

Generated TypeScript shares the sequence in the same way. A list of a walk that took a record is a
view of the run's array from an index, and the array of its own that a list value owns is made on
the first read of its children, once for each published value and never for a walk that fails or
restarts. So time and memory stay linear there too.

### Hot State and Lookahead

The rule that turns a site hot is unchanged: walks of `T` characters that overlap, tracked apart
inside and outside lookaheads, and nowhere else. The walks that build a value and those that do not
share the state, as those of a run site do. They keep separate tables, since only one kind has
elements, but both test the same characters from the same starts, so an overlap of either kind shows
the same repeated work. A state for each kind would keep a site cold for one more long walk of the
second kind, and would add a rule to the units that a grammar's author sees for no gain.

### Streams and Readers

Under [record 088](088-utf8-input-in-place.md), a stream or a reader parse drops input below its
**base**. A scan site's walk commits at the ends of its chunks once it has reached its minimum and `T`
characters, so its own start can fall below the base during the walk. Stride records do not need the
start:

- A lookup is at the walk's current position, which is never below the base.
- When the base rises, the walk drops the crossings below it from its stack, at the next crossing that it
  notes. So a walk that commits at the ends of its chunks holds the crossings of one chunk, and the
  memory of a reader parse does not grow with a run. The walk keeps the end of the input that it
  examined before the dropped crossings, which its caller has examined too. At its end it stores only
  crossings at or above the base. Each entry carries its own counts, so none needs the start.
- **Exactness.** At store time `base ≤ c`, and the record holds `Rest(c)`, which depends on `c` and
  the input from `c` on. The walk that stores it read all of that input.
- **A hit adds nothing to the window.** The walk that takes the record of `c` is at `c ≥ base`, and
  the input from `c` to the recorded examined end was read by the walk that stored the record. No
  commit drops input above the current base, so it is still in the window. Record 088 argues that
  "since that walk began at the same start no commit point has dropped it". That becomes "since `c`
  is at or above the base, no commit point has dropped it". The
  [reader-input proof](../../../spec/proofs/reader-input.md) restates this for a hit from any start,
  and restates its Lemma 4 for scans.

A stream drops the records below the input it commits, as today.

### Guards Through Trivia

A guard through trivia reads the run of a scan site to find the character after it, and the walk of the
run follows, in the skip or in the evaluation of the alternative. The reading counts no units, so its cost
must stay within a constant of the walk's. With stride records the walk stops at its first recorded
crossing, and a guard that read on to the end of the run would do work linear in the run where the units
grow by a constant. So the guard looks up the records where the walk does (`flow.scanAhead`) and goes on
from the recorded end. It is no walk: it stores nothing and leaves the state of the site, since the
walk after it does both, from the same start. Its lookups find what that walk finds, so the two test
the same number of characters.

Two alternatives were rejected. Counting the characters that the guard reads would make the units depend on whether
a parser has the guard. A walk that hands its result to the guard would have to run before the guard knows
whether it skips, and its units and expectations would then have to be taken back.

### Statistics and Mutants

`ScanHits` counts hits of stride records. The record mutants (`SkipMut`: never record, corrupt a
record) apply to stride records. New mutants cover the crossing computation, the count addition, the
crossing stack, the drop below the base and the element index.

### The Control

Stride records have no control. Under [record 080](080-optimization-management.md), a mechanism is an
implementation design (criterion 2), not an optimization, when the specification defines what a parser
without it would count: the specification defines the scan sites, their stride records and where a
walk stops testing, so a build that kept start records would count other compute units than the
specification states, and the comparison of a reference build with the default build requires equal
units. Stride records are part of skip-run records (R180), which are classified so for the same
reason (Decision 5).

The start-record form remains as a test mutant of the engine (`ScanStartRecords`, with the other
record mutants), which keeps one record for a walk, at its start. It is the negative control of the
complexity tests: with it, E1, E9 and E-desc are quadratic.

### Where It Lives

- **Flow lowering** (the Flow lowering package): after `T` characters, the per-iteration test of a scan site's loop
  compares the position against the next due, an offset no later than the next crossing. `flow.scanFirst` gives the
  first due, the earliest offset at which the walk can have matched `T` characters, and `flow.scanReach` returns the count and the
  next due; both change the contract in the Flow IR specification.
- **Engine** (the parser state package, shared by the closure and both bytecode machines): run objects, the crossing
  stack, stride lookups and stores. The bytecode machine, its lowering and the bytecode format gain the changed or new
  operation, which needs an ISA version.
- **Generated Go**: the Go runtime library, its embedded copy, and the Go printer's primitives. The library call
  changes, which needs a protocol version.
- **Generated TypeScript**: the scan-site functions of the TypeScript library and the TypeScript printer's
  primitives.
- **088 index**: every parse, recognitions included, converts the walk's offset at `T` characters.

### Specification Changes

- [Scan Sites](../../../spec/runtime/parsing.md#scan-sites):
  - The paragraph "A walk of a scan site charges and examines as an ordinary repetition for its first
    16 characters ... looks for the record of its start. A scan site keeps at most one record for a
    walk, at the start of the walk, and none for the positions inside it." becomes crossings, lookups
    at crossings, and records of crossings.
  - The list of what a record holds gains the run and the counts from the crossing.
  - The stream sentence gains the drop below the base.
  - "The lookup, the record that it finds and the record that a walk makes count no compute units,
    nor do the characters that a walk skips by taking a record" stays, and covers stride records.
- Compute Units table and Cost list: if Decision 4 charges the sequence moves, the suffix-copy items of
  run sites extend to them. Otherwise the Cost list states that they count nothing.
- [Skip Runs](../../../spec/runtime/parsing.md#skip-runs): the sentence on "a walk of a hot scan site
  ... the record of its start once it has matched `T` characters; a parse from a reader keeps that
  start until then" becomes the lookup at crossings at or above the base.
- `spec/flow-ir/operations.md` and `lowering.md`: `flow.scanFirst`, `flow.scanReach`, `flow.scanAhead`, `flow.scanEnd` and
  `flow.scanKids`.
- `spec/bytecode/README.md`: the instruction and the ISA version.

### Proofs

- [Run Sites proof](../../../spec/proofs/run-sites.md):
  - **Scan Sites** (setting): crossings and the boundary premise.
  - **Lemma 4** (exactness): stride records, and hits from any start.
  - **Lemma 5** (cost): today, at most two steps more per walk (a lookup and a store). A walk now looks
    up once per crossing it passes and stores once per new crossing, so the bound becomes the
    amortized one of [Cost](#cost): `T` characters per walk, plus the cold term, plus `S` units and a
    constant number of steps per stored record.
  - **Lemma 6** (walks again from one start): at most `T + 1` tests and one lookup per walk again, since
    each walk looks up its first crossing, but for at most three walks in each mode: two that find the
    site cold and one that makes the records or moves the elements.
  - **Lemma 8** (scan-only rules): rederived with the new per-walk bound.
  - A new lemma for the moves of the element sequence.
- [Linear-cost proof](../../../spec/proofs/linear-cost.md): the step for calls of scan-only rules
  allows "at most `T + 3` steps for each walk of a scan site that takes a record" and `12w` walks that
  take none, from Lemma 6. The first becomes `T + 1` tests, one lookup and
  a constant number of other steps for each such walk; the `12w`, three walks in each of four modes, stay.
- [Reader-input proof](../../../spec/proofs/reader-input.md): commit points of scans with stride
  lookups, the drop of crossings below the base, and "a hit adds nothing to the window" for hits from
  any start.

### Version Bumps

- ISA: one, from the next free number when the implementation starts.
- Protocol: one, likewise.
- No change to the language or the public API. Compute units change, identically on every backend, for
  walks of scan sites that start inside a recorded run or start again from one start.

### Relation to Other Records

- [Record 088](088-utf8-input-in-place.md): positions and offsets, the index, the reader base, and the
  commit points of scans, as above.
- [Record 097](097-threshold-entries-for-leaf-rules.md): `T` stays 16 characters for the cold phase.
  `S` is in position units, as 097's threshold is, and for the same reason: it is compared with
  positions. 097 notes that counting characters between two positions of a byte-unit parse would need
  a pass over the input. Stride records avoid that pass: the walk counts characters as it matches them,
  and converts one offset per walk. The scan sites inside a threshold rule still count their walks by
  their own state, as 097 states.
- Record 099 (block units, on its branch): a walk that takes a record is a fold. The characters that a
  walk tests before its hit are input it advances over, and count as such. Because they differ from
  today's, crossings are defined in positions.

## Alternatives Considered

### Run Sites for Single Characters

Lift the exclusion "it does not repeat a single character" from run sites wherever the repetition is
restartable, and keep scan sites only for repetitions that are not. Both forms then use the same
records, and no mechanism is added.

- **Share of sites.** Over the ten grammars of `testdata/grammars`, which are byte-identical to those
  of the alpha-parsers repository, 55 of the 58 scan sites, counted per rule and flag, are
  restartable:

  | Grammar | cel | csv | cue | duckdb | golang | json | python | typescript | xml | yaml |
  |:--|--:|--:|--:|--:|--:|--:|--:|--:|--:|--:|
  | Sites (per rule and flag) | 7 | 1 | 3 | 4 | 9 | 4 | 4 | 6 | 14 | 6 |
  | Restartable (per rule and flag) | 7 | 1 | 3 | 4 | 9 | 4 | 4 | 5 | 12 | 6 |

  The counts come from the compiler's own site selection on main, with one line per pair of rule and
  restartability, so two sites of one rule with the same flag count once.

  Mechanism M040 is adopted in every profile for its speed. This alternative would lose it at nearly
  every site it exists for.
- **Cost per character.** Unmeasured, estimated from the code of the Go library. A scan-loop iteration
  is a byte load, a class test and an increment: a handful of instructions. An iteration of a hot run
  site's recording walk calls `SkipHit` and `SkipVisit`. Together they read the walk state, close the
  previous visit, compute the walk key, check the record floor, look up the slot (a bitset test, then
  a map lookup for a marked slot), and append a visit with its key, element index, examined range and
  isolation mark. The walk ends with a map insert for each visited position. That is an order of
  magnitude or more per character. Iterations of a cold or plain run-site walk cost about what a plain
  repetition costs, which still has no fused scan. Timing belongs to a window.
- **Memory.** A record for each visited position, against one for each `S` units.
- **Precision.** No narrower static condition separates "walked again from inside a run" from
  "restartable".

This alternative is correct, and cheaper to build, but it is not the better design. It trades the
quadratic gap for a constant-factor regression in the common case, and gives up a mechanism rather
than completing it.

### Covering Records by Arithmetic

Keep one record per run, and answer a walk from `r` inside `[s, end(s))` from it, deriving the count as
`(end − r) / w` when every character of the class has one width `w`. This needs no crossings, but it is
exact only for single-width classes and inputs, so mixed widths keep the gap. Finding the run that
covers `r` needs a predecessor search, which is not constant time.

### Records at Every Position

Record the rest of the walk at every position it passes, as run sites do. This is exact and finds a
record at once, but it keeps a record for each unit of every hot run. Stride records reach a linear
bound with `S` times fewer records, at the cost of at most `2S` more characters per walk.

### Strides in Offsets

Rejected because units would differ between JavaScript string input and UTF-8 input; see
[Positions, Offsets and Character Boundaries](#positions-offsets-and-character-boundaries).

## Testing

- **Complexity controls.** E1, E9 and E-desc (`r = "a" r "b" / w "c"`, `w = [a]*` on a^n, with
  descending starts), with `[a]*` and, once it is scanned as its class, `"a"*`. All are expected linear on every
  backend. E-desc also runs with walks that build a value, which exercises the backward growth.
  Fourteen existing negative controls of other families measured quadratic only through a scan of a class
  from many starts, which stride records make linear. They are there for the conditions of the classifier
  that refuse them, so their scanning rule now calls an empty rule, which makes it no scan site and keeps
  the growth. The linear controls whose walks start again at one position keep their sizes: such a walk
  takes the record of its first crossing after `T` characters, wherever its start lies between two stride
  positions.
- **Equal units** across all backends on the corpus. Cases: walks that start inside recorded runs;
  runs of multi-byte characters on code-point and byte inputs; invalid UTF-8 inside a run; string and
  byte inputs in TypeScript; walks inside and outside lookaheads; streams, and reader parses whose base
  rises during a walk.
- **Exactness.** Differential tests with records off, and the mutants listed above.
- **Timed run**, in a window, of the scan-heavy rows of the board (trivia-dense inputs), to measure the
  per-character comparison, and the index on recognitions.

## Decisions

The owner decided the questions of the proposal on 2026-12-20, each as recommended.

1. **Design.** Stride records. Rejected: run sites for single characters, which give up the scan loop at nearly every
   trivia site and keep a record for each position.
2. **Stride.** `S = 16` position units, the number of `T`.
3. **Crossings.** In positions, with one index conversion for each hot walk. Rejected: offsets, which put crossings at
   different characters for a JavaScript string and UTF-8 input and so give unequal units.
4. **Moves of the element sequence.** They count no compute units: no list copies elements, and the moves are at most
   twice the elements that the walks counted.
5. **Control.** None (amended 2026-12-22; the accepted text had a reference control that keeps start records).
   Compute units are defined by the specification, which states the stride records, so a build with start records
   counts other units than the specification and cannot pass the comparison of a reference build, which requires
   equal units. Under [record 080](080-optimization-management.md) this is criterion 2, an implementation design
   like the skip-run records (R180). The start-record form stays as a test mutant, the negative control that shows
   E1, E9 and E-desc quadratic.

6. **First crossing** (amended 2026-12-22). The position of a walk at its `T`-th character is a crossing too: one
   lookup and one store there, at no units like the other crossings. Without it a walk again from one start, the
   common case of trivia that alternatives retry, tested between `T + 1` and `T + S` characters according to where
   its start lay between two stride positions, where the start record answered at `T`; measured on the controls
   that scan at the end of a nest, 23 to 32 units for each restart in place of 16, varying with the size of the
   input. The crossing costs one record for each start of a walk at a hot site, which the start records held before.

The specification and the proofs change with the implementation ([Specification Changes](#specification-changes),
[Proofs](#proofs)).

## Limitations

- A walk tests up to `T` characters plus `S` units for each crossing it is the first to record before it
  takes a record: linear, with a larger constant than
  run sites have.
- The cold phase is unchanged. Until a site is hot, its walks are ordinary repetitions.
- A recognition whose scan site turns hot builds the 088 index, which it would not need otherwise.
