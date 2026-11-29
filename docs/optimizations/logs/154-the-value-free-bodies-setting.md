# 154. The Value-Free-Bodies Setting

- **Status**: Rejected
- **Date**: 2026-11-29
- **Mechanisms**: none; value-free bodies, once E010, are part of the design of [value-free twins](../../design/implementation/value-free-twins.md)
- **Flags**: `value-free-bodies`
- **Result**: Turning value-free bodies off changes the compute units of every backend, because the bodies then call the valued rules where they called their twins, which the memo answers separately; there is no off form of the same contract
- **Revisit when**: The specification no longer gives a rule and its twin memo entries of their own, or no longer decides by the action which calls evaluate twins

The candidate is kept as the signed tag
[`attempt/value-free-bodies-setting`](https://github.com/syntaxir/syntaxir/tree/attempt/value-free-bodies-setting).

## Problem and Mechanism

A rule whose action reads only captures leaves the value of its body unused. Every backend therefore runs such a
body value-free: the body matches without building a tree, its calls take the value-free twins of the rules they
call, and only the captures build the values that the action reads. The route had no control, and the catalog
classified it as an optimization on the grounds that building a body's Node is no unit, so a body that built it
would count the same.

The candidate added the build setting `value-free-bodies`: the build of the Core IR decided per rule whether the body
ran value-free, and with the setting off every such body built the value that its action leaves unused. That is
not only a value: a body that builds its value calls the valued rule where the value-free body called the twin. The
specification counts a rule and its twin as two rules with memo entries of their own
([Evaluations of Rules](../../../spec/runtime/parsing.md#evaluations-of-rules)), so where a valued call of a memoized
rule and a call from such a body meet at one position, the memo answers the second call in one form and not in the
other, and the units of the parse differ.

## Units With the Setting Off

The engine test of build settings compared the closure engine and both VMs on the corpus of the backend-claims test,
which had no rule called both from a valued context and from a value-free body, so it found no difference. On the
language grammars of `testdata/grammars` and their inputs (prefixes of half the length included), the same comparison
with the setting off finds differences on every engine:

| Grammar | Units, default | Units, setting off |
|:--|--:|--:|
| `cue` | 2,046 | 2,049 |
| `duckdb` | 2,501 | 2,562 |
| `golang` | 2,159 | 2,154 |
| `typescript` | 2,426 | 2,407 |
| `yaml` | 237 | 244 |

Each row is the first input of the grammar that differs; the same differences hold on the closure engine and both
VMs, and the generated Go and TypeScript parsers count what the engines count in each form. `cel`, `json`, `python`
and `xml` count the same units but report other Document statistics, since the memo entries differ. A grammar of a
memoized rule called from two valued alternatives and then from a rule with an action, on `12 `, counts 19 units
with the setting on and 15 with it off, with 8 evaluations and 1 memo hit against 6 and 2 in a Document.

The figures below are what value-free bodies save, measured on the candidate.

## Reproduction

The deterministic figures come from the settings part of the metrics on `52897f41a` with the plain-calls setting and
the candidate (Go 1.27.1, Apple M3 Max):

```sh
go run ./bench/metrics collect -parts settings -o settings.txt
```

For each profile, the part generates the ten language grammars of `testdata/grammars` and the witness `text-compare`
twice: once with the profile's own values and once with `-no-opt value-free-bodies`. It records the variant's value
minus the profile's. The units above come from the engine test of build settings, run on the language grammars, and
from the long tier's comparison of the generated parsers with the closure engine.

## Axes Measured

| Axis | Workloads | Result |
|:--|:--|:--|
| Time | — | Not measured. Parse time needs a measurement window, so it was left for a later window. Record 001 measured the mechanism together with value-free twins and transient rules |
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

Rejected. A setting must leave the units of every parse unchanged on every backend, and this one cannot: which calls
evaluate twins is part of the units the specification defines. The calls that evaluate twins are now named by the
specification, value-free bodies are classified as part of the design of value-free twins, with no control, and the
regression cases of the engine test of build settings and of the TypeScript comparison include a memoized rule called
from a valued context and from a value-free body. The measurements above remain what the design saves.

## Correction of 2026-11-30

The retained memory above was measured after one collection. A collection moves the values of a `sync.Pool` to a
victim cache, which stays live until the next collection, so the figures counted the scratch memory that a parser
keeps in a pool for its next parse as memory that the parse retains. The measurement now collects until the pools are
empty (`LiveHeap` of `internal/bench/allocs`, [record 160](160-the-typed-direct-rules-setting.md)). The setting was
withdrawn before the correction, so its figures were not measured again. For the settings measured both ways, the
pooled scratch memory was most or all of the difference (records 159 and 160), so the retained figures above do not
show what the values keep. The other axes are not affected.
