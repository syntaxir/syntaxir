# Operator Carries

Arata Furukawa · Last revised 2026-12-01

This proof shows that the levels of an [Operators Rule](../language/operators-rule.md) that end at one position
may share one evaluation there, as [Expressions That Repeat
Cost](../runtime/parsing.md#expressions-that-repeat-cost) states. A level that takes the settled outcome that an
inner level computed at the position, instead of evaluating the `skip` and the operator parts again, and a level that
takes the recorded failure of a right operand, instead of parsing it again, continue with the outcome that the
evaluation again would give: the same success, end, value, recovered errors, insertions, farthest failure and
expected items. It also shows that the parse counts the insertions and the recovered errors of a shared attempt
once, and records them on its path as an application of the attempt does. The proof covers parses with and without
the insertion of [`#missing`](../language/pragmas.md#missing) tokens.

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
the identity of the events enters only the carry.

**Levels and rounds.** Take an evaluation $E$ of an Operators Rule expression, and its levels, heads and rounds, as
the claim *Operators Rules* of [Lemma 4 of the Linear Cost proof](linear-cost.md#lemma-4-scanned-cost) defines
them. The **settled outcome** of a round at $q$ is what it computes before it decides anything: the outcome of the
`skip` from $q$; the longest match among the outcomes of the infix and postfix operator parts from the end of the
`skip`, the first declared among those of equal length, or none, together with the outcome of its part; and whether
a part failed after passing a cut. A round then makes the **checks** of its level with the settled outcome: whether
its level admits the selected part by its minimum binding level and by the associativity of the operator that it
applied last, and whether an application would consume no input
([Parsing Rules](../language/operators-rule.md#parsing-rules)).

**The carry.** $E$ keeps a **carry**: the position $q$ of the last round of $E$ that evaluated its settled outcome,
that outcome, the nesting at which the round ran, the newest event of the insertion path when it began, and the
**environment** when it began, by its identity. An assignment that gives a variable another value makes a new
environment, one of a value equal to the one the variable holds keeps it (`env.bind`), and backtracking restores the
environment that was in place, so the environment is the same at two times exactly when no assignment between them
gave a variable another value other than one that a backtrack undid; the same environment holds the same value for
every variable. It may
also hold a **recorded failure**: that the right operand of the selected infix part, parsed with a minimum binding
level $m$ from the end of the part, failed, keyed by the part and $m$. A round of $E$ at $q$ **takes the carry** when
the carry is at $q$, the round runs at a nesting no deeper than the carried one, the newest event of the insertion
path is the carried one, and the environment is the carried one; it then makes its checks with the carried
settled outcome. Any other round evaluates its settled outcome and replaces the carry, with no recorded failure. A
level whose round took the carry, and that would parse the right operand of the selected infix part with the minimum
$m$, **takes the recorded failure** when the carry holds one keyed by that part and $m$, and continues as after a
right operand that failed. Before a level parses the right operand of the selected infix part, it saves the carry;
when that right operand fails, it restores the saved carry and records the failure in it. When $E$ backtracks to a
position before $q$, it clears the carry. The carry belongs to $E$: a call of a rule saves the carry of the
evaluation that makes it and restores it when the call returns, so no carry passes into an evaluation of an
Operators Rule expression that the call makes, or out of one. Taking the carry or a recorded failure evaluates
nothing, so it attempts no insertion and charges nothing to the budget of missing tokens.

**The parse without carries.** $\mathcal{P}_0$ is the parse that evaluates the settled outcome of every round and
parses every right operand that a level selects, as the [language chapter](../language/operators-rule.md) defines
the rule. $\mathcal{P}$ is the same parse with the carries. Both answer calls from the memo and reuse records under
the same rules. The proof covers a parse that no limit stops, as the [Memoization proof](memoization.md#setting)
does, except that the [nesting limit](../runtime/parsing.md#limits) is discussed where a level takes the carry. A
parse that inserts tokens charges fewer attempts to the budget of missing tokens in $\mathcal{P}$, which is the parse
that the specification defines, so whether that budget stops a parse is decided by $\mathcal{P}$.

**Matching the two parses.** Each evaluation of $\mathcal{P}$ is **matched** with the evaluation of $\mathcal{P}_0$
that the same sequence of steps from the start of the parse reaches, where a round of $\mathcal{P}$ that takes the
carry is the step matched with the round of $\mathcal{P}_0$ that evaluates its settled outcome, and a level of
$\mathcal{P}$ that takes a recorded failure is the step matched with the parse of that right operand in
$\mathcal{P}_0$. The sequences of steps agree as long as the matched evaluations before them had the same outcomes,
which the Theorem shows, so every evaluation of $\mathcal{P}$ has a match. The evaluations of $\mathcal{P}_0$ that
are matched with none lie inside the rounds whose carry $\mathcal{P}$ takes and the right operands whose recorded
failure it takes.

## Lemma 1 (Recording Twice)

Let $o$ be recorded into $c$, and let the result be combined with any $x$. Then recording $o$ again changes nothing:
$(c \cdot o \cdot x) \cdot o = c \cdot o \cdot x$, and the same holds of the examined range under the hull.

*Proof.* Let $(g, Y) = c \cdot o \cdot x$ and $o = (f, X)$. The operation keeps the largest farthest failure, so
$g \ge f$. If $g > f$, $(g, Y) \cdot o = (g, Y)$. If $g = f$, every combination after $o$ that kept the position $f$
kept the items it had and appended only items not yet present, and none raised the position, so every item of $X$
is in $Y$, and $Y \mathbin{\Vert} X = Y$. The hull is idempotent, associative and commutative, so
the range absorbs a range that it already contains. $\square$

## Lemma 2 (Determinism)

Let two evaluations $x_1$ and $x_2$ of one expression in one parse begin in the same state, except that the nesting
of $x_2$ may be shallower, and let each call inside $x_2$ be answered as its counterpart inside $x_1$, the call that
the same steps reach, was answered: from an entry or a record with the same outcome, or by evaluating it. Then $x_1$
and $x_2$ have the same outcome, with values that agree, record events with the same sites, activations and positions, or abort with the same run-time
error, and no call inside $x_2$ is deeper than its counterpart.

*Proof.* By induction on the steps of the evaluation, as the language chapters define them. Each step reads the
input at the position, the state, and the outcomes of the steps and calls before it, and the definitions of
[Evaluation](../language/parser-expressions.md#evaluation), of the pragmas and of the actions make its result a
function of those: an action or a predicate reads the values and the captures, which are equal or agree (the
Memoization proof, *Actions on agreeing values*); a lookahead runs in a lookahead state of its own; a call of a leader
at the position of an open growth reads its current result, which is part of the state; and a literal that may
insert its text inserts it exactly when it does not match and no event of the path holds its site, its activation and its position, and
then records a new event at the end of the path. The nesting decides only whether the nesting limit stops the parse,
and the budget of missing tokens only whether a `MissingTokenLimitError` does, both outside the setting. A call
inside $x_2$ starts in the state of its counterpart, by the induction, and is answered the same way by assumption, so
it has the same outcome, by the induction applied to the body of the rule, or by the equal outcome of the entry or
the record. The nesting of each call is the nesting of the state plus the calls around it, so no call inside $x_2$
is deeper than its counterpart. $\square$

## Lemma 3 (Rounds at One Position Agree)

Let two rounds $r_1$ and $r_2$ of one evaluation $E$ of an Operators Rule expression in $\mathcal{P}_0$ start at $q$,
$r_2$ after $r_1$, with no backtrack of $E$ to a position before $q$ between them, $r_2$ at a nesting no deeper than
$r_1$, the same newest event of the insertion path at both, and the same environment at both. Then $r_2$ computes the
settled outcome of $r_1$, stores no entry and no record that the parse did not hold when $r_2$ began, and makes no
call deeper than $r_1$ did.

*Proof.* The `skip` and the operator parts are evaluated in frames of their own, so the captures of the levels do
not enter them, and their cuts decide only inside each part. The state of each of these evaluations at $r_2$ is its
state at $r_1$, but for a nesting no deeper:

- the position is $q$ for the `skip`, and the end of the `skip` for the parts, once the `skip` has the same outcome;
- every variable, and so every variable that they read, directly or through the rules that they call, has the same
  value, since the environment is the same and equal assignments bind equal values;
- the lookahead state is the one of $E$ at both;
- the open growths and their current results are those of the context of $E$ at $q$: every growth that an
  evaluation between $r_1$ and $r_2$ opened belongs to a call that returned before $r_2$, and growths open around
  $E$ stay open while $E$ runs, with the results they had, since no step of their growth completes inside $E$;
- the insertion path at the start of the round is the same, by the Fact of the Setting, since the newest event is,
  so the `skip` begins on the same path at both rounds; each part then begins on the path that the `skip` left, which
  is the same once the `skip` has the same outcome, and the events that a part records are removed before the next
  part begins, at both rounds alike.

Take the calls inside $r_2$ in order, each with its counterpart inside $r_1$, which by induction on this order starts
in the same state but for the nesting. A call whose counterpart was answered from an entry or a record, or was
evaluated and stored, finds that entry or record at $r_2$, which the parse does not drop while $E$ runs at or after
$q$ with the same open growths, and is answered from it. A call whose counterpart was evaluated without storing its
outcome is evaluated at $r_2$ too, since whether an outcome is stored depends only on its rule, its key, the
growths that it read and the outcome itself, which are the same, so no entry for it can have been stored in between. Lemma 2 then gives each
evaluation at $r_2$ the outcome that it had at $r_1$, with the same value up to agreeing nodes and events with the same sites, activations and positions,
and the evaluations at $r_2$ store only what the evaluations at $r_1$ stored. The selection of the longest match, a
function of those outcomes and of the order of declaration, selects the same part. A part that failed after passing
a cut fails the same way. No call inside $r_2$ is deeper than its counterpart inside $r_1$, so if $r_1$ stayed within
the nesting limit, so does $r_2$. $\square$

## Lemma 4 (Right Operands at One Position Agree)

In the setting of Lemma 3, let $r_1$ and $r_2$ select an infix part $P$ whose right operand a level parses after each,
with the minimum $m$ both times, and let the first parse fail. Then the second fails, records nothing that the first
did not record, and stores no entry and no record that the parse did not hold.

*Proof.* Each level applies $P$ before it parses the right operand, which records the insertions of the outcome of
$P$ as new events at the end of the insertion path and binds its environment. By Lemma 3 the outcomes of $P$ are the
same, and the paths before the applications are the same by the Fact, so the two right operands start at the end of
$P$ in the same state but for a nesting no deeper, with the same minimum, and their calls are answered alike by the
argument of Lemma 3. So by Lemma 2 the second
right operand fails again, with the farthest failure and expected items of the first, and a failure records no
recovered error and no insertion ([Evaluation](../language/parser-expressions.md#evaluation)). A failure that reached
the nesting limit would have stopped the parse, so the first failure did not, and the second, no deeper, does not
either. $\square$

## Theorem (Carries Keep the Outcome)

$\mathcal{P}$ and $\mathcal{P}_0$ return the same value, recovered errors and syntax error, with the same insertions,
or abort with the same run-time error.

*Proof.* Order the evaluations of $\mathcal{P}$ by completion, and show by induction on this order that each has the
outcome of the evaluation of $\mathcal{P}_0$ matched with it, starting from the same state, and that when it completes, the two parses hold the same entries and records. The parses start alike. An
evaluation of $\mathcal{P}$ other than a round that takes the carry and a level that takes a recorded failure does
what its match does: its steps are matched, and by the induction they start in the same states and end with the same
outcomes, with the same entries and records to answer calls from.

Let a round $r_2$ at $q$ take the carry. The carry was set by the last round $r_1$ of $E$ that evaluated at $q$:
a round that evaluates elsewhere replaces the carry, a right operand saves and restores it around its own rounds, and
a backtrack before $q$ clears it, so $r_1$ is a round of $E$ at $q$ with no backtrack before $q$ since, at a nesting
no shallower than $r_2$'s, with the newest event and the environment of $r_2$. The matches of $r_1$ and $r_2$ in
$\mathcal{P}_0$ are rounds of one evaluation in the same relation, since the steps between them are matched and add
and remove events with the same sites, activations and positions at the same places, so the newest event of $\mathcal{P}_0$ is
also the same at both; they make and undo assignments at the same places too, so the environment of
$\mathcal{P}_0$ is also the same at both. By Lemma 3 the match of $r_2$ computes the carried settled outcome and stores nothing new, so
it makes the same checks with the same result, and the entries and records stay the same. What it would record, the
farthest failure and expected items of the `skip` and of the parts, $r_1$ recorded into $E$ already, and by Lemma 1
recording it again changes nothing; the `skip` records nothing outside a lookahead state of its own (assumption (A1)
of the Memoization proof). Its recovered errors and insertions are those of the outcome of the selected part, which
the attempt keeps and which are recorded only by the application of the attempt, in both parses alike; the events
that its parts recorded while they were evaluated were removed before the round ended, so the path after the round
is the path before it.

Let a level take a recorded failure keyed by $P$ and $m$. Its round took the carry, so the carry is that of a round
$r_1$ at $q$ that selected $P$, in the setting of Lemma 3 with the taking round. The failure was recorded by a level
that parsed the right operand of $P$ with the minimum $m$ after $r_1$ or after a round that took the carry of $r_1$,
and the carry was restored after it. By Lemma 4 the matched right operand of $\mathcal{P}_0$ fails, recording and
storing nothing new, and the level continues as after a failed right operand in both parses. The selected part of
$r_1$ passed no cut. A level whose selected part passed one fails when its right operand fails, and the failure
leaves every level that it fails until it reaches an infix right operand, whose level restores its saved carry, a
prefix operand whose part passed no cut, whose level backtracks before the position of the carry and so clears it,
or the end of the activation, which drops the carry. None of these leaves the recorded failure for a later level to
take. So the failed right operand does not fail the level through a cut in either parse, and a level that takes a
recorded failure needs no check of one.

Every outcome of $E$ in $\mathcal{P}$ is therefore its outcome in $\mathcal{P}_0$, and the outcomes of the parse are
the same. A carry never passes into or out of a call, so the outcome of a call does not depend on the carry of its
caller, and an entry stored for it holds what the evaluation of the call again would give in either parse. $\square$

## Lemma 5 (Shared Attempts Count Once)

In $\mathcal{P}$, the insertions of missing tokens copied into an attempt and the entries of recovered errors taken
into it are counted once, where the round that evaluated the settled outcome stores the attempt, and a level that
takes the carry counts nothing for them, whether or not it applies the attempt. A level that applies the attempt
records its insertions and errors on its path, as the application of an attempt does in $\mathcal{P}_0$.

*Proof.* A round that takes the carry evaluates no part and stores no attempt; it makes its checks with the attempt
that the carry holds, which is not a reuse of a stored result in the sense of [Compute
Units](../runtime/parsing.md#compute-units). The rows of Compute Units for an insertion copied where a result is
stored and for an entry of recovered errors taken where a result is stored therefore apply once, at the round that
stored the attempt. Applying the attempt records its insertions and errors as the application in $\mathcal{P}_0$
records those of its own attempt, which the Theorem shows equal. $\square$

So the levels that end at one position share one evaluation of the `skip` and the operator parts there, and one
parse of the right operand of a refused part, and the parse gives the result, the errors and the insertions of the
parse that evaluates them at every level. The [Linear Cost proof](linear-cost.md) counts the rounds that take a
carry as rounds of constant cost.
