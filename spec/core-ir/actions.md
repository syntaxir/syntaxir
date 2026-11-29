# Action Expressions

Actions, predicates and the values of bindings are action expressions: a small typed language whose names are resolved.
An action expression reads a capture slot of the scope that encloses it, a lambda parameter, an Operators Rule local or
a variable, and each action expression carries its checked type, which is the type of its value. A lambda has no type:
only built-in functions call it.

## Action Expression Kinds

| Action expression | Meaning |
|:--|:--|
| `Const` | A constant: an integer, a string, a boolean or nil |
| `SlotRef` | Reads a capture slot of the enclosing scope, by index and name |
| `Local` | Reads a lambda parameter, `$lhs`, `$rhs` or `$op` of an Operators Rule operator line, or `$value` in the whole-rule action of an Operators Rule |
| `VarRef` | Reads a variable |
| `Member` | Reads a field or a node member of a value |
| `New` | Makes a struct of a type from the fields given. Final marks the struct that is the result of the rule or line, whose range is the rule's. |
| `Convert` | Converts a value to a named node type. Proven records that the checker proved that every value converts |
| `Tuple` | Makes a tuple |
| `Builtin` | Calls a built-in function: `len`, `text`, `foldl`, `foldr`, `map`, `filter`, `list` or `concat` |
| `Lambda` | A function literal, an argument of a built-in. A lambda of `map` or `filter` also carries `ParamNoScalar`: its parameter's checked type admits no `int`, `string`, `bool` or `nil` |
| `Binary`, `Unary` | An operation on one or two action expressions |
| `Cast` | Converts a value to a checked type |

## Element-Wise Marks

A call `map(L, f)` or `filter(L, f)` is **element-wise** when its result on a list is the concatenation of its results
on the elements, each computed from that element alone. A call in the action of a rule that is not an Operators Rule,
outside every lambda body, is marked element-wise when all three hold:

1. `L` is span-tracked: a slot of the rule's scope that exactly one `Capture` writes, where that capture is outside
   every repetition of the body and its body is a repetition that a Document can resume; or a marked call of the
   same action.
2. `f` is a lambda of one parameter whose body reads nothing but that parameter, constants and the parameters of
   lambdas nested in it: no slot, no Operators Rule local and no variable.
3. Every built-in that the body of `f` calls is one of `list`, `concat`, `map`, `filter`, `foldl`, `foldr`, `len` and
   `text`.

The mark holds the call's number, from 1 among the marked calls of the action in the order the action evaluates them
(the arguments of a call before the call, from left to right), and whether `f` **reads positions**: whether its body
reads the member `Start` or `End` of a value (`text` does not), and whether the call **reads the build range**: a
`map` whose lambda's parameter type admits an `int`, a `string`, a `bool` or `nil`, whose built values then take the
build range in effect where the call is made (design record 081, Element-Wise Actions). Elaboration computes from the
checked type of the elements of `L`, with rule types replaced by the rules' value types, the bit `ParamNoScalar` of the
`Lambda`: the type admits none of them. A `map` reads the build range unless the bit is set, so a lambda whose type is
not known reads it. A `filter` never does, and a lambda nested in a `map` over node
elements does not make the outer call read it. The marks are computed when the module is built; every other call has
none.

## Identity and Origin

Each action expression of a module has an ID, numbered apart from the IDs of the nodes: an action expression that a
module holds in two places has one ID. A module built with its origin maps the ID of each action expression to the
action expression of the grammar that it is built from, as it maps the ID of each node to the grammar expression that
the node is built from. A parenthesized action expression is the expression inside it. The origin holds across the
passes of the module, which share the action expressions and build none.

## Errors

Evaluating an action expression can end the parse with an error: a missing field, a type error or a failed conversion
or cast. Constants and reads of slots, locals and variables cannot. A conversion that the checker proved cannot. Every
other action expression can. The effect of a node that holds an action expression that can raise includes raising an
error (see [Attributes and Effects](attributes.md#effects)).
