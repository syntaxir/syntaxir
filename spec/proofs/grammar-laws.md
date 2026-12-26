# Grammar Laws

Arata Furukawa · Last revised 2026-12-26

**Status:** Proved, law by law, as the [Catalog](#catalog) lists: every law
is proved as stated, each from the facts below, the rules of the specification
that it cites and the theorems of the proofs that it names. The
[Normalization](#normalization) terminates, every rule of it cites proved laws,
and it is not confluent, so its normal form is defined by the fixed
[strategy](#strategy) that the cost view runs. The condition of its [cost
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
cancellation or compute limit) and that insert no `#missing` tokens. An
insertion depends on state outside the expression and its environment: a
`#missing` literal inserts only where the insertion path holds no event of its
site, activation and position, and each insertion takes an attempt from a
limit for the whole parse ([Memoization](memoization.md#setting) defines both).
A law that drops, repeats or reorders evaluations, as (R3), (P2) and (K3) do,
can change which literals insert and how many attempts remain, and so the
match. The nesting limit ends a parse with a run-time error, so a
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
  and $o \cdot w \cdot o = o \cdot w$ for all outcomes $o$ and $w$, so
  $c \cdot o \cdot w \cdot o = c \cdot o \cdot w$: recording again an outcome
  that is already recorded changes nothing, whatever was recorded between.
  *Proof.* Let $o = (f, X)$ and $w = (g, Y)$. If $f > g$, both sides are
  $(f, X)$; if $f < g$, both are $(g, Y)$; if $f = g$, the left side is
  $(f, X \mathbin{\Vert} Y \mathbin{\Vert} X) = (f, X \mathbin{\Vert} Y)$,
  since every item of $X$ is already in $X \mathbin{\Vert} Y$. With $w$ the
  identity, $o \cdot o = o$. $\square$ Inside a lookahead nothing is recorded
  (assumption (A1) of the [Memoization proof](memoization.md#assumptions)).
- **(F4) Repeated evaluation.** By (F1) to (F3), evaluating an expression
  that failed in a state again in the same state fails with the same outcome
  and records nothing new, whatever was recorded since its first evaluation.
  An evaluation that matched, made again in the same state, matches alike,
  and its recorded outcome is absorbed in the same way. Only its cost repeats.
  An abort cannot repeat: the first one ended the parse.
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

**Lemma (Congruence).** Each relation is a congruence: replacing $e$ by $e'$
inside any expression keeps the relation for the enclosing expression. For
$\equiv_E$ the context must not read the value of $e$ in a predicate, as
`{len($x) > 2}` reads `x:e`, since a predicate decides matching.

*Proof.* By induction on the context. Every construct of
[Rule Expressions](../language/parser-expressions.md) reads an operand only
through its match or failure, its end, the environment and captures after it,
the escape of its cuts, its value and recovered errors, and its recorded
outcome, and a construct that evaluates an operand again does so in a state
that these parts determine; the relation fixes the parts that the enclosing
relation needs, and a predicate is the only construct whose match reads a
value. A context that evaluates $e$ several times adds the costs of the
evaluations, each of which $\to_O$ bounds by the same constant. A context in
which neither side aborts evaluates $e$ and $e'$ only in states in which
neither aborts. $\square$

A law that holds only for $\equiv_E$ is a law about the **recognizer** of a
grammar; the analyses that bound cost or decide which alternative can match
need no more.

A law written $e \equiv_{E,X} e'$ preserves the matching and the recorded
outcome but not the value. Cost is stated separately where a law changes it.

## Catalog

Every law is proved; the proof follows its statement, or the statement cites
the theorem or rule that proves it. **Used** names the analyses and rewrites
that rely on the law in the implementation.

| Law | Relation | Proof | Used |
|:--|:--|:--|:--|
| D1 Call determinism | one outcome | Memoization theorem | Shared calls, the memo, the exclusion of trivia calls |
| D2 Equal environments | one $\eta$ | below | — |
| D3 Free variables | one outcome | Agreement lemma | — |
| S1 Associativity | $\to_O$ | below | N1 |
| S2 Bottom | $\to_O$; $\equiv_E$ | below | N4 |
| S3 Top | $\to_O$ | below | — |
| S4 Sequence of one | $\equiv_{E,X}$; $\to_O$ for `_|_` | below | N1 |
| C0 Choice of one | $\to_O$ both ways | below | N1, N2, N3, N6, N8 |
| C1 Idempotence | $\to_O$ | below | N3, `shadowed-alternative` |
| C2 Associativity | $\to_O$ | below | N1 |
| C3 Dead suffix | $\to_O$ | below | N2, `shadowed-alternative`, left calls |
| C4 Bottom alternatives | $\to_O$ | below | N4 |
| C5 Prefix subsumption | $\to_O$; $\equiv_V$ | below | N3, `shadowed-alternative` |
| C6 Left factoring | $\equiv_{E,X}$; $\to_O$ | below | N12 |
| C7 Right factoring | $\equiv_V$ | below | — |
| C8 Exclusive commutativity | $\equiv_V$ | below | — |
| C9 Character merge | $\equiv_V$ | below | N8 |
| R1 Never failing | match | below | Success proofs of left recursion |
| R2 Greedy maximality | $\equiv_E$ | below | R4 |
| R3 Idempotence | $\equiv_{E,X}$ | below | N9 |
| R4 Repetitions in a row | $\equiv_{E,X}$; $\equiv_E$ | below | N9 |
| R5 Unfolding | $\equiv_{E,X}$ | below | N9 |
| R6 Nested repetitions | $\equiv_{E,X}$ | below | N10 |
| R7 Unrolling | $\equiv_{E,X}$ | below | N11 |
| R8 Absorption | $\equiv_{E,X}$ | below | N11 |
| K1 Double negation | $\to_O$ | below | N5 |
| K2 Stacked lookaheads | $\to_O$ | below | N5 |
| K3 Repeated lookahead | $\equiv_E$; $\equiv_V$ | below | — |
| K4 Self exclusion | $\equiv_E$ | below | N12 |
| K5 Exclusion | $\equiv_E$ | below | Words of the classifier |
| K6 Trivial lookaheads | $\equiv_X$; $\to_O$ | below | `useless-lookahead` |
| H1 First character | failure | below; Termination, Lemma 11 | Choice guards |
| H2 Filtered first characters | failure | below | — |
| P1 Inlining | $\equiv_E$ | below | N13 |
| P2 Idempotent rules | $\equiv_{E,X}$ | below | The exclusion of trivia calls |
| P3 Self-annihilating rules | $\equiv_E$ | below | — |
| P4 Settled rules | a definition, and the shapes that are settled | below | — |
| T1 Redundant cut | $\equiv_V$ | below | — |
| T2 Harmless cuts | $\equiv_{E,X}$; $\to_O$ | below | N2, N6 |
| T3 Cuts stop at calls | — | [Cut](../language/parser-expressions.md#cut) | P1 |
| V1 Recovery that never fires | $\equiv_{E,X}$; $\to_O$; $\equiv_E$ | below | N6 |
| V2 Recovery in a lookahead | — | [`#recover`](../language/pragmas.md#recover) | K1, K3 |
| L1 Labels | $\equiv_E$ | below | N7 |
| L2 Annotations without effect on matching | $\equiv_E$ | below | N7 as defined; no view of the implementation applies it |

## Determinism and Calls

### Call Determinism

**Law (D1).** Two calls of a rule $A$ at one position with the same binding
level, the same values of the variables that $A$ reads, the same lookahead
state and the same open growths of the cycle of $A$ have one outcome, up to
the recorded outcome, which inside a lookahead is not recorded. A call that
reads no growth open at its start has an outcome that is a function of its key
and lookahead state (Lemma 1 of the [Memoization proof](memoization.md)). A
call that reads one is, by Lemma 2 of that proof, a call of a rule of the cycle
of the growth at the position where the growth started, so the growths that it
can read are open growths of the cycle of $A$ at its position, which the two
calls share; with them equal, the argument of Lemma 1 applies with their
current results as part of the state. The theorem of that proof gives the
same outcomes with the memo.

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
`a b c`, and conversely.

**Proof.** A sequence evaluates its items in order, each at the end and in the
state that the one before leaves, and fails with the outcome of the first item
that fails ([Evaluation](../language/parser-expressions.md#evaluation)); a
parenthesized sequence in a sequence does the same for its items. So both sides
evaluate the same items in the same states, in the same order, and have the
same outcome, state after them and aborts. Grouping does not stop a cut
([Cut](../language/parser-expressions.md#cut)), so the same cuts escape. A
parenthesized sequence in a sequence adds its elements to the surrounding
tuple ([Values](../language/parser-expressions.md#values-and-the-concrete-syntax-tree)),
so the values are the same. A sequence and a group are no step of the
[Cost](../runtime/parsing.md#cost), so the costs are equal. $\square$

**Law (S2) Bottom.** `_|_ a` $\to_O$ `_|_`. `a _|_` $\equiv_E$ `_|_` when `a`
has no loose cut.

**Proof.** `_|_` fails at once, examines nothing and records nothing, so in
`_|_ a` the item `a` is never evaluated and the sequence fails with the outcome
of `_|_`. In `a _|_`, the sequence fails whether or not `a` matches, and a
failure undoes what `a` did (F2). It is $\equiv_E$ only: `a` records its
expectations and can abort. Without the condition a loose cut of `a` escapes
from the failed sequence: `("x" #cut _|_) / "x"` rejects `x`, and
`_|_ / "x"` accepts it. $\square$

**Law (S3) Top.** An item `_` of a sequence that keeps at least two items
without it can be removed ($\to_O$).

**Proof.** `_` matches in every state, consumes nothing, binds nothing,
records nothing and has no value, so the items after it are evaluated in the
same states, and a sequence of two items or more is a tuple of the same
elements either way. Removing it from `_ "x"` leaves one item, `"x"`, whose
value is a string node and not a tuple of one, so the condition is needed.
$\square$

**Law (S4) Sequence of One.** A sequence of one item `a` is $\equiv_{E,X}$
`a`, and $\to_O$ `a` when `a` is `_|_`.

**Proof.** The sequence evaluates `a` and ends with its outcome, its state
after it and the escape of its cuts, since a sequence stops no cut. Its value
is a tuple of one element, the value of `a`, where `a` has its own value
([Values](../language/parser-expressions.md#values-and-the-concrete-syntax-tree),
rule 2), so it is not $\equiv_V$ in general. When `a` is `_|_`, neither side
ever matches, and both have the type `_|_`, since a sequence with an element of
that type has it ([`#recover`](../language/pragmas.md#recover)): a recovery
gives each the error value, an option makes each `nil`, and a choice leaves
each out of the join of its alternatives, so the value of every context is the
same. $\square$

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

**Law (C0) Choice of One.** The choice of `a` and `a` are interchangeable
($\to_O$ both ways) when `a` has no loose cut and has the **same value
alone**, that is, when `a` is not **sequence-shaped**: a sequence, a group of
a sequence-shaped expression, an expression with attributes, none of them a
recovery, around a sequence-shaped expression, or a call of a splice rule (a
hidden rule without an action) whose body is sequence-shaped. When `a` has no loose
cut but is sequence-shaped, they are $\equiv_{E,X}$.

**Proof.** The choice of `a` evaluates `a` in its own state and ends with its
outcome and state after it; a cut in `a` commits the choice, which has no
other alternative, and does not escape, and `a` without a loose cut lets none
escape either. A choice is no step of the [Cost](../runtime/parsing.md#cost).
By the two differences above, the values are the same when `a` is not
sequence-shaped: a choice of which `a` is the only alternative is one element,
the value of `a`, as `a` alone is. An `a` without a value has none alone, and a
choice of which it is the only alternative has none either. $\square$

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
without committing the choice, in the state in which the earlier one started,
since the failed alternatives between them changed nothing (F2). It fails
again with the same outcome, which records nothing new although `b` recorded
its failure in between (F4), and it cannot abort, since the earlier one did
not. If a cut in the earlier `a` commits the choice, the choice fails at once
in both. The drop keeps the value, since an equal alternative stays. Dropping
the later `a` saves its evaluation. $\square$

**Used.** [`shadowed-alternative`](../runtime/lint.md#shadowed-alternative), case 3.

**Law (C2) Associativity.** `a / (b / c)` $\to_O$ `a / b / c`, and
conversely, always. `(a / b) / c` $\to_O$ `a / b / c`, and conversely, when
neither `a` nor `b` has a loose cut.

**Proof.** Without cuts, each side tries `a`, `b` and `c` in this order, each
in the state in which the choice started (F2), and matches with the first that
matches; so the outcomes, the states after them and the aborts are the same.
The inner choice has a value exactly when `b` or `c` has one, and then gives
`nil` for an alternative without one, so both sides give the value of the
alternative that matched, or `nil` when it has none and some alternative has
one, and both have no value when no alternative has one. A choice is no step
of the cost. A cut in `b` or `c` of `a / (b / c)` commits the
inner choice; the inner choice is the last alternative, so its failure fails
the outer one, as the commit of the flat choice does, and a cut in `a` commits
the outer choice on both sides. In `(a / b) / c` a cut in `a` or `b` commits
only the inner choice, and `c` is still tried, so the condition is needed; with
it, the cuts of `c` commit the outer choice on both sides. $\square$

**Counterexample.** `("a" #cut "b" / "x") / "a" "c"` matches `ac`;
`"a" #cut "b" / "x" / "a" "c"` does not.

**Law (C3) Dead Suffix.** If `a` always succeeds, the alternatives after it
can be dropped ($\to_O$) when the drop keeps the value: `a / b` $\to_O$ the
choice of `a`. Whether `a` always succeeds is decided as
in [Left Recursion](../language/parser-expressions.md#left-recursion), where
success proofs respect cut scopes, so an alternative that can fail after a
loose cut does not prove success.

**Proof.** `a` matches in every state in which it is evaluated, so the
alternatives after it are never tried, and a cut in `a` commits a choice that
matches with `a` on both sides. The success proofs are sound
([Termination](termination.md), Lemma 3). $\square$

**Counterexamples.** `_ / "b"` is one element, `nil` or the string, and the
choice of `_` none. The choice of `a` keeps a loose cut of `a` from escaping:
`(("x"? #cut "y"?) / "q") "z" / "c"` accepts `c`, and
`"x"? #cut "y"? "z" / "c"` rejects it.

**Used.** `shadowed-alternative`, case 1; the left-recursion analysis, which
leaves out choice suffixes after an alternative that always succeeds
([Left Recursion](../language/parser-expressions.md#left-recursion)).

**Law (C4) Bottom Alternatives.** A `_|_` alternative without attributes can
be dropped ($\to_O$): `a / _|_ / b` $\to_O$ `a / b`, and `_|_ / b` and
`b / _|_` are both the choice of `b`. A choice of which every alternative is a
`_|_` without attributes is $\to_O$ `_|_`.

**Proof.** A `_|_` fails at once without consuming input, binds nothing,
records nothing, has no cut and costs nothing, so the alternatives after it
are tried in the same state and with the same recorded outcome, and a choice
of only such alternatives fails as `_|_` does. Its type adds nothing to the
value of the choice, which joins the types of its alternatives
([Values](../language/parser-expressions.md#values-and-the-concrete-syntax-tree),
rule 5), so the drop keeps the value, and a choice of only `_|_` alternatives
has the type `_|_` as `_|_` has. A `_|_` that carries an `@error` attribute
records its message, so dropping it is $\equiv_V$ only. $\square$

**Law (C5) Prefix Subsumption.** An alternative `a b` after an earlier
alternative `a` can be dropped ($\to_O$) when the drop keeps the value:
`a / a b` $\to_O$ the choice of `a`.

**Proof.** When `a` matched, `a b` is not tried. When a cut in `a` committed
the choice, the choice fails on both sides. Otherwise `a` failed, `a b` is
tried in the state in which `a` started, after the alternatives between them
failed (F2), and evaluates `a` again there, which fails with the same outcome
and records nothing new (F4), so `a b` fails without evaluating `b` and
cannot abort. $\square$

More generally, an alternative `c` after an earlier alternative `a` can be
dropped ($\equiv_V$) when `c` matches in no state in which `a` fails, `c` has
no loose cut, and the drop keeps the value, as `"="` subsumes `"=="`, since
every input on which `"=="` matches begins with `"="`. *Proof:* `c` is tried
only in a state in which `a` failed without committing the choice, so `c`
fails there, undoes what it did (F2), and lets no cut escape. This is not
$\equiv_X$, since the dropped alternative records its
failure: `"=" / "=="` on `x` expects `"="` and `"=="`, and `"="` only `"="`;
`"ab" / "a" "b" "c"` on `ax` records a failure at 1, and `"ab"` at 0. The
evaluation of `c` that the drop saves can abort.

**Counterexample.** With a loose cut in `c`, `c` can commit the choice before
it fails: `"=" / #cut "==" / "x"` rejects `x`, and `"=" / "x"` accepts it.

**Used.** `shadowed-alternative`, case 2.

**Law (C6) Left Factoring.** `a b / a c` $\equiv_{E,X}$ the choice of
`a (b / c)` when `a`, `b` and `c` have no loose cut. It is $\to_O$ when
moreover `b` and `c` are each a single element with a value, so that the
tuple of `a b` has the elements of that of `a (b / c)`. More generally, a run
`a b₁ / … / a b_j` of $j \ge 2$ adjacent alternatives of a choice, none of
them with a loose cut, is $\equiv_{E,X}$ `a (b₁ / … / b_j)` in its place, and a
rest `b_t` may be empty, written `_`.

**Proof.** Let the run start in the state $\sigma$, after the alternatives
before it failed without committing the choice (F2). If `a` fails in
$\sigma$, every alternative of the run evaluates `a` there and fails with its
outcome, which records nothing new after the first (F4), and the factored
alternative fails with it; both go on with the alternatives after the run, if
any, in $\sigma$. If `a` matches in $\sigma$, the left side tries the
alternatives in order: each evaluates `a` again in $\sigma$, which matches
alike and records nothing new (F1, F4), and then `b_t` at its end and in the
state after it, which is the state in which the right side tries `b_t`. The
first `b_t` that matches gives both sides the same end, state after it and
elements; when none matches, both fail on the run and go on in $\sigma$, since
neither `a` nor a `b_t` lets a cut escape to commit the choice. A recovered
error that `a` appended is undone with each failed alternative and appended
again by the next (F2). The left side evaluates `a` up to $j$ times; the right
side once, which can lower the cost class when `a` contains a scanning source,
and makes no evaluation that the left side does not make, so the cost of the
right side is at most that of the left and their aborts are the same. An empty
rest matches at once, as the alternative that is all of `a` does after `a`.
$\square$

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

**Proof.** Both sides start `a` and `b` in the state $\sigma$ of the choice,
the second after the first failed (F2), and neither lets a cut commit the
choice when it fails. In $\sigma$ at most one of them matches. If one
matches, both sides match with it, with its end, state after it and value;
otherwise both fail. The two choices have the same alternatives, so both
have a value exactly when some alternative has one. Expressions that cannot match without consuming
input match only by consuming the character at their position first, which is
one of their first characters (H1), so two of them whose first characters are
disjoint never both match. $\square$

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

**Proof.** Let the run start in the state $\sigma$ at $p$. None of its
alternatives binds, captures or has a cut, so each fails without effect (F2)
and the next starts in $\sigma$. The run matches exactly when some
alternative matches at $p$, that is, when the code point at $p$, an invalid
byte read as U+FFFD, is in the union, which is when the class matches; then
the first alternative that matches and the class both consume that code
point, end at the same position and give a string node of its text with its
range. When none matches, both fail and the choice goes on with the next
alternative in $\sigma$. $\square$

## Repetition

**Law (R1) Never Failing.** `X*` and `X?` always match when `X` has no loose
cut. A loose cut makes them fail when an iteration fails after it
([Cut](../language/parser-expressions.md#cut)): `("a" #cut "b")* "a" "c"`
rejects `ac`, while `("a" "b")* "a" "c"` accepts it.

**Proof.** A repetition evaluates its element again while the element matches
and consumes input, and up to its maximum; `X?` evaluates it once. Each stops
when an evaluation of `X` fails, which without a loose cut commits nothing, or
matches without consuming input, and then matches with the iterations before
([Repetition](../language/parser-expressions.md#repetition)); it ends because
positions are bounded by the length of the input. $\square$

**Used.** The success proofs of
[Left Recursion](../language/parser-expressions.md#left-recursion) check loose
cuts for options and repetitions.

**Law (R2) Greedy Maximality.** `X* X` $\equiv_E$ `_|_` when `X` cannot match
without consuming input.

**Proof.** When `X*` matches up to $q$, it stopped because `X` failed at $q$
in the state after the last iteration, or because an iteration matched
without consuming input, which `X` cannot. The `X` after it is evaluated in
that same state and fails again (F4), without letting a cut escape, since the
failure that stopped `X*` let none escape. When `X*` fails, the sequence fails,
and a repetition lets no cut escape. The recorded outcome is that of
`X* _|_`, so `X* X` $\equiv_X$ `X* _|_`. $\square$

**Law (R3) Idempotence.** `X* X*` $\equiv_{E,X}$ `X*` when `X` cannot match
without consuming input, or `X` makes no binding that `X` reads.

**Proof.** If the first `X*` fails, so does `X*`. Otherwise it ended at $q$
either because `X` failed at $q$ without a cut escaping, in a state that the
second `X*` starts in, so its first iteration fails alike (F4) and it matches
nothing; or because an iteration matched at $q$ without consuming input. In
that case the second `X*` evaluates `X` at $q$ in the state after that
iteration, which differs from the state of the iteration only by its
bindings; when `X` reads none of them, `X` makes the same steps as in that
iteration (the agreement lemma of (D3)), matches without consuming input
again and binds the same values, and the second `X*` ends at $q$ after one
iteration, in the state after the first. In each case the evaluations that
the second `X*` adds repeat one of the first in the same state, or in one that
agrees on what `X` reads, so they record nothing new (F4). The value is a
tuple of two lists, not one list. $\square$

**Counterexample.** With `X = {v == 0} {v := 1} / {v == 1} "a"` written in
place, `X* X* $$` accepts `a` and `X* $$` rejects it: the empty iteration
binds `v`, and the second repetition consumes `a`. A call of a rule whose body
is `X` does not show this, because the binding ends with the call.

**Law (R4) Repetitions in a Row.** `X+ X*` $\equiv_{E,X}$ `X+` under the
condition of (R3). For an `X` that cannot match without consuming input:
`X? X*` $\equiv_{E,X}$ `X*` when no predicate or binding of the rule reads a
capture of `X` and no action of the rule reads the name of a capture of `X`
outside the repetitions in `X`; `X* X+` $\equiv_E$ `_|_` and `X+ X+`
$\equiv_E$ `_|_`. The last two are not $\equiv_X$, since the left sides
record the failure of `X`. A capture in the option belongs to the scope around
it, and one in the repetition to its iteration
([Capture](../language/parser-expressions.md#capture)), so the rewrite would
make such a name resolve to another capture: `(c:"z")? ((c:"a")? (c:"a")*) =>
$c == nil` gives `false` on `a`, and `(c:"z")? (c:"a")* => $c == nil` gives
`true`.

**Proof.** `X+ X*`: if `X+` fails, both fail alike; otherwise `X+` stopped at
$q$ as `X*` does in (R3), and the proof of (R3) applies to the `X*` after it.
`X? X*`: if `X` fails at the start without committing the option, `X?`
matches nothing and `X*` evaluates `X` again in the same state, which fails
alike (F4), as the first iteration of `X*` alone does; if a cut of `X` commits
the option, both fail; if `X` matches, it consumes input, and `X*` goes on from
its end in the state after it, as `X*` alone does after its first iteration.
So both make the same evaluations but for one repeated failure. The states
differ only in the captures that the option makes in the scope around it,
which `X*` alone makes in its first iteration instead. A predicate or a
binding of `X` names only captures of `X`, since the element of a repetition
sees only the captures of its iteration, and by the condition it names none, so
`X` makes the same steps on both sides. By the condition no predicate, binding
or action of the rule reads a name that `X` captures in the scope around it,
and the captures inside the repetitions of `X` stay in their iterations, so the
evaluations after both sides read the same captures under every name that a
predicate, a binding or an action reads.
`X* X+` and `X+ X+`: the first repetition stops at $q$ because `X` failed
there without letting a cut escape, and the first iteration of `X+` evaluates
`X` again in that state and fails alike, as in (R2). $\square$

**Law (R5) Unfolding.** `X+` $\equiv_{E,X}$ `X X*` and `X*`
$\equiv_{E,X}$ `(X X*)?` when `X` has no loose cut, (R3) holds for `X`, no
predicate or binding of the rule reads a capture of `X`, and no action of the
rule reads the name of a capture of `X` outside the repetitions in `X`. A loose
cut of the first `X` in `X X*` commits the choice around the sequence instead
of the repetition, and the first `X` captures in the scope around it, as in
(R4): `(c:"z")? c:"a" (c:"a")* => $c == nil` gives `false` on `a`, and
`(c:"z")? (c:"a")+ => $c == nil` gives `true`.

**Proof.** Both sides evaluate `X` at the start in the same state. If it
fails, `X+` and `X X*` fail, and `X*` and `(X X*)?` match nothing, with the
same outcome. If it matches and consumes input, both go on with the same
iterations from its end. If it matches without consuming input, `X+` and `X*`
stop after that iteration, while `X X*` and `(X X*)?` evaluate `X*` there,
which ends after one iteration in the same state by the proof of (R3). The
first `X` of `X X*` and `(X X*)?` makes its captures in the scope around it,
where `X+` and `X*` make them in their first iteration; as in the proof of
(R4), the condition leaves every name that a predicate, a binding or an action
reads with the same captures. $\square$

**Law (R6) Nested Repetitions.** `(X*)*`, `(X+)*`, `(X*)+` and, for an `X`
that cannot match without consuming input, `(X?)*` are $\equiv_{E,X}$ `X*`
when `X` has no loose cut and (R3) holds for `X`. The outer repetition stops
after its second iteration, which matches nothing; its list has that empty
element.

**Proof.** The inner repetition starts where `X*` starts and makes the same
iterations of `X` until it stops at $q$ (R1 for `X*`; `X+` fails only where
`X*` matches nothing, and the outer `*` then matches nothing too). If it
consumed input, the outer repetition evaluates it again at $q$, in the state
after it, where it matches nothing: `X` fails again (F4), or matches without
consuming input again by the proof of (R3). That iteration consumes nothing,
so the outer repetition stops at $q$, in the state in which `X*` stops, and
the evaluations that it adds record nothing new (F4). `(X?)*` evaluates `X`
once per iteration and stops at the first iteration in which `X` fails, which
consumes nothing, as `X*` stops there. $\square$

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
When `Y` fails, both stop at the same position, and when `Y` matches and
consumes input, both go on with `X` at its end in the state after it. A loose
cut of `Y` would commit the choice `X / Y` on the right and the repetition on
the left, and one of `X` the choice on the right and `X*` on the left, so the
condition is needed. Every evaluation that the left side adds repeats a failure
of `X` in a state that agrees on what `X` reads, so it records nothing new
(F4). $\square$

**Counterexamples.** With a nullable `X`, `"a"? ("b" "a"?)* $$` accepts `b`,
while `("a"? / "b")* $$` stops after the empty match of `"a"?` and rejects it.
With `var v int = 0` and `x = {v == 1} "a"`, `x* ({v := 1} x*)* $$` accepts
`a`: the empty match of `{v := 1}` binds `v`, and `x*` after it consumes `a`.
`(x / {v := 1})* $$` stops after that empty iteration and rejects `a`.

**Law (R8) Absorption.** `X* (X / Y)*` $\equiv_{E,X}$ `(X / Y)*` when `X`
cannot match without consuming input and has no loose cut, and `Y` stands for
any alternatives after `X`.

**Proof.** At the start both evaluate `X` in the same state. While it matches,
it consumes input, and both go on from its end in the state after it: an
iteration of `X*` on the left, an iteration of `(X / Y)*` in which `X` matched
on the right. When `X` fails at $q$, which commits nothing since `X` has no
loose cut, `X*` stops there, and `(X / Y)*` on the left starts at $q$ in that
state, where its first iteration evaluates `X` again, which fails alike and
records nothing new (F4), and then `Y`, as the right side does after `X`
failed at $q$. From there both sides are the same repetition in the same
state. The left side adds one evaluation of `X` again where it failed. With a
loose cut of `X`, a failure of `X` after its cut makes `X*` fail on the left,
and only commits the choice of an iteration on the right, which then ends the
repetition with a match: on `ac`, `("a" #cut "b")* ("a" #cut "b" / "c")*`
fails, and `("a" #cut "b" / "c")*` matches nothing. $\square$

## Lookahead

**Law (K1) Double Negation.** `!!X` $\to_O$ `&X`, and conversely, when `X` makes no binding
that lasts after it: none outside the rules that it calls and the negative
lookaheads in it, which undo their bindings. A positive lookahead keeps its bindings and
a negative one undoes them; both discard the errors recovered inside them
(V2). `!!({v := 1}) {v == 1}` fails where `&({v := 1}) {v == 1}` matches.
(`!` admits no capture.)

**Proof.** A lookahead evaluates its expression at its position, consumes
nothing, has no value, records nothing (F3), stops cuts and discards the
errors recovered inside it (V2); a positive one matches when its expression
matches and keeps its bindings and captures, a negative one matches when its
expression fails and keeps nothing
([Lookahead](../language/parser-expressions.md#lookahead)). So `!!X` matches
exactly when `X` matches, as `&X` does, and evaluates `X` once in the same
state, as `&X` does: the inner `!X` makes no step of its own. The state after
`!!X` is the state before it; after `&X` it has the bindings of `X`, of which
none lasts, and the captures of `X`, of which there are none. $\square$

**Law (K2) Stacked Lookaheads.** `&&X` $\to_O$ `&X`, `!&X` $\to_O$
`!X`, `&!X` $\to_O$ `!X` and `!!!X` $\to_O$ `!X`, and conversely, without
conditions.

**Proof.** As for (K1), each side evaluates `X` once in the same state and
matches exactly when the right side does: `&&X` and `&X` when `X` matches,
`!&X`, `&!X`, `!!!X` and `!X` when it fails. A positive lookahead around a
positive one keeps what the inner one kept, which is what `&X` keeps; every
side with a negative lookahead outermost keeps nothing, and `&!X` keeps what
`!X` keeps, which is nothing. $\square$

**Law (K3) Repeated Lookahead.** `&X &X` $\equiv_E$ `&X`, and an item `&X`
right before an item `X` of a sequence that keeps at least two items without
it can be removed ($\equiv_V$), when `X` makes no binding or capture that `X`
reads, and, for the removal, `X` has no loose cut.
`&({v := v + 1} "a") {v := v + 1} "a" {v == 1}` fails where
`{v := v + 1} "a" {v == 1}` matches. The sequence must keep two items, as for
(S3): `&X X` alone is a tuple of one element, and `X` the value of `X`, as
`x:(&"ab" "ab") {len($x) == 1}` and `x:"ab" {len($x) == 1}` show. The lookahead
stops the cuts of `X` and the item `X` does not: with `X` = `"a" #cut "b"`, on
`ac`, `&X X "z" / "a" "c"` matches by its second alternative, since `&X`
fails, while `X "z" / "a" "c"` fails, since `X` passes its cut before it fails.

**Proof.** If `X` fails in the state $\sigma$, both sides fail without
effect (F2): `&X` stops every cut of `X`, and the item `X` has no loose cut, so
neither commits a choice around it. Otherwise the second evaluation of `X` starts in the state after
`&X`, which differs from $\sigma$ only by the bindings and captures of `X` and
by its lookahead state. `X` reads none of those bindings and captures, and the
lookahead state decides only whether failures are recorded and what the
errors of `#recover` say ((A1) of the
[Memoization proof](memoization.md#assumptions)), so `X` makes the same steps
as the first time (the agreement lemma of (D3)), matches with the same end and
binds the same values: `&X &X` ends as `&X` does, and `&X X` as `X` does, with
the same state after it. The lookahead discards the errors that it recovered
(V2), so they are appended once, and it records nothing (F3), so the item `&X`
adds nothing to the outcome of `X`. $\square$

**Law (K4) Self Exclusion.** `!X X` $\equiv_E$ `_|_` when `X` has no loose
cut. It is not $\equiv_X$: the right `X` records its expected items. Grammars
use this to add expected items to a syntax error without matching anything.
The evaluations of `X` that the law drops can abort.

**Proof.** When `X` matches in the state $\sigma$, `!X` fails. Otherwise `!X`
matches and leaves $\sigma$ as it was, and `X` is evaluated in $\sigma$ outside
the lookahead, which changes only what is recorded ((A1) of the Memoization
proof), so it fails again, and lets no cut escape. Without the condition a cut
that `X` passes before it fails escapes: `(!("a" #cut "b") "a" #cut "b") /
"a" "c"` rejects `ac`, and `_|_ / "a" "c"` accepts it. $\square$

**Law (K5) Exclusion.** `!X Y` $\equiv_E$ `_|_` when `Y` matches in no state
in which `X` fails and `Y` has no loose cut, as in `!"if" "if" [a-z]*`, where
every input on which `Y` matches begins with `if`. *Proof:* as for (K4), `Y`
is evaluated only in a state in which `X` failed, so it fails there, and lets
no cut escape.
Its weaker forms decide the **words** of
[Conditions for Linear Cost](../runtime/parsing.md#conditions-for-linear-cost),
which exclude `ident = !keyword [a-z]+` after a word `"let" !idchar`.

**Law (K6) Trivial Lookaheads.** If `X` always succeeds, `!X` $\equiv_X$
`_|_`, and `&X` $\equiv_X$ `_` when `X` makes no capture or binding. If `X`
never matches, `!X` $\equiv_X$ `_`. *Proof:* by the semantics of lookaheads recalled
in (K1), `!X` fails wherever `X` matches and `&X` matches wherever `X` does,
without consuming input; a lookahead records nothing and discards its
recovered errors, `!X` keeps nothing, and `&X` keeps the bindings and captures
of `X`, of which there are none; `_` and `_|_` do the same without evaluating
anything. The success and failure proofs are sound
([Termination](termination.md), Lemma 3). Each is $\to_O$ when `X` cannot abort:
a lookahead records nothing, but an action of a rule that `X` calls runs in it,
and the rewritten form does not evaluate `X`. A shape that proves that `X`
always succeeds or never matches says nothing about the actions of the rules
that it calls: `!(A _|_)` with an action of `A` that fails aborts, and `_`
matches.

**Used.** [`useless-lookahead`](../runtime/lint.md#useless-lookahead) and its rewrite,
which removes such a positive lookahead only where the shape of `X` proves the
condition.

## First Characters

A set $S(e)$ of characters is a set of **first characters** of `e` when every
match of `e` that consumes input consumes first a character of $S(e)$. The
first characters that the classifier computes are such a set, and so is the
set of characters that satisfy a first terminal of `e` by the rules of
[First Terminals](../core-ir/attributes.md#first-terminals).

**Law (H1) First Character.** If `e` cannot match without consuming input
and the character $c$ at $p$ is not in $S(e)$, then `e` fails at $p$. If
moreover `e` has a first terminal $t$ by those rules and $c$ does not satisfy
$t$, then `e` fails at $p$ after evaluating only the nodes on the way from `e`
to $t$, and its outcome is that of $t$ at $p$.

**Proof.** A match of `e` at $p$ consumes input, so it consumes $c$ first, and
$c \in S(e)$; so `e` has no match at $p$. The second part is Lemma 11 of
[Termination](termination.md): the nodes on the way to $t$ (the first items of
sequences, captures, texts, discards and calls of rules that are neither
leaders nor Operators Rules) fail with their bodies, and record nothing of
their own. $\square$

**Used.** The choice guards of Core IR
([Guards and Optimized Forms](../core-ir/invariants.md#guards-and-optimized-forms))
skip an alternative whose
first terminal cannot match, recording the expectation of that terminal and
entering the calls of recursive rules that the evaluation would enter, so
that the nesting limit is kept ($\to_O$).

**Law (H2) Filtered First Characters.** For a unit `&L e` in which `L` is a
character class, a non-empty literal or `.`, and `e` cannot match without
consuming input, every match of the unit consumes first a character of
$S(L) \cap S(e)$, where $S(L)$ is the set of characters that satisfy the
first code point of `L`, in either case for a case-insensitive literal. When
$c$ is outside $S(L)$, the unit fails examining only $c$. A disjointness check
of a unit against its continuations may therefore use the intersection with
the first characters of `L` in place of the union.

**Proof.** The unit matches at $p$ only when `L` matches at $p$, which
consumes $c$ first, so $c \in S(L)$, and then `e` matches at $p$ and consumes
input, so $c \in S(e)$; the unit consumes what `e` consumes. When
$c \notin S(L)$, `L` fails after comparing its first code point, or its class,
with $c$, and the unit fails with it. $\square$

**Used.** Not used. The classifier takes the first characters of `&L e` as
the union of those of `L` and `e`, which is needed for a lookahead that
examines more than one character.

## Rule Calls

**Law (P1) Inlining.** A call without a binding level of a rule `A` that is
not on a left-recursion cycle, is not an Operators Rule and has no action is
$\equiv_E$ its body when the body has no loose cut, makes no binding and has
no capture. A loose cut would escape into the caller, a binding would stay
visible after it, and a capture would join the scope of the caller. The value
is that of the body, except that nodes that the body creates carry the name of
`A` with [source information](../runtime/nodes.md#source-information). The
memo, the nesting limit and the cost class can change.

**Proof.** The call evaluates the body of `A` at its position, in the
environment, lookahead state and growths of the caller and with a scope of
captures of its own ([Rule Calls](../language/parser-expressions.md#rule-calls),
[Variables](../language/predicates.md#variables)), and a call that the memo
answers has the outcome of that evaluation (the theorem of
[Memoization](memoization.md)). `A` is on no left-recursion cycle, so no growth
of its own is in progress and the body is evaluated once; a call of its value-free
twin matches as `A` does ([Evaluations of Rules](../runtime/parsing.md#evaluations-of-rules)).
The inlined body is evaluated in the same state but for the captures, which it
neither reads nor makes: a predicate of the body names only captures of `A`,
of which there are none. So both match alike and end at the same position. The
state after the call is that of the caller, since the bindings of `A` end with
the call; the body makes none, so the state after it is that of the caller
too. Neither adds a capture, and no cut escapes: the call stops every cut (T3),
and the body has no loose cut. $\square$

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
`Z` makes the same steps in the second call (the agreement lemma of (D3)),
which ends at $q$ as in the proofs of (R3) and (R7). The growths in progress at
$q$ are those of the caller in both, since `Z` calls no rule of a cycle. The
second call records the failure of `Z` at $q$ again, which is already recorded
(F4), and its state after it is the caller's, as after the first call. It
repeats the cost of that last attempt, which is not a constant: a `Z` that
scans an unterminated comment before failing scans it again. Predicates over
captures, captures and reads of variables that `Z` does not bind are allowed:
the captures of `Z` belong to its iterations. $\square$

**Counterexample.** With
`w = ({v == 0} "b" {v := 1} / {v == 0} "a")*`, `w w $$` accepts `ba` and
`w $$` rejects it: the first call stops at `a` because it bound `v`, and the
second call starts with the caller's `v`. In the unrolled form a binding of `Y`
that `X` reads does the same: with
`w = ({v == 0} "a")* ("b" {v := 1} ({v == 0} "a")*)*`, `w w $$` accepts `aba`
and `w $$` rejects it.

**Law (P3) Self-Annihilating Rules.** `A A` $\equiv_E$ `_|_` when the body of
`A` is `Z+` with a `Z` as in (P2) that cannot match without consuming input.
`[ \t\r\n]+` is such a body.

**Proof.** If the first call fails, so does `A A`. Otherwise it stopped at $q$
because `Z` failed there, and the second call evaluates `Z` at $q$ in a state
that agrees with that one on what `Z` reads, as in (P2); so `Z` fails again,
`Z+` fails, and so does the second call, as in (R4). A call stops every cut.
$\square$

**Law (P4) Settled Rules.** A rule `A` is **settled** when a call of `A` at
the end of a match of `A` examines at most a constant number of characters
and its outcome depends only on the position and the variables that `A`
reads. Rules of the shapes of (P2) and (P3) whose `Z` (or `X` and `Y`) is a
**bounded terminal**, built only of literals, classes, `.`, sequences,
choices, groups and repetitions with an upper bound, are settled. A `Z` that
scans further is not: in
`ws = ([ \t] / "/*" (!"*/" .)* "*/")*`, a second call at the end of a match
that stopped before an unterminated comment scans the comment to the end of
the input again. `s_indent = s:" "* #atomic {len($s) == n}` is
settled but not idempotent: the second call matches nothing and succeeds only
when `n` is 0. `[ \t]+ / ^` is settled: after spaces, both alternatives fail
at once, since a position after a space is not the beginning of a line, so
`A A` fails where `A` matches spaces and is not `A`.

**Proof.** By the proofs of (P2) and (P3), a call of `A` at the end $q$ of a
match of `A` evaluates `Z` at $q$ once, and for the unrolled form `X` once,
`Y` once and, when `Y` matches without consuming input, `X` once more, and
then stops. A bounded terminal examines at most a constant number of
characters, the longest input that its literals, classes and bounded
repetitions can examine, and it reads no variable and calls no rule, so its
outcome depends only on the position. $\square$

The strict mode of the exclusion of trivia calls does not rest on (P4): it
accepts a trivia rule whose body calls rules, which (P4) does not cover, when
no part of the body contains a scanning source. A dropped call repeats the
final, failing attempts of the parts where the first call ended.
[Lemma 1](linear-cost.md#lemma-1-local-cost) of the Linear Cost proof bounds
the steps of those attempts in the body itself, but not in the rules that they
call: one attempt of a part that calls `t = "(" t ")" / "x"` can nest calls of
`t` as deep as the input. The body evaluations of those nested calls are not
repeated per dropped call, by the amortized bound of
[Lemma 3 (Body Evaluations)](linear-cost.md#lemma-3-body-evaluations) of the
Linear Cost proof, which holds in the [Setting](linear-cost.md#setting) of that
proof, where every rule that the start rule reaches meets conditions 1 to 5 and
$K$ and $\hat{n}$ are as defined there: in a parse, the body evaluations of
memoized rules that are neither growth steps nor in a context of growths are at most
$6 \cdot |\text{rules}| \cdot |\text{levels}| \cdot K \hat{n}$ in all. That bound
does not rest on the memo answering every repeated call, since a first evaluation
may leave no result in the memo
([Evaluations of Rules](../runtime/parsing.md#evaluations-of-rules)). The calls
and the body evaluations of the rules that are not memoized are bounded by
[Lemma 2](linear-cost.md#lemma-2-calls) and
[Lemma 10](linear-cost.md#lemma-10-rules-that-are-not-memoized). So a dropped call
adds a constant to the total of that bound, and not a depth of the input.

## Cut

**Law (T1) Redundant Cut.** `a #cut b / c` $\equiv_V$ `a b / c` when no
state in which `a` matches lets `c` match, that is, `a` and `c` are exclusive
after the prefix. It is not $\equiv_X$: with the cut, `c` is not attempted and
records nothing, and the evaluation of `c` that the cut saves can abort. The
cut can lower the cost class, since `c` no longer starts again inside the
input that `a b` examined.

**Proof.** Both sides evaluate `a` in the state $\sigma$ of the choice. If it
fails, the cut is not reached, and both try `c` in $\sigma$. If it matches, both
evaluate `b` in the same state, and a cut of `b` commits the choice on both
sides; if `b` matches, both match alike, with the same elements, since a cut
has no value and both sequences have the items `a` and `b`. If `b` fails, the
left side fails, and the right side tries `c` in $\sigma$, in which `a` matched,
so `c` fails without effect (F2); a cut of `c` commits a choice that fails on
both sides. $\square$

**Law (T2) Harmless Cuts.** A cut that ends an alternative, `a #cut / b`, and a
cut that is loose in the last alternative of a choice, `a / b #cut c` or
`a / -(b #cut c)`, give the same match, end, captures and recorded outcome
($\equiv_{E,X}$) as the same expressions without the cut: nothing can fail
after the first, and no alternative follows the second. A cut at the start,
`#cut a / b`, is $\equiv_{E,X}$ the choice of `#cut a`: `b` is never
attempted. It is $\equiv_{E,X}$ the choice of `a`, since the cut is now loose in
the last alternative, and `a` itself when `a` has no loose cut; otherwise a cut
of `a` would escape, as for (C0).

**Proof.** A cut matches, consumes nothing and commits the innermost choice,
option or repetition around it ([Cut](../language/parser-expressions.md#cut)).
After a cut that ends an alternative nothing in the alternative can fail, so
the commit never makes the choice fail where it would go on. After a cut that
is loose in the last alternative no alternative is left, so the commit makes
the choice fail exactly when the last alternative fails, as it does without
the cut. A cut at the start of an alternative commits the choice before the
alternative examines anything, so the later alternatives are never tried. In
each case the evaluations are the same on both sides. $\square$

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

**Proof.** A recovery evaluates `e`; when `e` matches, nothing else happens,
and the recovery ends with the outcome of `e`. When `e` fails, the recovery
records the error and evaluates `s` from the start of `e`, and it recovers
only when `s` matches and consumes input; otherwise it fails as `e` does
([`#recover`](../language/pragmas.md#recover)). An `e` that always succeeds
never fails, so `s` is never evaluated and the recovery costs what `e` costs.
An `s` that cannot consume input never makes the recovery apply, so the
recovery fails exactly where `e` fails, with what `s` did undone (F2), and a
cut that `e` passes commits the same choice with and without the recovery,
since a recovery is not a choice; an `s` without a loose cut commits nothing.
$\square$

**Law (V2) Recovery in a Lookahead.** A lookahead, positive or negative,
discards the errors recovered inside it when it ends: `&X` matches where `X`
matches by recovering, and appends no recovered error. So the recovered
errors of a lookahead are never observable, and (K1) and (K3) hold, under
their conditions, for an `X` that recovers. This is the rule of
[`#recover`](../language/pragmas.md#recover): the end of a lookahead removes
the errors of the recoveries in it.

## Labels and Annotations

**Law (L1) Labels.** `e @error(m)` $\equiv_E$ `e` and
`e @diagnostic(name=n)` $\equiv_E$ `e`. They are $\equiv_V$ when no recovery
around them records the failure that the label changes.

**Proof.** A label changes only the expectations and messages that a failure
of `e` records; it does not alter matching, backtracking, recovery, captures,
values or spans ([`@error`](../language/attributes.md#error),
[`@diagnostic`](../language/attributes.md#diagnostic)), and it stops no cut.
The error that a recovery around it records quotes the recorded failure, so a
recovered error can differ. $\square$

The [cost view](../runtime/parsing.md#cost-view) keeps labels: they decide
where the parser keeps repetition runs, and so the cost.

**Law (L2) Annotations Without Effect on Matching.** `-e` $\equiv_E$ `e`,
`e #atomic` $\equiv_E$ `e`, and `x:e` $\equiv_E$ `e` when no predicate or
action reads the capture `x`.

**Proof.** A discard and an `#atomic` evaluate `e` and match where it
matches; they differ from `e` only in their value and in calling the
value-free twins of the rules that `e` calls, which match as the rules do,
with their predicates and bindings reading the same values
([Evaluations of Rules](../runtime/parsing.md#evaluations-of-rules)).
Neither admits a capture inside it
([Capture](../language/parser-expressions.md#capture)), so neither makes one,
and neither stops a cut. A capture evaluates `e` and sets `x`; the captures
after it differ from those after `e` only under `x`, which nothing reads. The
aborts can differ, since a twin runs no action, which $\equiv_E$ allows.
$\square$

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
| N1 | O; E for a sequence of one item other than `_|_`, and for a choice of one alternative without the same value alone | Splice groups of sequences and sequences into sequences; flatten right-nested choices; flatten left-nested choices without loose cuts; replace a sequence of one item by the item; replace a choice of one alternative by the alternative when it has no loose cut | S1, S4, C2, C0 |
| N2 | O | Drop the alternatives after one that always succeeds or begins with a cut | C3, T2 |
| N3 | O; E for subsumption | Drop an alternative equal to an earlier one, or one that is an earlier one followed by more items; at level E, drop one that an earlier one subsumes | C1, C5 |
| N4 | O | Drop `_|_` alternatives without attributes, and replace a choice left with none by `_|_`; drop the items after a `_|_` item of a sequence | C4, S1, S2 |
| N5 | O | Canonicalize stacked lookaheads: `&&X` and `!&X` to `&X` and `!X`, `&!X` to `!X`, and `!!X` to `&X` | K1, K2 |
| N6 | O | Drop harmless cuts and recoveries that never fire; a sequence left with one item or none becomes a sequence of it, and a recovery that makes its expression one element stays | T2, V1 |
| N7 | E | Remove `@error` and `@diagnostic`; remove `#atomic`, discards and captures that no predicate or action reads | L1, L2 |
| N8 | E | Merge runs of single-character alternatives into one class | C9 |
| N9 | E | Replace `X* X*` by `X*`, `X+ X*` by `X+`, `X? X*` by `X*`, `X X*` by `X+` | R3, R4, R5 |
| N10 | E | Flatten nested repetitions | R6 |
| N11 | E | Replace `X* (Y X*)*` by `(X / Y)*`, and `X* (X / Y)*` by `(X / Y)*` | R7, R8 |
| N12 | E | Replace `!X X` by `_|_` for an `X` without a loose cut; left-factor a run of alternatives by their shared prefix | K4, C6 |
| N13 | E | Inline calls of rules that (P1) allows and that are on no call cycle | P1 |

Every law that a rule cites is proved ([Catalog](#catalog)). The
implementation applies only the first part of N7, which removes labels (L1),
and only in views for analyses of matching; the
[cost view](../runtime/parsing.md#cost-view) applies neither N7 nor N13.

**Subsumption.** N3 drops an alternative `c` that an alternative `a` kept
before it **subsumes**: `a` is evaluated again cheaply, in the sense of
[Cost View](../runtime/parsing.md#cost-view), and `c` is `a` (C1), `c` has the
items of `a` followed by more items (C5), or `a` and `c` are case-sensitive
literals and the text of `a` is a proper prefix of the text of `c` (the general
form of (C5): `c` matches in no state in which `a` fails, and a literal has no
cut). The comparison is by shape: two items are the same when they print the
same.

N8 is level O when the merged class keeps the expected items of the
alternatives it replaces, which Core IR can represent by giving the class the
list of expectations that it records.

**Termination.** Weigh an expression by its nodes: a choice weighs 1, a
sequence 2, `_` 4 and every other node 5, and a group is no node. Then every
expression that the strategy below meets as an item of a sequence weighs at
least 4: it is no sequence, since N1 splices the sequences of a sequence
before the sequence is rewritten further, and a choice has at least one
alternative, since the grammar writes none without one and N4 turns a choice
left with none into `_|_`. Every rewrite
but N13 lowers the weight of the expression that it rewrites, and so of the
body:

- Most remove a node and add none: the splices and the choices or sequences
  of one part of N1, the drops of N2, N3, N4, N6 and N7, N5, the first repetition
  of N9 that `X* X*`, `X+ X*` or `X? X*` loses, the `X` that `X X*` loses, the
  repetition that N10 removes, and the absorption of N11.
- N4 replaces a choice whose alternatives are all `_|_` by `_|_`: it removes
  the choice and at least one `_|_`, and adds one `_|_`.
- N6 replaces a cut that is a whole expression by `_`, which lowers its weight
  from 5 to 4.
- N8 replaces at least two leaves, each of weight 5, by one class.
- The unrolling of N11 replaces `X* (Y X*)*` by `(X / Y)*`: it drops a copy of
  `X`, two repetitions and the sequence around `Y X*`, $10 + 2$ at least, and
  adds a choice and, when `Y` has several items, the sequence of its items,
  $1 + 2$ at most.
- N12 replaces `!X X` by `_|_`, which weighs less than the two copies of `X`.
- Left factoring (N12) replaces a run of $j \ge 2$ alternatives
  `p b₁ / … / p b_j`, each a sequence of at least two items, by
  `p (b₁ / … / b_j)`. It drops $j - 1$ copies of the prefix `p` and the
  sequence around each, $(j - 1)(2 + w_p)$, where $w_p$ is the weight of the
  items of `p`, and adds one choice and, for each rest, a sequence of weight 2
  when it has several items, a `_` of weight 4 when it has none, and nothing
  when it has one. Every item weighs at least 4, so $w_p \ge 4$. Without an
  empty rest the weight falls by at least $6(j - 1) - 1 - 2j = 4j - 7 \ge 1$.
  A rest is empty only when its alternative is the prefix, which then has at
  least two items, so $w_p \ge 8$, and the weight falls by at least
  $10(j - 1) - 1 - 4j = 6j - 11 \ge 1$. Lighter weights for the sequence or
  `_` do not do: with a sequence and `_` of weight 1, factoring
  `_ a b / _ c d` into `_ (a b / c d)` adds a node in place of the one it
  drops.

N13 replaces a call by the normal form of the body of the called rule, and
inlines only rules that are on no call cycle. Number the strongly connected
components of the call graph so that a component calls only components of
lower numbers, and give a call the number of the component of the rule that it
calls. The inlined rule is alone in its component, so its body calls only
components of lower numbers: N13 replaces one call by calls of lower numbers,
and the multiset of the numbers of the calls decreases in the multiset order.
No other rule adds a call: N11 and N12 drop copies and duplicate none.
Inlining a rule on a cycle would not end: with `A = "(" B ")" / "x"` and
`B = "[" A "]" / "y"`, each inlined body holds another call of `A`, and with
`A = "(" B B ")" / "x"` the calls double with each inlining. The order that
compares first that multiset and then the weight is well founded, and every
pass of the strategy that changes the body lowers it, so rewriting
terminates.

### Strategy

The rules are not confluent: two orders of rewriting can reach two different
expressions to which no rule applies. So the **normal form** of a body is
defined as the result of one fixed strategy, the one that the
[cost view](../runtime/parsing.md#cost-view) runs. The strategy applies the
rules of a **selection**: the cost view selects N1 to N6 and N8 to N12, and a
view for an analysis of matching adds N7, of which it applies only the removal
of labels, and N13. Every rewrite applies only under the conditions of the law
that it cites and the further conditions of
[Cost View](../runtime/parsing.md#cost-view) (an expression free of value
conditions, an `X` that repeats safely, an expression evaluated again cheaply,
a bounded terminal), which the strategy checks on the expression as the
earlier rewrites left it.

1. **Order.** The body is rewritten from the inside out: the parts of an
   expression are rewritten first, then the expression itself, by the step of
   its kind below. A part is rewritten once per pass; when the step of an
   expression builds a new expression, its parts are rewritten in the next
   pass.
2. **Sequence.** Each item is rewritten, in order, and an item that becomes a
   sequence is replaced by its items (N1). Then the adjacent pairs of items
   are rewritten from left to right. At each pair the strategy tries, in this
   order, `X* X*` and `X+ X*` (N9), `X X*` (N9), `X? X*` (N9), the absorption
   `X* (X / Y)*` (N11), the unrolling `X* (Y X*)*` (N11) and `!X X` (N12),
   and applies the first that applies. After a pair is replaced by one item,
   the strategy goes back by one pair, to the pair of that item and the item
   before it. Then N4 drops the items after the first `_|_` item, and N1
   replaces a sequence that is left with one item by the item.
3. **Choice.** Each alternative is rewritten, in order, and an alternative that
   becomes a choice is replaced by its alternatives (N1) when it is the last
   alternative or none of its alternatives has a loose cut. Then, for each
   alternative in order: N4 drops it if it is `_|_`; N3 drops it if an
   alternative that is kept before it subsumes it; otherwise it is kept, and
   N2 drops all that follow it if it always succeeds or begins with a cut.
   Then N6 drops the loose cuts of the last alternative, outside the skips of
   recoveries, and then the cut that ends each alternative; N8 merges each run
   of single-character alternatives; and N12 left-factors runs from the first
   alternative on: a run starts at an alternative of at least two items and
   takes the alternatives after it, as long as each has at least two items and
   begins with the same item, and the run is factored by the longest prefix
   that all its alternatives share when it has at least two alternatives and
   that prefix is evaluated again cheaply; otherwise the next run starts at the
   next alternative.
   Last, a choice left with no alternative becomes `_|_` (N4); a choice left
   with one alternative that still has a loose cut, which can only be in the
   skip of a recovery, stays as it was written, with none of the rewrites of
   its parts, since the cut would otherwise commit the construct around the
   choice; and a choice left with one other alternative becomes it (N1).
4. **Other expressions.** A repetition applies N10 after its element; an
   option rewrites its element; a lookahead applies N5 after its expression; a
   recovery applies V1 of N6 after its expression, and its skip stays as
   written; a label applies N7 after its expression; a capture, a discard, an
   `#atomic` and a stream rewrite their operand; and a call applies N13.
   Terminals, predicates, bindings, `#missing`, Operators Rules and calls
   that a level makes stay as they are written.
5. **Inlining.** N13 replaces a call that makes no binding level, outside a
   value that a predicate reads, by the normal form of the body of the called
   rule when the rule is inlinable. (P1) allows it, since the rule has no
   action, is not an Operators Rule and is on no call cycle, so on no
   left-recursion cycle, and its body has no binding, capture or cut that the
   call would delimit. The strategy adds conditions that (P1) does not need:
   the rule is not memoized and not a start rule, and its body has no
   Operators Rule, stream, recovery, `#missing` or nest. The strategy
   computes that normal form once per rule, in the context of the rule itself,
   as for the body of the rule (in a rule whose value a predicate reads, the
   rewrites that change values stay off), and only after the normal forms of
   the inlinable rules that the body calls, so that no normal form is computed
   while another one is.
6. **Passes.** The whole body is rewritten again, by steps 1 to 5, until a
   pass no longer changes it, for at most 64 passes. A body that still changes
   after them is left as the last pass leaves it, which is not a normal form;
   every rewrite preserves its relation, so the laws that it decides are still
   sound.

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

### Normal Forms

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
than `!!X` for an `X` that makes a binding that lasts after it (K1); `!!!X`
is reduced whatever `X` binds, since `!X` makes no binding that lasts.

**Decided laws.** On the normal form that the strategy gives, the following
are decided by the shape. Each decision is sound; it can miss a body whose
normal form has another shape, as in the examples above.

*Proof of soundness.* Each rewrite preserves $\equiv_E$ in its context, by its
law and the congruence lemma, but for the reshaped values that actions read
([Cost View](cost-view.md), Lemma 1 and No rebinding). The strategy applies a
rewrite that changes a value only where no predicate or binding reads it, and
the values that only actions read change shape and nothing else: a rewrite never
makes a name that a predicate, a binding or an action reads resolve to another
capture. That is why N9 does not apply (R4) and (R5) to an `X` whose capture an
action reads in the scope around `X`: in `(c:"z")? c:"a" (c:"a")* => $c == nil`
and `(c:"z")? ((c:"a")? (c:"a")*) => $c == nil`, which give `false` on `a`,
the rewritten `(c:"a")+` and `(c:"a")*` would give `true`. The cost of the
actions that read reshaped values is bounded in [Cost View](cost-view.md#scope)
and by [Lemma 18](linear-cost.md#lemma-18-reshaped-values) of the linear cost
proof, and matching does not depend on them, since predicates and bindings
decide it. So the normal form $b'$ of the body $b$ of a rule `A` matches as $b$
does there. A call of `A` reads of its body only the match and the end: the
bindings and the captures of the body end with the call, and a call stops
every cut. So the calls of `A` with body $b$ and with body $b'$ match alike and
end alike, and a law of (P2) or (P3) that the shape of $b'$ proves holds of the
calls of `A` with $\equiv_E$, and with $\equiv_{E,X}$ where the rewrites keep
the recorded outcome as well. Whether a rule is settled (P4) is a matter of cost, which
$\equiv_E$ does not keep, so it is not decided by the normal form. A dropped alternative is dead by the law of the rule
that drops it. The first characters of $b'$ are first characters of $b$, since
both match the same inputs from each state. $\square$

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

### Cost View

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
  cheap to make again: it calls only memoized rules outside left-recursion cycles, or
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
