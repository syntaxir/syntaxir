# 100. Lazy Positions

<!-- former-mechanism R210: Positions of an input in code points convert through an index whose blocks are built when a conversion needs them, in constant time each, so nothing builds ahead -->

- **Status**: Accepted
- **Author**: @ornew
- **Date**: 2026-12-14

## Summary

A parse that reads its input in place ([record 088](088-utf8-input-in-place.md)) holds offsets in the input's
encoding and converts an offset to a position in the position unit where a position is reported. In code points the
generated Go parsers convert both ends of every node and match cell when they build it, and the range of every typed
struct when its rule ends. The conversion counts characters from a block start or from the last conversion, and looks
ahead for the next run of ASCII bytes. In CPU profiles of the generated Go parsers it takes 9 to 18% of the samples of
a typed `ParseValue` on JSON, XML and CSV, and a parse in code points retires 10 to 20% more instructions than the same
parse in bytes.

This record makes positions lazy in two ways:

1. **A constant-time index.** The index keeps, for each block of 64 offsets, the count of characters before the block
   and a 64-bit mask of the offsets where a character starts. A conversion is two loads, a mask, a population count and
   an add. Nothing scans the input at a conversion.
2. **Offsets until publication.** A range stays in offsets while the parse holds it in its own storage: match cells,
   sequence nodes, action contexts, marks and memo entries. It is converted once, when it is **published**: written
   into a value or error that the caller reads, read by an action, or emitted to an observer. A range that is never
   published is never converted.

Nothing observable changes: positions, lines and columns, texts, errors, compute units and limit decisions stay as
they are on every backend and setting. The index takes 12 bytes per block of 64 offsets instead of 5. `Memory` still
counts the blocks that the parse takes into use, and only the blocks that the parse's own conversions need, so an
observer does not change the count.

The nodes of a Node tree are published objects, and they are converted when they are built, through the
constant-time index (Decision 1). This is estimated to cost about 1.5% of the instructions of a JSON parse. A pass over
the result before it returns, or a handle that carries the index, would save the conversions of nodes that the result
does not keep, but each needs a mechanism of its own.

## Motivation

### Where Generated Go Converts Today

The Go runtime library (`pkg/runtime/libgo`) converts through the parser's position method. The method returns the
offset itself when the offset lies in the run of ASCII bytes after the last conversion, or in the ASCII prefix of
the input. Otherwise it converts through the index of record 088, the chunks of a Document, or the marks of a stream
window. It then scans ahead, up to 256 bytes, for the next run of ASCII bytes. The index counts the lead bytes from
its cursor or from the block's start, a word at a time. It builds its blocks on demand and decodes every block that
is not all ASCII one character at a time.

A parse converts at these places:

- **Node trees.** Each terminal and branch node, both ends, when it is built.
- **Typed values.** Each match cell (`TMatch`) and sequence node (`TSeq`) of an ordinary parse, both ends, when it is
  built. Each struct, when its rule ends, from the rule's range. Each recovered error value.
- **Actions.** The range of an action's rule, on its first read in the action (already lazy).
- **Errors.** The position, line and column of a syntax error when it is made, and the position of a
  missing-token limit error.
- **Traces.** Each event's positions when it is emitted, in an observed parse only.
- **Hot thresholds.** The walks of skip runs and scan sites compare the characters they walked with their threshold
  `T`, by converting the start and the current offset.

### Measurements

CPU profiles of the generated JSON, CSV and XML parsers (300 parses each, Go 1.27, garbage collection on). The table
gives the share of all samples under the out-of-line part of the position method, which the inlined test of the ASCII
run calls when the offset lies outside the run:

| Workload | `ParseValue` | `Parse` |
|:--|--:|--:|
| JSON (262,220 bytes, 255,295 characters) | 8.9% | 3.4% |
| CSV (211,425 bytes, 194,097 characters) | 17.9% | 3.0% |
| XML (262,163 bytes, 255,426 characters) | 10.5% | 6.0% |

In `ParseValue` the callers are the typed action context's range, match cells and sequence nodes, each between a sixth
and a half of the samples. Under the method, 55 to 60% is the index and 40 to 45% the look-ahead for ASCII runs. The
index's share is mostly the lead-byte count and the build of its blocks. In `Parse` the share is lower because node
building and garbage collection take more of the samples. The shares are of all goroutines, garbage collection
included; of the parsing goroutine's samples they are higher.

Instructions retired per input byte, from 20 parses less none in a fresh process (`/usr/bin/time -l`), as a mean of
two runs:

| Workload | `Parse`, code points | `Parse`, bytes | Difference | `ParseValue` | `Recognize` |
|:--|--:|--:|--:|--:|--:|
| JSON | 504.0 | 453.9 | −9.9% | 350.2 | 189.1 |
| CSV | 314.6 | 252.8 | −19.6% | 270.1 | 99.5 |
| XML | 540.8 | 486.2 | −10.1% | 369.8 | 229.4 |

In the `Bytes` unit nothing is converted. Because the in-place read is the same in both units, the difference is
mostly the work of conversion.

### What Makes a Conversion Cost

None of the benchmark inputs is all ASCII. The JSON input has a multi-byte character every 69 bytes, and 42% of its
blocks of 64 bytes hold one. The CSV input has one every 22 bytes, in 85% of its blocks. Each such block is built by
decoding one character at a time. Each conversion past the end of the ASCII
run takes the slow path: a lead-byte count of up to 64 bytes, then a look-ahead of up to 256 bytes. Nodes and cells
are a few bytes apart, so the counts and look-aheads of successive conversions overlap. The cost comes from how a
conversion runs, not from how many there are.

### An Isolated Measurement

A scratch test of the Go library converts the offsets that a parse would convert, without the parse. The offsets are
both ends of every value and member of the JSON input, and of every field and record of the CSV input, in the order
a parse builds them (children before their parent). It runs them through today's conversion (the parser's inlined
method with its index, prefix, cursor and look-ahead) and through a prototype of the index below. Each variant
converts the same offsets 200 times, each time with a fresh index. The figures are instructions retired by the
process, less those of a loop that only reads the offsets, per parse. All conversions agree.

