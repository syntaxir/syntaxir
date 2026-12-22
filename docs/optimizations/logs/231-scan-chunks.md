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
