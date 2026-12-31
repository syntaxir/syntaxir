# Lowering From the Flow Stage

Conversion from the Flow stage to the Exec stage turns a module of [Code IR](../code-ir/README.md) whose functions
call the operations of the [Flow dialect](../flow-ir/README.md) into a module at the Exec stage, so that the backends
print the rules of a grammar as they print the compositions. Conversion is complete: the structure of each function,
its blocks, loops, branches, exits, assignments and the arithmetic and logic of its conditions, its locals and its
registers are kept, and every call of an operation of the Flow dialect becomes a call of the primitive operation that
stands for it. The result is verified at the Exec stage (see [Invariants](invariants.md)), where an operation of the
Flow dialect is not legal, so that a call left unconverted is reported. Operations of the Action dialect, which are
legal at both stages, are kept as they are.

## The Module

The module at the Exec stage lists the Exec and Action dialects as the dialects legal in it. It declares:

- the component `runtime`, the state of the runtime that the primitives change;
- the registers and handle types of the Flow module, the handle types in the component `runtime`;
- every operation of the Action dialect that the Flow module declares, unchanged;
- a primitive operation for each operation of the Flow dialect that the Flow module declares (below).

## Operations of Primitives

The primitive that stands for an operation of the Flow dialect is named `runtime.` followed by the operation's name
without `flow.`, as `runtime.matchLit` stands for `flow.matchLit`; the correspondence is one to one. It is an operation
of the kind primitive (printed `primitive op`) of the Exec dialect and the component `runtime`, and has the signature,
contract, cost bound, laws, features and immediate operand of the Flow operation, of the same type; an operation
without a primitive, or whose immediate is of another type than its primitive's, is not converted. The state
component of the Flow dialect is `runtime`, in the places where the Flow operation names it. The arguments of a call
are those of the Flow call, in the same order, so that passes see the reads that the Flow dialect declares. A primitive
has no reference model, because each target prints it in place, in its own form; the conformance of a target per
primitive is checked as [Printing](printing.md#conformance) describes.

## Variables, Registers and Labels

- The variables, registers and labels of the Flow function keep their names, types and meaning in the Exec function:
  the registers `pos` and `cut` are the registers of the machine, and a register that holds a handle, the environment
  or the frame, is read and assigned with the calls that the Flow function holds.
- A label without a name, which no printer shows, is named `loop.` followed by a number.

## The Function

The function keeps its name, its parameters, its locals and its body, and its attributes become the attributes of the
Exec stage: each attribute of the Flow function except the record of the forms of the lowering, which the passes of the
Flow stage consume before the conversion, so a function that still holds forms is not converted. The verifier of the
Exec stage rejects a function whose attributes are of another stage, as it rejects an operation of the Flow dialect. The
body is a block labeled with
the function's failure label, so that an exit to that label leaves the body; the code that holds the printed body
continues after success and after failure. The functions of the Flow dialect are described in
[Functions](../flow-ir/functions.md).

## Action Expressions

An action expression of the action language, the action of a rule or of a line of an Operators Rule, the action
expression of a predicate or the value of a binding, is an action site of its table. The action expressions of a table
are lowered once, from Core IR, before the table is planned, into its **Action module**: one function for each action
site, in the order in which Core IR numbers the sites of the table (the sites of each rule by rule: its predicates and
bindings in the order of its body, the actions of the lines of an Operators Rule, then the rule's action). The module
declares the abstract machine, the compositions of the operators of action expressions ([Values](values.md)) with every
function they call, the component `runtime`, and the operations of the leaves of action expressions below, which are
operations of the Action dialect and legal at both stages. No operation of the Flow or the Exec dialect holds an action
expression: `flow.pred`, `flow.bind` and `flow.eval` name the site by its number, and a target finds its function in
the Action module of the table.

The Action passes of a target then rewrite the function of each site, under the obligation that it keeps the value
and the failure of its action expression; the bytecode VM and the closures run the functions as they are lowered. A
generated parser of Go or TypeScript runs `text-dispatch`, and the typed table of a Go parser also runs `field-compare`:

- With `text-dispatch`, a predicate that compares the text of one capture with string literals, `text($x) == "a" ||
  text($x) == "b"` and so on, first tests `action.uncontrolled`: without limit controls it takes the text of the capture
  with `text` and tests whether `action.textIn` finds it among the distinct literals; with them it evaluates the
  action expression as written. With two or more distinct literals the result is bound to a local first, which a
  target may print as one switch over the literals; with one distinct literal (repeats collapse) it is returned
  directly, as a plain equality.
- With `field-compare`, a comparison (`==`, `!=`, `<`, `<=`, `>`, `>=`) of which an operand reads a field is a call of
  `action.compare` on two operands: a field read is read by `action.fieldOperand`, after the value it reads from, and
  any other operand is its value made an operand by `action.operand`, in the order written. A string field is then
  compared without making a value of it.

After `go-struct-call` (below), the typed table of a Go parser runs `go-list-fields`. A field of a final struct (the
result of its rule or line) whose value is the list value that `hull` makes of the elements above a mark, and that
nothing else reads, is given to the constructor as those elements: the call is `action.new`*N*`e`*M*, *M* the
hexadecimal mask of such fields, which takes each of them as the elements, and the `hull` is
gone. In a parse that counts logical compute units, `units.since` on the mark charges the units of the hull for the
elements just before `action.elemsAbove` takes them, so the units and the points where they are charged are those of
the hull.

A cast to a type that every value fits checks nothing.

The function evaluates the action expression's operands in the order that the action expression evaluates them and calls one composition for
each operation of the action expression: `binary` for a binary operator, `unary` for a unary one, `member` for a member read, with
the kind of the member read and the name of the field or capture that the name of the member selects ([Member
Kinds](values.md#member-kinds)), `length` and `text` for the built-in functions, `convert` for a conversion to a
named node type and `conforms` for a cast. The function returns the action expression's value and its failure, null when the action expression
does not fail, as a composition does. Each composition that can fail is the value of a `Let` of its value and its
failure, followed by a branch that returns the null value and the failure when there is one. A cast keeps its operand
in a local and, when `conforms` rejects it, returns the failure that `action.castError` makes of it. The caller handles
the failure: a predicate or a binding fails, and an action ends the parse with an evaluation error. A Go parser
may evaluate the action of a rule in place, inside the function of its rule: its step `go-in-place` adds,
beside the function of each rule's action, a function that assigns the value instead of returning it and ends the parse
at each failure with `action.raise`. It may also add a function that gives the same value in its static type, where
that is a struct type or a join of struct types (`typed-actions`): its last constructor is `tval.new`, which takes all
fields and the range of the rule's body and returns the struct, and `tval.capture` reads a capture that the rule holds
in a register of its static type. Such a rule evaluates the function with `tval.eval`, which has the value, the units and the failures of `runtime.eval`, and
returns the value in that type; `tval.box` gives the value of the runtime that it is, wherever another operation takes
it. The lists of such a struct may be made from a scratch stack: the rule pushes the elements with `tval.push` where it
matches them, cuts the stack with `tval.cut` on every way that drops them, and the function takes their range as a
`tval.part` and makes the list with `tval.take`. A rule that returns such a list may return the `tval.range` instead, and
its function then counts the units of the list with `tval.made`. A value of a string node type may stay as the two
offsets of its match, `tval.offsets`, and `tval.str` makes the node where a struct field or the result stores
it. An element of a list is pushed in that form, and `tval.take` makes its node. On an input whose texts are copies,
`tval.offsets` makes the match cell instead, with the text of the literal in its operand if it has one, and the register
holds the cell as it holds that of a memo entry. A held join takes such offsets with `tval.up` and a struct value with
`tval.hold`, and `tval.str` gives the value of the join. A logical operator calls `logic` on its left operand, and
evaluates its right operand and calls `logic` on it only when the left one does not decide the result. An equality or
inequality of two calls of `text` compares the two strings with `action.textEqual`, without making a value of either.

A tuple literal and a call of `list` take the mark of the elements gathered (the component `gathered`) with `action.kids`, push the
value of each element with `push`, take the elements gathered above the
mark with `action.elemsAbove` and make the tuple or list value of them with `hull`. A call of `concat` pushes the
elements of each argument with `pushItems`; when every argument is a call of `list`
or such a call of `concat`, the elements of the arguments are pushed as `list` pushes them, without making the lists
of the arguments; a call of `map` among them pushes its elements as `map` pushes them, below. A target that counts
compute units counts the elements of such a list too. Except for a `map` of a projected capture (below), it does so
after it has pushed them all: `units.add` counts those of a `list`, and `units.since` those of another `map` or an
inner `concat` from a mark taken before the first. An evaluation that fails among them counts none, as where the list
is made. A struct literal evaluates its field values in the order written. The lowering makes
an empty struct with `action.struct` and, for each field in that order, sets the field with
`action.setField` and widens the range of the struct with `cover`; `made` then records
the struct. The typed table of a Go parser has a constructor for each struct type: its step `go-struct-call` makes
each struct literal one call of it, with `action.new` followed by the number of fields that the type declares, passing the values in the order the type declares the fields and nil for a field
that the literal does not give; a value is kept in a local before the next one is evaluated only when the literal
gives the fields in another order.

A built-in function that takes a function (`map`, `filter`, `foldl` and `foldr`) evaluates its arguments other than
the lambda in the order written, reads the elements of its list argument with `items`, which fails for a value that
is not a list, a tuple or nil, and loops over them. Each step of the loop counts the visit with `seq.step` (below), takes the
element with `itemAt` and evaluates the body of the lambda in place, with its parameters bound to locals of the loop;
a parameter is read with `val.unbox`, since it may hold a box. `map` takes the mark of the elements gathered with
`action.kids` after its list argument, pushes the value of the body for each element with `push` and makes the list
value of the values above the mark with `hull`. `filter` does the same, but calls `filterKeep` on the value of the
body and pushes the element itself, as it is, with `action.keep` when it keeps it. In each step of `map` and
`filter`, the build range of the body is the element's: `enter` sets it after `seq.step` and returns the build range
before, into two locals, and `act.setSpan` restores it after the `push` or the `action.keep` of the step. `foldl` and `foldr` keep the
accumulator, their first argument, in a local, bind it and the element to the parameters, and assign the value of the
body to it; `foldr` takes the elements from the last. A call `map($x, (e) => e.$f)` of a projected capture `x`, a
capture whose elements the target keeps as the captures `f` of the elements, makes a list value of the elements of
`x` as they are with `action.copyList`; when it is an argument of a `concat` whose arguments are pushed as they are
made, its elements are pushed with `pushItems`, as those of an argument of `concat`. A target that counts compute
units then calls `units.items(x, 2)` before `pushItems`: it counts two units for each element of `x`, the visit of
`map` and the element of the list that `map` would build.

A target can take a list as it is for a call `concat(x)` that has the value of its argument
([Direct Lists](../core-ir/actions.md#direct-lists)): the call makes the empty list if `items` finds no element in `x`, and
is `x` otherwise. For another call `concat(x)` it can make a list of its own that holds the elements that `items` returns
where they are, with `action.shareList`. A target that counts compute units counts one for each element in both, as for the
list that the copy makes.

A target that counts compute units calls `seq.step` for each element that a loop of `map`, `filter` or a fold visits:
each visit is an event of one unit. A target that does not count them calls no `seq.step` there. The visits of the
elements that a cast examines are inside `conforms`, for every target. A variable is read into a local where the action expression
reads it, since reading it charges the budget; the other leaves are operands of the calls that read them. The
function takes the context that the action expression is applied to as its one parameter, which `member`, `push`, `pushItems`, `hull` and
`made` take. An action expression lowered for its value returns it and has the signature of the callable type `Action`. A function in
place of an action, which assigns the value as its last statement to a local of the function that the target
declares, has no results and is never a `Action` handle.

### Rooms

An action expression that knows the number of the elements of a list or a tuple before it makes the value can put
the elements into the places of the value directly, instead of on the elements gathered, from which
`action.elemsAbove` copies them. A **room** (the handle type `Room`) is these places. `action.room` makes a room of a
number of places, `action.put` fills the next place with one element, `action.putItems` fills the next places with
the elements that `items` returned, and `action.filled` gives the elements of the full room to `hull`. The places are filled
in order, so each is written exactly once. The type of what a place holds is the target's: a target whose lists hold
values of a static type makes a room of that type with the same operations.

- **Compute units.** No operation of a room counts a unit. `hull` counts the elements of the value it makes, as it
  does for elements gathered, and `units.add` and `units.items` count those of a list that a fused `concat` does not
  make, after its last element is in the room.
- **Memory.** `action.room` takes the memory of the elements of the value, all of it before the first place is
  filled, and `hull` takes the room over without taking more. The elements are never on the stack of the elements
  gathered, so that they do not count in its peak. The memory of a room counts as that of every value that a parse makes
  and may abandon.
- **Length.** A number of places over the maximum length of a list ends the parse, before any memory is taken, with
  the error of `hull` for so many elements.

The size of a room is a sum of constants, of `seq.len` of the elements that `items` returned, and of `action.count` of a
list, which gives the number of its elements before `items` reads it: `items` still fails in its own place for a value that is not a
list, and `action.count` gives 0 for it. The verifier of the Action module checks each room of a function:

- the room is the value of a local that is assigned once;
- the statements after it in its block fill it: `action.put` fills one place, `action.putItems` one for each element that it is
  given, and a loop over the elements of a list whose body has one `action.put`, reached on every way to the end
  of the body, one for each element of the list. An evaluation that fails returns, or ends the parse, and leaves
  the room;
- the places filled are the size, as the same sum of the same constants and lists, where `action.filled` takes the
  elements;
- one `hull` takes over the elements, and nothing else reads them or the room.

So a value never has an unfilled place, and a target need not check it. The lowering of action expressions does not make
rooms yet: it gathers the elements of every list and tuple, as described above.

### Leaves

The operations of the leaves are primitive operations of the Action dialect, of the component `runtime`, each with an
immediate operand of the type that the table names:

| Operation | Immediate operand | Contract |
|:--|:--|:--|
| `action.const` | the constant | Returns the constant. |
| `action.read` | the capture, local or variable | Returns its value. |
| `action.readText` | the capture | Returns the text of a capture whose slot holds the range of its match (a text slot of a function that keeps the text of its text captures), as `text` returns the text of the value it stands for. |
| `action.name` | a name | Returns the name, an operand of `member`, `push` and `pushItems`. |
| `action.field` | a member and the name it reads | Returns the name of the field or the capture that the member reads, an operand of `member`. A target whose comparison of names charges less for the same string data than for equal bytes cuts it from the name of the member, so that the charge does not depend on whether equal literals share their data. |
| `action.nodeType` | the name of a named node type | Returns the node type, an operand of `convert`. |
| `action.castType` | the cast | Returns the checked type of the cast, an operand of `conforms`. |
| `action.raise` | none | Ends the parse with the failure it is given, for an action evaluated in place. |
| `action.castError` | the cast | Returns the failure of the cast of the value it is given. |
| `action.textEqual` | none | Returns whether two strings are equal, as `==` compares them. |
| `action.fromStr` | none | Returns a string as a value. |
| `action.struct` | the struct literal | Returns a new struct of the type of the literal with no field set, an empty range and the literal's layout: the names of its fields in the order the literal writes them. |
| `action.setField` | the name of the field | Sets the field of a struct that the action expression is making to a value. |
| `action.fromObj` | none | Returns a struct, list value or tuple value as a value. |
| `action.copyList` | none | Returns a new list value of the elements that `items` returned, as they are; a target that bounds the work charges for copying them. |
| `action.shareList` | none | Returns a new list value of the elements that `items` returned, with the range that `hull` gives them, counting nothing: the list and the value that `items` read can hold the elements in one place, since no operation changes them there. |
| `action.count` | none | Returns the number of the elements that `items` returns of a value, and 0 for a value for which `items` fails. |
| `action.room` | none | Returns a new [room](#rooms) with the number of places it is given, none of them filled, and takes their memory. |
| `action.put` | none | Fills the next place of a room with an element. |
| `action.putItems` | none | Fills the next places of a room with the elements that `items` returned, in order and as they are; a target that bounds the work otherwise than by compute units charges for copying them, as `act.pushAll` does. |
| `action.filled` | none | Returns the elements in a room whose places are all filled, for `hull` to take over. |
| `action.new`*N* | the struct literal | Returns the struct that the constructor of its type makes of the values of its N declared fields. |
| `action.new`*N*`e`*M* | the struct literal | `action.new`*N* for a final struct whose fields of the mask *M* are given as the elements of a list value that only the constructor reads: the target converts the elements to the field, or makes the list value of them as `hull` does but charging nothing. |
| `action.fieldOperand` | the name of the member | Reads the field of a value as `member` does and returns it as an operand of `action.compare`, with the failure of the read; a string field stays a string. |
| `action.operand` | none | Returns a value as an operand of `action.compare`. |
| `action.compare` | the comparison operator | Applies the comparison to two operands as `binary` does, comparing two strings directly, and returns the value and the failure. |
| `action.uncontrolled` | none | Returns whether the parse runs without limit controls. |
| `action.textIn` | the distinct literals | Returns whether a string is one of the literals, charging nothing. |
