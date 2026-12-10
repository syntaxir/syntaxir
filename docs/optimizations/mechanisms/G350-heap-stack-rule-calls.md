<!-- generated:facts -->
# G350: Heap-Stack Rule Calls of Deep TypeScript Nesting

- **Classification**: optimization ([design record 080](../../design/records/080-optimization-management.md))
- **Path scope**: Rule calls of a TypeScript parser past a nesting
- **An eligible subset, named under Scope, of**: TypeScript

| Control | Kind | Default | Profiles | State | Backends | Record |
|:--|:--|:--|:--|:--|:--|:--|
| `ts-deep-calls` | setting (printer) | on | speed on, memory on, size on | adopted (speed, memory, size) | TypeScript | [192](../logs/192-heap-stack-typescript-rule-calls.md) |
<!-- /generated:facts -->

A generated TypeScript parser runs the body of a recursive rule on a stack on the heap once the nesting of recursive rule
calls passes a fixed depth, so that the nesting it reaches is bounded by the depth limit and not by the JavaScript
stack.

## Mechanism and Invariants

While the nesting of recursive rule calls (`Parser.depth`) is at most `deepAt` (`deepFrom`, 128), a rule call is a
host call, as before. Beyond it, a call of a recursive rule that has a resumable form (a generator printed from the
same Exec IR as the rule's body, `Rule.gen`) runs the form on the parser's own stack of generators (`Parser.drive`). A
resumable form asks for a rule's body by yielding 0 after storing the body and the binding level (`reqGen`, `reqMin`);
the driver pushes the body's generator, runs it and resumes the asker with the result (`ret`). An exception of a body
is thrown into the generator below it, so the `finally` blocks of the forms keep their behavior. A form yields a nonzero
value only to demand input of a stream, and only the stream's driver forwards it.

Invariants: the values, errors, units and trace events of a parse are the same whether a body runs in place or on the
heap stack, at every nesting; the depth limit counts the same rule calls; the host stack of a parse holds a number of
frames that does not depend on the nesting: at most `deepFrom` recursive calls and the chain `L` of rules off the cycles,
the longest chain of calls between the components of the rule call graph, which depends on the grammar and not on the
input. Only the rules on a cycle of the call graph that call a rule of their own cycle have a resumable form, with their
outlined functions and lines; every other rule stays on the host stack.

## Scope

Generated TypeScript: parsers with and without limit controls, types, observability, Documents and streams. The
tables of the insertion program have the same forms.

## Controls and Measurements

With `ts-deep-calls` off the rule calls of the parser never use the heap stack: the printer prints no resumable form of
a rule and the library has no switch to it, so the parser is the recursive-only parser; the library prints its resumable
methods only for the streams and keeps the empty protocol that the stream classes override. The test knob `deepAt = -1` in the library text runs every rule
body on the heap stack, and the parity tests run the corpora of the flag tests so. Size is measured in record
[192](../logs/192-heap-stack-typescript-rule-calls.md); time is not measured in a window.

## Evidence and Implementation

Record [192](../logs/192-heap-stack-typescript-rule-calls.md). Source owners: the resumable analysis
(the resumable analysis of the flow plan), the TypeScript printer (its stream, template and library printers) and the
driver in the library (`Parser.drive`, `StreamParser.driveGen`).

[Optimization Catalog](../README.md)
