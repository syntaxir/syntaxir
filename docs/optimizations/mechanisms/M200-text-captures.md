<!-- generated:facts -->
# M200: Text Captures

- **Classification**: optimization ([design record 080](../../design/records/080-optimization-management.md))
- **Path scope**: Captures read only as text that call a span-valued rule, outside Documents
- **An eligible subset, named under Scope, of**: typed Go

| Control | Kind | Default | Profiles | State | Backends | Record |
|:--|:--|:--|:--|:--|:--|:--|
| `text-captures` | setting (backend) | on | speed on, memory on, size on | adopted (speed, memory, size) | typed Go | [173](../logs/173-the-text-captures-setting.md) |
<!-- /generated:facts -->

A rule with an action reads its captures through `$x`. When it reads a capture only as `text($x)`,
as the end tag of an XML element is read to compare it with the start tag, the node that the capture
holds is never read: only its text is. A call of a rule such as `name = ([a-z] [a-z0-9]*) #atomic`
still builds a string node for each match, a cell of the typed parser's match chunks that stays
pinned as long as its chunk does.

## Mechanism and Invariants

The front end marks a **text capture** (`spec/runtime/parsing.md`, Evaluations of Rules): a capture
`x:a` of a call, in the body of a rule that has an action, is neither an Operators Rule nor a leader
and has no `#recover`, in a grammar without `#stream`, that the rule's action and predicates read only
as `text($x)`, that is reached from the body without passing through a repetition, another capture or
an inline action, and whose name no other capture of the rule shares unless it is a text capture too.
The rule `a` has a value-free twin, is not memoized in an ordinary parse, is not a leader, cannot
insert a token, has no declared type or a named string node type, and its body is span-valued: a
literal, a class, `.`, an `#atomic` without a capture, or a choice of those. Its value is then a
string node of exactly its match, whose text is the input of the match's range. The front end makes
the twins of those rules, whatever the settings.

The build of the Core IR (the `core` package) marks each such capture whose value the expression
around it does not use with the twin of the rule it calls, and the slot that the captures of its name
set as a text slot. The marks are facts of the program: no setting changes them,
so the Core IR that every backend reads is the same with the setting on and off. The typed Go backend
chooses the text slots that the functions of its typed tables hold as ranges, an option of the
Flow lowering (the `lowerdata` package). A typed Go function of an ordinary parse holds such a slot as
two integer variables, the start and the end of the range of the match: it lowers a text capture as
the call of the twin and sets the range, saves and restores the range where it backtracks as it
does a slot, and passes the text of the range (`flow.textOf`) to the actions and predicates that read
the slot, whose `text($x)` reads it as a string (`action.readText`). Nothing is allocated for the
capture: neither the node that the rule would build nor a value of its text. The call graph keeps the
call of the rule; the reach of the plan follows the twin only in the tables whose functions call it,
so a backend that keeps the call compiles nothing more.

The twin evaluates the same body at the same position: it makes the same calls, compute units and
expectations, and the rule and the twin are both unmemoized outside Documents, so the memo and the
counters of deferred memoization do not see the difference. The text read is the text of the node
that the rule would have built, and a slot that no capture set reads as the empty text, as the null
value does. Compute units do not count the values that a parse builds, so the units are those of the
plain evaluation.

## Scope

The typed Go parsers, in the functions of ordinary parses. A Document memoizes the rule and not its
twin, an observed or traced parse reports the calls it makes, and the Node runtime and TypeScript
hold nodes in their slots, so those keep the call of the rule. A rule that keeps its captures in a
frame cannot have a text slot. The engines and the other backends do not read the marks and keep the call: their slots hold nodes.

## Controls and Measurements

`text-captures` off makes the typed tables hold no text slot as a range, so each call builds the
rule's node again; the Core IR and every other backend's parser are unchanged. Bisection asks about
each text slot of the typed tables once, in the order of the rules, labeled by its rule and the name
of its captures (`go-tables/text-captures`). The units tests compare the
generated Go parsers, with the setting on and off, with the engine on the grammar of the text
captures corpus case: results, expectations and units.

## Evidence and Implementation

Record [173](../logs/173-the-text-captures-setting.md) introduces the setting.

The front end finds the text captures (`internal/frontend/check`), the elaboration of
the Core IR marks them by name, the split of the Go tables chooses the text slots of the typed tables
(`internal/backend/codegen/golang`), the Flow lowering of a typed function calls the twin and holds the
range (`internal/middleend/flowlower`), and the Action lowering reads the text of the range
(`internal/middleend/actionlower`).

Related mechanisms: [Operator Terminals Built on Application](M190-operator-terminals-built-on-application.md).

[Optimization Catalog](../README.md)
