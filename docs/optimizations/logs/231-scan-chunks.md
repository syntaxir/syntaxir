# 231. Scan Chunks

- **Status**: Experiment
- **Date**: 2026-12-22
- **Mechanisms**: [M221](../mechanisms/M221-scan-chunks.md)
- **Flags**: `scan-chunks`
- **Decides**: `scan-chunks` experiment

## Problem and Mechanism

A generated parser with limit controls tests its counter of compute units at every iteration of a
loop, also at each character of the scan of a class, where the specification asks for a check only
after each chunk of at most B = 4096 units (design record 099). Under block units
([G590](../mechanisms/G590-block-units.md)) that test is most of what remains of the units on a
scan: the advance itself adds nothing.

The Flow pass `scan-chunks` makes each such scan a loop over chunks: a check, and then a loop that
reads characters while the position is below the chunk's start plus B − 3
([scan chunks](../mechanisms/M221-scan-chunks.md)). A chunk counts at most B units on every backend
and in both position units. In generated Go the inner loop takes the ASCII stretch of the direct
reads, bounded by the chunk's end. Off, the scan checks at each character.

## Evidence

The statements of each character are those of the loop the pass replaces, so the totals and the
decisions do not change:

- **Totals against the engine.** The arms "scan chunks" (Go and TypeScript) and "block units and
  scan chunks" (Go) of the charge agreement (`internal/runtime/engine`, long tier) compare the totals
  and limit decisions with the closure on the corpus and on the case "long scans", whose scans are
  longer than a chunk and end chunks at an ASCII character, past one, and inside or at the end of a
  two-byte one.
- **The chunk boundary and the check.** `TestScanChunksBoundary` parses inputs whose scans end a
  chunk at each kind of character with parsers generated with the setting on, with and without
  block units, against the engine, and stops a long scan past a small compute limit within the
  overshoot K + B. Its mutants, a scan that ends where a chunk ends and chunks ten times as long,
  each fail it.

## Measurements

Counted instructions of a parse of typed Go parsers with limit controls, single-threaded with the
collector off: the difference between 20 parses and none, divided by 20, over three rounds. The
totals of units are the same in every arm (319,124 and 229,089).

| Arm | CSV, 5,000 rows | Change | Calculator, 20,000 expressions | Change |
|:--|--:|--:|--:|--:|
| No setting | 46.37 M | | 92.58 M | |
| `block-units` | 47.52 M | +2.5% | 95.14 M | +2.8% |
| `block-units` and `scan-chunks` | 45.75 M | −1.3% | 96.03 M | +3.7% |
| `scan-chunks` | 45.40 M | −2.1% | 93.79 M | +1.3% |

The chunks win where the scans are long, the fields of CSV, and lose where they are one to three
characters long, the numbers and spaces of the calculator: a chunk's start, its end and the test of
its end cost more there than the check of each character that they save.
