# 179. The Fused-Fields Setting

- **Status**: Adopted
- **Date**: 2026-12-05
- **Mechanisms**: [A320](../mechanisms/A320-struct-literal-field-lowering.md)
- **Flags**: `fused-fields`
- **Decides**: `fused-fields` adopted

## Problem and Mechanism

An action that builds a struct literal sets each field and covers its value,
so that the struct's range grows over the field. The lowering of the action
expressions in the VM lowering package, which makes the action programs of the
closure engine and both VMs, already emitted the two as one instruction,
`TField`, in place of `TSetField` followed by `TCover`. That choice of
instructions had no control, so its effect could not be compared or bisected
from the same source.

The setting `fused-fields` (backend) is now that control. It is a parameter of
the bytecode lowering and of the last step of the closure engine, which keeps
it in its module and passes it to the lowering of the action programs when it
builds a family of rules. Off, each field is the two instructions. Its witness
is the corpus case `struct literals` of the backend-claims test: on, the action
of its rule `pair` has two `TField`; off, it has two `TSetField` and two
`TCover`.

A second change was considered: letting a field of a fresh struct literal
append to the field list without searching it for the name. It changes no
count of instructions or allocations, only a comparison of names per field,
and without a timing there is nothing to show for it, so it was not made.

## Reproduction

```sh
go test -run 'TestActionEmitFuses' ./internal/backend/vmlower
go test -run 'TestBackendClaims$|TestBuildSettings' ./internal/testing/opttest
```

The first checks the fusion and its off form in the lowering. The second
checks that the setting changes the parsers of its witness on every engine and
that the engines give the results and units of the default build with it off,
on every case of the corpus. The instruction counts below came from temporary
counters in the instruction loop of `ActionProgram.run`, not part of the
change, over the full benchmark inputs with the setting on and off.

## Axes Measured

Instructions of action programs in one parse of each full benchmark input, the
same on the closure engine and both VMs. The evaluations do not change.

| Workload | Instructions, off | Instructions, on | Fewer |
|:--|--:|--:|--:|
| JSON | 277,660 | 240,342 | 37,318 |
| CSV | 85,025 | 80,023 | 5,002 |
| XML | 286,535 | 251,685 | 34,850 |
| Arith_OperatorsRule | 297,653 | 232,778 | 64,875 |
| Minilang | 125,437 | 105,634 | 19,803 |
| Outline | 144,835 | 134,835 | 10,000 |

| Axis | Workloads | Result |
|:--|:--|:--|
| Results, units | The corpus of the backend-claims test, every case with the setting off | Identical |
| Allocations | `testing.AllocsPerRun` of a parse of each input above, per engine | Unchanged: on and off differ by at most one object, as do repeated runs |
| Time | — | Not measured |

## Decision

Adopted in every profile, where it stays on. It saves one instruction for each
field of a struct literal that an action builds and changes no result or
unit.
