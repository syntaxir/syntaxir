# 161. The Direct-Left-Calls Setting

- **Status**: Adopted
- **Date**: 2026-11-30
- **Mechanisms**: [M170](../mechanisms/M170-direct-left-recursion-steps.md)
- **Flags**: `direct-left-calls`
- **Decides**: `direct-left-calls` adopted

## Problem and Mechanism

A left-recursive rule whose body is a choice of step rules, as each level of the left-recursive
calculator (`add = sum / mul`, `sum = add "+" mul`), calls each step rule through the generic call
protocol, and the step rule's left call looks up the growth of the leader at the position before it
returns the result grown so far. Both are work that the units of the parse do not count: the call
charges one unit and the memo key one more whatever route answers it
([direct left-recursion steps](../mechanisms/M170-direct-left-recursion-steps.md)).

The setting `direct-left-calls` makes the build mark the step rules of such leaders and their left
calls. A generated Go Node parser or recognizer calls a marked step rule directly; a typed parser
calls every rule but a leader through a direct wrapper already. Each answers a marked left call from the growth on top of the growth stack when the growth is that of the leader at
the position, falling back to the call protocol otherwise, and in every Document, observed parse and
parse that inserts tokens. Each step rule is one site, labeled by its name.

## Reproduction

```sh
go test -run 'TestDecideSteps' ./internal/frontend/elaborate
go test -run 'TestOptimizationDisabledUnits/(direct-left-calls|all)$' ./internal/backend/codegen/golang/print
go test -run 'TestEqualUnitsCorpus' ./internal/backend/codegen/golang/print
go test -tags sxir_long -run 'TestBackendClaims$/direct-left-calls' ./internal/testing/opttest
```

The build test checks which rules become step rules on the grammars of the equal-units corpus: the
sums and products of the left-recursive calculator and the two steps of nested growths, and none on
the other grammars. The units tests compare the results, expectations and compute units of the
generated parsers, with the setting on and off, with those of the engine on the equal-units corpus
and the flag-parity corpus. The backend-claims test checks that the setting changes the Node parser,
the recognizer and the typed parser of the left-recursive calculator.

## Axes Measured

| Axis | Workloads | Result |
|:--|:--|:--|
| Compute units, results | The equal-units and flag-parity corpora; the five calculator workloads of the benchmarks | Equal with the setting on and off |
| Time | — | Not measured yet; the next measurement window times the setting |
| Generated Go source | The left-recursive calculator | Six call sites change from the call protocol to a direct call or a direct answer |

## Decision

Adopted in every profile. The setting keeps the units, results and errors of every parse and only
removes dispatch and a growth lookup from calls that the parse makes anyway, so no profile has a
reason to keep it off. The setting acts on generated Go; the engines and TypeScript keep the call
protocol until they implement it.
