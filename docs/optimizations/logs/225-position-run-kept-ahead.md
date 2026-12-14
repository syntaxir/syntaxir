# 225. Position Run Kept Ahead

- **Status**: Adopted
- **Date**: 2026-12-14
- **Mechanisms**: [R220](../mechanisms/R220-position-cursor.md)
- **Reference controls**: `sxir_reference_position_cursor`

## Problem and Mechanism

A generated Go parser converts the offsets of the nodes it builds to positions through the ASCII run
after its last conversion (`Parser.runOff`, [R220](../mechanisms/R220-position-cursor.md)): an offset
in the run is the run's position plus its distance from the run's start, without a call. A typed
parse converts the start of a node after the ends of its children, a few dozen bytes behind them.
Each such backward conversion moved the run back to the start of the node, so the next conversion
ahead, the end of the next child, fell outside the run again, took the slow path and rescanned up to
256 bytes of ASCII from there.

Counted in an instrumented copy, one typed JSON parse of 256 KiB made 16,647 slow conversions, of
which 7,827 (47%) were backward, 43 bytes behind the run on average; the run scanned 1.32 MB, five
times the input. XML (18,278 slow, 8,232 backward) and CSV (18,240 slow, 6,782 backward) behaved the
same way.

The conversion now moves the run only to an offset at or after the run's start, in place and in a
stream window alike. A conversion behind it stays exact, through the position index, a Document's
chunks or the stream's marks, and leaves the run at the frontier where the parse goes on. Forward
slow conversions of the JSON parse drop from 8,820 to 2,005.

## Applicability

| Execution profile | Applied / Partial / Not applied / Not applicable | Reason |
|:--|:--|:--|
| Generated Go, Node, recognizer and typed parses | Applied | Every conversion past the ASCII prefix of the input |
| Generated TypeScript | Not applicable | It keeps no run |
| Engine and VMs | Not applicable | They keep no run |

The reference build `sxir_reference_position_cursor` keeps no run, as before.

## Reproduction

Baseline: the library with the run moved by every conversion, at the same revision. Candidate: the
default. Workloads: typed `ParseValue` and generated `Parse` of 256 KiB of `JSONInput` and
`XMLInput` and of `CSVInput(5000)`, and the calculator on `ArithInput(20000)`, which is ASCII.

## Results

Deterministic counts only; no timing window has been taken. Instructions retired per parse (the count
at 40 parses less the count at none, over 40, with the garbage collector off; the mean of two runs,
which differ by less than 0.2%):

| Workload | Run moved back | Default | Change |
|:--|--:|--:|--:|
| JSON, typed `ParseValue` | 87,561,938 | 81,560,798 | −6.9% |
| JSON, generated `Parse` | 128,064,575 | 122,065,146 | −4.7% |
| XML, typed `ParseValue` | 95,570,306 | 88,686,073 | −7.2% |
| XML, generated `Parse` | 136,821,510 | 129,929,589 | −5.0% |
| CSV, typed `ParseValue` | 52,879,050 | 49,349,190 | −6.7% |
| CSV, generated `Parse` | 61,722,992 | 58,156,404 | −5.8% |
| Calculator, typed `ParseValue` | 97,424,264 | 97,692,402 | +0.3% |

The calculator's input is ASCII, so its conversions stay in the ASCII prefix and never reach the
changed path; the +0.3% is the same in both runs and was not traced further.

## Correctness and Tradeoffs

The run is a cache of an exact mapping over its range, and it stays exact wherever it is; the change
only decides where it is. The positions of the corpus and of the library's position tests agree with
the engine on non-ASCII and invalid UTF-8 inputs in the default and the reference build.
`TestPositionRunStaysAhead` and `TestStreamPositionRunStaysAhead`
(`pkg/runtime/libgo/pos_run_test.go`) convert ahead, then behind, then ahead again, in place and in a
stream window, and require exact positions and the run left ahead; a library that moves the run back
fails them.

A conversion behind the run that is followed by others behind it does not move the run back to
them: each takes the slow path. A parse converts mostly at its frontier, so this costs less than the
rescans it saves.

## Decision and Limits

Adopted as the behavior of the run, without a control of its own: it is a change of where a cache
sits, not a separable mechanism, and the reference build of R220 still turns the run off.
