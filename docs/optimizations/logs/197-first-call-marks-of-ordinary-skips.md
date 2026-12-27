# 197. First-Call Marks of Ordinary Skips

- **Status**: Rejected
- **Date**: 2026-12-12
- **Mechanisms**: none
- **Result**: Fewer evaluations on 9 of 105 parses of generated parsers without limit controls, by 9.2% on one input and under 0.4% on the others, and no change on any Go workload of the board, for a new pass, a Flow IR operation and two library functions
- **Revisit when**: A workload without limit controls evaluates memoized rules again after skips often enough that a timed run shows the saved evaluations

The candidate is kept as the signed tag
[`attempt/skip-marks`](https://github.com/syntaxir/syntaxir/tree/attempt/skip-marks).

## Problem and Mechanism

A generated Go parser without limit controls skips a guarded alternative without the effects of the
calls that the alternative would make, while a parser with limit controls makes them. Among those
effects, the mark of the first call of a memoized rule changes the work of the parse: after a skip a
later call of the rule at the position is a first call, which is not memoized, so the parse evaluates
the rule once more than after an evaluation of the alternative. The parsers with and without limit
controls give the same result and differ only in that work. The candidate, a setting `skip-marks`, had
the skips of a parser without limit controls mark those first calls: a pass found the memoized rules
among the calls of each skipped alternative, a Flow IR operation carried them, and the library marked
their first calls at the position without counting a unit.

## Reproduction

On the tag:

```sh
go test -run 'TestSkipMarksMarkTheMemoizedCalls' ./internal/middleend/flowplan
go test -run 'TestMarkCallsMarkFirstCalls' ./pkg/runtime/libgo
go test -run 'TestFlowOperationsConform$' ./internal/backend/codegen/golang/print
go test -tags sxir_long -run 'TestBackendClaims$/skip-marks' ./internal/testing/opttest
```

The pass test checked that the skips of a table without logical units mark the memoized rules among the
calls of the skipped alternative, outermost first, and that a table with logical units is unchanged. The
library test checked that the marks make the later call of each rule at the position a repeated call,
end at the first rule whose call is not a first call, and count no unit. The conformance case `marks`
probed `flow.skipMarks` in the typed functions of a parser without limit controls.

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

Rejected. The setting reaches only generated parsers without limit controls, and among the measured
parses it saves evaluations that matter on one input. The Go workloads of the board run parsers with
limit controls, which make the calls on every skip, so it changes none of them, and the virtual
machines take no guard whose skip passes over a call. A pass, a Flow IR operation and library
functions are not worth that gain.

The premise that the parsers with and without limit controls differ only in that work does not hold:
a call that the memo answers does not nest, so a failure that a skip did not store can let the nesting
limit end a parse that the evaluation lets succeed. The skips of every parser now make the memo
effects of the calls that they pass over, the first-call marks among them
([Evaluations of Rules](../../../spec/runtime/parsing.md#evaluations-of-rules)), so the candidate
has nothing left to add.
