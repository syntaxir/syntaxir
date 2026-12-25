# 224. Block Units

- **Status**: Experiment
- **Date**: 2026-12-14
- **Mechanisms**: [G590](../mechanisms/G590-block-units.md)
- **Flags**: `block-units`
- **Decides**: `block-units` experiment

## Problem and Mechanism

A generated Go parser with limit controls adds the position units of each terminal's input to its
counter of logical units, one add after nearly every class and literal on its hot paths. The counter
is read only at checks.

The setting `block-units` keeps those units in the position ([block units](../mechanisms/G590-block-units.md)):
the counter is `Units + Pos - Adj`, a terminal adds to `Adj` only for a multi-byte character in code
points, a literal that fails ends at its start and adds nothing, and every other move of the position
folds into `Units` through `Jump`. Off, each terminal adds its units.

## Evidence

The totals and the decisions are those of per-event counting at every check. Each case of design
record 099's testing has a test. The tests below are named here, and no pass is recorded for them
until a run on a stated tip has passed:

- **Totals and memo against per-event counting.** `TestLogical*` of `bench` compare each total and
  memo of the `*logical` parsers, generated with the setting on, with the `*event` references,
  generated with it off, on valid, truncated and damaged inputs in both position units, and sweep the
  compute limit across each total with the overshoot bound.
- **Totals against the engine.** `TestOptimizationDisabledUnits` (`block-units` variant) compares the
  units of parsers generated with the setting on with the engine on the parity cases, and the arm
  "block units" of the charge agreement (`internal/runtime/engine`, long tier) compares the totals
  and limit decisions with the closure on the corpus.
- **Each operation's units.** The flow conformance (`TestFlowOperationsConform`) checks the units
  that each call counts against the event table with the setting on: the case `blockunits` on
  multi-byte input, with `("é" "x" / "é" "y")` on `éy`, classes of constant and varying width,
  `.`, a literal with U+FFFD, and case-insensitive and multi-byte literals that fail after
  comparing; the case `blockterms`, whose terminal program has an alternative guarded by a class of
  multi-byte characters; and the cases `recoverblock` (restores of a recovery), `documentblock`
  (Document reuse), `operatorsblock` (carried operands) and `streamblock`. Its mutants leave out
  each addition to `Adj` (printed advances, printed literals, the library's literals and the
  characters of its terminal programs) and the fold of a move, and the existing mutant of a literal
  that keeps the position it reached where it fails runs on it too; each fails it.
- **The check.** `TestBlockUnitsCheckBound` stops a long parse within the overshoot of a small limit,
  and its mutant, a check that reads only the base of the counter, does not. In the Operators Rule
  functions printed per rule, `TestStaticOperatorsBlockCheckBound` does the same on a chain of
  operators with a one-character operand, so that no other loop prints the check, and its mutant
  changes only those functions; `TestStaticOperatorsMutants` compares the block-form counted parity
  of those functions with the engine and the table interpreter.
- **The library.** `TestBlockUnitsShadow` runs random terminals, moves and events against a per-event
  shadow counter on ASCII, multi-byte and invalid input; `TestBlockUnitsStreamTerminalLiteral` runs
  the literal `"abc"` on the stream `abx` with the counter one below the default limit, which fails
  with a syntax error in both settings; `TestBlockUnitsDemandInsideLiteral` and
  `TestBlockUnitsStopInsideLiteral` check the counter that demands and stops read inside a literal;
  `TestBlockUnitsReplacementLiteral` checks `"x\u{FFFD}"` on `x` `0xFF`; `TestBlockUnitsStartPosition`
  checks the counter at the start of a parse.

The setting is an experiment, off by default. It changes no total and no decision.

The TypeScript printer and library (step 4 of record 099's implementation sequence) have their own
tests:

- **The plan.** `TestBlockUnitsPrintsThePlanTS` generates each parity case and the corpus in every
  mode, and the stream grammars, with the setting on and off. With it on, the parser must be the one
  printed with it off, with each terminal's add removed, each move a `jump` and each check reading
  `units + pos`, and must declare the block form. Since block units change no total, an agreement of
  totals would pass with the setting ignored; this test fails then.
- **Totals against the engine.** `TestOptimizationDisabledTSParity` (`block-units` set) compares the
  parsers generated with the setting on with the engine on the parity cases, and the arm "block
  units" of the charge agreement (long tier) runs the TypeScript parsers too.
- **The check.** `TestBlockUnitsCheckBoundTS` stops a long parse within the overshoot of a small
  limit, and its mutant, a check that reads only the base of the counter, does not.
- **Literals of a stream.** `TestBlockUnitsStreamLiteralTS` runs `"abc"` and `"abc"i` on the stream
  `abx` with the counter one below the limit, which fails with a syntax error, and its mutant, a
  counter that ignores the start of a literal, stops the case-insensitive one at the compute limit.
  `TestIgnoreCaseFailureGeneratedTS` compares literals that fail after comparing with the engine in
  both forms.

Scope: this log covers steps 2 and 4 of record 099's implementation sequence. The time of neither has
been measured. Counted instructions do not show the work it was meant to remove: the parse of a typed
Go parser with limit controls, generated with the setting on, retires more instructions than with it
off. The parse runs single-threaded with the collector off, and the cost per parse is the
difference between 20 parses and none, divided by 20, over three rounds:

| Input | Off | On | Change |
|:--|--:|--:|--:|
| CSV, 5,000 rows (211,425 bytes) | 46.37 M | 47.52 M | +2.5% |
| Calculator, 20,000 expressions (133,457 bytes) | 92.58 M | 95.14 M | +2.8% |

The totals of units are the same with the setting on and off (319,124 and 229,089). The timed window
of JSON, XML and the calculator, in both position units, with the setting on and off, is the next
entry of this record, and decides whether it is adopted.
