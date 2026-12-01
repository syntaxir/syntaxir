# Operator Carries

Arata Furukawa · Last revised 2026-12-01

This proof shows that the levels of an [Operators Rule](../language/operators-rule.md) that end at one position
may share one evaluation there, as [Expressions That Repeat
Cost](../runtime/parsing.md#expressions-that-repeat-cost) states. A level that takes the settled outcome that an
inner level computed at the position, instead of evaluating the `skip` and the operator parts again, and a level that
takes the recorded failure of a right operand, instead of parsing it again, continue with the outcome that the
evaluation again would give: the same success, end, value, recovered errors, insertions, farthest failure and
expected items. It also shows that the parse counts the insertions and the recovered errors of a shared attempt
once, and records them on its path as an application of the attempt does.

## Setting

Fix a grammar, a start rule, a position unit and an input. Outcomes, their recording and the operation $\cdot$ on
farthest failures and expected items are those of the [Memoization proof](memoization.md#setting). The **state** of
an evaluation is the one of its invariant (I1) there: its position, the values of the variables, the captures, the
lookahead state, and the open growths with their current results.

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
that outcome, the nesting at which the round ran, and the assignments that bound the values of the variables that
the `skip` and the operator parts read, as the key of a transient rule in a [Document](../runtime/documents.md) holds
them. It may also hold a **recorded failure**: that the right operand of the selected part, parsed with a minimum
binding level $m$ from the end of the part, failed, keyed by the part and $m$. A round of $E$ at $q$ **takes the
carry** when the carry is at $q$, the round runs at a nesting no deeper than the carried one, and the variables have
the carried assignments; it then makes its checks with the carried settled outcome. Any other round evaluates its
settled outcome and replaces the carry, with no recorded failure. A level that would parse the right operand of the
selected part with the minimum $m$ **takes the recorded failure** when the carry holds one keyed by that part and
$m$, and continues as after a right operand that failed. Before a level parses the right operand of a part, it saves
the carry; when that right operand fails, it restores the saved carry and records the failure in it. When $E$
backtracks to a position before $q$, it clears the carry. The carry belongs to $E$: a call of a rule saves the
carry of the evaluation that makes it and restores it when the call returns, so no carry passes into an evaluation of
an Operators Rule expression that the call makes, or out of one.

**The parse without carries.** $\mathcal{P}_0$ is the parse that evaluates the settled outcome of every round and
parses every right operand that a level selects, as the [language chapter](../language/operators-rule.md) defines
the rule. $\mathcal{P}$ is the same parse with the carries. Both answer calls from the memo, or neither does. The
proof covers a parse that no limit stops, as the [Memoization proof](memoization.md#setting) does, except that the
[nesting limit](../runtime/parsing.md#limits) is discussed where a level takes the carry.

## Lemma 1 (Recording Twice)

Let $o$ be recorded into $c$, and let the result be combined with any $x$. Then recording $o$ again changes nothing:
$(c \cdot o \cdot x) \cdot o = c \cdot o \cdot x$, and the same holds of the examined range under the hull.

*Proof.* Let $(g, Y) = c \cdot o \cdot x$ and $o = (f, X)$. The operation keeps the largest farthest failure, so
$g \ge f$. If $g > f$, $(g, Y) \cdot o = (g, Y)$. If $g = f$, every combination after $o$ that kept the position $f$
kept the items it had and appended only items not yet present, and none raised the position, so every item of $X$
is in $Y$, and $Y \mathbin{\Vert} X = Y$. The hull is idempotent, associative and commutative, so
the range absorbs a range that it already contains. $\square$

## Lemma 2 (Rounds at One Position Agree)

Let two rounds $r_1$ and $r_2$ of one evaluation $E$ of an Operators Rule expression in $\mathcal{P}_0$ start at $q$,
$r_2$ after $r_1$, with no backtrack of $E$ to a position before $q$ between them, $r_2$ at a nesting no deeper than
$r_1$, and the variables that the `skip` and the operator parts read bound by the same assignments at both. Then
$r_2$ evaluates the settled outcome of $r_1$.

*Proof.* The `skip` and the operator parts are evaluated in frames of their own, so the captures of the levels do
not enter them, and their cuts decide only inside each part. The state of each of these evaluations at $r_2$ is its
state at $r_1$:

- the position is $q$ for the `skip`, and the end of the `skip` for the parts, once the `skip` has the same outcome;
- the variables have the same values, since equal assignments bind equal values;
- the lookahead state is the one of $E$ at both;
- the open growths and their current results are those of the context of $E$ at $q$: every growth that an
  evaluation between $r_1$ and $r_2$ opened belongs to a call that returned before $r_2$, and growths open around
  $E$ stay open while $E$ runs, with the results they had, since no step of their growth completes inside $E$.

The memo answers that $\mathcal{P}_0$ gives to calls inside these evaluations give the outcome of evaluating them
in the same state (Memoization theorem). So each evaluation at $r_2$ has the outcome that it had at $r_1$, with the
same value up to agreeing nodes, and the selection of the longest match, a function of those outcomes and of the
order of declaration, selects the same part. A part that failed after passing a cut fails the same way. No call
inside $r_2$ is deeper than the same call inside $r_1$, so if $r_1$ stayed within the nesting limit, so does $r_2$.
$\square$

## Lemma 3 (Right Operands at One Position Agree)

In the setting of Lemma 2, let $r_1$ and $r_2$ select a part $P$ whose right operand a level parses after each, with
the minimum $m$ both times, and let the first parse fail. Then the second fails, and it records nothing that the
first did not record.

*Proof.* Both right operands start at the end of $P$, in the state of $P$'s outcome, which Lemma 2 makes equal, with
the same minimum. A right operand is a level of $E$; it evaluates nothing outside the state that its start gives it,
its minimum, and the nesting no deeper than the first, and the argument of Lemma 2 applies to each of its
evaluations in order, with the memo answering as evaluation would. So it fails again, with the farthest failure and
expected items of the first, and a failure records no recovered error and no insertion
([Evaluation](../language/parser-expressions.md#evaluation)). A failure that reached the nesting limit would have
stopped the parse, so the first failure did not, and the second, no deeper, does not either. $\square$

## Theorem (Carries Keep the Outcome)

$\mathcal{P}$ and $\mathcal{P}_0$ return the same value, recovered errors and syntax error, with the same insertions,
or abort with the same run-time error.

*Proof.* Order the evaluations of $\mathcal{P}$ by completion, as the Memoization theorem does, and show for each
evaluation of an Operators Rule expression $E$ that it has the outcome of the same evaluation in $\mathcal{P}_0$; the
other evaluations combine the outcomes of their parts in both parses alike. A round of $E$ that evaluates its
settled outcome, and a level that parses a right operand, do in $\mathcal{P}$ what they do in $\mathcal{P}_0$.

Let a round $r_2$ at $q$ take the carry. The carry was set by the last round $r_1$ of $E$ that evaluated at $q$:
a round that evaluates elsewhere replaces the carry, a right operand saves and restores it around its own rounds, and
a backtrack before $q$ clears it, so $r_1$ is a round of $E$ at $q$ with no backtrack before $q$ since, at a nesting
no shallower than $r_2$'s, with the assignments of $r_2$. By Lemma 2 the round $r_2$ of $\mathcal{P}_0$ evaluates the
carried settled outcome, so it makes the same checks with the same result. What it would record, the farthest
failure and expected items of the `skip` and of the parts, $r_1$ recorded into $E$ already, and by Lemma 1 recording it
again changes nothing; the `skip` records nothing outside a lookahead state of its own (assumption (A1) of the
Memoization proof). Its recovered errors and insertions are those of the outcome of the selected part, which the
attempt keeps and which are recorded only by the application of the attempt, in both parses alike.

Let a level take a recorded failure keyed by $P$ and $m$. The failure was recorded by a level that parsed the right
operand of $P$ with the minimum $m$ after a round at $q$ that selected $P$, and the carry at $q$ was restored after
it, so the setting of Lemma 2 holds between that round and the round that selected $P$ for the taking level. By
Lemma 3 the right operand of $\mathcal{P}_0$ fails, recording nothing new, and the level continues as after a failed
right operand in both parses.

Every outcome of $E$ in $\mathcal{P}$ is therefore its outcome in $\mathcal{P}_0$, and the outcomes of the parse are
the same. A carry never passes into or out of a call, so a memo answer of a call is an outcome of an evaluation that
took carries only inside it, as the evaluation of the call again would. $\square$

## Lemma 4 (Shared Attempts Count Once)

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
