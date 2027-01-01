<!-- generated:facts -->
# A360: Typed Value Registers

- **Classification**: optimization ([design record 080](../../design/records/080-optimization-management.md))
- **Path scope**: Values of struct types and string nodes in the rules of the typed table
- **An eligible subset, named under Scope, of**: typed Go

| Control | Kind | Default | Profiles | State | Backends | Record |
|:--|:--|:--|:--|:--|:--|:--|
| `typed-lowering` | setting (backend) | on | speed on, memory on, size on | adopted (speed, memory, size) | typed Go | [256](../logs/256-typed-value-registers-by-default.md) |
<!-- /generated:facts -->

A rule of a typed Go parser returns its value as `any`, and the value stays an `any` in the locals of its callers until
a constructor converts it to the type of a field. Where the value is a struct of the grammar, that form carries
nothing: the dynamic value is the pointer to the published struct. With the setting, the rules whose values are
structs return the pointer in its own Go type, the locals that receive it have that type, and the constructors take
and return it.

## Mechanism and Invariants

A **static value type** is a struct type of the grammar, whose Go form is a pointer to the struct, or a join whose
members are all struct types, whose Go form is the interface of the join. The front end states them in Core IR with
the static type of each rule's value.

Two steps act on the typed table:

- `typed-actions` adds, beside the function that evaluates an action in place, a function that gives the same value in
  its static type. The final struct literal becomes one operation that takes every field and the range of the rule,
  `tval.new`; a capture that the caller holds in its static type is read with `tval.capture`. Every other expression
  stays as it is.
- `typed-rules` finds the flat rules that end in such an action, or that pass on the value of another such rule, and
  gives them a result of the static type. A local that only values of one static type reach, on every way to each of
  its reads, has that type. Where such a value meets an operation of the runtime, `tval.box` gives the dynamic form,
  which is the same pointer.

**Lists.** A list type of a struct field is a static value type too. A rule whose action makes a struct gathers the
elements of its lists on a **scratch stack**, one for each list type, in the form that the list holds them, or as
offsets for string nodes. It pushes an element where it matches it, but a single one only just before the action, unless
elements that a repetition or a captured list pushes must lie above it. Every way that drops elements cuts the stack
back to the height before them, and the action copies each list once, at its exact size, into the storage of the result
(`tval.take`). That replaces the kid stack, the dynamic list, and the conversion of the list at the field. A rule whose
value is such a list, and of which every call serves a rule that gathers, returns the range of its elements on the
stack, and its caller takes the elements from there or adds others after them.

**String nodes.** A rule of a string node type returns the two offsets of its match, or of the capture that its action
gives on, and its callers hold them until a struct field, a list or the result stores the value: only there does
`tval.str` make the node, so a way that fails after the match makes none. A list stores its elements where it is made,
not at the push: the scratch stack holds the offsets, and a rule that fails after a push leaves no node behind. Only the
stack of a held join (below) still takes the node at the push, and a rule that fails after it leaves the node behind. A
join of struct and string node types holds its values in the join's own type where every value that a register takes is
read on every way that the parse goes on from. Where a function may drop a value of the join on such a way, as where a
label is tried as a field before an expression at the same position, the join is **held**: its register is a type of its
own with two `int32` offsets, the match cell of a memo entry and the value, and the node is made where the value is
read. The lowering decides the held joins statically, over the lowered module, and a parser that holds none prints every
function as it would without them. On reader input, whose texts are copies, the match makes the match cell instead, and
the registers hold it in place of the offsets, so the texts are copied once and in the order of the input.

The generated parser holds the stacks, and the pooled parser keeps them as it keeps its kid stack: cleared, within the
same bound, and not at all under a finite `Memory` limit. `Memory` counts them and the kid stack together, at the
most bytes that all of them have held at one moment.

**Operators Rules.** The functions of an Operators Rule of its own ([G550](G550-operators-rules-printed-per-rule.md))
hold the operands in registers of the rule's static type, where every operand line gives a value of that type and every
operator line has an action over its operands and its operator alone. Each operand line is then a flat function that
returns the value of the line, and each operator is applied by the typed function of its action, in place of the
capture frames, the line values and the application of the library. The loop carries the position where the left
operand starts beside it, so an application that makes a struct reads the range of no operand. The start is read from
the value only where a line or an operator passes on a value made elsewhere: from the struct, from the match cell that
stands for the offsets, or from the offsets of a match without a cell.

