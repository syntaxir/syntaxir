# 227. Typed Value Registers

- **Status**: Adopted with [record 256](256-typed-value-registers-by-default.md)
- **Date**: 2026-12-17
- **Mechanisms**: [A360](../mechanisms/A360-typed-value-registers.md)
- **Flags**: `typed-lowering`
- **Decides**: `typed-lowering` adopted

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
| Generated Go typed parses, observed or not | Partial | Flat rules whose value is a struct or a join of structs |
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
long tier, constructors that set another range, memo answers and adapters that give another outcome, and join
conversions that give another member must be caught. `TestTypedLoweringObserved` compares the values, errors, traces and
profiles of observed parses with the setting on and off, and `TestTypedLoweringGenerates` generates the grammars of the
repository under the options that change the typed table. `TestTypedLoweringSpanless` compares
the setting on and off with `spanless-values`. In the long tier, `TestTypedLoweringSampled` repeats
the comparisons with the engine on inputs sampled from each grammar and edits of them, for a fixed seed.
`TestTypedLoweringLimitBoundary` finds the least compute
limit under which each input parses with the setting on and off: the limits are equal, and both parsers fail alike
below them.

## Results

Instructions per value built, (`ParseValue` − `Recognize`) / values, with limit controls. The two counts of a row
differ by at most 0.23%, so a difference of `ParseValue` below that is no difference.

| Workload | Unit | Off | On | Ratio | `ParseValue` |
|:--|:--|--:|--:|--:|--:|
| JSON | code points | 652.5 | 641.3 | 0.983 | −0.77% |
| JSON | bytes | 512.4 | 497.6 | 0.971 | −1.13% |
| CSV | code points | 923.0 | 922.6 | 1.000 | −0.04% |
| CSV | bytes | 662.7 | 661.9 | 0.999 | −0.08% |
| XML | code points | 706.8 | 703.6 | 0.995 | −0.17% |
| XML | bytes | 638.5 | 634.5 | 0.994 | −0.24% |
| Calculator, Operators Rule | code points | 601.9 | 601.0 | 0.999 | −0.05% |
| Calculator, Operators Rule | bytes | 591.0 | 591.9 | 1.002 | +0.06% |
| Calculator, left recursion | code points | 550.1 | 549.5 | 0.999 | −0.03% |
| Calculator, left recursion | bytes | 550.1 | 550.0 | 1.000 | 0.00% |
| Minilang | code points | 1658.0 | 1652.4 | 0.997 | −0.12% |
| Minilang | bytes | 1573.2 | 1565.8 | 0.995 | −0.16% |

Without limit controls, `ParseValue` of JSON takes 1.35% (code points) and 1.05% (bytes) fewer instructions, Minilang
in bytes 0.34% fewer, and every other row is within 0.2%; the two counts of a row differ by at most 0.38% there.
`Recognize` is the same code in both forms. Time is not measured. Nor is the deciding ratio of the design record,
which needs the cost of the typed table when it builds no value.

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

This stage alone stayed off in every profile. Its gain is small because most values of these workloads are string nodes
held in lists, which this stage leaves as they are: of the 35,008 values of the CSV input, 30,000 are fields. With the
stages for lists and string nodes, the setting is on in every profile ([record
256](256-typed-value-registers-by-default.md)).
