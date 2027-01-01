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

The same setting gives Parse a fast tier, printed from the table that builds nodes. Its functions keep
the number of continuation bytes before the position beside it and the captures in locals, and make the
nodes that the exact tier makes.
A package generated with typed values also holds Parse, unless it is generated with typed entry points
only, so the setting changes that package too. ParseValue itself has no fast tier.
A list or a capture that an action makes of values whose form the generator proves, and the struct that
is the result of an action, take a direct form, which counts the same units.

The same setting gives a typed ParseValue a fast tier, printed from the typed table by the same printer.
Its functions return the values of the rules beside the position, and build them by the operations of
the exact tier.

This stage counts each event where it occurs and keeps the ordered evaluation of the exact tier, with
one body and one call function per rule. The dispatch, the inlined calls and the block units of the
record's later steps are not part of it.

## Reproduction

```sh
go test -run 'TestStartFast|TestFast|TestTypedFast' ./pkg/runtime/libgo
go test -tags sxir_long -run 'TestFastTierParity$|TestFastTierMutants|TestFastNodes|TestTypedFastTier' ./internal/backend/codegen/golang/print
go test -tags sxir_long -run 'TestFastTierParityCases' ./internal/backend/codegen/golang/print
go test -tags sxir_long -run 'TestBackendClaims$/go-fast-tier' ./internal/testing/opttest
```

The library tests check which calls the fast tier serves and how it ends. The parity tests generate a
recognizer with the setting on and one with it off. They run them on a grammar with hot scan and run
sites, memoized calls, a lookahead of a memoized rule, recursion through the memo and a plain
recursive rule, case-insensitive, multi-byte and U+FFFD literals over invalid input, on the corpus
grammars inside the subset with their examples, and on the cases of the scan-site, run-site and
skip-run analyses. In both position units, each input gives the same error and the same compute
units, and on a rejected input both decide the compute limit at its units and one below them alike.
The fast tier completes every input that the exact tier accepts and none that it rejects. On an
accepted input, both parsers return the same error under every compute limit up to its units (the
units and one below them on long inputs), and under the depth limit of its deepest nesting and one
below it. The fast tier reports those interruptions itself. Under a finite Memory limit the fast tier
does not run, and both parsers decide alike. The mutant test prints the recognizer without each
lowering of the fast tier in turn and checks that the parity checks fail.

The tests of Parse compare the nodes with their ranges and captures, and the memo, as well. They run on
the grammar above, on grammars with captures in failed alternatives, nested captures, an action that
fails, and walks of every length around the ones that make a site keep records, on a memoized rule that
fails where a rule that is not memoized fails after advancing, and on JSON, CSV and XML. The inputs
include every prefix of small inputs, and an invalid byte at every offset. Each of
these grammars is also checked in a parser without limit controls, which counts no units and takes no
compute limit. The grammars of the predicates of Recognize are checked with limit controls only.
They also run on actions whose parts are inside and outside the conditions of the direct forms, and a
library test compares the list and the struct made directly with those of the general operations. Mutants
leave out the lowerings of Parse in turn. For the direct forms they take every capture for a proven value,
leave out the units of a list, and open no context for an action that reads it.

The parity tests of ParseValue make the same checks and compare the values with their ranges. They run
on a typed form of the first grammar, on a grammar with actions that fail at run time, joins, lists,
predicates over captures and line anchors, on captures of sequences, repetitions and parts without a value,
on JSON, CSV and XML, and on the grammars of the static typed values, each with and without
`typed-lowering`, and with and without limit controls.

## Axes Measured