| Input | Conversions | Today | Constant-time index | Of which build |
|:--|--:|--:|--:|--:|
| JSON | 104,846 | 9.88 M (94 per conversion, 37.7 per byte) | 3.66 M (14.0 per byte) | 1.67 M (6.4 per byte) |
| CSV | 75,076 | 9.99 M (133 per conversion, 47.3 per byte) | 2.87 M (13.6 per byte) | 1.44 M (6.8 per byte) |

A conversion through the prototype takes about 19 instructions, against 94 to 133 today. The prototype builds its
masks with a multiply per word and was not tuned. A build that classifies a word with the shifts and masks of today's
lead-byte count, and keeps whole blocks of ASCII as one comparison, is estimated at about 1.5 instructions per byte.
That figure is unmeasured: no tuned build exists yet, and step 1 measures it.

## Goals

- A parse in code points retires as few instructions more than the same parse in bytes as the conversions allow.
- Every observable result stays as it is: values with their ranges, `.Start` and `.End` in actions, texts, syntax
  errors with their lines, columns and expectations, compute units, limit decisions with their `LimitError` fields,
  traces and profiles, in both position units, on every backend and setting.
- A conversion takes constant time, whatever offsets were converted before it.
- A value's range is converted only when it is published, and once for each time it is written there.
- One rule for every backend. The generated Go parsers, the engines and generated TypeScript differ only in the
  encoding that offsets count.

## Non-Goals

- Changing what a position is, or adding a position unit.
- Changing the Documents' relative positions ([record 082](082-relative-positions-of-reused-values.md)). A Document
  value keeps its range in the position unit, as below.
- The representation of nodes ([record 091](091-node-value-representation.md)) and the API of `value.Node`
  (Decision 1).

## Design

### Terms

Record 088 defines **offsets** and **positions**. In this record, a range is **published** when it is written where
code outside the parser's own storage reads it. That is:

- a node of a Node tree;
- a typed value: a struct's `Span`, a string node that the result holds, or the range of a list or tuple element;
- a syntax error, a recovered error value, or a `LimitError` field;
- a trace or observation event;
- a stream element when the stream delivers it;
- a value that an action reads with `.Start` or `.End`.

Until then the parser holds the range in offsets.

### The Index

For each block `b` of 64 offsets, the offsets `64b` to `64b + 63`, the index keeps:

- `count`: the number of positions before the block, in the low 31 bits of a 32-bit word. Record 088 (Decision 2) limits
  every input to 2^31−1 units of its position unit and of its encoding, so the count fits, including the byte unit over
  a JavaScript string, where a position can reach three times the unit count. The top bit is the block's **invalid**
  flag, which the validity test of a text reads (record 088, Text);
- `starts`: a 64-bit mask with bit `i` set when a character starts at offset `64b + i`.

The position of offset `o` in block `b = o / 64` is `count[b]` without its flag, plus the population count of
`starts[b] & (2^(o mod 64) − 1)`. The end of the input, offset `n`, lies in block `n / 64`, which is built like any
other with no bits past the input. When `n` is a multiple of 64 that block holds no input: the index then has one
block more than the input fills, an empty one whose count is the total, built and counted only when a conversion
needs the end. An offset inside a multi-byte character, which no
parse publishes, gets the position after that character, as the lead-byte count gives it today.

**Characters, as decoding counts them.** Record 088 defines the position of an offset as the number of characters
that decoding from the start of the input finds before it. In UTF-8, decoding takes a well-formed sequence as one
character, and any byte at which no well-formed sequence starts as one character of its own, and then goes on at the
next byte. This is Go's `utf8.DecodeRuneInString`, which returns a length of 1 for an invalid byte. A sequence is well
formed when it is the shortest form of a scalar value: no lone continuation byte (0x80–0xBF), no overlong form (0xC0,
0xC1, 0xE0 followed by 0x80–0x9F, 0xF0 followed by 0x80–0x8F), no encoded surrogate (0xED followed by 0xA0–0xBF), no
value above U+10FFFF (0xF4 followed by 0x90–0xBF, or 0xF5–0xFF), and no sequence cut short by a byte that is not a
continuation byte or by the end of the input. Each byte of such an ill-formed run is a character, so a three-byte
encoded surrogate is three characters and a truncated four-byte sequence at the end of the input is as many
characters as it has bytes.

**The carry.** A character starts in exactly one block. A well-formed sequence that starts in block `b` can end in
block `b + 1`; its last one to three bytes are continuation bytes at the start of `b + 1`, which have no bits in
`starts[b + 1]`, and `count[b + 1]` includes the character. The build keeps the first character boundary at or after
the end of the blocks built (`next`, as today), so the **carry** of block `b + 1` is `next − 64(b + 1)`, 0 to 3. An
ill-formed byte advances decoding by one byte, so only a well-formed character carries, and the carried bytes are
always continuation bytes.

**The validity test of a block.** A block is **valid** when every character that starts in it is well formed. The
build finds that and the mask together, in the Go library as follows:

- A block that takes no carry is first read eight bytes at a time for a byte that is not ASCII. If there is none, the
  block is valid and every offset in it starts a character.
- Any other block is walked from its carry to its end, one step for each character that is not ASCII. Its mask starts
  with a bit at every offset from the carry on. The walk skips ASCII a word at a time, finds the size of each other
  character as decoding takes it, and clears the bits of the bytes after the character's first. A character at the end
  of the block is read whole, up to three bytes into the next block, and leaves its carry there.
- A byte that starts no well-formed sequence has size 1. It keeps its bit, the walk goes on at the next byte, and the
  block's flag is set: the block is **invalid**. So an orphan continuation byte, an overlong lead, the lead of an
  encoded surrogate or of a value above U+10FFFF, and each of their following bytes get a bit each. A sequence cut
  short by the next block's bytes is decided by those bytes, and one cut short by the end of the input gets one bit
  per byte.

A build can therefore read a byte more than once. A block without a carry that is not all ASCII is walked after the
first read has met its first byte that is not ASCII, and the walk loads the eight bytes after each such character anew, so in
dense text its loads overlap.

