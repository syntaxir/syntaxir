# 212. The Go Fast-Tier Setting

- **Status**: Experiment
- **Date**: 2026-12-13
- **Mechanisms**: [G480](../mechanisms/G480-two-tier-go-recognize.md)
- **Flags**: `go-fast-tier`
- **Decides**: `go-fast-tier` experiment

## Problem and Mechanism

A generated Go recognizer records what each failing terminal expected and merges the expectations
of each failing rule, although a parse that succeeds reports none of them
([design record 092](../../design/records/092-two-tier-generated-go-parsers.md)). The setting
`go-fast-tier` prints a copy of the recognizer's rule table without those operations, and Recognize
parses a string with the copy first ([two-tier Go Recognize](../mechanisms/G480-two-tier-go-recognize.md)).
The copy runs on the parser state of the exact tier, so the memo, the site records and the compute
counter are one implementation, and the expectations count no units: a parse of the copy spends the
units of the exact parse. The copy reports success and the interruptions by the compute limit or
the context; a failure, a recovered error or another limit ends the copy's parse, and the exact tier
parses the input again and reports it.

This first stage keeps the ordered evaluation of the exact tier; the dispatch of the record's later
stage is not part of it.

## Reproduction

```sh
go test -run 'TestFastSelection' ./pkg/runtime/libgo
go test -run 'TestFastTierParity' ./internal/backend/codegen/golang/print
go test -tags sxir_long -run 'TestFastTierParityCases' ./internal/backend/codegen/golang/print
go test -tags sxir_long -run 'TestBackendClaims$/go-fast-tier' ./internal/testing/opttest
```

The library test checks which calls the fast tier serves. The parity tests generate a recognizer
with the setting on and one with it off, for a grammar with a hot scan site, a run site and memoized
calls, and for the cases of the scan-site, run-site and skip-run analyses. In both position units,
each input gives the same error and the same compute units; the copy completes every input that the
exact tier accepts and none that it rejects; at the units of an accepted input and one unit below
them, both parsers decide the compute limit alike and the copy reports the interruption itself; and
under a finite Memory limit the copy does not run and both parsers decide alike.

## Axes Measured

| Axis | Workloads | Result |
|:--|:--|:--|
| Errors, units, compute-limit decisions | The parity grammars, both position units | Equal with the setting on and off |
| Time of Recognize | — | Not measured yet |
| Size of the generated code | — | Not measured yet |

## Decision

An experiment, off in every profile, until a timed window measures Recognize with and without the
copy on the scoreboard workloads.
