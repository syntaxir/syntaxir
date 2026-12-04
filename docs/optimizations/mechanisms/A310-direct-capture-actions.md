<!-- generated:facts -->
# A310: Direct Capture Actions

- **Classification**: optimization ([design record 080](../../design/records/080-optimization-management.md))
- **Path scope**: Rule actions that return one of their captures
- **Every parser of**: closure, recursive VM, iterative VM

| Control | Kind | Default | Profiles | State | Backends | Record |
|:--|:--|:--|:--|:--|:--|:--|
| `sxir_reference_action_direct` | reference build tag | — | — | — | closure, recursive VM, iterative VM | [178](../logs/178-direct-capture-actions.md) |
<!-- /generated:facts -->

A rule action that only returns one of its captures (`=> $x`) needs no
evaluation: its value is the value of that capture. The engines take it from
the capture slot when the rule finishes, without running the action program.

## Mechanism and Invariants

The lowering of the action expressions makes such an action the program
`TCap` of the capture's slot into a register, then `TRet` of that register.
When the engine sets a rule's action (`Rule.SetAction`) it recognizes exactly
that program and keeps the slot. When the rule finishes, the value is the
slot's value with its box opened, made into a node by `Parser.ActionValue`,
the same function that finishes the result of an evaluated program
(`ActionResult`): an absent capture stays absent, a node is published
(its `Fresh` mark cleared), and a value that travels boxed is boxed again with
the range of the action's input. The program counts no units, makes no node
and cannot fail, so skipping it changes no result, unit, error or event.

The program's registers are not taken. The memory count includes the
capacity of the register files, which can therefore be smaller in a parse whose
largest action needs fewer registers than a capture action.

## Scope

Rule actions in the closure engine and both VMs. The actions of the lines of an
Operators Rule are evaluated as before. The generated parsers print their
actions as code and evaluate no action programs, so the mechanism does not
reach them.

## Controls and Measurements

The reference build `sxir_reference_action_direct` evaluates every action
program. The `capture actions` case of the corpus of the backend-claims test
is its witness: it returns a node, a boxed value and an absent capture. Record 178 counts the evaluations and
instructions that the mechanism removes on the benchmark workloads.

## Evidence and Implementation

Evidence records: [178](../logs/178-direct-capture-actions.md).

Source owners: [`Rule.SetAction` and
`Parser.ActionValue`](../../../internal/runtime/state/eval.go),
[`Rule.Finish`](../../../internal/runtime/state/runtime.go),
[`ActionProgram.capturedSlot`](../../../internal/runtime/state/action_run.go).

The [comparison policy](../../design/records/024-optimization-mechanism-controls.md)
distinguishes same-source controls, historical changes and full checkpoints.

Related mechanisms: [A040](A040-action-operand-scratch.md).

[Optimization Catalog](../README.md)
