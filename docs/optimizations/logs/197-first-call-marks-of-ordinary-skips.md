# 197. First-Call Marks of Ordinary Skips

- **Status**: Experiment
- **Date**: 2026-12-12
- **Mechanisms**: [G380](../mechanisms/G380-first-call-marks-of-ordinary-skips.md)
- **Flags**: `skip-marks`
- **Decides**: `skip-marks` experiment

## Problem and Mechanism

A generated Go parser without limit controls skips a guarded alternative without the effects of the
calls that the alternative would make, while a parser with limit controls makes them. Among those
effects, the mark of the first call of a memoized rule changes the work of the parse: after a skip a
later call of the rule at the position is a first call, which is not memoized, so the parse evaluates
the rule once more than after an evaluation of the alternative. The parsers with and without limit
controls give the same result and differ only in that work. The setting `skip-marks` has the skips of a
parser without limit controls mark those first calls
([first-call marks of ordinary skips](../mechanisms/G380-first-call-marks-of-ordinary-skips.md)).

## Reproduction

```sh
go test -run 'TestSkipMarksMarkTheMemoizedCalls' ./internal/middleend/flowplan
go test -run 'TestMarkCallsMarkFirstCalls' ./pkg/runtime/libgo
go test -run 'TestFlowOperationsConform$' ./internal/backend/codegen/golang/print
go test -tags sxir_long -run 'TestBackendClaims$/skip-marks' ./internal/testing/opttest
```

The pass test checks that the skips of a table without logical units mark the memoized rules among the
calls of the skipped alternative, outermost first, and that a table with logical units is unchanged. The
library test checks that the marks make the later call of each rule at the position a repeated call,
end at the first rule whose call is not a first call, and count no unit. The conformance case `marks`
probes `flow.skipMarks` in the typed functions of a parser without limit controls.

The counts were taken on the workloads that the benchmark harness exports (`TestExportWorkloads`): the
Go workloads and the inputs of the language-grammar matrix, each grammar generated without limit
controls and with `-observability`, with the setting off and on. The evaluations, calls and memo hits
are those of a profile of one parse (`WithProfile`); the allocations are the fewest of five parses
after a warm-up, with the collector off. The virtual machines were compared by the bytes of the
bytecode that `sxir compile` writes for every grammar of the corpus and the examples, in the parse,
recognize and document modes.

## Axes Measured

| Axis | Workloads | Result |
|:--|:--|:--|
| Results | 105 parses (Parse, Recognize and ParseValue of 14 grammars, 47 inputs) | Equal with the setting on and off |
| Evaluations of rules | The same parses | Fewer on 9 of 105, none more: cue declarations 1,343 to 1,219 (−9.2%); cue strings −2, duckdb −1 to −3, golang −1 and −3, python −1 (under 0.4%); equal on the Go workloads of the board (JSON, CSV, XML, the calculators, Minilang, Recovery, Outline) |
| Allocations | The same parses | Equal on 103 of 105; cue declarations 71 to 61 allocations (14,824 to 13,368 bytes); python module 849 to 851 (+64 bytes) |
| Bytecode of the virtual machines | 14 grammars, three modes | Identical: the virtual machines take no guard whose skip passes over a call |

The skips that mark are those of grammars whose guarded alternatives call memoized rules before their
first terminal: 0 in the calculators, CSV and Outline, and 6 to 320 in the others. A mark also counts in
the first-call policy of its rule as a call, which turns some rules to memoizing every call sooner, so a
parse can have fewer memo hits with fewer evaluations (cue declarations: 89 to 55 hits).

## Decision

An experiment, off in every profile, until its timed effect is measured. The Go workloads of the board
run parsers with limit controls, which make the calls on every skip, so the setting changes none of
them; it reaches the generated parsers without limit controls, among them the typed rows of the
language-grammar matrix.
