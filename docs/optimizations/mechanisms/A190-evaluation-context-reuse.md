<!-- generated:facts -->
# A190: Evaluation Context Reuse

- **Classification**: optimization ([design record 080](../../design/records/080-optimization-management.md))
- **Path scope**: Evaluation of actions
- **Every parser of**: closure, recursive VM, iterative VM, Go Node, Go recognizer, typed Go, TypeScript
- **Controls**: none yet; a release needs a control on every backend the mechanism acts on
<!-- /generated:facts -->

Every action and predicate needs an evaluation context, but its scratch identity
is not part of the grammar result. Reusing one per parser avoids allocating a
context at every evaluation.

## Mechanism and Invariants

Each evaluation refreshes the rule range, captured values and environment for the current
evaluation. Nested lambda calls use their own preserved context when required.
No context reference may outlive its allowed evaluation scope; values returned
by constructors retain separate ownership.

## Scope

Per-parser context reuse in closure, both VMs, generated Go Node/typed
Go and TypeScript. TypeScript reuses within one invocation, not across parser
calls.

## Controls and Measurements

No maintained same-source fresh-context-only control exists.

## Evidence and Implementation

Record 010 combines context reuse with token substring sharing and reports
reduced allocation counts. That combined result cannot assign a separate context
speedup, and direct typed code may avoid the context entirely.

Evidence records:
[010](../logs/010-zero-copy-token-text-reusable-evaluation-context.md).

Source owners: the engine state package, the generated-parser library (`pkg/runtime/libgo`), and the TypeScript library of the code generator.

The [comparison policy](../../design/records/024-optimization-mechanism-controls.md)
distinguishes same-source controls, historical changes and full checkpoints.

Related mechanisms: [A040](A040-action-operand-scratch.md).

[Optimization Catalog](../README.md)
