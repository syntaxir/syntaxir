# 198. Guard Helpers

- **Status**: Implemented
- **Date**: 2026-12-12
- **Mechanisms**: [G380](../mechanisms/G380-guard-helpers.md)
- **Flags**: `guard-helpers`
- **Decides**: `guard-helpers` adopted

## Problem and Mechanism

A generated Go parser prints the first-character guard of an alternative, and the expectation that its
failure records, in full: a condition over the character that was read, the call that records the
expectation at the position, and the jump to the next alternative. Together they are four to six lines
and about a hundred bytes, and a keyword-heavy grammar has one at every alternative that begins with a
keyword. On the DuckDB grammar the size profile prints 1,500 of them.

With `guard-helpers` the printer prints a guard of one or two characters as one call of the library,
`p.GuardRunes(more, ch, a, b, depth, id)`, and the test that a character belongs to a class of one or
two characters as `p.RejectRunes(more, ch, a, b, negated, id)`; a guard on a literal's first character
is `p.GuardCharOrdinary(want, fold, depth, id)`. The call tests the condition, records the expectation
if the condition holds and returns whether it did, so the printed statement keeps only the jump
([guard helpers](../mechanisms/G380-guard-helpers.md)). A guard of another form, with more than two
characters, ranges or a message expectation, is printed as before.

## Reproduction

```sh
go test -run 'TestSizeHelpersForms' ./internal/backend/codegen/golang/print
go test -run 'TestOptimizationDisabledUnits/(guard-helpers|all)$' ./internal/backend/codegen/golang/print
go test -run 'TestGuardRunes|TestRejectRunes|TestGuardCharOrdinary' ./pkg/runtime/libgo
go build -gcflags=-m=2 ./pkg/runtime/libgo 2>&1 | grep -E 'inline \(\*Parser\)\.(GuardRunes|RejectRunes)'
```

## Axes Measured

| Axis | Workloads | Result |
|:--|:--|:--|
| Generated size | DuckDB `parser.go`, size profile, without limit controls | 1,668,247 B to 1,619,557 B (-48,690 B, -2.9%) |
| Compute units, results | The ten language grammars and DuckDB | Equal with the setting on and off |
| Inlining | `GuardRunes`, `RejectRunes` | Both inline into the generated parser; the failure of each is a call that stays out of line |
| Time | The ten language grammars | Not measured: it waits for a timing window on the reference machine |

## Decision

On in the size profile and off in the others. The setting prints the same parser logic in less text, so
it belongs with the profile that is named for size; whether its cost in time on the failure path of a
guard stays within the rule of record 136 for the size profile (at most 3% as a geometric mean) is
decided by the timing window of the size profile as a whole. Until that window has measured the
parse time, the flag stays in the size profile on trial: a window that finds the size profile slower than the
rule allows removes it, and the record is then amended.
