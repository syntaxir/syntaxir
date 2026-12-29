<!-- generated:facts -->
# M220: Operator Dispatch by the Next Character

- **Classification**: optimization ([design record 080](../../design/records/080-optimization-management.md))
- **Path scope**: Operator lists of Operators Rules with lines that begin with terminals
- **An eligible subset, named under Scope, of**: closure, recursive VM, iterative VM, Go Node, Go recognizer, typed Go, TypeScript

| Control | Kind | Default | Profiles | State | Backends | Record |
|:--|:--|:--|:--|:--|:--|:--|
| `operator-dispatch` | setting (pass) | on | speed on, memory on, size on | adopted (speed, memory, size) | closure, recursive VM, iterative VM, Go Node, Go recognizer, typed Go, TypeScript | [230](../logs/230-the-operator-dispatch-setting.md) |
<!-- /generated:facts -->

After every operand, at every level that ends there, the longest match of an Operators Rule tries each
operator of its list in declaration order. Most of them cannot match: in the calculator, the
character after an operand is one of `+`, `-`, `*`, `/`, `^`, `)` or the end of the input, and each
of the four operator lines begins with one or two of them. Every line that is tried pays the check of
the compute limit, a capture frame, the call of its expression, the failure of its first terminal and
the settling of the candidate.

## Mechanism and Invariants

A Core pass gives each list of operators of an Operators Rule, the prefix operators and the infix and
postfix ones, a **dispatch table**: for each ASCII character, for every other character and for the
end of the input, the set of the operators that the longest match runs there. An operator is left out
of a row only where every way into its line begins with a terminal, a non-empty literal that cannot
insert its text or a character class, reached through the first items of sequences, captures,
discards, `#atomic` expressions and the alternatives of choices, and none of these terminals can
match the row's character. Its line would then fail at each terminal in turn with no unit, no call
and no cut, and record their expectations. A line that begins any other way is in every row.

The longest match runs the operators in declaration order and **passes over** those that the row of the
character at the position leaves out: for each it makes the check of the compute limit that precedes
every line, and records the expectations of the line's first terminals in the line's order, through
the composition that every failure records with. So the expectations of a parse, the farthest
position of a parse that records none, the units and the place where a limit ends a parse are those
of the evaluation of every line. The read of the row examines the one unit at the position, which
every failing terminal examines there.

The read also demands that unit, which can end a parse with the error of its reader or its `Input`
limit and makes a stream wait. So the match reads the row at the first operator that some row leaves
out, after the operators before it, which may call rules and count units first, and after the check
of the compute limit there: where the first terminal of that operator demands the unit in the
evaluation of every line. The tables decide which operator that is, so a function printed for one
rule tests nothing for it. Record 087 compares this with a read that demands nothing, and names the
one difference: a TypeScript stream waits for the length of a whole literal, so where a table passes
over a literal of several units it can go on after an earlier feed.

The table decides on an ASCII character and on the end of the input only; the row of every other
character holds every operator. What a terminal that fails at a character of several bytes examines
depends on the terminal and on the position unit, and a table that decided there would have to
reproduce it. A row is one 64-bit word, so a list of more than 64 operators has no table, and
neither has a list in which no line begins with a terminal.

The Exec IR compositions of the longest match take the table, in the form that reads the table of
the rule and in the form printed for each rule, where the test of an operator is a constant mask and
a list without a table has no test. The reference model and the conformance cases cover the table,
its rows and the expectations of a passed-over line.

## Scope

Every backend: the closure engine, both VMs (the module carries the table in the operator
information of each rule), the generated Go Node and typed parsers and their recognizers, and the
TypeScript parsers. Every parse runs it: Documents, streams, observed parses and parses that insert
tokens too, since a line that is passed over makes no call, stores nothing and inserts nothing.

## Controls and Measurements

`operator-dispatch` off builds the same grammar without tables, and the longest match tries every
operator. The differential tests compare, with the setting on and off, the results, expectations and
units of every backend, the examined input of every call of a traced parse and the reuse of a
Document after an edit at every position, on grammars at the edges of a table: characters that are
not ASCII, bytes that are no character, the end of the input, lists of 64 and of 65 operators and
lines that begin with choices, classes, case-insensitive literals, calls and predicates. They also
compare where a parse demands its input: with a reader that fails after each prefix of an input, and
a stream that waits there, at every compute limit, on lists whose operators call rules before,
between and after those that a table leaves out.

## Evidence and Implementation

Record [230](../logs/230-the-operator-dispatch-setting.md) introduces the setting. The design is
[design record 087](../../design/records/087-operator-terminals-and-selection.md), Mechanism C.

Source owners: the Core IR package `core`, which builds the table; the `operator-dispatch` pass of the middle
end; the compositions of the longest match in the Exec IR; the row read of the Go library, of the engine and of the
TypeScript library; and the operator information of the bytecode package.

Related mechanisms: [First-Character Dispatch](M010-first-character-dispatch.md),
[Operator Terminals Built on Application](M190-operator-terminals-built-on-application.md),
[Operators Rules Printed per Rule](G550-operators-rules-printed-per-rule.md).

[Optimization Catalog](../README.md)
