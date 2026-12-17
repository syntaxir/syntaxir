# 227. Typed Value Registers

- **Status**: Experiment
- **Date**: 2026-12-17
- **Mechanisms**: [A360](../mechanisms/A360-typed-value-registers.md)
- **Flags**: `typed-lowering`
- **Decides**: `typed-lowering` experiment

## Problem and Mechanism

The typed table of a generated Go parser builds the values of `ParseValue` while it parses, but carries them as `any`.
A rule whose value is a struct returns the pointer in an interface, its caller keeps the interface, and a constructor
asserts the type again when it stores the value into a field. Each action also fills an evaluation context, even when
it only stores captures into a struct.

With `typed-lowering`, the rules whose values are structs, or joins of structs, return them in their Go types, and the
locals that receive them have those types. An action that reads only captures and constants runs without a context.
This is the first stage of [design record 102](../../design/records/102-typed-lowering.md): lists and string nodes keep
their dynamic form.

## Applicability

| Execution profile | Status | Reason |
|:--|:--|:--|
| Generated Go typed parses | Partial | Flat rules whose value is a struct or a join of structs |
| Generated Go typed Documents, and parses that insert missing tokens | Not applied | The memo of a Document keeps dynamic values; an inserted token is not a struct |
| Closure engine, VMs, Go Node, Go recognizer, TypeScript | Not applicable | Their actions build values without typed constructors |

## Reproduction

```sh
go run ./bench/value-instructions -compare typed-lowering
go test -run 'TestTypedLowering' ./internal/backend/codegen/golang/print
```

The command counts the instructions that a process retires for 20 calls of `ParseValue` and of `Recognize` beyond the
first, with the collector off and one P, twice for each row ([Instructions per
Value](../../performance.md#instructions-per-value)). Go 1.27.4, Apple M5 Max.

`TestTypedLowering` compares the typed parsers with the setting on with the engine, over grammars written for the
mechanism and the corpus of the typed parsers: errors and compute units. `TestTypedLoweringValues` compares the typed
values with those of the engine and with the conversion of the Node result, with and without limit controls; in the
long tier, constructors that set another range must be caught. `TestTypedLoweringSpanless` compares
the setting on and off with `spanless-values`. In the long tier, `TestTypedLoweringSampled` repeats
the comparisons with the engine on inputs sampled from each grammar and edits of them, for a fixed seed.
`TestTypedLoweringLimitBoundary` finds the least compute
limit under which each input parses with the setting on and off: the limits are equal, and both parsers fail alike
below them.

## Results

Instructions per value built, (`ParseValue` − `Recognize`) / values, with limit controls. The two counts of a row
differ by at most 0.2%, so a difference of `ParseValue` below that is no difference.

| Workload | Unit | Off | On | Ratio | `ParseValue` |
|:--|:--|--:|--:|--:|--:|
| JSON | code points | 655.7 | 639.6 | 0.975 | −1.09% |
| JSON | bytes | 512.2 | 500.2 | 0.977 | −0.90% |
| CSV | code points | 922.3 | 922.6 | 1.000 | +0.01% |
| CSV | bytes | 662.9 | 661.8 | 0.998 | −0.07% |
| XML | code points | 706.1 | 703.7 | 0.997 | −0.13% |
| XML | bytes | 638.7 | 634.8 | 0.994 | −0.24% |
| Calculator, Operators Rule | code points | 601.5 | 600.9 | 0.999 | −0.04% |
| Calculator, Operators Rule | bytes | 590.4 | 590.5 | 1.000 | +0.01% |
| Calculator, left recursion | code points | 549.7 | 549.9 | 1.000 | +0.01% |
| Calculator, left recursion | bytes | 549.3 | 549.3 | 1.000 | +0.00% |
| Minilang | code points | 1658.4 | 1653.3 | 0.997 | −0.11% |
| Minilang | bytes | 1572.6 | 1568.0 | 0.997 | −0.10% |

Without limit controls, `ParseValue` of JSON takes 0.93% (code points) and 1.21% (bytes) fewer instructions, and every
other workload is within 0.2%. `Recognize` is the same code in both forms. Time is not measured.

The steps of JSON, CSV and XML, as `sxir gen -stats` counts them:

| Workload | Rules of static types | Registers | Boxes |
|:--|--:|--:|--:|
| JSON | 3 | 9 | 4 |
| CSV | 2 | 3 | 1 |
| XML | 25 | 72 | 24 |

## Correctness and Tradeoffs

A struct in a dynamic register is the published pointer, so boxing and asserting it changes no value, and a constructor
that sets the range of the rule gives the range that the finish of the context gave
([Typed Direct Route](../../../spec/proofs/typed-direct.md)). The off form prints the same bytes as before.

The parser gains a second constructor for each struct that both forms build, and an adapter for each rule of a static
type that the memo or an entry point calls. The generated `parser.go` of JSON is 17 lines longer, of CSV 18, and of XML
143 of 17,719.

## Decision and Limits

An experiment, off in every profile. The gain is small because most values of these workloads are string nodes held in
lists, which this stage leaves as they are: of the 35,008 values of the CSV input, 30,000 are fields. The setting is
decided for a profile when the stages for lists and string nodes are in and a window has timed them.
