# 197. Block Units

- **Status**: Implemented
- **Date**: 2026-12-14
- **Mechanisms**: [G590](../mechanisms/G590-block-units.md)
- **Flags**: `block-units`
- **Decides**: `block-units` adopted

## Problem and Mechanism

A generated Go parser with limit controls adds the position units of each terminal's input to its
counter of logical units, one add after nearly every class and literal on its hot paths. The counter
is read only at checks.

The setting `block-units` keeps those units in the position ([block units](../mechanisms/G590-block-units.md)):
the counter is `Units + Pos - Adj`, a terminal adds to `Adj` only for a multi-byte character in code
points, and every other move of the position folds into `Units` through `Jump`. Off, each terminal
adds its units.

## Evidence

The totals and the decisions are those of per-event counting at every check:

- The logical tests of the benchmarks compare each total and memo with a per-event reference generated
  with the setting off, on valid, truncated and damaged inputs, in both position units, and sweep the
  compute limit across each total with the overshoot bound.
- The charge agreement of the generated parsers compares their totals and limit decisions with the
  closure on the corpus with the default settings, the setting on, and with every optimization off.
- The library's tests run random sequences of terminals, moves and events against a per-event shadow
  counter, and check the demand of a stream inside a literal.

The setting is adopted because it removes work from the hot paths without changing a total or a
decision. Its time has not been measured yet: a timed window of JSON, XML and the calculator, in both
position units, with the setting on and off, is the next entry of this record, and the setting goes
off if the window shows a loss.
