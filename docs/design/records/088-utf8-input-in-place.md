# 088. UTF-8 Input in Place, Reader Input and Push Streams

- **Status**: Proposed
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
2. **Reader input for ordinary parses.** A batch parse may read its input from an `io.Reader` in chunks. It returns
   what a parse of the whole input returns. It drops the input and the memo entries that no evaluation can read
   again: those below the start of the current iteration of a repetition that the compiler proves committed, the
   **commit sites**. A grammar without commit sites keeps its whole input, as a parse of a string does.
3. **Push streams.** A stream can be fed chunks by the caller (`Feed`), which returns once the parse needs more input
   or ends, without a goroutine waiting in between. A stream delivers the elements of a `#stream` repetition, as it
   does today, or a sequence of **messages**: successive parses of a rule on one connection, each with its own
   positions, units and limits. `ParseStream` and `Iterate` become drivers of the same core that read from an
   `io.Reader`.

The three parts share the input layer: a window of the input in its encoding, a base below which it was dropped, a
running line and column for the dropped part, and an index that converts offsets to code points.

## Motivation

### What the Parsers Do Today

- **Generated Go.** The Go runtime library counts the code points of the input (`utf8.RuneCountInString`),
  decodes them into a buffer of runes, and builds a table of 32-bit byte offsets, one per code point, unless the parse
  is a recognition, whose first text builds it (lazy offsets, R080). Before that, it counts the code points of every
  input over 1,024 bytes a second time, for the default compute budget. The printed reads index the rune buffer; the
  `Bytes` unit reads the string in place, but through a library call that tests for a stream and for the unit first.
- **Engines.** The engines' input holds a rune buffer for code points and a byte buffer for bytes, with the same
  preparation (G110, G115). A stream in code points reads its reader one rune at a time into the rune buffer.
- **TypeScript.** The parser decodes a string into an `Int32Array` of code points, with an offset table where the
  string has surrogate pairs, and a `Uint8Array` likewise. The `Bytes` unit encodes a string into UTF-8 first. Its
  stream is already a push stream (`feed`): the parse runs inside the feed in resumable bodies (generators) and
  suspends when a read needs input that has not arrived.
- **Go streams.** `ParseStream` reads from an `io.Reader` inside the parse and blocks there. `Iterate` runs the same
  parse in a pull coroutine (`iter.Pull`), which stays parked between calls of `Next`.

### What This Costs

- **Time.** In a CPU profile of the generated Go recognizer on the JSON workload, the decoding loop held about 7% of
  the samples and the count about 5% (optimization log 167). The second count for the budget comes on top in a
  `Parse`. A widening fast path for all-ASCII inputs (G115) removes part of the decoding only when the input has as
  many code points as bytes. Of the benchmark inputs, only the arithmetic one does: JSON has 262,220 bytes and 255,295
  code points, CSV 211,425 and 194,097, XML 262,163 and 255,426, Minilang 88,888 and 88,565, and Outline 83,368 and
  77,845.
