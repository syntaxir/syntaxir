# Type Soundness

Arata Furukawa · Last revised 2026-12-23

This proof shows that the types of the [Type System](../language/types.md) and
the rules of [Type Checking](../language/type-checking.md) are sound: in a
grammar that the checker accepts, every value that a rule produces in a parse
is a value of the rule's type, every capture, variable and struct field holds a
value of its type, and every Action Expression that completes gives a value of
its static type. An action stops with a run-time error only at the places that
the specification leaves to run time, which the proof lists.

The proof first gives the types a meaning, a relation between values and types
that follows the check a cast makes when it runs. It then shows that
assignability, joins, zero values and conversions respect that relation, and
that each Rule Expression and each Action Expression produces what its type
says, by induction on the evaluation of a parse.

The proof is about the evaluation that the language chapters define, with the
reuse that the runtime specification allows. It holds for every backend that
evaluates as they define, in batch parses, recognition, typed parses, prefix
parses, streams and [Documents](../runtime/documents.md), with and without the
insertion of missing tokens.

## Definitions From the Specification

The proof cites the following rules, and no other rule about types or values.

### Values

- **(M1) Values.** A value is a node, a struct, a tuple value, a list value, an
  `int`, a `string`, a `bool` or `nil`. A node is a string node, a tuple node, a
  list node or an error value; a string node holds its text, a tuple node the
  tuple of its elements and a list node the list of its elements, each element
  a value or `nil`. An error value is a range that `#recover` skipped, or a
  `missing` token that `#missing` inserted, with its `expected` and `message`
  fields; it has no value. A node of a named node type carries the name of the
  type. A struct carries its struct type and the fields that its constructor
  set. A function is not a value
  ([Node Model](../runtime/nodes.md#node-model),
  [Built-In Types](../language/types.md#built-in-types),
  [Field Access](../language/actions.md#field-access)).
- **(M2) Values of Rule Expressions.** A literal, a character class, `.` and
  `a #atomic` produce a string node. A sequence produces a tuple node of the
  values of its elements that have a value, in order; the elements of a group
  or of a call of a hidden rule without an action are elements of the
  enclosing sequence, and a recovered expression is one element. A choice
  produces the value of the alternative that matched, or `nil` when that
  alternative has no value and another has one. A repetition produces a list
  node of the values of its iterations, and an iteration without a value is
  the unit `()`. An optional produces the value of its operand or `nil`, and
  an optional of an expression without a value has no value either. A
  capture produces the value of its operand, or the unit `()` with the range
  that its operand matched when the operand has no value. A rule call produces the value of
  the rule, and a rule whose body has no value produces the unit `()`, the
  empty tuple node, with the range that it matched. Anchors, the cut, a discard, `_`, `_|_`, a lookahead and a
  predicate have no value
  ([Values and the Concrete Syntax Tree](../language/parser-expressions.md#values-and-the-concrete-syntax-tree),
  [Hidden Rules](../language/actions.md#hidden-rules)).
- **(M3) Recovery and insertion.** A `#recover` whose expression fails and
  whose skip consumes input produces an error value in place of the value of
  the expression; an expression without a value stays without one, apart
  from an expression of type `_|_`, which never matches: its recovery
  produces an error value, as in `("a" _|_) #recover(skip="z")`. A `#missing`
  literal that inserts produces a `missing` value
  ([`#recover`](../language/pragmas.md#recover),
  [`#missing`](../language/pragmas.md#missing)).
- **(M4) Captures.** A capture records the value of its operand under its name
  in its scope, a rule body or one iteration of a repetition. A capture that
  did not match is `nil`, and a capture made in a match that backtracking
  undid does not survive: a name then holds the value of the last of its
  captures that survives, or `nil` when none does. The node of a sequence
  that is the operand of a capture, an alternative of a choice or the operand
  of `?` carries the captures made inside it, at their places within it, as
  well as the scope does
  ([Field Access](../language/actions.md#field-access)). A capture inside a
  positive lookahead is kept beside the tuple of its scope. A capture inside an expression that `#recover`
  annotates is not made when the expression fails and is recovered, whether
  or not the expression has a value, while a capture of the recovery itself,
  as `x:("a" "b") #recover(skip="z")`, is made whether the expression
  matches or is recovered
  ([`#recover`](../language/pragmas.md#recover)). Captures are not allowed
  inside `#atomic`, `-`, `!` and the skip of a recovery
  ([Capture](../language/parser-expressions.md#capture)).
- **(M5) Rule values.** A rule without an action produces the value of its
  body; one with a Value Action produces the result of the action, which runs
  after the body succeeds. A rule whose declared type is exactly a named node
  type `N` converts its value to `N`; an inline action is a call of a hidden
  rule whose action it is
  ([Actions](../language/actions.md),
  [Inline Value Actions](../language/actions.md#inline-value-actions),
  [Named Node Types](../language/types.md#named-node-types)).
- **(M6) Operators Rules.** An Operators Rule produces the value of an operand
  line, or of an operator applied to the values of its operands: the result of
  its action, or without one a tuple node `(lhs, op, rhs)`, `(lhs, op)` or
  `(op, rhs)`. A rule declared with exactly a named node type `N` and without a
  whole-rule action converts the value of each operator to `N`. A whole-rule
  action runs once per call on the folded value `$value`
  ([Operators Rule](../language/operators-rule.md#value-actions),
  [Whole-Rule Action](../language/operators-rule.md#whole-rule-action),
  [Named Node Types](../language/operators-rule.md#named-node-types)).
- **(M7) Actions.** The operators and built-in functions compute their results
  as [Operators and Functions](../language/actions.md#operators-and-functions)
  defines. A field of a struct that the constructor left out reads as the zero
  value of its declared type. `.Value` of an error value is `nil`. A list
  function treats `nil` and an error value as an empty list. A run-time error
  of a Value Action ends the parse; one of a Predicate Action makes the
  predicate fail ([Types and Errors](../language/actions.md#types-and-errors)).
- **(M8) Variables.** Every parse starts with each variable bound to its initial
  value; a binding binds the value of its expression, and a binding whose
  expression raises an error makes its predicate fail and binds nothing.
  Bindings end with the call that made them and are undone by backtracking
  ([Variables](../language/predicates.md#variables)).
- **(M9) Reuse.** A parse may answer a call from a memo entry, iterations from a
  record and, in a Document, results of earlier parses. What it reuses is the
  outcome of an earlier completed evaluation of the same call or iterations, in
  the same parse or an earlier parse of the same Document
  ([Evaluations of Rules](../runtime/parsing.md#evaluations-of-rules),
  [Reuse Model](../runtime/documents.md#reuse-model)), and by the
  [Memoization](memoization.md) and [Documents](documents.md) theorems it is
  the outcome that evaluating again would give. A stream hands elements of its
  repetition to the caller and leaves them out of the returned list
  ([`#stream`](../language/pragmas.md#stream)).

### Types

- **(T1) Types.** The types are `bool`, `int`, `string`, `node[T]`, `error`,
  `missing`, `_`, `_|_`, tuple types `(T1, ..., Tn)`, list types `[]T`,
  optional types `*T`, joins `T | U`, meets `T & U`, struct types and named node
  types `type N = node[U]`, and the type that is not known, which no Type
  Expression denotes and which this proof writes `unknown`, as diagnostics
  print it ([Types That Are Not
  Known](../language/type-checking.md#types-that-are-not-known)), and the
  reference `r` to the type of a rule `r`, which a call gives (T5) and which
  stands for the type $T_r$ that the checker gives `r` (T9). An alias stands for its right-hand side and never
  refers to itself. A node type that the checker infers also records, for each
  capture of the node, where the node holds it, its type, and whether it is
  always made. A join is normalized: nested joins are flattened, duplicate
  members removed, and a join with an optional member is optional; a join with
  a member `unknown`, and `*unknown`, are `unknown`. Members are duplicates
  when they are written alike, which for an inferred node type locates its
  captures without their types: the member kept takes, for each capture, the
  join of the types of the duplicates, and is not always made where one of them
  is not. A member that is another member with the empty list type `[]_|_` in
  place of some of its list types is removed in the same way, its capture
  types joined into the other
  ([Type System](../language/types.md),
  [Rule Expression Types](../language/type-checking.md#rule-expression-types)).
- **(T2) Admission.** A cast `x.(T)` checks the value of `x` against `T`:
  `int`, `string` and `bool` admit values of that kind and `nil` admits `nil`;
  `*T` admits `nil` and what `T` admits; a join admits what a member admits;
  a struct type admits structs of that type; `node[T]` admits a string, tuple
  or list node, named or not, whose value `T` admits, and no error value; a
  named node type `N` admits a node whose name is `N`; a tuple type admits a
  tuple value of as many elements, each admitted by its type; `[]T` admits a
  list value whose every element `T` admits; `error` admits error values and
  `missing` values; `_` admits every value and `_|_` none
  ([Values and Constructors](../language/actions.md#values-and-constructors),
  [Casts](../language/actions.md#casts),
  [Top, Bottom, Join and Meet](../language/types.md#top-bottom-join-and-meet)).
- **(T3) Assignability.** The rules of
  [Assignability](../language/types.md#assignability), including those for
  named node types, and that the meet `T & U` is assignable to `T` and to `U`.
  An unnamed node type that records captures, which only inference gives,
  takes a node type only when it locates the same captures at the same places,
  each of a type assignable to the recorded one, and always made where the
  recorded one is ([Node Types](../language/types.md#node-types)). A rule
  reference `r` is assignable where $T_r$ is, and takes what $T_r$ takes.
- **(T4) Zero values.** The table of
  [Zero Values](../language/types.md#zero-values), and that a constructor of a
  struct must set every field whose type has no zero value.
- **(T5) Rule Expression types.** The table of
  [Rule Expression Types](../language/type-checking.md#rule-expression-types),
  with [`_|_`](../language/pragmas.md#recover) for an expression that never
  matches. A choice some of whose alternatives have no value is optional, as
  its value is `nil` when such an alternative matched (M2). A recovered
  expression has the join of its type and `error`, and a `#missing` literal
  the type `node[string] | missing`.
- **(T6) Capture types.** The rules of
  [Types of Captures](../language/type-checking.md#types-of-captures): a
  capture has the type of its operand, and `*T` when it is made only in some
  alternatives of a choice, inside an optional expression, or inside a
  recovered expression; a name captured more than once has the join of its
  captures, optional unless one of them is always made. A choice counts the
  alternatives that capture a name, not its captures: a name that every
  alternative that may match captures, with any operands and as often as each
  does, and that always makes the name when it matches, is made whichever
  matched, so `(x:"a" / x:"b") "c"` gives `$x` the type `node[string]`, while a
  name that some of them do not capture, or captures only where it may not be
  made, is optional, as in `(x:"a" x:"b" / "c")` and `(x:"a"? "c" / x:"b") "d"`. In a Predicate Action
  a capture has the join of the types of its captures in the scope, without
  `nil` from them when one of them is made on every path to the predicate, and
  optional otherwise: on every path means earlier in a sequence, in every
  alternative of an earlier choice, or in an earlier positive lookahead, and
  not inside an optional expression, a recovered expression or the element of
  a repetition, whose captures belong to its iterations
  ([Predicate Actions](../language/predicates.md#predicate-actions)).
- **(T7) Action Expression types.** The table of
  [Action Expression Types](../language/type-checking.md#action-expression-types),
  the operand types of [Operator Precedence and
  Types](../language/actions.md#operator-precedence-and-types), the argument
  rules of [Built-In Functions](../language/actions.md#built-in-functions), and
  the rules of [Field Access](../language/actions.md#field-access): a field
  access is rejected on a receiver whose static type may be `nil`, a member of
  a join without the field is rejected unless it is a recovered value, which
  makes the result optional, and the result is otherwise the join of the types
  of the field in the members. `==` and `!=` are accepted only when every
  member other than `nil` of the type of one operand is the one type `int`,
  `string` or `bool` of every such member of the other, or one operand has no
  member other than `nil`, or an operand is of type `_` or `unknown` or nested
  deeper than the checker follows
  ([Operators and Functions](../language/actions.md#operators-and-functions)).
  `len` takes strings, nodes, error values, list values, tuple values and
  `nil`, and the functions are arguments only of `foldl`, `foldr`, `map` and
  `filter`.
- **(T8) Checks.** A grammar compiles only if the checker reports none of the
  [Checked Errors](../language/type-checking.md#checked-errors): in
  particular, each rule value, constructor field, typed-list element and
  binding has a static type assignable to its target, or is converted to a
  named node type, and a value of type `_` or `unknown` meets there only the
  type `_`. A type with a part `unknown`, also inside a node, meets there only
  a target with `_` or `unknown` at that part (T13); this holds for the value of
  each line of an Operators Rule, the tuple node of an operator without an
  action included, and an element of a typed list `[]T{...}` that is `unknown`
  as a whole is an error even for `[]_`.
- **(T9) Inference.** A rule without a declared type has the type of its body,
  or of its action. A rule with a declared type has that type, as a node type
  with the captures that inference gives its value when the declared type is
  an unnamed node type. A reference `r` stands for $T_r$; a reference that
  leads back to itself through references, joins and optional types alone, not
  inside a node, a list or a tuple, stands for no value there, `_|_`, the least
  fixed point of the chain. Rules are inferred after the rules they call outside
  their recursive group. A recursive group is inferred in rounds from `_|_`:
  each round gives every rule of the group the join of its type in the
  previous round and the type of its body or action under the types of the
  previous round; from the ninth round on, a rule whose type changes is widened
  to `unknown` for the rest of inference, and the rounds end with the first
  round in which no type changes. The
  accumulator of `foldl` and `foldr` is widened to the join of the initial
  value and the result of the function until the result is assignable to it
  or the join is the same type, capture types included,
  or the call is an error; a result whose type has `unknown` where the
  accumulator's type is more specific is not assignable to it (T13), and
  widens it to `unknown`
  ([Type Inference](../language/type-checking.md#type-inference)).
- **(T10) Operators Rule types.** With a declared type `T` and no whole-rule
  action, the values of all lines are assignable to `T` and `$lhs` and `$rhs`
  have type `T`; without a declared type, the rule has the join of the types
  of its lines; with a whole-rule action, `$lhs`, `$rhs` and `$value` have the
  folded type, the least fixed point of that join with `$lhs` and `$rhs` of
  that type, computed in rounds from `_|_`. When it still changes in the
  ninth round, `$lhs` and `$rhs` are widened to
  `node[_]` when the type of every line, with `$lhs` and `$rhs` of type
  `node[_]`, is assignable to `node[_]`, and to `unknown` otherwise, and `$value`
  has the join of the lines so typed. The result of the action is assignable
  to the declared type ([Types](../language/operators-rule.md#types)).
- **(T11) Conversion.** A conversion to `N`, by `N{x}`, by a rule declared
  `N` or by an Operators Rule declared `N`, is accepted only when every
  alternative of the static type of the value is a node, named or not, whose
  underlying type is assignable to the underlying type `node[U]` of `N`, and it
  gives the node the name `N` and keeps its value
  ([Named Node Types](../language/types.md#named-node-types)).
- **(T12) Variables.** A variable has the type `int`, `string` or `bool` of its
  declaration, its initial value has that type, and a binding is accepted only
  if the static type of its value is assignable to it; a read has that type
  ([Variables](../language/predicates.md#variables)).
- **(T13) The type that is not known.** A value of type `unknown` is accepted
  as the operand of every operator, the argument of every built-in function,
  the receiver of every member access and a list or an index. The result has
  the type that the operation gives an operand of the kind it takes, or
  `unknown` for `+`, `x.Name`, `x.$y`, `x.Value`, `x.Start`, `x.End`, `x[i]`
  and the elements that list functions read; when the operation runs, an
  operand of another kind raises a run-time action error. For assignability
  (T3), `unknown` is assignable only to `_` and `unknown`, as `_` is, and a type
  with a part `unknown` only where the target has `_` or `unknown`, where the
  parts of a node type are those of its value and the types of the captures that
  the target records; a type nested deeper than the checker follows is taken to
  have such a part. A value
  of type `_`
  is accepted only by `==`, `!=` and a cast
  ([Types That Are Not Known](../language/type-checking.md#types-that-are-not-known)).

## Typing of Values

The proof gives each type a set of values. The relation $v : T$, read "$v$ has
type $T$", is defined by induction on the size of $v$, and for a given $v$ on
the size of $T$. The size of a value counts its parts: the value of a node and
the values that the node's captures hold beside its value, the fields of a
struct, and the elements of a tuple or a list. The size of a type counts its
parts with aliases unfolded, which never refer to themselves, while a named
node type and a struct type count as one and are not unfolded there. Their
clauses below read only the value of the node or the fields of the struct,
which are smaller than $v$, against the declared type, so the definition is
well founded also for recursive types such as `type Tree = node[[]Tree]`: the
clause of `Tree` reads the list of a node of `Tree`, a smaller value, against
`[]Tree`.

- $v$ : `_` and $v$ : `unknown` for every $v$; no $v$ has type `_|_`.
- $v$ : `r`, for the reference to the type of a rule `r`, if $v$ : $T_r$.
  Unfolding a reference does not make $v$ smaller, so the size of the type
  counts the types that references stand for: a reference back to itself
  through references, joins and optional types alone stands for `_|_` there
  (T9), and so admits no value, the least fixed point of the clause; every
  other reference unfolds, after finitely many references, joins and optional
  types, to a type whose other references lie inside a node, a list or a
  tuple, which the next clauses take apart on smaller values.
- $v$ : `int`, `string` or `bool` if $v$ is a value of that kind; `nil` : `nil`.
- $v$ : `*T` if $v$ is `nil` or $v$ : $T$.
- $v$ : $T \mid U$ if $v$ : $T$ or $v$ : $U$; $v$ : $T$ `&` $U$ if both hold.
- $v$ : `node[T]` if $v$ is a string, tuple or list node, with or without a
  name, whose value has type $T$, and whose captures are those that the type
  records, below.
- $v$ : `N`, for a named node type `N = node[U]`, if $v$ is a node named `N`
  whose value has type $U$; a named node type records no captures.
- $v$ : `S`, for a struct type `S`, if $v$ is a struct of type `S` and every
  field that its constructor set holds a value of the field's declared type.
- $v$ : $(T_1, \dots, T_n)$ if $v$ is a tuple value of $n$ elements and each
  element $v_i$ : $T_i$.
- $v$ : `[]T` if $v$ is a list value and each element has type $T$.
- $v$ : `error` if $v$ is an error value, including a `missing` value;
  $v$ : `missing` if $v$ is a `missing` value.

**Captures of a node type.** A node type that inference gives records the
captures of its scope by name (T1). A name has a **record** for each of its
captures in a sequence, and one for its captures in the alternatives of a
choice, which joins their types and takes the union of their locations, one
for each shape of the alternatives' values. A record gives its capture's
**locations**, its type when it is made, and whether it is always made. A
location is a path or **beside**: a path is a sequence of indices, the first
selecting an element of the node's tuple and each next one an element of the
tuple of the node that the previous one selected, and beside is a capture of
a positive lookahead, whose value is kept beside the tuple (M4), or of an
alternative that never matches, which is never made. A node $v$
has the captures that its type records if, for each name $y$ that the type
records:

- when $y$ holds a value $w$ other than `nil` in $v$, some record of $y$
  locates $w$, at the element that one of its paths selects in $v$ or beside
  the tuple, and $w$ has that record's type when made;
- when $y$ holds `nil`, the type of $y$ admits `nil` (T6): no record of $y$
  is always made, or one of them has a type when made that admits `nil`, as a
  capture of a choice whose matched alternative has no value does.

For `rule s = k:num "=" k:("x" "y")` the type records two records of `k`, at
the paths `(0)` and `(2)`; the value that `k` holds is the node of the second
capture, at the path `(2)`, of the type of that record. For `rule a = &(k:n)
[0-9]` the one record of `k` is beside and always made, so a node of `a` holds
in `k` a value of the type of `n`.

A value is **well formed** if every node named `N` within it has type `N`, and
every struct of type `S` within it has type `S`. Within a well-formed value,
the name of a node and the type of a struct say everything that the relation
asks of them.

## Lemma 1 (Admission)

For every type $T$ other than a meet and every well-formed value $v$, the
check of a cast to $T$ (T2) succeeds on $v$ if and only if $v$ : $T$.

**Proof.** By induction on $v$ and $T$ as in the definition. A cast is never to
`unknown`, which no Type Expression denotes. For `_`, `_|_`,
the scalars, `nil`, optional types, joins, tuple types, list types, `error` and
`missing`, the clauses of (T2) and of the relation are the same, with the
induction hypothesis for the parts. For `node[T]`, (T2) asks that the value of
the node be admitted by $T$, which by the hypothesis is that it has type $T$; a
type written in a cast records no captures. For a named node type `N`, (T2)
checks only the name; a node named `N` within a well-formed value has type `N`,
and conversely $v$ : `N` asks that $v$ be named `N`. For a struct type `S`,
(T2) checks only the struct type, and a struct of type `S` within a
well-formed value has type `S`. (T2) does not list meets: a meet resolves to
a type by the rules of (T3), which is assignable to both of its operands, so a
value that the check of the resolved type admits has both types by Lemma 2. ∎

## Lemma 2 (Assignability)

If $V$ is assignable to $T$ (T3) and $v$ : $V$, then $v$ : $T$.

**Proof.** By induction on the derivation of assignability, and inside it on
$v$. Same type: immediate. $T$ = `_` or `unknown`: every value has those types. $V$ = `_|_`: no
value has type `_|_`. $V$ a join: $v$ has the type of one member, which is
assignable to $T$. $T$ a join: $v$ : $V$ and $V$ is assignable to a member, so
$v$ has the type of that member and so of the join. $T$ = `*U`: $v$ is `nil`,
which has type `*U`; or $V$ = `*W` with $W$ assignable to $U$, and $v$ is `nil`
or $v$ : $W$, hence $v$ : $U$; or $V$ is assignable to $U$. $T$ = `node[_]`:
$v$ is a string, tuple or list node, and its value has type `_`. $T$ =
`node[U]` and $V$ = `node[W]` with $W$ assignable to $U$: the value of $v$ has
type $W$, hence $U$ by the hypothesis on the smaller value. A target written
in a grammar records no captures. A target that records captures takes $V$
only when $V$ locates the same captures at the same places, each of a type
assignable to the recorded one and always made where the recorded one is
(T3): a capture of $v$ that the target records is located there, holds when
made a value of the type that $V$ records, hence of the target's by the
hypothesis on the smaller value, and is made where the target says it is. $V$ = `N` with underlying `node[W]` and $T$ = `node[U]`
with $W$ assignable to $U$: $v$ : `N` gives $v$ : `node[W]`, and the case
before applies; an unnamed `node[U]` admits nodes whatever their names. The
named node rules that deny assignability add no case. $T$ = `[]U` and
$V$ = `[]W`: each element. Tuple types: each element, with the same number of
elements. $T$ = `error` and $V$ = `missing`: a `missing` value is an error
value. A meet $V$ = $A$ `&` $B$ is assignable to $A$ and to $B$, and $v$ : $V$
gives both. ∎

A rule reference `r` is assignable as $T_r$ is, and $v$ : `r` is $v$ : $T_r$,
so the cases above apply to $T_r$.

**Joins.** $v$ : $T$ gives $v$ : $T \mid U$, and the normalization of a join
(T1) keeps the relation: flattening changes no member set, and $v$ : $A \mid$
`*B` if and only if $v$ : `*(A | B)`, as both hold exactly when $v$ is `nil`,
$v$ : $A$ or $v$ : $B$. A duplicate that is removed, or a member with `[]_|_`
that is removed below another, differs from the member kept at most in the
types of its captures and in lists that hold no element: a node of either has
its value at the places of the kept member's type, and each capture holds,
when made, a value of the type of one of them, which the joined type of the
capture admits, and is made where both say it always is. So the kept member
has every value of the removed one. The order of the members
of a join, which inference does not count as a change (T9), is not a
difference of meaning.

## Lemma 3 (Zero Values)

Every type $T$ that has a zero value (T4) has $z_T$ : $T$, and $z_T$ is well
formed.

**Proof.** `0`, `""` and `false` have their types; the empty list has every
list type, including `[]_|_`; `nil` has every optional type and `_`. The tuple
of the zero values of its elements has the tuple type by the claim for each
element, by induction on the type. A struct type `S` has a zero value only if
every field type has one, without a path back to `S` through fields and tuple
elements, so the induction on that path is finite; the zero value is the struct
of type `S` with no field set, which has type `S` vacuously, and a read of a
field gives the zero value of the field type, which has that type by
induction. ∎

## Lemma 4 (Conversion)

If $x$ has a static type $X$ that a conversion to `N = node[U]` accepts (T11)
and $x$ : $X$, the converted value has type `N` and is well formed when $x$ is.

**Proof.** $x$ has the type of an alternative of $X$, which (T11) requires to
be a node type, named or not, with an underlying type `node[W]` assignable to
`node[U]`. So $x$ is a node whose value has type $W$, hence $U$ by Lemma 2,
and $x$ is not `nil` or an error value, which (T11) rejects with the scalars,
`_` and `node[_]`. The conversion keeps the value and sets the name to `N`, so
the result has type `N`, and the values within it are those of $x$. ∎

## Setting

The proof is by induction on the order in which evaluations complete, across
all parses of a Document: an evaluation completes after the evaluations of its
parts, and a reused result after the evaluation that it is the outcome of. The hypothesis for an evaluation is the theorem for every evaluation
that completed before it, which includes every result that it reuses (M9).
A left call that a growth answers reads the growing result, the outcome of an
earlier step of that growth, which completed before the step that reads it
([Growths of Left Recursion](../runtime/parsing.md#growths-of-left-recursion)),
so the hypothesis covers it as it covers a reused result.
The theorem is about a grammar that the checker accepts (T8), with the types
that the checker gives: the declared type of each rule and capture, the
inferred type of a rule without one (T9), and the type of each Action
Expression (T7).

A **typing environment** of an action, predicate or line is its captures with
their types (T6), the variables with their declared types (T12), the
parameters of the lambdas around it with the types that the checker gives
them, and in an Operators Rule `$lhs`, `$rhs`, `$op` and `$value` with their
types (T10). A run-time environment **matches** it if each name holds a
well-formed value of its type.

## Lemma 5 (Rule Expressions)

Let a Rule Expression $e$ of a rule succeed in an evaluation whose callees
satisfy the theorem. Then the value that $e$ contributes, if it has one, is
well formed and has the type of $e$ (T5), and each capture made in $e$ that
survives holds a well-formed value of the type of its operand. Moreover the
captures of $e$ are where its records (T5) put them, relative to the elements
that $e$ contributes to the tuple of its scope (M2): (a) the last capture of a
name $y$ made in $e$ that survives is at a location of a record of $y$ in $e$
and has that record's type when made, and (b) when a name $y$ has a record in
$e$ that is always made and no record of $y$ in $e$ has a type when made that
admits `nil`, a capture of $y$ is made in $e$ and survives, and so holds a
value other than `nil`. So
the node of a scope, a rule body or an iteration of a repetition, has the
captures that its type records (Typing of Values), and so has each node that
$e$ builds for a sequence of several elements in the place of one element, as
the operand of a capture, an alternative of a choice or the operand of `?`:
its type records the captures inside it relative to its own tuple (T5), and
it carries them (M4).

**Proof.** By induction on $e$, with the value of (M2). The cases below show
the value; the captures follow them.

- **Terminals.** A literal, a character class, `.` and `a #atomic` produce a
  string node, of type `node[string]`.
- **Sequence.** The tuple node holds the values of the elements with a value,
  in order, which have their types by induction; the elements of a group or a
  hidden rule without an action are listed in the tuple type as they are in
  the tuple (T5, M2). An element of type `_|_` never matches (below), so a
  sequence with one never succeeds.
- **Choice.** The value is that of the alternative that matched, of its type
  and so of the join, or `nil` when that alternative has no value, which the
  optional type of such a choice admits (T5).
- **Repetition.** Each iteration has the type of the element, or is the unit
  `()` of type `node[()]` when the element has no value; the list node has the
  list type. A stream leaves out elements, and a shorter list has the same
  list type (M9).
- **Optional.** The value of the operand, or `nil`, of type `*A`.
- **Capture.** The value of the operand, of its type; the capture holds it
  (M4).
- **Recovery.** The value of the expression, of its type, or an error value,
  of type `error`; the join has both (M3, T5). An expression without a value
  has none either way. An expression of type `_|_` never succeeds (below), so
  a recovery of it that succeeds gives an error value, of type `error`, which
  is the join of `_|_` and `error`.
- **Insertion.** The string node of the literal or a `missing` value, both of
  type `node[string] | missing`.
- **Calls.** The value of the rule, of the rule's type by the hypothesis; an
  inline action is a call of its hidden rule (M5).
- **No value in a value position.** An expression without a value in a
  value position, the operand of a capture or the body of a rule, gives the
  unit `()`, a tuple node of no elements, which has type `node[()]`, the type
  of an expression without elements (T5). So `rule e = _` and
  `rule f = -"x"` produce `()`, and a call of either contributes that node as
  an element (M2); the captures `x:-"a"`, `x:^^`, `x:&"a"` and `x:_` read as
  `()` and contribute it as an element as well.
- **Never matching.** An expression of type `_|_` never succeeds: `_|_` fails,
  a sequence fails at such an element, a choice of such alternatives fails at
  each, `a+` and `a #repeat(n, m)` with $n \ge 1$ fail at their first
  iteration, a capture or an `#atomic` matches
  only where its operand does, and a rule whose body has the type `_|_` would
  need a success of that body, which by induction on the order of completion
  has none, a growth of it included, which starts from a seed that fails.

Values within the value of $e$ are values of terminals, of callees and of
recoveries, all well formed.

For the captures, a path of a record of $e$ starts at an element that $e$
contributes: the one element of an expression with a value, or one of the
elements of a sequence, a group or a hidden rule without an action, which
contribute theirs to the tuple of the enclosing sequence (M2, T5).

- **Capture** `x:a`. It contributes one element $w$, the value of $a$ or the
  unit `()`, and records `x` at $w$, always made, of the type of $a$; it holds
  $w$ (M4). The records of $a$ locate its captures from the elements of $a$;
  when $a$ contributes one element that is $w$, so they locate them in $w$,
  and when it contributes several they are the tuple of $w$, so its paths
  start in the value of $w$. Either way (a) and (b) for $a$ give them for
  `x:a`, and a capture of `x` made in $a$ is followed by the one of `x:a`,
  which is the last.
- **Sequence.** Every element matched, so every capture made in an element
  survives unless backtracking inside that element undid it, which the
  induction covers. The records of an element are those of the sequence with
  the index of the first step shifted by the number of elements that the
  elements before it contribute, which is where the sequence puts its
  elements, spliced groups and hidden rules included. A name captured in
  several elements has a record for each; its last surviving capture is the
  last in the last element that makes one, where that element's record
  locates it, so (a) holds, and (b) holds element by element.
- **Choice.** The value is that of the alternative that matched, and the
  captures made are those made in it. An alternative of several elements
  contributes one node, its tuple node, which records and carries the
  captures inside it as a scope does, by (a) and (b) for the alternative's
  sequence read from its own tuple; the choice's records locate them through
  that node, with paths that start at it. A record of the choice joins the records
  of a name in the alternatives: its locations are the union of theirs and
  its type the join of theirs, so a capture that a record of the matched
  alternative locates is located by the choice's record, at a location for
  the shape of the matched alternative's value, and has a type in the join.
  The record is always made only when every alternative that may match
  captures the name and makes it there, that is, has one of its records there
  always made (T6), and
  its type when made, the join, admits `nil` when one of theirs does; so when
  (b) asks for a capture of the choice, (b) of the matched alternative gives
  one that survives. An
  alternative of type `_|_` never matches, and its records are beside and
  never made, which (a) and (b) leave free.
- **Optional, recovery and repetition.** The records of an optional or a
  recovered expression are those of its operand with the same locations,
  none of them always made (T6). When the operand matched, its captures are
  as the induction gives, and an operand of `?` of several elements
  contributes its tuple node, which carries them as an alternative's node
  does; when it did not, or was recovered, they are not made
  or are undone (M3, M4). The capture of a recovery itself, as
  `x:("a" "b") #recover(skip="z")`, is made either way and is a capture of the
  case above. The captures of the element of a repetition belong to its
  iterations, each a scope whose node has them (M4), and the list node
  records none.
- **Lookahead.** A positive lookahead that succeeded matched its body and keeps
  its captures beside the tuple (M4), where its records locate them. They are
  recorded as always made, with the types of the records of the body: a
  capture that the body always makes is made, and one that it may not make
  has an optional type there, which (b) leaves free. A negative lookahead and
  the other expressions without elements allow no captures inside or have
  none.
- **Calls and terminals.** A call contributes the value of the callee, whose
  captures are in the callee's own node; a terminal makes none. A hidden rule
  without an action is spliced as a group is.

For `rule a = &(k:n) [0-9]`, the lookahead case makes `k` beside, always made,
holding the value of `n`, and the node of `a` has the captures that its type
records. ∎

## Lemma 6 (Captures Read by an Action)

When the action or predicate of a scope runs, each capture $y$ of the scope
holds `nil` or a well-formed value of the type of its operand, and holds `nil`
only if its type (T6) is optional; in a predicate, the type is the one that
(T6) gives the capture at the predicate.

**Proof.** Lemma 5 gives the type of each capture that was made and survives.
A capture holds `nil` when it was not made in the match that succeeded (M4). In
a scope that succeeded, a capture outside choices, optional expressions and
recovered expressions is made: every element of
a sequence that succeeded matched, a capture matched where its operand did, a
positive lookahead that succeeded matched its body, and the scope of a
repetition iteration is the iteration. So a capture that is not made is in some
alternative of a choice, in an optional expression or in an expression whose
recovery skipped (M4), and its type is `*T` (T6). A choice every alternative of
which that may match captures $y$, and always makes $y$ when it matches, makes
$y$ whichever alternative matched: the matched alternative is a scope part that
succeeded, so the argument above makes a capture of $y$ in it, which is why
(T6) counts the alternatives that capture a name and not its captures, as in
`(x:"a" / x:"b") "c"`. The condition on each alternative is needed: in
`(x:"a"? "c" / x:"b") "d"` the first alternative captures $x$ without always
making it, so the name is optional, as Lemma 5's choice case gives. A name captured more
than once holds the value of the last of its captures that survives (Lemma 5);
its type is the join of theirs, and `nil` is in it unless one of the captures is
always made, and then only when the type of one of them when made admits it.

A predicate runs inside the match of its scope, when the captures before it
on the path that reached it have been made and those after it have not
(M4). The value of $y$ there is `nil` or the value of the last capture of $y$
that was made and survives, which has the type of its operand by Lemma 5, so
the join of the types of the captures of $y$ admits it. The value is not `nil`
if a capture of $y$ is made on every path to the predicate, since a later
capture of $y$ that is undone leaves $y$ the value of that one (M4): an earlier element of the
sequence matched, every alternative of an earlier choice makes it, a positive
lookahead that matched kept it, and a capture inside an optional expression,
a recovered expression or a failed alternative is undone or not made when
that expression does not match (M4), which is why (T6) does not count those. ∎

The clause of (T6) on recovered expressions is needed: without it,
`(x:"a" "b") #recover(skip="z") => $x.Start` passes the check of field access
on a receiver that may be `nil` (T7) and, on the input `z`, reads `.Start` of
`nil`. So is the clause on predicates: in `(x:"a")? &{$x.Start >= 0} x:"b"`,
the second capture is always made, so an action reads $x as `node[string]`,
while the predicate, on the input `b`, runs before it.

## Lemma 7 (Variables)

In every parse, every variable holds a value of its declared type.

**Proof.** Lemmas 7 and 8 are proved together, by the induction of the
Setting. A parse starts with the initial values, which have the declared
types (T12). A binding binds the value of its expression only if the expression
completes (M8); its static type is assignable to the declared type (T12), and
by Lemma 8 for the expression, which runs in an environment that matches by
induction, the value has that type by Lemma 2. Scopes and backtracking only
restore earlier bindings. ∎

## Lemma 8 (Action Expressions)

Let an Action Expression $x$ of static type $X$ (T7) be evaluated in a
run-time environment that matches its typing environment. Then $x$ either
raises a run-time action error of the kinds listed in
[Run-Time Errors](#run-time-errors) below, or it gives a well-formed value $v$
with $v$ : $X$.

**Proof.** By induction on the evaluation of $x$. Each case assumes that the
operands gave values of their static types, as the induction hypothesis gives
whenever they did not raise an error.

- **Literals and references.** Integer, string and boolean literals and `nil`
  have their types. `$label` has the type of the capture by Lemma 6, a
  variable that of its declaration by Lemma 7, a lambda parameter, `$lhs`,
  `$rhs`, `$op` and `$value` the types of the environment.
- **Operators.** (T7) accepts `||`, `&&` and `!` on `bool`, arithmetic on two
  `int`, `+` on two `string` and ordering on two `int` or two `string`
  operands, and rejects `_` and other operands; it also accepts an operand of
  type `unknown` (T13), which the operator checks when it runs, raising an
  error if the operand is of another kind. So the operands that it computes
  with have those kinds, and the result is the `int`, `string` or `bool` of the
  table, or a value of type `unknown` for `+`. `/` and
  `%` raise an error on a zero divisor. An equality has a `bool` result. (T7)
  accepts it only when each pair of values that the operands may have is
  comparable: two values of one scalar type, or a pair with `nil`. So it
  raises an error only for an operand of type `_` or `unknown`, or of a type
  nested deeper than the checker follows, which it checks when it runs.
- **Operands of type `unknown`.** In each case below, an operand, argument,
  receiver, list or index of type `unknown` is accepted (T13). The operation
  checks it when it runs and raises an error unless it is of a kind that the
  case treats; the case then applies to it, and a result typed `unknown` has
  that type, which every value has.
- **Members of nodes.** `x.Start`, `x.End`, `len(x)` give an `int` and
  `text(x)` a `string`; (T7) accepts them on string, tuple and list nodes,
  named node types and error values, `len` and `text` also on strings and
  `nil`, and `len` on list and tuple values, which are the kinds on which (M7)
  defines them. `x.Value`
  of a node of type `node[T]`, or of `N` over it, is the value of the node, of
  type $T$ by the relation; on an error value it is `nil`, and a join with a
  recovered member gives an optional type, which admits `nil`.
- **Field access.** The receiver's static type admits no `nil` (T7), so the
  receiver is a struct, a node or an error value. For a struct type, every
  member of the receiver's type declares the field, and the receiver is a
  struct of one of those types; a set field holds a value of its declared
  type, and an unset one reads the zero value, of that type by Lemma 3. The
  result has the type of the field in that member, which is in the join. A
  recovered member reads `nil`, which the optional result admits. The fields
  `expected` and `message` are read on a receiver of type `missing`, which is
  a `missing` value by the relation, and both hold strings (M1), of their type
  `string`. A receiver of type `_` is rejected, and one of type `unknown` is
  checked when the access runs, as the case before says.
- **Capture access.** `x.$y` on a node: every node type that $x$ may have
  records the capture $y$, and $x$ has one of them, so by the clause of
  node types in [Typing of Values](#typing-of-values) $y$ holds a value of the
  type when made of one of its records there, or `nil` only when the type of
  $y$ admits it (T6); the result is the join of those types over the members,
  optional when a capture may not be made, which admits both.
- **Indexing.** $x$ is a list, a tuple or a node whose value is one, and the
  index an `int` (T7). The element of a list has the element type; a constant
  index into a tuple selects that element's type, and another index gives the
  type that (T7) gives the elements.
  An index outside the list or tuple raises an error.
- **Cast.** $x$`.(T)` gives $v$ when the check of $T$ succeeds on it, and then
  $v$ : $T$ by Lemma 1, since $v$ is well formed; otherwise it raises an error.
- **Constructors.** `S{F: e, ...}` sets fields whose values have static types
  assignable to the declared field types (T8), so by Lemma 2 each set field
  has its type, and every field without a zero value is set (T4): the struct
  has type `S` and is well formed. `[]T{...}` has elements of static types
  assignable to $T$, with a part `unknown` only where $T$ has `_` (T8), so the
  list has type `[]T`. A tuple literal has the tuple
  of the element types. `N{x}` has type `N` by Lemma 4.
- **List functions.** `list` and `concat` give lists of their arguments or
  their elements, each of a type in the join of (T7); `nil` and an error value
  contribute no element (M7). `map` gives the results of the function, of its
  result type by induction, each call in an environment that binds the
  parameter to an element of the element type. `filter` keeps elements of the
  input and has its element type; a result of the function that is not a
  `bool` raises an error. `foldl` and `foldr`: the accumulator type $A$ of
  (T9) admits the initial value, and the result of the function, called with
  an accumulator of type $A$ and an element, is assignable to $A$ (T3, T13):
  a result with a part of type `unknown` is so only where $A$ has `_` or
  `unknown`, and otherwise $A$ is `unknown`, which every value has. The
  widening also ends when the join of $A$ and the result type $R$ is $A$,
  capture types included (T9); then $R$ is assignable to $A$ as well. Each
  member of $R$ is a member of $A$ or a duplicate of one (T1): a duplicate of
  a member of $A$ that records captures locates the same captures at the same
  places, and the kept member, here the member of $A$, takes the join of the
  capture types and is not always made where the duplicate is not, so each
  capture type of the member of $R$ is assignable to the one of $A$ and is
  always made where that one is, which is the condition of (T3). By
  Lemma 2 and induction over the list, every accumulator has type $A$, and so
  does the result.
- **Lambdas.** A function is not a value and appears only as an argument of
  `foldl`, `foldr`, `map` and `filter` (T7), whose cases above treat it.

The values that the cases build hold only values of their operands, literals,
zero values and conversions, so they are well formed. ∎

## Lemma 9 (Inferred and Declared Types)

For every rule $r$, if the body or the action of $r$ gives a value of the type
that the checker computes for it from the types of the rules that $r$ calls,
then the value of $r$ has the type $T_r$ of $r$.

**Proof.** If $r$ declares $T_r$, the type of its value is assignable to $T_r$
or its value is converted to $T_r$ (T8, T11), and Lemma 2 or Lemma 4 gives
the claim. If $r$ declares none, $T_r$ is the result of inference (T9). An
acyclic rule is inferred after its callees, from their final types, so $T_r$
is the type of its body or action. For a recursive group, the rounds end
(Lemma 11), and only with a round in which no type changes (T9). In that round
each rule of the group gets the join of its type and the type of its body or
action under the final types of the group, and keeps its type, so the type of
the body or action is assignable to $T_r$ (T3), whether $T_r$ was widened to
`unknown`, which every value has, or not. A change in the order of the members of a join is not a change
of meaning (Lemma 2). ∎

## Lemma 10 (Operators Rules)

Every value that an Operators Rule produces has the rule's type, and `$lhs`,
`$rhs` and `$value` hold values of their types.

**Proof.** By induction on the operators that the call applies, in the order
they are applied. With a declared type $T$ and no whole-rule action, the value
of each operand line is assignable to $T$ (T10), so it has type $T$ by
Lemma 5, Lemma 8 and Lemma 2; an operator's `$lhs` and `$rhs` are values of
earlier lines or operators of the call, of type $T$ by induction, so the
environment of its action matches, and its result, or the tuple node of its
operands and operator part, is assignable to $T$, with a part `unknown` only
where $T$ has `_` (T8). If $T$ is exactly `N`, each
operator value is converted to `N`, which Lemma 4 makes of type `N`, and each
operand line is assignable to `N` (M6). Without a declared type, the same
argument holds with the join of the lines, which every line is assignable to;
by Lemma 9 that join, computed with the rule's own type $T_r$ for the calls of
the rule in its lines, has values of type $T_r$, the type of the rule.
With a whole-rule action, let $W$ be the type of `$lhs` and `$rhs` (T10). The
type of every line, computed with `$lhs` and `$rhs` of type $W$, is assignable
to $W$: when $W$ is the folded type, a fixed point of the join of those
types, each is assignable to the join (T3); when $W$ is `node[_]`, the
widening requires it (T10); and when $W$ is `unknown`, every value has it. So, by
induction on the operators that the call applies, `$lhs` and `$rhs` hold
values of type $W$: they are values of earlier operand lines, whose types
do not depend on `$lhs` and `$rhs`, or of earlier operators, whose
environments matched by induction, so each such value has the type of its
line by Lemma 5 and Lemma 8, and so type $W$ by Lemma 2. An error value is a
node but not a value of `node[_]` (T2), so a widening to `node[_]` under the
weaker condition that every line produces a node would not keep this: a
line that recovers has a type with `error`, which is not assignable to
`node[_]`, and widens $W$ to `unknown`. `$value` is the folded value, the value of
a line, of the type of that line and so of the join of the lines (Lemma 2).
The result of the action is assignable to the declared type, or is the
rule's type when there is none. ∎

## Lemma 11 (Termination of Inference)

The inference of the types of the rules without a declared type ends.

**Proof.** A grammar has finitely many rules, and its recursive groups, ordered
by the calls between them, form a finite acyclic order, which T9 follows. An
acyclic rule is typed once. A recursive group of $n$ rules is typed in rounds;
each round types each body and action of the group once, from the types of
the previous round and the final types of the rules called outside the group.
The typing of an Operators Rule with a whole-rule action ends: its folded type
takes at most nine rounds, after which it is widened (T10). The accumulator
of `foldl` and `foldr` is widened at most three times
([Type Inference](../language/type-checking.md#type-inference)).

It remains to bound the rounds of a group. A rule of type `unknown` does not
change in a later round, since its new type is the join of `unknown` and
another type, which is `unknown` (T1). From the ninth round on, every rule
whose type changes in a round becomes `unknown` (T9), and it was not `unknown`
before, since then it would not have changed. So each round from the ninth on
either changes no type, and is the last round, or makes at least one more rule
of the group `unknown`. As the group has $n$ rules, there are at most $n$ such
rounds, and the rounds end by the round $n + 9$. The argument uses no bound on
the size of the types, so it holds also for a group whose types would grow
without bound. ∎

## Theorem (Type Soundness)

Let a grammar compile, which includes that the checker accepts it (T8). In
every parse of it, on every backend that evaluates as the language chapters
define:

1. every successful evaluation of a rule $r$ produces a well-formed value of
   its type $T_r$;
2. every capture, variable and struct field holds a value of its type, and
   every action and predicate runs in an environment that matches its typing
   environment;
3. every Action Expression that completes gives a well-formed value of its
   static type, and every run-time action error is one of those of
   [Run-Time Errors](#run-time-errors).

**Proof.** By induction on the order in which evaluations complete (Setting).
Take an evaluation of a call of $r$ that succeeds. If it reuses a result, the
result is the outcome of an earlier evaluation (M9), which satisfies the
theorem by the hypothesis. Otherwise its callees completed before it and
satisfy the theorem. For an ordinary rule, Lemma 5 gives the value of the body
and the captures; when the body succeeds, the action of $r$ runs with captures
of their types by Lemma 6, variables by Lemma 7 and the values of the rule's
scope, so its environment matches and Lemma 8 gives its result. Lemma 9 gives
$T_r$ for the value of $r$. For an Operators Rule, Lemma 10 gives it. The
predicates of the evaluation run in matching environments by the same lemmas,
and a predicate that raises an error fails (M7). Part 3 is Lemma 8. ∎

**Corollary (typed results).** The value that a parse returns for its start
rule $s$ has type $T_s$, and a typed parse that builds the typed form of that
value meets only values of the types that $T_s$ describes. A cast
`x.(T)` and an operation on a value of type `unknown` are the only places
where a value meets a type that the checker has not proved it has, and both
are checked where the value is used: the cast by Lemma 1, the operation by
(T13). A value of type `unknown` reaches no declared type, no accumulator of
`foldl` or `foldr` of a more specific type and no typed list without such a
check (T8, T9, T13).

## Run-Time Errors

A Value Action or a Predicate Action of a grammar that compiles raises a
run-time error only in these cases. Each is a place where the specification
leaves a check to run time, and Lemma 8 shows that no other case can arise.

| Place | Error | Static condition |
|:--|:--|:--|
| A cast `x.(T)` | The value is not a `T` | Any cast that the checker accepts, which is when some value can have both types |
| `/` and `%` | Division by zero | Any divisor |
| `xs[i]` | The index is outside the list or tuple, or a dynamically typed index is not an `int` | Any index |
| `==` and `!=` | Two values that cannot be compared, such as two nodes or a node and a string | An operand of type `_` or `unknown`, or of a type nested deeper than the checker follows (T7, T13) |
| `filter(xs, f)` | The function's result is not a `bool` | A result of type `unknown` |
| `x.Name`, `x.$y` | A struct that lacks the field, a struct read for a capture, or `nil` | A receiver of type `unknown` |
| An operator, `len`, `text`, a list function, `x.Value`, `x.Start`, `x.End` and `x[i]` | An operand, argument, receiver or list of a kind that the operation does not take, as `invalid operand int for &&` | An operand of type `unknown` (T13) |

The value of a rule of type `unknown` is itself not an error: it is a value
of every type, and a cast is required where it is used with a declared type
other than `_` (T8).

## Correspondence

| Claim | Proved by |
|:--|:--|
| Assignability, joins and meets keep the values of their types | Lemma 2 |
| A cast checks exactly the meaning of its type | Lemma 1 |
| A struct field always reads as a value of its declared type | Lemma 3, Lemma 8 |
| A named node type holds only nodes whose value has its underlying type | Lemma 4 |
| Each Rule Expression produces a value of its type | Lemma 5 |
| A capture that may not be made has an optional type | Lemma 6 |
| A variable always holds a value of its declared type | Lemma 7 |
| An Action Expression gives a value of its type or one of the listed run-time errors | Lemma 8 |
| Inferred types, including the widenings, are sound | Lemma 9 |
| The inference of types ends | Lemma 11 |
| Operators Rules produce values of their types | Lemma 10 |

## What the Proof Does Not Show

- **The checker as implemented.** The proof shows that the rules of the
  specification are sound, and that the inference they define ends. The rules
  (T1) to (T13) are stated as the checker applies them, including the capture
  types of inferred node types, the duplicates of joins, the types of captures
  in predicates and the parts `unknown` inside nodes. That the checker computes
  exactly the types those rules give is not proved; the conformance tests below
  and the tests of the checker on the grammars at the edges of these rules
  check it.
- **The backends as implemented.** The proof is about the evaluation that the
  language chapters define. That the engine and the generated parsers evaluate
  so is not proved; the conformance tests check the theorem's first part on
  the values that they return, with the relation of
  [Typing of Values](#typing-of-values) written from its clauses and sharing
  no code with the casts and checks of the backends. On the engine, the tests
  check the value of every successful evaluation of a rule that a traced parse
  reports on each backend, including the evaluations that the parse discards
  later and those that it answers from a memo, and the values of parses of
  each rule on the parts of the inputs that it matched. On the generated Go
  and TypeScript parsers, whose traces do not report values, they check the
  values of the parses from the start rule, and of the parses of each rule on
  the parts of the inputs that it matched in the engine.
  There the values are read from their JSON form, which writes a tuple and a
  list alike and every number alike: an array is checked as the tuple or the
  list that its type says, and a number has type `int` when it is an integer,
  whether the TypeScript runtime holds it as a number or a `bigint`. The JSON
  form holds the captures of nodes only when the parser records
  [source information](../runtime/nodes.md#source-information), as the
  element of the node's value that a capture holds or as its value, so the
  tests run the generated parsers both without and with it and check the
  captures in the second run: for each name that a node type records, a
  capture that the JSON writes is at a location of one of its records and of
  that record's type, and a capture that it leaves out, which is `nil`, has a
  type that admits `nil`. A capture beside the value whose value is also an
  element of it is written as that element, so a record beside admits it at
  a path. Values that an evaluation inside a generated
  parser produces and that no result holds are not observed.
- **Typed APIs.** The corollary shows that the values of a parse have the
  types of their rules. That the types of the generated Go and TypeScript
  typed APIs represent those types, so that building the typed form never
  fails, is a property of the [generated parsers](../runtime/generated-parsers.md)
  that the [Typed APIs](typed-apis.md) proof shows from this corollary.
- **Grammars that are not checked.** [Default values](../language/actions.md#default-values)
  drop the actions and the declared types, and a compiled grammar that is
  loaded is not checked again; the proof covers a compiled grammar as the
  checker accepted it when it was compiled.
