<!-- generated:facts -->
# E030: Operators Rule Line Value Elision

- **Classification**: optimization ([design record 080](../../design/records/080-optimization-management.md))
- **Path scope**: Operators Rule lines whose values no reader needs
- **An eligible subset, named under Scope, of**: closure, recursive VM, iterative VM, Go Node, typed Go, TypeScript

| Control | Kind | Default | Profiles | State | Backends | Record |
|:--|:--|:--|:--|:--|:--|:--|
| `value-free-lines` | setting (build) | on | speed on, memory on, size on | adopted (speed, memory, size) | closure, recursive VM, iterative VM, Go Node, typed Go, TypeScript | [155](../logs/155-the-value-free-lines-setting.md) |
<!-- /generated:facts -->

An Operators Rule action often needs captured operands or `$op` text, not the
line's intermediate CST. Value-free line lowering avoids that unused
intermediate result.

## Mechanism and Invariants

The check tells operator actions apart from operand actions. An operator
action gets the matched operator text as `$op`. An operand action may read
positional body values. For an operand line whose action reads only captures,
the build of the Core IR decides that the line runs value-free.
Named captures still build required values. A line's frame, match position and
candidate-selection behavior remain owned by the Operators Rule runtime.
Recognition additionally omits line actions where their results are unused.

## Scope

Eligible Operators Rule lines in closure, both VMs, generated Go Node,
typed Go and TypeScript. This analysis is distinct from ordinary body elision
and from direct line-body inlining.

## Controls and Measurements

`value-free-lines` off makes the build of the Core IR give a value to every
operand line of an Operators Rule whose action reads only captures. The line
builds the value that the action leaves unused. Every backend, typed Go
included, reads that decision from the Core IR. Operator lines, whose value is
`$op` or its element, are unchanged. Bisection asks about each line. Record 155
measures the setting within each profile.

## Evidence and Implementation

Record 009 combines line elision with trivia discards in example grammars,
reporting JSON 50.5 to 42.8 MB and Minilang 32.8 to 23.0 MB. Those reductions
are a combined historical result, not an isolated line-only estimate.

Evidence records:
[009](../logs/009-value-free-operators-rule-lines-discarding-trivia-in-example-grammars-936857c.md),
[155](../logs/155-the-value-free-lines-setting.md).

Source owners: the lean lines and the Operators Rule walk in the front end's check package, the
decision in the build of the Core IR (the front end's elaborate package),
the line emission of the bytecode compiler, [`Operators Rule line
emission`](../../../internal/backend/codegen/golang/print/generator.go), [`TypeScript line
emission`](../../../internal/backend/codegen/typescript/print/generator.go).

The [comparison policy](../../design/records/024-optimization-mechanism-controls.md)
distinguishes same-source controls, historical changes and full checkpoints.

Related mechanisms: [E010](E010-value-free-rule-bodies.md), [A170](A170-operators-attempt-scratch.md).

Related designs: [Typed Go Printing](../../design/implementation/typed-go-printing.md).

[Optimization Catalog](../README.md)