- **Memory.** The buffer takes 4 bytes per character and the table 4 more, against 1 byte per character of an ASCII
  input in place. On the generated DuckDB and Python parsers a parse in code points allocated 0.95–2.1 MB more than in
  bytes, and its peak resident set size was higher on every ASCII input ([Position Unit
  Measurement](../../performance.md#position-unit-measurement)).
- **Reach.** The whole input must be a string in memory. A large file read from disk or a network must be read into
  memory first, although most grammars never read most of it again. Network protocols need a push form without a
  goroutine per connection, which only TypeScript has.

Reading in place is not free either. The same measurement found the generated parsers 3–8% *slower* in the `Bytes`
unit than in code points, because the printed fast paths read the rune buffer and the byte path goes through a
library call.
The engine's CSV parse and stream were 4% and 15% faster in bytes. So the gain depends on making the in-place read
the fast path of the printed code, and it must be measured as such (Measurement Plan).

## Goals

- Every observable result of a parse in code points stays as it is: outcome, values, node ranges, `.Start`, `.End`
  and `len` in actions, `text`, syntax errors with their lines and columns, expectations, compute units, the limit
  decisions and `LimitError` fields, traces and profiles. The same holds in bytes.
- No pass over the whole input before the parse, and no storage per character beyond the input itself, in either
  position unit, for a batch parse, a recognition and a typed parse.
- One input layer for strings, readers, streams and Documents, on every backend.
- A batch parse from an `io.Reader` that returns what the parse of its whole input returns, and keeps only the input
  that can still be read.
- A push stream in Go and TypeScript with the same contract: chunks in, elements or messages out, need-more distinct
  from the end of the input, no goroutine held while it waits, limits and contexts as in every parse.
- Compute units stay the exact grammar-level cost on every backend and setting. Preparing the input, converting
  positions and moving the window count no units.

## Non-Goals

- A new position unit. UTF-16 positions in TypeScript would become one more conversion of the same index, and are
  not proposed here.
- Encodings other than UTF-8 (and UTF-16 for JavaScript strings, which is the host's own).
- Lifting the limit of 2^31−1 units of input per parse (Open Question 2).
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
the UTF-8 encoding of the string, which the same index gives.

### Reading in Place

A read at an offset loads one unit of the encoding. If it is ASCII (below 0x80, or below 0x80 as a UTF-16 unit) the
character is that unit and has width 1. Otherwise the reader decodes the sequence there as `utf8.DecodeRune` does
(in Go, and as its port does in TypeScript), or the surrogate pair, and the character advances the offset by its length in
the encoding. The parse advances its position by that length, and the **units** by the width of the character in the
position unit: 1 in code points, its UTF-8 length in bytes.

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
  format carries both immediates, which is an ISA change ([Bytecode](../../../spec/bytecode/README.md)).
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

In the `Bytes` unit over UTF-8 nothing is converted. Otherwise a parse converts an offset with a **code-point
index**: for each block of 64 bytes of the input, the number of code points before the block (4 bytes), and a bit
that says whether the block is all ASCII and one whether it holds invalid UTF-8. The position of offset `o` is the
count of its block plus:

- `o` minus the block's start, in an ASCII block;
- the number of bytes in `[start, o)` that are not continuation bytes (0x80–0xBF), in a block of valid UTF-8,
  counted a word at a time; a character whose lead byte lies in the previous block counts there;
- in a block with invalid UTF-8, the code points that decoding finds from the block's first character boundary,
  which the index records for such a block, to `o`; decoding counts each invalid byte as one.

The index is built on demand, up to the highest offset converted so far, by one scan that classifies eight bytes at
a time. A recognition that reports no error converts nothing and builds nothing. A parse that builds a tree builds the
index once, interleaved with the parse. It takes about 1/16 of a byte per byte of input, against 4–8 bytes per
character today. For a JavaScript string the index counts UTF-16 units instead of bytes: a low surrogate that
follows a high one is the continuation unit.

Where conversions happen:

- **Nodes.** A node's `Start` and `End` are converted when the node is built and stored in the position unit, so a
  node needs no reference to the input, and the node representation (record 084) does not change. A node's end is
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

### Limits

- **Input.** In the `Bytes` unit the check stays O(1). In code points, an input of at most `Input` bytes has at
  most `Input` code points, so it passes without counting; a longer one is counted, as today. Offsets are `int32`
  like positions, so an input whose encoding is longer than 2^31−1 units cannot be held, even if it has fewer code
  points (Open Question 1).
- **Default compute budget.** The default budget is `max(2^20, 1024 n)` for an input of `n` units. In code points the
  parser does not count `n` before the parse. An input of `L` bytes has between ⌈L/4⌉ and `L` code points, so the
  parse starts with the budget of ⌈L/4⌉, a lower bound of the exact one, as the threshold of its next check. When the
  units pass it, the parser counts `n` once, sets the exact budget and continues; a report of the resolved limit
  counts it too. The decision and `LimitError` are those of the exact budget. A parse counts only once it has
  spent more than 256 units per byte of its input.
- **Memory.** The decoded input and its offset table are no longer counted; the code-point index and, for a reader,
  the window and the copied texts are. [Memory Limit](../../../spec/runtime/parsing.md#memory-limit) already lets
  counts depend on the backend, the unit and the artifact, so the limit's contract stays; its list of counted storage
  changes.

### Documents

A Document keeps its text as UTF-8 chunks (Go and the engines; TypeScript keeps chunks of its input kind) with a
code-point index per chunk, instead of a code-point array beside string chunks (R060). Edits take positions in the
unit and convert them to offsets through the chunk index. Memo entries, examined ends and run records hold offsets,
and the shift of an edit applies to offsets; the relative positions of reused values (record 082) are positions in
the unit and shift by the edit's difference in the unit, which the edit knows from the removed range and the
replacement. Reparse bounds, reuse and units do not change.

### Reader Input for Ordinary Parses

`ParseReader(r io.Reader, opts...)` (and the reader forms of `Recognize` and `ParseValue`; names in Open Question 5)
parse the input that `r` yields until `io.EOF`, with the result of a parse of the whole input as a string. A reader
error other than `io.EOF` ends the parse with that error, as in a stream. The parse reads chunks into a window as
reads demand them, and never asks for input beyond what the decision needs, as a stream does.

**Commit sites.** The parser may drop the input below an offset only if no evaluation can read it again. An
evaluation reads input again only after it resets to a mark: the next alternative of a choice, the end of a
repetition or an optional, the end of a lookahead, a recovery, or the growth of left recursion. The compiler marks a
repetition as a commit site when, at the end of each of its iterations, no enclosing expression can reset below the
iteration's start:

- the repetition is in a committed frame: the start rule's top call, or a call at a committed place of a committed
  frame;
- a committed place in a body is one reached through sequence items, captures and groups only, not inside a
  lookahead, `#atomic`, `#recover`, an Operators Rule or a rule on a left-recursion cycle, and not inside a choice
  whose later alternatives could still be evaluated past the choice's start. If the alternative taken fails, the
  later ones are evaluated at the choice's start. When each of them has a dispatch guard that rejects the character
  there (the guard conditions of record 076), that evaluation reads only that character, so the choice does not
  prevent a commit: the parser keeps the character as an anchor. A group or optional likewise does not prevent it
  once the rest of it cannot fail (a suffix of repetitions and optionals);
- no predicate or action of an enclosing expression reads the text of a range that contains the repetition: the
  same rule as [reads after the repetition](../../../spec/runtime/streaming.md#grammar) for streams, used here to
  decide where the parser may drop input instead of to reject the grammar.

A `#stream` repetition is a commit site by its placement rules. The analysis is a static fact of the grammar,
reported with the grammar's other analyses (`sxir check`), so a user sees whether a parse from a reader keeps its
input bounded. A call carries whether its frame is committed only at the few call sites at committed places; other
calls are not committed and pay nothing.

**Watermark.** At the end of each iteration of a commit site in a committed frame, the parser sets the watermark to
the offset there. It drops the window below it, except the byte before it, which `^` reads, and except the
**anchors**: the starts of the committed frames and of the expressions on the path from each to its commit site,
which nodes built after the drop still convert, and the first characters of the guarded choices on those paths. The
parser records an anchor's offset, position and, for a choice, character when it enters the expression in a committed
frame, so their number is bounded by the depth of the path, not by the input. It also drops
the memo entries and skip records below the watermark, as a stream prunes its memo, and resolves the lines and
columns of recovered errors below it from its running line and column.

**Text.** A string node's text cannot reference the window, which the parse drops. The parser copies each text into a
text arena of the parse: fixed chunks that the tree references and that are never moved, so a text does not keep a
dropped chunk of the input alive. Text that actions copy is counted as it is today.

**What it bounds.** The window holds the input from the last commit point to the furthest offset read, plus the
anchors. The tree, the typed values and recovered errors are the parse's result and grow with the input, as in a
parse of a string; a recognition, a typed parse with small values, or a parse that keeps few nodes stays within the
window.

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
- **Engines.** The VM already returns from a Flow body at each call (the body's run yields the call and resumes with
  its result); the stream core makes the calls themselves frames of an explicit stack, so that a read can suspend the
  parse at any depth. The closure engine runs streams on the VM's stack in the same way or keeps the pull form only
  (Open Question 4).

**Elements and messages.** A stream delivers one of:

- **Elements** of the start rule's `#stream` repetition, as today: one parse, positions from the start of the
  connection, one compute limit for the whole stream (the adaptive default rises with the input).
- **Messages**: the parse of a rule as a prefix (`ParsePrefix`'s contract), repeated. Each message is a parse of its
  own from offset 0 of its first byte: its positions, units, limits and errors are those of a prefix parse of that
  rule on the input from there. When it succeeds, the core delivers its value with its consumed length, drops its
  input and starts the next message at the consumed end. A message stream ends cleanly when the input ends at a
  message boundary. A syntax error or an interruption ends the stream. Per-message limits bound the work and memory
  that one peer's message can cause, and the 2^31−1 limit applies per message, not per connection.

A message whose rule can end in a repetition or an optional needs the character after it to know that it ended, as a
stream element does ([Delivery and Finality](../../../spec/runtime/streaming.md#delivery-and-finality)). In a
request-response protocol that character comes only after the reply, so such a rule would wait forever. The checker
can tell whether a rule's end depends on the input after it (Open Question 3).

**Contexts, timeouts and back-pressure.** A feed runs synchronously and returns before the caller reads more, so the
caller's reading is the back-pressure. A feed observes the stream's context and the per-feed context before it
resumes the parse, and at the checks of the parse, as a feed in TypeScript does. Idle timeouts belong to the caller's
connection, since no parse runs between feeds. `Memory` bounds the window, so a peer that sends an element or message
that never ends fails the stream with `LimitMemory`, or with `LimitInput` at the input limit.

**One API family.** `ParseStream(r, emit)` becomes a loop that reads from `r` and feeds the core, and `Iterate`'s
`Next` reads and feeds until one element is delivered, without a coroutine. Messages get the same pull form over a
reader and the push form. The proposed shapes are in Open Question 5.

### Backends and the Bytes Unit

The in-place read is the one read path of both units, so the `Bytes` unit gets the printed fast path that it lacks
today. Code points differ from bytes only in the width that the multi-byte path counts and in conversion.

## Specification Changes

- [Limits](../../../spec/runtime/parsing.md#limits): the longest input, per Open Question 1. The default budget's
  value does not change; a sentence states that it is the budget of the exact count however a parser obtains it.
- [Memory Limit](../../../spec/runtime/parsing.md#memory-limit): the list of counted storage names the code-point
  index, a reader's window and its text arena instead of the decoded input.
- [Time and Memory](../../../spec/runtime/parsing.md#time-and-memory): input preparation becomes the building of the
  code-point index and the reading of a reader into its window, still free of units and bounded by `Input`.
- A new section of [Parsing](../../../spec/runtime/parsing.md) for reader input: the entry points, equality with the
  parse of the whole input, reader errors, and that commit sites change memory only.
- [Streaming](../../../spec/runtime/streaming.md): the push form, need-more and the end of input, message streams,
  and `ParseStream` and `Iterate` as forms of the same stream.
- [Bytecode](../../../spec/bytecode/README.md): the advance with two lengths, and the ISA and library protocol
  versions.
- [Generated Parsers](../../../spec/runtime/generated-parsers.md): the reader and push entry points of generated Go
  and TypeScript.

## Expected Results

Deterministic effects:

- Batch parses in code points allocate no input buffer and no offset table: 4 bytes per character less for a
  recognition and 8 for a parse with text, plus the index at 1/16 byte per byte where positions are reported.
  `alloc-bytes` falls by about that on every workload in code points.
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

Gate: no row slower beyond the A/A noise, and `Recognize` and `Parse` in code points faster on JSON and CSV. A failed
gate stops the record at step 0, and the result is recorded here.

**Engines:** `BenchmarkParse` with `JSON/closure/codepoints`, `JSON/bytecode/codepoints`,
`JSON/iterative/codepoints`, `CSV/bytecode/codepoints`, `CSV/bytecode/bytes`; `BenchmarkRecognize` with
`JSON/bytecode`, `CSV/bytecode`; `BenchmarkStream` with `bytecode`, `generated`, and the control `encoding_csv`.

**TypeScript:** `BenchmarkTSParse/<workload>` of the bench repository's `cmd/timed -parts ts`, entries `parse` and
`recognize`, for JSON, CSV, XML and `JSON_CJK`.

**Documents:** `BenchmarkDocumentEdit` with `Minilang/length-changing/generated`, `Minilang/same-length/generated`
and `CSV/length-changing/generated`, and `BenchmarkIncremental` with `bytecode/document` and `generated/document`.

**Reader input and streams:** new rows `BenchmarkParseReader/{JSON,CSV}/generated` and
`BenchmarkRecognizeReader/{JSON,CSV}/generated` against the string rows of the same workload, and a new metric
`reader-window-bytes <workload>`: the largest window of a reader parse, which must stay within a constant of the
largest element for CSV and JSON.

**Deterministic metrics, every step:** `units <workload> <route>` (exact, unchanged), `alloc-bytes` and `allocs`
(the changes above), `doubling-allocs`, and `size <parser> go-source` for the printed reads and the resumable bodies.

## Implementation Sequence

1. **Step 0: printed in-place reads in generated Go**, batch parses in both units, with the code-point index,
   conversions and the lazy default budget; libgo and the Go printers; G110, G115 and R080 removed from generated Go.
   Measured by the gate above before step 2.
2. **Engines and bytecode**: one byte window, the advance with two lengths (ISA and protocol versions), stream reads
   in blocks.
3. **TypeScript**: in-place reads of strings and `Uint8Array`s.
4. **Documents** on every backend: UTF-8 chunks with chunk indexes.
5. **Reader input**: the commit-site analysis and its report, anchors, the watermark, the text arena, the memo floor;
   engine first, then generated Go and TypeScript.
6. **Push streams**: the stream core in the engine and the VM, resumable bodies in generated Go, message streams in
   every backend, `ParseStream` and `Iterate` rebuilt on the core.
7. **Specification, guides and the optimization catalog** with each step; G110, G115 and R080 retired from the
   registry once no backend has them.

Each step is complete on its own: steps 1–4 change no public API.

## Testing

- **Equality with today.** A differential test parses the corpus of `testdata/grammars` and the benchmark workloads,
  on ASCII, multi-byte, invalid UTF-8 (lone continuation bytes, truncated sequences, overlong forms, surrogate
  encodings), and in TypeScript lone surrogates, in both units and on every backend, against the parse of the
  current release: outcome, values, ranges, texts, errors with lines and columns, expectations, units, and limit
  decisions at a range of limits.
- **Units.** Mutants that count the offset difference instead of the characters in each bulk-counting site (fused
  scans, trivia skips, run and scan-site records, fixed literals) must fail the exact unit test on a multi-byte input.
- **Index.** Unit tests of the conversion across block boundaries, characters split by a block boundary, invalid
  bytes, and against a brute-force count at every offset of fuzzed inputs.
- **Default budget.** A test that the lazy count gives the decision and `LimitError` of the exact budget, with
  inputs whose units straddle the lower bound.
- **Reader input.** For each grammar and input, a reader parse with every chunking (one byte, random, whole) returns
  what the string parse returns; mutants that drop one byte too many at a commit, or skip an anchor, must fail it. A
  test reports the commit sites of every corpus grammar and checks `reader-window-bytes` against its bound.
- **Push streams.** For each chunking, the elements, messages, errors and units equal the one-chunk parse; a
  goroutine count before and after feeds shows none held; feeds of one byte at a time keep the total work linear
  (the doubling ratio of units and of time per byte).
- **Documents.** The existing Document suites in both units, with multi-byte edits at chunk seams.

## Alternatives Considered

- **The ASCII view.** Read an all-ASCII input as bytes and decode any other input as today. It needs a scan to know
  that the input is all ASCII, one character outside ASCII turns it off, and every printed read needs two paths. It
  was prototyped and rejected (optimization log 167). Reading in place covers every input with one path.
- **Keep the decoded buffer, drop only the count.** The buffer is the larger cost in memory, and a reader or stream
  could still not read in place.
- **Positions in both units at once.** Keep a code-point counter beside the offset on every advance, in marks and in
  memo entries. It needs no index, but costs every read, every mark and 4 bytes per memo entry, to save conversions
  that only reported positions need.
- **Nodes that store offsets and convert on read.** A node would need a reference to the input's index, which costs
  every node a field and keeps the input alive with the tree.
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

## Open Questions

These change the specification or the public API. Each lists the options and a recommendation.

1. **Encodings longer than 2^31−1 units.** Offsets are `int32`, as positions are. An input in code points with at most
   2^31−1 code points but more than 2^31−1 bytes (or UTF-16 units) passes the input limit today.
   - (a) The longest input of any parse is 2^31−1 units of its position unit *and* of its encoding. A longer encoding
     fails with `LimitInput`, `Limit` 2^31−1 and `Requested` its length in the encoding, and the message names the
     encoding.
   - (b) Offsets become 64-bit. Memo entries grow by 16 bytes, which reverses the reason for 32-bit positions.
   - (c) Offsets relative to a base per window, 32-bit, with a 64-bit base. Every read adds the base.
   - **Recommended: (a).** It keeps one contract for every parse and backend, costs nothing per read, and affects only
     inputs over 2 GiB of non-ASCII text, which the input limit nearly excludes already.
2. **Readers longer than 2^31−1 units.** A reader parse returns one tree whose positions are `int32`, so it inherits
   the input limit; a multi-gigabyte input cannot be one reader parse.
   - (a) Keep the limit per parse; inputs longer than it are processed as messages (one parse per record or document)
     or as a `#stream` within the limit.
   - (b) 64-bit positions for reader parses and their nodes.
   - **Recommended: (a).** A tree over more than 2 GiB of input is not a workload the release targets, and message
     streams have no limit per connection.
3. **A message rule whose end needs the next character.**
   - (a) The checker reports it as a warning when the rule is used for messages (`sxir check` and the generator),
     and the stream waits for the next character or the end, as elements do.
   - (b) Reject such a rule for message streams.
   - (c) Document it only.
   - **Recommended: (a).** The wait is the PEG semantics and is correct for pipelined protocols, but a silent wait in a
     request-response protocol is a defect that a static warning catches.
4. **The closure engine's push streams.** The closure engine runs rule bodies as Go closures.
   - (a) Push streams on the engine run on the VM's explicit stack, whatever backend the parser selects.
   - (b) The closure engine gets its own resumable form.
   - **Recommended: (a).** The engines must agree by contract, and one resumable engine is enough; the closure engine
     keeps batch and pull forms.
5. **API names and shapes.**
   - Reader input: (a) `ParseReader`, `RecognizeReader` and `ParseValueReader` beside the string forms, or (b) one
     input type accepted by `Parse` (a string or a reader). **Recommended: (a)**, as `ParseStream` beside `Parse`, with
     no interface value in the string path.
   - Push stream: (a) `NewStream(opts...) (*Stream, error)` and `(*Stream).Feed(chunk []byte, final bool)
     StreamResult` with `Elements`, `State` (`StreamWaiting`, `StreamDone`, `StreamFailed`) and `Err`, the shape of
     TypeScript's `feed`; or (b) an `io.Writer` with an emit callback. **Recommended: (a)**: one shape on both hosts,
     and need-more is a state, which `Write` cannot return.
   - Messages: (a) `NewMessageStream(rule, opts...)` and `Messages(r io.Reader, rule, opts...)` (pull), delivering
     values with their consumed length; or (b) an option of `NewStream`. **Recommended: (a)**: the result type differs
     (a value per message and its length), so one constructor per form.
   - Per-feed contexts: (a) `FeedContext(ctx, chunk, final)` beside `Feed`; or (b) the stream's context only.
     **Recommended: (a)**: a server bounds each feed by its request.
6. **Retiring G110, G115 and R080.** Their mechanisms have nothing to act on once every backend reads in place.
   - (a) Remove them and their reference controls with the step that makes them inactive, and supersede logs 165
     and 167. (b) Keep them for an input kind that still decodes. **Recommended: (a)**: no input kind decodes.

## Limitations

- The estimate of step 0 rests on a profile on another machine; the gate measures it before the rest proceeds.
- Commit sites cover the common shapes (a list of records or statements at the top). A grammar whose top level is one
  large nested value keeps its input in a reader parse, which the report shows.
- A reader parse that builds a full tree still holds memory in proportion to its input through the tree; reader
  input bounds only the input, the memo and the records.
