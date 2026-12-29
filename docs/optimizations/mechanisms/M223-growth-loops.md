<!-- generated:facts -->
# M223: Growth Loops

- **Classification**: optimization ([design record 080](../../design/records/080-optimization-management.md))
- **Path scope**: Recognizer and typed growths of left-recursion leaders whose body is a choice of steps
- **An eligible subset, named under Scope, of**: Go recognizer, typed Go

| Control | Kind | Default | Profiles | State | Backends | Record |
|:--|:--|:--|:--|:--|:--|:--|
| `growth-loops` | setting (build) | off | speed off, memory off, size off | experiment | Go recognizer, typed Go | [236](../logs/236-growth-loops.md) |
<!-- /generated:facts -->

A left-recursion leader grows its result by evaluating its body again and again from the result of the step before,
until a step matches no further. The general growth runs each step through the call protocol: the leader's framed
body in a frame of its own, the calls of its step rules through the generic call, and each left call answered from the
growth on top of the growth stack. In a typed parser the framed body also keeps the leader's values dynamic.

## Mechanism and Invariants

The build marks a leader L whose shape is that of the
[direct left-recursion steps](M180-direct-left-recursion-steps.md): L reads no variables, is not nullable, and its
body is a choice whose alternatives are steps in place (a sequence that begins with the left call of L at level 0),
calls of step rules Bi (each called only there, no leader, memoized only by Documents, without variables, whose body is
a step in place), or bases that make no left call reaching L. Neither L nor any Bi holds a recovery, a `#missing`
literal, a predicate, a binding or a `#stream` repetition.

The plan of a table that asks for growth loops gives each marked leader a growth-loop function, lowered at
the Flow stage ([Growth Loops](../../../spec/flow-ir/lowering.md#growth-loops)), beside the leader's own function, which
the other parses keep. The function evaluates the growth from the failure: each iteration counts the
step of the growth, takes L's nesting level and evaluates L's body with the calls of the Bi in place and the left calls
answered from the current result, and the loop stops at the first step that fails or ends no further than the current
result. Each inlined Bi counts the units of its call and takes its own nesting level, so every event of the growth's
evaluation of the body is made in the same order with the same checks, and the values, errors, expectations, compute
units and the points where a limit stops the parse are those of the growth
([Growth Loop](../../../spec/proofs/left-recursion.md#theorem-3-growth-loop)).

In the recognizer and typed tables the function is local: the captures of L and of the Bi are its variables,
cleared before each evaluation of their rule's body. The Node
table, whose actions and values read their captures from a frame of the runtime, takes the framed form: the same loop,
which opens and closes such a frame around each evaluation that it makes in place, as an invocation does.

The leader's call keeps its door: the memo lookup, the isolation of expectations, the left-recursion context and the
store of the result. Only the growth inside it becomes the loop, when the parse takes direct calls: not a Document, not
observed, and inserting no missing tokens. The other parses grow the leader.

## Scope

The three tables of generated Go: recognizer, typed and Node. In the Node table the loop saves the growth record, the
generic call of a step rule and the lookup of the left call, and keeps the frame and the finish of every evaluation.
The leader of a cycle is its first declared rule, so a grammar that declares a step rule before the rule of the choice
keeps the growth.
A loop is not planned when a rule that L's body reaches can recover errors, which the growth takes as the list of each
adopted step. The engines, the VMs and TypeScript grow every leader.

## Controls and Measurements

`growth-loops`, a build setting, off by default and experimental. Off, no leader is marked, and the generated parser is
the one without the setting, byte for byte, apart from the library, whose calls test for a growth loop. Bisection asks
about each leader. The generator tests compare the parsers with the setting on with the engine and with the setting
off.

## Evidence and Implementation

Record [236](../logs/236-growth-loops.md) introduces the setting. The design is
[design record 103](../../design/records/103-growth-loops.md).

The elaboration decides the leaders, the flow plan adds the function under a use of its own, the Flow lowering lowers it
with the operations `flow.growStep`, `flow.callUnits`, `flow.leftRead`, `flow.enterRule` and `flow.leaveRule`, and in
the framed form `flow.openRule`, `flow.finishRule` and `flow.dropRule`, and the Go printer prints it into the leader's
row, which the library's calls run in place of the growth.

Related mechanisms: [Direct Left-Recursion Steps](M180-direct-left-recursion-steps.md),
[Left-Recursion Growth State](M060-left-recursion-growth.md).

[Optimization Catalog](../README.md)
