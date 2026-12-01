# 170. The Operator-Terminals Setting

- **Status**: Adopted
- **Date**: 2026-12-01
- **Mechanisms**: [M190](../mechanisms/M190-operator-terminals-built-on-application.md)
- **Flags**: `operator-terminals`
- **Decides**: `operator-terminals` adopted

## Problem and Mechanism

The longest match of an Operators Rule keeps the value of every operator candidate that matches, and
the value of a literal operator is a string node that its line builds on each match. On the
benchmark input of 20,000 terms, the generated Go `Parse` of the calculator written as an Operators
Rule builds 58,684 string nodes and keeps 42,438: the 16,246 that it drops are operator terminals that
an inner level matched and refused by its binding level
([design record 087](../../design/records/087-operator-terminals-and-selection.md)).

The setting `operator-terminals` makes the build mark the operator lines whose value is the string
node of their own match, the span-valued lines, and compile them without their value
([operator terminals built on application](../mechanisms/M190-operator-terminals-built-on-application.md)).
The application of such an operator builds the node from the range of its match. Each operator line is
one site, labeled by its rule and part.

## Reproduction

```sh
go test -run 'TestSpanValuedLines' ./internal/frontend/elaborate
go test -run 'TestOperatorTerminalsEngines|TestBuildSettingsKeepTheEngines/operator-terminals' ./internal/testing/opttest
go test -run 'TestOperatorTerminalsUnits|TestOptimizationDisabledUnits/operator-terminals' ./internal/backend/codegen/golang/print
go test -run 'TestOperatorTerminalsTSUnits' ./internal/backend/codegen/typescript/print
go test -run 'TestModelPassesOprCases' ./internal/ir/code/exec/conform
go test -run 'TestEngineOprConformance' ./internal/runtime/state
go test -run 'TestLibExecConformance' ./pkg/runtime/libgo
go test -run 'TestTypeScriptConformanceOpr' ./internal/backend/codegen/common
go test -tags sxir_long -run 'TestBackendClaims$/operator-terminals' ./internal/testing/opttest
```

The build test checks which operator lines become span-valued on the Operators Rules of the
differential corpus of record 087: literals, case-insensitive literals, classes, choices and `#atomic`
parts, and none with a capture, a call outside `#atomic`, a sequence, an empty part or an `#atomic`
call of a rule that can insert a token. The engine tests compare the closure engine with both VMs on
that corpus, in parses, recognitions and parses that insert tokens, and every engine with the setting
on and off, traced and as a Document. The units tests compare the generated Go and TypeScript parsers,
with the setting on and off, with the engine. The conformance tests run span-valued operator lines
through the Operators Rule cases of the Exec IR on the engine, the Go library and the TypeScript
library. The backend-claims test checks that the setting changes the parser of each engine, the Node
parser, the typed parser and the TypeScript parser of the calculator.

## Axes Measured

| Axis | Workloads | Result |
|:--|:--|:--|
| Compute units, results | The Operators Rules of record 087 and the equal-units corpus | Equal with the setting on and off |
| Time, allocations | — | Not measured yet; the next measurement window times the setting |
| Generated Go source | The calculator | Four operator lines gain `Span: true`; their matchers are the value-free ones, which the recognizer shares |

## Decision

Adopted in every profile. The setting keeps the units, results and errors of every parse and only
moves the building of an operator's node from each match of its line to its application, so no
profile has a reason to keep it off. The setting acts on every backend that builds values.
