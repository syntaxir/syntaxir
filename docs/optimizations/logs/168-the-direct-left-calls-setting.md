# 168. The Direct-Left-Calls Setting

- **Status**: Adopted
- **Date**: 2026-11-30
- **Mechanisms**: [M180](../mechanisms/M180-direct-left-recursion-steps.md)
- **Flags**: `direct-left-calls`
- **Decides**: `direct-left-calls` adopted

## Problem and Mechanism

A left-recursive rule whose body is a choice of step rules, as each level of the left-recursive
calculator (`add = sum / mul`, `sum = add "+" mul`), calls each step rule through the generic call
protocol, and the step rule's left call looks up the growth of the leader at the position before it
returns the result grown so far. Both are work that the units of the parse do not count: the call
charges one unit and the memo key one more whatever route answers it
([direct left-recursion steps](../mechanisms/M180-direct-left-recursion-steps.md)).

The setting `direct-left-calls` makes the build mark the step rules of such leaders and their left
calls. A parser calls a marked step rule without the call protocol: a generated Go Node parser or
recognizer, a TypeScript parser and the engines directly, and a typed Go parser through the wrapper
that it gives every rule but a leader. It answers a marked left call from the growth on top of the
growth stack when that growth is the leader's at the position, and through the call protocol
otherwise. Documents, observed parses and parses that insert tokens make both calls through the
call protocol. Each step rule is one site, labeled by its name.

## Reproduction

```sh
go test -run 'TestDecideSteps' ./internal/frontend/elaborate
go test -run 'TestOptimizationDisabledUnits/(direct-left-calls|all)$' ./internal/backend/codegen/golang/print
go test -run 'TestEqualUnitsCorpus' ./internal/backend/codegen/golang/print
go test -run 'TestEqualUnitsEngines|TestBuildSettingsKeepTheEngines/direct-left-calls' ./internal/testing/opttest
go test -tags sxir_long -run 'TestBackendClaims$/direct-left-calls' ./internal/testing/opttest
```

The build test checks which rules become step rules on the grammars of the equal-units corpus: the
sums and products of the left-recursive calculator and the two steps of nested growths, and none on
the other grammars. The units tests compare the results, expectations and compute units of the
generated parsers, with the setting on and off, with those of the engine on the equal-units corpus
and the flag-parity corpus. The engine tests compare the closure engine with both VMs on the
equal-units corpus, and every engine with the setting on and off on the corpus of the backend-claims
test. The backend-claims test checks that the setting changes the parser of each engine, the Node
parser, the recognizer, the typed parser and the TypeScript parser of the left-recursive calculator.

## Axes Measured

| Axis | Workloads | Result |
|:--|:--|:--|
| Compute units, results | The equal-units and flag-parity corpora; the five calculator workloads of the benchmarks | Equal with the setting on and off |
| Time | — | Not measured yet; the next measurement window times the setting |
| Generated Go source | The left-recursive calculator | Six call sites change from the call protocol to a direct call or a direct answer |

## Decision

Adopted in every profile. The setting keeps the units, results and errors of every parse and only
removes dispatch and a growth lookup from calls that the parse makes anyway, so no profile has a
reason to keep it off. The setting acts on every backend.
