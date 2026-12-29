# Typed Direct Route

Arata Furukawa · Last revised 2026-12-18

A generated Go parser may build its typed values while it parses, without the
tree that `Parse` returns
([Typed Values](../runtime/generated-parsers.md#typed-values)). This proof
shows that the values it returns that way are the values that the
specification defines: the value of the rule converted by the rule's type, the
conversion that [Typed APIs](typed-apis.md) proves total and faithful. It
holds with and without positions in the values, for a parser with and without
the entry points of trees, for `ParseValue`, `ParseRuleValue` and the
`ParseValue` of a [Document](../runtime/documents.md), with recovered errors
and with inserted tokens.

The proof has two parts. [The Direct Route](#the-direct-route) states what the
route does, as nine properties (D1) to (D9) of the generated parser and its
library. The lemmas then show, from the rules of the specification alone, that
a parser with these properties returns the conversion. That a generated parser
has the properties is its conformance, which the tests of
[Conformance](../runtime/generated-parsers.md#conformance) check.

## Definitions From the Specification

The proof cites the definitions of [Type Soundness](type-soundness.md): the
values (M1), the values of Rule Expressions (M2), recovery and insertion (M3),
captures (M4), rule values (M5), Operators Rules (M6), actions (M7), variables
(M8) and reuse (M9), the types (T1), the check of a cast (T2), the conversion
to a named node type (T11), the relation $v : T$, well-formed values, and its
theorem. It cites the rows and rules (R1) to (R7) of [Typed APIs](typed-apis.md)
and its Lemmas 2 to 4, and writes $\mathrm{conv}_T(v)$ for the conversion of a
value $v$ by a type $T$ that they define. It cites these rules besides.

- **(S1) The permission.** A generator MAY build typed values directly instead
  of converting the tree that `Parse` returns, for a start rule where it can
  give every read of a struct field in an action or a predicate the value that
  the field holds, and the result is the same either way. Which parts of a
  result share storage is not specified, and typed values are compared part by
  part ([Typed Values](../runtime/generated-parsers.md#typed-values)).
  `ParseValue` returns the errors of `Parse`; a parse failure returns the zero
  value of the type, and an interrupted entry point its zero result
  ([Generated Go API](../runtime/generated-parsers.md#generated-go-api)).
- **(S2) Ranges of built values.** A node that a capture or a rule call
  returns keeps its range. A struct that an action makes has the smallest
  range that covers its node fields, or the build range when it has none, and
  a struct that a whole-rule Value Action makes and returns directly has the
  range that the rule body matched. A list or tuple that an action makes has
  the range that covers the ranges its elements add: a node, list, tuple or
  struct element adds its own range, a scalar element the build range where
  the list or tuple is made, `nil` none; with no range added it has the empty
  range at the start of the build range. A list or tuple that an action reads
  from a field of a struct has the range it had where it was made. The zero
  value that a read of a field that was not set gives is made where it is
  read: a struct has the build range there, and a list or a tuple the range of
  one made there with no element. The build
  range is the range of the rule body, and in the body of a `map` or `filter`
  function the range of the element when the element has one
  ([Value and Range Details](../language/actions.md#value-and-range-details)).
- **(S3) Readers of ranges.** `.Start`, `.End` and `text` apply to a string,
  tuple or list node, of a named node type or not, and to an error value. A
  struct, a list value and a tuple value have no range members and are
  rejected by `text`. The position of a run-time error of an action is the
  start of the range of the rule body, whatever the build range
  ([Field Access](../language/actions.md#field-access),
  [Value and Range Details](../language/actions.md#value-and-range-details)).
- **(S4) Fields.** `x.F` reads the field `F` of a struct, and `nil` on an
  error value. A field that the constructor did not set reads as the zero
  value of its declared type: `0`, `""` or `false`; the empty list; `nil` for
  `*T` and `_`; for a tuple type the tuple of the zero values of its elements;
  for a struct type the struct with no field set. A constructor must set every
  field whose type has no zero value. No operation other than `x.F` reads a
  field of a struct: `==` and `!=` compare scalars and compare a value with
  `nil`, a struct has no captures, and the check of a cast to a struct type
  reads only the struct type (T2)
  ([Field Access](../language/actions.md#field-access),
  [Zero Values](../language/types.md#zero-values),
  [Operators and Functions](../language/actions.md#operators-and-functions)).
- **(S5) Values without spans.** In a parser generated with `spanless-values`,
  actions read ranges as they do with positions. A parser whose actions may
  read the range of a node keeps it while the parse runs and leaves it out of
  the values it returns; one whose actions never do builds string nodes without
  a range. The value is the same either way
  ([Values Without Spans](../runtime/generated-parsers.md#values-without-spans)).
- **(S6) Typed Documents.** `Document.ParseValue` returns what `ParseValue`
  returns for the whole current text. It keeps a typed memo and repetition
  records of its own, which it reuses and resumes by the rules of the
  [Reuse Model](../runtime/documents.md#reuse-model): after an edit, an entry
  or a recorded iteration is kept unchanged, shifted by the change δ of the
  length together with its position and its range, or dropped. Its values are
  read-only and share storage with the Document and with earlier results
  ([Incremental Documents](../runtime/generated-parsers.md#incremental-documents)).

## The Direct Route

A **direct parser** is a generated Go parser whose typed entry point for a
start rule $s$ builds the values directly. It has the following properties.
The first is the conformance of every backend; the others say how the route
holds values.

- **(D1) One evaluation.** The parser evaluates $s$ on the input as the
  language chapters and [Parsing](../runtime/parsing.md) define: the same
  matches in the same order, the same backtracking, memo entries, growth of
  left-recursive rules, levels of Operators Rules, recoveries, insertions,
  variables, limits and errors as the parser that returns trees. Only the form
  of the values differs.
- **(D2) Working values.** While it parses, the route holds each value (M1) as
  a **working value**:
  - a scalar or `nil`, as itself;
  - a **cell** for a string node: its text, its range and the name of its
    named node type, if it has one;
  - a **sequence** for a tuple node, a list node, a tuple value or a list
    value: which of the four it is, its range, its name, its elements as
    working values, and the captures that the node records;
  - an **error cell** for an error value: its range and message, and for a
    `missing` value its `expected` text too;
  - a **typed struct** for a struct of type `S`: the Go value `*S` that the
    result will hold. A field that the constructor set holds the publication
    (D3) of its working value by the declared type of the field, and a field
    that it did not set holds the zero value of its Go type. With positions the
    typed struct holds its range. It also records, for each field that some
    action or predicate reads, the ranges of the lists and tuples within the
    field's value, which the Go types of lists and tuples do not hold.

  A working value that is a typed struct may be held by its **static type**
  instead of as a value of any kind: in a register of the Go type `*S`, or of
  the interface of a join J whose members are struct types and named string
  node types and include `S`. The register holds the same pointer. Only a
  place whose every value is a struct of `S`, or of a member of J, has such a
  register, and it is read only after a value was assigned to it. A memo
  entry, a record and an element of a sequence hold the pointer as a value of
  any kind. A cell of a named string node type held so is published (D3) where
  the register takes it, and the register holds the published node.

  A cell of a named string node type `N` may be held as **offsets** instead:
  the two positions between which the text of the cell was matched, and the
  match cell of a memo entry when such an entry handed them out. Publication
  (D3) gives the published node of that match cell when there is one, and
  otherwise a new cell of the text between the two positions, with the name of
  `N` and the range of the two positions. Only a place whose every value is a
  string node of `N` has a register of offsets, or a **held** join: a join of
  the previous paragraph whose register holds either the pointer of a member
  or the offsets of a string node of a member. Offsets are published only where
  a constructor, an element of a sequence, a memo entry or the entry point
  takes the value, or an action reads it.

  A sequence for a list value or an unnamed list node may be held as a
  **range**: two heights of the **scratch stack** of a list type `[]T`, between
  which the stack holds $\mathrm{pub}_T$ of the elements in order, with the
  units of making the list counted where the sequence would count them. For an
  element of a string node type it holds the offsets or the cell instead, and
  making the list publishes them in order. Only a
  sequence that is read for its elements alone, once, for a field of the type
  `[]T` of a constructor, is held so: no operation reads its range, its name,
  its captures or its kind. A place that may hold `nil` holds the empty range
  for it.
- **(D3) Publication.** The publication $\mathrm{pub}_T(w)$ of a working value
  $w$ by a type $T$ gives the Go value of the row of $T$ (R1): a scalar as
  itself; a cell as a `*TNode[string]`, or as the `*N` of its name; a sequence
  as the slice or `TupleN` of the publications of its elements by their types,
  inside a `*TNode` or a `*N` when it is a node; an error cell as `*Error` or
  `*Missing`; a typed struct as itself; `nil` as `nil`; by `*T` as (R1) says;
  by a join, by `any`, by an alias and by a rule whose type is not declared as
  (R3) says. A node carries its range when the parser has positions.
- **(D4) Constructors.** A constructor `S{...}` allocates a typed struct, sets
  each field it names to the publication of the argument by the field's
  declared type, and gives the struct the range of (S2). For a struct that a
  whole-rule action makes and returns directly, the constructor may set that
  range, the range that the rule body matched, when it makes the struct,
  instead of the rule after the action.
- **(D5) Reads of fields.** A generator builds directly only when every read
  `x.F` of a struct field in an action or a predicate is of one of two kinds.
  - A **plain read**: every struct type with a field `F` declares it with one
    type, and that type is plain. The plain types are `int`, `string`, `bool`,
    `*int`, `*string`, `*bool`, the struct types, and the tuples and lists of
    plain types. The read gives the working value $\mathrm{back}_T(g)$ of the
    Go value $g$ of the field, by its type $T$: a scalar as itself; a pointer
    to a scalar as `nil` or the scalar; a typed struct as itself, and a `nil`
    pointer as the typed struct of the zero value of the struct type, made
    where it is read; a slice as the list value of $\mathrm{back}$ of its
    elements, a `nil` slice as the empty list; a `TupleN` as the tuple value of
    $\mathrm{back}$ of its elements; a list and a tuple with the range that the
    struct recorded (D2), or, for those of a field that was not set, the range
    that (S2) gives a list or tuple made where it is read.
  - A **transfer**: every value of `x` is a struct of one type `S`, and the
    read is written where a value of the declared type $T$ of `F` in `S` is
    made into a field: as the value of a field of type $T$ in a constructor;
    or, in such a place of a list type, as an argument of `concat`, as an
    argument of `list` for an element, or as the body of the function of `map`
    for an element. For a field that was set, the read gives a working value $b$ with
    $\mathrm{pub}_T(b)$ equal to the Go value of the field, with the range of
    the value where (S2) gives the value one, and, for a list type, with as
    many elements as the slice, each such a working value for the element
    type; for a field that was not set, $b$ is the working value of the zero
    value of $T$.
- **(D6) The entry point.** The entry point evaluates $s$ on the whole input.
  When the parse has a value $w$, it returns $\mathrm{pub}_{T_s}(w)$ with the
  errors of the parse; otherwise the zero value of the Go type of $T_s$ with
  the error.
- **(D7) Writes.** A working value changes only while the evaluation that made
  it runs and nothing else holds it: a rule gives a name to the node that its
  own body made, attaches captures to it, or sets the range of the struct that
  its action returns directly. Every other change makes a copy. A cell
  publishes one node per type, which the result holds wherever the cell is
  published by that type. Offsets without a match cell make a new cell each
  time they are published; which parts of a result are one node is not
  specified (S1).
- **(D8) Scratch.** The elements of a sequence under construction, the
  captures of a rule, the variables, the recovered errors and the inserted
  tokens are kept in stacks and slots that a mark restores: a failure restores
  the mark of the alternative, iteration, optional, lookahead or rule that
  fails. Typed structs, cells and slices are taken from chunks of storage of
  the parse; a chunk only stores the values, and a slice of the result has the
  elements of its list and no others. A scratch stack (D2) is one of these
  stacks: an element is pushed where it is matched, and every way that drops
  it, and every end of a rule, cuts the stack to a height taken before it,
  except that a rule whose value is a range leaves the elements of that range
  and no others above the height at its entry.
- **(D9) Documents and positions.** A typed Document keeps working values in
  its typed memo and repetition records, and never writes to a value that a
  result holds: a reused value whose positions an edit moved is a copy with
  every range moved by the shift, and a value that values moved by one shift
  share is copied once; a value that two shifts reach has a copy for each, as a
  parse from scratch makes two values. Without positions (R7), a typed struct holds no range and
  publication gives nodes none; cells hold no range when no action or
  predicate can read the range of a node (S5), and hold it during the parse
  otherwise.

## Representation

A working value $w$ **represents** a value $v$, written $w \approx v$, by
induction on $v$:

- a scalar or `nil` represents itself;
- a cell represents a string node of the same text, name and range;
- offsets of a named string node type `N` represent the string node of the
  text of the input between them, with the name of `N` and the range of the
  two positions, and offsets with a match cell represent what the cell
  represents, which is the same node;
- a sequence represents a tuple node, a list node, a tuple value or a list
  value of the same kind, name and range, whose elements it represents element
  by element, and whose recorded captures it represents capture by capture;
- an error cell represents an error value of the same range and message, and
  of the same `expected` text for a `missing` value;
- a typed struct $g$ of Go type `*S` represents a struct $v$ of type `S` when
  they have the same range; each field `F` that the constructor of $v$ set has
  $g.F = \mathrm{conv}_{T_F}(v.F)$, for the declared type $T_F$; each field
  that it did not set holds the zero value of its Go type; and, for each field
  that is read, the recorded ranges are those of the lists and tuples within
  $v.F$.

**Without positions**, the relation leaves out the ranges of structs, of list
values and of tuple values, and, when no action or predicate can read the
range of a node, those of string nodes.

Two Go values are **the same typed value** when they have one Go type and are
equal part by part: the same scalars, texts and ranges, `nil` in the same
places, and slices of the same lengths with the same elements. Which parts of
a result are one pointer is not specified (S1), and the proof does not compare
it.

## Lemma 1 (Publication Is Conversion)

Let $v$ be a well-formed value with $v : T$, for a type $T$ of a typed parse,
and $w \approx v$. Then $\mathrm{pub}_T(w)$ is the same typed value as
$\mathrm{conv}_T(v)$.

**Proof.** By induction on $v$, and for a given $v$ on the rank of $T$
(Lemma 2 of Typed APIs), by the cases of Lemma 4 of Typed APIs.

- A scalar is itself on both sides, and `nil` is `nil` where $T$ is `*U`, `_`
  or a join that admits it.
- A struct type `S`: $w$ is a typed struct that publishes as itself (D3). Its
  set fields hold $\mathrm{conv}_{T_F}(v.F)$ and its other fields the zero
  value of their Go types, which is what the struct row and (R4) give
  $\mathrm{conv}_S(v)$, and with positions it has the range of $v$. Held by a
  static type (D2), it is the same pointer, and so publishes as the same
  value.
- `node[U]` and a named node type: $w$ is a cell or a sequence of the kind,
  name and range of $v$, or offsets. A cell publishes its text, which is the
  value of a string node (R1). Offsets publish the cell that they represent
  (D2), and so publish as that cell does. A sequence publishes its elements by the element types of
  $U$, and the hypothesis applies to each element, which is smaller. The
  typed node has the range of $v$ where typed values carry ranges (R7).
- A tuple and a list: element by element, by the hypothesis; the empty list
  publishes as the empty slice and a missing element of a tuple as `nil` (R4).
- `error` and `missing`: the error cell publishes its range, message and
  `expected` text, which the rows keep in every case (R7).
- `*U`: `nil` publishes as `nil`, and another value by $U$, of lower rank,
  through a pointer where the row has one.
- A join with an interface: (D3) chooses the member by the rule of (R3), which
  reads the kind and the name of the value. Both are the same for $w$ and $v$,
  so both sides convert by one member, of lower rank.
- A join without an interface, `_`, `unknown`, an alias and a rule whose type
  is not declared: (D3) follows (R3) and the row, by a type of lower rank or by
  the value's own kind, which $w$ and $v$ share. ∎

## Lemma 2 (Reads of Fields)

Let $g \approx v$ for a struct $v$ : `S` within a well-formed value, and `F` a
field of `S` of declared type $T$. Let $r$ be the value that `x.F` reads from
$v$ (S4): the value of the field, or the zero value of $T$.

1. A plain read gives a working value that represents $r$.
2. A transfer gives a working value $b$ such that $\mathrm{pub}_T(b)$ is the
   same typed value as $\mathrm{conv}_T(r)$, that has the range of $r$ where
   (S2) gives $r$ one, and, for a list type $T$ = `[]E`, that has the elements
   of $r$ in number, each with these two properties for $E$.

**Proof.** 1. By induction on the plain type $T$. If the field is set,
$g.F = \mathrm{conv}_T(v.F)$ and $v.F : T$, since $v$ is well formed.

- A scalar converts to itself, and $\mathrm{back}$ returns it. If the field is
  not set, $g.F$ is `0`, `""` or `false`, the zero value of $T$ (S4).
- `*int`, `*string`, `*bool`: the conversion is `nil` for `nil` and a pointer
  to the scalar otherwise (R1), and $\mathrm{back}$ gives `nil` or the scalar.
  A field that is not set is `nil`, the zero value of `*T`.
- A struct type: a set field holds the typed struct of $v.F$, which is not
  `nil`, since $v.F$ is a struct and (R4) gives `nil` only for a field that is
  not set. By the relation the field's typed struct represents $v.F$. A field
  that is not set is `nil`, and $\mathrm{back}$ gives the typed struct of the
  struct with no field set, which is the zero value; it is made where it is
  read, so it has the build range there, as (S2) gives the zero value.
- A list: a set field holds the slice of the conversions of the elements,
  empty and not `nil` for the empty list (R1), and $\mathrm{back}$ gives the
  list value of $\mathrm{back}$ of the elements, which represent the elements
  of $v.F$ by the hypothesis, with the range that the struct recorded, the
  range of $v.F$. A `nil` slice is a field that is not set, and reads as the
  empty list, the zero value.
- A tuple: element by element, as for a list. The `TupleN` of a field that is
  not set holds the zero values of its Go element types, and $\mathrm{back}$
  of each gives the zero value of the element type by the cases above, so the
  tuple is the tuple of the zero values of its elements (S4).

2\. By (D5), $\mathrm{pub}_T(b)$ is the Go value of the field. If the field is
set, that is $\mathrm{conv}_T(v.F)$ and $r = v.F$; the range and the elements
of $b$ are those that (D5) states. If it is not set, $b$ is the working value
of the zero value of $T$, which represents $r$, and Lemma 1 applies. ∎

## Lemma 3 (Ranges That No Operation Reads)

In a parser without positions, no outcome of an evaluation, no value other
than the range of a struct, of a list value or of a tuple value, and no part of
the typed value that the parser returns depends on the range of a struct, of a
list value or of a tuple value. When no action or predicate can read the range
of a node, none depends on the range of a string node either.

**Proof.** By (S3), `.Start`, `.End` and `text` do not apply to a struct, a
list value or a tuple value, and the position of a run-time error does not
depend on a build range. By (S2), these ranges are read only to give a range
to another struct, list value or tuple value, or as the build range in a
function of `map` or `filter`, which again gives ranges only to the values
made there. The range of a node comes from the input it matched (M2, M6), or
is kept by the rule call, the capture or the conversion that returns the node
(S2, T11); the range of an error value is the input that the recovery skipped
or the place of the insertion (M3). So no range of a node or an error value
derives from one of a struct or of a list or tuple value. The typed value
without positions holds no range of a struct or a node (R7), and the Go types
of lists and tuples hold none in any parser (R1).

A string node's range is read by `.Start` and `.End` of it and by the range of
(S2) of what is made of it. When no action or predicate can read the range of a
node, the first does not occur; the second gives ranges to structs and to list
and tuple values only, which nothing reads as shown; and `text` and `len` of a
string node read its text (M1). The typed value holds no range of a node. ∎

## Lemma 4 (Evaluation Preserves the Representation)

Let a direct parser evaluate a parse, and compare it with the evaluation of
the same parse that the specification defines over the values of (M1). Every
evaluation of a Rule Expression, a rule, an Operators Rule, a predicate and an
action has the same outcome in both: it fails in both, stops with the same
run-time error or interruption in both, or succeeds in both at the same
position, with the same variables, recovered errors and insertions, and with a
working value that represents its value. Every capture and every memo entry
and record of the direct parser represents the one of the evaluation.

**Proof.** By induction on the evaluation, as in the Type Soundness theorem.
By (D1) the two evaluations make the same steps as long as the values they
read agree, so it suffices that each step that makes or reads a value keeps
the relation. By the Type Soundness theorem every value of the evaluation is
well formed and has its static type, which the cases use. Without positions,
Lemma 3 removes from every case the ranges that the relation leaves out: no
step reads them.

- **Text.** A literal, a character class, `.` and `#atomic` produce a string
  node of the text and range matched (M2); the route makes a cell of the same
  text and range, or holds the offsets of the match, which represent the same
  node. A memo entry of a rule of a string node type holds the match cell of
  the offsets, which represents the node of the match, and a hit gives offsets
  with that cell. A held join takes the offsets of a member or the pointer of
  a struct, each representing the value by the hypothesis.
- **Sequences and groups.** A sequence produces a tuple node of the values of
  its elements that have one (M2). The route pushes the working value of each
  such element on the element stack and makes a sequence of them with the
  range matched (D8). By the hypothesis each pushed value represents the
  element, and a failed element restored the stack to the mark (Lemma 5), so
  the sequence holds exactly the elements of the tuple node.
- **Choices and optionals.** The value is that of the alternative or operand
  that matched, or `nil` (M2), in both.
- **Lists.** A repetition produces a list node of the values of its
  iterations, and the unit `()` for an iteration without a value (M2). The
  route pushes one working value per iteration that succeeds and restores the
  mark of an iteration that fails, so the sequence it makes has the iterations
  of the list node in order. A record of a [run site](../runtime/parsing.md#run-sites)
  that answers iterations holds the working values of iterations that
  completed, which represent theirs by the hypothesis (M9). The chunks that
  hold the slices of the result are storage: a published slice has one element
  per element of its list (D8).
- **Captures.** A capture records the value of its operand, or the unit with
  the range matched (M4); the route stores the working value in the slot of
  the capture. A capture that did not match reads `nil` in both. A capture
  made in a match that backtracking undid is restored with the mark (Lemma 5).
  The captures that a node records are attached to the sequence or cell of the
  rule's value (D7), which then represents the node with its captures.
- **Static types.** A register of a static type (D2) receives the value of a
  rule call or of an action whose static type is the struct type or the join
  of the register, or one that the join includes. By the Type Soundness
  theorem that value is a struct of `S` or of a member, so its working value is
  a typed struct and not `nil` or an error cell, and the register holds it
  without a change. Taking it as a value of any kind gives the same pointer.
  So a step that reads it reads the working value that the hypothesis gives,
  whichever way it is held.
- **Ranges.** A range (D2) that a rule or a repetition leaves holds the
  published elements of the sequence that it stands for, or the offsets and
  cells of string nodes, which represent theirs, and it holds them
  until it is read. Between the two, the stack changes only above the range, by
  pushes and by cuts to its end or above, or by a cut below its end. Such a cut
  is made where the part that made the range fails, and then nothing
  reads the range (Lemma 5), or at the end of a rule, after the last read of
  the ranges that the rule holds. A called rule cuts to no height below that at
  its entry and leaves its own range and nothing else (D8). So a range made
  before a call is unchanged after it.

  Let a constructor take ranges $r_1, \dots, r_n$ for a field of the type
  `[]T`, each starting where the one before it ends. By the hypothesis their
  elements are $\mathrm{pub}_T$ of working values that represent the elements
  of the operands $v_1, \dots, v_n$ of the `concat`, or of the one list, that
  the evaluation makes; an operand that is `nil` has no elements in both. The
  slice made of them is the sequence of these publications in order. By Lemma 1
  it is $\mathrm{conv}_{[]T}$ of the list that the evaluation stores in the
  field. The struct records no range for the list, since the field is none that
  an action or predicate reads. For an element that `map` projects, the pushed
  value is the publication of the part read, which represents the result of the
  function. The sized events of the list are counted with the same sizes in the
  same order, so a limit stops both at the same event.
- **Back into a static register.** A register of a static type also receives
  values that were held as values of any kind, in three places.
  - The answer of a memo entry. An entry is found by the rule of the call, so
    its value is one that an evaluation of that rule gave (M9). Only an
    outcome that matched has a value, and the route takes the value of such an
    outcome alone. By the hypothesis and the Type Soundness theorem it is a
    typed struct of the rule's type `S`, or of a member of its type J.
  - A capture that an action reads into a register. The read is written where
    a value of the type `S` or J is made into a field, or is the value of the
    action of a rule of that type, so the checker proved the static type of the
    capture assignable to `S` or J. That type admits neither `nil`, which a
    capture that may not have matched has and which needs `*S`, nor an error
    value, which a recovered operand adds to the type. By the Type Soundness
    theorem the value is a typed struct of `S` or of a member of J. A table
    that can insert tokens, whose captures may hold a `missing` value in place
    of another, has no static registers.
  - The value of a rule without an action of its own, which passes on the
    value of its body, where the register of that value has no static type or
    one that the type of the rule does not include. The value passed on is the
    value of the rule, so by the Type Soundness theorem it is a typed struct
    of the rule's type `S`, or of a member of its type J. A move between two
    other registers is never such a step: a register has a static type only
    where that type includes the type of every value assigned to it.

  In each the value holds a pointer of the Go type of the register, or one
  that implements its interface, so the conversion succeeds and gives the same
  pointer. The generator does not rely on this step silently: the conversion
  is an assertion that stops the program on any other value, `nil` included.
- **Rule calls and names.** A rule without an action produces the value of its
  body, and a rule declared exactly `N` converts its value to `N` (M5), which
  keeps the value and the range of the node and gives it the name (T11). The
  route writes the name to the node when the rule's own body made it and
  nothing else holds it, and otherwise to a copy (D7); in both cases the
  result represents the converted node, and every other holder still holds a
  working value that represents the node without the name.
- **Operators Rules.** The value is that of an operand line, the result of an
  operator's action, or a tuple node `(lhs, op, rhs)`, `(lhs, op)` or
  `(op, rhs)` with the range matched, converted to `N` where the rule is
  declared `N`, and a whole-rule action runs on the folded value (M6). By (D1)
  the route parses the same operands and operators at the same levels, where
  an outcome that several levels share is one outcome
  ([Operator Carries](operator-carries.md)); by the hypothesis the working
  values of the operands represent theirs, and the route makes the tuple
  node's sequence, or runs the action, on them.

  A parser that holds the operands in registers of their static type carries a
  position beside the left operand and gives an application the range that
  starts there. The carried position is the start of the range of the value
  that the operand represents, at every step of the loop. An operand line or
  an operator whose action makes its struct gives the struct the range that it
  carries: that of the line, or that of the application, from the carried
  position or from the operator of a prefix application. Any other line or
  operator passes on a value made elsewhere, and the position is read from the
  form that holds the value: a struct from its own range; a string node held
  as a match cell, which a memo entry handed out, from the range of the cell;
  and a string node held as offsets without a cell from the first offset. A
  memo entry gives the cell and no offsets, so the offsets are read only where
  there is no cell. In each form the range is that of the value that the form
  represents. The range of an application is thus that of the evaluation, which
  starts at the left operand's range or at the prefix operator.
- **Left recursion.** A growth evaluates the body of the leader again with the
  result so far as the value of the left call, and keeps the longest result
  ([Left-Recursion Growth](left-recursion.md)). Each step is an evaluation of
  the body, to which the hypothesis applies, with a seed that represents the
  seed of the evaluation; the result kept is that of the same step in both.
- **Recovered errors.** A `#recover` whose expression fails and whose skip
  consumes input produces an error value of the range skipped, in place of the
  value of the expression (M3). The route restores the mark of the expression
  (Lemma 5), evaluates the skip, records the same error (D1), and makes an
  error cell of the range skipped and the message of that error. A capture
  inside the expression is not made, in both (M4).
- **Missing tokens.** A `#missing` literal that inserts produces a `missing`
  value of the empty range at the insertion, with the text it inserts and the
  message of the error it records (M3). By (D1) the route inserts at the same
  literals, positions and activations, and makes an error cell with the same
  three parts.
- **Actions.** An Action Expression is evaluated operation by operation (M7),
  and each operation keeps the relation:
  - a capture, a variable, a literal and an operation on scalars read and give
    equal scalars or represented values; `== nil` and `!= nil` agree, since
    only `nil` represents `nil`;
  - `.Start` and `.End` read the range, and `text` the text of a cell or the
    input of the range, of a node or an error value, which are the same (with
    Lemma 3 and (S5) where the parser has no positions); `.Value` gives the
    text, the tuple or list value of the elements, or `nil` for an error
    value; `len`, an index, `x.$y`, and `expected` and `message` of a `missing`
    value read parts that the relation relates, and raise the same error for a
    part that is absent;
  - a tuple, `list`, `[]T{...}`, `concat`, `map`, `filter`, `foldl` and `foldr`
    make and read sequences element by element, treat `nil` and an error value
    as the empty list in both, and give their results the ranges of (S2), which
    are functions of the ranges of the elements and of the build range;
  - a cast checks the kind, the name, the struct type and, for a node, a
    tuple or a list, the parts (T2), which are the same for a working value and
    the value it represents; the Go type of a typed struct is its struct type;
  - a conversion `N{x}` is the conversion of a rule declared `N`, above;
  - a constructor `S{...}` makes a struct of the values of its arguments. Each
    argument has a static type assignable to the field's declared type $T_F$,
    so its value $a$ has type $T_F$ (Type Soundness). When the argument's
    working value represents $a$, (D4) and Lemma 1 give the field
    $\mathrm{conv}_{T_F}(a)$. When the argument is a transfer, or a `concat`,
    `list` or `map` over transfers (D5), Lemma 2 gives each transferred value a
    working value with the publication, the range and the number of elements of
    the value read; `concat` appends and `list` and `map` collect those
    elements as they do the elements of the evaluation, and the publication of
    a list is that of its elements, so the field is again
    $\mathrm{conv}_{T_F}(a)$. The fields that the constructor leaves out hold
    the zero values of their Go types. The range of the struct is that of (S2),
    a function of the ranges of its arguments, which agree, and of the build
    range. So the typed struct represents the struct;
  - a read `x.F` of a struct is plain or a transfer (D5). A plain read gives a
    working value that represents the value read (Lemma 2); a transfer is used
    only by the constructor that it is written in, as above. On an error value
    it reads `nil` in both (S4).
  A run-time error arises in an operation from the kinds and parts of its
  operands, which agree, so it arises in both, with the same message.
- **Predicates and variables.** A predicate succeeds or fails by the `bool`
  that its action gives, and a binding binds a scalar (M8); both are equal by
  the case of actions.
- **Reuse.** A memo entry, a record of iterations and a seed hold the outcome
  of an evaluation that completed (M9). The route stores the working value of
  that evaluation, which represents its value by the hypothesis, and by (D7)
  nothing changes it after it is stored. An answer from the entry therefore
  represents the value that the entry of the evaluation answers with, which
  is the value that evaluating again would give
  ([Memoization](memoization.md)). ∎

## Lemma 5 (Failures Leave No Partial Build)

When an alternative, an iteration, an optional, a lookahead, a recovered
expression or a rule fails in a direct parser, every working value that the
later evaluation holds, and the typed value that the parser returns, is one
that the failed part did not change, and no element, capture, variable,
recovered error or insertion of the failed part remains.

**Proof.** By (D8) the failure restores the mark taken at the start of the
part: the position, the element stack, the capture slots, the variables, the
recovered errors and the inserted tokens return to what they were, as (M4),
(M8) and the rules of recovery and insertion ask. What the failed part built
besides is working values in storage. By (D7) it wrote only to values that it
made itself and that nothing else held, so no value made before the mark
changed. Nothing reachable after the restore refers to a value that the failed
part made, except a memo entry or a record of an evaluation inside it that
completed; that entry holds the outcome of a completed evaluation, which
Lemma 4 covers, and (D7) makes no change to it after it was stored. A typed
struct or a published node of the failed part stays in its chunk without a
reference from the result (D8). An interruption returns the zero result
(S1), so no partial value is returned ([Interruptions](interruptions.md)). ∎

## Lemma 6 (Documents)

A `ParseValue` of a typed Document after any edits returns the same typed
value as `ParseValue` of its current text, and no value that an earlier result
holds changes.

**Proof.** By (S6) the parse reuses and resumes by the rules of the Reuse
Model, and by the [Documents](documents.md) theorem the outcome of such a
parse is that of a parse of the current text from scratch: an entry or a
recorded iteration that is kept unchanged holds the outcome that evaluating
again gives, and one that is shifted by δ holds that outcome with its position
and every range moved by δ. By (D9) the typed memo and the records hold
working values. A kept value represents the value of the kept outcome, by
Lemma 4 for the parse that stored it. A shifted value is, by (D9), a copy with
every range moved by the shift, so it represents the shifted value: the
relation asks for the same kinds, names, texts, elements and fields, which a
copy keeps, and the same ranges, which both move by δ; the fields of a typed
struct are conversions, whose ranges move as those of the values they convert,
and its recorded ranges move too. So Lemma 4 holds of the Document parse, with
reuse from earlier parses as one more case of (M9), and the entry point
publishes a working value that represents the value of a parse from scratch;
Lemma 1 gives the conversion. Without positions the relation leaves out the
ranges that a shift changes in structs, lists and tuples, and those of nodes
are not in the result (R7).

By (D9) a parse never writes to a value that a result holds: a moved value is
a copy, and (D7) lets a rule write only to a value that its own evaluation
made in the current parse and that nothing else holds, which no memo entry,
record or result does. So earlier results keep their values. ∎

## Theorem (Typed Direct Route)

Let a direct parser be generated for a grammar that the checker accepts, with
or without positions and with or without the entry points of trees. For every
input and every start rule $s$ whose entry point builds directly:

1. `ParseValue` and `ParseRuleValue` return the same typed value as the
   conversion $\mathrm{conv}_{T_s}(v)$ of the value $v$ of the parse, with the
   errors of `Parse`; a parse without a value returns the zero value of the Go
   type of $T_s$;
2. the `ParseValue` of a Document returns, after any edits, what `ParseValue`
   returns for the current text;
3. a part of the parse that failed contributes nothing to the value.

**Proof.** By (D1) the parse fails, is interrupted or has a value as the
evaluation of the specification does, with the same errors, and (D6) returns
the zero value in the first two cases (S1). Otherwise Lemma 4 gives a working
value $w \approx v$ for the value $v$ of $s$. By the Type Soundness corollary
$v$ is well formed and $v : T_s$, so Lemma 1 gives
$\mathrm{pub}_{T_s}(w) = \mathrm{conv}_{T_s}(v)$, which (D6) returns. A parser
without the entry points of trees evaluates the same typed rules, so the
argument does not use them. Part 2 is Lemma 6 and part 3 is Lemma 5. ∎

With the [Typed APIs](typed-apis.md) theorem, the value that a direct parser
returns is of the declared Go type and represents the value of the parse as
Lemma 4 of that proof says.

## Correspondence

| Claim | Proved by |
|:--|:--|
| Publishing a working value by a type gives the conversion of the value it represents | Lemma 1 |
| A field read from a typed struct gives the value that the field holds or its zero value, or, for a transfer, a value that converts as it | Lemma 2 |
| Without positions, nothing reads the ranges that the values no longer hold | Lemma 3 |
| Captures, lists, rule calls, Operators Rules, left recursion, recovered errors, missing tokens, actions and reuse keep the representation | Lemma 4 |
| Elements gathered on a scratch stack make the list that the evaluation stores in the field | Lemma 4, the case of ranges |
| A string node held as the offsets of its match publishes the node that the evaluation holds | Lemma 1 and Lemma 4, the case of text |
| A failure resets the partial builds | Lemma 5 |
| A typed Document returns the value of a parse of its text and leaves earlier results as they were | Lemma 6 |
| A direct parser returns the conversion of the value of the parse | Theorem |

## What the Proof Does Not Show

- **The generator as implemented.** The proof shows that a parser with the
  properties (D1) to (D9) returns the conversion. That the generated code and
  its library have them is checked by the
  [conformance tests](../runtime/generated-parsers.md#conformance), which
  compare the direct route with the conversion of the tree and with the values
  of the engine, and require that mutants of the route fail.
- **Pointers.** The proof compares typed values part by part, as the
  specification does (S1). Which parts of a result are one Go pointer is not
  compared.
- **Streams.** `ParseStreamValue` and `IterateValue` do not take the direct
  route: they convert each element that the stream delivers by the type of the
  element. [Typed Streams](streaming.md#typed-streams) shows that they deliver
  the conversions of the elements of the batch parse.
- **Cost.** The proof is about values. The compute units, the memory and the
  work of a direct parse are not its subject.
