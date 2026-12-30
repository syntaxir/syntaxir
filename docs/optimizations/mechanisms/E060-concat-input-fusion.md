<!-- generated:facts -->
# E060: Concat Input Fusion

- **Classification**: optimization ([design record 080](../../design/records/080-optimization-management.md))
- **Path scope**: Eligible inputs of concat
- **An eligible subset, named under Scope, of**: closure, recursive VM, iterative VM, Go Node, Go recognizer, typed Go, TypeScript

| Control | Kind | Default | Profiles | State | Backends | Record |
|:--|:--|:--|:--|:--|:--|:--|
| `concat-fusion` | setting (action pass) | on | speed on, memory on, size on | adopted (speed, memory, size) | closure, recursive VM, iterative VM, Go Node, Go recognizer, typed Go, TypeScript | [159](../logs/159-the-concat-fusion-setting.md) |
<!-- /generated:facts -->

Nested `list`, `map` and `concat` calls can build lists only for an outer concat
to copy their elements. Fusion appends those elements directly to the final
collection.

## Mechanism and Invariants

Every concat argument must be a supported list/map/concat call. Mixed arguments
stay general, preserving argument evaluation and error order. Closure evaluation
and generated emitters push elements directly; VM expression instructions use
list begin/push/map/end operations. The final published list still owns its
copied-out storage.

## Scope

Eligible action expressions in closure, both VMs, generated Go Node,
typed Go and TypeScript. It does not suppress map lambdas or arbitrary
list-producing actions.

## Controls and Measurements

`concat-fusion` off makes the lowering of the action expressions build every
concat call as written: each argument builds its list, and concat copies the
elements of the lists in order. The Action module is the only place where the
decision is made, so the setting acts on the closure engine, both VMs and the
generated parsers alike. Results, errors and compute units stay the same: a
fused concat counts the units of the lists it does not build. It counts each
of them once all its elements are gathered, where the list would be made, so an
action that fails before that counts nothing for it, as without fusion. The
exception is a `map` of a projected capture, whose elements cannot fail: its
visits and its list count before its elements are pushed. A parse that does not
build the lists also counts less memory, so a `Memory` limit can end it later or
not at all. Bisection asks about each concat call that can be fused, by rule and
action site. The projected repetitions that a fused concat reads stay
projected, as the specification defines them. Record 159 measures the setting
within each profile.

## Evidence and Implementation

Historical record 037 reports JSON allocation volume from 21.4 to 20.0 MB and
CSV from 15.6 to 14.0 MB in closure/generated paths. Record 044 ports fusion and
native text comparisons to VMs with timing within roughly 3%. These results do
not establish a current isolated effect in all targets.

Evidence records: [037](../logs/037-no-intermediate-lists-in-concat.md),
[044](../logs/044-changes-36-and-37-in-the-vms-instruction-set-2.md),
[159](../logs/159-the-concat-fusion-setting.md).

Packages: `internal/middleend/actionlower` (the fused lowering and the setting) and `internal/runtime/state`
(the element pushes of the engines).

The [comparison policy](../../design/records/024-optimization-mechanism-controls.md)
distinguishes same-source controls, historical changes and full checkpoints.

Related mechanisms: [A040](A040-action-operand-scratch.md).

Related designs: [Projected Repetitions](../../design/implementation/projected-repetitions.md).

[Optimization Catalog](../README.md)
