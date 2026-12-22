<!-- generated:facts -->
# M050: Plain Rule Calls

- **Classification**: optimization ([design record 080](../../design/records/080-optimization-management.md))
- **Path scope**: Calls of rules that are neither captured nor memoized
- **An eligible subset, named under Scope, of**: closure, recursive VM, iterative VM, Go Node, Go recognizer, typed Go, TypeScript

| Control | Kind | Default | Profiles | State | Backends | Record |
|:--|:--|:--|:--|:--|:--|:--|
| `plain-calls` | setting (build) | on | speed on, memory on, size on | adopted (speed, memory, size) | closure, recursive VM, iterative VM, Go Node, Go recognizer, typed Go, TypeScript | [153](../logs/153-the-plain-calls-setting.md) |
<!-- /generated:facts -->

Unmemoized rules without captures do not need the full memo lookup,
capture-frame switch and generic rule dispatch on every call.

## Mechanism and Invariants

`rule.plain` excludes left-recursion leaders and requires no capture slots and
no ordinary memoization. `invokePlain` leaves the caller's frame current while
preserving depth accounting, cuts, environment rollback, recovered errors and
result finalization. Call sites known to be plain bypass the memo decision. The
iterative VM combines the plain call with its body frame; generated Go and
TypeScript emit rule-specific wrappers. Document parsing still memoizes
transient rules and must take the appropriate Document route. A
[threshold rule](M210-threshold-entries.md) is never plain: its calls isolate
their expectations and may store their result. Generated Go folds those parts
into the method of the call where a plain rule would have its method.

## Scope

Eligible plain-call routes exist in closure, recursive VM, iterative VM,
generated Go Node/recognition, typed Go and TypeScript. Typed direct bodies are
a broader generator specialization described separately.

## Controls and Measurements

`plain-calls` off makes the build of the Core IR leave every rule's calls on
the call protocol: no rule is plain, so the closure engine, both VMs and the
generated Node and recognizer parsers call each rule through the memo decision
and the capture frame, and the rule table of a compiled module marks no rule
plain. The memo policy is unchanged: a rule that was plain is still not
memoized outside Documents. A typed Go rule keeps its wrapper, which the typed
table gives every rule but a left-recursion leader whatever the setting.
Bisection asks about each rule. Record 153 measures the setting within each
profile.

## Evidence and Implementation

Records 019/024/034 measure simpler runtime calls; 038/042/043/046 measure
direct call-site or wrapper refinements. For example, 034 reports iterative JSON
recognition from 18.4 to 14.5 ms, and 046 reports 0.3–6% generated improvements.
These are successive historical comparisons, not independently additive current
effects.

Evidence records:
[019](../logs/019-a-plain-call-path-for-unmemoized-rules-without-captures.md),
[021](../logs/021-changes-18-and-19-in-the-generated-parsers.md),
[024](../logs/024-the-plain-call-path-in-the-iterative-vm.md),
[034](../logs/034-one-frame-per-plain-call-in-the-iterative-vm.md),
[038](../logs/038-calling-plain-rules-directly-from-closure-call-sites.md),
[042](../logs/042-generated-calls-of-plain-rules.md),
[043](../logs/043-direct-calls-of-plain-rules-in-the-vms.md),
[046](../logs/046-direct-calls-of-plain-rules-in-generated-parsers.md),
[060](../logs/060-direct-rules-in-the-typed-runtime.md),
[153](../logs/153-the-plain-calls-setting.md).

Source owners: the plain-rule facts in the front end's check package, the decision in
the build of the Core IR (the front end's elaborate package),
[`parser.invokePlain`](../../../internal/runtime/state/runtime.go),
[`plainCallFrame`](../../../internal/runtime/vm/ivm.go), [`plain call
emission`](../../../internal/backend/codegen/golang/print/generator.go),
[`Generator.plainCall`](../../../internal/backend/codegen/typescript/print/generator.go).

The [comparison policy](../../design/records/024-optimization-mechanism-controls.md)
distinguishes same-source controls, historical changes and full checkpoints.

Related mechanisms: [A030](A030-parser-frame-reuse.md), [A270](A270-shared-empty-capture-frame.md).

Related designs: [Transient Rule Memo Policy](../../design/implementation/transient-rule-memo-policy.md).

[Optimization Catalog](../README.md)
