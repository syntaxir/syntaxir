# 159. The Concat-Fusion Setting

- **Status**: Adopted
- **Date**: 2026-11-29
- **Mechanisms**: [E060](../mechanisms/E060-concat-input-fusion.md)
- **Flags**: `concat-fusion`
- **Decides**: `concat-fusion` adopted

## Problem and Mechanism

`concat(list($first), map($rest, (e) => e.$r))`, the usual way to build a list from a first element and the rest,
would build two lists only for `concat` to copy their elements. When every argument of a concat call is a call of
`list`, `map` or a concat call of the same kind, the lowering of the action expressions pushes the elements of the
arguments as they are made, and no list of an argument is built
([concat input fusion](../mechanisms/E060-concat-input-fusion.md)). The fusion could not be turned off: the lowering
fused every concat call that it could.

The lowering now decides it per concat call, and `concat-fusion` off lowers each concat call as written. The Action
module is the one place where the decision is made, and the closure engine, both VMs and the generated Go and
TypeScript parsers all run what it holds, so the setting acts on all of them. Actions call no rules, so the setting
cannot change which rules a parse calls or what the memo answers. Results and errors stay the same, since the
arguments are evaluated in the same order and fail at the same element. Compute units stay the same too: a fused
concat counts the units of the lists that it does not build. The projected repetitions that a fused concat reads stay
projected.

Bisection asks once per concat call that can be fused, in the order of the action sites and, within a site, in the
order in which the lowering reaches them. A concat call that is an argument of a fused one is fused with it and is not
asked about.

## Reproduction

The deterministic figures come from the settings part of the metrics on `f55631268` plus this change (Go 1.27.1,
Apple M3 Max); the tree measured was that change before its last revision, which touched only tests and
documentation, so it generates the same parsers and the same deterministic allocation and size figures:

```sh
go run ./bench/metrics collect -parts settings -o settings.txt
go test -run 'TestBackendClaims$|TestBuildSettings' ./internal/testing/opttest
```

For each profile, the part generates the ten language grammars of `testdata/grammars` and the witness `text-compare`
twice: once with the profile's own values and once with `-no-opt concat-fusion`. It records the variant's value minus
the profile's. The test checks that the setting changes the parser of its witness on every backend, and that the
closure engine and both VMs give the same results, units and Document statistics with it off, for every case of the
corpus of the backend-claims test. The tests of the generators check that the generated Go and TypeScript parsers
give the engine's results and units with it off. The engines also gave the same results and units with it off on
every input of the ten language grammars.

## Axes Measured

| Axis | Workloads | Result |
|:--|:--|:--|
| Time | — | Not measured. Parse time needs a measurement window, and the next window times the setting. Record 037 measured the fusion in the closure engine and the generated parsers at 2–6% faster parses |
| Allocations, bytes allocated | The inputs of the language-grammar matrix, every API | With the setting off, 1.35 MB and 69 more allocations for `csv` `Parse`, 1.54 MB and 80 for `csv` `ParseValue`, 1.22 MB and 57 for `json` `Parse`, 1.31 MB and 57 for `json` `ParseValue`, and 49 KB and 2 for `python` `ParseValue`; none elsewhere and none in recognition |
| Retained memory | `ParseValue` | 1.54 MB and 79 objects more for `csv`, 1.28 MB and 55 more for `json` and 49 KB more for `python` with the setting off; elsewhere within the part's noise (at most ±160 bytes and ±3 objects) |
| Generated Go source | All eleven grammars | 551 (`cue`) to 20,270 (`duckdb`) bytes larger with the setting off; `text-compare`, which calls no concat, is unchanged |
| Stripped Go binary | All eleven grammars | 0 to 33,024 bytes larger with the setting off |
| Generated TypeScript source | All eleven grammars | 585 (`csv`) to 22,952 (`duckdb`) bytes larger with the setting off |
| Compile steps | All eleven grammars | 83 (`csv`) to 5,148 (`duckdb`) more steps with the setting off |

The figures are those of the `speed` profile. The `memory` and `size` profiles give the same figures, except that the
Go binary of `csv`, `golang` and `json` grows by 0 bytes instead of 16,512, a difference of one page of the linker.

## Decision

Adopted in every profile, where it stays on. With it off, every measured axis is worse or unchanged: the parsers
allocate and retain the lists that the fusion leaves out, and the generated source, the binary and the compile steps
grow, since the plain form builds each argument's list and then copies it.

## Correction of 2026-11-30

The retained memory above was measured after one collection. A collection moves the values of a `sync.Pool` to a
victim cache, which stays live until the next collection, so the figures counted the scratch memory that a parser
keeps in a pool for its next parse as memory that the parse retains. The measurement now collects until the pools are
empty (`LiveHeap` of `internal/bench/allocs`, [record 160](160-the-typed-direct-rules-setting.md)). Measured that way
on `46c8cd728`, the setting changes the retained memory by at most 176 bytes and 3 objects, in both directions, the
part's noise: the 1.54 MB, 1.28 MB and 49 KB above were the pooled scratch memory of the parsers with the setting off,
not values that they keep. The decision stands on the other axes, every one worse or unchanged with the setting off.
