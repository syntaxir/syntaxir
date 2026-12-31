<!-- generated:facts -->
# G670: Rule Ends

- **Classification**: optimization ([design record 080](../../design/records/080-optimization-management.md))
- **Path scope**: Rules of the Node and recognizer tables of generated Go parsers that make a value
- **An eligible subset, named under Scope, of**: Go Node, Go recognizer, typed Go

| Control | Kind | Default | Profiles | State | Backends | Record |
|:--|:--|:--|:--|:--|:--|:--|
| `rule-ends` | setting (flow pass) | on | speed on, memory on, size on | adopted (speed, memory, size) | Go Node, Go recognizer, typed Go | [247](../logs/247-rule-ends.md) |
<!-- /generated:facts -->

A rule whose body matched makes its value: from an action, a splice, a tuple or its one element, with its captures and
its node type. The library's general end tests the entry of the rule in the rule table for each of these at every call.
With `rule-ends`, a generated Go parser ends each rule that makes a node in a function of its own, in which those facts
are fixed.

## Mechanism and Invariants

The Flow lowering (the `flowlower` package) writes the end of a rule from its Core IR, as it writes the finish of a
flat rule. The form of the action expression decides what finishing its result takes:

| Result | Its finish |
|:--|:--|
| A struct literal | The struct takes the range of the rule. The action neither records it nor widens it over its fields |
| A list or a tuple that the action makes, or any result of an action that records no value made | A node is final as it is, and another value is boxed |
| A length, a text, a comparison or a constant | Boxed |
| Any other | The general finish, which searches the structs that the action recorded |

An end takes the rule, the value of the body, the frame of the captures and the start. It names no entry of a rule
table, so rules whose ends do the same share one function, also between the tables of a parser: the text rules, the
rules that pass on their body with a name, and most ends of a recognizer, which its Node table has too. It reads each
capture by its slot and passes the range to the library as arguments, and the failure of its action is a branch of its
own.

The value of a text rule, whose body is an `#atomic` expression without captures, depends on the range of its match
alone. Its body therefore builds no value, and its end makes the node from the start and the position, with the kind of
the rule at once. Where the rule is plain and a flat function may hold its body, the body runs in the rule's method as a
value-free rule's does: it saves positions in place of marks of the parse, and nothing calls the body. A memoized one
keeps its framed body, without the value.

The value, the errors and the compute units are those of the general end. Building a value counts nothing, and the units
of an action are those of its function, which is the same in both. The memory count is at most that of the general end:
the record of the values made leaves out a struct that is the result, and the end of an operator line makes no value for
an operator that its action does not read. [Record
101](../../design/records/101-per-rule-printed-node-constructors.md#operator-lines) lists the storage that such a value
takes. The end of a text rule charges its text, which its body charged last, and makes one node, which the body and the
general end made and changed.

## Scope

Every rule of a Node or recognizer table that makes a value, plain, memoized or left-recursive. An Operators Rule
makes its values line by line: one function applies its operators, with a case for each line, and an operand line has
a function of its own. The library still applies an operator whose line has no action, whose action reads an operator
that is not text, or whose result only the run time can tell from a struct that the action made. The top call of the
start rule of a stream makes no value and does not run the end.

A recognizer makes values only where the parse itself reads them, as a predicate over a captured text does, and those
rules have ends; the lines of its Operators Rules keep the library's. A parser with typed values has them in its Node
table; its typed table prints the finish of its flat rules in place already. A recognizer or a typed-only parser in
which no node rule makes a value is unchanged, library included.

## Controls and Measurements

The setting `rule-ends` is on in every profile. Record 247 counts instructions on every benchmark grammar, and has times
of this setting with `returned-operators` and `operator-line-state`, not of it alone.

## Evidence and Implementation

`TestRuleEnds` compares the parsers with the engine on a rule for each form of an end, with and without source
information, for a Document and with observability, and compares the compute units. Parsers whose ends lose the range of a
struct or of a text, or the node type of a scope or of a text, must differ. `TestTextRulesRunFlat` checks the printed
method of a text rule, and `TestPlanTextRules` its plan. `TestRuleEndsKeepFunctions` checks that the setting adds only
ends to the table of a parser and changes only the bodies of text rules.
`TestRuleEndsCorpus` compares the parsers of the corpus with the engine, and `TestRuleEndsRecognizers` recognizers whose
rules have ends; a recognizer whose end takes a wrong text must differ. `TestRuleEndsOnlyWhereMade` checks that a parser
without ends does not change, and `TestRuleEndsShared` which rules share a function.

`TestRuleEndsAgree` compares the parsers with and without the setting on the smallest limits, the trace and the edits of
a Document. `TestRuleEndsMemory` compares the memory count, the storage of nodes and the memo; a parser whose ends drop
nothing must hold more. `TestRuleEndsStreams` compares streams with the engine; a library that runs the end of the
start rule at its top call must differ. `TestRuleEndsStreamMemory` compares the memory of streams.

`TestLineEnds` checks which lines of an Operators Rule have a function of their own; parsers whose lines lose a range,
a conversion or a rule name must differ from the engine. `TestRuleEnds` and `TestRuleEndsAgree` compare
the values, the ranges, the errors and the units of the lines, and `TestRuleEndsInsertion` those of parses that insert
missing tokens. `TestNodeSettingsTogether` compares parsers with this setting, `returned-operators` and
`operator-line-state` with the engine. `TestStorageCountsCorpus` compares the storage that nodes take in the parsers of
the corpus with the engine: equal without the setting, and with it at most as many side records.

Evidence records:
[247](../logs/247-rule-ends.md).

Source owners: the Flow lowering package, the Flow planning package and the Go printer package.

Related mechanisms: [M050](M050-plain-rule-calls.md), [A310](A310-direct-capture-actions.md).

[Optimization Catalog](../README.md)
