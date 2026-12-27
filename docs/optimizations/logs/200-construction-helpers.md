# 200. Construction Helpers

- **Status**: Implemented
- **Date**: 2026-12-12
- **Mechanisms**: [G400](../mechanisms/G400-construction-helpers.md)
- **Flags**: `construction-helpers`
- **Decides**: `construction-helpers` adopted

## Problem and Mechanism

A typed Go parser prints the context of every action as a composite literal that a library call places
in the parser, and the string cell of every token as a call whose arguments repeat the text of the
input up to the position. Both forms are long and occur once per rule with an action and once per
token: on the DuckDB grammar the size profile prints 422 contexts and 887 cells.

With `construction-helpers` the printer prints the context as `p.UseCtxFrom(start)` and the cell of the
text of the input from start to the position as `p.NewMatchText(start)`, with the forms
`NewMatchTextV`, `NewMatchOrdinaryText` and `NewMatchOrdinaryTextV` for the other forms of the cell that
the printer picks
([construction helpers](../mechanisms/G400-construction-helpers.md)). The library functions do what the
printed form does, in the same order.

## Reproduction

```sh
go test -run 'TestSizeHelpersForms' ./internal/backend/codegen/golang/print
go test -run 'TestOptimizationDisabledUnits/(construction-helpers|all)$' ./internal/backend/codegen/golang/print
go test -run 'TestUseCtxFrom|TestNewMatchText' ./pkg/runtime/libgo
go build -gcflags=-m=2 ./pkg/runtime/libgo 2>&1 | grep -E 'inline \(\*TParser\)\.(UseCtxFrom|NewMatch(Ordinary)?Text)'
```

## Axes Measured

| Axis | Workloads | Result |
|:--|:--|:--|
| Generated size | DuckDB `parser.go`, size profile, after `guard-helpers` | 1,619,557 B to 1,570,915 B (-48,642 B, -3.0%) |
| Compute units, results | The ten language grammars and DuckDB | Equal with the setting on and off |
| Inlining | `UseCtxFrom` | Inlines into the generated parser |
| Inlining | `NewMatch...Text` | Does not inline: the call of `Text` and the cell's construction exceed the budget, so each token's cell is one call more than the printed form |
| Time | The ten language grammars | Not measured: it waits for a timing window on the reference machine |

## Decision

On in the size profile and off in the others. The cell of a token costs one more call, which the size
profile accepts if its time stays within the rule of record 136 (at most 3% as a geometric mean); the
timing window of the size profile as a whole decides it. Until that window has measured the parse time,
the flag stays in the size profile on trial: a window that finds the size profile slower than the
rule allows removes it, and the record is then amended.
