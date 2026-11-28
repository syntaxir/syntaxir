# 158. The Projections Setting

- **Status**: Adopted
- **Date**: 2026-11-29
- **Mechanisms**: [E050](../mechanisms/E050-projected-repetition-values.md)
- **Flags**: `projections`
- **Decides**: `projections` adopted

## Problem and Mechanism

A captured repetition that the rule's action reads only as `map($x, (e) => e.$f)` needs no record per element: every
backend gathers the values of `f` while it matches and gives the action the gathered list as it is
([projected repetition values](../mechanisms/E050-projected-repetition-values.md)). The route could not be turned
off from the same source. The checker found the captures that may take it, and the build of the Core IR read that
finding as the decision; only an internal compilation option of the tests left projections out, and it did so in the
checked program itself, not as a setting of the backends.

The build of the Core IR now decides it per projected capture and writes it into the capture and its repetition
(their Project field), which the closure engine, the VMs, the action lowering and both printers read. `projections`
off builds every such repetition as written: each element builds its record and the action maps over them, with the
same results, the same units and the same Document statistics, since the units are those of the grammar as written
and a Document resumes a projected repetition under the conditions of the repetition as written. Bisection asks once
per projected capture, in declaration order of the rules and then in the order the captures are written, and labels
each decision with the rule and the capture, such as `args/$rest`. A Go recognizer builds no values, so the setting
leaves it unchanged.

## Reproduction

The deterministic figures come from the settings part of the metrics on `6fa7eb2ad` with this change (Go 1.27.1,
Apple M3 Max):

```sh
go run ./bench/metrics collect -parts settings -o settings.txt
```

For each profile, the part generates the ten language grammars of `testdata/grammars` and the witness `text-compare`
twice: once with the profile's own values and once with `-no-opt projections`. It records the variant's value minus
the profile's. The engines and Documents are covered by tests instead of by the metrics. With the setting off, the
closure engine and both VMs give the same results, units and Document statistics as with it on, for every case of
the corpus of the backend-claims test. Every repetition of the grammar corpus is resumed with the same facts. The
Documents of the engines and of the generated Go and TypeScript parsers give, after each edit of a series, the
statistics, units and trees of the engine without projections. The generated Go and TypeScript parsers also match
the engine with the setting off.

## Axes Measured

| Axis | Workloads | Result |
|:--|:--|:--|
| Time | — | Not measured. Parse time needs a measurement window, and the next window times the setting. Records 052 and 053 measured the mechanism when it was added |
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

Adopted in every profile, where it stays on. With it off, every measured axis is worse or unchanged in every
profile: more allocations and retained memory where lists are built (most for `csv`, `json` and `xml`), and larger
source, binaries and compilations everywhere. No measured axis favors turning it off. Parse time is not measured;
the next measurement window times the setting.
