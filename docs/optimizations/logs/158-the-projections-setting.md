# 158. The Projections Setting

- **Status**: Rejected
- **Date**: 2026-11-29
- **Mechanisms**: none; projected repetitions, once E050, are an implementation design ([Projected Repetitions](../../design/implementation/projected-repetitions.md))
- **Flags**: `projections`
- **Result**: Turning projections off changes compute units, because the elements then build their values and their calls evaluate the valued rules where they evaluated value-free twins, which the memo answers separately
- **Revisit when**: The specification no longer gives a rule and its twin memo entries of their own, or no longer defines projected repetitions as places whose value is not used

The candidate is kept as the signed tag
[`attempt/projections-setting`](https://github.com/syntaxir/syntaxir/tree/attempt/projections-setting).

## Problem and Mechanism

A captured repetition that the rule's action reads only as `map($x, (e) => e.$f)` needs no record per element. Every
backend gathers the values of `f` while it matches and gives the action the gathered list as it is. The route had no
control. Only an internal compilation option of the tests left projections out, in the checked program itself, and
the catalog classified the route as an optimization.

The candidate added the build setting `projections`: the build of the Core IR decided per projected capture whether
the repetition was projected, and with the setting off every such repetition was built as written. Each element
then built its record, and the action mapped over them. The element of a projected repetition builds no value of its
own, so its calls outside captures evaluate value-free twins. An element built as written calls the valued rules
there instead, and the specification counts a rule and its twin as two rules, with memo entries of their own
([Evaluations of Rules](../../../spec/runtime/parsing.md#evaluations-of-rules)). Where a valued call of a memoized
rule and a call from the element meet at one position, the memo answers the second call in one form and not in the
other.

## Units With the Setting Off

`cue` counts 2,046 units on its `expressions.txt` with projections and 2,045 with the setting off or without
projections, on every engine. A grammar that calls a memoized rule at one position from two valued alternatives and
then from a projected element counts 23 units on `12 ` with projections and 19 with the elements built. The tests had
missed it for two reasons: the differential tests took their reference from the program without projections, and
the corpus of the engine test of build settings had no element that calls a rule already called for its value at the
same position. A value that no reader reads is not built, so the projected count is the normative one, and the
specification now defines projected repetitions.

The figures below are what projections save, measured on the candidate.

## Reproduction

The deterministic figures come from the settings part of the metrics on `6fa7eb2ad` with the candidate (Go 1.27.1,
Apple M3 Max):

```sh
go run ./bench/metrics collect -parts settings -o settings.txt
```

For each profile, the part generates the ten language grammars of `testdata/grammars` and the witness `text-compare`
twice: once with the profile's own values and once with `-no-opt projections`. It records the variant's value minus
the profile's. The units above come from the engines, compiled with
and without projections.

## Axes Measured

| Axis | Workloads | Result |
|:--|:--|:--|
| Time | — | Not measured. Parse time needs a measurement window. Records 052 and 053 measured the mechanism when it was added |
| Allocations, bytes allocated | The inputs of the language-grammar matrix, every API | Up to 351 more allocations and 4.76 MB more allocated (`csv`, `Parse`) with the setting off; 2.96 MB for `json`, 0.62 MB for `xml`, a few allocations for `cue`, `duckdb` and `yaml`, none elsewhere. The same in every profile |
| Retained memory | `ParseValue` | Up to 3.93 MB and 166 objects more (`csv`), 2.46 MB (`json`), 0.62 MB (`xml`) and 18 KB (`yaml`) with the setting off; the other grammars differ by at most ±256 bytes, the part's noise |
| Generated Go source | All eleven grammars | 1,810 to 72,922 bytes larger with the setting off; `text-compare`, which has no projected repetition, is unchanged |
| Stripped Go binary | All eleven grammars | 0 to 116,368 bytes larger with the setting off |
| Generated TypeScript source | All eleven grammars | 2,326 to 96,064 bytes larger with the setting off |
| Compile steps | All eleven grammars | 591 to 42,854 more steps with the setting off |

The `speed` profile, setting off minus the profile. The `memory` and `size` profiles have the same source sizes and
allocations; their binaries differ from these by at most 16,512 bytes and the `size` profile's compile steps by at
most 2,910:

| Grammar | Compile steps | Go source | Go binary | TypeScript source | Retained bytes (`ParseValue`) |
|:--|--:|--:|--:|--:|--:|
| `cel` | 1,118 | 1,840 | 16 | 2,326 | −64 |
| `csv` | 591 | 1,810 | 16,544 | 2,942 | 3,928,616 |
| `cue` | 4,205 | 7,260 | 112 | 9,487 | 160 |
| `duckdb` | 42,854 | 72,922 | 116,368 | 96,064 | −96 |
| `golang` | 6,509 | 11,647 | 33,184 | 15,545 | 48 |
| `json` | 1,132 | 3,674 | 33,216 | 7,321 | 2,463,520 |
| `python` | 4,878 | 9,592 | 16,704 | 9,557 | 80 |
| `text-compare` | 0 | 0 | 0 | 0 | 0 |
| `typescript` | 8,387 | 15,359 | 16,736 | 19,336 | 64 |
| `xml` | 4,419 | 14,048 | 33,104 | 9,378 | 621,376 |
| `yaml` | 2,487 | 7,741 | 16,544 | 4,938 | 18,360 |

## Decision

Rejected. A setting must leave the units of every parse unchanged on every backend, and this one cannot: which calls
of an element evaluate twins is part of the units the specification defines. Projected repetitions are classified as
an implementation design, with no control. The differential tests now take their reference values and units from
the projected program, and the projected case of a memoized rule is a regression case of the engine tests and of the
Go and TypeScript comparisons. The measurements above remain what the design saves.

## Correction of 2026-11-30

The retained memory above was measured after one collection. A collection moves the values of a `sync.Pool` to a
victim cache, which stays live until the next collection, so the figures counted the scratch memory that a parser
keeps in a pool for its next parse as memory that the parse retains. The measurement now collects until the pools are
empty (`LiveHeap` of `internal/bench/allocs`, [record 160](160-the-typed-direct-rules-setting.md)). The setting was
withdrawn before the correction, so its figures were not measured again. For the settings measured both ways, the
pooled scratch memory was most or all of the difference (records 159 and 160), so the retained figures above do not
show what the values keep. The other axes are not affected.
