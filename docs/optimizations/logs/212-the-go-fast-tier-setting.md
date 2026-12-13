# 212. The Go Fast-Tier Setting

- **Status**: Experiment
- **Date**: 2026-12-13
- **Mechanisms**: [G480](../mechanisms/G480-two-tier-go-recognize.md)
- **Flags**: `go-fast-tier`
- **Decides**: `go-fast-tier` experiment

## Problem and Mechanism

A generated Go recognizer evaluates every rule through the call protocol of the exact tier, records
what each failing terminal expected and merges the expectations of each failing rule, although a
parse that succeeds reports none of them
([design record 092](../../design/records/092-two-tier-generated-go-parsers.md)). The setting
`go-fast-tier` prints a second lowering of the recognizer's table, the fast tier, whose functions keep
the position in a local and leave the expectations out. Recognize parses a string with the fast tier
first ([two-tier Go Recognize](../mechanisms/G480-two-tier-go-recognize.md)). The fast tier counts its
units into the counter of a host parser of the exact tier, whose memo doors, site records, checks and
nesting limit it calls, so the counter is exact at every check and every host call. The fast tier
reports success and the interruptions by the compute limit, the depth limit or the context. Any other
outcome ends the fast parse, and the exact tier parses the input again and reports it.

This stage counts each event where it occurs and keeps the ordered evaluation of the exact tier, with
one body and one call function per rule. The dispatch, the inlined calls and the block units of the
record's later steps are not part of it.

## Reproduction

```sh
go test -run 'TestStartFast|TestFast' ./pkg/runtime/libgo
go test -run 'TestFastTierParity$|TestFastTierMutants' ./internal/backend/codegen/golang/print
go test -tags sxir_long -run 'TestFastTierParityCases' ./internal/backend/codegen/golang/print
go test -tags sxir_long -run 'TestBackendClaims$/go-fast-tier' ./internal/testing/opttest
```

The library tests check which calls the fast tier serves and how it ends. The parity tests generate a
recognizer with the setting on and one with it off. They run them on a grammar with hot scan and run
sites, memoized calls, a lookahead of a memoized rule and recursion through the memo, on the corpus
grammars inside the subset with their examples, and on the cases of the scan-site, run-site and
skip-run analyses. In both position units, each input gives the same error and the same compute
units. The fast tier completes every input that the exact tier accepts and none that it rejects. On an
accepted input, both parsers return the same error under every compute limit up to its units (the
units and one below them on long inputs), and under the depth limit of its deepest nesting and one
below it. The fast tier reports those interruptions itself. Under a finite Memory limit the fast tier
does not run, and both parsers decide alike. The mutant test prints the recognizer without each
lowering of the fast tier in turn and checks that the parity checks fail.

## Axes Measured

| Axis | Workloads | Result |
|:--|:--|:--|
| Errors, units, compute and depth limit decisions | The parity grammars, both position units | Equal with the setting on and off |
| Time of Recognize | — | Not measured yet |
| Size of the generated code | — | Not measured yet |

## Decision

An experiment, off in every profile, until a timed window measures Recognize with and without the
copy on the scoreboard workloads.