| Axis | Workloads | Result |
|:--|:--|:--|
| Errors, units, compute and depth limit decisions | The parity grammars, both position units | Equal with the setting on and off |
| Time of Recognize | JSON 256 KiB, CSV 5,000 rows, XML 256 KiB (scoreboard inputs), one shared run, 10 rounds, GOMAXPROCS=1, Apple M5 Max | JSON 1.734 → 1.029 ms (0.59×), CSV 0.772 → 0.416 ms (0.54×); spread at most ±1.3% |
| Time of Recognize, outside the subset of the first form | XML 256 KiB, the calculator as an Operators Rule (20,000 terms), the same shared run | Unchanged (1.00×): the first form has no in-place predicates, which XML's `misc_list` needs, and no Operators Rules, so both kept the exact tier. XML entered the subset with the in-place predicates (design record 098), and the next rows measure its fast tier |
| Time of Recognize, doors, calls and whitespace runs printed by the generator | JSON 256 KiB, CSV 5,000 rows, XML 256 KiB, against the first form of the tier; an exclusive run, 12 shuffled layouts, 4 rounds each, GOMAXPROCS=1, Apple M5 Max | JSON 0.967 → 0.679 ms (0.703×, 0.697 to 0.712), XML 1.075 → 0.891 ms (0.832×, 0.823 to 0.839), CSV 0.397 → 0.381 ms (0.961×, 0.936 to 0.973). The same binary against itself: 0.998×, 0.993×, 1.003×, each interval holding 1 |
| Time of Recognize, characters compared as bytes, rules called once printed in their caller, runs of ASCII characters taken at once | The same inputs, against the row above (the form without these three); a later exclusive run set up in the same way | JSON 0.680 → 0.584 ms (0.851×, 0.843 to 0.859), XML 0.895 → 0.717 ms (0.803×, 0.791 to 0.808), CSV 0.383 → 0.310 ms (0.808×, 0.802 to 0.810). The same binary against itself: 1.005×, 1.000×, 0.998×, each interval holding 1. Against the first form of the tier: JSON 0.609×, XML 0.672×, CSV 0.778× |
| Time of Recognize against the standard library, before and after the row above | The same run: `json.Valid`, `csv.Reader`, `xml.Decoder.RawToken` | JSON 3.02× (3.00 to 3.06) → 2.58× (2.55 to 2.63), CSV 0.754× (0.747 to 0.763) → 0.609× (0.603 to 0.616), XML 0.327× (0.322 to 0.329) → 0.260× (0.258 to 0.263) |
| Time of Parse, before the direct forms of actions | CSV 211 KB, against a parser generated with the default settings, whose exact tier has no `rule-ends`, and `csv.Reader`; an exclusive run, 12 shuffled layouts, 8 rounds each, GOMAXPROCS=14, GOGC=100, Apple M5 Max | 2.34 → 0.95 ms (0.406×). Against `csv.Reader`: 3.75× (3.71 to 3.76) → 1.52× (1.51 to 1.52). The same binary against itself: 1.001×. The ratio also holds the gain of `rule-ends`, which the tier of Parse needs |
| Instructions of Parse, before and after the direct forms of actions | CSV 211 KB, JSON 256 KiB, XML 256 KiB, default limits, one P, the collector off; not timed | CSV 19.2 → 15.2 million an operation, JSON 53.5 → 40.7, XML 56.1 → 46.0. The exact tier with default settings: 51.9, 113.7, 119.2 |
| Size of the generated code with Parse | CSV, JSON, XML, against the default settings; `rule-ends`, which the tier of Parse needs, is on | `parser.go` with its types 34.7 → 59.9 KB (CSV), 57.4 → 105.4 KB (JSON), 251.7 → 516.5 KB (XML) |
| Values, errors, units, compute and depth limit decisions of ParseValue | The typed parity grammars, both position units | Compared by the tests above |
| Time of Parse, with the direct forms of actions | CSV 211 KB, JSON 256 KiB, XML 256 KiB, against a parser generated with the default settings and one with `rule-ends` alone, which the tier of Parse needs; an exclusive run, 20 rounds over 13 link layouts (the linker's order and 12 shuffled ones), GOMAXPROCS=14, GOGC=100, Apple M5 Max | Default → `rule-ends` → the tier: CSV 2.114 → 1.795 → 0.743 ms, JSON 4.332 → 3.576 → 1.551 ms, XML 4.676 → 3.775 → 1.711 ms. The tier against the default settings: 0.350×, 0.360×, 0.366×; against `rule-ends` alone: 0.413×, 0.434×, 0.453×. The same binary against itself: 0.999×, 1.001×, 1.000×, each interval holding 1 |
| Time of Parse against the standard library | The same run: `csv.Reader`, `json.Unmarshal`, `xml.Decoder` | Default → `rule-ends` → the tier: CSV 3.657× → 3.094× → 1.282× (1.275 to 1.286), JSON 1.710× → 1.412× → 0.613× (0.611 to 0.616), XML 1.675× → 1.356× → 0.613× (0.611 to 0.616) |
| Time of ParseValue | The same run, CSV and JSON, with the default settings, with `typed-lowering` alone and with the tier and `typed-lowering` | CSV 1.853 → 1.258 → 0.981 ms, JSON 2.892 → 1.976 → 1.383 ms. The tier against `typed-lowering` alone: CSV 0.781× (0.775 to 0.785), JSON 0.700× (0.697 to 0.702) |
| Time of ParseValue against the standard library | The same run: `csv.Reader`, `json.Unmarshal` | CSV 3.198× → 2.175× → 1.696× (1.687 to 1.708), JSON 1.144× → 0.783× → 0.548× (0.545 to 0.550) |
| Instructions of ParseValue | JSON 256 KiB, CSV 211 KB, XML 256 KiB, with `typed-lowering` alone and with the tier and `typed-lowering`, default limits, one P, the collector off; not timed | Positions in code points: JSON 51.4 → 35.3 million an operation (0.687×), CSV 28.8 → 21.4 (0.743×), XML 55.4 → 38.6 (0.696×). In bytes: JSON 44.1 → 28.0 (0.635×), CSV 21.6 → 14.1 (0.654×), XML 48.5 → 31.5 (0.649×) |
| Size of the generated code | JSON, CSV recognizers | `parser.go` 19.5 → 36.9 KB (JSON), 10.3 → 17.8 KB (CSV) |

## Code Layout

In the order in which the linker places the functions, CSV gained nothing from the doors, calls and whitespace
runs printed by the generator (1.002×), and in two earlier exclusive runs it lost 2 to 3%, although `Recognize`
retires 4.5% fewer instructions on the same input (11.07 → 10.57 million an operation, with the default limits,
one P and the collector off). The cause is where the functions lie, not what they do. The same generated code,
linked with its functions shuffled (`-ldflags=-randlayout=N`, N from 1 to 12), was faster than the earlier form
in each of the 12 orders of a local run (0.921× to 0.962×), and 0.961× at the median of the exclusive run. The
local run had other work on the machine and only serves to find the cause. Which property of the placement costs
the time was not measured.

So a comparison of two forms of a generated parser builds each with the same 12 shuffled orders. The order
only moves functions. The ratio of an order is the median of its paired rounds, the reported ratio is the
median of the 12 orders, and its interval (95%) resamples the orders. The linker's own order is reported
beside it, as one order among many. A copy of the first form, run as an arm of its own, shows the noise
between runs.

## Decision

An experiment, off in every profile. One setting turns on the three entry points, and the results above decide each
of them:

- **Recognize**: kept. The shared run shows the gain of the first form over the exact tier (JSON 0.59×, CSV
  0.54×), and the exclusive runs show that the later forms are faster than the first one (JSON 0.609×, XML
  0.672×, CSV 0.778×). No exclusive run compares the last form with the exact tier directly.
- **Parse**: kept. In the exclusive run it takes 0.413× (CSV), 0.434× (JSON) and 0.453× (XML) of the time of the
  exact tier with `rule-ends`, and 0.350× to 0.366× of that with the default settings. It needs `rule-ends`.
- **ParseValue**: kept. In the same exclusive run it takes 0.781× (CSV) and 0.700× (JSON) of the time of the exact
  tier, both with `typed-lowering`. For XML only the instructions are measured (0.696× with positions in code points).

Moving the setting into a profile is a decision of its own. It has to weigh these gains against the size of the
generated code, which the tier of Parse about doubles, and it waits for the record's later steps.
