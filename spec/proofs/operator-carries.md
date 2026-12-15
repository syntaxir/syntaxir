# Operator Carries

Arata Furukawa · Last revised 2026-12-15

This proof shows that the levels of an [Operators Rule](../language/operators-rule.md) that end at one position
may share one evaluation there, as [Expressions That Repeat
Cost](../runtime/parsing.md#expressions-that-repeat-cost) states. A level that takes the settled outcome that an
inner level computed at the position, instead of evaluating the `skip` and the operator parts again, continues with
the outcome that the evaluation again would give: the same success, end, value, recovered errors, insertions, farthest failure and
expected items. It does so as a case of the induction of the [Memoization
theorem](memoization.md#theorem-memoization-never-changes-the-result): the comparison is with the parse that
evaluates everything, and it asks nothing of what the memo holds, which a carry can change. It also shows that the
parse counts the insertions and the recovered errors of a shared attempt once, and records them on its path as an
application of the attempt does. The proof covers parses with and without the insertion of
[`#missing`](../language/pragmas.md#missing) tokens.

*Amended 2026-12-15.* A right operand that failed is not parsed again at the levels around it because each of them
refuses its part by the rule on [operators after a right
operand](../language/operators-rule.md#parsing-rules), not because a level takes a failure recorded in the carry.
Lemma 4 shows what that rule decides.

## Setting

Fix a grammar, a start rule, a position unit, an input, whether the parse records expectations, and whether it
inserts missing tokens. Outcomes, their recording, keys and entries, and the operation $\cdot$ on farthest failures
and expected items are those of the [Memoization proof](memoization.md#setting).

**Insertion paths.** In a parse that inserts missing tokens, the **insertion path** is the sequence of insertions
recorded on the current candidate path ([`#missing`](../language/pragmas.md#missing)), in the order in which they
were recorded. Each recording of an insertion on the path is an **event** of its own: an insertion by a literal, the
application of an attempt that holds insertions, a reused result that records its insertions again, and the
installation of the insertions of a growing seed each record new events, even of a literal site, activation and position that an earlier, removed event held. Events are added only at
the end of the path, and backtracking removes them only from the end; an event once removed is never on the path
again. The **newest event** is the last event of the path, or none when the path is empty. In a parse that inserts no
tokens the path is always empty.

*Fact.* If the newest event is the same at two times $t_1 \le t_2$, the path is the same at both. *Proof.* If the
path is empty at both times, it is the same. Otherwise let $e$ be the newest event. It was recorded once, at a time
$t_0 \le t_1$, at the end of a path $S$. It is on the path at $t_2$, so it was not removed between $t_0$ and $t_2$,
since it would not have come back. While $e$ is on the path, nothing before it changes, since changes happen only at
the end, after $e$. So the path is $S\,e$ at both times. $\square$

**State.** The **state** of an evaluation is the state of the invariant (I1) of the Memoization proof (its
position, the values of the variables, the captures, the lookahead state, and the open growths with their current
results), together with its **nesting**, the number of nested evaluations that count against the [nesting
limit](../runtime/parsing.md#limits) around it, the start of the activation that its `#missing` literals insert for, and the insertion path. Two states are the same when these are;
two insertion paths are the same when their events hold the same literal sites, activations and positions in the same order, and
the identity of the events enters only the carry. The number of attempts charged to the budget of missing tokens is
not part of the state: no step reads it but the check against the limit, which stops the parse
([`#missing`](../language/pragmas.md#missing)).

**Same outcomes.** Two outcomes are **the same** when they are equal, the events that they append to the insertion
path holding the same sites, activations and positions in the same order, or, in lookahead state $1$, when they
agree as the invariant (I1) of the Memoization proof allows there. In lookahead state $1$ an evaluation records no
farthest failure and no expected item, by assumption (A1) of that proof, and no literal inserts.

**Levels and rounds.** Take an evaluation $E$ of an Operators Rule expression, and its levels, heads and rounds, as
the claim *Operators Rules* of [Lemma 4 of the Linear Cost proof](linear-cost.md#lemma-4-scanned-cost) defines
them. The **settled outcome** of a round at $q$ is what it computes before it decides anything: the outcome of the
`skip` from $q$; the longest match among the outcomes of the infix and postfix operator parts from the end of the
`skip`, the first declared among those of equal length, or none, together with the outcome of its part; and whether
a part failed after passing a cut. A round then makes the **checks** of its level with the settled outcome: whether
its level admits the selected part by its minimum binding level, by the associativity of the operator that it
applied last, and by its **bound**: the binding level of the infix operator that it applied last, one less for a
`right` operator, or of the prefix operator at its start, or none after a postfix operator or an operand; and whether
an application would consume no input ([Parsing Rules](../language/operators-rule.md#parsing-rules)). Computing the settled outcome leaves the state as it
found it: the end of the `skip` and the outcome of each part are kept in the settled outcome, each part is tried from
the end of the `skip` on the path and in the environment that the round began with, and the events, the recovered
errors and the bindings of the selected part are recorded only when a level applies it.

**Steps and the running record.** The **steps** of $E$ are what its levels do in order: the evaluation of the `skip`
and of a prefix part or an operand line at the head of a level, the computing of the settled outcome of a round, the
checks of a round, and the application of a part with its action. The parse of the right operand of a prefix or an
infix part is a level of $E$, made of steps of $E$, and not a call. Every step records the farthest failure and
expected items of what it evaluates, and its examined range, into the result of $E$, through the levels around it.
The operation $\cdot$ and the hull are associative ([Skip Runs](skip-runs.md#setting)), so however the levels are
nested, the result of $E$ holds at each time its **running record**, the combination in order of everything that its
steps have recorded so far, and its **running range**, their hull. A level that fails keeps what it recorded, as
every failure does. The outcome of $E$ holds the running record and the running range at its end.

**The carry.** $E$ keeps a **carry**: the position $q$ of the last round of $E$ that evaluated its settled outcome,
that outcome, the nesting at which the round ran, the newest event of the insertion path when it began, and the
**environment** when it began, by its identity. An assignment that gives a variable another value makes a new
environment, one of a value equal to the one the variable holds keeps it (`env.bind`), and backtracking restores the
environment that was in place, so the environment is the same at two times exactly when no assignment between them
gave a variable another value other than one that a backtrack undid; the same environment holds the same value for
every variable. A round of $E$ at $q$ **takes the carry** when
the carry is at $q$, the round runs at a nesting no deeper than the carried one, the newest event of the insertion
path is the carried one, and the environment is the carried one; it then makes its checks with the carried
settled outcome. Any other round evaluates its settled outcome and replaces the carry. Before a level parses the
right operand of the selected infix part, it saves the carry; when that right operand fails, it restores the saved
carry. When $E$ backtracks to a position before $q$, it clears the carry. The implementation also records the failure
of that right operand in the restored carry, for a level that would parse it again, and never takes it, since every
such level refuses the part by its bound first (Lemma 4). The carry belongs to $E$: a call of a rule saves the carry of the
evaluation that makes it and restores it when the call returns, so no carry passes into an evaluation of an
Operators Rule expression that the call makes, or out of one. Taking the carry evaluates
nothing, so it attempts no insertion and charges nothing to the budget of missing tokens.

**The two parses.** $\mathcal{R}$ is the reference parse of the [Memoization proof](memoization.md#setting): it
evaluates every call, the settled outcome of every round and every right operand that a level selects, as the
[language chapter](../language/operators-rule.md) defines the rule, and answers a call only with the current result of
an open growth. It keeps no memo and no carry. $\mathcal{P}$ is a parse that keeps the carries, as the specification
defines the parse, and that may answer calls without evaluating them: from its memo under the conditions of the
Memoization proof, or from the entries and records of a [Document](documents.md). Which results $\mathcal{P}$ stores
depends on the calls that it has made ([Evaluations of Rules](../runtime/parsing.md#evaluations-of-rules)), and a
round that takes the carry makes none of the calls of the evaluation that it stands for, so a parse with carries and
a memoized parse without them can hold different entries. The proof therefore compares $\mathcal{P}$ with
$\mathcal{R}$, in which nothing is stored, and never two memoized parses with each other.

**The invariant.** The Memoization theorem shows by induction, for each evaluation $x$ of a memoized parse, (I1) that
the outcome of $x$ is the outcome that $\mathcal{R}$ gives the same expression or call evaluated in the same state,
and (I2) that its examined range contains the range of that evaluation in $\mathcal{R}$; its (I3) says that every
entry is sound. Here the state is the one above, and the outcomes are the same in the sense above. This proof adds
**(I4)**: $x$ charges at most the attempts that $\mathcal{R}$ charges for that evaluation.

**Scope.** The proof covers a parse that no limit stops, as the Memoization proof does. The [nesting
limit](../runtime/parsing.md#limits) is discussed after the theorem. A round that takes the carry charges no
attempt to the budget of missing tokens where the evaluation that it stands for may charge some, so $\mathcal{P}$
and $\mathcal{R}$ are compared where the budget does not stop $\mathcal{R}$, and the theorem bounds the attempts
of $\mathcal{P}$ by those of $\mathcal{R}$. $\mathcal{P}$ is the parse that the specification defines, so whether
the budget stops a parse is decided by $\mathcal{P}$.

## Lemma 1 (Recording Twice)

Let $o$ be recorded into $c$, and let the result be combined with any $x$. Then recording $o$ again changes nothing:
$(c \cdot o \cdot x) \cdot o = c \cdot o \cdot x$, and the same holds of the examined range under the hull. Here
$o$ is any farthest failure with its expected items, also the combination of several that were recorded one after
another, and $x$ is the combination of everything recorded after it.

*Proof.* Let $(g, Y) = c \cdot o \cdot x$ and $o = (f, X)$. The operation keeps the largest farthest failure, so
$g \ge f$. If $g > f$, $(g, Y) \cdot o = (g, Y)$. If $g = f$, every combination after $o$ that kept the position $f$
kept the items it had and appended only items not yet present, and none raised the position, so every item of $X$
is in $Y$, and $Y \mathbin{\Vert} X = Y$. The hull is idempotent, associative and commutative, so
the range absorbs a range that it already contains. $\square$

## Lemma 2 (Determinism)

In $\mathcal{R}$, let $x_1$ and $x_2$ each be the evaluation of one expression, the computing of the settled outcome
of a round of one Operators Rule expression, or the parse of the right operand of one part with one minimum binding
level, and let them begin in the same state, except that the nesting of $x_2$ may be shallower. Then $x_1$ and $x_2$
have the same outcome, with values that agree, record the same farthest failure and expected items and the same
examined range, append events with the same sites, activations and positions, charge the same number of attempts,
and leave the same state, or abort with the same run-time error, and no call inside $x_2$ is deeper than its
counterpart inside $x_1$, the call that the same steps reach.

*Proof.* By induction on the steps of the evaluation, as the language chapters define them; they are finitely many
([Termination](../runtime/parsing.md#termination)). Each step reads the input at the position, the state, and the
outcomes of the steps and calls before it, and the definitions of
[Evaluation](../language/parser-expressions.md#evaluation), of the pragmas, of the
[Operators Rule](../language/operators-rule.md#parsing-rules) and of the actions make its result a function of those:
an action or a predicate reads the values and the captures, which are equal or agree (the Memoization proof, *Actions
on agreeing values*); a lookahead runs in a lookahead state of its own; a call of a leader at the position of an open
growth reads its current result, which is part of the state; and a literal that may insert its text inserts it
exactly when it does not match and no event of the path holds its site, its activation and its position, and then
charges one attempt and records a new event at the end of the path. The nesting decides only whether the nesting
limit stops the parse, and the number of attempts only whether a `MissingTokenLimitError` does, both outside the
setting. $\mathcal{R}$ answers no call from an entry or a record, so a call inside $x_2$ is evaluated as its
counterpart inside $x_1$ is; it starts in the state of its counterpart, by the induction, so it has the same outcome,
by the induction applied to the body of the rule. The nesting of each call is the nesting of the state plus the calls
around it, so no call inside $x_2$ is deeper than its counterpart. $\square$

## Lemma 3 (Rounds at One Position Begin Alike)

In $\mathcal{P}$, let a round $r_2$ of an evaluation $E$ of an Operators Rule expression take the carry at $q$. Then
the carry was set by a round $r_1$ of $E$ that computed its settled outcome at $q$, and $r_2$ begins in the state in
which $r_1$ began, as far as computing a settled outcome reads the state, at a nesting no deeper.

*Proof.* The carry is at $q$. Only a round that computes its settled outcome makes a carry, at its own position
and with what it began with; saving and restoring a carry change nothing that it holds; and a
call saves and restores the carry of the evaluation that makes it, so no round of another evaluation makes the carry
of $E$. So the carry that $r_2$ takes was made by a round $r_1$ of $E$ that computed its settled outcome at $q$.
Compare the states in which $r_1$ and $r_2$ begin.

- The position is $q$ at both.
- The environment at $r_2$ is the carried one, that of $r_1$, so every variable has the same value at both.
- Computing a settled outcome reads no capture of the levels: the `skip` holds no capture
  ([`skip`](../language/operators-rule.md#skip)), and the captures of an operator part are local to its line
  ([Whole-Rule Action](../language/operators-rule.md#whole-rule-action)), so each part begins without captures.
- The lookahead state is the one of $E$ at both.
- The open growths and their current results are the same. A round of $E$ is a step of $E$ and lies in no call that
  $E$ makes, so every growth that an evaluation between $r_1$ and $r_2$ opened belongs to a call that returned
  before $r_2$. The growths open around $E$ stay open while $E$ runs, with the results that they had, since a
  current result changes only between two steps of its growth and $E$ lies within one.
- The insertion path is the same, by the Fact of the Setting, since the newest event at $r_2$ is the carried one,
  that of $r_1$.
- The activation that the `#missing` literals of the lines insert for is the one of the rule whose expression $E$
  parses ([`#missing`](../language/pragmas.md#missing)), at both.
- The nesting of $r_2$ is no deeper than the carried one, that of $r_1$. $\square$

## Lemma 4 (What the Bound Decides)

In a parse that follows the [Parsing Rules](../language/operators-rule.md#parsing-rules), let a level $\Lambda$ of
$E$ end at $q$ before a selected part $X$ whose binding level is more than its minimum $m$, and let the level around
it go on at $q$ after the right operand or the prefix operand that $\Lambda$ parsed, with $X$ binding more tightly
than its bound, so that it refuses $X$. Then $\Lambda$, or a level nested in it that ended at $q$, ended before $X$
for one of four reasons: (a) the right operand of $X$ failed and $X$ passed no cut; (b) $X$ is an `infix none`
operator of the level of the last operator that the level applied; (c) $X$ matched no input at the start of a right
operand of an operator part that matched none; (d) the level applied an infix operator that consumed no input. In
cases (a) and (b), applying $X$ at the level around instead would end it before $X$ with the same outcome; case (c)
does not reach the level around; only in case (d) does the bound decide.

*Proof.* By induction on the depth of the levels nested in $\Lambda$ that end at $q$. The level around $\Lambda$ took
its bound from the part $Q$ whose operand $\Lambda$ parsed: an infix part with the minimum $m$ of $\Lambda$ as its
bound, or a prefix part with its own level, which is the minimum of $\Lambda$, as its bound. So the level of $X$ is
above $m$, and $\Lambda$ did not end before $X$ by its minimum. A level ends before a selected part by its minimum,
by associativity, by its bound, by the rule for parts that match no input, after a right operand that failed, or
after an application that consumed no input. By its bound, $\Lambda$ refused $X$ after a level nested in it that
ended at $q$, to which the induction applies. The other ways are (a) to (d). In case (a) the level around would apply
$X$ and parse its right operand from the end of $X$ with the minimum of $X$, in the state in which $\Lambda$ parsed
it, apart from the left operand, which the parse of a right operand does not read, and a nesting no deeper; by
Lemma 2 that parse fails again, records what the first recorded, which by Lemma 1 changes nothing, and the level
ends before $X$. In case (b) the rule for `infix none` operators keeps $X$ from applying to the result of the
operator inside the right operand of a looser operator too
([Parsing Rules](../language/operators-rule.md#parsing-rules)), so the level around ends before $X$. In case (c) the
level around applied $Q$, an operator part that matched no input, and its right operand matched none, so the
application consumed no input and the expression ends after it; the level around makes no round at $q$.

Conversely, every level of $E$ that goes on at $q$ after $\Lambda$ ends there, before a part $X$ above the minimum of
$\Lambda$, refuses $X$ by its bound: the level around $\Lambda$ has the minimum of $\Lambda$ as its bound, and each
level further out that goes on at $q$ refuses $X$ in turn and ends there, with a bound no higher. So after case (a)
no level of $E$ parses the right operand of $X$ again at $q$. $\square$

## Lemma 5 (Evaluations With Carries)

Let $E$ be an evaluation of an Operators Rule expression in $\mathcal{P}$, and let every evaluation of an expression
nested in $E$, of the `skip`, of an operand line, of an operator part and of an action, satisfy (I1), (I2) and
(I4). Then $E$ satisfies (I1), (I2) and (I4).

*Proof.* Let $\mathcal{R}$ evaluate the expression from the state in which $E$ begins; call that evaluation
$E_{\mathcal{R}}$. Show by induction on the number of steps that $E$ has taken that $E_{\mathcal{R}}$ can be cut
into as many consecutive parts, one for each step of $E$ in order, such that after each step of $E$ and its part:

- **(H1)** the two evaluations are at the same point of the same levels, with the same minimum binding levels, last
  applied operators and folded values, in the same state;
- **(H2)** the running records are the same, and the running range of $E$ contains that of $E_{\mathcal{R}}$;
- **(H3)** $E$ has charged at most the attempts that $E_{\mathcal{R}}$ has.

Before the first step both hold nothing and are in the same state. Let $E$ take its next step.

1. *It evaluates the `skip`, a prefix part or an operand line at the head of a level, or applies a part with its
   action.* By (H1), $E_{\mathcal{R}}$ is at the same point in the same state, and its next part is the evaluation of
   the same expression or the same application. The expression satisfies (I1) and (I2) by assumption, so it has the
   same outcome in both, records the same farthest failure and expected items, a range in $E$ that contains the one
   in $E_{\mathcal{R}}$, and the same events, and by (I4) it charges in $E$ at most what it charges in
   $E_{\mathcal{R}}$. An application records the events, the recovered errors and the bindings of an outcome that is
   the same in both, and charges the same in both, being a function of the state (Lemma 2). So (H1) to (H3) hold
   after the step.
2. *It computes the settled outcome of a round.* $E_{\mathcal{R}}$ computes it from the same state. The `skip` and
   each part are evaluations of expressions as in item 1, each from the state that the definition of the settled
   outcome gives it, so they have the same outcomes in both, and the selection of the longest match, a function of
   those outcomes and of the order of declaration, selects the same part, with the same parts failing after a cut.
3. *It makes the checks of a round, or continues after them.* The checks read the settled outcome, the minimum
   binding level, the operator applied last, the bound and whether an application would consume no input, which are the same in
   both by (H1), so both levels decide alike: they apply a postfix part, begin the right operand of an infix part,
   end, or fail.
4. *A round takes the carry.* Call the round $r_2$. By Lemma 3 the carry was set by a round $r_1$ of $E$ at $q$, an earlier step of
   $E$ under item 2, and $r_2$ begins in the state of $r_1$ at a nesting no deeper. By the induction, the part of
   $E_{\mathcal{R}}$ for $r_1$ computed the settled outcome from the state of $r_1$, with the same result as $r_1$,
   which is the carried one, and recorded some $o_1$ and a range $\rho_1$ that the running range of $E$ contained
   after $r_1$. By (H1), $E_{\mathcal{R}}$ is now at the round that corresponds to $r_2$, in the state of $r_2$, and
   its next part computes the settled outcome there. By Lemma 2 that computation has the result of the one at
   $r_1$, the carried settled outcome, records $o_1$ and $\rho_1$ again, and leaves the state as it found it. The
   running record of $E_{\mathcal{R}}$ is $c \cdot o_1 \cdot x$, where $c$ is what it held before $r_1$ and $x$ what
   its steps recorded since, so by Lemma 1 recording $o_1$ again leaves it unchanged, and its running range
   contained $\rho_1$ already. $E$ records nothing and its state does not change. So (H1) and (H2) hold after the
   step, with the carried settled outcome in $E$ and the same one in $E_{\mathcal{R}}$. $E$ charges nothing, so (H3)
   holds.

Both evaluations end at the same step, by (H1), with the same success, end, value, recovered errors and events, and
by (H2) with the same farthest failure and expected items and a range of $E$ that contains the range of
$E_{\mathcal{R}}$. In lookahead state $1$ the outcomes of the parts agree instead, no decision above reads what
agreement leaves open, and nothing is recorded, so the outcome of $E$ agrees with that of $E_{\mathcal{R}}$. A
run-time error is met by both at the same step, in an evaluation of item 1 or 2, since a round that takes
the carry stands for an evaluation in $\mathcal{R}$ that repeats one that completed without a run-time error
(Lemma 2). So $E$ satisfies (I1) and (I2), and by (H3) it satisfies (I4). $\square$

## Theorem (Carries Keep the Outcome)

Let $\mathcal{P}$ keep carries and answer calls from a memo under the conditions of the [Memoization
theorem](memoization.md#theorem-memoization-never-changes-the-result), starting with a table of sound entries, and
let the budget of missing tokens not stop $\mathcal{R}$. Then $\mathcal{P}$ and $\mathcal{R}$ return the same value,
recovered errors and syntax error, with the same insertions, or abort with the same run-time error, and
$\mathcal{P}$ charges at most the attempts that $\mathcal{R}$ charges, so the budget does not stop $\mathcal{P}$
either.

*Proof.* By the induction of the Memoization theorem, over the evaluations of $\mathcal{P}$ in the order of their
completion, with its invariant (I1) to (I3), with (I4), and with one more case: the evaluation of an Operators Rule
expression, which that proof takes to evaluate every round and every right operand. The evaluations nested in it
completed before it and satisfy the invariant, so by Lemma 5 it satisfies (I1), (I2) and (I4). The other cases are
those of the Memoization theorem; they read of the evaluations nested in them only (I1) and (I2), and of the table
only (I3). An entry that
$\mathcal{P}$ stores holds the outcome and the range of a call that it evaluated, which satisfy (I1) and (I2)
whether or not a level inside the call took a carry, so the entry is sound and (I3) holds, whatever entries the
parse holds besides. A carry belongs to one evaluation of an Operators Rule expression and never passes into or out
of a call, so no outcome of a call depends on the carry of its caller, and the state of (I1) need not hold a carry.

(I4) holds in each of those cases. A `#missing` literal, and the installing of the events of a growing seed, charge
what the state decides ([`#missing`](../language/pragmas.md#missing)), the same in both parses by (I1) for the
evaluations before them. A call that $\mathcal{P}$ answers without evaluating it charges at most the events that
it appends to the insertion path, one attempt for each, and by (I1) the evaluation of the call in $\mathcal{R}$
appends the same events and charges an attempt for each. Every other
evaluation charges the sum of what the evaluations nested in it charge, and $\mathcal{R}$ evaluates each of those
in the same state, by (I1). So the parse $\mathcal{P}$ charges at most what $\mathcal{R}$ charges, exhausts no
budget that $\mathcal{R}$ does not exhaust, and the outcomes of the two parses are the same. $\square$

The theorem asks nothing of how $\mathcal{P}$ answers its other calls beyond (I1) and (I2) for them. In a parse with
insertion, those hold of the evaluations outside the Operators Rule expressions by the induction of the Memoization
proof for such a parse, with the insertion path in the state as in the [Setting](#setting); Lemma 5 is proved with
that state. In a parse of a [Document](documents.md), they hold by the cases of the [Documents
theorem](documents.md#theorem-document-parses-equal-fresh-parses), and Lemma 5 is its case for an Operators Rule
expression.

**The budget.** Where the budget of missing tokens would stop $\mathcal{R}$, it may not stop $\mathcal{P}$, which
charges less. No step reads the number of attempts but the check against the limit, so $\mathcal{P}$ then returns
what $\mathcal{R}$ returns under a limit large enough not to stop it, or stops with its own
`MissingTokenLimitError`.

**The nesting limit.** By Lemma 2, the evaluation that a round stands for when it takes the carry makes,
in $\mathcal{R}$, no call deeper than the evaluation that set the carry made, because the taking round runs
at a nesting no deeper (Lemma 3). So by taking the carry a level skips no evaluation that would reach the
nesting limit where the evaluation that set the carry, with every call evaluated, did not. A call that the memo
answers does not nest, so whether a parse reaches the nesting limit can depend on memoization in any case
([Memoization](../runtime/parsing.md#memoization)).

## Lemma 6 (Shared Attempts Count Once)

In $\mathcal{P}$, the insertions of missing tokens copied into an attempt and the entries of recovered errors taken
into it are counted once, where the round that computed the settled outcome stores the attempt, and a level that
takes the carry counts nothing for them, whether or not it applies the attempt. A level that applies the attempt
records its insertions and errors on its path, as the application of an attempt does in $\mathcal{R}$.

*Proof.* A round that takes the carry evaluates no part and stores no attempt; it makes its checks with the attempt
that the carry holds, which is not a reuse of a stored result in the sense of [Compute
Units](../runtime/parsing.md#compute-units). The rows of Compute Units for an insertion copied where a result is
stored and for an entry of recovered errors taken where a result is stored therefore apply once, at the round that
stored the attempt. Applying the attempt records its insertions and errors as the application in $\mathcal{R}$
records those of its own attempt, which is the same by item 4 of Lemma 5. $\square$

So the levels that end at one position share one evaluation of the `skip` and the operator parts there, and, by
the bound (Lemma 4), one parse of the right operand of a refused part, and the parse gives the result, the errors and the insertions of the
parse that evaluates them at every level. The [Linear Cost proof](linear-cost.md) counts the rounds that take a
carry as rounds of constant cost.
