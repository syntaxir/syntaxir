# 176. Position Conversion Controls

- **Status**: Adopted
- **Date**: 2026-12-04
- **Mechanisms**: [R200](../mechanisms/R200-ascii-prefix-positions.md), R210 (retired, [Follow-Up](#follow-up)), [R220](../mechanisms/R220-position-cursor.md)
- **Reference controls**: `sxir_reference_ascii_positions`, `sxir_reference_position_cursor`, and `sxir_reference_index_ahead` until R210 was retired

## Problem and Mechanism

A generated Go parse reads its UTF-8 input in place and converts an offset to a position in code
points where it reports one ([design record 088](../../design/records/088-utf8-input-in-place.md)):
for each node it builds, both ends. The index of the record holds the count of characters before
each block of 64 bytes, so a conversion takes the count of its block and counts the characters from
the block's start to the offset. Three mechanisms make the conversions cheap on the common paths, and
none of them changes a position:

- **ASCII-prefix positions** (R200). An offset in the ASCII prefix of the input is its position; the
  parser compares the offset with the end of the prefix before it converts, in a method that inlines.
- **Build-ahead** (R210). A conversion that needs a block not yet built builds 64 blocks past it, so
  that a parse that converts at its frontier builds the index in steps instead of a call per block.
- **Cursor** (R220). The index keeps the offset and position of its last conversion in valid UTF-8; a
  conversion less than a block after it counts from it. A node that starts where the one before it
  ended takes the cursor's position in the inlined method, without a call.

In valid UTF-8 the characters between two boundaries are the bytes between them that are not
continuation bytes; the index counts them a word at a time, eight bytes per population count, as the
record specifies, in the conversion from a block's start and in the one from the cursor alike.

The three are separable: without any of them the index gives the same positions. They are internal to
the library that every generated Go parser calls, which the generator does not print, so no setting
of the parser can select them at no cost on the default path; each has a reference control instead.

## Reproduction

```sh
go test -run 'TestPosIndex|TestLeadBytes' ./pkg/runtime/libgo
hack/test-reference-tags.sh sxir_reference_ascii_positions sxir_reference_position_cursor
go test -c -o parse.test ./bench   # with -tags of each reference control for its build
./parse.test -test.run '^$' -test.bench 'BenchmarkParse/(JSON|JSON_CJK|CSV)/generated_ast$' -test.count 6 -test.benchmem
```

The index tests convert every boundary of each input in four orders (forward, backward, random, and
the frontier order of a tree's nodes, where the cursor moves forward, stays and moves back) against a
decoding from the start, and the word-at-a-time count against a count byte by byte. The transcript of
each reference control compares the parsers of its build with those of the default build on its
witnesses, among them the corpus case of nodes over long multi-byte text.

Each binary was built at the same tree, the base at the commit before the change (the index that
counts byte by byte, without the cursor, with the prefix and the build-ahead); the five ran six
interleaved rounds alone on an Apple M5 Max (`-count 1` per round, medians of the six), with the
commands above.

## Axes Measured

Generated Go Node parsers, `BenchmarkParse/<workload>/generated_ast`, median time per parse, with
the range of the six rounds; B/op and allocs/op equal across the builds within 0.2%.

| Build | JSON | JSON_CJK | CSV |
|:--|--:|--:|--:|
| Base (byte-by-byte count, no cursor) | 4.29 ms (4.27–4.47) | 2.52 ms (2.49–2.56) | 2.83 ms (2.81–2.93) |
| Default (word count, prefix, build-ahead, cursor) | 4.19 ms (4.15–4.35), −2.4% | 2.23 ms (2.22–2.34), −11.3% | 2.41 ms (2.38–2.46), −14.9% |
| `sxir_reference_ascii_positions` | 4.22 ms, +0.7% | 2.27 ms, +1.5% | 2.46 ms, +2.2% |
| `sxir_reference_index_ahead` | 4.29 ms, +2.4% | 2.26 ms, +1.3% | 2.47 ms, +2.6% |
| `sxir_reference_position_cursor` | 4.12 ms (4.09–4.25), −1.6% | 2.32 ms, +3.9% | 2.65 ms, +10.2% |

The percentages of the reference builds are against the default build. The inputs are not all ASCII
(CSV and JSON_CJK carry multi-byte text early), so most of their conversions lie past the prefix.

## Decision

Adopted, each with its reference control. The word-at-a-time count is part of the index's design
in record 088 and has no control; against the base, the default build parses JSON_CJK 11% and CSV
15% faster. Without the cursor CSV is 10% and JSON_CJK 4% slower; JSON is 1.6% faster without it,
inside the overlap of the two ranges, so the cursor is kept and JSON is the workload to watch when
the conversions next change. The prefix and the build-ahead each save 1–3%.

## Follow-Up

The numbers above are those of the index that counts characters from a block's start.
[Design record 100](../../design/records/100-lazy-positions.md) replaces it with one that converts in
constant time from a count and a mask per block. The new index builds each block when a conversion
first needs it, because the memory count holds every block built. It has no build-ahead, so R210 and
its reference control are retired. R200 and R220 keep their controls, and R220 now covers the run of
offsets that a conversion takes from the mask of its block.