The size of a sequence of two bytes, and of one of three whose lead is not 0xE0 or 0xED, follows from the lead and the
top bits of the bytes after it. The decoder answers the other leads, whose second byte has a range of its own (0xE0,
0xED and those of four bytes), every byte that starts no well-formed sequence, and the last two bytes of the input.

Either way the mask records exactly what decoding counts, and the conversion stays two loads, a mask and a population
count. In a valid block the mask equals the decoded one, which the tests check (Testing).

**Over JavaScript strings.** The input is UTF-16 units, so a block is 64 units. Each 64-bit mask is two 32-bit words
in a `Uint32Array`, the words of block `b` at `2b` and `2b + 1`, and the counts are a `Uint32Array` with the flag in
the top bit. JavaScript has no population count of 64 bits, so a conversion counts the low word whole and the high
word masked when `o mod 64` is at least 32, or the low word masked otherwise, each with the shifts and masks of a
32-bit count.

- In code points, a unit starts a character unless it is the low half of a surrogate pair. A lone surrogate is a
  character and sets the block's invalid flag. A pair split by the block's end carries 1 into the next block.
- In bytes, a unit is worth 1, 2 or 3 positions, and a surrogate pair 4. The index keeps a second mask, so that bit
  `i` of the first mask is the low bit of unit `i`'s worth and bit `i` of the second its high bit. A pair splits its
  4 as 2 and 2 (the second mask only), and no offset inside a pair is ever converted. The position is
  `count[b] + popcount(m1 & low) + 2 · popcount(m2 & low)`. A lone surrogate is worth 3, the bytes of U+FFFD, as
  record 088 gives it.

A `Uint8Array` input takes the UTF-8 index above, in the same `Uint32Array` layout.

**Inverse.** A position converts back to an offset by a binary search of the counts, which are sorted, and then a
search in the block. With one mask the search in the block is a select of the `k`-th set bit, a word at a time. With
the two masks of the byte unit over a string, where a unit is worth 1 to 3, it is a binary search of the offsets of
the block on `popcount(m1 & low) + 2 · popcount(m2 & low)`, which grows with the offset, in six steps. This lookup is
O(log(n/64)). The trace source
and the text of a range given in positions use it. Edits of a Document convert through the chunk index instead
(Documents).

**Build.** The index is built on demand, block by block from the start of the input, through the block of the offset
that a conversion needs and no further. A block is built only when it is decided: its 64 offsets and the up to three
continuation bytes that its last character announces are loaded, or the input has ended. A string input is always
loaded whole; a stream or a reader parse can hold an undecided tail (Streams). ASCII is classified eight bytes (or
four units) at a time, and every other character costs a step of its own (the validity test above). A recognition
builds only for the conversions it makes: a syntax error, and the hot thresholds of skip runs and scan sites. In the
`Bytes` unit over UTF-8 there is no index.

**Cost bound.** A conversion is O(1): a test of its block against the counted bound (Memory), two loads, a mask, a
population count and an add. It does not depend on the conversions before it or on the bytes around it. Building is
O(1) per byte, once per parse. Its worst case is input without ASCII. There each character costs a load of eight bytes
and its size, so a block of 64 bytes takes up to 22 steps for characters of three bytes, 32 for those of two, and 16
for those of four, each of the last with a call of the decoder. A block of ill-formed bytes takes the most, 64 steps
with a call each.

**What it replaces.** The scan that finds the ASCII run after the last conversion, its look-ahead, and the counting of
lead bytes at each conversion go with the scanning index. A run of offsets stays, found in the mask without reading
the input (What stays inlined). The ASCII prefix (R200) is a test of the offset against one bound before the two
loads. That bound is the end of the blocks under the **counted** bound (Memory) that are all ASCII from the start, so
only the parse's own conversions extend it, never a block that only an observer built. A conversion below it is below
the counted bound, so it changes no count.

**What stays inlined.** The whole conversion costs 115 against Go's inlining budget of 80, so it cannot be inlined.
`Parser.At` and `Parser.position` inline a test of one run of offsets, each of which is its position plus the same
shift, and call the conversion for any other offset. The run starts as the ASCII prefix. With R220, a conversion past
its end takes the starts next to the offset that follow one another with no gap, from the mask of the block it has
loaded, with two counts of zero bits and no scan of the input. It extends the run to the last of them if the shift is
the same, and moves the run there otherwise. The run lies in counted blocks, so a conversion that it answers changes
no count. An observer's conversion does not move it, and one behind it leaves it in place.

**Build-ahead (R210), retired, and the cursor (R220), proposed for removal.** R210 built 64 blocks past the one that a
conversion needs, so that the scanning index entered its build once per 64 blocks. Under this record the build is
constant time per block and is entered only when a conversion passes the last block built, about once per 64 bytes at
a parse's frontier, and a block built ahead is storage that no conversion has needed yet. R220 saves the count of the
bytes between two nearby conversions, which the constant-time conversion no longer has. Record 080 removes an
optimization with the standing measurement that shows another mechanism supersedes it. Step 1 therefore measures the
constant-time index with the inline run of R220 and without it, in instructions per byte and in the timed window. The
run is removed if it shows no gain beyond the noise, and otherwise stays as an optimization with its reference
control, as R200 does. The new index has no build-ahead, so the reference control of R210 selected nothing and is gone
with it. The scanning index built 64 blocks ahead, so the comparison with it covers R210. If the call per
block shows, the first remedy is a cheaper entry to the build.

### Memory

