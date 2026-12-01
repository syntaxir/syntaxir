<!-- generated:facts -->
# M190: Operator Terminals Built on Application

- **Classification**: optimization ([design record 080](../../design/records/080-optimization-management.md))
- **Path scope**: Span-valued operator lines of an Operators Rule that builds values
- **An eligible subset, named under Scope, of**: closure, recursive VM, iterative VM, Go Node, typed Go, TypeScript

| Control | Kind | Default | Profiles | State | Backends | Record |
|:--|:--|:--|:--|:--|:--|:--|
| `operator-terminals` | setting (build) | on | speed on, memory on, size on | adopted (speed, memory, size) | closure, recursive VM, iterative VM, Go Node, typed Go, TypeScript | [170](../logs/170-the-operator-terminals-setting.md) |
<!-- /generated:facts -->

The longest match of an Operators Rule tries the operator parts after every operand, at every level
that ends there, and keeps the value of each candidate that matches in its attempt. The value of an
operator part that is a literal, such as `"+"` in the calculator, is a string node, which the line
builds whether or not the operator is applied: a candidate that a level refuses by its binding level,
or that the longest match drops for a longer one, leaves its node behind.

## Mechanism and Invariants

The build of the Core IR makes an operator line **span-valued** when the value of its operator part is
one string node that covers exactly the part's match: the part is a literal (also case-insensitive), a
character class, `.`, a choice of those, or an `#atomic` expression, and the line has no capture. An
`#atomic` part that contains a `#missing` literal, or calls a rule that can reach one, is not
span-valued, since the value of an inserted literal is not the input of its range.

A span-valued line runs without its value: its match builds nothing, and the attempt keeps its range.
When the operator is applied, the application builds the string node of the input of that range as
the operator's value. The value-free form of the line matches the same input with the same units,
expectations, nesting and memo effects, since a part whose value is its range calls rules only inside
`#atomic`, which evaluates them without values in either form. The node built from the range is the
node that the line would have built: its text is the input of the range, as the text of a matched
literal, class or `#atomic` expression is. Where the line's action does not read `$op`, nothing reads
that node, and the application builds none: the build marks such a line, and its operator takes no
value at all. Compute units do not count the values that the parse builds, so the units are those of
the plain evaluation.

## Scope

Every backend that builds values: the closure engine, both VMs, the generated Go Node and typed
parsers and the TypeScript parsers. A recognizer builds no value, so its lines are value-free with or
without the setting. Documents, streams, observed parses and parses that insert tokens run the mechanism
too: it removes no event, and a span-valued line inserts nothing.

## Controls and Measurements

`operator-terminals` off makes the build give every operator line its value, so each match of a
literal operator builds its node again. Bisection asks about each operator line, labeled by its rule
and part. The equal-units tests compare the results, expectations and units of every backend with the
setting on and off on the Operators Rules of the differential corpus, and the memory that a parse
counts shows that the setting adds none and that an operator whose action does not read `$op` builds
nothing.

## Evidence and Implementation

Record [170](../logs/170-the-operator-terminals-setting.md) introduces the setting. The design is
[design record 087](../../design/records/087-operator-terminals-and-selection.md).

The elaboration of the Core IR decides the span-valued lines; the Operators Rule tables of the
engine, the bytecode and the generated libraries carry the mark, and the mark of a line whose action
does not read `$op`; the application of an operator in the engine's parser state, the Go library and
the TypeScript library builds the node from the range, or none for such a line.

Related mechanisms: [Operators Rule Attempt Scratch](A170-operators-attempt-scratch.md).

[Optimization Catalog](../README.md)
