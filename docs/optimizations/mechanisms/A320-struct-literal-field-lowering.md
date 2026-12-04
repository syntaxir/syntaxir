<!-- generated:facts -->
# A320: Struct-Literal Field Lowering

- **Classification**: optimization ([design record 080](../../design/records/080-optimization-management.md))
- **Path scope**: Fields of struct literals in action programs
- **Every parser of**: closure, recursive VM, iterative VM

| Control | Kind | Default | Profiles | State | Backends | Record |
|:--|:--|:--|:--|:--|:--|:--|
| `fused-fields` | setting (backend) | on | speed on, memory on, size on | adopted (speed, memory, size) | closure, recursive VM, iterative VM | [179](../logs/179-the-fused-fields-setting.md) |
<!-- /generated:facts -->

An action that builds a struct literal sets each of its fields and covers the
value of the field, so that the struct's range grows over it. The lowering of
the action expressions emits the two as one instruction.

## Mechanism and Invariants

The lowering of a field of a struct literal makes `TSetField`, which sets the
field, then `TCover`, which widens the cover range of the struct over the
field's value and records whether one was covered. When the cover follows the
field at once, reads the same struct and value, keeps its result in the
register it reads, and no jump goes to it, the lowering emits `TField`, which
does both. `TField` sets the same field and computes the same cover as the two
instructions, so the struct, its range, the units and the events are
unchanged; only the number of instructions differs.

## Scope

The action programs of the closure engine and both VMs, which the same lowering
makes (`vmlower.ActionProgram`). The generated parsers print struct literals as
code and are not affected.

## Controls and Measurements

The setting `fused-fields` (backend) is a parameter of the bytecode lowering
and of the last step of the closure engine, which passes it to the lowering of
the action programs when it builds a family of rules. Off, every field is the
two instructions. The `struct literals` case of the corpus of the
backend-claims test is its witness. Record 179 counts the instructions on and
off on the benchmark workloads.

## Evidence and Implementation

Evidence records: [179](../logs/179-the-fused-fields-setting.md).

Source owners: [`actionCompiler.emit`](../../../internal/backend/vmlower/action.go),
[`TField`](../../../internal/runtime/state/action_run.go).

The [comparison policy](../../design/records/024-optimization-mechanism-controls.md)
distinguishes same-source controls, historical changes and full checkpoints.

Related mechanisms: [A040](A040-action-operand-scratch.md), [A310](A310-direct-capture-actions.md).

[Optimization Catalog](../README.md)
