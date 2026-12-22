<!-- generated:facts -->
# M210: Threshold Entries

- **Classification**: optimization ([design record 080](../../design/records/080-optimization-management.md))
- **Path scope**: Rules that call no rule and hold a repetition without an upper bound that no site record answers, a #recover or operator parts
- **Every parser of**: closure, recursive VM, iterative VM, Go Node, Go recognizer, typed Go, TypeScript

| Control | Kind | Default | Profiles | State | Backends | Record |
|:--|:--|:--|:--|:--|:--|:--|
| `threshold-store-all` | setting (build) | off | speed off, memory off, size off | experiment | closure, recursive VM, iterative VM, Go Node, Go recognizer, typed Go, TypeScript | [229](../logs/229-the-threshold-store-all-control.md) |
<!-- /generated:facts -->

A rule that calls no rule is transient: a parse outside a Document evaluates it at every call. A
threshold rule is such a rule whose evaluation can go far from its start without a site record that
answers it: its body holds a repetition without an upper bound, a `#recover` or the parts of an
Operators Rule. The language stores the evaluations of a threshold rule that went far, so that the
alternatives that call the rule from one start share one long evaluation.

## Mechanism and Invariants

The build of the Core IR marks the threshold rules
([Threshold Entries](../../../spec/runtime/parsing.md#threshold-entries)). An evaluation of one is
**long** when a repetition without an upper bound that consumed input ends 16 position units or more
past the start of the evaluation, or the skip of a `#recover`, an operand or the application of an
operator part does. A parse that reads no Document and inserts no missing token stores the result of
a long evaluation in the memo and marks its start in the **start table**, one bit for each unit of
the input that the backend addresses; a call of a threshold rule looks an entry up only at a marked
start. An evaluation that is not long stores nothing and marks nothing, and it examined fewer than 16
position units inside its repetitions, skips and operator parts.

The decisions depend only on the positions in position units, so the stores, the lookups and the
compute units are the same on every backend; the Memory count of the start table follows the unit of
the backend.

## Scope

Every backend: the closure engine, both VMs, the generated Go Node, typed and recognizer parsers and
the TypeScript parsers. Documents and parses that insert missing tokens memoize a threshold rule at
every call instead, and the start rule of a stream keeps no entry at its top call.

## Controls and Measurements

The policy is part of the language, so no setting turns it off. `threshold-store-all` makes every
evaluation of a rule long, as with a threshold of 0 position units; bisection asks about each
threshold rule. The tests of the engine and of the generated parsers compare the results, the stores
and the units of every backend just below, at and above the threshold, in bytes and in code points.

## Evidence and Implementation

Record [229](../logs/229-the-threshold-store-all-control.md) introduces the control. The design is
[design record 097](../../design/records/097-threshold-entries-for-leaf-rules.md).

The elaboration of the Core IR decides the threshold rules; the Flow IR tests the end of each
repetition, skip and operator part of their bodies (`flow.reach`); the call of a threshold rule is
the `threshold` composition of the Exec IR, which the engine's parser state, the Go library and the
TypeScript library run. A generated Go parser prints the call of a threshold rule without captures
around a direct evaluation of the rule, as it prints the call of a plain rule
([M050](M050-plain-rule-calls.md)): the lookup at a marked start and the store of a long evaluation
are the parts of the same composition, so the entries and the units are those of the library's call.

[Optimization Catalog](../README.md)
