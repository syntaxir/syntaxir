# Grammar Laws

Arata Furukawa · Last revised 2026-12-13

**Status:** Draft. The laws are proved as stated. The
[Normalization](#normalization) is not confluent, so its normal form is defined
by a fixed strategy. The condition of its [cost
view](../runtime/parsing.md#cost-view), that the written grammar costs at most
a constant factor more than the view, is proved in [Cost View](cost-view.md);
the values that actions build from a value that the view reshapes, and their
run-time errors, are covered by Lemma 18 of [Linear Cost](linear-cost.md).

This document states the equivalences ("laws") that hold between Rule
Expressions of SyntaxIR grammars, such as `X* X*` and `X*`, and a rewrite
system that normalizes expressions with them. Each law says exactly which
parts of an evaluation it preserves: whether the expression matches and where
it ends, its value, the expectations of a syntax error, and the cost. A law
about matching alone can be wrong about values or messages, and an analysis or
an optimizer must use the strongest equivalence that its result depends on.

Analyses such as the [classification](../runtime/parsing.md#classification),
the [lint checks](../runtime/lint.md) and the passes over Core IR rely on
several of these laws already; they are cited where they are used. Laws that
become true only after a transformation or under a declaration that an author
states are in [Conditional Laws](conditional-laws.md).

## Setting

Fix a grammar, a position unit and an input $t$. The semantics are those of
[Rule Expressions](../language/parser-expressions.md),
[Pragmas](../language/pragmas.md) and
[Predicates and Variables](../language/predicates.md).

**States.** An expression is evaluated in a **state**
$\sigma = (p, \eta, C, \lambda, \Gamma)$: the position $p$, the variable
environment $\eta$ of the current rule invocation, the captures $C$ of the
current scope, the lookahead state $\lambda$ (inside a lookahead or the
`skip` of an Operators Rule, or not) and the growths $\Gamma$ of left
recursion open at $p$, as in the [Memoization proof](memoization.md#setting).

**Outcomes.** An evaluation either aborts with a run-time error of an action
or ends with an **outcome** $(s, q, v, \varepsilon, o)$ as in the
[Memoization proof](memoization.md#setting): match or fail, the end position,
the value, the recovered errors and the recorded farthest failure with its
expected items. It also leaves a state after it: the environment $\eta'$ and
the captures $C'$ in which the next element of a sequence is evaluated, and
whether a `#cut` that it passed commits the enclosing choice, option or
repetition (the cut **escapes**). A cut **is loose** in an expression when it
can escape from it: a cut outside every choice, option, repetition, lookahead
and rule call within the expression.

**Scope.** The laws hold for parses that no limit stops (no nesting limit,
cancellation or compute limit) and that insert no `#missing` tokens, as for
the [Memoization proof](memoization.md#setting): an insertion depends on a
budget for the whole parse, which a second evaluation of the same expression
consumes again. The nesting limit ends a parse with a run-time error, so a
law that removes or adds calls of recursive rules can change whether a parse
near that limit ends that way.

**Grammar facts.** Which rules are memoized, the left-recursion cycles and
their leaders, and the variables that a rule reads are those of the grammar in
which the laws are applied, and a law assumes that they stay the same. A law
that drops alternatives or inlines a call can change the left calls of a rule
and so the cycles and leaders of the grammar that results, which then parses
otherwise; the law holds for that grammar only where its facts are those of the
written grammar. The [cost view](../runtime/parsing.md#cost-view) keeps the
facts of the written grammar.

**Reads and bindings.** An expression **reads** a variable when a predicate or
an action in it, or in a rule that it calls, directly or through other calls,
reads the variable: a called rule sees the environment of its caller
([Variables](../language/predicates.md#variables)). An expression **makes a
binding** of a variable when it binds the variable outside the rules that it
calls, since the bindings made in a called rule end with the call.

**Aborts.** Only an action aborts: a predicate or a binding whose evaluation is
an error fails instead ([Variables](../language/predicates.md#variables)). An
expression **can abort** when it calls, directly or through other calls, a rule
with an action, an inline action included, since an action runs in a lookahead
too.

**Facts.** The laws rest on the following.

- **(F1) Determinism.** The outcome and the state after an evaluation are a
  function of the expression, the state and the input
  ([Evaluation](../language/parser-expressions.md#evaluation)). An abort is
  too.
- **(F2) Failure has no effect.** A failed evaluation leaves the position,
  the captures and the variables as they were, and appends no recovered
  error; it records only its farthest failure.
- **(F3) Recording is idempotent.** The operation $\cdot$ of
  [Skip Runs](skip-runs.md#setting) that records an outcome is associative,
  and $(f, X) \cdot (f, X) = (f, X \mathbin{\Vert} X) = (f, X)$, so
  $c \cdot o \cdot o = c \cdot o$: recording an outcome that is already
  recorded changes nothing. Inside a lookahead nothing is recorded
  (assumption (A1) of the [Memoization proof](memoization.md#assumptions)).
- **(F4) Repeated evaluation.** By (F1) to (F3), evaluating an expression
  that failed in a state again in the same state fails with the same outcome
  and records nothing new. Only its cost repeats. An abort cannot repeat: the
  first one ended the parse.
- **(F5) States at the start of units.** A unit (an alternative other than
  the last, an iteration, the expression of an option or of a lookahead, the
  base of a `#recover`; see
  [Conditions for Linear Cost](../runtime/parsing.md#conditions-for-linear-cost))
  and each of its continuations begin in the same $\eta$, $\lambda$ and
  $\Gamma$, and at the same position, except after a positive lookahead that
  matched: a failed alternative, iteration or option undoes its bindings
  (F2), a negative lookahead undoes its bindings, and the skip of a
  `#recover` starts at the start of the base. The same holds after a call or a
  literal that both begin with, since bindings in a called rule end with the
  call.

## Equivalences

Four relations compare two expressions $e$ and $e'$. Each requires its
condition in every state. The first three are equivalences; the last is an
order, since it bounds the cost of $e'$ by that of $e$ and not the converse.

| Relation | Requires | Preserves |
|:--|:--|:--|
| $e \equiv_E e'$ | The same match or failure, the same end, the same $\eta'$, the same escape of cuts, and the same captures under every name that a predicate or an action reads | Which inputs a parse accepts, and where every enclosing expression ends, in a context that reads no value of $e$ in a predicate |
| $e \equiv_V e'$ | $\equiv_E$, the same value and the same recovered errors | The parse result: trees, values and recovered errors |
| $e \equiv_X e'$ | $\equiv_V$ and the same recorded farthest failure and expected items, `@error` messages included | Everything a parse returns, syntax errors included |
| $e \to_O e'$ | $\equiv_X$, the same aborts, and a cost of $e'$ of at most a constant of the grammar times the cost of $e$ | Everything observable except traces and evaluation counts; the cost class of the [classification](../runtime/parsing.md#classes-of-growth) gets no worse |

The first three relations ignore aborts: each requires its condition in every
state in which neither side aborts. A law stated with one of them can add or
drop an evaluation that aborts, and so change whether a parse ends with a
run-time error of an action, but not what a parse returns when neither side
aborts. $e \to_O e'$ requires the same aborts: $e'$ aborts exactly where $e$
does, with the same error.

$e \to_O e'$ lets an optimizer replace $e$ by $e'$ in the program that it runs.
The converse replacement can cost more than a constant factor: left factoring
(C6) and a redundant cut (T1) can lower the cost class. Where a law holds in
both directions it is still written with the arrow, from the form that the
[Normalization](#normalization) rewrites to the one that it produces.

Each relation is a congruence: replacing $e$ by $e'$ inside any expression
keeps the relation for the enclosing expression, because every operator reads
its operands only through the parts of the outcome that the relation fixes,
and a context that evaluates $e$ several times adds the costs of the
evaluations, each of which $\to_O$ bounds by the same constant. A context in
which neither side aborts evaluates $e$ and $e'$ only in states in which
neither aborts. For $\equiv_E$ the context must not read the value of $e$ in a
predicate, as `{len($x) > 2}` reads `x:e`, since a predicate decides matching.
A law that holds only for $\equiv_E$ is a law about the **recognizer** of a
grammar; the analyses that bound cost or decide which alternative can match
need no more.

A law written $e \equiv_{E,X} e'$ preserves the matching and the recorded
outcome but not the value. Cost is stated separately where a law changes it.

## Determinism and Calls

### Call Determinism

**Law (D1).** Two calls of a rule $A$ at one position with the same binding
level, the same values of the variables that $A$ reads, the same lookahead
state and the same open growths of the cycle of $A$ have one outcome
(Lemma 1 and the theorem of the [Memoization proof](memoization.md)), up to
the recorded outcome, which inside a lookahead is not recorded.

**Consequences.** A call is a symbol: an analysis that compares what two
evaluations do from one position may treat two such calls as one, as the
classifier does for **shared calls** and the auto-cut exclusion analysis does
for equal symbols. A FIRST set over calls, $\mathrm{FIRST}_k$ with calls as
symbols, is well defined for rules outside left-recursion cycles.

**Used.** Shared calls of
[Conditions for Linear Cost](../runtime/parsing.md#conditions-for-linear-cost),
which require a rule that reads no variable; the memo
([Memoization](../runtime/parsing.md#memoization)).

### Equal Environments at Unit Starts

**Law (D2).** A call that a unit and its continuation both evaluate first, or
after the same shared calls and literals, is evaluated in the same $\eta$ in
both (F5). Its outcome is therefore one by (D1) even when the rule reads
variables, except where the unit is a positive lookahead whose expression
binds a variable.

**Proof.** By (F5) the unit and the continuation start in one state but for
the captures, which a call does not read. A shared call or literal leaves
$\eta$ unchanged, since bindings in a called rule end with the call and a
literal binds nothing. So the next shared call starts in equal states too.

**Counterexample.** After `&({v := 1})`, what follows runs with $v = 1$,
while the expression of the lookahead started with the earlier value.

The classifier requires a shared call to read no variable; (D2) shows that
the restriction is not needed at the start of a unit and its continuation.

### Free Variables

**Law (D3).** The outcome of a call of $A$ depends on the environment only
through the **free** variables $\mathrm{FV}(A)$ of $A$, defined below: the
variables that $A$, or a rule that it calls, reads where no binding made
earlier in the invocation of $A$ is certain to precede the read. A variable that
$A$ binds before every read, as
`dollar_string = "$" t:dq_tag "$" {tag := text($t)} ... dq_close` binds `tag`
before the call of `dq_close` that reads it, does not reach the outcome. Calls of
$A$ in two states that differ only in their environments, which agree on
$\mathrm{FV}(A)$, have the same outcome, aborts included, and without the memo
they make the same steps.

**Definitions.** For an expression $e$ and a set $B$ of variables bound
earlier in the current invocation, $F(e, B)$ is the set of the **free reads**
of $e$, and $\mathrm{DB}(e, B) \supseteq B$ the set of the variables that are
**definitely bound** when $e$ matches. $R(x)$ is the set of the variables that
the expression of a predicate or action $x$ reads, in its lambdas too.

| Expression $e$ | $F(e, B)$ | $\mathrm{DB}(e, B)$ |
|:--|:--|:--|
| A terminal, an anchor, `_`, `_|_`, `#cut` | $\emptyset$ | $B$ |
| A test `{x}` | $R(x) \setminus B$ | $B$ |
| A binding `{v := x}` | $R(x) \setminus B$ | $B \cup \{v\}$ |
| A sequence $e_1 \ldots e_n$, a block as the sequence of its statements | $\bigcup_i F(e_i, B_{i-1})$, with $B_0 = B$ and $B_i = \mathrm{DB}(e_i, B_{i-1})$ | $B_n$ |
| A choice $a_1 / \ldots / a_n$ | $\bigcup_i F(a_i, B)$ | $\bigcap_i \mathrm{DB}(a_i, B)$ |
| `a?`, a repetition of `a`, `a #missing` | $F(a, B)$ | $B$ |
| `&a` | $F(a, B)$ | $\mathrm{DB}(a, B)$ |
| `!a` | $F(a, B)$ | $B$ |
| A capture, a label, `-a`, `a #atomic`, an attribute, `#stream` of `a` | $F(a, B)$ | $\mathrm{DB}(a, B)$ |
| `a #recover(skip=s)` | $F(a, B) \cup F(s, B)$ | $\mathrm{DB}(a, B) \cap \mathrm{DB}(s, B)$ |
| A call of $R$, a level call and the call of the hidden rule of an inline action included | $\mathrm{FV}(R) \setminus B$ | $B$ |

The free variables of a rule $R$ with body $b$ and action $\alpha$ are
$\mathrm{FV}(R) = F(b, \emptyset) \cup R(\alpha)$, and those of an Operators
Rule the union of $F(\ell, \emptyset)$ over its lines $\ell$, its skip included,
and of $R(\alpha)$ over its actions $\alpha$. $\mathrm{FV}$ is the least
solution of these equations over all the rules: they define a monotone map on
the finite lattice of the assignments of a set of variables to each rule, so
the least solution exists.

**Lemma (Monotonicity).** If $B \subseteq B'$, then
$F(e, B') \subseteq F(e, B)$ and
$B \subseteq \mathrm{DB}(e, B) \subseteq \mathrm{DB}(e, B')$. And $F(e, B)$
holds only variables that $e$ reads, so $\mathrm{FV}(R)$ holds only variables
that $R$ reads.

*Proof.* By induction on $e$. Each row removes $B$ from the reads or passes
$B$ on to its parts, and $\mathrm{DB}$ adds to $B$ or intersects sets that each
contain $B$; a sequence passes the larger $B_{i-1}$ on to $e_i$ by induction.
The free variables of a call are those of a rule, which the call reads.
$\square$

**Lemma (Agreement).** Let two states be equal but for their environments
$\eta_1$ and $\eta_2$, which agree on $B \cup F(e, B)$. Then the evaluations of
$e$ in the two states make the same steps and have the same outcome, aborts
included. When $e$ matches, the environment after it is $\eta_i \oplus \Delta$
in both, for one overlay $\Delta$ that binds every variable of
$\mathrm{DB}(e, B) \setminus B$. So the two environments after $e$ agree where
they agreed before, and on $\mathrm{DB}(e, B)$.

*Proof.* For the evaluation without the memo, by induction on its derivation in
the first state, which is finite ([Termination](termination.md)); in each case
the evaluation in the second state takes the same step.

- A test or a binding: $R(x) \subseteq B \cup F(e, B)$, and the captures are
  equal, so $x$ gives the same value, or the same error, which fails the
  predicate. A binding adds the same $v \mapsto$ value to both.
- A sequence: $e_1$ is evaluated where the environments agree on
  $B \cup F(e_1, B)$. After it they agree on $B_1$, and $e_2$ needs
  $B_1 \cup F(e_2, B_1) \subseteq B_1 \cup F(e, B)$, and so on. A failure
  undoes the bindings in both (F2).
- A choice: Each alternative starts in the environments in which the choice
  started, since a failed alternative undoes its bindings, and a cut commits
  the same alternative in both. A match of $a_j$ makes the environments agree
  on $\mathrm{DB}(a_j, B) \supseteq \mathrm{DB}(e, B)$.
- An option or a repetition: The $k$-th iteration starts in
  $\eta_i \oplus \Delta_k$ for one overlay $\Delta_k$ in both, where the
  environments still agree on $B \cup F(a, B)$: an overlay that is the same in
  both never makes them disagree. The iterations stop in both for the same
  reason: a failure, a match that consumes no input, a cut or the maximum.
- A lookahead: As its expression; `!a` undoes the bindings of `a`, and `&a`
  keeps them.
- A recovery: A failed `a` is undone, and the skip $s$ starts where `a`
  started, in the same environments.
- A call of $R$: The callee starts in the environment of the caller. Each
  variable of $\mathrm{FV}(R)$ is in $B$ or in $\mathrm{FV}(R) \setminus B
  \subseteq F(e, B)$, so the environments agree on $\mathrm{FV}(R)$, which
  holds $F(b, \emptyset)$ for the body $b$ and $R(\alpha)$ for the action. The
  induction applies to the body with $B = \emptyset$ and to the action. Each line
  of an Operators Rule starts in the environment of the caller with an overlay
  that is the same in both, and its reads that the line does not bind first are in
  $\mathrm{FV}(R)$ or in that overlay. A step of a growing left-recursive rule
  and a read of its growing result depend on the growths $\Gamma$, which are
  equal in both, and each step is a smaller derivation. The bindings of the
  callee end with the call, so $\Delta$ is empty.

The values, the recorded failures, the recovered errors and the nesting are
functions of the steps, so they are the same. $\square$

*Proof of (D3).* Apply the agreement lemma to the body of $A$ with
$B = \emptyset$, and to its action, as for a call above. With the memo the
outcome of a call is that of its evaluation without the memo (the theorem of
[Memoization](memoization.md)), so the outcomes agree in the memoized parse too.
$\square$

**Used.** Not used. The memo key and the classifier take every variable that
a rule reads directly or through its callees
([Interaction With Memoization](../language/predicates.md#interaction-with-memoization)),
a superset of its free variables.

## Sequences

**Law (S1) Associativity.** `(a b) c` $\to_O$ `a b c` and `a (b c)` $\to_O$
`a b c`, and conversely. A parenthesized sequence in a sequence adds its elements to the
surrounding tuple ([Values](../language/parser-expressions.md#values-and-the-concrete-syntax-tree)),
and each element is evaluated at the end of the one before.

**Law (S2) Bottom.** `_|_ a` $\to_O$ `_|_`: `a` is never evaluated and
`_|_` records nothing. `a _|_` $\equiv_E$ `_|_` only: `a` records its
expectations and can abort.

**Law (S3) Top.** An item `_` of a sequence that keeps at least two items
without it can be removed ($\to_O$): it has no value and consumes nothing, and
a sequence of two items or more is a tuple either way. Removing it from `_ "x"`
leaves one item, `"x"`, whose value is a string node and not a tuple of one, so
the condition is needed.

## Ordered Choice

**Dropped alternatives.** C1 and C3 to C5 drop alternatives of a choice. What
they leave is the choice of the alternatives that stay, in their order, which
differs from the original only in the alternatives that it no longer tries.
When one alternative `a` stays, the **choice of `a`**, which the grammar can
write `a / _|_` (C4), is still a choice, and it differs from `a` alone in two
ways.

- A cut in `a` commits the choice of `a` and does not escape from it, while a
  loose cut of `a` alone escapes: `("a" #cut "b" / _|_) / "a" "c"` accepts
  `ac`, and `("a" #cut "b") / "a" "c"` rejects it, since grouping does not
  stop a cut.
- A choice of which some alternative has a value is one element of a sequence
  around it, and a sequence that is its alternative forms a tuple of its own,
  while a sequence alone adds its elements to the sequence around it
  ([Values](../language/parser-expressions.md#values-and-the-concrete-syntax-tree),
  rule 2): `"z" ("p" "q" / _|_)` is a tuple of two elements, and
  `"z" ("p" "q")` one of three.

So the choice of `a` and `a` are interchangeable ($\to_O$ both ways) when `a`
has no loose cut and has the **same value alone**, that is, when `a` is not
**sequence-shaped**: a sequence, a group of a sequence-shaped expression, an
expression with attributes, none of them a recovery, around a sequence-shaped
expression, or a call of a splice rule (a hidden rule without an action) whose
body is sequence-shaped. An `a` without a value has none alone, and a choice of
which it is the only alternative has none either.

Dropping alternatives keeps the value of the choice only when an alternative
with a value stays or no dropped alternative has one, where an alternative of
the type `_|_` counts as one without a value (rule 5 of
[Values](../language/parser-expressions.md#values-and-the-concrete-syntax-tree)):
`_ / "b"` is one element, `nil` when `_` matched, while the choice of `_` has
no value and adds no element. The laws below say that a drop **keeps the
value** when this holds.

**Law (C1) Idempotence.** An alternative equal to an earlier one can be
dropped ($\to_O$): `a / b / a / c` $\to_O$ `a / b / c`, and `a / a` $\to_O$
the choice of `a`.

**Proof.** The later `a` is evaluated only after the earlier one failed
without a cut escaping, in the state in which the earlier one started, since
the failed alternatives between them changed nothing (F2). It fails again
with the same outcome (F4), and it cannot abort, since the earlier one did
not. If a cut escapes from the earlier `a`, the choice fails at once in both.
The drop keeps the value, since an equal alternative stays. Dropping the
later `a` saves its evaluation.

**Used.** [`shadowed-alternative`](../runtime/lint.md#shadowed-alternative), case 3.

**Law (C2) Associativity.** `a / (b / c)` $\to_O$ `a / b / c`, and
conversely, always. `(a / b) / c` $\to_O$ `a / b / c`, and conversely, when
neither `a` nor `b` has a loose cut.

**Proof.** A cut in `b` or `c` of `a / (b / c)` commits the inner choice; the
inner choice is the last alternative, so its failure fails the outer one, as
the commit of the flat choice does. In `(a / b) / c` a cut in `a` commits only
the inner choice, and `c` is still tried.

**Counterexample.** `("a" #cut "b" / "x") / "a" "c"` matches `ac`;
`"a" #cut "b" / "x" / "a" "c"` does not.

**Law (C3) Dead Suffix.** If `a` always succeeds, the alternatives after it
can be dropped ($\to_O$) when the drop keeps the value: `a / b` $\to_O$ the
choice of `a`. They are never tried. Whether `a` always succeeds is decided as
in [Left Recursion](../language/parser-expressions.md#left-recursion), where
success proofs respect cut scopes, so an alternative that can fail after a
loose cut does not prove success.

**Counterexamples.** `_ / "b"` is one element, `nil` or the string, and the
choice of `_` none. The choice of `a` keeps a loose cut of `a` from escaping:
`(("x"? #cut "y"?) / "q") "z" / "c"` accepts `c`, and
`"x"? #cut "y"? "z" / "c"` rejects it.

**Used.** `shadowed-alternative`, case 1; the left-recursion analysis, which
leaves out choice suffixes after an alternative that always succeeds
([Left Recursion](../language/parser-expressions.md#left-recursion)).

**Law (C4) Bottom Alternatives.** A `_|_` alternative without attributes can
be dropped ($\to_O$): `a / _|_ / b` $\to_O$ `a / b`, and `_|_ / b` and
`b / _|_` are both the choice of `b`. A `_|_` fails at once without
consuming input and records nothing, and its type adds nothing to the value of
the choice, so the drop keeps the value. A `_|_` that carries an `@error`
attribute records its message, so dropping it is $\equiv_V$ only.

**Law (C5) Prefix Subsumption.** An alternative `a b` after an earlier
alternative `a` can be dropped ($\to_O$) when the drop keeps the value:
`a / a b` $\to_O$ the choice of `a`. When `a` matched, `a b` is not tried;
when `a` failed without a cut escaping, `a b` evaluates `a` again in the same
state, which fails with the same outcome (F4).

More generally, an alternative `c` after an earlier alternative `a` can be
dropped ($\equiv_V$) when every input on which `c` matches begins with input on
which `a` matches in the same state, `c` has no loose cut, and the drop keeps
the value, as `"="` subsumes `"=="`: `c` is tried only after `a` failed, so `c`
fails too. This is not $\equiv_X$, since the dropped alternative records its
failure: `"=" / "=="` on `x` expects `"="` and `"=="`, and `"="` only `"="`;
`"ab" / "a" "b" "c"` on `ax` records a failure at 1, and `"ab"` at 0. The
evaluation of `c` that the drop saves can abort.

**Counterexample.** With a loose cut in `c`, `c` can commit the choice before
it fails: `"=" / #cut "==" / "x"` rejects `x`, and `"=" / "x"` accepts it.

**Used.** `shadowed-alternative`, case 2.

**Law (C6) Left Factoring.** `a b / a c` $\equiv_{E,X}$ the choice of
`a (b / c)` when `a`, `b` and `c` have no loose cut. It is $\to_O$ when
moreover `b` and `c` are each a single element with a value, so that the
tuple of `a b` has the elements of that of `a (b / c)`.

**Proof.** If `a` fails, both fail with the outcome of `a` (F4). If `a`
matches and `b` matches, both match with the same elements. If `a` matches
and `b` fails, the left side undoes `a`, evaluates `a` again in the same
state, which gives the same outcome (F1, F3), and then `c` at the same
position and in the same state as the right side does. The left side
evaluates `a` twice; the right side once, which can lower the cost class when
`a` contains a scanning source.

**Counterexamples.** With a cut in the shared prefix,
`"a" #cut "b" / "a" #cut "c"` rejects `ac`, and `"a" #cut ("b" / "c")`
accepts it. With a cut in `b` and a later alternative `d`, the cut of
`a b / a c / d` commits the whole choice, while in `a (b / c) / d` it commits
only the inner one. The values differ when `b` is a sequence: `"a" "b" "d" /
"a" "c"` produces a tuple of three elements on `abd`, and
`"a" ("b" "d" / "c")` a tuple of two, the second a tuple.

**Law (C7) Right Factoring.** `a c / b c` $\equiv_V$ the choice of
`(a / b) c` when `a` and `b` are **exclusive** (no state in which both match)
and are each a single element with a value. Without exclusion it fails:
`"a" "c" / "ab" "c"` accepts `abc`, and `("a" / "ab") "c"` rejects it. It is
not $\equiv_X$: when `a c` fails after `a` matched, the left side also records
the failure of `b`, and that evaluation of `b` can abort.

**Proof.** If `a` matches, both evaluate `c` at its end in the same state.
When `c` fails, the left side fails too: it tries `b c` only if no cut
committed it, and `b` does not match in the state in which `a` matched. If `a`
fails, both evaluate `b c` in the state in which `a` started, unless a cut in
`a` committed the choice around it, which fails both sides: on the left the
whole choice, on the right `a / b` and with it the choice of `(a / b) c`. A
cut commits a choice on each side and escapes from neither.

**Counterexample.** `(a / b) c` alone, outside a choice, lets a loose cut of
`c` escape: with `a` = `"p"`, `b` = `"q"`, `c` = `#cut "z"` and
`d` = `"p" "w"`, `(a c / b c) / d` accepts `pw`, since the cut commits the
inner choice, and `(a / b) c / d` rejects it.

**Law (C8) Exclusive Commutativity.** `a / b` $\equiv_V$ `b / a` when `a` and
`b` are exclusive and have no loose cut. Two expressions that cannot match
without consuming input and whose first characters are disjoint are
exclusive. The recorded expectations at the start position can differ, since
each order attempts only the alternatives before the one that matches, and so
can whether an alternative that would abort is evaluated.

**Counterexamples.** Without exclusion, `"a" / "ab"` and `"ab" / "a"` differ
on `ab`. With a cut, `"a" #cut "x"` and `"a" "y"` are exclusive, but
`"a" #cut "x" / "a" "y"` rejects `ay` and `"a" "y" / "a" #cut "x"` accepts it.

**Law (C9) Character Merge.** A run of consecutive alternatives that each
match one character, a character class, a case-sensitive literal of one code
point or `.`, without captures, is $\equiv_V$ one class of their union: each
alternative produces a string node of the character that it matched, with
its range. A class and `.` match one code point, an invalid UTF-8 byte read as
U+FFFD included, and a literal of U+FFFD matches its encoding or one invalid
byte ([Input and Positions](../runtime/parsing.md#input-and-positions)), so a
class of the union matches what the run matches, negated classes and U+FFFD
included, with the same text. The expected items differ: the alternatives
record `"a"` and `[0-9]`, the merged class records `[0-9a]`. The order of the
alternatives does not matter, because at most one character is consumed and
every alternative that matches consumes the same one. The
[cost view](../runtime/parsing.md#cost-view) merges a narrower run, without
negated classes and without U+FFFD; the law holds for that run too.

## Repetition

**Law (R1) Never Failing.** `X*` and `X?` always match when `X` has no loose
cut. A loose cut makes them fail when an iteration fails after it
([Cut](../language/parser-expressions.md#cut)): `("a" #cut "b")* "a" "c"`
rejects `ac`, while `("a" "b")* "a" "c"` accepts it.

**Used.** The success proofs of
[Left Recursion](../language/parser-expressions.md#left-recursion) check loose
cuts for options and repetitions.

**Law (R2) Greedy Maximality.** `X* X` $\equiv_E$ `_|_` when `X` cannot match
without consuming input.

**Proof.** When `X*` matches up to $q$, it stopped because `X` failed at $q$
in the state after the last iteration, or because an iteration matched
without consuming input, which `X` cannot. The `X` after it is evaluated in
that same state and fails again (F4). When `X*` fails, the sequence fails.
The recorded outcome is that of `X* _|_`, so `X* X` $\equiv_X$ `X* _|_`.

**Law (R3) Idempotence.** `X* X*` $\equiv_{E,X}$ `X*` when `X` cannot match
without consuming input, or `X` makes no binding that `X` reads.

**Proof.** If the first `X*` fails, so does `X*`. Otherwise it ended at $q$
either because `X` failed at $q$ without a cut escaping, in a state that the
second `X*` starts in, so its first iteration fails alike (F4) and it matches
nothing; or because an iteration matched at $q$ without consuming input. In
that case the second `X*` evaluates `X` at $q$ in the state after that
iteration, which differs from the state of the iteration only by its
bindings; when `X` reads none of them, `X` matches without consuming input
again, and the second `X*` ends at $q$ after one iteration. The value is a
tuple of two lists, not one list.

**Counterexample.** With `X = {v == 0} {v := 1} / {v == 1} "a"` written in
place, `X* X* $$` accepts `a` and `X* $$` rejects it: the empty iteration
binds `v`, and the second repetition consumes `a`. A call of a rule whose body
is `X` does not show this, because the binding ends with the call.

**Law (R4) Repetitions in a Row.** For an `X` that cannot match without
consuming input: `X+ X*` $\equiv_{E,X}$ `X+`; `X? X*` $\equiv_{E}$ `X*`;
`X* X+` $\equiv_E$ `_|_` and `X+ X+` $\equiv_E$ `_|_`, by (R2). The last two
are not $\equiv_X$, since the left sides record the failure of `X`.

**Law (R5) Unfolding.** `X+` $\equiv_{E,X}$ `X X*` and `X*`
$\equiv_{E,X}$ `(X X*)?` when `X` has no loose cut and (R3) holds for `X`. A
loose cut of the first `X` in `X X*` commits the choice around the sequence
instead of the repetition.

**Law (R6) Nested Repetitions.** `(X*)*`, `(X+)*`, `(X*)+` and, for an `X`
that cannot match without consuming input, `(X?)*` are $\equiv_{E,X}$ `X*`
when `X` has no loose cut and (R3) holds for `X`. The outer repetition stops
after its second iteration, which matches nothing; its list has that empty
element.

**Used.** The fix of `nullable-repetition` suggests these forms.

**Law (R7) Unrolling.** `X* (Y X*)*` $\equiv_{E,X}$ `(X / Y)*` when `X`
cannot match without consuming input, neither `X` nor `Y` has a loose cut, and
`Y` makes no binding that `X` reads.

**Proof.** At each position both evaluate `X` first and `Y` after `X` fails,
in the same order and the same states. An iteration of `(X / Y)*` that matches
without consuming input is one of `Y`, after `X` failed; the unrolled form
then evaluates `X*` there, in the state after `Y`, which differs from the state
in which `X` failed only by the bindings of `Y`. `X` reads none of them, so it
fails again (F4), `X*` matches nothing, and the outer repetition stops, as
`(X / Y)*` does. That evaluation of `X` is the one cost that the unrolled form
adds: one evaluation of `X` again in a state in which it failed, for each
evaluation of the whole expression in which `Y` matches without consuming input.

**Counterexamples.** With a nullable `X`, `"a"? ("b" "a"?)* $$` accepts `b`,
while `("a"? / "b")* $$` stops after the empty match of `"a"?` and rejects it.
With `var v int = 0` and `x = {v == 1} "a"`, `x* ({v := 1} x*)* $$` accepts
`a`: the empty match of `{v := 1}` binds `v`, and `x*` after it consumes `a`.
`(x / {v := 1})* $$` stops after that empty iteration and rejects `a`.

## Lookahead

**Law (K1) Double Negation.** `!!X` $\to_O$ `&X`, and conversely, when `X` makes no binding
outside the rules that it calls. A positive lookahead keeps its bindings and
a negative one undoes them; both discard the errors recovered inside them
(V2). `!!({v := 1}) {v == 1}` fails where `&({v := 1}) {v == 1}` matches.
(`!` admits no capture.)

**Law (K2) Stacked Lookaheads.** `&&X` $\to_O$ `&X`, `!&X` $\to_O$
`!X`, `&!X` $\to_O$ `!X` and `!!!X` $\to_O$ `!X`, and conversely, without
conditions.

**Law (K3) Repeated Lookahead.** `&X &X` $\equiv_E$ `&X`, and an item `&X`
right before an item `X` of a sequence that keeps at least two items without
it can be removed ($\equiv_V$), when `X` makes no binding that `X` reads: the second evaluation starts in the state after the first, which
differs only by bindings, and the lookahead discards the errors that it
recovered (V2), so they are appended once.
`&({v := v + 1} "a") {v := v + 1} "a" {v == 1}` fails where
`{v := v + 1} "a" {v == 1}` matches. The sequence must keep two items, as for
(S3): `&X X` alone is a tuple of one element, and `X` the value of `X`, as
`x:(&"ab" "ab") {len($x) == 1}` and `x:"ab" {len($x) == 1}` show.

**Law (K4) Self Exclusion.** `!X X` $\equiv_E$ `_|_`, for every `X`: when
`X` matches, `!X` fails; otherwise `X` fails in the same state. It is not
$\equiv_X$: the right `X` records its expected items. Grammars use this to
add expected items to a syntax error without matching anything. The
evaluations of `X` that the law drops can abort.

**Law (K5) Exclusion.** `!X Y` $\equiv_E$ `_|_` when every input on which `Y`
matches begins with input on which `X` matches, as in `!"if" "if" [a-z]*`.
Its weaker forms decide the **words** of
[Conditions for Linear Cost](../runtime/parsing.md#conditions-for-linear-cost),
which exclude `ident = !keyword [a-z]+` after a word `"let" !idchar`.

**Law (K6) Trivial Lookaheads.** If `X` always succeeds, `!X` $\equiv_X$
`_|_`, and `&X` $\equiv_X$ `_` when `X` makes no capture or binding. If `X`
never matches, `!X` $\equiv_X$ `_`. Each is $\to_O$ when `X` cannot abort:
a lookahead records nothing, but an action of a rule that `X` calls runs in it,
and the rewritten form does not evaluate `X`. A shape that proves that `X`
always succeeds or never matches says nothing about the actions of the rules
that it calls: `!(A _|_)` with an action of `A` that fails aborts, and `_`
matches.

**Used.** [`useless-lookahead`](../runtime/lint.md#useless-lookahead) and its rewrite,
which removes such a positive lookahead only where the shape of `X` proves the
condition.

## First Characters

**Law (F1) First Character.** If `e` cannot match without consuming input
and the character $c$ at $p$ is not one of the first characters of `e`, then
`e` fails at $p$, examining only $c$, and records the failures of its first
terminals at $p$.

**Used.** The choice guards of Core IR
([Guards and Optimized Forms](../core-ir/invariants.md#guards-and-optimized-forms))
skip an alternative whose
first terminal cannot match, recording the expectation of that terminal and
entering the calls of recursive rules that the evaluation would enter, so
that the nesting limit is kept ($\to_O$).

**Law (F2) Filtered First Characters.** For a unit `&L e` in which `L` is a
character class, a literal or `.`, and `e` cannot match without consuming
input, the unit consumes a first character only from the intersection of the
first characters of `L` and `e`, and when $c$ is outside the first characters
of `L` it fails examining only $c$. A disjointness check of a unit against its
continuations may therefore use the intersection with the first character of
`L` in place of the union.

**Used.** Not used. The classifier takes the first characters of `&L e` as
the union of those of `L` and `e`, which is needed for a lookahead that
examines more than one character.

## Rule Calls

**Law (P1) Inlining.** A call of a rule `A` that is not on a left-recursion
cycle and has no action is $\equiv_E$ its body when the body has no loose
cut, makes no binding and has no capture. A loose cut would escape into the
caller, a binding would stay visible after it, and a capture would join the
scope of the caller. The value is that of the body, except that nodes that
the body creates carry the name of `A` with
[source information](../runtime/nodes.md#source-information). The memo, the
nesting limit and the cost class can change.

**Law (P2) Idempotent Rules.** A call `A A` $\equiv_{E,X}$ `A` when the body of
`A` is, through groups, `#atomic` and discards, `Z*` or the unrolled form
`X* (Y X*)*` of (R7), the body makes no binding of a variable that it reads,
`Z` (or `X` and `Y`) calls no rule of a left-recursion cycle, and, for the
unrolled form, `X` cannot match without consuming input. For the unrolled form
the condition covers both parts: no binding of `X` or `Y` is read by `X` or
`Y`.

**Proof.** The second call starts at the end $q$ of the first, in the
caller's environment, since the bindings of the first call ended with it. The
first call stopped at $q$ because `Z` failed there, or matched there without
consuming input, in the environment of the last iteration; that environment
differs from the caller's only by bindings that the body does not read, so
`Z` behaves alike in the second call, which ends at $q$ (R3, R7). The second call
records the failure of `Z` at $q$ again, which is already recorded (F3). It
repeats the cost of that last attempt, which is not a constant: a `Z` that
scans an unterminated comment before failing scans it again. Predicates over
captures, captures and reads of variables that `Z` does not bind are allowed.

**Counterexample.** With
`w = ({v == 0} "b" {v := 1} / {v == 0} "a")*`, `w w $$` accepts `ba` and
`w $$` rejects it: the first call stops at `a` because it bound `v`, and the
second call starts with the caller's `v`. In the unrolled form a binding of `Y`
that `X` reads does the same: with
`w = ({v == 0} "a")* ("b" {v := 1} ({v == 0} "a")*)*`, `w w $$` accepts `aba`
and `w $$` rejects it.

**Law (P3) Self-Annihilating Rules.** `A A` $\equiv_E$ `_|_` when the body of
`A` is `Z+` with a `Z` as in (P2) that cannot match without consuming input,
by (R4). `[ \t\r\n]+` is such a body.

**Law (P4) Settled Rules.** A rule `A` is **settled** when a call of `A` at
the end of a match of `A` examines at most a constant number of characters
and its outcome depends only on the position and the variables that `A`
reads. Rules of the shapes of (P2) and (P3) whose `Z` begins with a single
character test and contains no repetition or call that scans further are
settled. A `Z` that scans further is not: in
`ws = ([ \t] / "/*" (!"*/" .)* "*/")*`, a second call at the end of a match
that stopped before an unterminated comment scans the comment to the end of
the input again. `s_indent = s:" "* #atomic {len($s) == n}` is
settled but not idempotent: the second call matches nothing and succeeds only
when `n` is 0. `[ \t]+ / ^` is settled: after spaces, both alternatives fail
at once, since a position after a space is not the beginning of a line, so
`A A` fails where `A` matches spaces and is not `A`.

## Cut

**Law (T1) Redundant Cut.** `a #cut b / c` $\equiv_V$ `a b / c` when no
state in which `a` matches lets `c` match, that is, `a` and `c` are exclusive
after the prefix. It is not $\equiv_X$: with the cut, `c` is not attempted and
records nothing, and the evaluation of `c` that the cut saves can abort. The
cut can lower the cost class, since `c` no longer starts again inside the
input that `a b` examined.

**Law (T2) Harmless Cuts.** A cut that ends an alternative, `a #cut / b`, and a
cut that is loose in the last alternative of a choice, `a / b #cut c` or
`a / -(b #cut c)`, give the same match, end, captures and recorded outcome
($\equiv_{E,X}$) as the same expressions without the cut: nothing can fail
after the first, and no alternative follows the second. A cut at the start,
`#cut a / b`, is $\equiv_{E,X}$ the choice of `#cut a`: `b` is never
attempted. It is $\equiv_{E,X}$ the choice of `a`, since the cut is now loose in
the last alternative, and `a` itself when `a` has no loose cut; otherwise a cut
of `a` would escape, as for (C1).

They are $\to_O$ only when the value stays the same. A cut has no value, so
`b #cut c` and `b c` are both a tuple of the elements `b` and `c`. But
`a #cut` is a tuple of one element, whereas `a` is the value of `a` itself
([Values](../language/parser-expressions.md#values-and-the-concrete-syntax-tree),
rule 2), and `#cut a` too; a predicate that reads the capture `x:(a #cut / b)`
sees the difference, as `len($x) == 1`. The sequence that is left with one
item, or with none, is $\to_O$ the sequence of that item (`a #cut` to a
sequence of `a`), and the bare item only where no predicate reads the value. A
choice that is left with one alternative after the others are dropped is the
choice of that alternative, and is replaced by the alternative only under the
conditions of [Ordered Choice](#ordered-choice): the alternative has no loose
cut, since a loose cut left in it would commit the choice, option or
repetition around the choice instead, as
`(-("a" #cut "b") / !"q" "q")* "ac"`, which accepts `ac`, and
`(-("a" #cut "b"))* "ac"`, which rejects it; and it has the same value alone,
as `(_r / _|_)` with `_r = -"a"` has, while a choice that keeps another
alternative with a value, as `(-"a" / "b")`, is `nil` when the alternative
without a value matched.

**Law (T3) Cuts Stop at Calls.** A cut in the body of a rule never escapes
its call ([Cut](../language/parser-expressions.md#cut)), so inlining a rule
with a loose cut changes the choice that the cut commits (P1).

## Recovery

**Law (V1) Recovery That Never Fires.** `e #recover(skip=s)` $\equiv_{E,X}$ `e`
when `e` always succeeds, and $\to_O$ `e` when its value also stays the same:
`s` is never evaluated. When `s` cannot consume input and has no loose cut, the
recovery never applies and the expression is $\equiv_E$ `e`, and $\equiv_V$ `e`
when its value stays the same; it is not $\equiv_X$, since a failure then also
expects the first items of `s`, and the evaluation of `s` that it drops can
abort. A loose cut of `s` commits the choice around the recovery whether or not
the recovery succeeds ([`#recover`](../language/pragmas.md#recover)), so
`(e #recover(skip=#cut "x" _|_)) / c` never tries `c`, and `e / c` does.

The value stays the same unless the recovery shapes it. A recovery makes an
`e` with a value one element, so an `e` that a sequence around it splices (a
sequence, grouped or with attributes other than recovery, or a call of a hidden
rule without an action whose body is one) gives its tuple node, where without
the recovery that sequence adds the elements of `e`; a predicate that reads
the capture `x:("q" ("a"? "b"?) #recover(skip="z"))` sees the difference, as
`len($x) == 2`. An `e` that no sequence splices has the same value either way,
and so does an `e` without a value, which the recovery leaves without one
([`#recover`](../language/pragmas.md#recover)).

**Law (V2) Recovery in a Lookahead.** A lookahead, positive or negative,
discards the errors recovered inside it when it ends: `&X` matches where `X`
matches by recovering, and appends no recovered error. So the recovered
errors of a lookahead are never observable, and (K1) and (K3) hold for an `X`
that recovers.

## Normalization

A normal form decides several laws by comparing shapes. The rewrite system
below has two levels. Each rewrite of a rule of **level O** replaces $e$ by an
$e'$ with $e \to_O e'$, so an optimizer may apply them to the program it runs.
The rules of **level E** preserve $\equiv_E$, and most also the recorded
outcome, so an analysis of matching or cost may apply them to a view of the
grammar, but a parser must not run the result. Every rule applies to an
expression in any context, since each relation is a congruence, under the
conditions of the law it cites. Where that law gives less than $\to_O$, as for
a drop of alternatives that does not keep the value, a rule of level O is a rule of level E there.

| Rule | Level | Rewrite | Law |
|:--|:--|:--|:--|
| N1 | O | Splice groups of sequences into sequences; flatten right-nested choices; flatten left-nested choices without loose cuts; replace a choice of one alternative by the alternative when it has no loose cut and the same value alone | S1, C2, [Ordered Choice](#ordered-choice) |
| N2 | O | Drop the alternatives after one that always succeeds or begins with a cut | C3, T2 |
| N3 | O; E for subsumption | Drop an alternative equal to an earlier one, or one that is an earlier one followed by more items; at level E, drop one that an earlier one subsumes | C1, C5 |
| N4 | O | Drop `_|_` alternatives without attributes; replace `_|_ a` by `_|_` | C4, S2 |
| N5 | O | Canonicalize stacked lookaheads: `&&X` and `!&X` to `&X` and `!X`, `&!X` to `!X`, and `!!X` to `&X` | K1, K2 |
| N6 | O | Drop harmless cuts and recoveries that never fire; a sequence left with one item or none becomes a sequence of it, and a recovery that makes its expression one element stays | T2, V1 |
| N7 | E | Remove `@error`, `@diagnostic`, `#atomic`, discards and captures that no predicate reads | (values and messages only) |
| N8 | E | Merge runs of single-character alternatives into one class | C9 |
| N9 | E | Replace `X* X*` by `X*`, `X+ X*` by `X+`, `X? X*` by `X*`, `X X*` by `X+` | R3, R4, R5 |
| N10 | E | Flatten nested repetitions | R6 |
| N11 | E | Replace `X* (Y X*)*` by `(X / Y)*`, and `X* (X / Y)*` by `(X / Y)*` | R7 |
| N12 | E | Replace `!X X` by `_|_`; left-factor alternatives | K4, C6 |
| N13 | E | Inline calls of rules that (P1) allows and that are on no call cycle | P1 |

N8 is level O when the merged class keeps the expected items of the
alternatives it replaces, which Core IR can represent by giving the class the
list of expectations that it records.

**Termination.** Every rule but N13 shortens the expression or keeps its
length and lowers the number of alternatives, repetitions or annotations; N11
removes one copy of `X`. N13 inlines only rules on no call cycle, so it
replaces a call by a body that calls only rules lower in the order of the
acyclic part of the call graph, and the multiset of the ranks of calls
decreases. Inlining a recursive rule would not end: with `A = "(" A ")" / "x"`,
each inlined body holds another call of `A`. The order that compares first that multiset and
then the size is well founded, so rewriting terminates.

**Strategy.** The rules are not confluent: two orders of rewriting can reach
two different expressions to which no rule applies. So the **normal form** of a
body is defined as the result of one fixed strategy, the one that the
[cost view](../runtime/parsing.md#cost-view) runs.

- The body is rewritten from the inside out: the parts of an expression are
  rewritten first, then the expression itself.
- In a sequence: N1 splices the sequences among its items. Then the adjacent
  pairs of items are rewritten from left to right, and after a pair is merged
  the strategy goes back by one pair. At each pair it tries N9 first, in the
  order `X* X*` and `X+ X*`, then `X X*`, then `X? X*`; then N11, the
  absorption of `X* (X / Y)*` before the unrolling of `X* (Y X*)*`; then the
  replacement of `!X X` (N12). Then N4 cuts the items after the first `_|_`,
  and N1 replaces a sequence of one item by the item.
- In a choice: N1 flattens its alternatives. Then, for each alternative in
  order, N4 drops it if it is `_|_`, N3 drops it if a kept one subsumes it, and
  N2 drops all that follow it if it always succeeds or begins with a cut. Then
  N6 drops the loose cuts of the last alternative, outside the skips of
  recoveries, and the cuts that end an alternative, N8 merges runs of single
  characters, and N12 left-factors runs of alternatives. A choice left with no
  alternative becomes `_|_`. A choice left with one alternative that still has
  a loose cut, one in the skip of a recovery, stays as it was written, with
  none of the rewrites of its parts, since the cut would otherwise commit the
  construct around the choice. Otherwise N1 replaces a choice of one
  alternative by it under its conditions.
- A repetition applies N10 after its element, a lookahead N5 after its
  expression, a recovery N6 after its expression (its skip stays as written),
  a label N7 after its expression, and a call N13. Each rewrite applies only
  under its conditions.
- The whole body is rewritten again until it no longer changes, for at most 64
  passes. A body that still changes after them is left as the last pass leaves
  it, which is not a normal form; every rewrite preserves its relation, so the
  laws that it decides are still sound.

Soundness needs no confluence: every rewrite preserves its relation, so the
normal form decides each law below soundly. What the strategy loses is
completeness. Equivalent bodies can get different normal forms, and then a law
that holds for both is decided for one of them only, which makes the analysis
pessimistic, never wrong. Two examples:

- `"a"* ("a" / "b")*`: N8 merges the inner choice before the sequence around it
  is rewritten, so the result is `"a"* [ab]*`, to which the absorption of N11
  no longer applies. Rewriting the absorption first would give `[ab]*`. The
  equivalent `"a"* ("b" "a"*)*` normalizes by N11 and N8 to `[ab]*`.
- `"a" "a"* ("b" "a"*)*`: the leftmost pair is rewritten first, so `X X*`
  gives `"a"+ ("b" "a"*)*`, to which N11 no longer applies. Unrolling first
  would give `"a" [ab]*`.

N3 and N8 do not commute either: from `"a" / "b" / "ab"`, N3 first gives
`"a" / "b"` and then `[ab]`, while N8 first gives `[ab] / "ab"`, which no rule
of N3 reduces. The strategy applies N3 before N8 within a choice, so it takes
the first.

**Normal form.** A normal form is what the strategy leaves: within the pass
cap, no rule applies to it under its conditions. Every rule has conditions
beyond its shape (an `X` that repeats safely, an alternative that is evaluated
again cheaply, an expression free of value conditions, and the others of
[Cost View](../runtime/parsing.md#cost-view)), so a normal form can still hold
a nested repetition, adjacent repetitions of one expression, an alternative
after one that always succeeds, adjacent single-character alternatives or a
sequence of one item wherever the conditions of the rewrite fail, and the
examples above show forms that a rule would reduce in another order. What it
does not hold, outside a choice that the strategy leaves as written, the skips
of recoveries and the lines of Operators Rules, is a shape
to which a rule applies without conditions: a sequence in a sequence, a `_|_` alternative without attributes, or a stacked lookahead other
than `!!X` with a binding.

**Decided laws.** On the normal form that the strategy gives, the following
are decided by the shape. Each decision is sound; it can miss a body whose
normal form has another shape, as in the examples above.

- A rule is **idempotent** (P2) when its normal form is `Z*` and the conditions
  of (P2) on `Z` hold. `ws = ([\n]* / [\t]*) @error("e")` normalizes by N7 and
  N2 to `[\n]*`, so `ws ws` $\equiv_{E,X}$ `ws`; the `@error` message is
  recorded twice and kept once (F3), so the law holds for the original rule
  too. `ws` is not `([\n] / [\t])*`: `[\n]*` always succeeds, so `[\t]*` is
  never attempted, and `ws $$` rejects `\n\t`.
- A rule is **self-annihilating** (P3) when its normal form is `Z+`.
- An alternative is **dead** when N2 or N3 removes it.
- The **first characters** of a normal form are computed after N8 and N11,
  which turn unrolled whitespace such as `[ \t]* ("//" [^\n]* [ \t]*)*` into
  `([ \t] / "//" [^\n]*)*`.

The whitespace rules of the bundled grammars normalize as follows. Rules of
the form `[...]* ("//" [^\n]* [...]*)*` or `[...]* (comment [...]*)*`
normalize by N11 to `Z*` and are idempotent. `" "* #atomic` normalizes by N7
to `" "*`. `[ \t\r\n]+` is self-annihilating, not idempotent. A body that is
`Z*` whose `Z` makes captures and predicates over them, or reads a variable
that it does not bind, is idempotent by (P2). `[ \t]+ / ^` and
`s:" "* #atomic {len($s) == n}` are settled (P4) but not idempotent.

**Cost view.** A level E rule preserves what a grammar matches, not what its
parse costs: dropping or merging an expression drops evaluations that the
original makes. An analysis of cost may read a view only when the original
costs at most a constant factor more than the view on every input. The
classifier reads the [cost view](../runtime/parsing.md#cost-view), which
applies the rules of both levels except N7 and N13, under these further
conditions, which give that bound for each rule that
the view applies ([Cost View](cost-view.md)); the values that actions build from
a value that a rewrite reshapes, and their run-time errors, are covered by
[Lemma 18](linear-cost.md#lemma-18-reshaped-values) of the linear cost proof. The
rewrites that reshape a value are N9, N10, N11, the left factoring of N12, the
replacement of `!X X` by `_|_` (N12), the drop of every alternative with a value
of a choice that keeps one without (N2, N3), the replacement of a sequence of
one item, or a choice of one alternative, by its item (in N1, in N6 and after
the other alternatives are dropped), and the drop of a recovery that makes its
expression one element (V1 in N6), where the conditions below let them change
the value.

- A rule removes an evaluation only when the original either never makes it
  or makes it again in the same state, and only when that evaluation is
  cheap to make again: it calls only memoized rules outside call cycles, or
  rules without actions whose bodies are cheap in this sense, and it contains
  no predicate, inline action, recovery, stream, operator rule or `#missing`.
  Repeating such an evaluation costs a constant factor.
- N12 replaces `!X X` by `_|_` only when `X` matches a bounded number of
  characters without calls, and left-factors a run of alternatives only by
  its whole shared prefix, only when that prefix is cheap, and never when an
  alternative has a loose cut.
- N9, N10, N11 and the left factoring of N12 are $\equiv_{E,X}$ at most, so
  the view applies them only where no predicate can observe the value of
  the rewritten expression. A predicate observes a value only by naming a
  capture, as `$x`, `$x.$y` or the elements of `$xs`; a variable that a
  binding sets from a capture is set by a predicate that names it, and
  positional references are not part of the language. So the view applies
  them neither inside a capture whose name a predicate of the rule reads,
  nor in the body of a rule whose value reaches such a capture, through the
  rules it calls in positions that keep their value, transitively. A call
  keeps its value except under a discard, a negative lookahead, and a
  positive lookahead outside its captures: a capture in a positive
  lookahead keeps its value, which a predicate reads. Nor does the view
  apply them to an expression that contains such a capture, or that calls
  such a rule, since they would move or merge the capture that the
  predicate names.
- The same holds for the parts of the other rules that change a value. A
  sequence left with one item (or none) after N6 drops its cuts, or whose
  items N9 to N11 merged, would become the bare item, which has another
  value than the tuple of one element; a choice left with one alternative
  that is a sequence, or a call of a splice rule whose body is one, would add
  its elements to the sequence around it; an inlined call (N13) does the same
  with the body of its rule. The view applies them only where the conditions
  above hold, and otherwise keeps the sequence of one item, the choice of one
  alternative, except one whose alternative has the same value alone, and the
  call. Dropping the cut is not changing a value, so
  it applies everywhere. A recovery that V1 drops makes an expression with
  a value that a sequence splices one element; it stays where the conditions
  above do not hold.
- N2 and N3 drop alternatives that never give the value of the choice, but
  they can drop every alternative with a value and keep one without: the
  choice of `_ / "b"` is one element, `nil` or the string, and `_` alone none.
  N12 replaces `!X X`, which has the type of `X`, by `_|_`, which a choice
  leaves out of the join of its alternatives, so `-"b" / !"a" "a"` is one
  element and `-"b" / _|_` none. The view applies N2, N3 and the replacement
  of `!X X` neither inside a capture whose name a predicate of the rule reads
  nor in the body of a rule whose value reaches one. A `_|_` alternative adds
  nothing to the value of the choice, so N4 applies everywhere.
- N7 is off because `@error` and `@diagnostic` decide where the parser keeps
  repetition runs, and N13 is off because inlining changes which rules are
  memoized. For the same reason the classifier decides memoization, call
  cycles, variables and repetition runs on the original rules and reads the
  view only for the shape of each body.
