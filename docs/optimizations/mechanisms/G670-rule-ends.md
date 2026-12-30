<!-- generated:facts -->
# G670: Rule Ends

- **Classification**: optimization ([design record 080](../../design/records/080-optimization-management.md))
- **Path scope**: Rules of generated Go Node parsers that make a value, except Operators Rules
- **An eligible subset, named under Scope, of**: Go Node

| Control | Kind | Default | Profiles | State | Backends | Record |
|:--|:--|:--|:--|:--|:--|:--|
| `rule-ends` | setting (flow pass) | off | speed off, memory off, size off | opt-in | Go Node | [247](../logs/247-rule-ends.md) |
<!-- /generated:facts -->

A rule whose body matched makes its value: from an action, a splice, a tuple or its one element, with its captures and
its node type. The library's general end tests the entry of the rule in the rule table for each of these at every call.
With `rule-ends`, a generated Go Node parser ends each rule in a function of its own, in which those facts are fixed.

## Mechanism and Invariants

The Flow lowering writes the end of a rule from its Core IR (`flowlower`, the form `lowerdata.End`), as it writes the
finish of a flat rule. The form of the action expression decides what finishing its result takes:

| Result | Its finish |
|:--|:--|
| A struct literal | The struct takes the range of the rule. The action neither records it nor widens it over its fields |
| A list or a tuple that the action makes, or any result of an action that records no value made | A node is final as it is, and another value is boxed |
| A length, a text, a comparison or a constant | Boxed |
| Any other | The general finish, which searches the structs that the action recorded |

An end takes the value of the body, the frame of the captures and the start. It reads each capture by its slot and passes
the range to the library as arguments, and the failure of its action is a branch of its own.

The value, the errors and the compute units are those of the general end. Building a value counts nothing, and the units
of an action are those of its function, which is the same in both.

## Scope

Every rule of a Node table that makes a value, plain, memoized or left-recursive, except an Operators Rule: the runtime
folds the value that its action takes. The top call of the start rule of a stream makes no value and does not run the
end. Typed Go prints the finish of its flat rules in place already.

## Controls and Measurements

The setting `rule-ends` is off in every profile.

## Evidence and Implementation

`TestRuleEnds` compares the parsers with the engine on a rule for each form of an end, with and without source
information, for a Document and with observability, and compares the compute units. Parsers whose ends lose the range of a
struct or the node type of a scope must differ.
`TestRuleEndsCorpus` compares the parsers of the corpus with the engine.

`TestRuleEndsAgree` compares the parsers with and without the setting on the smallest limits, the trace and the edits of
a Document. `TestRuleEndsMemory` compares the memory count, the storage of nodes and the memo; a parser whose ends drop
nothing must hold more. `TestRuleEndsStreams` compares streams with the engine; a library that runs the end of the
start rule at its top call must differ. `TestRuleEndsStreamMemory` compares the memory of streams.

Evidence records:
[247](../logs/247-rule-ends.md).

Source owners: the Flow lowering package, the Flow planning package and the Go printer package.

Related mechanisms: [M050](M050-plain-rule-calls.md), [A310](A310-direct-capture-actions.md).

[Optimization Catalog](../README.md)
