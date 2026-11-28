# 154. The Value-Free-Bodies Setting

- **Status**: Adopted
- **Date**: 2026-11-28
- **Mechanisms**: [E010](../mechanisms/E010-value-free-rule-bodies.md)
- **Flags**: `value-free-bodies`
- **Decides**: `value-free-bodies` adopted

## Problem and Mechanism

A rule whose action reads only captures leaves the value of its body unused. Every backend therefore runs such a
body value-free: the body matches without building a tree, its calls take the value-free twins of the rules they
call, and only the captures build the values that the action reads
([value-free rule bodies](../mechanisms/E010-value-free-rule-bodies.md)). The route could not be turned off. The
checker found the rules that may take it, and each backend read that finding as the decision.

The build of the Core IR now decides it per rule and writes it into the rule's Want, which every backend reads.
`value-free-bodies` off gives every such body its value: the body builds the value that the action leaves unused,
with the same results and the same units. Bisection asks once per rule, in declaration order. A Go recognizer builds
no values, so the setting leaves it unchanged.

## Reproduction

The deterministic figures come from the settings part of the metrics on `52897f41a` with the plain-calls setting and
this change (Go 1.27.1, Apple M3 Max):

```sh
go run ./bench/metrics collect -parts settings -o settings.txt
```

For each profile, the part generates the ten language grammars of `testdata/grammars` and the witness `text-compare`
twice: once with the profile's own values and once with `-no-opt value-free-bodies`. It records the variant's value
minus the profile's. The engines are covered by a test instead of by the metrics: with the setting off, the closure
engine and both VMs give the same results, units and Document statistics as with it on, for every case of the corpus
of the backend-claims test, and the generated Go and TypeScript parsers match the engine with it off.

## Axes Measured

| Axis | Workloads | Result |
|:--|:--|:--|
| Time | — | Not measured. Parse time needs a measurement window, and the next window times the setting. Record 001 measured the mechanism together with value-free twins and transient rules |
| Allocations | The inputs of the language-grammar matrix | More with the setting off for every grammar that builds values: from 1 (`text-compare` `ParseValue`) to 865 (`json` `Parse`) more allocations, and up to 20,202,880 more bytes (`json` `Parse`). Recognition is unchanged |
| Retained memory | `ParseValue` | Up to 15,695,344 more bytes and 599 more objects (`json`); `text-compare` at most 16 bytes and 1 object |
| Generated Go source | All eleven grammars | 1,661 (`csv`) to 353,009 (`duckdb`) bytes larger with the setting off |
| Stripped Go binary | All eleven grammars | 16,512 to 1,187,328 bytes larger with the setting off |
| Generated TypeScript source | All eleven grammars | 2,047 (`csv`) to 433,205 (`duckdb`) bytes larger with the setting off |
| Compile steps | All eleven grammars | 603 to 302,758 more steps with the setting off |

The `speed` profile, setting off minus the profile. The `memory` and `size` profiles have the same allocations and
TypeScript sizes, retained memory within a few hundred bytes of it, and differ from it by at most 4,038 bytes of Go
source and 16,512 bytes of binary per grammar; `size` takes 5% to 7% fewer compile steps:

| Grammar | Compile steps | Go source | Go binary | TypeScript source | `ParseValue` allocations | `ParseValue` bytes |
|:--|--:|--:|--:|--:|--:|--:|
| `cel` | 6,930 | 6,679 | 16,512 | 11,182 | 7 | 58,904 |
| `csv` | 603 | 1,661 | 16,528 | 2,047 | 45 | 996,864 |
| `cue` | 18,251 | 18,093 | 49,568 | 33,584 | 28 | 117,504 |
| `duckdb` | 302,758 | 353,009 | 1,187,328 | 433,205 | 22 | 203,872 |
| `golang` | 44,793 | 50,764 | 148,896 | 85,574 | 6 | 28,656 |
| `json` | 2,168 | 5,611 | 33,040 | 6,155 | 602 | 15,714,304 |
| `python` | 51,131 | 54,967 | 198,464 | 89,713 | 11 | 106,368 |
| `text-compare` | 1,105 | 2,404 | 16,512 | 2,375 | 1 | 10,880 |
| `typescript` | 99,122 | 100,769 | 313,776 | 171,487 | 6 | 38,272 |
| `xml` | 18,882 | 39,956 | 198,192 | 37,410 | 451 | 10,845,208 |
| `yaml` | 24,633 | 56,972 | 198,336 | 47,075 | 6 | 29,088 |

## Decision

Adopted in every profile, where it stays on. With it off, every axis measured is worse in every profile: more
allocations and retained memory wherever values are built, and larger source, binaries and compilations. No measured
axis favors turning it off. Parse time is not measured; the next measurement window times the setting.
