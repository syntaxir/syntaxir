# 088. UTF-8 Input in Place, Reader Input and Push Streams

- **Status**: Accepted
- **Author**: @ornew
- **Date**: 2026-12-01

## Summary

A parse in code points decodes its whole input before it starts. Generated Go and the engines count the code points,
decode them into a buffer of 4 bytes per character and, for token text, build a table of 4 bytes per character that
maps each code point to its byte offset. The parse then reads the buffer. The whole input must be in memory as a
string, the buffer and the table add up to eight times an ASCII input, and inputs that arrive over time can be parsed
only by a `#stream` repetition, whose parse reads from an `io.Reader` on a blocked goroutine.

This record proposes one input layer for every parse, in three parts:

1. **UTF-8 in place.** The parser reads the input where it is, in its encoding: bytes of UTF-8 in Go and in a
   `Uint8Array`, UTF-16 code units in a JavaScript string. Positions inside the parser are offsets in that encoding.
   A position is converted to the position unit of the parse only where it is reported: node ranges, `.Start` and
   `.End` in actions, errors and traces. Each read of a character still counts one compute unit per character in code
   points, so outcomes, values, positions, errors and units are those of today. The decoding pass, the buffer and the
   offset table go, and the up-front count of code points goes except where a limit needs it.
2. **Reader input for ordinary parses.** A batch parse may read its input from a reader in chunks. With limits that
   do not depend on the input's length, it returns what a parse of the whole input as a string returns; the default
   limits of a reader whose length is unknown follow the rule of streams (Decision 1). It drops the input and the memo
   entries that no evaluation can read again: those below the end of an iteration of a repetition that the compiler
   proves committed, the **commit sites**. A grammar without commit sites keeps its whole input, as a parse of a
   string does.
3. **Push streams.** A stream can be fed chunks by the caller (`Feed`), which returns once the parse needs more input
   or ends, without a goroutine waiting in between. A stream delivers the elements of a `#stream` repetition, as it
   does today, or a sequence of **messages**: successive parses of a rule on one connection, each with its own
   positions, units and limits. `ParseStream` and `Iterate` become drivers of the same core that read from an
   `io.Reader`.

The three parts share the input layer: a window of the input in its encoding, a base below which it was dropped, a
running line and column for the dropped part, and an index that converts offsets to positions. Part 1 is gated by a
timing measurement; parts 2 and 3 are requirements of their own and proceed on the window whatever that measurement
shows (Measurement Plan).

## Motivation

### What the Parsers Do Today

- **Generated Go.** The Go runtime library counts the code points of the input (`utf8.RuneCountInString`),
  decodes them into a buffer of runes, and builds a table of 32-bit byte offsets, one per code point, unless the parse
  is a recognition, whose first text builds it (lazy offsets, R080). A source longer than 2^31−1 bytes gets a table of
  wider offsets. Before that, the library counts the code points of every input over 1,024 bytes a second time, for
  the default compute budget. The printed reads index the rune buffer; the `Bytes` unit reads the string in place,
  but through a library call that tests for a stream and for the unit first.
- **Engines.** The engines' input holds a rune buffer for code points and a byte buffer for bytes, with the same
  preparation (G110, G115). A stream in code points reads its reader one rune at a time into the rune buffer.
- **TypeScript.** The parser decodes a string into an `Int32Array` of code points, with an offset table where the
  string has surrogate pairs, and a `Uint8Array` likewise. The `Bytes` unit encodes a string into UTF-8 first. Its
  stream is already a push stream (`feed`): the parse runs inside the feed in resumable bodies (generators) and
  suspends when a read needs input that has not arrived.
- **Go streams.** `ParseStream` reads from an `io.Reader` inside the parse and blocks there. `Iterate` runs the same
  parse in a pull coroutine (`iter.Pull`), which stays parked between calls of `Next`.
- **Positional tables.** The memo of generated Go keeps one slot of 8 bytes (a pointer) for each position up to the
  furthest one it stores at, and the bit set of first evaluations a few bits per position. The engines' memo index and
  the TypeScript memo slots are indexed by position too.

### What This Costs

- **Time.** In a CPU profile of the generated Go recognizer on the JSON workload, the decoding loop held about 7% of
  the samples and the count about 5% (optimization log 167). The second count for the budget comes on top in a
  `Parse`. A widening fast path for all-ASCII inputs (G115) removes part of the decoding only when the input has as
  many code points as bytes. Of the benchmark inputs, only the arithmetic one does: JSON has 262,220 bytes and 255,295
  code points, CSV 211,425 and 194,097, XML 262,163 and 255,426, Minilang 88,888 and 88,565, and Outline 83,368 and
  77,845.
