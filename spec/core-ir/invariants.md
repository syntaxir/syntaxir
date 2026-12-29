# Invariants

A well-formed module satisfies the following. They hold when a module is built and after every rewrite followed by
analysis, and the verifier of the IR package checks them on an analyzed module, returning the first violation.

## Structure

- Every rule has its index as its ID and a body. Every start rule, `Call` and `Nest` names an existing rule.
- A twin is value-free: its policy is NoValue and its Want is false. A rule with the finish Action has an action.
- In a typed module, a rule that is not a twin has a type.
- The call graph, its components and its cycle flags equal those computed from the bodies.
- A `Nest` of rule r occurs only in rules outside the component of r, and never inside another `Nest` of that component.
- An `OperatorsRule` is the whole body of its rule. An operator has a level of at least 1.
- A `Stream` is at the top of a rule body, in any rule: the body, an item of its body sequence, or the body of a capture
  at one of these places, through any number of nested captures, or the body of labels at one of these places. A sequence wrapped in labels or nested in the body
  sequence counts as the body sequence, as groups and attributes other than `#recover` and `#missing` do in the grammar.
- A `Missing` has a non-empty literal and a body.

## Names and Interning

- Every `Capture` and `SlotRef` names a slot of its enclosing scope, by index and name. The scopes are those of a rule, a
  `Repeat` with a scope, a line of an Operators Rule and the rule of a `Nest`.
- Every expectation is an expectation of the module. Every class is a class of the module, and each class is in the
  module once.

## Values and Captures

- The bodies of a negative `Look`, of `Text` and of `Drop`, and the skip expression of a `Recover`, want no value and
  write no capture of the enclosing scope.
- The body of a positive `Look` wants a value only where it captures.
- A node whose shape has Elems has Tuple too, and its mode is not that of the element itself.
- In a typed module, the value of a scope whose body captures in it is a tuple: a rule with the finish Scope, a `Repeat`
  with a scope, and an operand line without an action. The captures become fields of the tuple, which nothing else holds.
- The rule whose value a text capture builds has the finish Scope and a body value that is not a tuple.

## Guards and Optimized Forms

- A choice guard equals the first terminal of its alternative. An alternative marked as a guarded class begins with the
  guard's class, at depth 0, as the alternative itself or as the first item of its sequence.
- Repetition and `Scan` bounds are ordered: the minimum is not negative and a non-negative maximum is not below it.
- A repetition with a ScanSite has no maximum, Scope, Project or Site, and its element is a class or `Any`; a `Scan`
  with a Site has no maximum.
- A `Terminal` contains only literals, classes, sequences, choices without guards, options, negative lookaheads, `Text` and
  `Drop`, and wants no value. A `Scan` and a `ClassRun` want no value, and a `ClassRun` has at least one class.

## Types

- In a typed module, every action expression but a lambda, every slot and the value of every rule
  that is not a twin has a checked type.

## Element-Wise Marks

- The [element-wise marks](actions.md#element-wise-marks) of the built-in calls of every rule are those that the rules
  give: a mark that the rules do not give, a missing one, another number, another reads-positions bit or another reads-build-range bit is an error.

## Direct Lists

- The [direct lists](actions.md#direct-lists) that a rule records are stack-held slots of its scope, each once and in
  increasing order, calls `concat(x)` whose value is their argument, and calls `concat(x)` whose value has the elements
  of their argument, each in the one list that it belongs to. A rule may record fewer than it has.