An action that reads nothing but captures and constants needs no evaluation context: the rule opens none, and the
constructor takes the parser and the two offsets of the rule. The finish of a context only sets the range of a struct
that the action made, which the constructor sets already.

The memo keeps dynamic values: a memoized rule of a static type calls its body between the two halves of the memo
door, and its caller asserts the type of what a hit returns. The entry of a rule of a string node type, or of a held
join in the form of offsets, holds the match cell of the offsets, as the runtime's entry does, and a hit hands out the
cell, so a memoized match has one node however often the parse stores it. `tval.unbox` is the same assertion for a capture or a body value that the
rule holds dynamically. An assertion that fails stops the program: the checker proved the type, so only an error of the
generator gives another value.

The traced copy of the typed table, which an observed parse runs, is lowered as the table is.

The verifier of a table checks that each call of a typed action passes its captures and takes its result in the types
of the function, and that each rule call takes the type that the rule returns, in the same form: a published value,
offsets or a range. The typing rules of the operations let offsets go only into a register of a string node type or of a
held join. It also follows the scratch stacks on every way through each rule: a range is read only while its elements
are there, the parts of a list follow each other, and a rule leaves nothing but the range that it returns. The step makes
all of these checks on its own result in every build, and a failure stops the build with an internal error.

Values, ranges, errors, compute units and the points where they are counted and checked do not change.

## Scope

Flat rules of the typed table of a Go parser whose value is a struct, a string node, or a join of structs and string
nodes, and Operators Rules whose value is a struct or such a join. These keep the dynamic form:

- framed bodies (left-recursion leaders and rules that recover);
- an Operators Rule without functions of its own (`go-static-operators` off), with a node type of its own or an action
  on the whole rule; with an operand line that recovers, inlines a call or gives a value of no static type; with an
  operator line that has captures, no action, or an action that reads more than its operands and its operator or takes a
  list from a scratch stack; with a call that goes on where the rule fails; or memoized and called at a binding level;
- every Operators Rule of a parser with `spanless-values` or with observability;
- tuples, scalars and optionals, and joins with a member that is neither a struct nor a string node;
- a capture that a predicate reads, an optional field of a string node type, and a join of string node types whose
  values reach an action of the library;
- lists that are not fields of a struct that such a rule makes; lists made with `filter`, a fold, or a `map` whose
  function does more than read a part of its element; lists whose range an action reads; lists whose parts do not
  follow each other on the stack; repetitions that a later evaluation may resume; the values of memoized list rules; and
  the other lists of a struct with such a field, or with the empty `list()`;
- the parses of Documents, which build nodes;
- parses that insert missing tokens, and the elements that a `-stream` parser gives out, which are converted from nodes.

## Controls and Measurements

The setting `typed-lowering` (backend, typed Go) is the control, on in every profile; `-no-opt typed-lowering` turns it
off. Off, the parser is the same as without the steps, byte for byte. Its witness is the corpus case `typed list
fields`. `sxir gen -stats` prints the functions added, the rules and registers of static types, the conversions between
the two forms, the rules that gather lists, the rules that return ranges, the rules that return offsets, the held joins,
and the Operators Rules held in registers (`operators-rules`).

## Evidence and Implementation

Evidence records: [227](../logs/227-typed-value-registers.md) for structs and
[228](../logs/228-lists-on-scratch-stacks.md) for lists, and [229](../logs/229-string-nodes-built-at-the-store.md) for
string nodes, and [256](../logs/256-typed-value-registers-by-default.md) for the times, the costs and the default. The
design is [design record 102](../../design/records/102-typed-lowering.md).

Source owners: the package `typedlower` of the Go backend, which holds both steps; the dialect `tval`, which declares
the operations and their typing rules; and the Go printer, which writes the constructors and the adapters.

Related mechanisms: [A060](A060-direct-typed-output-construction.md), [A350](A350-direct-list-fields.md).

[Optimization Catalog](../README.md)
