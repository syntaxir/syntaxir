# 212. The Go Fast-Tier Setting

- **Status**: Adopted
- **Date**: 2026-12-13
- **Mechanisms**: [G480](../mechanisms/G480-two-tier-go-recognize.md)
- **Flags**: `go-fast-tier`
- **Decides**: `go-fast-tier` adopted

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
| Instructions of a successful parse, in each profile | The setting off → on, everything else as the profile sets it; `typed-lowering` on in both arms of ParseValue. JSON 256 KiB, XML 256 KiB, CSV 211 KB; default limits, one P, the collector off; not timed | `speed`: Parse 0.427×, 0.458×, 0.347×; Recognize 0.436×, 0.414×, 0.541×; ParseValue 0.688×, 0.695×, 0.742×. `memory`: Parse 0.427×, 0.458×, 0.349×; Recognize 0.435×, 0.413×, 0.538×; ParseValue 0.729×, 0.735×, 0.783×. `size`: Parse 0.622×, 0.598×, 0.598×; Recognize 0.774×, 0.640×, 1.047×; ParseValue 0.948×, 0.883×, 1.000× |
| Instructions of a successful parse of other grammars | `speed`, the same setup: the left-recursive calculator, a grammar of list actions, a policy grammar and a chain of rules | Recognize of the calculator 0.499×. Parse, Recognize and ParseValue: list actions 0.897×, 0.461×, 0.986×; policy 0.723×, 0.653×, 0.967×; chain 0.829×, 0.730×, 0.781× |
| Bytes and objects allocated by a successful parse | The same runs, JSON, XML, CSV | Parse: bytes 0.940×, 0.991×, 0.969×, objects 541 → 495, 640 → 601, 309 → 273. Recognize and ParseValue: equal or slightly fewer. The bytes that the tree retains are equal |
| Peak of the live heap | `memory`; GOGC=1 with a collector that stops the program, inputs eight times as large; JSON, XML and CSV, and the left-recursive calculator for Recognize | A successful parse: Parse 0.987×, 0.997×, 0.991×; ParseValue 1.000× on each; Recognize 1.000×, 0.999×, 1.000×, calculator 1.000×. A failing one: 0.972× to 1.029× |
| Instructions of a failing parse | `speed` and `memory`; an error at the start, in the middle and at the end of the inputs above, and in an input of a few characters | Start 1.00× to 1.04×, middle 1.31× to 1.69×, end 1.33× to 1.74×, a few characters 1.46× to 1.83×. The largest are those of ParseValue |
| Bytes allocated by a failing parse | The same runs, an error at the end, JSON, XML, CSV | Parse 1.85×, 1.38×, 1.85×; ParseValue, `memory`, 1.76×, 1.19×, 1.73×; Recognize at most 1.004×. On inputs eight times as large: Parse 1.83×, 1.76×, 1.81×; Recognize 1.00×, 1.66×, 1.00×, and 1.52× for the left-recursive calculator. A failure retains at most 6 KB with the setting on or off |
| Errors of a failing parse | The same runs | Equal with the setting on and off |
| Size of the generated source, in each profile | JSON, XML, CSV; with Parse and Recognize, and with types and `typed-lowering` too | Parse and Recognize: `speed` and `memory` 1.826×, 2.058×, 1.713×; `size` 1.864×, 2.139×, 1.722×. With types: `speed` 1.703×, 1.874×, 1.613×; `size` 1.717×, 1.906×, 1.608× |
| Size of a linked program and compile work | The same parsers, a program that calls one entry point; `speed` | Program: Parse 1.017×, 1.058×, 1.010×; Recognize 1.012×, 1.038×, 1.006×; ParseValue 1.014×, 1.044×, 1.008×. Instructions of the compiler for the package: 1.237×, 1.645×, 1.152×, and with types 1.258×, 1.659×, 1.254× |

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

Adopted: on in `speed` and `memory`, off in `size`. One setting turns on the three entry points, and the results above
decide each of them:

- **Recognize**: kept. The shared run shows the gain of the first form over the exact tier (JSON 0.59×, CSV
  0.54×), and the exclusive runs show that the later forms are faster than the first one (JSON 0.609×, XML
  0.672×, CSV 0.778×). No exclusive run compares the last form with the exact tier directly.
- **Parse**: kept. In the exclusive run it takes 0.413× (CSV), 0.434× (JSON) and 0.453× (XML) of the time of the
  exact tier with `rule-ends`, and 0.350× to 0.366× of that with the default settings. It needs `rule-ends`.
- **ParseValue**: kept. In the same exclusive run it takes 0.781× (CSV) and 0.700× (JSON) of the time of the exact
  tier, both with `typed-lowering`. For XML only the instructions are measured (0.696× with positions in code points).

The profiles follow from what each of them is for:

- **`speed`**: on. Every entry point with a tier takes fewer instructions on every successful input measured. The
  price is the size of the source and the cost of inputs that fail.
- **`memory`**: on. The profile is judged on the bytes allocated, the memory retained and the peak of the live heap. A
  successful parse is equal or better on all three. A failing parse keeps its peak, within 3%, and retains no
  more than a few kilobytes, but it allocates up to 1.85 times the bytes, which are garbage once the fast parse ends.
- **`size`**: off. The source grows 1.6 to 2.1 times and a linked program up to 1.058 times, which is the
  opposite of what the profile is for. The gain is weaker there too: with `inline-literals` off, the fast tier calls
  the library to compare a literal, and Recognize of CSV takes 1.047 times the instructions.

An input that fails costs up to two parses, in instructions and in allocated bytes: up to 1.83 times the instructions
and up to 1.85 times the bytes. Recognize builds no values, so its bytes grow only where the memo is a large part of
them, as on a large XML input. A caller that mostly parses invalid input should generate with `-no-opt go-fast-tier`.

A parse with a finite Memory limit does not use the tier, because the tier does not count the bytes that the limit
bounds. If a Memory limit becomes a default, a call with default options will run the exact tier and lose the gain,
until the fast tier has a memory bound of its own.

## Grammars without a Tier

A grammar that has a construct outside the subset of an entry point gets no fast tier for it. Its parser differs by
the comment that names the construct, and costs nothing more. Among the grammars of the corpus, the examples and the
benchmarks:

| Grammar | Parse | Recognize | ParseValue |
|:--|:--|:--|:--|
| minilang | `#recover` | Operators Rule | Operators Rule |
| calculator with an Operators Rule, cel | Operators Rule | Operators Rule | Operators Rule |
| left-recursive calculator | left recursion | has a tier | left recursion |
| duckdb | Operators Rule | predicate outside the in-place fragment | variable |
| golang | line anchor | predicate whose capture runs an action | Operators Rule |
| cue | computed position | variable | variable |
| yaml | line anchor | variable | variable |
| python, typescript, outline, keyed maps | binding | variable | variable |
| recovery under a budget | `#recover` | `#recover` | `#recover` |
| predicates over actions | has a tier | predicate outside the in-place fragment | has a tier |

The generator names the first construct that it finds, so a grammar may have others.
