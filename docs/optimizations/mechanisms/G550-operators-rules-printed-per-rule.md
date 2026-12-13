<!-- generated:facts -->
# G550: Operators Rules Printed per Rule

- **Classification**: optimization ([design record 080](../../design/records/080-optimization-management.md))
- **Path scope**: Operators Rules of generated Go parsers
- **Every parser of**: Go Node, Go recognizer, typed Go

| Control | Kind | Default | Profiles | State | Backends | Record |
|:--|:--|:--|:--|:--|:--|:--|
| `go-static-operators` | setting (backend) | on | speed on, memory on, size on | adopted (speed, memory, size) | Go Node, Go recognizer, typed Go | [219](../logs/219-operators-rules-printed-per-rule.md) |
<!-- /generated:facts -->

A generated Go parser ran every Operators Rule through the library's table interpreter, which reaches
each operand and operator line through a slice of the rule's table and a function value at run time.
This mechanism prints the interpreter's compositions once per rule instead, over the rule's static
table, with the same events in the same order.

## Mechanism and Invariants

A generated Go parser runs each Operators Rule through functions of its own instead of the library's
table interpreter. The functions are the library's Operators Rule compositions, built by the same builders
over the rule's static table. The operand and operator loops are unrolled in declaration order, each line
is a direct call of its function, the trivia is a direct call (or none), and the slot count, the
fresh-frame bit and the kind of an unrolled line are constants. They are specialized for the parser's
features and printed through the library's Go target, so they make every event of the interpreter (units,
poll points, expectations, depth, memo, carries and frame storage) by the same statement in the same
order. They read the operators through the table's own pointers, which the carries compare, and the table
stays for the whole-rule value and the values of the lines.

## Scope

Every Operators Rule whose lines the plan holds, in every table of a generated Go parser: Node,
recognizer, typed, insertion and traced tables, in batch, reader, stream, Document and observed parses.

## Controls and Measurements

With `go-static-operators` off, every table calls the library's `OperatorsRuleParse`, the reference form.
Time is not yet measured in a window.

## Evidence and Implementation

Record [219](../logs/219-operators-rules-printed-per-rule.md). Source owners: the builders in
internal/ir/code/exec/compose (`StaticOperators`), the step `go-operators` in the Go backend, and the
printer in internal/backend/codegen/golang/libprint (`StaticOperators`).

[Optimization Catalog](../README.md)
