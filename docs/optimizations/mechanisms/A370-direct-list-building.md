<!-- generated:facts -->
# A370: Direct List Building

- **Classification**: optimization ([design record 080](../../design/records/080-optimization-management.md))
- **Path scope**: Repetitions whose elements a map of the action reads, and concats of one list
- **An eligible subset, named under Scope, of**: closure, recursive VM, iterative VM, Go Node, TypeScript

| Control | Kind | Default | Profiles | State | Backends | Record |
|:--|:--|:--|:--|:--|:--|:--|
| `direct-lists` | setting (pass) | off | speed off, memory off, size off | experiment | closure, recursive VM, iterative VM, Go Node, TypeScript | [238](../logs/238-the-direct-lists-setting.md) |
<!-- /generated:facts -->

The action `concat(list($first), map($rest, (e) => e.$r))` reads the list of a repetition only to put its elements into
another list, as does `map($as, (x) => x.$a)` alone. As written, the repetition gathers its elements on the working stack,
copies them into a list with a node of its own, and the action gathers them again and copies them into its list. With
the setting, the elements stay on the stack until the rule ends, and the repetition copies them into no list.

The action of a rule that calls another often has `concat($ms)`, where the called rule's action has made the list `ms`.
As written, it makes an equal list with a copy of the elements. With the setting, the value is `ms` itself. Where the list can
differ from `ms`, as when `ms` is the value of a repetition, only the node is new.

## Mechanism and Invariants

An analysis of the rules finds the captures whose list is read once, by the action that ends the rule, and only for its
elements ([Direct Lists](../../../spec/core-ir/actions.md)). At the end of the loop of such a capture, the parser takes a
list node of its own and gives it the part of the stack as its elements. The capture holds that node, so an action reads
it as any other list.

- The node and its elements end with the call of the rule. The conditions of the analysis leave no reader that could keep
  them: no value, memo entry, error or event has them. Loading a bytecode module checks the same of its instructions.
- The lists held at once form a stack beside the working stack. The end of a call drops the lists held since it began, and a
  backtracking point those held since it was entered. A recursive rule holds a node for each list at each depth.
- When the working stack moves to a larger array, a held list keeps reading the array it was made on until it is dropped.
- A reader takes the elements without room behind them, so an append copies them and writes nothing over the stack.

- `concat(x)` equals `x` where an action's `list`, `concat`, `map` or `filter` made `x` of elements that all have a range:
  the range of both covers the elements. An empty list has the place of the action as its range, so an empty `x` or nil makes
  a new one. The actions count the same units as for the copy.
- Every other `concat(x)` of one list or tuple makes a list node of its own that holds the elements of `x` where they are.
  Nothing changes the elements of a value once it is made, so two values can hold them.
- An action that takes one list twice gives one node in both places, where copies are two nodes. The specification leaves
  open which of the two a result has ([Identity](../../../spec/runtime/nodes.md#identity)).

## Scope

Held lists: the closure engine, both VMs and the Node table of generated Go parsers. Lists taken as they are: both VMs, the
Node table of generated Go parsers and TypeScript. The closure engine runs the same actions for Documents, so it copies.
Neither acts in Documents: a Document keeps the list of a repetition for its reuse, and its lists can be chunked or shifted. A
parse that observes the calls of rules, a hot walk of a repetition that shares its list with the walks before it, and a
repetition that a scan site records keep their lists.

Lists are held whether `concat-fusion` is on or off: it decides only whether the `map` that reads one makes a list of its
own.

## Controls and Measurements

`direct-lists` is off in every profile until its effect is measured. Results, errors and compute units are the same with
and without it. A parse counts less memory by the dropped lists, so a parse that a `Memory` limit ends can succeed with the
setting. A list held inside others counts 16 bytes more than a list that is made, so a deeply nested parse can also need
more.

## Evidence and Implementation

Evidence records: [238](../logs/238-the-direct-lists-setting.md).

Packages: `internal/ir/core` (the analysis), `internal/middleend/corepass` (the pass), `internal/middleend/flowlower` and
`internal/backend/closure` (the loops), `internal/middleend/actionlower` (the actions), and `internal/runtime/state` and
`pkg/runtime/libgo` (the held lists).

Related mechanisms: [E060](E060-concat-input-fusion.md), [A350](A350-direct-list-fields.md).

Related designs: [design record 101](../../design/records/101-per-rule-printed-node-constructors.md).

[Optimization Catalog](../README.md)