- **Memory.** The buffer takes 4 bytes per character and the table 4 more, against 1 byte per character of an ASCII
  input in place. On the generated DuckDB and Python parsers a single parse in code points in a fresh process
  allocated 0.95–2.1 MB more than in bytes, and its peak resident set size was higher on every ASCII input ([Position
  Unit Measurement](../../performance.md#position-unit-measurement)). Warm parses reuse the buffers, so the
  allocations of a benchmark loop do not show this.
- **Reach.** The whole input must be a string in memory. A large file read from disk or a network must be read into
  memory first, although most grammars never read most of it again. Network protocols need a push form without a
  goroutine per connection, which only TypeScript has.

Reading in place is not free either. The same measurement found the generated parsers 3–8% *slower* in the `Bytes`
unit than in code points, because the printed fast paths read the rune buffer and the byte path goes through a
library call. The engine's CSV parse and stream were 4% and 15% faster in bytes. So the gain in time depends on making
the in-place read the fast path of the printed code, and it must be measured as such (Measurement Plan).

## Goals

- Every observable result of a parse in code points stays as it is: outcome, values, node ranges, `.Start`, `.End`
  and `len` in actions, `text`, syntax errors with their lines and columns, expectations, compute units, the limit
  decisions and `LimitError` fields, traces and profiles. The same holds in bytes. The one exception is an input
  whose encoding is longer than 2^31−1 units, which Decision 2 settles.
- No pass over the whole input before the parse and no copy of the input in another encoding, in either position
  unit, for a batch parse, a recognition and a typed parse. Tables indexed by offset take no more memory per
  character than today's tables indexed by position, except where Positional Tables states it.
- One input layer for strings, readers, streams and Documents, on every backend.
- A batch parse from a reader that returns what the parse of its whole input returns, within the limits of
  Decision 1, and keeps only the input that can still be read.
- A push stream in Go and TypeScript with the same contract: chunks in, elements or messages out, need-more distinct
  from the end of the input, no goroutine held while it waits, limits and contexts as in every parse.
- Compute units stay the exact grammar-level cost on every backend and setting. Preparing the input, converting
  positions and moving the window count no units.

## Non-Goals

- A new position unit. UTF-16 positions in TypeScript would become one more conversion of the same index, and are
  not proposed here.
- Encodings other than UTF-8 (and UTF-16 for JavaScript strings, which is the host's own).
- Lifting the limit of 2^31−1 units of input per parse (Decision 3).
- Resynchronization after a syntax error in a message stream: an error ends the stream.

## Design

### Offsets and Positions

Every backend separates two numbers that today coincide:

- An **offset** is a place in the input in its encoding: a byte offset of UTF-8 in Go, in the engines and for a
  `Uint8Array` in TypeScript, and a UTF-16 index for a JavaScript string. The parser's position (`Pos`), marks, memo
  keys and ends, expectations' farthest position, the examined ends of Documents, skip and scan-site records, and
  growths all hold offsets.
- A **position** is what the specification calls a position: a count of the position unit from the start of the
  input. Positions exist only where they are reported.

In the `Bytes` unit over UTF-8 the two are equal and conversion is the identity. In code points they differ by the
extra bytes of multi-byte characters. Each byte that is not part of a valid UTF-8 sequence stays one position and one
U+FFFD, as [Input and Positions](../../../spec/runtime/parsing.md#input-and-positions) states; it is one byte, so it
adds nothing to the difference. In TypeScript over a string, a surrogate pair is one code point at two offsets, and a
lone surrogate one U+FFFD at one offset, as today. In the `Bytes` unit over a string, the position is the offset in
the UTF-8 encoding of the string: a unit below U+0080 counts 1, below U+0800 2, any other unit outside a pair 3 (a
lone surrogate is the three bytes of U+FFFD), and a surrogate pair 4. The index below counts in that unit for such a
parse.

### Reading in Place

A read at an offset loads one unit of the encoding. If it is ASCII (below 0x80, or below 0x80 as a UTF-16 unit) the
character is that unit and has width 1. Otherwise the reader decodes the sequence there as `utf8.DecodeRune` does
(in Go, and as its port does in TypeScript), or the surrogate pair, and the character advances the offset by its
length in the encoding. The parse advances its position by that length, and the **units** by the width of the
character in the position unit: 1 in code points, its UTF-8 length in bytes.

Per backend:

- **Generated Go.** The rune buffer, the offset tables and the decoded copy of an invalid input go. The printed fast
  path reads a byte of the input string and tests it for ASCII, with the multi-byte path in a library call. The ASCII
  path is the same in both units: it advances one offset and counts one unit, so the printed code has no test of the
  unit there; only the multi-byte path chooses the width. Literal tests compare the UTF-8 bytes of the literal with
  the input. A case-sensitive literal without U+FFFD has a fixed length in bytes and in code points, both known when
  the parser is generated. A literal with U+FFFD, which matches one invalid byte or the three bytes of U+FFFD, and an
  `#ignorecase` literal, whose folded characters can differ in length, match through the decoding path. Class tests
  read the byte, as they do in the `Bytes` unit today. The two input fields of the parser become one.
- **Flow IR and bytecode.** The Flow operation that advances after a literal or a fused scan carries the offset
  length and the unit length separately, where today it carries one count; both are equal in bytes. The bytecode
  format carries both immediates (Bytecode below).
- **Engines (closure and VMs).** The engines' input keeps one byte window for both units and decodes in place in
  both. A stream fills the window from its reader in blocks, in both units, instead of a rune at a time; an
  incomplete UTF-8 sequence at the end of the window waits for its bytes or for the end, as the byte path does today.
- **TypeScript.** A string input is read in place with `charCodeAt`; a `Uint8Array` input is read in place as UTF-8.
  The code-point array, its offset table and the UTF-8 encoding of a string for the `Bytes` unit go. The parser keeps
  one reader per input kind, chosen when the parse starts, so the printed bodies call one read function whose
  implementation is monomorphic in each parse.

### Units

The units of [Compute Units](../../../spec/runtime/parsing.md#compute-units) do not change: the input that a
terminal advances over costs 1 per position unit. What changes is how a parser counts it where it counts in bulk:

- A read of one character counts its width (1 in code points).
- A literal of fixed length counts its length in the unit, a constant.
- A fused scan, a skip through trivia and the walk of a run or scan site count the characters they advance over. A
  class that matches only ASCII characters advances one offset per character, so the offset difference is the count,
  as today. A class that can match a multi-byte character counts in its loop, which decodes each character anyway.
- A record of a skip run or a scan site stores the units of its run beside its offset length, so that the answer
  from a record counts what the walk counted.

Each of these is a place where the offset difference and the unit count could be confused. The exact unit metrics
(`units <workload> <route>`) on inputs with multi-byte characters, on every route, and mutants that count the offset
difference instead of the characters, check them (Testing).

### Converting Offsets to Positions

In the `Bytes` unit over UTF-8 nothing is converted. Otherwise a parse converts an offset with an **index**: for each
block of 64 offsets of the input, the count of the position unit before the block (4 bytes), and a bit that says
whether the block is all ASCII and one whether it holds invalid UTF-8 (or, in a string, a lone surrogate). The
position of offset `o` is the count of its block plus:

- `o` minus the block's start, in an ASCII block;
- in code points over UTF-8, the number of bytes in `[start, o)` that are not continuation bytes (0x80–0xBF), in a
  block of valid UTF-8, counted a word at a time; a character whose lead byte lies in the previous block counts there;
- in code points over a string, the number of units in `[start, o)` that are not the low half of a pair;
- in bytes over a string, the sum of the UTF-8 lengths of the units in `[start, o)`, as Offsets and Positions gives
  them;
- in a block with invalid input, the positions that decoding finds from the block's first character boundary, which
  the index records for such a block, to `o`; decoding counts each invalid byte or lone surrogate as one character.

The index is built on demand, up to the highest offset converted so far, by one scan that classifies eight bytes (or
four units) at a time. A recognition that reports no error converts nothing and builds nothing. A parse that builds
a tree builds the index once, interleaved with the parse. It takes about 1/16 of a byte per byte of input, against
4–8 bytes per character today.

The **inverse** lookup, from a position to an offset, finds the block by a binary search of the block counts, which
are sorted, and the offset in the block by the same count. The trace source's text and line and column take
positions, and Document edits take positions; both convert through it.

Where conversions happen:

- **Nodes.** A node's `Start` and `End` are converted when the node is built and stored in the position unit, so a
  node needs no reference to the input, and the node representation does not change. A node's end is
  usually the current offset, and its start lies in a block that the index already holds.
- **Actions.** `.Start`, `.End` and position arithmetic convert when an action reads them.
- **Errors and traces.** A syntax error converts its position when it is made, and its line and column, which the
  caller's first read resolves, count code points from the line's start as today. Trace and observation events
  convert when they are emitted, in an observed parse only.
- **Prefix parses.** `Consumed` is a conversion; `ConsumedBytes` is the offset.

### Text

A string node's text in code points is the input slice of its range when the range holds valid UTF-8, which the
index tells per block. Where it holds an invalid byte, the text is decoded with U+FFFD substituted, as a parse in code
points does today for an invalid input as a whole. A batch parse therefore no longer decodes a whole invalid input on
its first text: only the texts that contain invalid bytes are decoded.

### Positional Tables

Keyed by offset, a table with one slot per position would get one per byte: about 24 bytes per character of
three-byte text for the memo slots of generated Go, more than the buffer and table that go. The memo slots of every
backend (generated Go, the engines' memo index and TypeScript) therefore become a **paged table**: a directory with
one entry per 256 offsets, and a page of 256 slots allocated when the first entry in its range is stored. A slot holds
a 32-bit index into the parse's arena of memo entries instead of a pointer. The bit sets of first evaluations follow
the same pages.

For a grammar that memoizes, per character, against today's 8 bytes of slots plus 4 of buffer plus, with text, 4
of offsets (the bit sets add a few bits per offset to either):

| Text | Today, recognition | Today, with text | Paged, either |
|:--|--:|--:|--:|
| ASCII | 12 B | 16 B | 4 B |
| 2.5 bytes per character (`JSON_CJK`) | 12 B | 16 B | 10 B |
| 3 bytes per character | 12 B | 16 B | 12 B |
| 4 bytes per character | 12 B | 16 B | 16 B |

A recognition of text made only of four-byte characters takes 4 bytes per character more than today; every other
row takes the same or less. Pages that no entry reaches are never allocated, which keeps a memo used only at the
start of statements small, and a reader parse frees the pages below its watermark, which a dense array cannot do.

### Limits

- **Input.** In the `Bytes` unit the check stays O(1). In code points, an input of at most `Input` bytes has at
  most `Input` code points, so it passes without counting; a longer one is counted, as today. Offsets are `int32`
  like positions, so an input whose encoding is longer than 2^31−1 units cannot be held (Decision 2).
- **Default compute budget.** The default budget depends on the input's length `n` in its unit: today
  `max(2^20, 1024 n)`, and the derived budget of [design record 079](079-derived-compute-budget.md) if it becomes
  the default. A parser obtains `n` lazily for any default that does not decrease with `n`. An input of `L` offsets
  has at least `n₀` units: ⌈L/4⌉ in code points over UTF-8, ⌈L/2⌉ in code points over a string, and `L`
  in bytes over a string. The parse starts with the default of `n₀` as the threshold of its next check. When the
  units pass it, the parser counts `n` once, sets the exact budget and continues; a report of the resolved limit
  counts it too. The decision and `LimitError` are those of the exact budget. With today's default, a parse in code
  points over UTF-8 counts only once it has spent more than 256 units per byte of its input.
- **Memory.** The decoded input and its offset table are no longer counted; the index, the pages of the positional
  tables and, for a reader, the window and the text arena are. [Memory
  Limit](../../../spec/runtime/parsing.md#memory-limit) already lets counts depend on the backend, the unit and the
  artifact, so the limit's contract stays; its list of counted storage changes.

### Documents

A Document keeps its text as UTF-8 chunks (Go and the engines; TypeScript keeps chunks of its input kind) with an
index per chunk, instead of a code-point array beside string chunks (R060). In code points the chunks hold the text
normalized as [Documents](../../../spec/runtime/documents.md) requires today: each invalid byte of an edit is stored
as the encoding of U+FFFD when the edit is applied, so a replacement never joins with its neighbours into a new
character. In bytes the chunks hold the bytes as given. Edits take positions in the unit and convert them to offsets
through the chunk index. In Go a parse reads the text as given until the first edit, which copies it once into a buffer
that the Document keeps whole beside the chunks; each later edit changes the buffer in place, moving the bytes after
the edit. The parse converts the offsets it reports through the chunk index, and token text still comes from the
chunks, so no value aliases the buffer. No later edit, nor the parse after it, allocates, joins or indexes in
proportion to the text. Memo entries, examined ends and run records hold offsets, and the shift of an edit applies
to offsets: the normalized length of the replacement less the offset length of the removed range. The relative
positions of reused values (record 082) are positions in the unit and shift by the edit's difference in the unit,
which the edit knows from the removed range and the replacement. Reparse bounds, reuse and units do not change.

### Reader Input for Ordinary Parses

The reader forms of `Parse`, `Recognize` and `ParseValue` (names in Decision 8) parse the input that a reader yields
until its end. A reader error other than the end ends the parse with that error, as in a stream. The parse reads
chunks into a window as reads demand them, and never asks for input beyond what the decision needs, as a stream does.

**Equality.** Let `s` be the input that the reader yields. With an explicit `Compute` (or `Unlimited`) and an `Input`
that `s` does not exceed, a reader parse returns what the parse of `s` as a string returns: outcome, values, ranges,
texts, errors, units and limit decisions. The default `Compute` and the `Input` check depend on the length of `s`,
which a reader that only yields chunks does not know before its end. Decision 1 chooses how a reader parse resolves
them; where it differs from the string parse, the specification states the difference, and it concerns only which
limit decides, never a parse that both complete.

**Commit sites.** The parser may drop the input below an offset only if no evaluation can read it again. An
evaluation reads input again only after it resets to a mark: the next alternative of a choice, the end of a
repetition or an optional, the end of a lookahead, a recovery, a missing-token insertion, or the growth of left
recursion. It also reads input again when it takes the text of a range that it no longer holds. The compiler marks a
repetition `R` as a commit site, and the end of its `k`-th iteration as a commit point once `k` reaches its minimum,
when all of these hold:

1. **Committed frame.** `R` is in a committed frame: the start rule's top call, or a call made at a committed place
   of a committed frame while every repetition on the caller's path is in an iteration that condition 2 admits.
   The **committed path** of `R` is the path from the start rule's body through the call sites of the committed
   frames to `R`; conditions 2 and 3 apply to all of it, not only to the part in `R`'s frame.
2. **Committed place.** The path from the frame's body to `R` goes through sequence items, captures, groups, discards
   (`-`), `@error` and `@diagnostic` labels, optionals and repetitions only, and choices under condition 3. It is not
   inside a lookahead, `#atomic`, `#recover`, an Operators Rule or a rule on a left-recursion cycle, where the cycles
   are those of every mode of the parse, including the cycles that exist only when missing tokens are inserted. For each
   optional and each repetition `Q` on the committed path, other than `R`, the rest of `Q`'s body after the path cannot
   fail: each of its items is a repetition with minimum 0, an optional, or a capture or group of such items, with no
   predicate and no binding, and always succeeds by the rule (S) of [Termination](../../../spec/proofs/termination.md).
   The shape alone is not enough: in `(xs:item* (";" #cut item)*)? tail` on `ab;;`, the repetition after `xs:item*`
   fails once its iteration passes the cut. A failure there would reset to `Q`'s start and then continue after `Q`. The
   rest after the path includes the rest of each frame below `Q`: the body of a committed frame whose call site lies
   under an optional or a repetition, in its own frame or in any frame above, must have no such failing rest anywhere
   after the path, up to the end of the body. And each repetition on the committed path below such a `Q`, `R` included,
   has no cut that can commit it in its element: after a cut, a failed iteration fails the repetition instead of ending
   it, and the failure would reach `Q`. For each repetition `Q` on the path, other than `R`, the iteration that contains
   the path is at least the `min(Q)`-th: inside an earlier iteration the end of `R`'s iteration is not a commit point,
   because a later iteration of `Q` that fails would fail `Q` below its minimum and reset to its start. An optional has
   minimum 0. The test is trivially true for `*`, `?` and `+`, whose minimum is at most 1, so their loops need no count
   for it; only `#repeat(n, m)` with `n` of 2 or more needs one, and its loop counts its iterations already to enforce
   the minimum, so the test is a comparison of that count (Bytecode). This keeps every commit point inside `*`, `+`, `?`
   and `#repeat(n, m)` with `n` at most 1, and inside a larger minimum all but those of its first `n − 1` iterations;
   requiring every minimum on the path to be at most 1 instead would drop those later commit points too, which are most
   of the commit points of such a repetition.
3. **Choices.** A choice on the path whose taken alternative contains `R` has no later alternative, or every later
   alternative is **first-terminal**: each way from its start to a terminal goes through calls of rules that are on no
   left-recursion cycle and are not Operators Rules, captures, groups, discards, `@error` and `@diagnostic` labels,
   sequences (their first item) and choices only, with no repetition, trivia skip, predicate, action or binding, and
   ends at a terminal that consumes a character: a non-empty literal, a class or `.`. No node on such a way is nullable,
   so `_` and `""` are not first terminals, and the alternative is not nullable. None of its first terminals is a
   `#missing` terminal, which a parse with missing-token insertion would insert at `s` and continue after; the condition
   is the same in every mode of the parse, so the analysis is one. Let `F` be the union of the characters that the first
   terminals of the later alternatives match and `k` the longest of those terminals in offsets, counting each as at
   least the longest encoding of one character (4 bytes, or 2 UTF-16 units), since a guard that tests a terminal decodes
   the whole character at `s`: a class, `.`, and a literal shorter than that, such as `"a"` before a four-byte
   character. The **first characters** of the taken alternative are a set that contains at least every character it can
   consume at `s`; any such over-approximation will do. The analysis computes these sets: a literal has its first
   character (both cases when it ignores case) and the empty literal none; a class its characters and `.` every
   character; a sequence the union over its items up to the first that is not nullable, with a `#missing` terminal
   counted as nullable in every mode (an insertion consumes nothing); a choice the union over its alternatives; a
   repetition those of its body if its maximum is above 0, and none otherwise; an optional, capture, group, discard,
   label, `#atomic` and `#missing` terminal those of their bodies; a call of a rule on no left-recursion cycle that is
   not an Operators Rule the rule's, as a least fixpoint, and a trivia skip, which is such a call, its rule's; a
   lookahead, anchor, predicate, binding, cut, `_` and `_|_` none. The compiled forms keep these sets: a `#stream`
   repetition has its repetition's, a scan or class run its class, an inlined call its rule's, and a terminal region
   those of its parts. Every other node counts as any character: a `#recover`, a call of a rule on a left-recursion
   cycle or of an Operators Rule, and an Operators Rule's body. They are disjoint from `F`. If the taken alternative
   consumed nothing before the commit point, the commit point is `s` and nothing below `s` is dropped; otherwise it
   consumed the character at `s`, which therefore lies outside `F`. If the taken alternative fails after the commit,
   each later one is evaluated at `s` and fails at its first terminal, reading only `[s, s + k)`. The parser keeps those
   `k` offsets, and every memo entry, bit of first evaluation and record at offset `s`, as an anchor of the choice. The
   fact holds of the grammar, whatever the `guards` and `trivia-guards` settings choose, because the evaluation that a
   guard skips reads only what the anchor keeps.
4. **Reads.** No predicate or action that runs after the commit point, including the rule actions of the frames on
   the path, inline actions and the texts of lambda parameters, takes the text of a range that starts before the
   commit point unless the capture holds a string node, which the parser copied when it built it. This is the rule
   of [reads after the repetition](../../../spec/runtime/streaming.md#grammar) for streams, extended to the actions
   that an ordinary parse evaluates, and used here to decide where the parser may drop input instead of to reject the
   grammar. A repetition that breaks it is not a commit site, which is not an error.

A `#stream` repetition is a commit site only if it meets these conditions: the placement rules of streams leave the
start rule's action and the inline actions after the repetition unrestricted, because a stream does not evaluate
them, and an ordinary parse does. `rule main = xs:rec* #stream => text($xs)` has no commit site.

(Amended 2026-12-02: the first version applied conditions 2 and 3 within each frame only, which let a committed call
under an optional or a repetition fail after a commit point in its callee and reset below it, and let a cut in a
repetition under one do the same; it also left discards and labels off the committed path. Condition 2 now applies
across frames with the guarded rules above, and both lists include discards and labels. The rests after the path
must always succeed by (S), which rules out a cut that fails them; the guarded rules are a least fixpoint; a first
terminal consumes a character; the first characters contain at least what a node can consume, and the listed cases are
computed precisely; `k`
counts every first terminal as at least the longest encoding of a character; and the farthest failure is an
anchor. The analysis runs on the executed Core module instead of the grammar (Analysed module), and a scan can be a
commit site. The walks of run and scan sites drop their records below the base instead of storing them (Watermark),
so that run sites stay commit sites.)

**Analysed module.** The analysis runs on the program that the backends run: the Core IR module of the parse after the
Core passes, keyed by its nodes, with the value-free twins of rules, the inlined calls and the forms that the passes put
in place of expressions. The conditions name grammar expressions, and each Core form is one of them or is covered as the
proof's [Setting](../../../spec/proofs/reader-input.md#setting) states: a twin is a rule that declares its rule's type,
an inlined call ends the committed path, a guard of a later alternative reads only the character that the choice's
anchor keeps, a run of classes and a terminal region are sequences of their terminals, and a scan, the value-free
repetition of a class or `.` that the pass `scans` makes, is a commit site when the repetition it replaces is one. Its
commit points are the ends of the chunks of at most `B` units that it scans, once it has reached its minimum, so that a
long scan such as `rest = .*` keeps the window bounded. A walk of a hot scan site looks up the record of its start once
it has matched `T` characters ([Scan Sites](../../../spec/runtime/parsing.md#scan-sites)), whether the site is a scan
(`Scan.Site`) or stays a repetition (`Repeat.ScanSite`), as a scan site that builds a value does and as every scan site
does with the pass `scans` off. Such a walk makes no commit point before that lookup: the commit points of a scan are
the chunk ends after both its minimum and its first `T` characters, and those of a repetition that is a scan site the
iteration ends at which it has reached both its minimum and `T` iterations, so the lookup never falls below the base. A
walk of a site that is not hot looks up nothing, and its commit points are those after its minimum. Whether the site is
hot is fixed for the walk: its element is one character and calls nothing, so no other walk of the site ends during it,
and no lookahead, whose walks keep their own hotness, is open on a committed path. A scan that takes the record of its
start jumps to the record's end without scanning chunks and commits there; the input it jumps over was read by the walk
that stored the record, and since that walk began at the same start no commit point has dropped it, so the hit adds
nothing to the window, whose bound is that of the earlier walk. No Core pass makes inlined calls, runs of classes or
terminal regions today, since inlining and terminal regions belong to the Flow IR; their coverage is defensive, so that
a pass that adds them leaves the analysis sound. A form that the analysis does not know is no path node, has no first
terminal and counts as any character, so a later pass that adds a form cannot make the analysis accept a site; a test
checks that it refuses one. The verdicts on twins and inlined copies are those of their own frames, which a verdict on
the grammar expression could not give.

The analysis is a static fact of the program, which the linter reports (`sxir lint -commits`) for the program that
the default settings build, so a user sees whether a parse from a reader keeps its input bounded. A grammar
repetition is reported as a commit site when every Core node built from it is one, and otherwise with the reason of
the first that is not. Whether a frame's call site lies under an optional or a repetition depends
on its callers, and a rule can be called from several places; the analysis therefore treats a rule `X` as **guarded**
when some call site of `X` in a rule `Y` lies on a committed path of `Y`, and either lies under an optional or a
repetition of `Y` or `Y` is guarded. The guarded rules are the least set closed under this rule. They are computed over
the call sites that lie on committed paths when the rests of condition 2 and conditions 3 and 4 are ignored, so that the
set of call sites does not depend on the guarded rules and the operator is monotone; the least fixpoint then exists,
reaches through any depth of calls and through recursion, and over-approximates the rules whose committed calls lie
under an optional or a repetition, which can only leave out commit sites. The analysis analyses a guarded rule as if its
body were inside an optional. The commit sites of a guarded rule are a subset of those it would have otherwise, so one
analysis of each rule serves every call. Only the call sites at committed places can make a committed call; whether a
given call is committed is decided when it is made, from the caller's frame and, under a `#repeat` with a minimum of 2
or more, from the test of condition 2. Other call sites never commit and pay nothing.

**Why nothing below a commit point is read again.** At a commit point `c` of `R`, the evaluations open are the
committed frames and, in each, the expressions on the path to `R`:

- a sequence, capture, group, discard or label continues forward and, on failure, fails its enclosing expression;
  a label reads no input and resets nothing, and only changes the message of the error at the farthest position;
- an optional, or a repetition other than `R`, cannot fail in the rest of its body (condition 2), so the iteration
  that contains `R` succeeds; a repetition is in an iteration of at least its minimum, so a later iteration that
  fails ends it at the end of an iteration, at least `c`, and neither resets below `c`;
- below an optional or a repetition, nothing on the committed path fails after `c`, in any frame: the rests after
  the path always succeed by (S), a guarded frame's body has no failing rest up to its end, and no repetition below
  one has a cut that could turn the failure of a later iteration into its own failure;
- `R` itself has reached its minimum, so a failing next iteration ends `R` at `c`, unless a cut in its element
  committed it, which condition 2 allows only where no optional or repetition lies above `R`;
- a choice either has no later alternative, or evaluates its later alternatives at `s` reading only what its anchor
  keeps (condition 3), and fails;
- a committed call that fails returns to a committed place of its caller, which lies under no optional or
  repetition, since a call under one is guarded and its frame cannot fail after `c`; a failure of the start rule's
  top call ends the parse with the error at the farthest failure. That failure can lie below `c`, when no failure was
  recorded at or after `c`, as after a repetition that stops at its maximum and a predicate that fails; the parser
  therefore keeps the farthest failure as an anchor: its offset and its position in the position unit, with its
  line and column, and so the farthest failure that each open expectation record (such as a memoized call or a
  label) set aside when it began, which the record restores when it ends. A predicate that fails does not move the
  farthest position, in either recording mode
  ([Syntax Errors](../../../spec/runtime/parsing.md#syntax-errors)), so the error of
  `xs:(item #repeat(0, 2)) { false }` on `abc` is at 1:1, below the commit point at offset 2;
- no lookahead, atomic expression, recovery, Operators Rule or growth is open (condition 2);
- reported positions of the open expressions are the anchors' positions, and texts are those of string nodes, which
  are copied, or of ranges after `c` (condition 4);
- no evaluation starts below `c` except at an anchor, so no memo entry or bit below `c` is stored or looked up except
  at an anchor's offset, where the anchor keeps them, and no record below `c` is looked up; the walk of a run or scan
  site, which records the positions it visited when it ends, drops its slot marks and records below the base instead
  of storing them (Watermark).

Every read after `c` is therefore at an offset of at least `c`, or of what an anchor keeps, and the parse makes the
steps of the string parse. The specification gains this as a theorem (Proofs below).

**Watermark.** At each commit point in a committed frame, the parser sets the watermark to the offset there. It drops
the window below it, except the byte before it, which `^` reads, and except the **anchors**: the starts of the
committed frames and of the expressions on the path from each to its commit site, the site included, which nodes
built after the drop still convert (the list of a commit site starts at the site's start), and the kept offsets of the
choices on those paths (condition 3). The parser records an anchor's
offset and position, and for a choice its kept offsets, when it enters the expression in a committed frame, so their
number is bounded by the depth of the path, not by the input. When the drop passes an anchor it records the line and
column there, and moves the positional table entries at the anchor's offset (memo entries and bits of first
evaluation) into the anchor. A committed call stores its memo result at its start when it returns, which is
a frame anchor that may lie below the base by then, and a later alternative of a choice looks up entries at the
choice's start; both find them in the anchor. So the units, memo hits included, are those of the string parse. The
parser then frees the pages of the positional tables below the watermark, as a stream prunes its memo, and the blocks
of the index below it, keeping the count at the base: positions below the base are needed only at anchors, which
hold theirs. Positions are converted at publication, so a reader parse under the code-point unit keeps an index of the input below
the base for as long as a node there can still be published: for each block of 64 bytes, the number of characters
before it and a bit per byte that starts a character. A position below the base then converts exactly from the index,
with no bytes and no per-node or per-anchor record. A single-tree parse keeps the index from offset 0; a #stream parse
frees the blocks below the floor with each delivery, keeping the block of the floor. Before the floor passes an offset that
the parse still names, the parser resolves it to its character position and line and column: the anchors, the farthest
failure and the far and farPrev records (Parser.Discard), and the tracer's farthest failure when it is captured. A
conversion of such an offset uses the resolved position; a conversion of any other offset the index does not cover fails at
the floor. A recovery never encloses a stream's element loop (a #recover around a #stream repetition is rejected), so the
start of a recovery inside an element is at or above the floor and needs no resolution. A converter built for an element
copies the live blocks, so freeing the index does not change it. It resolves the lines and columns of recovered errors below the watermark from its running line and
column.
The records of run and scan sites (`Repeat.Run`, `Repeat.ScanSite` and `Scan.Site` in the Core module) are not kept
by anchors. A walk of such a site records, when it ends, the positions it visited, which after a commit point inside
it lie below the base; in a reader parse it drops the slot marks and records below the base instead of storing them,
its own start included, as a stream drops those before the input it commits
([Skip Runs](../../../spec/runtime/parsing.md#skip-runs), [Scan Sites](../../../spec/runtime/parsing.md#scan-sites)).
So nothing stores below the base, and the floor applies to the lookups of records only. Dropping them changes neither
the result nor the units: records never change the result of a parse, and a record changes the units only when a walk
takes it, which needs a walk that starts at or below its position after `c`; no evaluation starts below `c` except at
an anchor (Lemma 4 of the proof), and at a choice's anchor the later alternatives fail at their first terminals before
they reach a repetition (Lemma 3). In `S = item*` with `item = "(" S ")" / "x"`, the walk of the outer `item*`
commits at each iteration end and, when it ends, would record every position it visited below the base; it drops
them, and the inner walks, which never commit, record as before.
With missing-token insertion, insertions before the commit point are fixed by it, as a delivered element fixes them
in a stream ([Missing Tokens](../../../spec/runtime/streaming.md#missing-tokens)).

**Text.** A string node's text cannot reference the window, which the parse drops. The parser copies each text into a
text arena of the parse: fixed chunks that the tree references and that are never moved, so a text does not keep a
dropped chunk of the input alive. Text that actions copy is counted as it is today.

**Observation.** A trace source answers text and line and column for positions. In a reader parse it answers the text
of a range that starts below the base as empty, which its contract states, and an observed reader parse keeps a
table of the line starts it drops (offset and position of each), so its lines and columns stay exact. An unobserved
parse keeps no such table.

**Run-time floor.** A loaded module could mark a repetition that the compiler would not commit, or read past an
anchor's kept offsets after a reset to it. Every backend therefore checks every access below the base: a read, a
reset, a memo store or lookup, a lookup of a record, a text or a conversion below the base and outside what the
anchors keep ends the parse with an error of invalid bytecode, as a text before the commit point of a stream does
today, and never reads out of range.
Reads need no test of their own for it: a read already tests its offset against the end of the window, and in a
reader parse that test is one unsigned comparison of the offset less the base with the window's length, which an
offset below the base also fails. A test for `k` units at once, as a fixed literal makes, is written without
overflow as `len ≥ k` and `off − base ≤ len − k` in unsigned arithmetic, never as `off − base + k ≤ len`, which
wraps for an offset just below the base; TypeScript takes the difference as unsigned with `>>> 0`. The slow path
that follows tells the three cases apart: below the base, it reads the kept offsets of the anchor or ends the parse;
past the window, it asks for more input or finds its end.

Every other use of an offset below the base compares with the base on its own path, and is answered from the anchor
at that offset or ends the parse with the error of invalid bytecode. That includes the conversions: the index below
the base is freed, so converting an offset below the base to a position, or to a line and column, is answered only
by the anchor that recorded them, and converting a position below the base's position back to an offset (the text of
a node's range) only by an anchor at that position. The instructions of the [Bytecode](../../../spec/bytecode/README.md)
specification that pass a position register into the input, the index or a table, and so go through the floor, are:

- into the input: `SETPOS`, `RESET` and `RESTORE`, which move the position that the next read uses, and `TEXT`,
  `LITERALTEXT`, `NEWTERMINAL` and `NEWERRORNODE`, which read the text of a range from a register, and `ATANCHOR`
  (25) and `ASSERTJUMP` (80), whose `^` and line-start anchors read the unit before the position. That backward read
  goes through the same window test as a forward one, at the offset before the position; the watermark keeps that
  byte. The anchors `^`, `$`, `^^` and `$$` read no character that a first terminal could match, so they never lie
  on a first-terminal path (condition 3), and no reset to a choice's anchor reaches them;
- into the index, as conversions to a position or a line and column: `NEWTERMINAL`, `NEWSEQ`, `NEWERRORNODE` and
  `NEWMISSINGNODE` (the node's start), `MAKEERROR` and `CASTERR` (the error's position, line and column), `EXPECT`,
  `MERGEEXPECTED` and `MERGERENAMED` (the farthest position, converted when the error is made), and the build range
  of `ENTER` and `LEAVE`; and as conversions back to an offset, `TEXT` (22) of action code, which takes the text of a
  node's range;
- into a table: `CALL` and `CALLJUMP` (the memo, bits of first evaluation and growths at the position), `RUNWALKED`,
  `RUNHOT`, `RUNBEGIN` and the skip-run instructions, `SCANREACH`, `SCANEND`, `SCANKIDS`, `SCANREACHAT`, `SCANENDAT`
  and `SCANCLASSAT` (the records of runs and scan sites keyed by the position where the walk began), `RESUMESTART`,
  `RESUMEBEGIN` (90) and `RESUMEEND` (91) (a Document's run and its elements, which no reader parse has), and
  `INSERTMISSING` and `NEWMISSINGNODE` (the insertion at the position). Of the instructions of runs and scan sites,
  those that look up a record or a slot mark go through the floor, and those that store one below the base drop it
  (Watermark).

`STEP` and `MARKPOS` only compare or copy positions and touch nothing. A parser generated from a grammar never ends
by the floor, by the theorem.

**What it bounds.** The window holds the input from the last commit point to the furthest offset read and the
index blocks over it, plus the anchors: per anchor its offset, position, line and column, for a choice at most `k`
kept offsets, and the table entries at its offset, at most one per rule and memo key, so at most the number of calls
made at that offset. Their number is bounded by the
depth of the committed paths. The tree, the typed values and recovered errors are the parse's result and grow with
the input, as in a parse of a string; a recognition, a typed parse with small values, or a parse that keeps few nodes
stays within the window.

### Push Streams

One **stream core** runs a parse whose input arrives in chunks. The caller feeds a chunk, or the end of the input,
and the core runs the parse until the parse needs input beyond what it holds, the parse ends, or a context or limit
interrupts it. A read past the window returns *need more* if the input has not ended, and *end of input* once the
caller has fed its end. Need-more suspends the parse; nothing is charged for the demand, so the units, the elements
and the result do not depend on how the input is split, as [Streaming](../../../spec/runtime/streaming.md) already
requires.

**Suspension per backend.** The parse must suspend without holding a goroutine (Go) or the JavaScript stack
(TypeScript):

- **TypeScript** already prints resumable bodies (generators) for the rules a stream can reach, and suspends there.
  It gains the message form below.
- **Generated Go** prints, for the rules that a stream can reach, resumable bodies: each keeps its locals in a frame
  record on an explicit stack of the stream and resumes at the read that suspended, as the TypeScript generators do.
  The batch bodies stay as they are; the resumable ones are printed only when the parser is generated with a stream
  entry, and a grammar without one prints none.
- **Engines.** The iterative VM already runs calls, growths of left recursion and the loops of Operators Rules as
  frames on a heap stack, not on the Go stack. It hosts the stream core. What remains to make resumable are the reads
  in the middle of a Flow body, which suspend at the read and resume there, and the loops that the engines share
  outside the VM: skip runs and the walks of scan sites, which keep their state in the frame and resume at the next
  character. Every stream entry point of the engine runs the core on the iterative VM, whatever backend the parser
  selects for batch parses; the closure engine keeps batch parses only (Decision 7).

**Elements and messages.** A stream delivers one of:

- **Elements** of the start rule's `#stream` repetition, as today: one parse, positions from the start of the
  connection, one compute limit for the whole stream (the adaptive default rises with the input).
- **Messages**: the parse of a rule as a prefix (`ParsePrefix`'s contract), repeated. Each message is a parse of its
  own from offset 0 of its first byte: its positions and units start there. When it succeeds, the core delivers its
  value with its consumed length, drops its input and starts the next message at the consumed end. A message stream
  ends cleanly when the input ends at a message boundary. A syntax error or an interruption ends the stream.

The limits of a message are those of a stream with the message as its input, because a message's length is never
known before it ends: `Input` fails the message with `LimitInput` when it asks for a unit beyond the limit, counted
from the message's start, and a zero `Compute` selects `max(2^20, 1024 d)` for the furthest position `d` the message
demanded. Units, `Compute` and `Input` are per message, so a connection may carry more than 2^31−1 units in total. A
`#stream` repetition inside a message rule is an ordinary repetition, as in every call that is not the top call of a
stream. A positive `WithMissingTokens` limit applies to each message. How much memory a connection may hold by
default, and whether lines and columns restart with each message, are Decisions 4 and 5.

A message whose rule can end in a repetition or an optional needs the character after it to know that it ended, as a
stream element does ([Delivery and Finality](../../../spec/runtime/streaming.md#delivery-and-finality)). In a
request-response protocol that character comes only after the reply, so such a rule would wait forever. The checker
can tell whether a rule's end depends on the input after it (Decision 6).

**Contexts, timeouts and back-pressure.** A feed runs synchronously and returns before the caller reads more, so the
caller's reading is the back-pressure. A feed observes the stream's context and the per-feed context (an
`AbortSignal` in TypeScript) before it resumes the parse, and at the checks of the parse, as a feed in TypeScript
does. Idle timeouts belong to the caller's connection, since no parse runs between feeds. `Memory` bounds the window,
so a peer that sends an element or message that never ends fails the stream with `LimitMemory`, or with `LimitInput`
at the input limit.

**One API family.** `ParseStream(r, emit)` becomes a loop that reads from `r` and feeds the core, and `Iterate`'s
`Next` reads and feeds until one element is delivered, without a coroutine. Messages get the same pull form over a
reader and the push form. The proposed shapes, in Go and TypeScript, are in Decision 8.

### Backends and the Bytes Unit

The in-place read is the one read path of both units, so the `Bytes` unit gets the printed fast path that it lacks
today. Code points differ from bytes only in the width that the multi-byte path counts and in conversion.

### Bytecode

The ISA and the module format change, with new versions of both and of the library protocol:

- The advance after a literal or a fused scan carries an offset length and a unit length.
- `COMMIT` marks a commit point at the end of an iteration of a commit site. In a committed frame it moves the
  watermark; elsewhere it does nothing. `COMMITIF` is its guarded form: it commits only when its guard register holds.
- The guard is written by `MINREACHED` and `MINREACHEDAND`, which set it to whether every `#repeat` with a minimum of
  2 or more on the path within the body has reached its minimum: the conjunction of comparisons of their counters.
  `MINREACHED` makes the first comparison; each `MINREACHEDAND` adds
  one to the conjunction that a `MINREACHED` or `MINREACHEDAND` wrote. The callee of a call cannot see the caller's
  counters, so the caller tests them.
- `ANCHOR` and `UNANCHOR` record and release an anchor: the start of an expression on a committed path, or a choice's
  start with its kept length.
- A call carries a committed flag in its immediate, and `CALLIF` and `CALLJUMPIF`, the guarded forms of `CALL` and
  `CALLJUMP`, take a guard register: the callee's frame is committed when the caller's frame is, the flag is set and
  the guard, if any, holds.
- (Amended 2026-12-03.) A committed call itself records the anchor at its callee's start, the start of
  the committed frame, and when it returns it releases every anchor that the callee recorded. The anchor keeps what is
  read at the callee's start after the callee has committed past it: the memo entry that the call stores there when it
  returns, and in generated parsers the conversion of the start of the callee's node. The release bounds the anchors:
  a callee that fails returns from paths that run no `UNANCHOR` of their own, so the call releases what they recorded.
- `SCAN` takes the same commit operand: a scan that is a commit site commits at the end of each chunk of at most `B`
  units that it scans, once it has reached its minimum and, for a hot scan site, its first `T` characters (Analysed
  module), as a `COMMIT` there would.
- A repetition that is a scan site and a commit site keeps the count of its walk, which the lookup of its start already
  uses. `SCANHOT` writes, at the start of a walk in a committed frame, the walk's threshold: `T` if the site is hot and
  0 otherwise. The `MINREACHED` that guards the site's `COMMIT` also compares the count with the threshold, so the
  `COMMIT` commits only after the lookup at a hot site, and from the minimum on at one that is not hot (Analysed
  module). In an iteration the `COMMIT` follows the `SCANREACH` that the iteration makes at its `T`-th character, so the
  comparison of the count with the threshold is exact: the iteration that reaches `T` looks up first and commits after,
  and one that takes the record commits at its end with the recorded count. `SCANHOT` reads the same site number as the
  walk's `SCANREACH`: that of the site, and for a site that builds a value the number after it, whose records the
  value-building walks keep. `SCANHOT` always writes the threshold, 0 in a frame that is not committed, and a
  `MINREACHED` whose only user an inlining pass dropped is dropped with it, so the threshold and the guard are written
  on every path to their reads, as the load-time rule that a body writes each register before it reads it requires
  ([Bytecode](../../../spec/bytecode/README.md)); the validator needs no new rule. A `SCAN` with a commit operand tests
  the same itself, since it makes the lookup.
- An op under both the guard of the call that committed its frame and a guard of its own reads one register: the
  call's guard decides the frame's committed bit when the call is made, so the callee's op tests the bit and its own
  guard; where a pass inlines the call, the two sets of counters are in one body, and the compiler writes one
  conjunction over both, a `MINREACHED` and its `MINREACHEDAND`s, into the register that the op reads.
- These ops take the ISA, module and library protocol versions after those of the in-place reads of steps 0 to 3;
  the numbers are fixed when the work is stacked on them.

In the Flow IR the ops are `flow.commit`, `flow.minReached`, `flow.scanHot`, `flow.anchor` and `flow.unanchor`, with the
committed flag and guard on the call operations; `flowlower` emits them where the analysis of the Core module (Analysed
module) marks a site, a committed call or a choice. An outlined body runs in its caller's frame and keeps the frame's
bit. A pass that inlines a call keeps the ops sound, which is part of the obligation of every pass that inlines: if the
call was committed, every commit-carrying op of the inlined body, a `COMMIT`, the commit operand of a `SCAN` and the
committed flag of a call, and its `ANCHOR` and `UNANCHOR` become guarded by the call's guard as well as their own;
otherwise the `COMMIT`, `SCANHOT`, `ANCHOR` and `UNANCHOR` are dropped, the `SCAN` loses its commit operand and the call
its committed flag. Anchors are therefore recorded only on committed paths, and their number stays bounded by the depth
of those paths.

Load-time validation applies the rule of `EMITSTREAM` to an unguarded `COMMIT`, to a `SCAN` with an unguarded commit
operand and to an unguarded committed call (`CALL` or `CALLJUMP` with the flag), whose callee may commit: on no path
from them does a `RESET`, `SETPOS`, `RESTORE` or `RESETMISSING` read a register that held a mark, a position, a number
of recovered errors or of insertions when they ran, unless an anchor keeps it. A register is kept when, on every path to
the commit, it was saved while an anchor was held that is still held at the commit: a static dataflow over each body,
which carries per path the anchors held and, per register, the anchors held since it was saved, and takes the
intersection where paths merge. An anchor is held from the `ANCHOR` that writes its count register until an `UNANCHOR`
releases it or an anchor recorded before it, or its register is written again. The validator does not relate the saved
position to the anchor's: a module that moves the position below a held anchor before it saves a mark there, or reads
past the kept offsets of a choice's anchor, is answered by the run-time floor with the error of invalid bytecode, as a
stream parse that reads a text below its commit point is ([Positions and
Text](../../../spec/runtime/streaming.md#positions-and-text)). A runtime rejects a module that breaks the rule when it
loads it. The rule is checked per body; a committed path across calls holds because each committed call obeys it in its
caller.

(Amended 2026-12-03: the first version exempted a mark that an `ANCHOR` recorded, but an `ANCHOR` records a position,
not a mark; the exemption is now the anchors held since a register was saved. The guarded forms are their own
instructions, `COMMITIF`, `CALLIF` and `CALLJUMPIF`, and the conjunction of a guard is a `MINREACHED` and a chain of
`MINREACHEDAND`. A `SCAN` with a commit operand is `SCANCLASSCOMMIT`, which compares its count with its minimum, the
threshold of its walk and the end of its chunk, and is unguarded only with no minimum at no scan site; with the guard
of the repetitions around it, it is `SCANCLASSCOMMITIF`. `B` is a number of characters, `ScanCommitSpan`.)

A guarded form has paths on which the repetition fails below its minimum and resets to its start: those
are the paths on which the guard was false when it ran, and on them it did nothing. Proving at load that the guard
was true on every path that resets would need the validator to relate counters to marks, an analysis of counts that
the validator does not do for any other instruction and that only `#repeat` with a minimum of 2 or more would use.
The validator therefore checks of a guarded form, a `COMMITIF`, a `SCAN` commit operand (`SCANCLASSCOMMITIF`), a
`CALLIF` or a `CALLJUMPIF`, only that a `MINREACHED` or `MINREACHEDAND` wrote its guard last on every path to it, and
leaves the rest to the run-time floor: a crafted module whose guard is wrong, like one whose later alternative reads
past its anchor, ends the parse with the error of invalid bytecode and never reads out of range.
A guard that the compiler writes is right by condition 2 and, at a scan site, by the threshold of `SCANHOT`. A crafted
module whose scan site commits before its lookup at `T` makes `SCANREACH` look up a start below the base, which the
floor answers with the error of invalid bytecode; a module that the compiler wrote never does, by the corollary of the
proof.

### Registry and Reference Controls

Under [design record 080](080-optimization-management.md) a mechanism is an implementation design when its absence
would be a different architecture; otherwise it is an optimization, which gets a setting when the parser can be built
or generated with either form at zero cost on the default path, and keeps a reference control (a build tag) where
no such switch exists. Per mechanism:

| Mechanism | Class | Reason |
|:--|:--|:--|
| In-place read | Implementation design; supersedes G110, G115 and R080 | Offsets in the encoding are what marks, memo keys and records hold; without it the parser is today's decoded architecture, not a slower form of this one |
| Offset-to-position index | Implementation design | With offsets in the encoding, reported positions need a conversion; the only other forms are a counter on every advance (Alternatives Considered), another architecture, or a decode from the start per conversion, which is quadratic and serves only as the test oracle |
| Lazy count for the default budget | Optimization: setting `lazy-input-count` in generated Go, reference control `sxir_reference_eager_input_count` in the engines | Separable: the eager count is correct and maintained. The generator prints one of the two counts, so neither adds a test to the parse. The engines take no settings from the pipeline, since one runtime runs the parsers of every grammar, so the build tag selects their eager count of a source with a size |
| Commit sites and the watermark | Optimization, setting `reader-commits` | Separable: a reader parse that keeps its whole input is correct. The compiler emits or leaves out `COMMIT` and the anchors, so the form without them costs nothing and the form with them costs only at commit sites (Cost of commit sites on strings, below) |
| Text arena | Implementation design | A text that references a window which the parse drops is not a form of the same parser |
| Paged positional tables | Optimization: setting `paged-memo` in generated Go and TypeScript, reference control `sxir_reference_flat_memo_slots` in the engines | Separable: dense slots keyed by offset are correct, and in a reader parse they free nothing. The embedded libraries leave out the other form at generation; the engines share one memo for every grammar, where a choice per parser would add an indirect call to each memo access |

**Cost of commit sites on strings.** A string parse runs the same bodies as a reader parse, with a size or of chunks,
and no frame of it is committed, so every commit op it runs does nothing. Two forms bound what they
pay; the record chooses between them by measurement, as record 080 requires, and the default is the faster one on the
string workloads that does not lose on readers:

- **One program, cheap ops.** `COMMIT` tests the committed bit of the frame and, when it is set, stores the commit point
  in the parse; the window drops the input below it only when it next grows, so the op costs one predictable branch per
  iteration of a commit site, and `MINREACHED`, `SCANHOT`, `ANCHOR` and `UNANCHOR` a branch on the same bit. A committed
  call passes the bit and costs a branch. Generated Go prints these as tests of a field of the parser, which the
  compiler keeps in a register in the loops it can.
- **A program for reader parses.** The compiler lowers the bodies of the rules that can run in a committed frame
  twice, with and without the ops, and only the entry points of a reader parse call the bodies with them. A string
  parse pays nothing at run time; the cost is the size of the duplicated bodies, with the outlined functions and the
  cold paths that are reachable from them (generated Go source and binary, and the Flow bodies of a bytecode module),
  which `size <parser> go-source` measures, and for the engines the module carries both sets.

The settings change no result; their names are those of Decision 10. The differential tests run each setting in
both forms and the engines under the reference controls.

(Amended 2026-12-02, by the owner's decision of that day: the record first made the eager count a setting of the
engines too. The engines count lazily, and `sxir_reference_eager_input_count` under G230 selects the eager count, as a
reference control under record 080. Both counts give identical units and results. The eager count of the engines
exists only as an oracle and for bisection; it becomes a setting of each parser under record 080 only if a measured
workload shows it is faster.)

### Proofs

[The reader-input proof](../../../spec/proofs/reader-input.md) shows that no evaluation resets below a commit point
and that the later alternatives of a committed choice read only what its anchor keeps, including the cases across
frames, the cuts in repetitions, and the paths through discards and labels.
[The streaming proof](../../../spec/proofs/streaming.md) extends to push streams, whose feeds suspend at reads and
charge nothing for the demand, and to message streams, each message being a prefix parse. A new theorem states that a
reader parse makes the steps of the string parse of its input under the commit-site conditions, by the argument above,
and that a parse that reads below the base outside the anchors is ended by the floor. These proofs gate the release,
as the others in `spec/proofs/` do.

## Specification Changes

- [Default Limits](../../../spec/runtime/parsing.md#default-limits): the longest input, per Decision 2; that a
  default budget is that of the exact count however a parser obtains it; and the limits of a reader parse, per
  Decision 1.
- [Memory Limit](../../../spec/runtime/parsing.md#memory-limit): the list of counted storage names the index, the
  pages of positional tables, a reader's window and its text arena instead of the decoded input.
- [Time and Memory](../../../spec/runtime/parsing.md#time-and-memory): input preparation becomes the building of the
  index and the reading of a reader into its window, still free of units and bounded by `Input`.
- A new section of [Parsing](../../../spec/runtime/parsing.md) for reader input: the entry points, equality with the
  parse of the whole input within Decision 1, reader errors, that commit sites change memory only, and the observation
  of dropped input.
- [Streaming](../../../spec/runtime/streaming.md): the push form, need-more and the end of input, message streams
  with their limits, lines and memory, and `ParseStream` and `Iterate` as forms of the same stream.
- [Documents](../../../spec/runtime/documents.md): that chunks hold normalized UTF-8, which only the storage changes.
- [Bytecode](../../../spec/bytecode/README.md): the advance with two lengths, `COMMIT`, `COMMITIF`, `MINREACHED`,
  `MINREACHEDAND`, `SCANHOT`, `ANCHOR`, `UNANCHOR`, the commit operand of `SCAN` (`SCANCLASSCOMMIT` and
  `SCANCLASSCOMMITIF`), the committed calls `CALLIF` and `CALLJUMPIF` and the committed flag of `CALL` and `CALLJUMP`,
  their load-time rule and the run-time floor,
  and the ISA, module and library protocol versions.
- [Generated Parsers](../../../spec/runtime/generated-parsers.md): the reader, push and message entry points of
  generated Go and TypeScript.
- [Proofs](../../../spec/proofs/README.md): Proofs above.

## Expected Results

Deterministic effects:

- Batch parses in code points allocate no input buffer and no offset table, and the memo slots shrink as Positional
  Tables gives. On an ASCII input that is 4 bytes per character less for a recognition and 8 for a parse with text,
  plus the slots' share, plus the index at 1/16 byte per byte where positions are reported. On `JSON_CJK` the
  saving is smaller, and a recognition of text of four-byte characters takes more (Positional Tables). Warm benchmark
  loops reuse the buffers today, so the drop shows in the memory a parse counts and in a parse in a fresh process,
  not in their allocations (Measurement Plan).
- Units, results and errors stay identical on every route, which the exact metrics show.

Time effects (estimates, to be measured):

- Recognition in code points: the 7% of decoding and 5% of counting in the profile of the JSON recognizer, less the
  cost of the multi-byte branch and of the second count that goes too; about 8–12% on JSON, CSV and XML if the
  printed in-place read is as fast as the indexed read of the rune buffer.
- Parse in code points: the same, less the conversions of node ranges and the index scan, which cost about 1–3% on
  the node-heavy workloads by the size of the work (two conversions per node, one 8-byte scan step per 8 bytes).
- The `Bytes` unit: faster than today on the generated parsers, since it gains the printed fast path; the 3–8% gap to
  code points should close or invert.
- TypeScript: the decoding of the string and the 4-byte array go; `charCodeAt` on a flat string costs about what an
  `Int32Array` read costs.

The risk is the first estimate's condition. Today's evidence is that an unprinted in-place read loses 3–8% against
the indexed buffer. The first step therefore prints the in-place read for generated Go and measures it before
anything depends on it.

## Measurement Plan

Every timing compares the base and the candidate in the same window on the timing host, in alternating rounds with an
A/A control, as for record 083. `-bench` patterns are listed per top-level benchmark, with each sub-filter as its own
run.

**Step 0, the in-place read alone (generated Go, batch):**

- `BenchmarkRecognize` with sub-filters `JSON/generated`, `CSV/generated`, `XML/generated`, `Minilang/generated`,
  `Arith_OperatorsRule/generated`, and the control `JSON/json_Valid`.
- `BenchmarkParse` with `JSON/generated/codepoints`, `JSON/generated/bytes`, `CSV/generated/codepoints`,
  `CSV/generated/bytes`, `XML/generated/codepoints`, `Minilang/generated/codepoints`, `JSON/generated_ast`,
  `CSV/generated_ast`.
- A workload with mostly multi-byte text, added to the benchmark set for this record: `JSON_CJK`, the JSON workload
  with its string values drawn from Japanese text (about 2.5 bytes per character), under `BenchmarkParse` and
  `BenchmarkRecognize` with the same sub-filters as JSON.

Gate: no row slower beyond the A/A noise, and `Recognize` and `Parse` in code points faster on JSON and CSV. The gate
decides only the printed in-place read of batch parses. If one printed form fails it, the next form is measured
(a read of the ASCII byte with the multi-byte path inlined, or a word-at-a-time ASCII run in the scans). If no form
meets it, the measurements go to the owner with the end states that remain: the in-place read at its measured cost,
for its memory and its reach, or a decoded buffer kept for batch parses of strings in code points. Parts 2 and 3
read the window in place in either case: the engines and the streams read bytes already, and a reader or a stream
cannot be decoded ahead. Step 0 keeps dense memo slots keyed by offset, so the gate measures the read alone.

**Step 0b, the paged tables alone:** the rows of step 0, `paged-memo` on against off on the step-0 parser, with
`memory-count` of the workloads below. Gate: `memory-count` falls on `JSON_CJK` and on the non-ASCII DuckDB and
`typing.py` inputs, and no time row is slower beyond the A/A noise. If a time row is slower, the default of
`paged-memo` per profile goes to the owner with the measurements; reader parses take pages in either case, since
dense slots free nothing below the watermark.

**Engines:** `BenchmarkParse` with `JSON/closure/codepoints`, `JSON/bytecode/codepoints`,
`JSON/iterative/codepoints`, `CSV/bytecode/codepoints`, `CSV/bytecode/bytes`; `BenchmarkRecognize` with
`JSON/bytecode`, `CSV/bytecode`; `BenchmarkStream` with `bytecode`, `iterative`, `generated`, and the control
`encoding_csv`.

**TypeScript:** `BenchmarkTSParse/<workload>` of the bench repository's `cmd/timed -parts ts`, entries `parse` and
`recognize`, for JSON, CSV, XML and `JSON_CJK`.

**Documents:** `BenchmarkDocumentEdit` with `Minilang/length-changing/generated`, `Minilang/same-length/generated`
and `CSV/length-changing/generated`, and `BenchmarkIncremental` with `bytecode/document` and `generated/document`.

**Reader input and streams:**

- New rows `BenchmarkParseReader/{JSON,CSV}/generated` and `BenchmarkRecognizeReader/{JSON,CSV}/generated` against
  the string rows of the same workload.
- New rows `BenchmarkStreamFeed/CSV/{generated,iterative}/{block,byte}`: the CSV stream fed in blocks of 64 KiB and
  one byte at a time, against `BenchmarkStream` of the same backend.
- New rows `BenchmarkMessages/{generated,iterative}/{block,byte}`: a stream of 10,000 JSON messages fed the same two
  ways, against `BenchmarkParse` of one message times their number.
- A new metric `reader-window-bytes <workload>`: the largest window of a reader parse. For CSV and JSON it must stay
  within the longest element plus one read chunk plus the anchors' kept bytes.

**Deterministic metrics, every step:**

- `units <workload> <route>` (exact, unchanged).
- A new metric `memory-count <workload> <route>`: the storage that the memory limit counts for one parse, exact, for
  JSON, CSV, `JSON_CJK`, the DuckDB inputs (ASCII and non-ASCII) and `typing.py` (ASCII and non-ASCII) of [Position
  Unit Measurement](../../performance.md#position-unit-measurement). It shows the drop of the buffer and the table
  and the change of the positional tables.
- `alloc-bytes` and `allocs` of the same workloads, which must not rise beyond the tables' change, `doubling-allocs`,
  and `size <parser> go-source` for the printed reads and the resumable bodies.
- Once per step, a single parse per input in a fresh process (`/usr/bin/time -l`, three runs), for its allocated
  bytes and peak resident set size, as in Position Unit Measurement.

## Implementation Sequence

1. **Step 0: printed in-place reads in generated Go**, batch parses in both units, with the index, conversions and
   the lazy default budget, and with dense memo slots keyed by offset; libgo and the Go printers; G110, G115 and R080
   removed from generated Go. Measured by the gate above before generated Go depends on it.
2. **Step 0b: paged positional tables in generated Go** behind `paged-memo`, measured as their own row against the
   dense slots of step 0, so that a loss is attributed to one of the two.
3. **Engines and bytecode**: one byte window, the advance with two lengths, stream reads in blocks, paged tables.
   This changes the bytecode ISA and the module format (`pkg/bytecode`), with new versions.
4. **TypeScript**: in-place reads of strings and `Uint8Array`s, the index in the unit of the parse, paged tables.
5. **Documents** on every backend: normalized UTF-8 chunks with chunk indexes.
6. **Reader input**, in sub-steps: (1) the commit-site analysis as an analysis of the executed Core module and the
   linter's report from it; (2) the Flow ops and their lowering; (3) the engine's ops, their load-time rule and its
   tests; (4) the watermark, the run-time floor and the observation of reader parses in the engines, whose memo,
   dense until step 3 gives them pages, is pruned below the watermark as a stream prunes it; (5) the watermark, the
   text arena, the run-time floor and the observation in generated Go; (6) the same in TypeScript; (7) the reader
   theorem. Each backend frees the pages of its positional tables below the watermark in the step that gives it
   paged tables (steps 0b, 3 and 4), or in the sub-step of its watermark when its pages land first.
7. **Push streams**: the stream core on the iterative VM, resumable bodies in generated Go, message streams in
   every backend, `ParseStream` and `Iterate` rebuilt on the core; the streaming proof extended.
8. **Specification, guides and the optimization catalog** with each step; G110, G115 and R080 retired from the
   registry once no backend has them (Decision 9).

Steps 0 and 0b, TypeScript and Documents change no public API; the engines and bytecode step changes the bytecode
format; reader input and push streams add the entry points of Decision 8. The settings that steps 0, 0b and reader
input add take the names of Decision 10.

Record 085 orders the work on the parser's budget: record 083, printed calls (measured and not implemented), leaf
inlining and bulk charges, with workload levers alongside. Its lever for CSV names the preparation of the input. Step 0
is that lever: it removes the preparation instead of speeding it up, so no separate preparation work is done under
record 085. Step 0 is measured against a base that holds the record-085 steps landed by then, and each step after it
is measured against the one before, so that each gain is measured alone. The field scans of CSV stay a lever of record
085.

## Testing

- **Equality with today.** A differential test parses the corpus of `testdata/grammars` and the benchmark workloads,
  on ASCII, multi-byte, invalid UTF-8 (lone continuation bytes, truncated sequences, overlong forms, surrogate
  encodings), and in TypeScript lone surrogates, in both units and on every backend, against the parse of the
  current release: outcome, values, ranges, texts, errors with lines and columns, expectations, units, and limit
  decisions at a range of limits.
- **Units.** Mutants that count the offset difference instead of the characters in each bulk-counting site (fused
  scans, trivia skips, run and scan-site records, fixed literals) must fail the exact unit test on a multi-byte input.
- **Index.** Unit tests of the conversion and the inverse across block boundaries, characters split by a block
  boundary, invalid bytes and lone surrogates, in each unit, and against a brute-force count at every offset of
  fuzzed inputs.
- **Positional tables.** The differential test with `paged-memo` on and off in generated Go and TypeScript, and
  under `sxir_reference_flat_memo_slots` in the engines; the memory count per workload.
- **Default budget.** A test that the lazy count gives the decision and `LimitError` of the exact budget, with
  inputs whose units straddle the lower bound, in each unit and input kind.
- **Reader input.** For each grammar and input, a reader parse with every chunking (one byte, random, whole) returns
  what the string parse returns under explicit limits, and under `sxir_reference_keep_input`; mutants that drop one
  byte too many at a commit, skip an anchor, or drop the table entries at a choice's anchor must fail it. So that a
  wrong drop cannot pass by reading the bytes that the window still happens to hold, the reader parses of these tests
  overwrite each dropped prefix with a poison byte and assert that no read, memo lookup or record lookup reaches an
  offset below the base except at an anchor; the watermark steps of step 6 add this check with the drop. The grammars
  that make a repetition a non-commit site are cases of their own, each with an input that would read dropped input
  if it were one:
  - `rule main = xs:rec* #stream => text($xs)`;
  - `rule main = h:header items:rec* { text($h) != "" }` with `header` a rule of a declared type;
  - `rule main = _ "[" xs:item* "]" / _ "#" rest` on the input `   [a,b`, with the guards settings on and off;
  - `rule main = ((hdr rec*) #repeat(2))? tail` on an input whose second `hdr` fails, where `rec*` commits only in
    the second iteration of the group, and whose module, with its guarded `COMMIT`, loads;
  - `rule main = "[" xs:item* "]" / ";" #missing tail` with missing-token insertion on and off;
  - `rule main = ";" #missing "[" xs:item* "]" / "[" tail` on the input `[a,b`, with insertion on and off, where the
    taken alternative's first characters include `[` because the `#missing` terminal counts as nullable;
  - `rule main = (r)? "x"` with `rule r = items:item* "end"`, whose call of `r` lies under an optional, on an input
    where `"end"` fails after `item*` would commit;
  - `rule main = r*` with `rule r = item+ ";"`, on an input whose last iteration fails at `";"`;
  - `rule main = ("<" xs:(a #cut b)*)? tail`, whose repetition has a cut under an optional, on an input where an
    iteration fails after its cut;
  - `rule main = (xs:item* (";" #cut item)*)? tail` on `ab;;`, whose rest after `xs:item*` has the shape of a safe
    rest but fails after its cut, and the same rest in a rule called under an optional;
  - `rule main = (a)? "x"` with `a = b`, `b = c` and `c = items:item* "end"`, guarded three calls deep, and
    `rule main = p` with `p = "(" q`, `q = (p)? r` and `r = items:item* "end"`, guarded through recursion;
  - `rule main = "q" xs:item* "!" / ("z" / _) "q" item*` on `qab?`, whose later alternative reaches `"q"` through
    a nullable choice;
  - `rule main = ("h" #recover(skip=[a-z]*)) ";" xs:item* "!" / "z" "y"` on `zzz;12?`, whose taken alternative has
    no first terminal at the recovery, and a taken alternative that starts with a call of a left-recursion leader;
  - `rule main = xs:(item #repeat(0, 2)) { false }` on `abc` and `rule main = xs:(!"end" item)* "!"` on `abend`,
    whose errors lie at or below the commit point, with and without recording expectations;
  - `rule main = "é" xs:item* "!" / [à-ä] "y"` on input that starts with a two-byte character, whose class
    alternative keeps 4 bytes, and a literal alternative `"a"` that keeps 4 bytes too.
  A discard on the path (`-(item*)`) and a label on it (`(xs:item*) @error("items")`) leave the repetition a
  commit site, and a test checks that they are reported as one.
  Committed calls of memoized rules whose results are stored at a frame anchor below the base, and later alternatives
  that look up a rule at a choice's anchor, must give the units of the string parse.
  A test reports the commit sites of every corpus grammar and checks `reader-window-bytes` against its bound.
  The analysis refuses a site that it would have to see through a Core form it does not know; a repetition copied into a
  twin, an inlined call and a scan has the verdict of each copy, and the linter reports a site only when every copy is
  one; a scan site commits at its chunk ends, and one that takes the record of its start commits at the record's end. A
  hot scan site that commits, read in chunks shorter than `T`, gives the units of the string parse and never ends by the
  floor, as a scan and as a repetition: `rule main = (h "!")? (h "?")? h rest` with `rule h = cs:[a-z]*`, whose site
  builds a value and whose `SCANHOT` reads the site number after it, as its `SCANREACH` does, and the same grammar with
  the pass `scans` off, on 20 letters and `;`. `rule S = item*` with `rule item = "(" S ")" / "x"` on nested input,
  whose outer walk would record the positions it visited below the base, gives the units of the string parse and stores
  nothing below the base.
- **Floor.** Modules whose bytecode builds a node or an error from a saved position below the base, takes the text of
  such a range, or calls a rule there, built by hand: each ends the parse with the error of invalid bytecode, or is
  answered from the anchor at that offset where one is. Modules whose bytecode marks a non-committed repetition, or
  whose later alternative reads past its
  anchor's kept offsets after a reset to it, built by hand: rejected at load where the load-time rule sees it, and
  otherwise ending the parse with the error of invalid bytecode, never with an out-of-range read, on every backend.
- **Anchors at one position.** Each expression on a committed path records its own anchor, so expressions nested
  at one position, such as a capture around a repetition at the start of a sequence, record one anchor each where
  one would keep the same input. A timed run measures that cost with the watermark in place: a grammar whose
  committed paths nest several such expressions at one position, against the same grammar with one level, with
  `reader-commits` on and off, for the time per byte of a reader parse and of a string parse and the most anchors
  held, so that the decision on `reader-commits` knows whether one anchor per position is worth recording instead.
  (Amended 2026-12-03: the anchors must sit on the top rule's committed path, since a rule
  called in a repetition runs as if under an optional and condition 2 refuses what an item that can fail follows.
  Measured with nesting depths 1, 4 and 16, the anchors held grow with the depth (4, 10, 34) while the window stays
  at 3 units, and the time of a reader parse grows by 1.2% from depth 1 to 16, near the spread of the runs
  ([log 172](../../optimizations/logs/172-the-reader-commits-setting.md)); one anchor per expression stays.)
- **Push streams.** For each chunking, the elements, messages, errors and units equal the one-chunk parse; a
  goroutine count before and after feeds shows none held; feeds of one byte at a time keep the total work linear
  (the doubling ratio of units and of time per byte). Messages that exceed their own `Input` and `Compute` fail the
  stream while the connection's total exceeds both.
- **Documents.** The existing Document suites in both units, with multi-byte edits at chunk seams and an invalid
  byte inserted next to a lead byte.

## Alternatives Considered

- **The ASCII view.** Read an all-ASCII input as bytes and decode any other input as today. It needs a scan to know
  that the input is all ASCII, one character outside ASCII turns it off, and every printed read needs two paths. The
  owner rejected it; it is kept as the tag
  [`attempt/recognize-ascii-view`](https://github.com/syntaxir/syntaxir/tree/attempt/recognize-ascii-view). Reading
  in place covers every input with one path.
- **Keep the decoded buffer, drop only the count.** The buffer is the larger cost in memory, and a reader or stream
  could still not read in place.
- **Positions in both units at once.** Keep a code-point counter beside the offset on every advance, in marks and in
  memo entries. It needs no index, but costs every read, every mark and 4 bytes per memo entry, to save conversions
  that only reported positions need.
- **Nodes that store offsets and convert on read.** A node would need a reference to the input's index, which costs
  every node a field and keeps the input alive with the tree.
- **Memo slots per character.** A page per index block whose slots are numbered by character, so the slots take 4
  bytes per character on any text. Every memo access in a block that is not ASCII would convert its offset, which
  costs the hottest path of memoizing grammars more than the 4 bytes per character it saves on four-byte text.
- **Record multi-byte runs as the parser reads them**, instead of an index scan. It saves the scan on ASCII input, but
  every printed read path would have to record, Documents and memo answers advance without reading, and a missed
  path would give wrong positions silently.
- **Windows for reader input by a dynamic count of live marks.** Exact for every grammar, but it costs every choice
  and repetition of every parse a push and a pop. Commit sites cost nothing outside committed places.
- **Restart a suspended stream from its last commit point**, replaying the element when more input arrives. The
  replay is work that no unit counts, and a peer that sends one byte at a time makes it quadratic.
- **A coroutine per Go stream** (`iter.Pull`). Simple, and what `Iterate` does today, but it holds a goroutine and its
  stack per stream between feeds, which a server with many idle connections cannot afford.
- **Messages as elements of one `#stream` parse.** Positions and limits would run over the whole connection, so a
  long-lived connection would reach the input limit, and one compute limit would cover every message.

## Decisions

These decisions were made on 2026-12-01. This section records the options considered and the reasons for the
choices made.

### 1. Limits of a Reader Parse

A string parse resolves its default `Compute` from the input's length and checks `Input` before any parsing work. A
reader knows neither before its end. A 10 MB input whose first kilobyte costs 3 × 2^20 units succeeds as a string
under the default budget; a 3 GB input with a syntax error at byte 100 fails as a string with `LimitInput`.

- **Adopted:** both rules, by the kind of source. A source with a size (an `io.ReaderAt` and its size; a `Blob` in
  TypeScript) checks `Input` up front on the length in offsets, and in code points by a count over the source when
  the length exceeds it; the lazy count of the default budget scans the source the same way, so both inputs above
  decide as their string parses do. A reader of chunks only takes the rule of streams: `Input` fails the parse with
  `LimitInput` when it asks for a unit beyond it, and a zero `Compute` selects `max(2^20, 1024 d)` for the furthest
  position `d` demanded. The specification states that difference from the string parse. Files, the commonest large
  input, have a size and get exact equality; a network body has none, and the stream rule is the only one that does
  not read to the end first.
- **Rejected:** the rule of streams for every reader, which gives up equality where the size is known; and a size
  for every reader, which a network body cannot give without reading to its end.

### 2. Encodings Longer Than 2^31−1 Units

Offsets are `int32`, as positions are. An input in code points with at most 2^31−1 code points but more than 2^31−1
bytes (or UTF-16 units) passed the input limit, and the Go runtime library held it with a table of wider offsets.

- **Adopted:** the longest input of any parse is 2^31−1 units of its position unit *and* of its encoding. A longer
  encoding fails with `LimitInput`, `Limit` 2^31−1 and `Requested` its length in the encoding, and the message names
  the encoding. This is a breaking change for those inputs, which the release notes name. It keeps one contract for
  every parse and backend, costs nothing per read, and affects only inputs over 2 GiB of non-ASCII text, which the
  input limit nearly excludes already.
- **Rejected:** 64-bit offsets. A memo entry of generated Go holds four offsets (its end, the start and end of what
  it examined, and its farthest failure), which would grow from 4 to 8 bytes each, 16 bytes per entry, reversing the
  reason for 32-bit memo positions.

### 3. Readers Longer Than 2^31−1 Units

A reader parse returns one tree whose positions are `int32`, so it inherits the input limit.

- **Adopted:** the limit stays per parse; inputs longer than it are processed as messages (one parse per record or
  document) or as a `#stream` within the limit. A tree over more than 2 GiB of input is not a workload the release
  targets, and message streams have no limit per connection.
- **Rejected:** 64-bit positions for reader parses and their nodes.

### 4. Memory of a Message Stream by Default

`Memory` is `Unlimited` by default and `Input` 2^31−1, so a peer that never ends a message would make a server hold
up to 2 GiB for its connection.

- **Adopted:** a message stream requires an explicit `Input` or `Memory`; its constructor fails without one. No
  default fits every protocol, and a server must choose the bound; an error at construction makes the choice visible.
- **Rejected:** a smaller default `Input` for message streams, such as 1 MiB, which would hide the choice; and the
  defaults of every parse, which leave the server open.

### 5. Lines and Columns of a Message

- **Adopted:** each message's errors count lines and columns from the message's start, and the error reports the
  message's offset on the connection beside them. Positions are the message's own, and lines and columns that agree
  with them are what a single parse of the message reports; the offset on the connection locates it.
- **Rejected:** lines and columns over the connection, from a running count kept across messages, which would
  disagree with the message's positions.

### 6. A Message Rule Whose End Needs the Next Character

- **Adopted:** the checker reports such a rule as a warning when it is used for messages (`sxir check` and the
  generator), and the stream waits for the next character or the end, as elements do. The wait is the PEG semantics
  and is correct for pipelined protocols, but a silent wait in a request-response protocol is a defect that a static
  warning catches.
- **Rejected:** rejecting such a rule for message streams, which forbids pipelined protocols; and documenting it
  only, which leaves the defect silent.

### 7. The Engine That Runs Streams

The closure engine runs rule bodies as Go closures on the Go stack.

- **Adopted:** every stream entry point of the engine (`ParseStream`, `Iterate`, push and messages) runs the stream
  core on the iterative VM, whatever backend the parser selects; the closure engine runs batch parses only. The
  engines agree by contract, the iterative VM already keeps its frames on the heap, and one resumable engine is
  enough.
- **Rejected:** a resumable form of the closure engine of its own.

### 8. API Names and Shapes

- **Adopted:**
  - Reader input in Go: `ParseReader`, `RecognizeReader` and `ParseValueReader` beside the string forms, taking an
    `io.Reader`, and forms taking an `io.ReaderAt` and its size (Decision 1), as `ParseStream` stands beside `Parse`,
    with no interface value in the string path.
  - Reader input in TypeScript: `parseReader`, `recognizeReader` and `parseValueReader`, taking a
    `ReadableStream<Uint8Array>` or an `AsyncIterable<Uint8Array>` and returning a promise of the result of the
    string form, with a `Blob` for a source with a size. The hosts differ only in how they wait for a chunk.
  - Push stream: Go `NewStream(opts...) (*Stream, error)` and `(*Stream).Feed(chunk []byte, final bool)
    StreamResult` with `Elements`, `State` (`StreamWaiting`, `StreamDone`, `StreamFailed`) and `Err`, the shape of
    TypeScript's `feed`: one shape on both hosts, and need-more is a state.
  - Messages: Go `NewMessageStream(rule, opts...)` and `Messages(r io.Reader, rule, opts...)` (pull), delivering
    values with their consumed length; TypeScript `createMessageStream(rule, options)` whose `feed(chunk, final,
    options)` returns `{messages: [{value, consumed}], state, error}`. The result type differs from elements, so each
    form has its constructor.
  - Per-feed contexts: Go `FeedContext(ctx, chunk, final)` beside `Feed`, and TypeScript a `signal` (an
    `AbortSignal`) in the options of `feed`, so that a server bounds each feed by its request.
  - `NewStreamIterator` of the runtime package is removed: every parser's iterator comes from the stream core, and
    the function's contract is the coroutine that this record removes.
- **Rejected:** one input type accepted by `Parse`, which puts an interface value in the string path; no reader input
  in TypeScript; an `io.Writer` with an emit callback for the push stream, whose `Write` cannot return need-more;
  messages as an option of `NewStream`; the stream's context only; and keeping `NewStreamIterator` for iterators over
  other sources.

### 9. Retiring G110, G115 and R080

Their mechanisms have nothing to act on once every backend reads in place.

- **Adopted:** they and their reference controls are removed with the step that makes them inactive, and logs 165
  and 167 are superseded. No input kind decodes.
- **Rejected:** keeping them for an input kind that still decodes, since none does.

### 10. Setting Names

- **Adopted:** `lazy-input-count` for the lazy count of the default budget, `reader-commits` for commit sites and the
  watermark, and `paged-memo` for the paged positional tables. Each names what it switches, in the form of the
  approved setting names.
- **Rejected:** other names.

## Limitations

- The estimate of step 0 rests on a profile on another machine; the gate measures it before generated Go depends on
  it.
- Commit sites cover the common shapes (a list of records or statements at the top). A grammar whose top level is one
  large nested value, or whose list sits in a choice with alternatives that are not first-terminal, keeps its input in
  a reader parse, which the report shows.
- A reader parse that builds a full tree still holds memory in proportion to its input through the tree; reader
  input bounds only the input, the memo and the records.
- A recognition of text made only of four-byte characters takes 4 bytes per character more for its memo slots than
  today.
- An enclosing repetition with a minimum of 2 or more has no commit points in its first iterations below that
  minimum, and a choice whose later alternatives begin with a `#missing` terminal prevents commits beneath it.
- The conditions are sufficient, not minimal. Follow-up work can admit more commit sites, each with its own proof: a
  choice under an optional or a repetition needs no condition 3, since its later alternatives are tried only after a
  failure that the safe rests already exclude; a loose cut that cannot be passed in an iteration that then fails is
  harmless; a predicate or binding nested in a repetition with minimum 0 of a rest fails only an iteration, which ends
  the repetition; a cut, `_` or a call of a rule that always succeeds can be safe in a rest; and guardedness can be
  decided per calling context instead of per rule.