[Memory Limit](../../../spec/runtime/parsing.md#memory-limit) counts the storage that a parse takes into use, the index
that converts offsets to positions among it. This record keeps that rule: the count of the index is the size of the
blocks built.

**Size of a block.**

| Input | Unit | Bytes per block of 64 offsets | Bytes per offset |
|:--|:--|--:|--:|
| UTF-8 (Go, engines, a TypeScript `Uint8Array`) | Code points | 12: a 4-byte count and an 8-byte mask | 0.19 |
| UTF-8 | Bytes | none: there is no index | 0 |
| JavaScript string | Code points | 12: a count and two 32-bit words of the mask | 0.19 |
| JavaScript string | Bytes | 20: a count and two masks of two 32-bit words each | 0.31 |

An offset is a byte in UTF-8 and a UTF-16 unit in a JavaScript string. So the count of the same text differs
between a UTF-8 input and a string: a text of mostly ASCII has about as many units as bytes, and a text of CJK
characters has three bytes per unit. Every count of offsets already differs this way, and Memory Limit lets counts
depend on the backend and the unit.

**Which blocks count.** A parse counts the blocks from the start of the input through the highest block that a
conversion **of the parse itself** has needed. Every use of the index that is not an observer's is such a
conversion and raises the counted bound:

- converting the range of a value, an action's read (`.Start`, `.End`, `len`), an error, `Consumed`, or a hot
  threshold;
- the validity test of a text, which reads the blocks' invalid flags through the end of the text, so an action's
  `text` of a frontier cell builds and counts the blocks it reads, as the reference build's conversion of that cell
  at its build does;
- the offset in the decoded input of an input offset, which the text of a range that holds invalid bytes takes, and
  which reads a block's flag and its first character boundary (step 1);
- the inverse lookup, from a position to an offset, which builds through the block of the offset it finds.

Without an observer those are exactly the blocks built, since the build goes no further (Build), so the count is the
storage taken into use and nothing else. It is counted from the start of the parse, block 0 included, and it grows only
when a conversion passes the last block counted, which is the build's own slow path. No conversion within the built
blocks stores anything, and a parse without a `Memory` limit does no more work than the build.

**Observers.** A trace or observation event converts its positions when it is emitted. The parse's own conversions
lie at or behind its position, but an event at a call's entry converts the current offset, which can lie in a block
that no conversion of the parse has needed yet. Building that block for the event would change the count at the
checks that follow, so an observed parse could fail a `Memory` limit that the same parse passes unobserved. The index
therefore keeps two bounds: the blocks built, and the blocks counted. A conversion of the parse tests its block
against the counted bound, its one test, as today it tests the blocks built; on the slow path it builds what is
missing and raises the counted bound to its block. A conversion of an observer builds what it needs and leaves the
counted bound alone. Without an observer the two bounds are equal. The blocks that only an observer needed are storage
of the observation, and step 7 extends Memory Limit's list of what is not counted to them. The list excludes trace
and observation output today, which goes to the caller's sink; the blocks are storage built to produce it, which the
list does not name yet.

**What the count depends on.** For a given artifact, input and options it is the same on every run, as Memory Limit
requires, and with or without an observer. Under Decision 1 a Node tree converts at the build. A typed parse converts
at publication, which comes at or after the build that the reference control `sxir_reference_eager_positions`
converts at, so at every check the default counts at most what the reference build counts. The fast tier of record
092 runs only when `Memory` resolves to `Unlimited`, so no count of it is ever observed, and its absence of an index
changes no decision.

**Size against today.** The index took 5 bytes per block, 0.08 bytes per byte, and now takes 12, 0.19: 0.11 bytes per
byte more for each block counted. Today's count also includes up to 64 blocks built ahead of the highest conversion,
which the new count leaves out. So a parse whose conversions reach the end of its input counts 0.11 bytes per byte
more, and a small input, or a parse whose conversions stop well before the end of its input, can count less than
today. The contract does not change, and the release notes state the change.

Documents and streams follow their own rules below.

### Where Ranges Stay Offsets

- **Parser state.** The position, marks, memo keys and ends, expectations' farthest failure, examined ends, records
  of skip runs and scan sites, and growths: offsets, as record 088 made them.
- **Action contexts.** The range of an action's rule: offsets, converted on the first read, as today.
- **Typed match cells and sequence nodes.** A `TMatch` holds its range in offsets from when it is built until it is
  published. A `TSeq` holds its range in offsets; the parse uses it as scratch, and the result never holds it.
  Respans keep offsets.
- **Errors in flight.** The farthest failure and its expectations: offsets until a syntax error is made.

### Where Ranges Are Converted

- **Typed publication.** A string node is published when a cell is first handed to the result
  ([record 090](090-scratch-match-cells.md)). The copy that the result holds converts the cell's range. A respan of
  a cell that has been published converts the new range for the copy, while the cell keeps offsets. A sequence
  node's range is converted when it is written as the range of a published list or tuple element.
- **Typed structs.** A struct is published when its rule builds it. Its `Span` is the rule's range, converted at
  the build and at each respan of a value that the rule made, through the constant-time index. With the setting
  `spanless-values` the struct has no `Span`, and the range-demand analysis converts only the ranges that an action
  can read.
- **Node trees.** A node is converted when it is built, as today, through the constant-time index (Decision 1).
- **Actions.** `.Start` and `.End` of the rule's range and of a value read in an action convert what they read, once
  per context or value. `len` of a range or a node in code points is the difference of its two converted ends, so it
  converts both; in bytes it is the difference of the offsets. `text` reads offsets and converts nothing. A
  conversion counts no units either way.
- **Errors.** A syntax error converts its position, line and column when it is made, and a recovered error value
  when it is built. The table of line starts holds offsets, and a column is the difference of two conversions.
  A `LimitError` reports a rule as its hotspot, which holds no position, and a missing-token limit error converts
  its position when it is made.
- **Traces and observation.** Events convert their positions when they are emitted. Profiles total positions that
  the events report, so they need nothing of their own.
- **Prefix parses.** `Consumed` converts the end; `ConsumedBytes` is the offset.
- **Hot thresholds.** The walks of skip runs and scan sites convert their start and their current offset to compare
  the characters they walked with `T`, through the constant-time index. These are internal reads, not publications,
  and they keep the units of record 088.

### Streams

A stream window drops its input below the commit point. The stream's conversion keeps working there:

- The stream keeps index blocks for its window and the count at its base, as record 088's watermark keeps for a
  reader parse. A conversion below the base is answered by the prefix index below, or by an anchor of the window, or
  ends the parse with the error of invalid bytecode (record 088's run-time floor). This replaces the stream's marks
  and the linear count from the nearest one.
- **The input before the repetition.** The ranges that enclose the streaming repetition begin before it, and their
  nodes are built after commits have dropped that input. Today the stream keeps a copy of that input with a scanning
  index of its own when it is not all ASCII. The copy now keeps a constant-time index of its own, built whole when
  the repetition starts, since the copy is complete then. A conversion of an offset in the copy goes through it, so a
  grammar such as `head items:(item #stream)*` with a multi-byte `head` converts offset 0 after the base has moved.
  Its blocks are counted with the copy for the whole stream.
- **Undecided tails.** The window grows as the parse reads. A block is built only when it is decided (Build): its
  bytes and the continuation bytes its last character announces are loaded, or the input has ended. A conversion of
  an offset in the block after the last decided one counts the characters from that block's start to the offset
  directly: a block's bytes, and those of a character that the stream has not decided. It builds nothing. That block is
  built when a later conversion needs it and it is decided. It is counted from the first conversion that needs it,
  decided or not, so that the count does not depend on the sizes of the reads. A reader parse that keeps its
  input follows the same rule.
- The blocks are those of the input's absolute offsets, so that a block keeps its count and mask when the window
  moves. When the window drops its input below the commit point, it frees the blocks that lie wholly below the new
  base, and keeps the one that holds the base.
- **Memory follows the window.** A stream counts the blocks from the one that holds the unit before its last commit
  point through the highest block that a conversion of the parse has needed, at the sizes of the table above. Every
  commit point is such a conversion. The observer rule above applies. So the count of the index, like the rest of a
  stream's count, bounds its window and not its length, as Memory Limit requires of a stream. The window drops its input
  in larger steps than the commits, so it can hold more blocks than are counted, by the part of the window that a commit
  has passed. The stream's own ASCII prefix follows the loaded input and builds no blocks, so it changes no count: the
  index starts at the block that holds the end of the prefix.
- An element is published when the stream delivers it, and the delivery comes before the commit that drops its
  input. So a typed element's cells convert at the delivery, while the index still covers them, and a Node element
  converts at its build (Decision 1).

A **reader parse** that drops its input at commit points (record 088, `reader-commits`) returns its values only at
its end, after blocks below the watermark are freed. Its match cells and sequence nodes therefore convert when they are
built, as Documents do. Only an ordinary parse of a string, or of a reader that keeps its whole input, keeps them in
offsets until publication. The library chooses this when the parse starts: the parse drops input when its input is
a reader and the artifact has commit sites, which the generator knows (it emits the commit ops only under
`reader-commits` and only for a grammar whose analysis finds commit sites) and prints as a constant of the parser.
A reader alone does not decide it. Each cell constructor tests the choice with one branch, which always goes the same
way in a given parse. Its index follows the
watermark as a stream's follows its window, and is counted the same way.

Under the reference control `sxir_reference_eager_positions` every parse takes the path of a reader parse with
commits: the cell constructors convert at the build whatever the input. The reference build therefore has no reader
path of its own. A reader parse with commits runs the same code with and without the tag, and only string parses and
reader parses that keep their input differ between the two builds.

### Documents

A Document value is built once and reused by later parses, which publish it without rebuilding it. After an edit
shifts it, record 082's shift object places it at its new position. Its range is therefore converted when it is built,
through the chunk index of the text of that parse, and stored in the position unit, as today. Converting it at each
publication instead would convert every reused value again in each parse. That would add work in proportion to the
tree to every reparse, against the bound of
[Documents](../../../spec/runtime/documents.md#bound-of-a-document-parse). It would also need the text of the parse
that built the value, which a later edit replaces.

- The edit shift of record 082 is unchanged: memo entries and records shift by the offset part of the pair, and values
  by the unit part.
- The chunks of a Document keep the index of this record per chunk instead of the sampled offsets they keep today.
  A conversion finds its chunk as today, in O(log c) for c chunks, and then takes the constant-time step. The blocks
  of a chunk start at the chunk's first byte, and a block's count is relative to the chunk's start.
- In code points a Document's chunks hold normalized UTF-8: each invalid byte of the initial text or of an edit is
  stored as the encoding of U+FFFD ([Documents](../../../spec/runtime/documents.md)). A chunk is cut at character
  boundaries. So a chunk's first block carries nothing, no block is invalid, and every mask is the complement of the
  continuation bits, with no decoding path. In bytes there is no index.
- An edit rebuilds the blocks of the chunks that it rewrites, from each chunk's start, whose length the chunk size
  bounds. Chunks that the edit does not touch keep their blocks, since their counts are relative to their starts.
- **Memory.** The blocks of every chunk are built when the chunk is cut, and they are part of the Document's text as
  the chunks and their sampled offsets are today. A chunk of ASCII text has no blocks: each of its offsets is its
  position from the chunk's start. They are counted from the start of every parse with the chunks, 12 bytes per block
  of each chunk with non-ASCII text, in whole 8-byte words, whatever the parse converts. A Document parse converts through the chunks and
  builds no index of its own, so the observer rule has nothing to separate there. The chunks' blocks take about 0.19
  bytes per byte of text, against 4 bytes per 32 code points of sampled offsets today.
- Typed Document cells keep their ranges in the position unit, since their published nodes are write-once and shared
  by earlier results ([record 090](090-scratch-match-cells.md)).

### Backends

- **Generated Go, exact tier.** Everything above.
- **Generated Go, fast tier** ([record 092](092-two-tier-generated-go-parsers.md)). The fast tier keeps `adj`, the
  continuation bytes before its position, to count units, and saves it wherever it saves the position. It bails out
  on invalid UTF-8, so in code points the position of an offset `o` that it has saved is `o − adj` at `o`. When the
  fast tier builds typed values (092 step 4) and nodes (step 6), a value's end is the current offset less `adj`, and
  its start the saved pair at the rule's start. It needs no index and converts nothing. A value whose start the tier
  did not save converts through the index. The publication points are those of the exact tier, so both tiers return
  the same ranges. The fast tier runs only when `Memory` resolves to `Unlimited` (record 092), so no count of its
  index is observed, and a parse under a `Memory` limit always counts as the exact tier does.
- **Engines** (closure, recursive VM, iterative VM). The engines still decode their input into code points
  (record 088, step 3), so their offsets are positions and they convert nothing. When they read in place they take
  this record's index for their input and its rules for their nodes, errors and traces. The bytecode needs no new
  instruction: conversions happen in the library behind the instructions that record 088 lists as passing a position
  into the index (`NEWTERMINAL`, `NEWSEQ`, `MAKEERROR` and the others).
- **Generated TypeScript.** It decodes into code points today (record 088, step 4). When it reads in place, a string
  input uses the code-point or the two-mask byte index above, and a `Uint8Array` the UTF-8 index, all in the
  `Uint32Array` layout of The Index. Its nodes are objects whose `start` and `end` are own properties. They convert
  when they are built, as Go nodes do (Decision 1), and would even under another choice for Go, because a property
  that converts on read would need a reference to the index in every node. Typed values follow the publication
  points of generated Go. Its `Memory` count over a string follows the string's units (Memory).

On every backend the conversion is free of units, the index is counted in `Memory` as above, and the results are
those of the reference parse.

### What Becomes Observable

Nothing that the specification defines changes:

- **Positions.** Every published position is the position of its offset, by the index or by the reference count. The
  differential tests compare every range of every value (Testing).
- **Units.** No event changes. Conversions, the index and its build are input preparation and reporting, which
  [Time and Memory](../../../spec/runtime/parsing.md#time-and-memory) lists as free. The exact unit metrics stay
  identical on every route.
- **Limits.** Compute decisions are unchanged with the units. `Input` is unchanged. `Memory` counts the blocks of the
  index that the parse's own conversions take into use, at the new size, as stated above. An observer no longer
  changes the count, where today the blocks that a trace builds are counted.
- **Errors, traces and profiles.** They are converted at the same events from the same offsets.
- **Concurrency.** A published value holds no reference to the index. Reading it reads plain data, as today.

What changes is the instructions and time of a parse in code points, and the `Memory` count of the index.

### Registry and Reference Controls

Under [record 080](080-optimization-management.md):

| Mechanism | Class | Reason |
|:--|:--|:--|
| Constant-time index | Implementation design | It is the representation of record 088's index. The scanning count is another form of the same component, and it stays only as the oracle of the tests |
| Offsets until publication for typed cells and sequence nodes | Optimization, reference control `sxir_reference_eager_positions` | Separable: converting at the build is correct and is what Documents and reader parses with commits do; under the tag every parse takes that path (Streams). The choice lives in the library that every generated Go parser calls, so no setting can select it at no cost on the default path |
| ASCII prefix (R200) | Optimization, kept only if measured | A test before two loads. It stays with its control if the timed window shows a gain, and is retired otherwise |
| Build-ahead (R210) | Retired with the scanning index | Blocks built ahead would hold storage that no conversion has needed, and the constant-time build is entered once per block (The Index). Nothing is left for its control to select |
| Position cursor (R220) | Proposed for removal, by step 1's measurement | The scanning index's cursor is gone. What the control now covers is the run that a conversion past the prefix moves (The Index), which saves the call of a conversion that cannot be inlined. Removed if step 1 shows no gain beyond the noise; otherwise kept with its control |

## Alternatives Considered

- **Keep the scanning index and defer every conversion.** If every node, cell and struct converted only at
  publication, the conversions of values that the result keeps would cost what they cost today: a lead-byte count and
  a look-ahead each, in the same order. Deferral saves only the conversions of values that the result does not keep.
  On JSON, CSV and XML the result keeps nearly every match ([record 090](090-scratch-match-cells.md)), so that saving
  is small where the cost is measured. The index is the cost.
- **A running count of characters on every advance.** Record 088 rejected it for the exact tier. It costs every read,
  every mark and 4 bytes per memo entry. The fast tier keeps one (`adj`) because it saves positions only at
  backtracking points and bails out on invalid input. This record uses that count there.
- **A node that refers to the index.** Record 088 rejected it. It costs every node a field, 8 bytes on a 32-byte node
  ([record 091](091-node-value-representation.md)).
- **Node storage that finds its index by address.** Nodes come from slabs. A slab aligned to its size could keep a
  reference to its parse's index in a header, which a node finds by masking its own address. That depends on how
  the Go allocator aligns allocations, and it does not apply to TypeScript.
- **Larger blocks with sub-counts.** Blocks of 256 bytes with a 32-bit count and a 16-bit count per 64 bytes take
  about 0.17 bytes per byte instead of 0.19, at the cost of one more load and add per conversion.
- **A run found by a scan of the input.** The library before this record read up to 256 bytes ahead of a conversion for
  the next run of ASCII. The mask of the block gives the run without reading the input again.

## Testing

- **Index.** The existing index tests of the Go library, in the four orders they use (forward, backward, random and
  the frontier order of a tree's nodes): every boundary of each input against a decoding from the start, and the
  inverse. Inputs include ASCII, multi-byte text, characters split by a block boundary with carries of 1 to 3,
  invalid bytes (orphan continuation bytes, truncated sequences inside the input and at its end, overlong forms,
  encoded surrogates, values above U+10FFFF, 0xF5–0xFF) at the start, middle and end of a block and across its end,
  and fuzzed inputs. Each case runs in both units. Each built block's mask is compared with the mask that decoding
  from the start gives, and its invalid flag with whether a character that starts in it is ill formed. For
  TypeScript, the same tests cover strings with lone surrogates, pairs split by a block boundary, the byte unit's two
  masks, and conversions whose offset lies in either 32-bit word of a mask.
- **Document chunks.** Random edits that insert and remove multi-byte and invalid text at chunk and block boundaries,
  in both units: after each edit, every chunk's blocks equal those of a chunk built from scratch, and every conversion
  matches a decoding of the whole text.
- **Publication.** A differential test parses the corpus of `testdata/grammars` and the benchmark workloads in both
  units. It compares every range of every value, error, trace event and `Consumed` with the build under
  `sxir_reference_eager_positions`, and the exact unit metrics with the base. Mutants that publish a cell without
  converting its range, convert a respanned cell's offsets twice, or skip the conversion of a sequence node's range in
  a list must fail it on a multi-byte input.
- **Modes.** A typed reader parse with commit sites converts its cells at the build: a mutant that keeps them in
  offsets must fail the reader-input test of record 088, which poisons dropped input. A typed Document's cells
  convert at the build: a mutant that defers them must fail the Document suites under random edits.
- **Actions.** A differential case of an action that takes `len`, `.Start` and `.End` of a node and of a range over
  multi-byte and invalid input, in both units, against the engines' decoded positions. A mutant whose `len` takes the
  offset difference in code points must fail it.
- **Tiers.** When record 092 adds values, the differential test of the two tiers compares every range on multi-byte
  inputs, and on invalid ones, where the fast tier bails out and the exact tier's ranges are compared with the
  reference build. A test asserts that an entry point with a finite `Memory` never selects the fast tier, which is
  what keeps the count tier-independent.
- **Memory.** The `memory-count` metric of record 088, which the implementation step re-records, and these checks of
  the count of the index:
  - It equals 12 bytes times the blocks through the highest block that the parse's conversions needed, with the
    sizes of the table for strings, and is zero in bytes over UTF-8.
  - At every check of a parse with a finite `Memory`, the count is the same with and without a trace and an
    observation, and the limit's decision and `Used` are the same.
  - At every check the default counts at most what the build under `sxir_reference_eager_positions` counts.
  - A stream's count of the index stays within its window's blocks over an input many windows long, and a reader
    parse with commits likewise.
  - A Document's count of its chunks' blocks equals 12 bytes per block of its chunks with non-ASCII text, in whole
    8-byte words, after random edits, and a chunk of ASCII text has no blocks.
  - An action that reads `text` of a frontier cell over multi-byte and invalid input leaves the count equal, at every
    check, to the reference build's, which converts the cell at its build. Likewise for the inverse lookup and the
    decoded text of a range with invalid bytes.
  - A stream whose grammar has a multi-byte prefix before its repetition (`head items:(item #stream)*`) converts the
    enclosing range after commits, and its count includes the prefix index for the whole stream.
  - A stream and a reader parse fed one byte at a time, and in reads that split characters and blocks, give the same
    positions as a string parse, and build no block before it is decided.
- **Negative controls.** Each of these mutants must fail a test above: a valid-block mask built for a block with an
  ill-formed character (the complement of the continuation bits there); a carry dropped or taken as 0 across a
  block's end; a carry taken from an ill-formed lead; a count that keeps the invalid flag in a conversion; a build
  that goes a block past the one needed; an observer conversion that raises the counted bound; a parse conversion
  that does not raise it; a validity test or an inverse lookup that builds without raising it; an ASCII prefix
  extended over blocks that only an observer built; a stream that keeps the blocks below its base; a stream or reader
  parse that builds a partial block before its bytes and announced continuation bytes are loaded; a stream that
  converts an offset before its repetition through the window instead of the prefix index; a Document edit that
  keeps the stale blocks of a rewritten chunk; a decoded offset that starts at the block's start instead of its first
  character boundary.

## Implementation Sequence

1. **The constant-time index in the Go library**, replacing the count, the cursor, the look-ahead and the
   build-ahead, with its counted bound and the observer rule, and the Documents' chunk index on the same form. It
   waits on nothing. It changes no printed code and no library protocol: the protocol golden of `libgo` records the
   exported names, signatures and fields that printed code uses, and the index and the conversion are unexported,
   behind exported methods whose signatures stay. The protocol test against the base checks that claim. The
   `memory-count` goldens change with the index's size.
   - The per-block flags go, and their readers move to the new layout. The decoded text of a range with invalid bytes
     finds the offset in the decoded input by counting the invalid characters between a block's first character
     boundary and the offset; today it reads the carry from the flags. The first boundary is now the lowest set bit
     of the block's mask. A block whose mask has no bit below the offset, such as the empty end block or a last
     block that holds only the carried bytes of a character, has no character to count there, so the count is that
     of the block's start.
   - The gap measurement and the timed window below decide the step, and the measurements of R200 and R220 decide
     their rows (Registry). R210 has no measurement of its own: it is removed because its control selected nothing
     once the index built no block ahead, and the comparison with the scanning index, which built 64 blocks ahead,
     covers it. For each mechanism that is removed: its mechanism row and its reference control row in the compiler's
     registry of mechanisms go, and its ID joins the former IDs there, which the catalog's Former Mechanism IDs table
     shows with the page that carries it; its reference tag's files in the Go library and their embedded copy are
     deleted (`sxir_reference_ascii_positions`, `sxir_reference_position_cursor`); this record carries its former ID;
     and optimization log 176, which adopted the three, gets the follow-up entry. The catalog generator rewrites the
     catalog from the registry. R210 has gone this way.
2. **Offsets until publication in typed Go.** Cells and sequence nodes keep offsets. The constructors
   (`NewMatchOrdinary`, `NewNodeOrdinary`) already take offsets and keep their signatures. What changes is the
   `TVal` interface that printed code calls on every value: `TSpan` and `TSetSpan` of a cell would read and write
   offsets while those of a struct hold positions, and publication converts, which needs the parser. So the printed
   calls that read, respan or publish a value's range go through the parser, which converts for a cell. That changes
   the protocol: it bumps once, in this step, and the generation goldens are regenerated. The reference control is
   added. It waits on nothing.
3. **Node trees.** Nothing beyond step 1: nodes convert at the build, through the index of step 1 (Decision 1).
4. **Streams and reader parses.** The window's index blocks with their base count, and the count that follows the
   window. Streams in generated Go wait on nothing, since their window exists today. Reader parses with commits in
   generated Go wait on record 088's watermark in generated Go (088 step 6, sub-step 5); in the engines and
   TypeScript they come with step 5.
5. **Engines and TypeScript.** They wait on record 088's steps 3 and 4, which make them read in place, and land with
   them: the engines then take the Go library's index, and TypeScript the layout of The Index.
6. **The fast tier.** It waits on record 092's steps 4 and 6, which give the fast tier typed values and nodes.
7. **Specification and guides** with each step: in Memory Limit, the size of the index and, in the list of what is
   not counted, the index blocks that only observation needs; the mechanism pages of R200 and R220 as step 1
   decides them.

Steps 1 and 2 are the ones the measured cost needs, and neither waits on another record. Step 1 alone is expected
to remove most of it (Expected Results), and step 2 removes the conversions of cells that the result does not keep.

## Expected Results

Inferred, not measured:

- **`Parse` in code points.** About 5–6% fewer instructions on JSON and 11–12% fewer on CSV, which closes about
  half of the 10% gap to `Parse` in bytes on JSON and about 60% of the 20% gap on CSV. This scales the isolated
  measurement (24 to 34 instructions per byte saved, and up to 5 more with a tuned build, an unmeasured estimate)
  to the parse. The probe's
  conversions stand in for the parse's: about 0.4 per byte on JSON, as a Node tree of 0.17 nodes per byte converts.
  The rest of the gap is outside conversion: the index build, the validity checks of texts, and the reads of
  multi-byte characters. The measurement attributes it.
- **`ParseValue`.** The 10–19% of samples under the position method shrink to the constant-time conversions and the
  build, estimated at 3–5%. Step 2 adds nothing on JSON, CSV and XML, whose results keep nearly every cell, and saves
  the conversions of 30–93% of the cells on the language grammars, which build 1.4 to 15 times the cells their
  results keep ([record 090](090-scratch-match-cells.md)).
- **`Recognize`.** Unchanged. It converts nothing unless it reports an error.
- **Memory.** The `Memory` count of a parse that converts grows by 0.11 bytes per byte of input up to its highest
  counted block, in code points over UTF-8. Allocations change only by the index's size.

## Measurement Plan

Each step is measured against the step before it.

- **Instructions per byte** (deterministic up to the process's start-up). The difference between 20 parses and none
  in a fresh process, from `/usr/bin/time -l`, divided by 20 and the input's bytes, two runs. Rows: `Parse` in code
  points and in bytes, `ParseValue`, and `Recognize`, on the JSON, CSV and XML benchmark inputs and `JSON_CJK`. The
  aim is the gap between `Parse` in code points and in bytes, and the drop of `ParseValue`.
- **Profiles.** The share of samples under the position method and the index, on the same rows.
- **Timed window.** On the timing host, alternating rounds with an A/A control: `BenchmarkParse` with
  the sub-filters `generated/codepoints`, `generated/bytes` (Node trees) and `generated_ast` (typed values, the rows of
  optimization log 176) of JSON, `JSON_CJK`, CSV and XML, each sub-filter as its own run, and `BenchmarkRecognize`
  with `JSON/generated` and `CSV/generated` as the control that converts nothing. Each reference control is timed
  against the default for the decision on R200.
- **Deterministic metrics.** `units <workload> <route>`, exact and unchanged. `memory-count` on the same workloads.
  The number of conversions per parse, and of cells built against cells published, by a counter of the tests, so
  that the saving of step 2 and the cost of Decision 1's options are known per workload.

## Decisions

### 1. Where a Node Tree's Ranges Are Converted

A node of a Node tree is a published object. Its accessors read its range, and the caller can read it from any
goroutine once the parse has returned. Three options:

- **A. At the build, through the constant-time index.** No change to nodes, handles, streams, reader parses or
  Documents. The cost is two constant-time conversions per node built, about 40 instructions in the prototype. On
  JSON that is estimated at about 1.5% of the instructions of a parse, since the result keeps nearly every node it builds.
  Grammars that build many nodes they drop pay for those too.
- **B. At publication, by a pass over the result.** Nodes keep offsets until the parse returns. A pass from the root
  then converts every node that the result reaches, once each: a node reachable twice (a value an action uses twice)
  needs a flag that says it has been converted. A stream element converts at its delivery, and a reader parse with
  commits or a Document converts at the build, as above. It saves the conversions of dropped nodes, but visits every
  kept node a second time, after it has left the cache. It wins only where a parse drops more than about one node for
  each one it keeps.
- **C. At the caller's read, through a handle that carries the index.** `value.Node` grows from 16 to 24 bytes and
  carries a reference to an index that the parse completes before it returns, so that reads from several goroutines
  need no synchronization. The parse converts nothing, and a caller pays only for the positions it reads. It reverses
  the 16-byte handle of record 082. The tree keeps the index alive, at 0.19 bytes per byte, and internal readers of a
  node's range must tell offsets from positions. TypeScript cannot follow it (Backends).

**Decided (2026-12-14): A.** The nodes of a Node tree convert their ranges when they are built, through the
constant-time index. Offsets until publication apply to typed match cells and sequence nodes, which stay deferred to
publication as [Where Ranges Are Converted](#where-ranges-are-converted) lists; Node trees are the exception. The
measured cost comes from how a conversion runs, which the index fixes for every option. After that, B and C can save at
most about 1.5% on the measured workloads, and each needs a mechanism of its own: B a publication pass, a flag and
modes; C a larger handle and a retained index. Rejected: B and C for those mechanisms. The counter of conversions in
the Measurement Plan shows, per workload, how much B or C could save. If a workload shows that conversions at the build
stay a large share, C is the form to revisit.

With A, `Memory` counts the index as [Memory](#memory) defines it: the blocks built, from the start of the input
through the highest block that a conversion of the parse itself has needed, at 12 bytes per block of 64 offsets (20
over a JavaScript string in bytes) and nothing in bytes over UTF-8; observers do not change it. A Node tree's
conversions at the build are among the parse's own, so they count the blocks they reach. The index takes 0.19 bytes
per byte against 0.08 for today's index, 0.11 bytes per byte more, which the release notes state.

## Limitations and Open Questions

- The estimates rest on profiles and instruction counts of the current library and on the isolated measurement, whose
  offsets stand in for those of a parse. Step 1 measures them.
- A parse that drops many nodes still converts them (Decision 1).
- The index grows from 0.08 to 0.19 bytes per byte. A recognition that reports an error near the end of a large
  input builds it whole for one conversion, as today's index does.
- The `Memory` count of the index differs between a UTF-8 input and a JavaScript string of the same text, as every
  count of offsets does.
- Step 7 extends the list of what Memory Limit does not count to the index blocks that only observation needs
  (Memory). The ruling narrows what an observed parse counts and changes no unobserved count. The size of the index
  changes unobserved counts on its own (Size against today).
