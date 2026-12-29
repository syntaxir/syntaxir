# Text Captures

<!-- former-mechanism M200: The specification defines text captures, whose calls evaluate the value-free twin of the rule they capture, and twins have memo entries of their own, so calling the rule there instead changes the memo entries and compute units of the parses that memoize it -->

A rule with an action reads its captures through `$x`. When it reads a capture only as `text($x)`,
as the end tag of an XML element is read to compare it with the start tag, the node that the capture
holds is never read: only its text is. A call of a rule such as `name = ([a-z] [a-z0-9]*) #atomic`
would still build a string node for each match, only for the action to take its text.

## Design and Invariants

The specification defines a **text capture**
([Evaluations of Rules](../../../spec/runtime/parsing.md#evaluations-of-rules)): a capture `x:a` of a
call, in the body of a rule that has an action, is neither an Operators Rule nor a leader and has no
`#recover`, in a grammar without `#stream`, that the rule's action and predicates read only as
`text($x)`, that is reached from the body without passing through a repetition, another capture or
an inline action, and whose name no other capture of the rule shares unless it is a text capture too.
The rule `a` has a value-free twin, is not memoized in an ordinary parse, is not a leader, cannot
insert a token, has no declared type or a named string node type, and its body is span-valued: a
literal, a class, `.`, an `#atomic` without a capture, a choice of those, or such an expression
with `#ignorecase`. Its value is then a string node of exactly its match, whose text is the input of
the match's range.

The call of a text capture does not use the value of the call: on every backend it evaluates the twin
of `a` ([Value-Free Twins](value-free-twins.md)), or `a` itself in a parse of a Document if `a` is a
merged rule, and the capture's value is the value of `a` built from the match, the string node of the
match converted to the type of `a`. The
twin makes the calls, compute units and expectations that `a` would. Only the memo entries differ:
the twin of a rule that is not merged has entries of its own, which matters where `a` is memoized, as
a Document memoizes it, and is the same on every backend because every backend makes the same call.
The text read is the text of the match either way.

The front end finds the text captures and makes the twins of the rules they call. The build of the
Core IR (the `core` package) marks each one as a text capture, whose body is the call of the twin and
which names `a` as the rule whose value it builds, and marks the slot that the captures of its name
set as a text slot. Every analysis and the reach of each table see the call of the twin, as for any
other twin call.

A function may hold a text slot as the range of the match instead of the value: the typed Go
functions of an ordinary parse do (an option of the Flow lowering, in the `lowerdata` package). Such
a function keeps the slot in two integer variables, the start and the end of the match, saves and
restores them where it backtracks as it does a slot, and passes the text of the range
(`flow.textOf`) to the actions and predicates that read the slot, whose `text($x)` reads it as a
string (`action.readText`). Nothing is allocated for the capture. Every other function builds the value:
the Node runtime, TypeScript, the engines, Documents and observed or traced parses, whose slots
hold values. The range and the value give the same text, and a slot that no capture set reads as the
empty text, as the null value does.

## Scope

All backends: the closure engine, both VMs, generated Go Node and typed Go, the Go recognizer, and
TypeScript, in every parse. The range form is the typed Go functions of ordinary parses. A rule that
keeps its captures in a frame cannot have a text slot.

## History

Text captures were once the optimization M200, with a backend setting `text-captures` of the typed
Go backend that chose between the call of the rule and the call of the twin. The choice changed
which memo entries a call used, so it could not be a setting: the specification now defines the
construct, and the call of the twin is the semantics on every backend. Record
[173](../../optimizations/logs/173-the-text-captures-setting.md) measured the range form and
withdrew the setting.

## Implementation

The front end finds the text captures (`internal/frontend/check`), the elaboration of the Core IR
marks them by name (`internal/frontend/elaborate`), the Flow lowering calls the twin and builds the
value or holds the range (`internal/middleend/flowlower`), the Action lowering reads the text of the
range (`internal/middleend/actionlower`), and the closure engine builds the value after the twin
(`internal/backend/closure`). The tests compare every backend with the engine on the text-capture
cases, with and without missing-token insertion, and on Document sessions.

Related: [Value-Free Twins](value-free-twins.md), [Projected Repetitions](projected-repetitions.md).
