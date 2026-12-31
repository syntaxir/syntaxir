# Lowering

Arata Furukawa · Last revised 2027-01-01

The other proofs of this directory are about the evaluation that the
[Parser and Runtime Specification](../runtime/README.md) defines. A parser
does not run that definition: the compiler turns the checked grammar into
[Core IR](../core-ir/README.md), then into functions of
[Code IR](../code-ir/README.md) at the [Flow stage](../flow-ir/README.md) and
the [Exec stage](../exec-ir/README.md), and a backend runs or prints what it
is given. This proof shows that the steps of that pipeline keep what the
specification defines: for each step, a lemma that the program after the step
gives the results, the errors and the compute units of the program before it,
and then the composition of the lemmas.

The proof has three parts.

- **To Core IR** ([Lemmas 1 to 5](#lemma-1-elaboration), [Operator
  Dispatch](#operator-dispatch), [Theorem 1](#theorem-1-core-ir)). The Core
  module that a backend consumes denotes the evaluation of the specification,
  at both values of every optimization setting of this leg. This part is
  proved from the rules of the specifications that it cites, and for the units
  of a Document parse given the hypothesis of [item 4 of Lemma
  1](#lemma-1-elaboration) on which repetitions a Document resumes.
- **From Core IR to the Exec stage** ([Lemmas 6 to 17](#lemma-6-dispatch),
  [Theorem 2](#theorem-2-code-ir)). The functions of a table, run under the
  contracts of their operations, give the outcome and the units of the Core
  module. This part is proved given those contracts, the contract of the loop
  of an Operators Rule and the hypothesis of Lemma 1 (item 4), which the
  implementation does not meet yet. An operation is a rule of the
  specification of its dialect, and that a runtime implements it is the
  conformance of the runtime.
- **Printing** ([The Printing Contract](#the-printing-contract)). The steps
  that write Go and TypeScript source, and the bytecode and closures of the
  engine, leave Code IR for a host language that the specifications do not
  define. They are not proved. This proof states what they must keep, as a
  contract, and gives the evidence for it in [Evidence](#evidence); the
  contract of the engine's backends is
  [Backend Conformance](backend-conformance.md).

## The Pipeline

The compiler has one pipeline of typed steps. A step is **required**, and
then runs in every build, or is the pass of an **optimization setting**
([Optimization Settings](../runtime/optimization-settings.md)), and then runs
when its setting is on and the step applies to the build. A required step may
also read settings that decide parts of what it does. The steps below are the
steps that the compiler registers, in the order in which a build runs them,
which is also the order of the steps that share a row; each backend runs those
of its own. A test compares the names and the order with the pipeline of each
backend.

| Step | From, to | Required or settings | Lemma |
|:--|:--|:--|:--|
| `elaborate` | Checked grammar to Core IR | Required; reads `plain-calls`, `empty-scopes`, `direct-left-calls`, `operator-terminals` | 1, 2 |
| `guards` | Core IR | Setting `guards` | 3 |
| `scans` | Core IR | Setting `scans` | 4 |
| `trivia-guards` | Core IR | Setting `trivia-guards` | 5 |
| `operator-dispatch` | Core IR | Setting `operator-dispatch` | [Operator Dispatch](#operator-dispatch) |
| `actionlower` | Core IR to the Action module | Required; reads `concat-fusion` | 10 |
| `text-dispatch` | Action module | Setting `text-dispatch` (generated parsers) | 11 |
| `field-compare` | Action module | Setting `field-compare` (typed Go) | 11 |
| `go-struct-call` | Action module | Required (Go) | 11 |
| `go-list-fields` | Action module | Setting `go-list-fields` (typed Go) | 11 |
| `go-in-place` | Action module | Required (Go) | 11 |
| `typed-actions` | Action module | Required (typed Go); reads `typed-lowering` | 11, [Typed Lowering](#typed-lowering) |
| `action-finish` | Action module | Required | 11 |
| `dispatch` | Core IR to the guards a table keeps | Setting `dispatch` | 6 |
| `outline` | Core IR to the nodes a table outlines | Setting `outline` (TypeScript) | 7, [Routes and Outlined Nodes](#routes-and-outlined-nodes) |
| `rule-ends` | Core IR to the rules and the lines of a table that have an end of their own | Setting `rule-ends` (Go) | 7, 12, [Rule Ends](#rule-ends) |
| `reader-commits` | Core IR to the commit points of a table | Setting `reader-commits` (bytecode machines) | 8 |
| `plan` | Core IR to the plan of a table | Required | 7, [Routes and Outlined Nodes](#routes-and-outlined-nodes) |
| `flowlower` | Plan to the Flow stage | Required | 12 |
| `resumable` | Flow stage | Required (generated parsers) | 9 |
| `terminals`, `guarded-classes`, `class-runs`, `class-tables`, `inline-literals`, `literal-misses` | Flow stage | Settings of the same names | 13 |
| `canonicalize` | Flow stage | Required | 14 |
| `flow-finish` | Flow stage | Required | 14 |
| `execlower` | Flow stage to Exec stage | Required (generated parsers) | 15 |
| `trivia-skips` | Exec stage | Required (generated parsers) | 16 |
| `typed-rules` | Exec stage | Required (typed Go); reads `typed-lowering` | 17, [Typed Lowering](#typed-lowering) |
| `canonicalize` | Exec stage | Required (generated parsers) | 17 |
| `ts-merged-records`, `ts-tested-inits` | Exec stage | Settings of the same names (TypeScript) | 17 |
| `go-operators` | Library of compositions | Required (Go); reads `go-static-operators`, `returned-operators`, `operator-line-state` | 17 |
| `ts-library` | Library of compositions | Required (TypeScript); reads `used-features` | 17 |
| `specialize` | Library of compositions, and the library of Go or TypeScript that a build prints alone | Required | 17 |
| `ts-printable` | Library of compositions | Required (TypeScript) | 17 |
| `go-cold-path` | The Go library, which `print-libgo` prints | Required | 17 |
| `print-go`, `print-libgo`, `print-ts`, `print-ts-lib` | Exec stage to source text | Required; read the printer and storage settings | Contract |
| `vmlower` | Flow stage to bytecode | Required (bytecode machines); reads `fused-fields` | Contract |
| `closure-core` | Core IR and Action module to closures | Required (closure backend); reads `class-forms`, `fused-fields` | Contract |

Four facts of this list shape the proof.

- **The backends leave the pipeline at three places.** The closure backend
  builds its parser from Core IR and the Action module. The bytecode machines
  take the functions of the Flow stage, which the bytecode holds as
  [Flow bodies](../bytecode/README.md#flow-bodies). Only the generated parsers
  go on to the Exec stage. So Theorem 1 serves every backend, Lemmas 6 to 14
  the bytecode machines and the generated parsers, and Lemmas 15 to 17 the
  generated parsers.
- **A required step is trusted, and one checks itself.** The verifier of a
  stage runs after each lowering to the stage, and at the end of a stage after an
  optional pass. A build that runs no optional pass after a required step does
  not verify what the step made. `typed-rules` therefore verifies its own result
  in every build, and a table that fails the check stops the build ([The Check
  of the Lowered Table](#the-check-of-the-lowered-table)).
- **No step inlines a rule.** A `Nest` node is made only for the
  [cost view](../core-ir/cost-view.md), which no parser runs; the
  [Cost View](cost-view.md) proof covers it. Which results a parse stores is
  not a step either: it is the store policy of
  [Evaluations of Rules](../runtime/parsing.md#evaluations-of-rules), which
  the runtime follows at every setting.
- **A table is one variant of the program.** A backend builds one or more
  tables from one grammar (the Node, recognizer and typed tables of a
  generated parser, the families of the engine), each from its own Core
  module. The lemmas hold of each table by itself. The settings that choose
  which tables a backend builds and which of them a parse runs
  (`typed-direct-rules` for the typed table of Go, `ordinary-modules` for the
  module of the ordinary parses of the bytecode machines) therefore choose
  among tables of which each gives the outcome and the units of the program,
  given the theorems of this proof; that the choice of `typed-direct-rules`
  also keeps the typed values is [Typed Direct Route](typed-direct.md).

## Definitions From the Specification

- **(O) Outcome.** The outcome of an evaluation of a rule, a line of an
  Operators Rule or an expression at a position is: whether it matches; the
  position after it; its value, where the evaluation builds one; the
  expectations and the `@error` messages it records; the recovered errors and
  the insertions it leaves; the captures and bindings it leaves; the memo
  entries and the records of sites that it stores; and the run-time error
  that ends it, if one does
  ([Parsing](../runtime/parsing.md),
  [Syntax Errors](../runtime/parsing.md#syntax-errors)). The
  **units** of an evaluation are the logical events of
  [Compute Units](../runtime/parsing.md#compute-units) that it makes, with
  their sizes.
- **(S) Settings.** No setting changes what a parser returns: the trees, the
  typed values, the syntax errors and the recovered errors, the compute units
  of a parse, and the events of a traced or profiled parse are the same with
  any combination of settings
  ([Rules](../runtime/optimization-settings.md#rules)). This is
  the requirement; the lemmas show that each setting of this pipeline meets
  it.
- **(V) Variants.** Which of a rule and its value-free twin a call evaluates,
  and which repetitions are projected, depends only on the constructs around
  the call, on the action of its rule or line, and on which of the two the
  body is evaluated for; no setting changes it. A rule and its twin have memo
  entries of their own, and the twin makes the calls, units and expectations
  of its rule ([Evaluations of
  Rules](../runtime/parsing.md#evaluations-of-rules)).
- **(M) Memoized rules.** Which rules an ordinary parse memoizes, and which
  evaluations store their result, is exact and the same on every backend
  (the same section). A rule that calls no rule, or that is called from at
  most one place, is not memoized in an ordinary parse.
- **(G) Skips.** A parser may skip an alternative by the next character, or
  through leading trivia, under the conditions of the same section. A skip
  records the expectation that the evaluation would record, leaves the memo
  as the evaluation would leave it, with or without limit controls, and with
  limit controls counts the units of the evaluation. It is taken only where
  the calls on the way stay within the nesting limit. A parser that cannot do
  all of this evaluates the alternative. A parser may also skip a line in the
  longest match of an Operators Rule by the character at the position, under
  the conditions that the section states for lines: every way into the line
  begins with a terminal that cannot match there, with no call and no `#cut`
  on the way, and the position is at an ASCII character or at the end of the
  input. The skip records the expectations of these terminals in the order of
  the line, counts nothing, and demands and examines the one unit at the
  position, where the evaluation of the line would.
- **(C) Core IR.** Each node stands for an expression of the language and
  has the meaning of that expression; the specification of Core IR states
  what a node adds: the expectation it records, the slots it writes and its
  effects ([Nodes](../core-ir/nodes.md)). The attributes of a node
  (nullability, first terminals, effects) are defined in
  [Attributes and Effects](../core-ir/attributes.md), and a verified module
  satisfies the [invariants](../core-ir/invariants.md).
- **(A) Analyses.** The analyses of [Termination](termination.md) are sound.
  An expression that matches without consuming input is nullable (its
  Lemma 2). Where the next character, or the end of the input, does not
  satisfy the first terminal of a node, every evaluation of the node fails
  there, after evaluating only the nodes on the way to the terminal (its
  Lemma 11).
- **(F) Flow stage.** The lowering of each node is the row of the node in
  [Nodes](../flow-ir/lowering.md#nodes), with
  [Backtracking Points](../flow-ir/lowering.md#backtracking-points),
  [Repetitions](../flow-ir/lowering.md#repetitions) and
  [Guards](../flow-ir/lowering.md#guards). Each operation of the Flow dialect
  has a contract: the state it reads and writes, its results, and the events
  it counts ([Operations](../flow-ir/operations.md)). A pass of the stage
  keeps the input consumed, the expectations, the values, the calls, the
  units and the way of ending of each function
  ([Passes](../flow-ir/passes.md)).
- **(X) Exec stage.** The conversion from the Flow stage keeps the structure
  of each function and turns each call of a Flow operation into a call of
  the primitive that stands for it, one for one, with the signature, the
  contract and the cost bound of the Flow operation
  ([Lowering From the Flow Stage](../exec-ir/lowering.md)). A pass of the
  stage gives a function that, for every state and arguments, gives the same
  results, calls the same operations with the same arguments in the same
  order and ends the same way ([Passes](../exec-ir/passes.md)).
- **(L) The loop of an Operators Rule.** A table has functions for the skip
  and the lines of an Operators Rule and none for the rule's body. The
  runtime runs the body: the loop of
  [Operators Rules](../exec-ir/compositions.md#operators-rules), in the
  recursive form, in the form split where it runs a line, or in the form that
  `go-operators` makes for one rule. The contract of the loop is about a call
  of the rule at a level. Let every function that the loop runs give the
  outcome and the units of its skip or line in the state in which the loop
  runs it, and every action the value, the failure and the units of its
  expression. Then the loop gives the outcome and the units that the
  specification defines for the body of the rule at that level:
  - *Selection.* At the start and after each operand it selects the operator
    part that [Parsing Rules](../language/operators-rule.md#parsing-rules)
    selects: the longest match, the first declared among equals, a prefix or
    postfix part that matches the empty string being no candidate. Where the
    list of operators has a dispatch table, it passes over each line that
    the table leaves out at the character at the position, as [Operator
    Dispatch](#operator-dispatch) states, and runs the others.
  - *Admission.* It applies the selected operator exactly when the minimum
    level of the call or of the operand, the associativity and the bound of
    the operator that was applied last admit it, and the operator is not one
    that the next sentence refuses; otherwise it ends the expression
    ([Parsing Rules](../language/operators-rule.md#parsing-rules),
    [Level-Restricted
    Calls](../language/operators-rule.md#level-restricted-calls)). The right
    operand of a part that consumed no input, with no `skip` text, refuses
    such a part until it has consumed input. An application that consumes no
    input ends the expression after it.
  - *Backtracking.* A part that is not applied, and one whose right operand
    fails, leave the state before the part, except for what a failure does not
    undo; after a failed prefix application the operand lines are tried in
    order; and a cut that a part or a line passed fails the expression of its
    level where the rules say so.
  - *Values.* Each application runs the action of its line, or builds the
    node of a line without one, with the operands that the rules give it, and
    a [whole-rule action](../language/operators-rule.md#whole-rule-action)
    runs once per call.
  - *Nesting and activations.* The operand of a prefix operator and the right
    operand of an infix operator count against the nesting limit, and with
    insertion each call of the rule is an activation of its own.
  - *Carries.* It takes a carried outcome or a recorded failure only where
    [Operator Carries](operator-carries.md#setting) allows it, or, in the form
    whose levels return their outcomes, a returned outcome where the
    [Returned Outcomes](operator-carries.md#returned-outcomes) of that proof
    define it, and neither passes into or out of a call. Taking one counts
    nothing, as [Compute Units](../runtime/parsing.md#compute-units) defines.
  - *Examined range.* It examines what the functions that it runs examine and,
    where it passes over a line by the character at the position, the one unit
    there, which the evaluation of the line would examine.
  - *Operands.* It reads nothing of an operand but where its range starts, and
    passes each to one application or to the result as it is. So it may hold
    them in another form, given the operations of that form: a line returns the
    value and its start, and an application takes the operands that it has, the
    start of the left one and the match of the operator, and returns the same.
    Each level of each call holds its own operands. A carry and a returned
    outcome hold the match of an operator and no operand.

  What the loop must compute is defined by those pages; that a loop computes
  it is not proved here.
- **(R) Action expressions.** The value, the failure and the units of an
  action expression are defined by [Actions](../language/actions.md) and
  Compute Units. The compositions of the operators of action expressions are
  functions of the Exec stage with stated values
  ([Values](../exec-ir/values.md)).

A Core module **denotes** a program when, for every rule of the module, every
position, binding level and environment, evaluating the rule's body by the
meanings (C) of its nodes gives the outcome (O) and the units of the
evaluation that the specification defines for that rule, or for its twin if
the rule is a twin (V). A step from Core IR to Core IR **preserves** a module
when the module after it denotes what the module before it denotes. For a
step that makes or rewrites functions of Code IR, preserving is stated in the
lemma of the step.

## Lemma 1 (Elaboration)

*The Core module that `elaborate` builds for a table from a grammar that the
checker accepts denotes the program, for the variant of the table.*

*Proof.* Elaboration is a translation of each rule body by the structure of
its expression. For each form of expression it makes the node that
[Nodes](../core-ir/nodes.md) names for that form, with the translated
operands as children: a literal a `Lit`, a class a `ClassNode`, a sequence a
`Seq`, a choice a `Choice` with one alternative for each alternative, and so
on for every row of the tables of that chapter. The pragmas and attributes
are forms of the same kind: `#missing` makes a `Missing` of its literal,
`@error` and `@diagnostic` a `Label`, `#recover` a `Recover` of the body and
the skip expression, `#stream` a `Stream` of its repetition, `#atomic` a
`Text`, whose value is the matched text, a discard a `Drop`, and a capture a
`Capture`. An Operators Rule becomes one `OperatorsRule` node with its
lines: the skip line if there is one, the operand lines and the operator
lines, each with its translated body, a scope of its own and its action,
and each operator line with its kind, associativity and level. By (C) the
node is the loop of [Parsing Rules](../language/operators-rule.md#parsing-rules)
over those lines, so it is enough that each line's body has the meaning of
the line's expression. By (C) each node has the
meaning of the expression it stands for, so by induction on the expression
the body of a rule has the meaning of the rule's expression, given that each
node also carries the right decisions about values, variants and calls. There
are four.

1. *Whether a node builds its value.* The translation carries one flag down
   the expression: whether the value of the expression is used. At a body
   it is the flag that (V) gives the body: false for a twin, for a rule that
   has an action and is neither an Operators Rule nor a rule with a
   `#stream`, for an operand line of an Operators Rule that has an action
   and for the skip line; true for every other body, an operator line
   included. Inside a body it is true in the body of a capture, false in the
   body of a negative lookahead, of `#atomic`, of a discard and of the skip
   of a recovery, and in the body of a positive lookahead it is the flag of
   the lookahead when the body holds a capture outside its nested
   repetitions and false otherwise, when the lookahead is value-free. These
   are the places that (V) lists. A node whose value is not used builds
   none; the values of the specification are the values of the nodes whose
   value is used, so the value of the body is the value of the expression.

   A text capture is the one place where a value that is used is not built
   by the body. Its `Capture` is marked as a text capture, and the call in
   its body is a call of the twin, which builds nothing; the value of the
   capture is the string node of the match of that call. (V) defines a text
   capture only where the value of the rule called is exactly that node, so
   the capture holds the value that the call of the rule would have built.
2. *Which variant a call evaluates.* A call whose value is not used calls the
   twin of its rule when the checker gave the rule one, and the rule itself
   otherwise. A call whose value is used calls the rule, except the call of
   a text capture, which calls the twin as (V) requires in every parse. A
   repetition that the checker projects is a `Repeat` with Project, whose
   element builds no value. All of this follows (V), which defines the
   twins, the text captures and the projected repetitions from the
   constructs around the call, and the checker computes them from the same
   constructs; elaboration reads them and decides nothing.

   *A table of a recognition.* (V) gives a recognition its own rule: a rule
   builds values, and has a twin, only where a call inside a capture that a
   predicate can read reaches it; every other rule builds no value, has no
   twin and is called as itself. Elaboration follows it capture by capture.
   In a rule that builds no value, a capture that no predicate can read is
   translated as its body with the flag false, so it builds nothing and
   stores nothing; it keeps its slot, unset, only when a predicate reads its
   name, so that the predicate reads what the specification says it reads
   there, no value. A capture that a predicate can read is translated as in
   a parse, and the calls in it reach the rules that build. So a predicate
   reads the same values in the recognition as in the parse, and the
   recognition matches and fails as the parse does, with the same
   expectations; it differs in the values that nothing reads.
3. *The policy of each rule.* Memo, Transient, Leader, Rec and the variables
   of a rule are the facts that the checker computes by the definitions of
   (M) and of [Attributes and Effects](../core-ir/attributes.md): the
   memoized rules, the leaders and the cycles. Elaboration copies them. A
   twin has the policy of its rule but for NoValue, as (V) requires: it is
   memoized exactly when its rule is.
4. *Sites and expectations.* Each skip run, run site and scan site is
   numbered where the specification of the site says the repetition is one,
   and each node records the expectation that the language gives its
   expression. A site only names where the runtime keeps records; the
   proofs of [Skip Runs](skip-runs.md), [Run Sites](run-sites.md) and
   [Documents](documents.md) show that a walk that takes a record gives the
   outcome of the walk that evaluates.

   The repetitions that a Document resumes are a hypothesis of this item,
   not a fact that it proves. [Runs](../runtime/documents.md#reuse-model)
   has a Document resume any repetition that meets the conditions stated
   there, and a resumed repetition does not count the elements it reuses
   ([Cost](../runtime/parsing.md#cost)), so which repetitions resume
   changes the units of a Document parse. The hypothesis is that elaboration
   gives a resume number to every repetition that meets the conditions. The
   implementation does not meet it for one kind: a value-free repetition of
   one character outside a stream gets no number, though Runs makes no such
   exception, so a Document parse walks it again where Runs would resume it.
   The units that this proof gives a Document parse are therefore those of
   the implementation only where Runs would resume no such repetition; the
   outcome is unaffected, and so is every parse that is not a Document's.

Elaboration also records, in the module of a typed table, the static value
types: the struct types of the grammar, their joins, and the static type of
the value of each rule. These are declarations that no node reads; only the
steps of [Typed Lowering](#typed-lowering) read them.

The verifier checks the module after the step, so the invariants of (C) hold
of it. That the checker computes the facts of items 2 and 3 as their
definitions state is not shown here (see
[What the Proof Does Not Show](#what-the-proof-does-not-show)). $\square$

## Lemma 2 (Build Settings)

*With each of `plain-calls`, `empty-scopes`, `direct-left-calls` and
`operator-terminals` on or off, the module of Lemma 1 denotes the program.*

Each of these settings marks nodes or rules of the module; a mark allows the
runtime a shorter way to the same outcome. Off, the mark is absent and the
module is that of Lemma 1. On, the claim is that the marked way gives the
outcome (O) and the units of the unmarked one.

**`plain-calls`.** The mark Plain is set on a rule that is no leader, that
no ordinary parse memoizes (M) and that has no captures. A call of a marked
rule leaves out the lookup and the store of the memo and the frame of
captures. The lookup of
a rule that is not memoized finds nothing and its store stores nothing, and a
scope without slots holds no capture, so the steps left out change no state.
The call still counts its unit: the event is the call, not the lookup
([Compute Units](../runtime/parsing.md#compute-units)). In a Document, which
memoizes more rules, the mark does not apply, by its definition
([Modules and Rules](../core-ir/modules.md#policy)).

**`empty-scopes`.** Off, a rule, a repetition with a scope or a line whose
scope has no slots is marked FreshFrame and opens a frame of its own; on, the
frames of no slots are one shared frame. A frame is read and written only
through its slots, and a frame without slots has none, so no evaluation can
tell the shared frame from a fresh one. The units do not count frames. The
memory count differs, which (S) allows.

**`direct-left-calls`.** The marks are Step, on a rule $B$, and Left, on the
call of the leader $L$ that begins the body of $B$. They are set only where
$L$ is a leader that reads no variables and is not nullable and whose body is
a choice; $B$ is called from one alternative of that body only, at level 0,
is not memoized in an ordinary parse, is no leader and reads no variables;
the body of $B$ is a sequence that begins with the call of $L$ at level 0,
and the rest of it, like every other alternative of $L$, makes no left call
that reaches $L$; and neither rule holds a recovery, a `#missing` literal, a
predicate, a binding or a `#stream` repetition. The marks apply outside
Documents, observed parses and parses that insert tokens.

- *The call of the step rule.* The marked call counts its unit, enters $B$
  as every call enters its rule, evaluates the body and restores the
  position and the recovered errors when it fails. $B$ is not memoized, so
  the call protocol would look up nothing and store nothing; $B$ is no
  leader, so it would start no growth; $B$ reads no variables, so its key
  is empty. Entering the rule is not left out: the call counts one level
  against the nesting limit, since $B$ is on the cycle of $L$; it is a cut
  barrier; it opens the scope of $B$; and it restores the variable
  environment when it returns, which here is the environment it entered
  with, since neither rule holds a binding. What remains of the protocol
  is the unit, the entry, the evaluation and the restoring.
- *The left call of the leader.* The marked call is answered by the growing result
  of the growth of $L$ on top of the stack of growths when that growth is
  $L$'s, began at the current position, at level 0, is not the growth of an
  Operators Rule and is the only growth of its cycle at the position;
  otherwise it goes through the call protocol. Under those conditions the
  call protocol answers the call with the same growing result: a call of a
  leader at the position and level at which it is growing reads the current
  result of that growth
  ([Left Recursion](../language/parser-expressions.md#left-recursion),
  [Left-Recursion Growth](left-recursion.md)). The marked call counts the
  unit of the call and of its key and notes that the step read the growing
  result, as the protocol does. The growth on top is the one the protocol
  would find, because between the entry of the body of $L$ and the left call
  of $B$ no other call is entered: $B$ is called directly from an alternative
  of $L$'s body, and its body begins with the call.

So each marked call makes the steps of the unmarked call that can have an
effect, and both give the same outcome and units.

**`operator-terminals`.** The mark Span is set on an operator line of an
Operators Rule whose operator's value is the string node of its match: a
function of the range of the match alone. A line is such a line when it has
no capture, its expression has as its value one string node
of exactly its match, and it can insert no token: it holds no `#missing`
literal, and no `#atomic` in it calls a rule that reaches one. The last
condition is needed because an inserted token is part of the value and not
of the input of the range. The marked line runs without
building the value, and the application of the operator builds the node from
the range of the attempt. The node has the range and so the text of the node
that the line would build, and a string node has no other content, so the
values are equal. An attempt that is tried and not applied builds no node,
and the value of such an attempt is read by nothing
([Parsing Rules](../language/operators-rule.md#parsing-rules)). Building a
terminal node is no event of Compute Units, so the units are the same. $\square$

## Lemma 3 (Guards)

*The pass `guards` preserves the module, and the guard it gives an
alternative fails at a position only where, in a parse that inserts no
missing tokens, the alternative fails there without consuming input, having
recorded the expectation of the guard's terminal.*

*Proof.* The pass adds or removes no node: it sets the guard of an
alternative to the first terminal of the alternative's body, when the
attributes give the body one. A guard is not evaluated by the meaning of the
choice; it is a fact about the alternative that a later step may use
(Lemma 6). So the module denotes what it denoted.

The fact is true by (A): where the next character, or the end of the input,
does not satisfy the first terminal of the body, every evaluation of the body
fails there, after evaluating only the nodes on the way to the terminal. A
terminal that fails consumes nothing and records its expectation. This holds
of a parse that does not insert missing tokens: one that does can match a
`#missing` literal at a character that does not begin it, and no table that
inserts keeps a guard (Lemma 6). The verifier checks that the guard of every
alternative is the first terminal of its body, so a guard that a later step
broke is reported. $\square$

## Lemma 4 (Scans)

*The pass `scans` preserves the module.*

*Proof.* The pass replaces a `Repeat` by a `Scan` with the same bounds and
attributes only where the repetition builds no value, has no scope, no
projection and no skip-run site, and its element is a class or `.`. A
repetition of a literal, even of one character, stays a `Repeat`. A `Stream`
whose effects do not include the delivery of elements is treated as its
repetition.

The pass does not read the resume number of the repetition, and a `Scan`
resumes no run of a Document. That loses no resumption that the elaborated
module has: the implementation numbers a value-free repetition of one
character as resumed only when it is a `#stream` repetition (item 4 of Lemma
1), and only of those must the pass keep the number. A `#stream` stands only
at the top level of a rule body (the checker rejects it elsewhere), and a rule
with a `#stream` builds the value of its body in every table that builds
values and has no twin ((V); item 1 of Lemma 1), so there the repetition
builds its value and stays a `Repeat`. It is value-free only in the table of a
recognition, and no Document runs that table: on every backend, `NewDocument`
with `Recognize` is an error and a Document parse cannot change the
recognition mode ([Validation and
Errors](../runtime/documents.md#validation-and-errors)), so a Document of the
engine or of a generated parser runs only the Node, typed and insertion
tables.

The repetition matches its element while it matches and its maximum allows,
and each match advances over one character. It fails when it matched fewer
than its minimum. The element fails only by recording its expectation at the
position where the walk stops. The `Scan` is defined as exactly that: a
repetition, with bounds, of one character of the class, which records the
expectation of the character where it stops and fails only below its minimum
([Nodes](../core-ir/nodes.md)). So both consume the same input and record
the same expectations, and neither builds a value, writes a slot or makes a
call.

Units: each element that matches is a terminal that advances over one
character, which counts its position units; the iterations count nothing.
The `Scan` counts the same for each character it reads. A repetition that is
a scan site keeps its number as the site of the `Scan`, and its records, so
the walks that take a record are the same walks
([Scan Sites](../runtime/parsing.md#scan-sites)).

A `Stream` delivers the elements of its repetition only where its effects
say so; one that delivers none is, by its meaning, the repetition
([Nodes](../core-ir/nodes.md)), and a value-free repetition of a class has
no element value to deliver. $\square$

## Lemma 5 (Trivia Guards)

*The pass `trivia-guards` preserves the module, and the guard through trivia
that it gives an alternative satisfies the conditions of (G) for a skip
through leading trivia.*

*Proof.* As in Lemma 3 the pass changes no node; it records, for an
alternative without a guard, the way from the alternative to a terminal
through calls. The module denotes what it denoted.

The pass records a way only when each step of it is one that (G) allows. It
follows the first item of a sequence, a capture, a `Text` (the node of
`#atomic`), a discard, a terminal region (`Terminal`) and a call, and nothing
else, so a
lookahead, an option, a repetition, a choice, a predicate, a label and a
recovery are not on the way. A `Text`, a discard and a terminal region match
what their body matches and record its expectations; they differ from it only
in the value, which a failing step does not build. No step of the pipeline
makes a terminal region, which the module of a test may hold; the way
passes it as it passes the others. The terminal after the call of the scan
rule may also stand inside a capture, a `Text`, a discard or a terminal
region, which the pass removes in the same way. Each rule
that it passes is called at level 0, is no leader and no Operators Rule,
reads no variables and is not memoized outside a Document. The last call is
of a rule whose body is one `Scan` of a class with no minimum and no maximum
and which makes no value, so its evaluation is the walk and nothing after it,
and the item after that call is a non-empty literal, a class or a choice of
those. The other rules on the way fail with the terminal, so an action of
theirs does not run. These are the conditions of the paragraph on skips through leading
trivia, one for one. The number of calls on the way that count against the
nesting limit is recorded with the way, so that a step that uses the guard
can keep within the limit. $\square$

## Operator Dispatch

*`operator-dispatch` preserves the module.*

The pass gives the prefix operators of an Operators Rule, and its infix and
postfix operators, each a **dispatch table**, and changes no node, no line and
no attribute. The **first terminals** of a line are defined when every way into
its body begins with a terminal, a non-empty literal other than one under a
`#missing` or a character class, reached through the first items of sequences,
captures, discards, `#atomic` expressions, terminal regions and every
alternative of choices. They are the terminals of these ways, in the order of
the line. A line that begins in any other way, with a call, a cut, a lookahead,
a predicate, a repetition or a label for example, has none. The table has a row
for each ASCII character, one for the end of the input, and one for every other
character and for a byte that is no character. A row holds the operators that
the longest match runs there. An operator is left out of the row of an ASCII
character when its line has first terminals and none of them can match a text
that begins with the character, and out of the row of the end of the input when
its line has first terminals. Every other operator is in the row, and the last
row holds every operator. A list in which no line has first terminals has no
table, and neither has one of more than 64 operators.

The longest match **passes over** the lines that the row leaves out. It takes
the operators in their declared order, makes the check of the compute limit
before each, and reads the row once, at the first operator that some row leaves
out. For an operator that the row holds it runs the line, and for one that it
leaves out it records the expectations of the line's first terminals, in their
order.

*Proof.* The nodes, the lines and the attributes are those of the module
before the pass, so only the longest match differs, and only at the lines that
it passes over. Let it pass over a line at a position $p$.

- *The evaluation of the line.* Each node on the ways into the line fails at
  $p$, having evaluated only nodes on the ways, and records the expectations of
  the terminals below it in their order, by induction on the node. A literal is
  not empty, and its first character, in either case for a case-insensitive
  ASCII letter, is not the character at $p$; a class does not contain it; at
  the end of the input both fail. Each records its expectation, consumes
  nothing and counts nothing. A sequence fails with its first item, and a
  capture, a discard, an `#atomic` and a terminal region with their bodies,
  storing nothing. A choice tries its alternatives in order. Each fails without
  having passed a cut, since no cut is on the ways, so the choice goes on to
  the next and fails after the last. An alternative with a guard that the
  choice skips records the expectation that its evaluation records, by (G).
  So the evaluation of the line fails at $p$. It consumes no input, enters no
  repetition, makes no call, evaluates no action, passes no cut, inserts
  nothing, leaves no capture, binding or recovered error, stores nothing in the
  memo and counts no unit, and what it records is the expectations of the first
  terminals in their order.
- *The outcome.* The longest match records the same expectations in the same
  order between the same neighbours, so the record of the parse is the same
  after the line. A line that fails without a cut is no candidate and has no
  other effect on the selection, and the state after it is the one before it.
  So the match selects the same operator, and the loop goes on in the same
  state.
- *Units and limits.* Neither counts a unit, and the check before the line is
  made in both. The line makes no call, so the nesting limit is not involved.
- *Demands.* Reading the row demands the unit at $p$, which can end the parse
  with the error of its reader or with the limit on its input. It is read at a
  line that some row leaves out, so at one with first terminals, after the
  lines before it ran and after the check before it. The evaluation of this
  line, whatever the character is, demands the unit at $p$ at that point, for
  its first terminal. So the parse ends at the same step in the same way, and
  the unit is there for every later line of the match. A stream that suspends
  may wait for the length of a whole literal before it compares it, and waits
  for one unit where the row leaves out the line of the literal, so it can go
  on after an earlier part of its input arrived. When a stream waits is not
  part of the outcome.
- *The examined range.* Reading the row examines the one unit at $p$, or the
  end of the input there. A terminal of the line that fails at an ASCII
  character examines that unit and no other: a class decodes the character, and
  a literal compares bytes up to the first that differs. At the end of the
  input it examines the end. Where the row holds the line at which it is read,
  the evaluation of that line examines the unit too.

These are the conditions of (G) for a line, one for one. The argument reads
nothing of the mode of the parse, so it holds in a Document parse, a stream, an
observed parse and a parse that inserts missing tokens: a literal that may
insert its text is no first terminal. $\square$

## Theorem 1 (Core IR)

*For a grammar that the checker accepts, and any combination of the settings
`plain-calls`, `empty-scopes`, `direct-left-calls`, `operator-terminals`,
`guards`, `scans`, `trivia-guards` and `operator-dispatch`, the Core module
that a backend consumes denotes the program: an evaluation of it by the
meanings of its nodes gives the results, the errors and the compute units that
the specification defines, the units of a Document parse given the hypothesis
of item 4 of Lemma 1.*

*Proof.* By Lemma 1 the module after `elaborate` with the four build settings
off denotes the program, and by Lemma 2 it does with each of them on. The
marks of Lemma 2 are independent: each is read only by the call or the line
it is set on, and the conditions of each are stated on the module without the
others' marks. The four passes run in a fixed order on that module, each only
when its setting is on, and each preserves it (Lemmas 3, 4, 5 and [Operator
Dispatch](#operator-dispatch)). A pass that does not run is the identity.
`scans` runs after `guards` and replaces a repetition by a node with the same
attributes, so the first terminals that `guards` read are those of the module
after `scans`; `trivia-guards` reads only alternatives without a guard; and
`operator-dispatch` runs last, on the lines as the others leave them, and
changes nothing that they read or make. So the composition preserves the
module for each of the $2^8$ combinations. $\square$

## Lemma 6 (Dispatch)

*A table keeps a guard only where a skip of the alternative gives the outcome
(O) and the units of evaluating it.*

The step `dispatch` decides, for each alternative with a guard of Lemma 3 or
Lemma 5, whether the functions of the table skip the alternative where the
guard fails. Off, no guard is kept, the functions evaluate every alternative,
and there is nothing to show. On, what a table keeps is fixed by how the
backend lowers it: the tables of the generated parsers keep the guards whose
calls on the way are known, with or without limit controls, and the guards
through trivia; the tables of the bytecode machines keep only the
guards with no call on the way, and the guards through trivia; and the tables
that parse inserting missing tokens keep none. The generator of Go also takes
an internal variant of the logical units, for tests and measurements, which
is not a setting and which it accepts only with limit controls; the generator
of TypeScript takes none: `event` keeps the
guards of the bytecode machines, a subset of the first choice, and
`keep-guards` keeps every guard without the effects of the calls it skips.
The second is inexact by its definition, and a parser built with it is
outside this proof.

*Proof.* Let an alternative keep its guard, and let the guard fail at a
position. By Lemma 3 the evaluation of the alternative fails there without
consuming input. By the definition of first terminals, the evaluation
reaches the terminal through the expressions that (G) lists, entering each
call on the way, and every one of those calls fails there. It enters no
repetition and makes no other call, so it writes no capture and no binding,
leaves no recovered error and no insertion, and records the expectation of
the terminal only. The skip restores nothing because nothing changed, and
records that expectation
([Guards](../flow-ir/lowering.md#guards)). What remains of the evaluation is
what its calls do to the memo and the units.

- *No calls on the way.* Then the evaluation makes no call, stores nothing
  and counts nothing: a terminal that fails counts nothing. The skip is the
  evaluation.
- *Calls on the way, in a table of a printed parser.* By (A) no leader and no
  Operators Rule is on the way, and the step keeps the guard only when it can
  list the calls on the way. By the contract of `flow.skippedCalls`, which
  every lowering calls where the skip passes a call, the skip then
  makes, for each call of a memoized rule, outermost first, the memo events of
  the call: the mark of the position as seen and the count among the calls of
  its rule, and on the way back the store of the failure where the store
  policy stores it; the first call that the memo answers ends the calls, as
  it ends the evaluation. A call of a rule that is not memoized makes no memo
  event in the evaluation, and the skip makes none for it. A table that counts
  units also counts one unit for each call, and the units of the key of each
  call of a memoized rule. This is what (G) requires of a skip, and it is what
  the evaluation does. The skip makes the same memo events in a table that
  counts no units: the memo is part of the outcome with or without limit
  controls, because of the nesting limit, which is treated below.
- *Calls on the way, in a table of the bytecode machines.* These tables keep
  only the guards with no call on the way, which is the first case, and the
  guards through trivia.
- *A Document.* A guard whose skip passes a call of a rule that a Document
  memoizes is not taken in a Document parse, which evaluates the alternative.
- *Observed parses and insertion.* An observed parse reports the skip. A
  table that parses inserting missing tokens keeps no guard, so in it there
  is nothing to show.

*The nesting limit.* The limit is on the calls that are open at once, and a
call that the memo answers opens nothing
([Limits](../runtime/parsing.md#limits)). There are two ways in which a skip
could change where the limit ends a parse. The first is at the skip: the
evaluation opens the calls on the way, the deepest at the depth of the choice
plus their number, and exceeds the limit there if that is past it. The skip is
taken only when those calls are within the limit; otherwise the alternative is
evaluated, and the outcome is the evaluation's. Where the memo answers one of
the calls, the evaluation opens fewer calls than the test assumes, and the
test only makes the table evaluate where it could have skipped. The second is
after the skip: a later call of one of the rules at the position is answered
by the memo, and opens nothing, exactly when the memo holds what the
evaluation would have left. The skip leaves the same
entries and the same counts among the calls of each rule, on which the store
policy of the later calls depends, so every later call nests after the skip
exactly as after the evaluation. A table with no call on the way has neither
case.

The second case uses that the memo is all that an evaluation leaves for
later calls. That is not so in a parse that inserts missing tokens: there a
call in a context of a rule or a leader that contains `#missing` keeps its
result in the context and not in the memo
([Evaluations of Rules](../runtime/parsing.md#evaluations-of-rules)), and
the operation of a skip makes no such context. The argument therefore
depends on the fact above that a table that inserts keeps no guard. A growth
is a context too, but no rule on the way is on a cycle of left calls. A
terminal consumes input, so nothing before it on the way is nullable, and the
left calls of a rule on the way are the calls of the way itself; a cycle
through the rule would make the way return to it, and by (A) a way returns to
no rule. A growth that is already in progress around the choice
is the context of the evaluation and of the skip alike, and the store that
the skip makes is the one that the call would make in it.

*Guards through trivia.* By Lemma 5 the way satisfies the conditions of (G).
The operation of the guard reads the run of the class and the character
after it without advancing, and skips only where no first character of the
terminal can begin after the run. Then the evaluation would enter the calls,
consume the run in the scan rule, fail at the terminal and restore the
position; the operation makes those events: under units the calls on the way
and the walk of the run with the records and the state of its scan site, the
expectation of the class and of each term where the run stops, and the
position moved back. The rules on the way are not memoized outside a
Document, and the skip is not taken in a Document, in an observed parse or
in a parse that inserts, so no call on the way has a memo event. The scan
rule is the only rule on the way that the evaluation completes, and it makes
no value (Lemma 5), so the walk is all of its work. $\square$

## Lemma 7 (Plan)

*In a table that the build completes without an error, every rule, line and
outlined node that a function of the table calls has a function, an Operators
Rule through the functions of its skip and its lines, and every call has a
route to it.*

This lemma cites no later one. Lemma 12 uses it, and the claims about
`outline` and about the routes, which need Lemma 12, follow that lemma
([Routes and Outlined Nodes](#routes-and-outlined-nodes)).

*Proof.* Let $C$ be the set of the rules that the entry points of the table
reach through the calls of the Core module: the least set that holds the
rules that the entry points enter, and with a rule every rule that a call in
its body, or in the skip or a line of its Operators Rule, names. The plan
leaves out only rules outside $C$ ([Routes](../flow-ir/lowering.md#routes)).

- *The rules that are called.* A function of the table lowers a rule of $C$,
  a line or the skip of one, the stream body of one, or a node inside one of
  these. It calls a rule only where the lowered node is a call
  ([Nodes](../flow-ir/lowering.md#nodes)), and the passes of both stages keep
  the calls ((F), (X)). So the rule it calls is in $C$, which is closed under
  calls.
- *The rules reached have functions.* For a rule of $C$ that is no Operators
  Rule, the plan holds a flat function, a framed one, a flat one with a framed
  fallback, or none; and a flat function that is refused is replaced by its
  fallback or, without one, leaves the rule with none. In the cases that end
  with none, a backend that runs the table from Flow IR reports the rule and the
  build ends with an error ([Requirements of the
  Plan](../flow-ir/lowering.md#requirements-of-the-plan)). So in a table that
  the build completes each such rule has a function.
- *The lines and the skip.* An Operators Rule has no function of its own: its
  runtime runs those of its skip and its lines. A line is planned when it
  holds no inlined call and no Operators Rule. No step makes an inlined call
  for a parser, and an Operators Rule is a whole Rule Definition
  ([Operators Rule](../language/operators-rule.md)), so no line holds one.
  Every line, and the skip where there is one, therefore has a function.
- *Ends.* With `rule-ends`, the end of a rule or of a line is a function that
  its rule or line has besides these. Every rule that makes a value and is no
  Operators Rule has one, so every rule whose body leaves its value to the end
  has one too. A line that has none makes its value in the general form. An end
  calls no rule ([Rule Ends](#rule-ends)).
- *Outlined nodes.* The functions of the outlined nodes are made from the
  calls: each distinct node that a function calls as an outlined node is
  lowered once for each frame layout and building of its calls
  ([Outlined Nodes](../flow-ir/lowering.md#outlined-nodes)).
- *Routes.* The route of a call is a function of the rule that it calls and
  of the table, not of the call: the plan gives one to every rule of the
  table. $\square$

The lemma does not say that every grammar that the checker accepts gives a
table that the build completes. A rule without a function is an error of the
build, not a parser with another outcome.

## Lemma 8 (Reader Commits)

*With `reader-commits` on or off, a parse of a string gives the same outcome
and units, and a reader parse gives those of the string parse given the
theorem of [Reader Input](reader-input.md).*

The setting is an experiment that acts only on the bytecode machines
([Reader Input](../runtime/parsing.md#reader-input) places its commit points
in the bytecode): the tables of the
generated parsers and of the closure backend have no commit points at
either value, and for them the lemma is the identity.

*Proof.* The step adds the commit points of the table: operations that
test whether the frame they run in is committed and do nothing in a frame
that is not ([Commit Points](../flow-ir/lowering.md#commit-points)). No frame
of a string parse is committed, so in a string parse each operation is a
test that changes nothing and counts nothing. In a reader parse the
operations drop input below a commit point; that no later step reads it is
the statement of Reader Input, whose lemmas this proof cites and whose
theorem is open. $\square$

## Lemma 9 (Resumable)

*`resumable` decides no outcome.*

*Proof.* The step marks the functions that may suspend, for a stream whose
input arrives in chunks or for a deep nesting that a backend runs on a
stack on the heap. The mark changes how a backend keeps the state of a
function between two of its statements, not the statements: the results and
the units are those of the functions without it
([The Table](../flow-ir/lowering.md#the-table)). That a backend resumes a
function in the state in which it suspended it is part of
[The Printing Contract](#the-printing-contract). $\square$

## Lemma 10 (Action Lowering)

*The function that `actionlower` makes for an action site returns the value
or the failure of the site's action expression and counts its units, with
`concat-fusion` on or off, given the values of the compositions (R).*

*Proof.* By induction on the action expression. A leaf (a literal, a read
of a capture, a variable, a field) lowers to the operation of the Action
dialect for that leaf, whose contract is the value of the leaf. An operator
lowers to a call of its composition on the lowered operands, in the order in
which [Actions](../language/actions.md) evaluates them; the composition
returns the value of the operator on those values and counts its events (R).
A failure of an operand returns from the function as the failure of the
site, before the operators after it run, as the language defines. So the
function returns what the expression evaluates to.

`concat-fusion` lowers a call of `concat` whose arguments are all calls of
`list`, `map` or a `concat` of the same kind so that the elements of the
arguments are pushed as they are made, without the lists of the arguments.
The result holds the same elements in the same order, which is the value of
[`concat`](../language/actions.md#concat), and its range is the range that
covers the same elements. No other expression reads the lists that are not
built, since each is an argument of the call. The units are kept: the event
of a list that an action builds is one unit for each of its elements, and
the fused lowering counts, for each list that it does not build, the units
of its elements where the list would have been made. $\square$

## Lemma 11 (Action Passes)

*Each pass of the Action module gives a function with the value, the failure
and the units of the function before it.*

*Proof.* Each pass is a local rewrite.

- **`text-dispatch`.** A predicate that compares the text of one capture
  with string literals gets, before its body, a branch that is taken only
  when the parse runs without limit controls: it reads the text once and
  tests it against the literals at once. The test is true exactly when one
  of the comparisons of the expression is, which is the value of a predicate
  of that form. With limit controls the body runs as lowered, so the units
  are unchanged; without them no units are counted. The lowering assumes that
  the read of the text and the text itself cannot fail in that branch.
- **`field-compare`.** A comparison of which an operand reads a field of a
  value is one call that compares the field where it is stored. The result
  is the comparison of the same two values, and the call counts the units of
  the comparison.
- **`go-struct-call`.** A struct literal becomes one call of the constructor
  of its type, with the field values in the order declared. The values are
  evaluated in the order written: a value that was computed out of the
  declared order stays computed where it was, unless it is a local or a
  constant, which has no effect.
- **`go-list-fields`.** A field of a final struct whose value is a list made
  of the elements above a mark, and which nothing else reads, is given to
  the constructor as the elements. The list value that is not made is read
  by nothing. Its units, one for each element, are counted where the list
  would have been made.
- **`go-in-place`.** The pass adds, beside the function of a rule's action,
  a function that assigns the value to a local of the rule and raises the
  failure, instead of returning them. It evaluates the same statements. The
  lowering assumes that the raise of a failure has the effect of the returned
  failure that it replaces.
- **`typed-actions`.** With `typed-lowering` off, and in every table that is
  not the typed table of Go, the step returns the module unchanged. With it
  on, it adds a second function beside some functions of the typed table and
  changes none; which function a rule calls is decided by `typed-rules`. That
  case is [Typed Lowering](#typed-lowering).
- **`action-finish`.** Renames locals and loops and drops facts that no
  later step reads. $\square$

## Lemma 12 (Flow Lowering)

*The functions that `flowlower` makes, run under the contracts of the
operations of the Flow dialect (F), of the runtime that owns their frames and
of the loop of an Operators Rule (L), give the outcome (O) of the rules, lines
and nodes they lower, and a function lowered with Logical counts exactly the
units of the evaluation it lowers. A call of an Operators Rule, which has no
function of its own, gives the outcome and the units of the rule.*

This lemma is the proof of the requirements
[Outcome](../flow-ir/lowering.md#outcome) and
[Compute Units](../flow-ir/lowering.md#compute-units) of the lowering.

*Proof.* The claim is about every function of the table at once, and about the
loop of every Operators Rule: by Lemma 7 each line, each skip, each outlined
node and each rule that is no Operators Rule has a function if it is reached.
The induction is
on the evaluation, which is finite ([Termination](termination.md)): an
evaluation of a node is made of the evaluations of its operands and of the
bodies of the rules it calls, each of them shorter, and inside one function
the cases follow the rows of [Nodes](../flow-ir/lowering.md#nodes). A local
function and a framed function of one node are lowered from the same rows
and differ in where their frame lives, so the cases hold of both. The claim
for a node $e$ lowered at a
failure label $\ell$ is: started in a state $s$, the statements of $e$ run to
their end exactly when $e$ matches in $s$, in the state after the match and
with the value of $e$ in its variable when the function builds it; and they
exit to $\ell$ exactly when $e$ fails, in the state that the failure leaves.
The state is the position, the captures, the environment, the recovered
errors, the insertions, the expectations, the memo and the records, and the
counter of units.

*Terminals* (`Lit`, `ClassNode`, `Any`, `Anchor`, `Succeed`, `FailNode`).
The row of each is one or two operations whose contracts are the meaning of
the terminal: `flow.matchLit` matches the literal and advances, or records
its expectation and fails; a class reads the character, fails with the
expectation of the class when there is none or it is not in the class, and
otherwise advances. An operation that advances counts the position units it
advances over, and one that fails counts nothing, which are the events of a
terminal.

*`Seq`.* The items run in order, each at $\ell$. By induction the sequence
runs to its end exactly when every item matches in turn, and exits at the
first that fails. A sequence does not restore the state when an item fails:
the backtracking point around it does.

*Backtracking points* (`Choice`, `Opt`, the element of a `Repeat`, a
negative `Look`, `Recover`). Before the body runs, the point saves the state
that the body may change and that a failure must undo; when the body fails
it restores it
([Backtracking Points](../flow-ir/lowering.md#backtracking-points)). In a
local function the saved state is the position, the number of recovered
errors where the table recovers, the length of the path of insertions where
the body may insert, the environment where the body binds, and the capture
variables that the body may write. In a framed function it is a mark of the
parser state, which names the same parts. Compared with the state of the
claim, what is not saved is the expectations, the memo, the records and the
units, and these are the parts that the language does not undo on a failure:
expectations of failed alternatives are reported, results stay in the memo,
and units count work done. So after a failed body the state is the one that
the language defines. Given that, each row is the definition of its
expression: a choice tries its alternatives in order and takes the first
that matches; an option matches with nil when its body fails; a negative
lookahead fails when its body matches and restores on both outcomes. A
negative lookahead is silent: its body runs inside the silent depth, so
neither outcome records an expectation, and it keeps no capture and no
binding of its body. An
alternative after one that cannot fail is not lowered, and it is never
tried. A kept guard skips an alternative before it is tried; by Lemma 6 the
skip leaves the state of the failed evaluation.

*Cuts.* Each backtracking point inside a body that cuts has a flag, false
before its body runs; `Cut` sets the flag of the innermost one inside the
innermost lookahead around it, and a point whose body fails with its flag
set fails instead of going on. This is the rule of
[`#cut`](../language/parser-expressions.md#cut): a cut commits the innermost
enclosing choice, option or repetition, and a lookahead bounds it.

*`Repeat`.* The loop runs at most the maximum of iterations; an iteration
matches the element as a backtracking point, adds its value, and ends the
loop when it did not advance; an iteration whose element fails restores and
ends the loop; after the loop the repetition fails below its minimum
([Repetitions](../flow-ir/lowering.md#repetitions)). This is the repetition
of the language, with the rule that an iteration that consumes nothing ends
it. Under Logical each iteration has a `flow.step`, which checks the counter
and counts nothing, since an iteration is no event. A repetition with a
scope gives each element fresh captures, by cleared variables or a new
frame. A projected repetition gathers the projected capture of each element,
as (V) defines. At a site, the operations of the site take the rest of a
walk from a record; that the record gives the outcome of the rest of the
walk, and what the walk then counts, is shown by [Skip Runs](skip-runs.md),
[Run Sites](run-sites.md) and, for a resumed run, [Documents](documents.md).

*`Look`.* A positive lookahead saves the position and what its body may
change of the recovered errors and insertions, enters the silent depth,
matches its body, and returns to the start on both outcomes, keeping the
captures and bindings of its body: a lookahead consumes nothing and reports
no expectation, and its captures stay
([Lookahead](../language/parser-expressions.md#lookahead)).

*`Call`.* `flow.callRule` calls the rule from the level of the call and the
node fails when the call fails. The contract of the operation is the call
protocol of [Evaluations of Rules](../runtime/parsing.md#evaluations-of-rules):
the unit and the key, the lookup, the growth of a leader, the evaluation of
the body by the callee's function, and the store. Let the callee be no
Operators Rule. By Lemma 7 it has a function and the call a route to it, and
the function is the lowering of the callee's body, so by the induction, the
evaluation of the body being shorter than that of the call, the call gives
the outcome of the rule.
A call that the protocol answers without evaluating the body runs no
function and is a leaf of the induction: a call that an entry of the memo
answers, and the call of a leader at the position and level at which it is
growing, which reads the growing result of the growth in progress. That
the growth of a leader, which evaluates the body once for each result,
ends and gives the result of the specification is
[Left-Recursion Growth](left-recursion.md); each of those evaluations of
the body is shorter than the call that grows, and the induction applies to
it. The marks of Lemma 2 choose the operation of the call and not its
outcome.

*A call of an Operators Rule.* The protocol of the call is the same, with the
level of the call, and it evaluates the body by the loop (L). The evaluation
of the body is made of evaluations of the skip and of lines, of actions, and
of nested levels of the same loop, whose own parts are again of these kinds.
By Lemma 7 the skip and every line have a function. Each evaluation of one
that the loop makes is shorter than the evaluation of the body, so by the
induction the function gives its outcome and units in the state in which the
loop runs it; the calls inside a line, those of the rule itself included, are
covered by the same induction. By Lemmas 10 and 11 each action gives its
value, its failure and its units. These are the premises of (L), so the loop
gives the outcome and the units of the body at the level of the call, and the
call gives those of the rule. An evaluation that the loop leaves out by
taking a carry is one that the specification leaves out too: the carry is
part of the evaluation that it defines, and that a carry gives what the
evaluation again would give is [Operator Carries](operator-carries.md).

*`Text`, `Drop`, `Capture`.* The body is matched, without a value for `Text`
and `Drop`. A `Text` has the terminal node of the input matched, and a
capture stores the value of its body, shaped as a capture, in its slot. A
text capture calls the twin and builds the value of the rule from the match,
which (V) defines to be the value of the rule. Where a table holds the slot
of a text capture as a range, an action reads the slot as the text of the
range, which is the text of the node that the slot would hold.

*`Pred`, `BindNode`.* `flow.pred` and `flow.bind` evaluate the action site
with the captures it reads, by the function of Lemmas 10 and 11, and fail
when the predicate is false or the binding fails.

*`Label`.* The label isolates the expectations of its body. When the body
matches it merges them; when it fails, `@diagnostic` merges them renamed and
`@error` records its message at the furthest position they reached, as
[`@error`](../language/attributes.md#error) defines.

*`Recover`, `Missing`.* A recovery is a backtracking point that keeps the
expectations of its failed body, restores, matches the skip expression,
builds the syntax error and appends it; when the skip fails it restores,
merges the expectations and fails. A `Missing` under Inserts matches its
literal, or goes back and makes the insertion, or fails where the parse
makes none; without Inserts it is its literal. These are the steps of
[`#recover`](../language/pragmas.md#recover) and
[`#missing`](../language/pragmas.md#missing), and the events of the error
built are counted by the operations that build it.

*`Stream`.* It is its repetition; in the stream body the loop hands each
element to the callback. That a stream delivers the elements of the batch
parse is [Streaming](streaming.md).

*`Scan`.* The loop reads one character of the class at each iteration and
advances over it, ends recording the expectation where it reads none, and
fails below its minimum: the meaning of the node (Lemma 4).

*The finish of a rule.* After the body, a local function makes the rule's
value by the rule's finish: nil, the value of the action site, the value of
the body, or the scope value with the captures attached, converted last to
the node type of the rule
([Functions](../flow-ir/lowering.md#functions),
[Finish](../core-ir/modules.md#finish)). A framed function returns the value of
the body, and the runtime finishes the rule in the same way, or, with
`rule-ends`, by the end of the rule, which makes the same value and the same
events ([Rule Ends](#rule-ends)).

*Local and framed functions.* The two lower the same node by the same rows
and differ in where the captures are kept, variables or the slots of a
frame, and in how a backtracking point saves them. Both keep one value for
each slot and restore it at the same points, so they give the same outcome.

*Units.* Under Logical every event of Compute Units is counted by the
operation that performs it: a call by `flow.callRule` or by the skip of
Lemma 6, input advanced over by the terminal that advances, a value built by
an action by its composition (Lemma 10), a syntax error by the operation
that builds it, and the events of stored and reused results by the call
protocol. The loop (L) counts the events of its own steps, such as the
values that it builds. By the cases above, the functions perform exactly the
operations of the evaluation they lower, each once for each time the
evaluation makes its step. An operation that the evaluation does not make is
not run, and no statement outside an operation counts. So the count is the
sum of the events of the evaluation. The options Suspend and Deep change
nothing else: a demand of input reads and counts nothing, and a resumable
function runs its statements. $\square$

That `flowlower` makes, for each node, the statements of the node's row is
checked by the Flow verifier and by the tests of [Evidence](#evidence); the
proof is about the rows.

### Routes and Outlined Nodes

*The routes of the plan and the nodes that `outline` chooses decide no
outcome and no unit.*

*Proof.* A route chooses whether a callee runs as a local function, as a
framed function or through the runtime. By Lemma 12 each of these functions
gives the outcome and the units of the callee, so the plan chooses among
equal evaluations.

An outlined node runs as a framed function of its own, which its caller
calls under its current frame, passing whether the node builds its value,
and whose results are the node's value and whether it matched
([Outlined Nodes](../flow-ir/lowering.md#outlined-nodes)). The function is
the lowering of the node as a framed function, so by Lemma 12 it gives the
outcome of the node; it runs in the frame of its caller, so the captures it
reads and writes are those the node reads and writes in place. A node that
cuts, that streams, or, in a local function, that reads or writes a capture
or holds a predicate, a binding or a recovery is never chosen, so no state
that the function cannot reach from its frame is involved. The call of an
outlined node is no call of a rule: it counts nothing, and the function
counts what its node counts. $\square$

### Rule Ends

*With `rule-ends`, every rule, every operand line and every application of an
operator gives the value, the failure and the units that it gives without the
setting.*

This part uses Lemmas 10 and 11 and the rows of Lemma 12, and not its
conclusion. The setting acts on the Node and the recognizer table of a
generated Go parser, traced copies included, and does three things.

- A rule that makes a value and is no Operators Rule has a **rule end**: a
  function that makes the value of the rule after its body matched, from the
  value of the body, the frame of its captures and its range
  ([Functions](../flow-ir/lowering.md#functions)).
- The body of a **text rule**, a rule whose value is the scope value of an
  `#atomic` body without captures, possibly below labels, and which is no
  leader, builds no value, and the end of the rule makes it. The rule is then
  planned as a value-free one is ([Routes](../flow-ir/lowering.md#routes)).
- A line of an Operators Rule may have a **line end**: a function that makes
  the value of an application of the line, or of an operand line.

*Proof.* The general form finishes a rule by tests at run time. It evaluates
the action. If the result is a struct that the action made, the struct takes
the range of the rule; another node is final as it is; and any other value is
boxed in a node with the range of the rule. The other structs that the action
made are dropped. Without an action, the value is the value of the body for a
splice, or the scope value, with the captures attached. The value is converted
last to the node type of the rule. An end makes the same value, with those
tests decided where the Core rule decides them.

- *A struct literal as the action.* The result is a struct that the action
  just made, so the general form gives it the range of the rule, and so does
  the end.
- *A number, a string or a boolean:* a constant, a length, a text, a comparison
  or a logical operator. The result is no node, so both box it with the range.
- *A list or a tuple that the action makes, or any result of an action that
  makes no struct.* The result is no struct that the action made, so the
  general form finds none. It is final as it is or boxed, by the same test of
  the value in both.
- *Any other action.* The end calls the general form for the result.
- *No action.* Whether the scope value is the value of the body, that of its
  one element or a new node, whether captures are attached and which type the
  value is converted to are facts of the shape of the body, its scope and the
  node type of the rule, which the module holds.

An end evaluates the function of the action that the general form evaluates,
with the captures of the same frame. So by Lemmas 10 and 11 the action gives
the same value, fails at the same place, in which case both drop the structs
made, and counts the same units. Finishing a value counts nothing. An end
matches nothing, calls no rule and changes no part of the state but the value.
Where the call of a start rule in a stream builds no value, no end runs, as no
action runs without the setting.

*Text rules.* The value of the rule is the string node of the input that the
`#atomic` matched, converted to the node type of the rule, so it depends only
on the range of the match; tokens that the parse inserted are not in that
input. The `#atomic` matches its body without a value at both settings, so
leaving out its node changes no call, expectation or variant. The labels
around it act on the expectations and not on the value. The node is the last
thing that the body makes, after which only the labels of a match merge their
expectations, and its charge, that of a text of the length of the match, is
made by the end instead, which runs exactly when the body matched. So the
value and the units are the same. A local function of the rule and a framed
one give the same match, since both follow the rows of Lemma 12, and a call
whose body fails returns to the state before it in both.

*Line ends.* The value of an application is that of the action of the line,
over the captures of the line, the operands and the operator, finished with
the range of the application: from the operator for a prefix line and from the
left operand for the others, to the end of the right operand or, for a postfix
line, of the operator; and converted to the node type of the operators ([Value
Actions](../language/operators-rule.md#value-actions)). Without an action it
is the node of the tuple of the operands and the operator. The value of an
operand line is that of its action or, without one, its shaped value with its
captures.

A line has an end only in two cases. In the first its action has a function
that evaluates it in place, and the module decides which of the cases above
its result is; the end then evaluates the same action over the same values
and finishes it by that case. In the second it is an operand line without an
action and without captures whose shaped value is the value of its body; the
end gives that value. Every other line keeps the general form: an application
without an action, an application whose action reads the value of an operator
that is not a text, an operand line without an action that has captures or
whose shaped value is not that of its body, and a line whose action has no
such function or leaves the case to the run time. So the premise of (L) on
actions holds for the lines with an end as for the others. $\square$

An end does not record the struct that is the result of its action. The end of
an operator line also does not build the value of an operator that its action
does not read, nor attach the captures of the operator to it; no other step
reads that value, and building it counts no unit. So the memory count of a
parser with the setting can be lower. That count is specified for each artifact
and is not part of the outcome ([Stated Gaps](#stated-gaps)).

### The Examined Range

*In a table lowered for Documents, run in a Document parse under the
contracts of the operations, each evaluation examines exactly the slots that
the evaluation of the specification examines
([Reuse Model](../runtime/documents.md#reuse-model)).*

The contract that this part assumes of the operations is the one that
(F) assumes for the outcome, read for the input: an operation that reads the
input examines the slots that the terminal, class, anchor or decoding it
stands for examines, and in a Document parse records them with the open call;
a call adds the range of its callee to that of its caller; the loop of an
Operators Rule examines what the functions that it runs examine and the unit
at the position where it passes over a line, and records it likewise (L); and
the operations of resumed runs and of the growth of a leader keep the examined
input as their compositions state, the growth with the exception that the
definition of the examined range makes for a kept result.

*Proof.* By Lemma 12 the functions perform the operations of the evaluation,
each once for each of its steps. So it is enough that every read of the
input in the functions is the read of a step of the evaluation and is made
by an operation that records, and that no step of the evaluation that
examines a slot is replaced by something that does not.

- *Terminals, classes, anchors.* Each is lowered to its operation of the
  rows of Nodes, which reads what the node examines: the character at the
  position for a class and `.`, the bytes or the character of a literal up
  to the first difference, the slot before or at the position for an anchor.
  The one read in place that records nothing is the test of a literal that
  precedes its match. In a table lowered for Documents that test is the
  whole condition of a branch whose other arm is the recording match, which
  a Document parse takes
  ([Documents](../flow-ir/invariants.md#documents)), so a Document parse
  never reads through the test.
- *Guards.* A guard reads the character at the position before the
  alternative. Where the guard passes, the alternative is evaluated and its
  first terminal examines that slot. Where the guard fails and the skip is
  taken, the evaluation would have reached the terminal and failed on the
  same slot, having examined nothing else, since every call on the way fails
  there without another read (Lemma 6). The guard of a class reads the
  character as the class does, and the guard of a literal compares it as
  the literal does, up to the first byte that differs. So the skip examines
  what the evaluation examines, which is what
  [Slots](../runtime/documents.md#reuse-model) requires of a skip. The
  range belongs to the call that holds the choice in both cases: the calls
  on the way, which a skip does not open, would each have recorded that one
  slot, and a Document parse does not take a skip that passes a call whose
  entry it would keep, nor a skip through trivia.
- *Lines passed over.* The loop reads the row of a dispatch table at the first
  line that some row leaves out, and examines the one unit at the position, or
  the end of the input there. The evaluation of that line examines the same
  slot, whether or not the row leaves it out, and the evaluation of a line
  that is passed over examines nothing else ([Operator
  Dispatch](#operator-dispatch)). It makes no call, so the range belongs to
  the call of the Operators Rule in both cases.
- *Scans and runs.* A scan reads one character of its class at each
  iteration and one more where it stops, as the repetition does. A resumed
  element replays the examined input of its record, which is that of its
  evaluation by Lemma 3 of [Documents](documents.md), and an evaluated
  element records its own apart and adds it to the enclosing call.
- *Forms.* The forms of Lemma 13 that read without recording apply only to
  a function that records no examined input, so none is in a table lowered
  for Documents, with two exceptions that a Document parse does not take: the
  test of a literal in place, above, and the arm of `literal-misses`, which
  runs only where `flow.untrackedInPlace` holds, never in a Document parse.
  The others change how a character that was read is tested, not what is
  read.
- *Calls.* By the contract, a call that is evaluated adds the range of its
  body, and a call that an entry answers adds the range that the entry
  records, which is the range of the evaluation that stored it. The body of an
  Operators Rule adds the ranges of the skip and the lines that the loop runs,
  and the unit that it reads for the lines that it passes over. What a carried
  or a returned outcome examined was added when the loop evaluated it, in the
  same call. The end of a rule or of a line reads no input that the parse
  examines: the text of a match is input that the match advanced over.

The steps after the lowering keep the effects and the order of the operations
(Lemmas 13 to 17), though not every call of an operation, so the claim holds of
the functions that are printed. $\square$

This part carries the lowering's share of what the Documents proof takes as
given of a backend: that an entry's recorded range is the examined range of
the specification, on which its Lemma 1 (Locality) and the rule of reuse
rest. The share of the libraries, that each operation records what its
contract says, is (P2) of [The Printing Contract](#the-printing-contract)
and (V2) of [Backend Conformance](backend-conformance.md#the-backends).

## Lemma 13 (Form Passes)

*Each of `terminals`, `guarded-classes`, `class-runs`, `class-tables`,
`inline-literals` and `literal-misses` keeps the input consumed, the
expectations, the values, the calls, the units and the way of ending of each
function.*

*Proof.* The lowering marks regions of a function as forms: a class, a run
of consecutive classes, or a terminal region, a part of a local function
that only matches terminals. A form pass replaces the statements of a form by
other statements for the same form ([Forms](../flow-ir/passes.md#forms)).

- **`class-runs`** matches consecutive classes of a sequence with one
  operation. The classes match exactly when each character in turn is in its
  class. Where one is not, the run records the expectation of that class at
  that position and the positions before it are advanced over, as the
  separate matches would have left them; the backtracking point around the
  sequence then restores the position. Each character advanced over counts
  its units in both forms.
- **`guarded-classes`** tests a class once where a guard on the same class
  has just read the character: the guard passed, so the class contains the
  character, and the match advances without the second test. No expectation
  is lost, because the class does not fail there. This needs the guard to
  be taken wherever it fails: were the alternative evaluated after a guard
  that failed, the class would have to fail there and record its
  expectation. A guarded class is the first terminal of its alternative
  with no call on the way, so its guard is never one that a Document parse
  leaves untaken (Lemma 6), and a table that parses inserting missing tokens
  keeps no guard, so no guard is taken only in the parses that do not
  insert. The nesting limit does not refuse it either, since no call is on
  the way.
- **`terminals`** matches a terminal region as one program of the runtime.
  The program is made from the nodes of the region and reads them in their
  order; its contract is the input consumed, the expectations and the units
  of matching them one by one, the units of input that it advances over
  again after it backtracks included. The pass applies only to a local
  function that is not observed, records no examined input and reads no
  stream.
- **`class-tables`** and **`inline-literals`** change how a membership or a
  literal is tested: by a table of the class, or by comparisons written in
  the function. The test has the same result on every character, and the
  operations that advance and record are kept. A literal compared in place
  is a branch: where `flow.hasLit` finds the literal, `flow.advanceLit` moves
  past it and counts its position units; otherwise the match of the literal
  as the lowering wrote it runs, and records what the literal records.
- **`literal-misses`** changes the second arm of that branch, for a literal
  without U+FFFD whose match, as the lowering wrote it, sets the result of
  `flow.matchLit` and leaves the form by a single exit where it did not
  match. The arm becomes a test of `flow.untrackedInPlace`: where it holds,
  `flow.expect` records the literal's expectation at the position and the
  same exit is taken; otherwise the match runs as before. Where the test
  holds, the parse reads its whole input in place and tracks nothing it
  examines, and there a literal without U+FFFD that `flow.hasLit` does not
  find does not match, and its match only records its expectation
  ([Operations](../flow-ir/operations.md)). An invalid byte decodes to
  U+FFFD, which such a literal does not hold, so comparing bytes and
  comparing characters agree on it. So the arm records the same expectation
  at the same position as the failed match does (inside the silent depth
  neither records one), leaves the position where it was, counts nothing, as a
  terminal that fails counts nothing, and leaves by the same exit. The
  result of the match that is no longer set is a local that the lowering
  shares among terminals and sets right before each test that reads it, so
  nothing after the exit reads it. Where the test does not hold, in a
  Document's, an observed or a stream's parse, the function is the one
  before the pass.

A form pass does not run on a function of a suspended stream, whose reads
demand input one by one. $\square$

## Lemma 14 (Canonicalization and the End of the Flow Stage)

*`canonicalize` and `flow-finish` keep, for every state and arguments, the
results of each function, its calls of operations with their arguments and
order, and its way of ending.*

*Proof.* `canonicalize` applies local patterns until none applies
([Canonicalization](../exec-ir/passes.md#canonicalization)).

- `fold-constants` replaces an operator or a conversion on constants by its
  value, computed as running it computes it; a division or a remainder by
  zero stays, since the Code IR specification makes it unspecified and a
  function must not reach it, and since only calls have effects, an operator
  on constants has no other effect to keep. An operand that is dropped from
  `&&` or `||` is one that running would not evaluate, or a constant, and
  never holds a call.
- `fold-branches` replaces an `If` whose condition is a constant by its Init
  and the branch that the condition selects, removes a loop whose
  condition is the constant false, keeping its Init, and removes the
  condition of a loop whose condition is the constant true, which leaves a
  loop without one. Running does the same.
- `drop-after-exit` removes statements after an `Exit`, `Break`, `Continue`
  or `Return` in the same block, which running never reaches.
- `drop-unused-labels` removes a label that no `Exit` names, and
  `splice-blocks` splices a block without a label and without a local into
  the block that holds it. Neither changes which statements run or in which
  order; a block that declares a local is kept, so no name changes its
  scope.

The Flow stage applies the first three, which keep its invariants. Each
application keeps the claim, and the composition of applications does. The
patterns terminate, since each removes a node of the function.

`flow-finish` splices the blocks of the forms into the statement lists
around them, drops the variables that only replaced forms named, and orders
the variables. Splicing a block that the passes made, which declares no
local of its own, does not change which statements run. This relies on the
form blocks declaring no local, which the forms ensure and `flow-finish` does
not check. A dropped variable is named by no statement, and the order of the
declarations of variables has no effect on running. $\square$

## Lemma 15 (Exec Lowering)

*The function that `execlower` makes runs the operations that the Flow
function runs, as primitives, in the same order with the same arguments.*

*Proof.* By (X) the conversion keeps the blocks, loops, branches, exits,
assignments, conditions, locals and registers of the function, and replaces
each call of a Flow operation by a call of the primitive that stands for it,
one for one, with the same arguments. The primitive has the signature, the
contract, the cost bound and the features of the Flow operation. So a run of
the Exec function is a run of the Flow function with each operation renamed,
and a statement about the Flow function that rests on the contracts of its
operations (Lemmas 12 to 14) holds of the Exec function. The verifier of the
Exec stage rejects a Flow operation that was left, and a function that still
holds forms is not converted. $\square$

## Lemma 16 (Trivia Skips)

*`trivia-skips` gives a function that makes the events of the function
before it.*

*Proof.* The step replaces each call of the primitive of
`flow.triviaSkips` by the primitives that the guard is made of: the test for
a Document's parse and for an inserting one, where the table runs them, the
read of the run and of the character after it, and, where the guard skips,
the events of Lemma 6. The contract of `flow.triviaSkips` is defined as
those steps ([Guards](../flow-ir/lowering.md#guards)), so the replacement is
the contract written out. A traced copy keeps no guard through trivia and
evaluates the alternative. $\square$

## Lemma 17 (Exec Passes and Libraries)

*The passes of the Exec stage and the steps of the libraries keep what a
function does.*

*Proof.* `canonicalize` at the Exec stage is Lemma 14 with all five
patterns.

- **`typed-rules`.** With `typed-lowering` off, and in every table that it does
  not lower, the step returns the table unchanged. It lowers only the typed
  table of a Go parser and its copy for observed parses. It does not lower the
  typed table of the insertion program, nor a table that keeps the values of its
  calls for a later parse or that can suspend; no typed table of a Go parser
  does either. With it on it changes the functions of the typed
  table; that case is [Typed Lowering](#typed-lowering).

- **`ts-merged-records`** makes the end of an expectation record and the
  merge of its expectations one operation of the TypeScript target, whose
  contract is the two operations in order. Nothing runs between the two that
  it merges. The pass applies only where each of the end's two locals is read
  once in the whole function, by the merge itself: the end drops them, so any
  other read would lose its value. Elsewhere the pass keeps the two statements.
- **`ts-tested-inits`** makes an `If` that tests whether its first call
  matched test the result of the call in its condition, so that the condition
  no longer reads the bool local that the call sets. The Init keeps setting
  the local, and the call runs at the same point, once.
- **`go-operators`** gives the library of the Go tables the functions of
  their Operators Rules. With `go-static-operators` off the library has no
  request, and every Operators Rule runs the library's composition of the
  Operators Rule loop, which reads the rule's table through the operations
  on it. On, for each Operators Rule of each table whose lines the plan
  holds, the step requests functions that the builders of the same
  compositions make over the rule's table as constants: the number of slots
  of a line and whether it takes a frame of its own are constants, the loops
  over the operators and over the operand lines are unrolled in their
  declared order, a line runs by a direct call of its function where the
  composition calls it through the table, and the call of the composition
  that skips trivia is left out for a rule without a skip line, where that
  composition returns at once and makes no event. A loop over a constant
  list, unrolled in the list's order, runs the same steps in the same
  order, and the direct call runs the function that the table names; so
  each function does, for its rule, what the composition does with the
  rule's table. That the constants are the values that the table holds is a
  fact of the step's code, which the tests that compare both forms check.

  Two settings change the form of these functions. Neither acts with
  `go-static-operators` off.

  With `returned-operators` on, the levels of an Operators Rule return their
  outcomes in place of a carry, in a rule that has an infix or a postfix
  operator and in which no operand line and no infix part is nullable, counting
  insertion, whether the parser inserts or not. Only a nullable part can match
  without consuming input (A), so the rule meets the condition of
  [Returned Outcomes](operator-carries.md#returned-outcomes), and by Lemma 7 of
  that proof the levels then evaluate what the levels with a carry evaluate, in
  the same states and order, and give the same outcome and units. Every other
  rule keeps the carry.

  With `operator-line-state` on, a function leaves out the saving, the
  restoring and the passing on of a part of the state that nothing it runs,
  a line or the skip, can change. There are four parts: the flag of a cut,
  the variable environment, the recovered errors with the insertions, and
  the captures. The effects of the body of a line say which parts it may
  change ([Attributes and Effects](../core-ir/attributes.md)): that it
  passes a cut, that it binds a variable, or that it, or a rule that it
  calls, recovers an error or inserts a token; and it may change captures
  where it has any, or runs a part of itself in a scope of its own. A call
  restores the flag, the environment and the captures of its caller, so what
  a called rule does to those does not outlast the call. Let a line be
  unable to change one of the parts. Then after the line, matched or failed,
  that part is what it was before, and restoring it to its value before the
  line is the identity; a match that carries it to where the operator is
  applied carries the value that is in place there; and a frame of a line
  without captures holds nothing that anything reads. So the function
  without these steps leaves the same state at every point where a line, an
  action or a caller reads it. The steps count nothing, so the outcome and
  the units are the same.

  In a rule without prefix operators in which the skip or some line cannot
  change one of the parts, the function also leaves out the longest match of
  the empty list of prefix operators. That match tries no line, counts
  nothing and moves no position. Its one effect is to clear the note of the
  loop that a part failed after a cut, and nothing reads the note before it is
  set again, by the longest match of the infix and postfix operators or by the
  outcome that a round takes. So leaving it out changes nothing either.

  Both settings together are covered, as the first decides which rounds
  evaluate and the second what an evaluation saves.

  The step's request names the features of the parser, as for any composition,
  and `specialize` below makes the functions for them.
- **`specialize`** copies a composition with each `Feature` expression
  replaced by the constant true or false of the build, and canonicalizes the
  copy. The copy does what the composition does in a build with those
  features ([Specialization](../exec-ir/passes.md#specialization)), and
  Lemma 14 covers the folding. It runs on the compositions that a
  TypeScript parser uses, on the functions of `go-operators`, and on the Go
  library, whose pipeline is `specialize`, `go-cold-path` and
  `print-libgo`.
- **`go-cold-path`**, in the pipeline of the Go library, splits a function
  into a guard, which returns where the function returns before its first
  effect, and a cold function that runs the rest with the same parameters.
  The pair runs the statements of the function in order. A body that leaves
  to its own label after its guards is refused, since the cold function has no
  label to leave to; the pass reports the refusal and changes nothing.
- **`ts-library`** requests the compositions that the features of the parser
  need, and **`ts-printable`** checks that the printer can print every
  function; neither changes a function. The step reads the printer setting
  `used-features` as a parameter. Off, it requests the
  compositions for every feature. On, it requests them for the features
  that the analysis of the parser finds: those that the rules a start
  rule can enter, in some table, may need. `specialize` then makes the
  copies with each feature left out as the constant false. A copy differs
  from the composition only on the branches of a feature that is false, and
  no function of the parser reaches such a branch when the analysis is
  right. That the analysis finds every feature that the parser uses is a
  fact of its code, not shown here. Its evidence is the comparison of the
  TypeScript parsers with the setting on and off on the same inputs, which
  must give the same results and units, and (P4) lists the setting among
  those that keep (S). $\square$

## Typed Lowering

With `typed-lowering` on, as every profile has it by default, two steps give the
typed table of a Go parser another form. They change neither the insertion
program nor any other table, and where a rule or an action does not meet their
conditions they keep it as it is.

*Let the typed table of a Go parser be built with `typed-lowering` on, and let
the build complete. Under the contracts of the operations, those of this section
included, and of the loop (L), every function of the table gives the outcome and
the units of the function that the table has with the setting off, with the same
events in the same order. The value it gives is the value of that function, in
the form that the table names for it.*

An **event** is here a call of an operation that the outcome, the units, the
examined input or the report of an observed parse depends on: a match, a call of
a rule, a lookup or a store of the memo, a record of an expectation or of an
error, a sized event with its check, a commit point, and the failure of an
action. Two things are not in the outcome and may differ: the memory count,
which the specification defines per artifact ([Stated Gaps](#stated-gaps)), and
with it the point at which a memory limit ends a parse; and where, between two
events, a parse observes that its context was cancelled.

The proof compares the **dynamic** table, built with the setting off, with the
**lowered** one. It defines how a place of one represents a place of the other,
then treats the calls and the stacks, which the build checks, and then each form
that the steps use.

### What the Steps Make

- **`typed-actions`** adds functions to the Action module and changes none. Let
  an action be a struct that its last statement makes, or a capture of a rule,
  with the static type $S$. Its *typed function* is a copy of the function in
  place in which the last constructor is `tval.new`, which gives the struct in a
  register of $S$ with its range, and in which a capture that is read only as
  fields of one static type is read from a register of that type. Its *gathering
  function* is a further copy that takes lists from scratch stacks. It takes
  each field whose type is a list type with a static type of its own, except a
  field that the literal leaves out, whose list is `nil`, and a field after the
  first 64 of the struct; these two and every other field it leaves as they are.
  It exists only if each field that it takes is made by `concat` of captures and
  of `list` of one capture, by a `map` whose results are the elements of a
  captured repetition, or of a captured list as it is; if no action of the
  grammar reads a field of that name; and if the function then only reads
  captures and constants, counts units and makes the struct. The condition on
  the names is on the whole grammar since a list that is made of elements has no
  range of its own, where the list of a captured value keeps the one it had:
  only a read of the field, in this action or in another that gets the struct,
  could show the difference. An action whose value is such a list has a
  gathering function that gives a range in place of a struct.
- **`typed-rules`** rewrites functions of the table. A *typed rule* returns its
  value in a register of its static type; its body ends with an action that has
  a typed function, or passes on a register of a type that its own includes. A
  rule with a frame of its own, a left-recursion leader, a rule without a value
  and a rule whose failure some caller does not test at once are not typed. A
  *list rule* returns a range of a scratch stack. An ordinary parse does not
  memoize it, it is no start rule, and each of its calls gives a list to a rule
  that gathers.

### Representation

A place of the lowered table holds the value $w$ of the same place of the
dynamic table in one of these forms:

- a place of a value of any kind holds $w$;
- a register of a struct type or of a join holds the publication of $w$ ([Typed
  Direct Route](typed-direct.md#the-direct-route), (D2), (D3)), which for a
  struct is the struct that $w$ is;
- a register of offsets holds two positions of the input, or the match cell that
  a memo entry or the match on reader input made, such that the cell of the text
  between the positions, or the match cell, is $w$; a register of a held join
  holds such offsets or the publication of a struct;
- a range holds two heights of the scratch stack of a list type, between which
  the stack has, in order and one for each element of the list $w$, the
  publication of the element by the element type, or for a string node its
  offsets or its cell. Where $w$ is `nil` the range is empty.

Two states **correspond** when the position, the captures that are not lowered,
the environment, the expectations, the recovered errors, the memo and the
records, the counter of units and the kid stack below the elements that the
lowered function leaves out are the same, each place that is read later holds
the value of the same place in one of these forms, and every entry of the memo
and every record holds the same value. What a place holds that nothing reads
later is no part of this.

The operations that take and give these forms are those of the dialect `tval`
([Actions in place](../exec-ir/lowering.md)). Their contracts, which this proof
is given, are these. None counts a unit but `tval.made`, and none matches input,
records an expectation or reads the memo.

| Operation | Contract |
|:--|:--|
| `tval.new` | The struct of the constructor it stands for, with its fields converted as that one converts them, and with the range that that one gives it: from the entry of the rule to the current position, or for an operator of an Operators Rule from the start of its left operand, or of a prefix operator, to the current position, or to the end of a postfix operator |
| `tval.up`, `tval.hold`, `tval.str` | The same value as a value of a join that includes its type, in the form that may hold offsets, and published |
| `tval.box`, `tval.unbox` | The value of any kind that a register stands for, and the reverse; the second stops the program on a value of another type or `nil` |
| `tval.offsets` | The string node that the match between two positions makes, held as offsets, or as its match cell where the input keeps no text |
| `tval.eval` | The value, the units with their checks and the failure of the typed or gathering function of an action |
| `tval.mark`, `tval.push`, `tval.range`, `tval.end`, `tval.cut` | The height of a stack; one more element at its top; the range from a height to the top; the end of a range; the stack without the elements above a height |
| `tval.part`, `tval.len`, `tval.join`, `tval.take` | A range that the caller passes; its length; the range of ranges that follow each other; a new list of their elements, published in order, which is not `nil` when it is empty |
| `tval.made` | One sized event of the given number of units, with its check |

### The Check of the Lowered Table

The pipeline verifies a table after an optional pass, and trusts a required
step. For this step that would leave open what a mistake cannot show by itself:
a range read after its elements were dropped gives elements of another list. So
`typed-rules` ends with a check of the table it made, in every build, and a
table that fails it stops the build. The check is the verifier of the Exec
stage, with the typing rules of every operation, and the comparison of each call
with the function that it runs. Of the steps that run after `typed-rules`, only
`canonicalize` changes the functions of a Go table, and it keeps their calls of
operations with the arguments and the order (Lemmas 14 and 17). So the proof may
use, of every table of a completed build, what the check establishes.

*In a table that passes the check,*

1. *every operation takes its operands from registers of the types and the
   forms that it requires and gives its result to one of the type and the form
   that it gives; each call of a typed or gathering function names an action that
   has one, and gives its captures and takes its value in the types of that
   function, its ranges list by list in the order in which the function takes
   them; each call of a rule takes its value in the type and the form, a
   published value, offsets or a range, in which the called rule returns it;*
2. *in every run of a function, a range or a height that the function reads is
   on its stack with the elements it had when it was made; the ranges that a
   gathering function takes for one list follow each other; and when the
   function ends, each scratch stack has the elements it had at the entry, and
   above them nothing but the elements of the range that the function returns,
   if it returns one.*

*Proof.* Part 1 is what the check compares, in two halves that meet at what a
call names. A call names the types of its captures, the lists of its ranges and
the type of its value. The typing rules compare these names with the types of
the registers that the call reads and writes, and a type of a register says its
form. The comparison of the calls takes the names to the function: the types in
which a typed or gathering function reads its captures, its lists and the type
of its value, and for a rule the type of the register in which the called
function returns its value, form included. For an Operators Rule, which has no
function of its own, the check compares with the first operand line; that every
other line returns the same form is a condition under which the step types the
rule.

The check does not follow the statements of the typed and gathering functions
themselves. That they read a capture in the type that they name follows from the
operation that reads it, which names the type; that they make the value of the
action is the next subsection.

Part 2 is by induction on the evaluation, so it holds of the calls that the
function makes. The check follows the statements of the function with an *order*
for each stack that the function uses: a numbering of the height at the entry,
the height of the top, and the start and the end of each mark and range that a
local holds. The claim is that at every point of every run:

- (a) a smaller number is a height at most as high, and equal numbers are equal
  heights; the entry has the lowest and the top the highest;
- (b) since a height of the order was taken, the stack was never cut below it,
  so the elements below the end of a range of the order are those it had when
  the range was made;
- (c) the elements below the entry are those of the entry.

At the entry both heights are equal and no local is in the order. Each statement
keeps the claim:

- *A mark* gets the number of the top, and a range the number of its start and
  that of the top, which are their heights. A local that is assigned anything
  else leaves the order.
- *A push* raises the top alone. The check gives it a number above every other,
  which (a) allows.
- *A cut* to a height $n$ of the order takes every height numbered above $n$ out
  and gives the top the number of $n$. A height that stays is at most $n$, so
  the stack was not cut below it, and since $n$ is not below the entry, (c)
  holds.
- *A call of a rule* leaves, by the induction, each stack as it was, and above
  it the elements of the range that it returns where it succeeds. The check adds
  the range between the old top and the new one on the branch of success. On
  the branch of failure it only takes the local of the range out of the order.
  It rejects a call of a list rule in
  any other form than one that branches on the failure at once. A call whose
  value is not a range changes no stack, whatever the called function does
  inside.
- *Two ways that meet* keep a height only if both have it, two numbers in the
  order that both give, and two equal only if both have them equal. So (a) to
  (c) hold whichever way the run took. The state at the head of a loop is the
  meeting of its entry and of every way around it: the check repeats until
  nothing changes, which ends because each round takes out a height or an
  equality, and it takes the errors of the last round, whose state every round
  of a run satisfies.

A read of a mark or a range that is not in the order is an error of the check,
so by (b) each that the function reads has its elements. For the parts of one list the
check requires the end of each to have the number of the start of the next. Two
lists of one type may lie on the stack in any order, with other elements between
them, since each is made of its own range. At every end of the function, where it succeeds and where it fails, it
requires the top to have the number of the entry or, for a range that is
returned, its start that of the entry and its end that of the top. With (c) this
is the last claim.

Only the operations of the table above write a scratch stack. The functions that
the check does not follow use none themselves: those that mention no mark,
range, push or list rule, and the loop of an Operators Rule, which calls
functions of the table and moves their values. A function with a protected body
or a `Return` that uses a stack is rejected. An operation that ends the parse,
such as the failure of an action or a limit, leaves the stacks as they are;
nothing reads them afterwards, and the storage is emptied before another parse
takes it. $\square$

Heights are numbers and not addresses, so a stack that moves as it grows changes
no range.

### Typed Actions

*The typed function of an action gives the value, the failure and the units of
the function in place. So does its gathering function, over ranges that
represent the captures they stand for; the sized events are the same, in the
same order, each with its check at the same place.*

*Proof.* The typed function has the statements of the function in place. Its
last constructor makes the same struct, and sets its range. In a rule this is
the range of the rule's body, which the end of the rule gives a struct that the
action makes and returns directly (S2 of [Typed Direct
Route](typed-direct.md#definitions-from-the-specification)); in an Operators
Rule it is the range of the application, which the loop passes to the
constructor as it passes it to the action in place. A capture read from
a register gives the field what the conversion of the capture's value gives it,
since a register holds the publication by its type.

The gathering function leaves out statements of three kinds, and changes one.

- *The storage of a list*: taking a mark of the kid stack, gathering the
  elements above it, and the list value of them. These count nothing, and only
  the field or the result reads the list, which takes the elements from the
  ranges in the same order.
- *The reads of a captured list*: each operand of `concat` and the argument of
  `map` are read by operations that push or return their elements, and
  `$x.Value` by the read of a member. Each can fail, and the branch that raises
  the failure goes with it. None of them fails here. `typed-rules` calls the
  gathering function only where each captured list is the list of a repetition
  or the value of a list rule, or `nil` where no such value was assigned ([Lists
  on Scratch Stacks](#lists-on-scratch-stacks)). By the theorem of [Type
  Soundness](type-soundness.md#theorem-type-soundness) the value of a list rule
  is of its type, a list or a node of one. The operations of `concat` and `map`
  take `nil`, the elements of a list and of a node of one, and fail only for
  another kind of value. The push of a single element takes every value, and
  fails only for a function, which is not a value (T7 of that proof). The read
  of `.Value` takes a node; its receiver is never `nil` (T7), and where a field
  or `.Value` takes the captured list as it is, a capture that may be `nil`
  keeps the rule from gathering. This agrees with the table of [Run-Time
  Errors](type-soundness.md#run-time-errors), in which these operations fail
  only for an operand of type `unknown`.

  The range and the operand also have the same elements. `nil` has none, and its
  range is empty. An error value has none either as an operand of `concat` or
  `map` (M7), but the case does not arise: a capture that a recovery may assign
  is given by something other than a repetition or a list rule, which keeps the
  rule from gathering. An element that may be `nil` or an error value is pushed
  by the conversion by which the list converts its elements, so it has the same
  form in both.
- *The sized events* stay, each in its place. The event of a list that is not
  built counts a fixed number for each element of an operand, and takes the
  length of the range in place of that of the operand. The event of the elements
  that were gathered counts as many as the kid stack held above the mark, and
  takes the sum of the lengths of the parts, where a single element is one. The
  event of a list that `map` makes counts twice its length, in one event, and so
  does the one that replaces it. By the representation the lengths are equal, so
  the sizes are.

*The order of the events.* Equal totals would not be enough: a parse stops at
the first check that finds the count above the limit, and the outcome names what
happened before it. In both forms a sized event adds its whole size at once and
then checks once. Neither form splits the event of a list into chunks with
checks between them: the conversion and the copy of the elements, which an
implementation may do in chunks, come after the event and count nothing. The
steps keep the events in their statements and the statements in their order, so
the sequence of sizes is the same; the event that a function with a range as its
value makes for its list is its last statement, where the function in place
makes it. So each check compares the same sum, and the first that exceeds a
limit is the same event in both. An action calls no rule and matches nothing, so
there is no other event between.

The evaluation *without a context* is left out of the rule when the typed
function reads none: opening the context, naming the position for errors,
finishing the value and dropping the structs made. Such a function reads
captures and constants, makes one struct and counts units, so it raises no
failure that would name a position; the struct has its range from its
constructor, and the finish of a value that an action passes on does nothing to
a struct; and the constructor does not record the struct among those to drop.
$\square$

### Typed Registers

*The rewriting of the locals, calls and ends of the functions keeps the
correspondence and the events.*

*Proof.* A local becomes a register of a static type $S$ only if every
assignment to it is the value of a typed rule, the match of a terminal, of a
class or of an `#atomic` expression, which is of the plain string node type, a
copy of such a register, or `nil`; if the types of all of them are $S$ or, in a
rule whose type includes them, the type of the rule; and if every read of it
lies, on every way from the entry, after an assignment of a value. The value of
a call that fails counts as no assignment, and an assignment of `nil` takes the
one before it away. Two more conditions are on the forms that hold offsets. A
local becomes a register of offsets, or of a held join, only if its one read
stores the value, the values of the parser have ranges, and the function can
reach no commit point ([String Nodes as
Offsets](#string-nodes-as-offsets)). And a local of the plain string node type
that a place of a value of any kind copies becomes none: a match makes a cell
that is not yet marked as held, where the box of a register gives one that is.
So:

- *Each assignment stores the representation.* By the induction the called rule
  returns the representation of its value, by part 1 of the check in the form
  that the call takes. The match of a terminal, a class or an `#atomic`
  expression becomes `tval.offsets` of the same two positions, which is the
  representation by String Nodes as Offsets. A move between two forms is one of
  the operations above, which keep the value. By the theorem of [Type
  Soundness](type-soundness.md#theorem-type-soundness) the value has the type of
  the rule, which as a struct type, a string node type or a join of them admits
  neither `nil` nor an error value. A table that inserts tokens, whose values
  may be a `missing` value, is not lowered.
- *No read sees what is left out.* An assignment of `nil` to a register is
  removed. No read follows it without an assignment between. A body also saves a
  capture before an alternative and restores it where the alternative fails.
  Where no statement before the save has assigned the capture, and no loop holds
  the save, the save reads `nil`, and the step writes it as `nil`. Any other
  save is an ordinary copy.
- *A call that fails.* Where a call fails, the dynamic function assigns `nil` to
  the place of its value. A register is not read there, as above: the failed
  call counts as no assignment. A place of a value of any kind takes the value
  of a typed rule through a register of that rule's type, which is boxed after
  the call matched, so a failed call would leave in the place what it held
  before. The step therefore follows every way from the failure of such a call,
  and where one reaches a read of the place before an assignment of it, the step
  assigns `nil` to the place on the failing way. Where none does, the place is
  not read and the two states correspond. A place of a range that a failed call
  was to assign is not read either: the call takes it out of the order of the
  check, in which such a read is an error.
- *Each read gives the value.* A read by an operation that takes a value of any
  kind becomes `tval.box`, which gives the value of the dynamic place; a read by
  a typed function or a move takes the register. The cell that a box makes of
  offsets is one that no other place holds and that is marked as held, so no
  rule writes a name to it (D7 of Typed Direct Route), as it writes none to the
  cell of a rule's value in the dynamic table.
- *A box back.* `tval.unbox` is written in the three places that [Typed Direct
  Route](typed-direct.md#lemma-4-evaluation-preserves-the-representation) lists
  under *Back into a static register*: the answer of a memo entry, a capture of
  any kind that a typed function reads, and the value of an operand line that
  passes it on. That it succeeds is shown there.

The rewriting inserts only operations of `tval`, which are no events, and
removes assignments of `nil`. The calls and every other statement stay in their
order. The steps type each rule by itself: a rule that stays dynamic returns a
value of any kind, and its callers take it so. Nothing above uses which rules
are typed, so the claim holds for every choice of them, as when single rules are
left out for a diagnosis. $\square$

### Lists on Scratch Stacks

*A rule that gathers passes its action ranges that represent the captured lists,
and leaves the events of its body as they were.*

*Proof.* By part 2 of the check a range that is read holds the elements that it
had when it was made, so it is enough that it is made of the right ones. The
step makes a part of a list in three ways.

- *A single element.* The capture has one assignment, at the top level of the
  body. The element is pushed there, or after the body, just before the action,
  where no repetition or captured list of its own list follows it. The range is
  taken around this one push. The capture is read only by the action, so pushing
  its value later pushes the same value.
- *A repetition.* The dynamic function takes the height of the kid stack, pushes
  each element after the iteration that matched it, drops the elements where the
  repetition fails, and makes the list of those above the height. The lowered
  function takes a mark at the first place, pushes the same value at each push,
  cuts to the mark at each drop, and takes the range at the last. The step
  requires that no other statement between these reads or changes the kid stack,
  leaves out a skipped text or adds an error value, and that the statements of
  two parts of one list type that go on the stack in the body do not overlap. So
  the pushes between the mark and the range are those of this repetition, and
  the calls between them leave the stack as it was (part 2 of the check). The
  elements and their order are those of the dynamic list.
- *The value of a list rule.* The capture, and each local it is copied from,
  takes only values of calls of list rules of its type, copies of each other and
  `nil`. Each such local becomes a range: a call gives the range of the list
  that the rule would return, by the induction; a copy keeps it; and `nil`, or a
  local that nothing assigned, is the empty range at a mark taken before the
  first call. Where an alternative failed after its call, the restored local
  gets its range from before, and the stack is cut to the end of that range.

Every way that leaves the rule after its first push cuts each stack to the
height before it, and the end of a rule that returns no range does the same
after the action. That these cuts are there, and that the ranges that an action
takes for one list follow each other, is part 2 of the check. So is that a
failure inside an alternative, a lookahead, a recovery or a step of a growth
leaves nothing: each is a call, or a way, of a function that the check followed.
A range enters no memo entry, no record and no result of a growth, since the
parses that run the typed table do not memoize a list rule, and it is not a
leader.

An assignment is left out with the list only if nothing reads its place and its
value only takes storage: a list or a stack height, never a match, a call of a
rule or a sized event. So the events of the body stay. $\square$

### String Nodes as Offsets

*A register of offsets gives, where a node or a cell is made of it, the node or
the cell of the match.*

*Proof.* The offsets are the two positions of which the dynamic function makes
the cell, taken at the same place: the one at which the body or the terminal was
entered and the one where its match ended. The cell of the dynamic table has the
text between them, the range of them and the name of the node type. The text of
a position pair of the input does not change, and the range is the same function
of the two positions wherever it is computed. So it is enough that the input
still has the text when it is read:

- a string input is there for the whole parse;
- on reader input, where the window may move on, the register holds the match
  cell with its copy of the text from the match on;
- in a parse that commits input, a function that may reach a commit point, by a
  commit of its own or in a rule that it calls, holds no offsets in its locals.
  Its values stay cells. For an Operators Rule this is required of each of its
  lines and its skip. The step has no such condition on the elements of a
  scratch stack, and needs none: no table of a generated Go parser is lowered
  with commit points. A table that had them would need the condition there too.

A captured literal is held so only if it matches the input unit by unit, so its
text is the text between the offsets. A literal with U+FFFD, which also matches
an invalid byte sequence, keeps the cell of the dynamic table.

A place holds offsets only if its one read makes one value each time it runs,
and no loop has the read without the assignments. So a node is made at most once
for a match, and a hit of a memo entry hands out one cell, as in the dynamic
table. Which parts of a result are one pointer is not specified, and this is not
needed for the claim. $\square$

### Operators Rules in Registers

*An Operators Rule whose loop holds its operands in registers of the static type
of the rule gives the outcome, the units and the value of the rule.*

*Proof.* The step types an Operators Rule only if each operand line is a
function that returns its value in the type of the rule, and each operator line
has an action with a typed function that reads the operands and the operator and
nothing else, neither a capture of the line nor the context. So an application
cannot fail, and its units are those of the function (Typed Actions).

By the property *Operands* of (L) the loop uses an operand only by moving it to
one application or to the result, and reads of it only where its range starts.
So the loop over registers makes the selections, the admissions, the calls of
lines and the applications of the loop over values of any kind, in the same
order, and each register holds the representation of the same operand. The loop
of the [compositions](../exec-ir/compositions.md#operators-rules) has the
property in each of its ways:

- *Operand.* The value and the start that the line returns become the left
  operand of the level and its start.
- *Prefix.* The level below returns the operand, which goes to the application
  at once, with the position of the operator as the start.
- *Infix and postfix.* The left operand and its start stay in the locals of the
  level while the operator and the right operand are parsed. The application
  takes them and its result and start replace them. A postfix application and a
  prefix one pass an empty register for the operand that they lack, which their
  actions have no name for.
- *A right operand that fails* leaves the left operand, which then is the value
  of the level.
- *Carried operators.* A carry, and an outcome that a level returns, has the
  match of an operator with its range and its frame, and never an operand. A
  level that takes one applies the operator to the operand in its own register.
- *Re-entry.* A nested level, and a call of the same rule inside a line, run the
  loop with locals of their own, and the call clears or sets aside the carry of
  the caller and restores it. So the registers of the caller are untouched.

The start that the loop carries is the start of the range of the left operand by
*Operators Rules* in Lemma 4 of Typed Direct Route, so the structs have the
ranges of the dynamic table. The rule's calls that are not from a binding level
go through the memo as below, and the step does not type a memoized rule that is
called from one. A parser with `spanless-values` or with observability keeps the
form of the library. $\square$

### The Boundary

*Where the lowered functions meet the memo, the other functions and the entry
point, they give and take the values of the dynamic table.*

*Proof.* A memoized typed rule looks its entry up before its body runs and
stores after it, with the key, the position, the end, the expectations and the
errors of the dynamic table, by the same two operations. It stores the boxed
value; for offsets, this is the match cell. A lookup answers only with an entry
of the same rule, level, variables and position: whatever the form of the memo,
the order in which it searches or the hash that it uses, it compares the whole
key before it answers. So the entry was stored by an evaluation of this rule,
and its value is a boxed value of the type of the rule, which the caller takes
back (*A box back*). An implementation that stores an entry without an
intermediate record, or declines to and stores it in the general way, stores the
same fields and so is covered. A failed entry has no value, and none is taken.

A function that is not lowered, and an entry point, call a typed rule through a
function that boxes the value of a match and reports a failure as one. $\square$

### Observed Parses and Documents

The table of an observed parse, which traces and profiles, is lowered by the
same step from its own functions, which have the operations that report. These
report the rule, the position, the outcome, the examined input and the reuse of
a call, and no value. The events are the same in the same order, so the trace,
the profile counts and the examined input are. The statement on [examined
ranges](#the-examined-range) holds of this table as of the dynamic one, since
each read of the input is kept. This compares the two tables; what the reports
must be is not treated in this proof. An Operators Rule of such a parser is not
typed, as above.

A Document parses with the Node table, and returns views of its nodes. So the
steps change nothing in what a Document does. A parser that is generated with
Documents still has a typed table for the parses that are no Document's, and it
is lowered like any other: it keeps no runs and no values for a later parse.
Streams deliver from the Node table as well.

### Proof of the Claim

By induction on the evaluation of the dynamic table. Start the two functions of
a rule or a line in states that correspond. Each statement of the dynamic
function is kept, replaced by one that gives the same value in another form, or
left out without an event, by the subsections above; the evaluation of a called
rule is shorter and gives the same outcome by the induction. So the lowered
function matches or fails as the dynamic one, with the same events in the same
order, and the states correspond at its end. $\square$

### The Properties of Typed Direct Route

Let the parser with the setting off have the properties (D1) to (D9) of [Typed
Direct Route](typed-direct.md#the-direct-route). Then the parser with the
setting on has them too. (D1) is the claim above. (D2) is the representation,
with Typed Registers for what a register receives and when it is read. (D3) to
(D6) are kept, since the constructors, the reads and the entry point give the
same values. For (D7), a register and a range are never written through: a
struct gets its range when it is made, and a cell that is made of offsets is
held by nothing else. (D8) is part 2 of the check. (D9) is unchanged. So the
theorem of that proof holds of it.

What remains given is in [What the Proof Does Not
Show](#what-the-proof-does-not-show).

## Theorem 2 (Code IR)

*Let a grammar pass the checker, and let a table be built with any combination
of the settings of the steps above. Let the build complete. Then the functions
of the table at the Flow stage, and at the Exec stage for a generated parser,
run under the contracts of their operations and of the loop of an Operators Rule
(L) and given the hypothesis of Lemma 1 (item 4), give for every start rule and
input the outcome that the specification defines; and a table that counts units
counts the total of [Compute Units](../runtime/parsing.md#compute-units).*

The implementation does not meet the hypothesis today: a Document does not
resume a value-free repetition of one character outside a stream, against
item 4 of Lemma 1, so its parses can count more units ([What the Proof Does
Not Show](#what-the-proof-does-not-show)).

*Proof.* By Theorem 1 the Core module of the table denotes the program. The
decisions of `dispatch`, `outline`, `rule-ends`, `reader-commits`, `plan` and
`resumable` choose among evaluations with the same outcome and units (Lemmas
6 to 9, [Routes and Outlined Nodes](#routes-and-outlined-nodes) and [Rule
Ends](#rule-ends)), for a string parse and for a reader parse given Reader
Input. The Action module gives the value, the failure and the units of each
action site (Lemmas 10 and 11). By Lemma 12 the lowered functions, and for an
Operators Rule the loop that runs those of its skip and its lines, give the
outcome and the units of the Core module under those decisions. Each later
step keeps, for each function, its results, the effects and the units of its
operations and its way of ending (Lemmas 13 to 17), though not the calls of
operations themselves, which a form or a rewrite may replace by others of the
same effect; the outcome and the units of a function are determined by these,
given the contracts of the operations. Each setting turns one step, or one
part of a step, on or off, and each lemma holds at both values.
`typed-lowering` acts in two steps at once: off, both are the identity, and on,
[Typed Lowering](#typed-lowering) compares the table that both make with the one
that is built without them, value by value in the form of the place. The steps
are composed in a fixed order, so the theorem holds for every combination.

The total of each backend is the total of the specification: Theorem 2 gives
it for the bytecode machines and the generated parsers with limit controls,
given the contracts and the hypothesis, and
[Backend Conformance](backend-conformance.md) requires it of the closure
backend, which leaves the pipeline at Core IR. That the backends as
implemented meet their contracts is not part of this theorem, and the
evidence for it has stated gaps there. $\square$

## The Printing Contract

The last step of each generated parser writes source text of Go or
TypeScript from the functions of the Exec stage and the specialized
compositions. What the text does is defined by the host language, which
these specifications do not formalize, so the step is not proved. It is
bound by the following contract, which restates
[Printing](../exec-ir/printing.md) and
[Generated Parsers](../runtime/generated-parsers.md) as what a proof would
have to show.

- **(P1) Structure.** The printed code of a function runs the statements of
  the function, in their order, with the meaning that
  [Functions](../code-ir/functions.md) gives them. A printer adds no call of
  an operation and no decision of the parse.
- **(P2) Operations.** The code that a target prints for a call of a
  primitive, and the library function that it calls for an operation,
  satisfy the contract of the operation: the state read and written, the
  results, whether it ends the parse, and the events it counts. The code
  that runs the body of an Operators Rule satisfies the contract (L).
- **(P3) Suspension.** A function marked resumable (Lemma 9) that suspends
  is resumed in the state in which it suspended, and runs the statements
  that remain.
- **(P4) Printer, storage and table settings.** The settings that a printer
  reads (`method-sharing`, `literal-sharing`, `ts-literal-sharing`,
  `used-features`, `typed-object-slabs`, `typed-list-slabs`,
  `typed-output-bootstrap`, `typed-chunk-growth`, `direct-reads`,
  `lazy-input-count`, `sparse-memo`, `ts-guarded-lengths`,
  `ts-shared-empty-fields`, `ts-frame-reuse`, `ts-pop-shrinks`,
  `ts-deep-calls`, `ts-owned-conversion`, `ts-packed-failures`,
  `ts-settled-limit`, `ts-growth-in-place`, `ts-lazy-fields`,
  `ts-carry-fields`) change how the code is arranged and how values and
  entries are stored, and nothing that (S) lists. `typed-direct-rules`
  chooses which rules of a typed Go parser build their typed values while
  they parse; [Typed Direct Route](typed-direct.md) shows that the values
  are the same. `spanless-values` is the one setting that changes the
  output: it removes the positions from typed values, as its definition
  states, and changes no other result.

  `go-fast-tier`, an experiment, adds a second printing of the functions of
  the recognizer, of the rules that build nodes and of the typed rules to a
  Go parser, the fast tier, which leaves out and joins statements, so (P1)
  does not hold of it. It runs first in a batch `Recognize`, `Parse` or
  `ParseValue` of a string, and never under a finite memory limit. Its
  contract is the following. It completes only a parse that succeeds, with
  the outcome and the units of the first printing; the outcome of `Parse`
  includes the value with its ranges and captures, and that of `ParseValue`
  the typed value. An error of the compute limit, the nesting limit or the
  context may end the parse in it. The decision of the compute limit and of
  the nesting limit is that of the first printing; the units that an error of
  the compute limit reports as used may differ within the overshoot of the
  checks. In any other case, an action or a conversion that fails included,
  it ends without a result, and the first printing parses the input from its
  start. An action may therefore be evaluated in both printings.
- **(P5) Limits.** A parser generated with limit controls checks the compute
  limit, the memory limit and the context as
  [Checks and Interruptions](../runtime/parsing.md#checks-and-interruptions)
  defines; a parser generated without them counts no units and rejects the
  options that need them; both enforce the nesting limit and the input
  limit.

Given (P1) to (P3), Theorem 2 holds of the printed parser: the contract
carries the theorem from the functions to the text.

### Evidence

The tests of the repository check the contracts above by comparing the
generated parsers with the engine. They are evidence, not proof.

### Stated Gaps

- (P3) is tested through the results of streams and of deep nestings, not
  as a property of each resumable function.
- The tests compare results on a corpus and on generated cases. They do not
  cover every grammar, and a difference that no input of the corpus shows
  is not found.
- The memory count of a generated parser is specified per artifact and is
  compared with no other backend.
- For Lemma 6 at the nesting limit, the tests run a fixed list of grammars,
  with guards whose skips pass calls of memoized rules and of rules that are
  not, at a few limits each. They do not generate grammars for it.

## What the Proof Does Not Show

- **The code of the steps.** Each lemma is about the step as the
  specification of its stage defines it: the nodes of
  [Core IR](../core-ir/README.md), the rows of
  [Lowering From Core IR](../flow-ir/lowering.md), the patterns of
  [Passes](../exec-ir/passes.md). That the compiler's code of a step does
  what the definition says is checked by the verifiers of the stages, which
  run after the steps, and by the tests of [Evidence](#evidence); it is not
  proved.
- **The checker's facts.** Lemma 1 takes the twins, the projections, the
  memoized rules, the leaders and the cycles from the checker. The
  definitions are sound ([Termination](termination.md),
  [Type Soundness](type-soundness.md)); that the checker computes them is
  its conformance.
- **The operations.** Part 2 is given the contracts of the operations of the
  Flow and Exec dialects. That the runtime of a backend implements them is
  (P2) for a generated parser and
  [Backend Conformance](backend-conformance.md) for the engine.
- **The loop of an Operators Rule.** That the loop selects, admits, backtracks
  and builds as the language chapter defines is the contract (L), which Lemma
  12 and Theorem 2 are given. The loop is a composition of the Exec stage, and
  its statements are not proved against the chapter. That its carries and its
  returned outcomes keep the outcome is proved in
  [Operator Carries](operator-carries.md).
- **The constants and the judgements of `go-operators`.** That each constant
  that the library takes from a table is the value the table holds, and that
  the step applies `returned-operators` and `operator-line-state` only to the
  rules and lines that meet the conditions of Lemma 17, are facts of the
  step's code. They are not proved; the tests that compare the forms check
  them.
- **The completeness of `used-features`.** The analysis that finds the features
  a parser needs is not proved complete. A feature that it misses would be left
  out of the copies that `specialize` makes, so the claim of Lemma 17 for such
  a parser is not shown.
- **Typed lowering.** [Typed Lowering](#typed-lowering) is given the contracts
  of the operations on static registers, offsets and scratch stacks, and the
  property *Operands* of the loop (L). What the code of the two steps does is not
  proved, as for the other steps, with one exception: that the operations of a
  lowered table take registers of the types and the forms that they require, that
  its calls fit the functions they run, and that its scratch stacks are used as
  the proof needs, is checked in every build, and the proof shows that the check
  suffices. It does not show that a build passes the check, that is, that no
  grammar makes the generator stop, nor that the memory count stays the same.
- **The fast tier of a Go parser.** With the experiment `go-fast-tier` on, that
  the second printing meets its contract in (P4) is not proved. The tests
  compare its outcomes, values, units and limit decisions with those of the
  first printing.
- **Printing, bytecode and closures.** The steps `print-go`, `print-ts`,
  `print-libgo`, `print-ts-lib`, `vmlower` and `closure-core` are contracts
  with evidence, here and in Backend Conformance.
- **Reader parses.** Lemma 8 rests on the theorem of
  [Reader Input](reader-input.md), which is open.
- **Which repetitions a Document resumes.** Lemma 1 takes the numbering of
  the resumed repetitions as a hypothesis. The implementation does not meet it
  for a value-free repetition of one character outside a stream, so the units
  of a Document parse that reaches one can exceed those of the specification.
- **Grammars that the build refuses.** Lemma 7 is about a table that the
  build completes. That the build completes for every grammar that the checker
  accepts is not shown.
- **Examined ranges outside Documents.** The outcome (O) does not include
  the range of input that an evaluation examines.
  [The Examined Range](#the-examined-range) shows it for a table lowered for
  Documents, given the contracts of the operations. The reports of an
  observed parse, which the traced copies of the functions make, are not
  treated.
- **Size and Work.** The requirements
  [Size](../flow-ir/lowering.md#size) and
  [Work](../flow-ir/lowering.md#work) of the lowering are bounds on the
  functions, not on what they return. They are not proved here.

## Summary

| Statement | Result | Status |
|:--|:--|:--|
| The elaborated module denotes the program | Lemma 1 | Proved; the units of Document parses given which repetitions resume (item 4) |
| The four build settings keep the outcome and the units | Lemma 2 | Proved |
| `guards`, `scans`, `trivia-guards` preserve the module | Lemmas 3, 4, 5 | Proved |
| `operator-dispatch` preserves the module and the slots that a longest match examines | Operator Dispatch | Proved |
| The Core module denotes the program at every setting | Theorem 1 | Proved; the units of Document parses given the hypothesis of Lemma 1, item 4 |
| A kept guard skips only where the skip is the evaluation | Lemma 6 | Proved given the contracts of `flow.skippedCalls` and `flow.triviaSkips` |
| Every function that a completed table calls is in the table | Lemma 7 | Proved |
| `rule-ends` keeps the values, the failures and the units of rules and lines | Rule Ends | Proved given the contracts of the operations |
| Outlining, routes, commit points and resumable functions decide no outcome | Routes and Outlined Nodes, Lemmas 8, 9 | Proved; reader parses given Reader Input |
| Action sites have the value, failure and units of their expressions | Lemmas 10, 11 | Proved given the values of the compositions |
| The lowered functions give the outcome and the units | Lemma 12 | Proved given the contracts of the operations and of the loop of an Operators Rule (L) |
| In a Document parse the functions examine the slots of the evaluation | Lemma 12, The Examined Range | Proved given the contracts of the operations and (L) |
| The passes of the Flow and Exec stages keep what a function does | Lemmas 13 to 17 | Proved given the contracts of the operations; not proved: the constants and the judgements of `go-operators` and the completeness of `used-features` |
| `returned-operators` and `operator-line-state` keep the outcome and the units of an Operators Rule | Lemma 17, Lemma 7 of Operator Carries | Proved given (L) of the form with a carry, for the rules and lines that meet the conditions |
| `typed-actions` and `typed-rules` with `typed-lowering` on keep the outcome, the units and the order of the events | Typed Lowering | Proved given the contracts of the operations and (L), for every table that completes the build |
| A lowered table that passes its check has calls that fit their functions, reads each range with its elements and leaves each scratch stack as it was | The Check of the Lowered Table | Proved |
| The functions of a table give the outcome and the total of the specification | Theorem 2 | Proved given the contracts of the operations and of the loop (L), and the hypothesis of Lemma 1, item 4 |
| The printed parser does what its functions do | The Printing Contract | Stated, with evidence and gaps |
