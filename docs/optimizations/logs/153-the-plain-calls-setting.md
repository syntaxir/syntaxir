# 153. The Plain-Calls Setting

- **Status**: Adopted
- **Date**: 2026-11-28
- **Mechanisms**: [M050](../mechanisms/M050-plain-rule-calls.md)
- **Flags**: `plain-calls`
- **Decides**: `plain-calls` adopted

## Problem and Mechanism

A call of a rule that is neither memoized outside Documents nor captures anything needs no memo decision and no
capture frame of its own, and every backend calls such a rule on a plain route that leaves them out
([plain rule calls](../mechanisms/M050-plain-rule-calls.md)). The route could not be turned off: the checker found the
rules that may take it, and each backend read that finding as the decision, the VM deriving it again from the module
it loaded.

The build of the Core IR now decides it per rule and writes it into the rule's policy, which the closure engine, the
VMs (through a Plain field of the rule table of a compiled module), the plan and both printers read. `plain-calls` off
makes no rule plain: every call goes through the call protocol, with the same results and the same units, since the
units are those of the call that the route stands for.

Bisection asks once per rule, in declaration order.

## Reproduction

The deterministic figures come from the settings part of the metrics on `02783a9d3` plus this change (Go 1.27.1,
Apple M3 Max):

```sh
go run ./bench/metrics collect -parts settings -o settings.txt
```

For each profile, the part generates the ten language grammars of `testdata/grammars` and the witness `text-compare`
twice: once with the profile's own values and once with `-no-opt plain-calls`. It records the variant's value minus
the profile's. The engines are covered by a test instead of by the metrics: with the setting off, the closure engine
and both VMs give the same results, units and Document statistics as with it on, for every case of the corpus of the
backend-claims test, and the generated Go and TypeScript parsers match the engine with it off.

## Axes Measured

| Axis | Workloads | Result |
|:--|:--|:--|
| Time | — | Not measured. Parse time needs a measurement window, and the next window times the setting. Records 042, 043 and 046 measured the route when it was added |
| Allocations, bytes allocated | The inputs of the language-grammar matrix, every API | No difference in any profile |
| Retained memory | `ParseValue` | No difference beyond the part's noise (at most ±192 bytes and ±2 objects, in both directions) |
| Generated Go source | All eleven grammars | From 19,005 bytes smaller (`yaml`) to 40,156 bytes larger (`duckdb`) with the setting off: each plain rule loses its plain body and gains the call protocol at its calls |
| Stripped Go binary | All eleven grammars | 0 to 66,048 bytes larger with the setting off |
| Generated TypeScript source | All eleven grammars | 488 to 211,127 bytes smaller with the setting off: the TypeScript printer gives each plain rule a wrapper of its own |
| Compile steps | All eleven grammars | 666 to 13,975 more steps with the setting off |

The `speed` profile, setting off minus the profile. The `memory` and `size` profiles differ from it by at most 1,536
bytes of Go source and 16,512 bytes of binary per grammar, and have the same TypeScript sizes:

| Grammar | Compile steps | Go source | Go binary | TypeScript source |
|:--|--:|--:|--:|--:|
| `cel` | 1,385 | 1,292 | 0 | −7,270 |
| `csv` | 666 | −1,059 | 32 | −1,690 |
| `cue` | 2,376 | 5,591 | 0 | −31,708 |
| `duckdb` | 13,975 | 40,156 | 66,048 | −211,127 |
| `golang` | 2,056 | 6,047 | 16,512 | −34,236 |
| `json` | 1,342 | −3,785 | 112 | −9,306 |
| `python` | 3,611 | 7,547 | 16,512 | −42,464 |
| `text-compare` | 0 | −229 | 0 | −488 |
| `typescript` | 3,641 | 9,134 | 33,024 | −49,189 |
| `xml` | 3,825 | −10,311 | 16,992 | −38,340 |
| `yaml` | 5,841 | −19,005 | 576 | −49,172 |

## Decision

Adopted in every profile, where it stays on. The route saves the memo decision, the capture frame and the generic
dispatch on each call of a plain rule, which records 042, 043 and 046 measured. With it on, compile steps are fewer
and the Go binary is no larger. Its measured cost is TypeScript source, up to 7% for `duckdb`. Whether the `size`
profile should turn it off for that source depends on the parse time, which no measurement window has timed yet.
Until a window times it, the profile keeps the route as it was.

## Correction of 2026-11-30

The retained memory above was measured after one collection. A collection moves the values of a `sync.Pool` to a
victim cache, which stays live until the next collection, so the figures counted the scratch memory that a parser
keeps in a pool for its next parse as memory that the parse retains. The measurement now collects until the pools are
empty (`LiveHeap` of `internal/bench/allocs`, [record 160](160-the-typed-direct-rules-setting.md)). Measured that way
on `46c8cd728`, the setting changes the retained memory by at most 192 bytes and 4 objects, in both directions, the
part's noise, so the result above stands.
