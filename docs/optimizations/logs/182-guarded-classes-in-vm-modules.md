# 182. Guarded Classes in VM Modules

- **Status**: Adopted
- **Date**: 2026-12-06
- **Mechanisms**: [M010](../mechanisms/M010-first-character-dispatch.md), [G270](../mechanisms/G270-fused-vm-instructions.md)
- **Flags**: `guarded-classes`
- **Decides**: `guarded-classes` adopted

## Problem and Mechanism

A guard of a choice peeks the next character and tests it against the first characters of each
alternative. When the guarded alternative begins with a class, the VMs peeked the same character
again, tested it against the class the guard had already tested, and advanced by its size. The
generated Go parsers have left out that second read since `guarded-classes` (record 112), but the
pass applies only to functions in the ordinary form, and the VMs ran every parse on a module lowered
for Documents until their ordinary modules (record 174).

The VMs' target of the Flow passes now prints the form of `guarded-classes`: the guard's peek keeps
the size of the character, and the class becomes an advance by that size. Both are operations that
the VMs already run, so the instruction set does not change. The pass still applies to the
functions in the ordinary form only, so the module of Documents and traced or profiled parses keeps
the class's own peek and test.

The class that builds a terminal node was one fused instruction (`MATCHCLASSNODE`), and its guarded
form is four: the start position, the advance, the text and the terminal node. The value-free class
was a fused match and advance, and its guarded form is an advance followed by the jump out of the
alternative. The decoder of the VMs fuses both runs (mechanism G270), so that a guarded class costs
no more dispatches than the class it replaces.

## Reproduction

```sh
go test -run 'TestGuardedClassesKeepTheEngines|TestBuildSettingsKeepTheEngines|TestBackendClaims' ./internal/testing/opttest
go test -run 'TestFlowTableFollowsGoNodeTable|TestGuardedClass' ./internal/backend/codegen/golang/print
go test -run 'TestVMFusionPinned' ./internal/runtime/engine
```

The engine test compares, over grammars whose guarded alternatives begin with classes of one and
several bytes, of invalid UTF-8 and of truncated sequences, both VMs with the closure engine, and
every engine with the setting off. The generator test compares the VMs' ordinary Node tables with
those of the generated Go parsers, and the fusion test compares the fused runs with the unfused
body and fails unless the parses run both new kinds.

## Axes Measured

Per byte of the bench workloads, exact counts taken with counters of a scratch build, in a parse
of the recursive VM from scratch of the quarter-size input with byte positions: the dispatches,
and the reads of a character by the parser's `Peek`, each of which the class test follows.

| Workload | Dispatches off | Dispatches on | Change | Peeks off | Peeks on | Change |
|:--|--:|--:|--:|--:|--:|--:|
| JSON | 8.555 | 8.514 | −0.5% | 1.170 | 1.129 | −3.5% |
| CSV | 5.247 | 5.247 | 0 | 0.883 | 0.883 | 0 |
| XML | 9.381 | 9.381 | 0 | 1.176 | 1.176 | 0 |
| Arith_OperatorsRule | 7.868 | 7.868 | 0 | 1.401 | 1.401 | 0 |
| Arith_LeftRec | 15.805 | 15.805 | 0 | 2.291 | 2.291 | 0 |
| Minilang | 28.825 | 28.255 | −2.0% | 2.085 | 1.511 | −27.5% |
| Recovery | 28.139 | 27.581 | −2.0% | 2.063 | 1.501 | −27.2% |
| Outline | 12.260 | 12.260 | 0 | 1.491 | 1.491 | 0 |

The workloads without a change have no choice whose guarded alternative begins with a class that
the pass rewrites. Without the two new fused runs, the guarded node classes of Minilang added
dispatches (28.835 per byte). Time is not measured yet; the next measurement window times the
setting.

## Decision

Adopted on both VMs, as on the generated Go parsers, where record 136 measures it. The setting keeps the units, results, errors
and expectations of every parse and leaves out a read and a test of a character that the guard has
read and tested.
