# Memoization

Arata Furukawa · Last revised 2026-12-28

This proof shows that [memoization](../runtime/parsing.md#memoization) never
changes the result of a parse. A parse that answers calls from the memo returns
the value, the recovered errors and the syntax error of a parse that evaluates
every call, including calls of the rules of left-recursion cycles and calls
whose results read the growing result of a left recursion. It covers the
parses that insert [`#missing`](../language/pragmas.md#missing) tokens: the
memo answers there no call of a rule that can insert, and the results that it
does answer with depend on no insertion. The proof also
states what a memo entry must satisfy to be reused, so that the
[Document proof](documents.md) can extend the same induction to entries and
repetition runs that earlier parses stored.

## Setting

Fix a grammar, a start rule, a position unit and an input $t$ of length $n$.
The parse records expectations or not; the proof covers both.

**Calls and their keys.** A call of a rule $A$ at a position $p$ has a binding
level $\ell$ (none, or the level of `level(A, name)`), the values $\eta$ of
the variables that $A$ reads, directly or through the rules it calls (see
[Interaction With Memoization](../language/predicates.md#interaction-with-memoization)),
and a lookahead state $\lambda$. The lookahead state is $1$ inside a
[lookahead](../language/parser-expressions.md#lookahead) or the
[`skip` of an Operators Rule](../language/operators-rule.md#skip), and $0$
elsewhere. The **key** of the call is $\kappa = (A, p, \ell, \eta)$.

**Outcomes.** The evaluation of an expression or a call has an **outcome**

$$\omega = (s, q, v, \varepsilon, o)$$

where $s$ is match or fail, $q$ is the end position ($q = p$ on failure), $v$
is the value, $\varepsilon$ is the sequence of errors that
[`#recover`](../language/pragmas.md#recover) recovered in it, and $o = (f, X)$
is its farthest failure and the expected items there, with the operation
$\cdot$ of [Skip Runs](skip-runs.md#setting). On failure $\varepsilon$ is
empty, because a failure has no effect
([Evaluation](../language/parser-expressions.md#evaluation)). An evaluation can
instead abort with a run-time error $E$ of an action, which is then its
outcome. Each evaluation also has an **examined range** $\rho$, the interval of
the input that it and the calls within it examined, as defined in the
[Document proof](documents.md#setting).

The caller **records** an outcome by continuing at $q$ when $s$ is match,
appending $\varepsilon$ to its recovered errors, replacing its own record $c$
by $c \cdot o$ and its range by the hull with $\rho$.

**Growths.** A call of a leader $L$ at $p$ is evaluated by growing a seed
([Left Recursion](../language/parser-expressions.md#left-recursion)). The
growth of $L$ at $p$ is **open** from the start of that call to its end, and
while it is open it has a **current result**. A call of $L$ at $p$ while the
growth is open is answered with the current result, whatever its $\eta$. A
call **reads** an open growth when it, or a call evaluated within it, is
answered with that growth's current result. The **context** of a call of $A$
at $p$ is $\Gamma$, the sequence of the growths of the leaders of the cycle of
$A$ that are open at $p$ when it starts, each with its leader and its current
result, and its **present set** $P$ is the set of those leaders. By Lemma 2 a
call reads no other open growth. A lookahead at $p$ in a context can **observe** its outcome: whether
its expression matched, and its examined range; (D) states which lookaheads do.

**Insertion.** A parse **with insertion** has a positive limit of missing
tokens and a grammar with a [`#missing`](../language/pragmas.md#missing)
literal. Its left calls, cycles and leaders are those of the analysis with
insertion ([Left Recursion](../language/parser-expressions.md#left-recursion)).
Every other parse is **without insertion**, and what this proof says of
insertion is empty for it. A parse with insertion keeps an **insertion
state**:

- the **insertion path**, the sequence of the insertions recorded on the
  current candidate path, each an **event** with its literal site, its
  activation, its position and the error that it recorded, as the [Operator
  Carries proof](operator-carries.md#setting) defines it;
- the **activation** that the `#missing` literals of the body under
  evaluation insert for, and the `@error` label that an insertion takes for
  its message;
- the number of **attempts** taken, which the limit bounds.

A `#missing` literal that fails where it may insert, with no event of its
site, its activation and its position on the path, **inserts**: it takes an
attempt, builds its error, appends an event to the path, records the error as
a recovered error and succeeds where it stands with a value of the type
`missing`. Backtracking removes the events appended after the point that it
returns to and gives back no attempt. A result that the language keeps with
its events, the current result of a growth or an attempt of an Operators
Rule, records them on the path again where it is taken, as
[`#missing`](../language/pragmas.md#missing) states. A parse whose attempts
would pass the limit aborts with a `MissingTokenLimitError`.

In a parse with insertion, the state in which an evaluation runs includes the
insertion path, the activation and the label, and its outcome includes the
events that it appends to the path. Two paths, or two sequences of events, are
the same when they hold the same sites, activations and positions in the same
order, with the same errors. The number of attempts is not part of the state:
no step reads it but the check against the limit
(*The budget*, in the proof of the theorem).

A rule is **inserting** when its body has a `#missing` literal or calls an
inserting rule, anywhere in it, a lookahead included: the fact Missing of
[Rule Facts](../core-ir/attributes.md#rule-facts). A rule that is not
inserting calls only rules that are not inserting, so a left-recursion cycle
holds only inserting rules or none. The growths, contexts and present sets
above enter the conditions below only for rules that are not inserting. Which
growth answers a call of an inserting leader, and whether a growth of it that
began inside a lookahead is told apart from one that began outside, is the
same in both parses and changes nothing below.

**The two parses.** The **reference parse** $\mathcal{R}$ evaluates every call
as the language chapters define it: the body of the rule is evaluated, except
that a leader grows, and a call of a leader at the position where it grows
reads the current result. Nothing else is reused. The **memoized parse**
$\mathcal{M}$ does the same, and in addition keeps a table of **entries**
$(\kappa, \lambda) \mapsto (\omega, \rho)$. It may store the outcome of a call
that it evaluated, and it may answer a later call from an entry instead of
evaluating it, under these conditions:

- **(S) Storing.** A call that reads a growth that was open when the call
  started is not stored in the table. This applies to every rule, including a
  leader that grew inside the growth of another leader. An entry records a
  present set $P$: that of the call that stored it, or the union of the
  present sets of several calls of its key that $\mathcal{M}$ or an earlier
  parse evaluated and that read no growth open at their start, the call that
  stored it among them. For a call of an earlier parse, a
  [Document](documents.md) parse on an earlier text, the
  [Documents proof](documents.md#lemma-2-carried-entries) carries this over
  to the current text. The second is how the engine keeps one entry for a key when a later
  call of the key stores: it keeps the outcome computed outside a lookahead,
  or the later one, with the union of the two present sets
  ([Evaluations of Rules](../runtime/parsing.md#evaluations-of-rules)).
- **(L) Lookahead state.** An entry stored in state $\lambda$ answers a call in
  state $\lambda'$ only if $\lambda \le \lambda'$.
- **(C) Contexts.** A call of a rule of a left-recursion cycle with the present
  set $P'$ is answered from an entry with the present set $P$ only if
  $P' \subseteq P$.
- **(D) Dependent results.** While a growth is open at $p$, $\mathcal{M}$ may
  also keep, apart from the table, the outcome and range of a call at $p$ that
  read open growths, with its key, state and present set $P$, the current
  results that it read, and the observations of the lookaheads at $p$ within
  it that read one. It answers a call with the same key, the present set $P$
  and a lookahead state at least the state of the result, as (L) allows for an
  entry, from it only if each growth that it read is open with an
  equal current result and each observed lookahead has the same observation,
  as a result kept in the same way gives it, whatever their examined ranges.
  In a parse that records examined ranges, a current result that
  $\mathcal{M}$ found equal to an earlier one of the growth stands for both,
  with the hull of their ranges; an observation that $\mathcal{M}$ keeps has
  the range of the evaluation of the lookahead that made it; and a call or a
  step answered from a kept result takes the hull of its range with the
  ranges of the current results and observations that it reads now. Only a lookahead that leaves
  nothing after it but whether its expression matched is observed: a negative
  lookahead, or a positive one whose expression makes no capture and binds no
  variable outside the rules that it calls. The growths that another
  lookahead reads count as read by the call. A call that $\mathcal{M}$ answers from what it keeps
  counts, for the calls around it, as reading the growths that it reads in
  $\mathcal{R}$ there with their current results, those that its observed
  lookaheads read included. It treats a step of a growth, the evaluation of
  the body of a leader from a current result, in the same way. It may also
  take at once a run of steps of a growth of $L$ that read no other growth,
  from a current result equal to the one that the run started from, but only
  if each lookahead that the steps observed has the same observation now and
  that observation, as a result kept in the same way gives it, read no current
  result of $L$, directly or through the lookaheads that it observed. It drops
  what it keeps when the first growth open at $p$ ends.
- **(O) Calls inside a lookahead.** $\mathcal{M}$ may evaluate a call that it
  makes in state $1$, or grow its leader, in state $0$ instead, as a
  [Document](documents.md) parse does with each call of a memoized rule: with the
  same key, open growths and current results, its body recording into the
  outcome of the call alone. The result that it stores or keeps is then one
  of state $0$. At the end of the call it restores state $1$ before the caller
  records the outcome. A parse with insertion does this for no call.
- **(N) Inserting rules.** In a parse with insertion, $\mathcal{M}$ stores no
  outcome of a call of an inserting rule and answers no such call from an
  entry, and it keeps and takes under (D) no result, step or run of steps of
  an inserting rule. An implementation may still write an entry for such a call,
  as long as no call is ever answered from it: $\mathcal{M}$ here holds only the
  entries that can answer a call. It evaluates each call of an inserting rule,
  and grows an inserting leader at each call that the open growth of that leader
  does not answer, as $\mathcal{R}$ does.

(S) is the last item of
[Evaluations of Rules](../runtime/parsing.md#evaluations-of-rules) that
concerns the table, and (C) and (D) state the item on contexts; (L) is
assumption (A2) below, which applies to what (D) keeps as to an entry. (O) is the
rule of the same section for a memoized call that a Document parse makes inside a
lookahead or a `skip`, with (A1) below. (N) is
the rule of the same section for a parse with missing-token insertion: it
memoizes no rule that contains `#missing`, directly or through the rules it
calls, grows a leader that contains one at every call, and keeps in a context
no result of such a rule or leader. Which
outcomes $\mathcal{M}$ stores, and when it uses them, is otherwise free. Storing none, storing from the second call at a
position, or not storing the results of some rules are all instances of
$\mathcal{M}$. A test of equality of two current results that only ever
claims equality for equal results, such as one that compares identities given
to equal results, is an instance too: it can only make $\mathcal{M}$ reuse less.

**Parses that record no range.** Examined ranges enter no comparison of (D)
in any parse, on any backend, whether it is
[observed](../runtime/observability.md) or not
([Evaluations of Rules](../runtime/parsing.md#evaluations-of-rules)): two
observations are the same when the expressions of both lookaheads matched or
both failed, and two current results are equal whatever their ranges. Lemma 4
asks nothing of ranges and gives $y$ its outcome all the same: an observed
lookahead leaves nothing after it but whether its expression matched, and its
range enters only the range of the call around it. Only a
[Document](../runtime/documents.md) parse records ranges for later parses, and
it keeps the hulls that (D) states. For a parse that records no range the
proof below holds with the ranges left out, that is, with soundness, Lemma 3,
Lemma 4 and the invariant reduced to outcomes, dropping (I2). The cases of the
theorem derive outcomes only from outcomes, so (I1), and with it the theorem,
holds unchanged.

**Scope.** The proof covers a parse that no
[nesting limit](../runtime/parsing.md#limits), cancellation or compute limit
stops. A call answered from an entry does not nest, so
whether a parse reaches the nesting limit can depend on memoization, as
[Memoization](../runtime/parsing.md#memoization) states. It covers parses
with and without insertion of [`#missing`](../language/pragmas.md#missing)
tokens, and a parse that the limit of missing tokens stops: the two parses
then stop at the same insertion (*The budget*, in the proof of the theorem). An
insertion depends on the path to it, so the outcome of a call of an inserting
rule is not a function of its key; (N) keeps such a call out of the memo, and
[Rules That Do Not Insert](#rules-that-do-not-insert) shows that the calls
that the memo does answer depend on no insertion. A walk that
reuses a record ends where evaluating the rest of the walk would end, with
the same farthest failure, expectations and examined range: a walk of a
[skip-run site](../runtime/parsing.md#skip-runs), as the
[Skip Runs proof](skip-runs.md#lemma-1-exactness) shows; a walk of a
[run site](../runtime/parsing.md#run-sites), which also leaves the same
environment, values and recovered errors, as
[Lemma 1 of the Run Sites proof](run-sites.md#lemma-1-exactness) shows; and a
walk of a [scan site](../runtime/parsing.md#scan-sites), which also leaves the same count and elements, as
[Lemma 4 of that proof](run-sites.md#lemma-4-exactness-of-scan-records) shows.
So the proof treats each walk of these sites as evaluated in full in both
parses; a parse with insertion keeps no record of any of them. The Run Sites proof in turn takes memoized results to leave what an
iteration gives unchanged. The two rest on each other only through evaluations
that completed earlier: a walk stores a record only after the iterations it
holds have completed, and reuses only a record that is already stored, and a
call reads only an entry that an earlier call stored. So both hold together,
by the induction of the theorem below on the order in which evaluations
complete, with Lemma 1 of that proof applied to each record as it is stored. A scan site calls no rule, so Lemma 4 of that proof rests
on no memoized result. The proof takes every level
of an Operators Rule to evaluate the `skip` and the operator parts of each of
its rounds and to parse each right operand that it selects; the [Operator
Carries proof](operator-carries.md#theorem-carries-keep-the-outcome) extends
the theorem to a parse whose levels share those evaluations through carries,
with insertion too.

## Assumptions

The proof relies on the following rules of the specification, which it cites.

- **(A1) Recording in a lookahead.** Inside a lookahead or the `skip` of an
  Operators Rule, an evaluation records neither expected items nor its
  farthest failure, so recording an outcome there is the identity
  ([Syntax Errors](../runtime/parsing.md#syntax-errors)). A memoized call that
  a [Document](../runtime/documents.md) parse makes inside one, but for the
  calls that the rule excepts, is made in the state outside them, its body
  recording into the outcome of the call alone, and the call restores the
  state before it records that outcome, so the identity holds of the
  lookahead ([Evaluations of Rules](../runtime/parsing.md#evaluations-of-rules)).
- **(A2) Reuse across lookahead states.** Condition (L), which
  [Evaluations of Rules](../runtime/parsing.md#evaluations-of-rules) states.
- **(A3) Comparisons.** `==` and `!=` never compare nodes: they compare two
  `int`, two `string` or two `bool` values, and any value with `nil`, and every
  other comparison is an error
  ([Operators](../language/actions.md#operators-and-functions)). A comparison
  of two scalars depends only on the values, and a comparison with `nil` only
  on whether a value is `nil`, which is part of the value. By (I1) of the
  theorem a comparison therefore decides alike in both parses. An error is
  raised for the same operands in both, so it is the run-time error of $s$.
- **(A4) Insertion.** In a parse with insertion, whether a `#missing` literal
  inserts, and the event, the error and the value of its insertion, depend
  only on the literal, its position, the insertion path, the activation, the
  label, whether the literal is inside a lookahead, and whether the parse
  records expectations. What recording the events of a kept result again
  appends to the path, which of the recovered errors of that result it leaves
  out and which attempts it takes depend only on those events and on the
  path. What a growth does with the events of its steps depends only on them
  and on the path. Backtracking removes the events appended after the point
  that it returns to. Apart from the carry of an Operators Rule, which the
  parses of this proof do not keep, no other step reads or changes the
  insertion path ([`#missing`](../language/pragmas.md#missing)).

## Agreeing Values

Two values **agree** when they differ at most in the messages of the error
values of recoveries: they are the same `int`, `string` or `bool`, or both
`nil`, or both error values of a recovery with the same range, or both values
of the type `missing` with the same range and the same fields `expected` and
`message`, or nodes, structs, tuples or lists of the
same kind and the same type name, with the same range where they have one,
whose values, fields, captures and elements agree in order. Agreement is an
equivalence relation.

**Actions on agreeing values.** Let an action or a predicate be evaluated
twice, at the same position, with the same values of the variables and with
captures whose values agree. Then both evaluations raise the same run-time
error, or neither does; if neither does, their values agree, and a predicate
succeeds in both or fails in both.

*Proof.* By induction on the action expression. The rules of
[Actions](../language/actions.md) define each operation, and each run-time
error, from the kinds, type names, ranges, fields, captures, elements and
scalars of its operands, which agreeing values share, and none of them reads
the message of the error value of a recovery:

- A literal is the same in both. A variable holds an `int`, a `string` or a
  `bool` ([Variables](../language/predicates.md#variables)), which is the same
  in both. A capture reference has values that agree by the assumption, and a
  parameter of a lambda is bound, by the induction hypothesis, to values that
  agree.
- The operators accept scalars, and `==` and `!=` also any value with `nil`
  ([Operators](../language/actions.md#operators-and-functions)). Agreeing
  scalars are equal and agreeing values are `nil` in both or in neither, so
  the result, or the error, is the same (A3).
- A constructor, a typed list literal, a tuple literal, `list` and `concat`
  build from agreeing parts, evaluated in the same order, a value that agrees.
  A constructor checks nothing when it runs
  ([Values and Constructors](../language/actions.md#values-and-constructors)).
  The range that a struct, list or tuple gets covers the ranges of its parts
  ([Value and Range Details](../language/actions.md#value-and-range-details)),
  which are the same in both. A conversion `N{x}` keeps the range and the
  content of a node, and does not accept an error value
  ([Named Node Types](../language/types.md#named-node-types)).
- A field access reads fields that agree, the fields `expected` and `message`
  of a value of the type `missing` among them, which are the same in both, and
  reads `nil` from an error value in both
  ([Field Access](../language/actions.md#field-access)); its run-time
  errors, on `nil` and on a struct whose type lacks the field, depend on the
  kind and the type of the receiver. `.Start` and `.End` read a range, and
  `.Value` a value that agrees. A capture access reads captures that agree,
  or `nil` for an unmatched capture in both.
- Whether a value fits the Type of a cast depends on its kind, its type name
  and, through its value and elements, on theirs
  ([Casts](../language/actions.md#casts)): an error value fits only a Type that
  admits `error`, or `missing` if it is of that type. The run-time error of a
  cast names the type of the value, which agreeing values share
  ([Type Checking](../language/type-checking.md)), and the position where the
  rule started, which are the same in both.
- An index reads the element of a list or tuple of the same length in both,
  and the elements agree.
- `len` reads the length of a string, the range of a string node or the
  number of elements of a list or tuple, and `text` a string or the input of a
  range, that of an error value included, the same in both
  ([Built-In Functions](../language/actions.md#built-in-functions)). Neither
  reads the message of an error value.
- `foldl`, `foldr`, `map` and `filter` visit lists of the same length, an
  error value as an empty list in both, and call their lambdas in the same
  order with arguments that agree; by the induction hypothesis the results
  agree, so `filter` keeps the same elements and the folds pass on
  accumulators that agree.

A predicate succeeds when its value is `true`, which is a scalar and the same
in both, and a run-time error makes it fail in both
([Types and Errors](../language/actions.md#types-and-errors)). $\square$

The error value of a recovery can thus be stored, cast, compared with `nil`
and passed on, but no operation reads its message. An action can read the
fields `expected` and `message` of a value of the type `missing`, so agreement
asks that they be the same. Such a value is made only by the insertion of a
[`#missing`](../language/pragmas.md#missing) token, which makes `expected`
from its literal and `message` from its position and from the label of the
`@error` around it or the literal as an expected item, according to whether
the parse records expectations. Neither comes from the farthest failure that
an evaluation has recorded, which is all that the lookahead state changes
(A1), so two evaluations that make the same insertion in the same insertion
state build the same value.

## Rules That Do Not Insert

In a parse with insertion, the evaluation of a call of a rule that is not
inserting, in $\mathcal{R}$ or in $\mathcal{M}$, reads no part of the
insertion state, appends no event to the insertion path and takes no attempt,
and its outcome holds no value of the type `missing`. The same holds of each
step of a growth of a leader that is not inserting.

*Proof.* By induction on the order in which the evaluations of the parse
complete. In the two parses of this proof, the insertion state is read and
changed only as follows ([`#missing`](../language/pragmas.md#missing)). A
`#missing` literal reads the path, the activation and the label, and, where
it inserts, appends an event and takes an attempt. Taking the current result
of a growth, ending a growth with its last result and applying an attempt of
an Operators Rule record the events of that result on the path again, which
reads the path and may take attempts. A body that begins an activation, an
Operators Rule that begins one for its lines and an `@error` that enters its
label set a part of the state for the evaluation inside them and restore it
at its end. Backtracking removes only events that were appended after the
point that it returns to. The carry of an Operators Rule, which reads the
newest event of the path, is not part of these parses (Scope).

Let $A$ be a rule that is not inserting. Its body has no `#missing` literal,
and each rule that it calls is not inserting, so by induction the calls that
the evaluation makes read and change nothing of the insertion state, and
their values hold no `missing`. A current result that the body takes is that
of a leader that it calls, which is not inserting: it is the failing seed or
the outcome of a step of that leader, which completed before and by induction
appended no event, so the result holds none, and taking it, or ending the
growth with it, records none and takes no attempt. An attempt that the body
applies, when the body is an Operators Rule, was evaluated within that body
from its lines, so in the same way it holds no event. An entry, and a result that (D)
keeps, holds the outcome of a call or step of a rule that is not inserting
(N), which appended no event. So the evaluation appends no event and removes
none, takes no attempt, and what it sets of the activation and the label it
restores, unread. A value of the type `missing` is made only by an insertion, so its
value holds none. $\square$

So in a parse with insertion the lemmas below, which are about the calls that
the memo may answer, are about calls of rules that are not inserting, and the
state that their evaluations read is the state of a parse without insertion.

## Lemma 1 (Context)

In $\mathcal{R}$, let a call read no growth open at its start, and in a parse
with insertion let its rule not be inserting. Then its $s$,
its $q$, its run-time error, if any, and its examined range are functions of
its key $\kappa$, and its outcome is a function $F(\kappa, \lambda)$ of its key
and lookahead state. The two outcomes $F(\kappa, 0)$ and $F(\kappa, 1)$
**agree**: they differ at most in their farthest failures and in the errors that
`#recover` builds, so they have the same $s$ and $q$, recovered errors of the
same number and values that agree ([Agreeing Values](#agreeing-values)), the
same value when they have no recovered error.

*Proof.* By induction on the nesting of evaluations, which is finite
([Termination](../runtime/parsing.md#termination)). The evaluation of the body
of $A$ at $p$ depends on the following state and on nothing else:

- The input, the position $p$ and the level $\ell$.
- The variables. The body sees the variables of its callers, and of those it
  reads only the ones in $\eta$. Its own bindings end with the call
  ([Rule Calls](../language/parser-expressions.md#rule-calls)).
- Captures. A call has a scope of its own, so the captures of the caller are
  not visible ([Rule Calls](../language/parser-expressions.md#rule-calls)).
- Cuts. A cut never extends beyond its rule
  ([Cut](../language/parser-expressions.md#cut)), so the cut state of the
  caller does not enter.
- Actions. An action has no effect other than its value and its run-time
  error ([Memoization](../runtime/parsing.md#memoization)), and the
  evaluation is deterministic
  ([Evaluation](../language/parser-expressions.md#evaluation)).
- The calls it makes. By the induction hypothesis, a call it makes that reads
  no growth open at that call's start is a function of its own key and state.
  A call it makes that reads a growth open at that call's start reads either a
  growth that the evaluation of $A$ started, which is part of this evaluation
  and determined by it, or one that was open at the start of $A$, which the
  assumption excludes.
- The insertion state. In a parse with insertion, the evaluation reads no
  part of it ([Rules That Do Not Insert](#rules-that-do-not-insert)).
- The lookahead state. By (A1), $\lambda$ decides only whether failures are
  recorded. That changes $o$. It also changes the errors that `#recover`
  builds, because an error is made from the farthest failure recorded in the
  annotated expression: their positions, their lines and columns, their
  expected items, and the messages of the error values in $v$.

None of what $\lambda$ changes reaches a decision of the parser. Compare the
evaluations in the two states step by step. As long as they have taken the
same steps, the values that they have built agree: a recovery skips the same
input in both, since its skip expression starts at the same position, so its
error value has the same range, and only its message, made from the recorded
error, depends on $\lambda$ ([`#recover`](../language/pragmas.md#recover)); a
capture, a sequence or a repetition puts agreeing values together, and a call
gives a value that agrees, by the induction hypothesis. So an action or a
predicate reads captures that agree, and by
[Actions on agreeing values](#agreeing-values) it raises the same run-time
error in both, or builds values that agree, and a predicate decides alike. A
binding stores an `int`, a `string` or a `bool`, the same in both. No other
step reads a value, so the next step is the same in both. So $s$, $q$, the
run-time error and the examined range are the same for both states, each
`#recover` recovers in both or in neither, $\varepsilon$ has the same length,
and the values agree. When $\varepsilon$ is empty, no recovery took place on
the path that matched, so $v$ holds no error value and is the same. $\square$

The same argument shows that an evaluation in state $1$ whose parts have
outcomes that agree with other ones has an outcome that agrees with the one
that those give, and that an expression that cannot recover, which has no
`#recover` and calls, directly or through the rules it calls, no rule that has
one outside lookaheads and the `skip` of an Operators Rule, has an empty $\varepsilon$ and a value without error values,
so agreeing outcomes of it differ at most in their farthest failures.

## Lemma 2 (Reading an Open Growth)

If a call of $A$ at $p$ reads a growth of $L$ that was open at $p_L$ when the
call started, then $p = p_L$ and $A$ is a rule of the cycle of $L$.

*Proof.* The call started while the growth was open, so it was made within
the evaluation of $L$ at $p_L$, where no position is before $p_L$:
$p \ge p_L$. It reads the current result, so a call of $L$ at $p_L$ is made
within it, where no position is before $p$: $p \le p_L$. So $p = p_L$, and
both chains of calls, from $L$ to $A$ and from $A$ to $L$, are made at $p$
without consuming input. Every call on them is a call that may run before
consuming input, which the static analysis of
[Left Recursion](../language/parser-expressions.md#left-recursion) includes,
in a parse with insertion the analysis with insertion, which counts a
`#missing` literal as one that may consume no input,
so $A$ and $L$ are on one left-recursion cycle. $\square$

## Sound Entries

An entry $(\kappa, \lambda) \mapsto (\omega, \rho)$ is **sound** when
$\omega = F(\kappa, 0)$ if $\lambda = 0$, $\omega$ agrees with $F(\kappa, 1)$
if $\lambda = 1$, and $\rho$ contains the examined range that Lemma 1 gives
for $\kappa$. In a parse with insertion the rule of $\kappa$ is not
inserting, as Lemma 1 asks: by (N) the table holds no entry of an inserting
rule.

## Lemma 3 (Answering From a Sound Entry)

A call of key $\kappa$ in state $\lambda'$ that the conditions allow to be
answered from a sound entry reads no growth open at its start, and recording
the entry gives the outcome that the call has in $\mathcal{R}$ if
$\lambda' = 0$, and one that agrees with it if $\lambda' = 1$, and a range
that contains the range of the call in $\mathcal{R}$.

*Proof.* Suppose that the call reads a growth open at its start. By Lemma 2
it is a call, at the position $p$ of an open growth, of a rule of its cycle, so
by (C) its present set $P'$ is a subset of the present set $P$ of the entry,
the union of the present sets of calls of its key that read no growth open at
their start, by (S). Two evaluations in $\mathcal{R}$ of one key at $p$
take the same steps from their start until one of them is answered with a
current result, apart from the lookahead state, which as in Lemma 1 changes
no decision. A growth that started within one started within the other too,
so the first difference is a call of a leader $L$ at $p$ that one of them
makes and that is answered there with the current result of a growth open at
its start, which by Lemma 2 is on the cycle of the rule. Two of the calls
whose present sets make up $P$ therefore take the same steps throughout: at
their first difference one of them would read a growth open at its start.
So none of them calls at $p$ a leader of $P$: the one whose present set holds
that leader would read its current result, the call being made in it too.
Now compare the call with one of them. At the first difference the call reads
the current result of a growth of a leader $L \in P' \subseteq P$, and the
other makes the same call of $L$ at $p$, which none of them makes. So
the call reads no growth open at its start, and by Lemma 1 its outcome in
$\mathcal{R}$ is $F(\kappa, \lambda')$, with the range that Lemma 1 gives for
$\kappa$, which $\rho$ contains.

If $\lambda' = \lambda$, the outcome is $\omega$ if $\lambda = 0$, and
agrees with $\omega$ if $\lambda = 1$. Otherwise $\lambda = 0$ and
$\lambda' = 1$ by (L), and by Lemma 1 $\omega = F(\kappa, 0)$ agrees with
$F(\kappa, 1)$. $\square$

## Lemma 4 (Answering From a Dependent Result)

Let a call $x$ in $\mathcal{R}$, of key $\kappa$ in state $\lambda$ at $p$
in a context $\Gamma_1$ with the present set $P$, of a rule that is not
inserting if the parse inserts, have the outcome $\omega$
and the range $\rho$, and let a call $y$ of the same key in a state
$\lambda' \ge \lambda$, in a context $\Gamma_2$ with the present set $P$, find
each growth that $x$ read open with a current result that **matches** the one
that $x$ read, and each lookahead at $p$ that $x$ observed with an observation
that matches the one that $x$ made. Apart from their examined ranges, a
current result matches another when it is equal to it or, if $\lambda' = 1$,
agrees with it, and an observation matches another when the expressions of
both lookaheads matched or both failed. Then $y$ has the outcome $\omega$ if
$\lambda' = 0$, and one that agrees with $\omega$ if $\lambda' = 1$, and a
range contained in the hull of $\rho$ and of the ranges of the current results
and observed lookaheads that $y$ reads; that hull is $\rho$ itself when those
ranges are the ones that $x$ read. Outside the lookaheads that $x$ observed,
the two evaluations make the same calls at the same positions and take the
same decisions.

*Proof.* Compare the evaluations of $x$ and $y$ from their start. They take
the same steps as long as each step reads the same state, or one that differs
only in what no decision reads, and, as in Lemma 1, the state that a step reads
differs between them only in the growths open at $p$ at their start and in the
lookahead state. In a parse with insertion the insertion state can differ
too, and no step of either reads it
([Rules That Do Not Insert](#rules-that-do-not-insert)).

The lookahead state differs only when $\lambda = 0$ and $\lambda' = 1$, and
then, as in Lemma 1, it changes only the farthest failures that the steps
record and the messages of the error values that recoveries build. The values
that the two evaluations build therefore agree, step by step, and by
[Actions on agreeing values](#agreeing-values) no action or predicate decides
differently or raises a different run-time error, as in the proof of Lemma 1.
A step inside a lookahead within $x$ is in state $1$ in both.

A call of a leader at $p$ is answered with a current result in both or in
neither: only a growth of the cycle of the rule can answer it (Lemma 2), and
the present sets are equal; when it is, the results match, since $x$ read it,
so they have the same $s$ and $q$ and values that agree. A
lookahead at $p$ that reads such a growth and that
$x$ observed matched in both or failed in both, and nothing else of it
remains after it: by (A1) its expression records no expected item and no
farthest failure; a failing expression and a negative lookahead have no other
effect; and an observed positive lookahead leaves no capture or binding, those
of the rules that it calls ending with them, and its end discards the errors
recovered in it ([Lookahead](../language/parser-expressions.md#lookahead)). A lookahead that $x$ did not observe is evaluated as part of $x$, and
the growths that it reads are among those that $x$ read. A call at
$p$ within $x$ that grows a leader of the cycle grows it in both, from the same
failing seed; its steps read the growths open at the start of $x$ only in the
ways above, so by induction on the steps they have outcomes that match, equal
when $\lambda' = 0$, and stop at the same step, and so does the growth. A call
at a later position reads no growth open at the start of $x$ (Lemma 2), so by
Lemma 1 its outcomes in the two evaluations are equal when the states are, and
agree otherwise.

So the two evaluations take the same decisions, with the same steps, and
their outcomes differ at most where the current results that they read and the
lookahead states differ: not at all when $\lambda' = 0$, and only in what
agreement allows when $\lambda' = 1$. They examine the same input outside the
current results and observed lookaheads that they read, and a caller takes the
hull with the range of each outcome it records, so the range of $y$ is
contained in the hull of $\rho$ and of the ranges of those that $y$ reads.
$\square$

## Theorem (Memoization Never Changes the Result)

Let $\mathcal{M}$ start with a table of sound entries, empty for an ordinary
parse. Then the parses $\mathcal{M}$ and $\mathcal{R}$ return the same value,
the same recovered errors and the same syntax error, or abort with the same
run-time error. In a parse with insertion they make the same insertions, and
they abort with the same `MissingTokenLimitError` or neither does.

*Proof.* Order the evaluations of $\mathcal{M}$, of expressions and of calls,
by their completion, so that an evaluation comes after every evaluation nested
in it. By induction on this order, each evaluation $x$ satisfies the
following invariant when it completes, provided that every evaluation that
completed before it satisfies it:

- **(I1)** The outcome of $x$ in $\mathcal{M}$ is its outcome in $\mathcal{R}$
  when evaluated in the same state: the same position, variables, captures,
  lookahead state, open growths and current results. In lookahead state $1$
  the two outcomes agree (Lemma 1), and so do the captures and current results
  of the state. In a parse with insertion the state includes the insertion
  path, the activation and the label, and the outcome includes the events
  that $x$ appends to the path, which are the same in both parses in either
  lookahead state.
- **(I2)** The examined range of $x$ in $\mathcal{M}$ contains its examined
  range in $\mathcal{R}$.
- **(I3)** Every entry in the table is sound.

At the start, (I3) holds by assumption. Let $x$ complete; the evaluations
nested in it completed before it and satisfy the invariant. $x$ is one of the
following.

1. *A terminal, an anchor, a predicate or an action.* These read the same state
   in both parses, so they have the same outcome and examine the same input.
   The values they read are equal by (I1), though they may be different nodes,
   and by (A3) a comparison depends only on scalar values and on whether a
   value is `nil`. In state $1$ the values they read agree, and by
   [Actions on agreeing values](#agreeing-values) they decide alike, raise the
   same run-time error and build values that agree. In a parse with insertion
   a `#missing` literal also reads the insertion path, the activation and the
   label, the same in both parses by (I1) for the evaluations before it. So
   by (A4) it inserts in both or in neither, appends the same event and builds
   the same value of the type `missing`
   ([Agreeing Values](#agreeing-values)).
2. *A combinator.* A sequence, choice, repetition, option, lookahead, cut,
   capture or `#recover` combines the outcomes of its parts by the rules of
   [Rule Expressions](../language/parser-expressions.md) and records them in
   order. Its parts satisfy (I1) and (I2), so it does too: in state $1$ by
   Lemma 1, since no decision reads an error that `#recover` built
   ([Agreeing Values](#agreeing-values)). A
   lookahead or the `skip` of an Operators Rule in state $0$, whose
   expression is in state $1$, has an outcome equal in both parses. Its
   expression matches in both or in neither and records no farthest failure
   (A1). The errors recovered in it are discarded at its end
   ([Lookahead](../language/parser-expressions.md#lookahead),
   [`skip`](../language/operators-rule.md#skip)). A variable holds an `int`, a
   `string` or a `bool`, never an error value
   ([Variables](../language/predicates.md#variables)). A negative lookahead and
   a `skip` leave no capture, and a capture inside a positive lookahead
   captures an expression that cannot recover, so its value is equal in both.
   In a parse with insertion, a combinator that backtracks removes the events
   appended since the point that it returns to, an expression with `@error`
   enters its label, and a rule body or an Operators Rule begins an
   activation ([`#missing`](../language/pragmas.md#missing)). Each depends on
   the state and on the outcomes of the parts alone, so the path, the
   activation and the label stay the same in both parses, and the events that
   the combinator appends are those of the parts that it keeps, the same in
   both. An Operators Rule that applies an attempt records the events of the
   attempt again, which are those of an evaluation of its parts and the same
   in both; by (A4) recording them appends the same events in both.
3. *A call answered with the current result of an open growth.* Both parses
   answer it so. The current result is the outcome of a completed body
   evaluation of the growth (item 5), or the failing seed, so it is the same in
   both parses, or agrees in state $1$. In a parse with insertion the current
   result holds the events of that body evaluation, the same in both parses,
   and the call records them on the path again. By (A4), what that appends
   and which of the recovered errors it leaves out are the same in both.
4. *A call answered from an entry.* In a parse with insertion, by (N) the
   entry, the kept result or the step of this item is of a rule that is not
   inserting. The lemmas apply to it, and neither the answer nor the
   evaluation in $\mathcal{R}$ that it stands for reads the insertion state or
   appends an event ([Rules That Do Not Insert](#rules-that-do-not-insert)),
   so the part of (I1) on insertion holds for $x$ in each case below. By (I3)
   the entry is sound, so by Lemma 3
   (I1) and (I2) hold for $x$. A call answered from a result that (D) keeps,
   in its state or in a smaller one, was answered under the conditions of
   Lemma 4, and that result was the outcome and range of an evaluation $x'$ of
   $\mathcal{M}$ that completed before, which satisfies (I1) and (I2). The
   current results and observations that $x$ and $x'$ read are equal in
   $\mathcal{M}$, and by (I1) their outcomes in $\mathcal{R}$ are those in
   $\mathcal{M}$ in state $0$ and agree with them in state $1$, so they match
   in $\mathcal{R}$ as they do in $\mathcal{M}$. By Lemma 4 the outcome of $x$
   in $\mathcal{R}$ is then that of $x'$ in $\mathcal{R}$ if $x$ is in state
   $0$, and agrees with it if $x$ is in state $1$, and agreement is an
   equivalence, so (I1) holds for $x$. By Lemma 4 the range of $x$ in
   $\mathcal{R}$ is contained in the hull of the range of $x'$ in
   $\mathcal{R}$ and of the ranges in $\mathcal{R}$ of the current results and
   observed lookaheads that $x$ reads. Each of these is contained in the range
   that $\mathcal{M}$ gives $x$, the hull of the range of $x'$ and of the
   ranges of the current results and observations that $x$ reads (D): the
   first by (I2) for $x'$; an observation by (I2) for the evaluation of the
   lookahead that made it, whose range it has; and a current result by (I2)
   for the evaluation that gave it in $\mathcal{M}$, the step of the growth
   that $\mathcal{R}$ takes it from, whose range the hull of the result
   contains when $\mathcal{M}$ found the step equal to an earlier result. So
   (I2) holds for $x$. A step of a growth answered in the same way has by Lemma 4 the outcome
   that evaluating it gives, or one that agrees with it in state $1$, and by
   the same argument a range that its range in $\mathcal{M}$ contains. In a
   run of steps of a growth of $L$ taken at once, from current
   results $r_0, \dots, r_{k-1}$ to $r_1, \dots, r_k$, step $i$ read only the
   growth of $L$, with the current result $r_{i-1}$, and observed lookaheads.
   The run is taken from a current result equal to $r_0$, and each of those
   lookaheads has now the observation that its step recorded, obtained without
   reading a current result of $L$. An evaluation that reads no current result
   of $L$ is the same whatever that result is, so each lookahead also has that
   observation while the current result is $r_{i-1}$. By induction on $i$,
   Lemma 4 gives step $i$ the outcome $r_i$, or one that agrees with it in
   state $1$, and, by the argument for a call, a range in $\mathcal{R}$ that
   the range of $r_i$ in $\mathcal{M}$ contains, since that range contains the
   range of $r_{i-1}$ and of the observations of step $i$. So the run has the
   outcomes that evaluating its steps gives, and (I2) holds for it.
5. *A call that evaluates the body of a rule, or grows a leader.* A body
   evaluation is nested in $x$ and satisfies (I1) and (I2). A growth evaluates
   the body with the current result fixed, compares the end of its outcome with
   that of the current result, and either replaces the current result and
   evaluates the body again or stops. Both parses start from the same failing
   seed, so by induction on the steps of the growth they replace the current
   result with the same outcomes and stop at the same step. In a parse with
   insertion a growth keeps with each current result the events of its step
   and records the events of its last result at its end. The events of a step
   are the same in both parses by (I1), so by (A4) the path is the same in
   both at the start of each step and at the end of the growth. By (N),
   $\mathcal{M}$ evaluates each step of an inserting leader, as $\mathcal{R}$
   does.

   This compares evaluations in one state. Where $\mathcal{M}$ makes the call in
   state $1$ and evaluates it in state $0$ by (O), it gives the outcome that
   $\mathcal{R}$ has for the call in state $0$ with the current results of
   $\mathcal{M}$, and a range that contains the one there. In $\mathcal{R}$ the call is in state $1$, and (I1)
   asks that the two outcomes agree. If the call reads no growth open at its
   start, they are $F(\kappa, 0)$ and $F(\kappa, 1)$, which agree by Lemma 1, with
   the same range. Otherwise the current results that it reads agree in the
   two parses by (I1), and Lemma 4 applies with $\lambda = 0$ and
   $\lambda' = 1$, the call having observed no lookahead, so that each growth
   that one of its lookaheads reads counts as read by it: the outcomes agree,
   and the range in $\mathcal{R}$ is contained in the hull of the range in state
   $0$ and of those of the current results, which by (I2) the range of the call
   in $\mathcal{M}$ contains. The caller records the outcome in state $1$, where
   by (A1) recording expectations is the identity, so what the body recorded
   reaches no farthest failure of the caller.

If $x$ is a call whose outcome $\mathcal{M}$ stores, then by (S) $x$ read no
growth open at its start, and by (N) its rule is not inserting. Let $\lambda$ be
the state in which $\mathcal{M}$ evaluated it, which is $0$ under (O). By Lemma 1 its outcome in $\mathcal{R}$ in that state is
$F(\kappa, \lambda)$, by (I1) and (I2) the stored entry is sound, and (I3)
holds after storing it.

The parse is the call of the start rule at $0$ with no open growth, followed for
a whole-input parse by the check for the end of the input
([Whole Input](../runtime/parsing.md#whole-input)). By (I1) it has the same
outcome in both parses, so it gives the same value, the same recovered errors,
and the same farthest failure with its expected items, from which the syntax
error is made ([Syntax Errors](../runtime/parsing.md#syntax-errors)).

A run-time error is an outcome like the others. An entry holds only the outcome
of a call that completed without one, since the parse aborts otherwise, and by
Lemma 3 the call that it answers has the same outcome in $\mathcal{R}$, so
evaluating that call raises no run-time error there either. So the first
run-time error that either parse meets is met by the other at the evaluation
of the same expression in the same state.

*The budget.* In a parse with insertion an attempt is taken by a `#missing`
literal that inserts and, where
[`#missing`](../language/pragmas.md#missing) says so, by recording again an
event of the current result of a growth. By (A4) whether a step takes one
depends on the state, which by (I1) is the same in both parses. Each such step belongs
to an evaluation that $\mathcal{M}$ makes as $\mathcal{R}$ does: the
evaluations that $\mathcal{M}$ leaves out are those of the calls and steps
that it answers, which by (N) are of rules that are not inserting and take no
attempt in $\mathcal{R}$
([Rules That Do Not Insert](#rules-that-do-not-insert)), and the answer takes
none. So the two parses take the same attempts in the same order. The count
of attempts is therefore the same in both at every step, and no step reads it
but the check against the limit: either both parses pass the limit at the
same insertion, and abort with the `MissingTokenLimitError` of that limit and
position, or neither does. Up to that abort the induction above applies to
the evaluations that completed, as it does up to a run-time error. $\square$

## Consequences

**Values.** The two parses return equal values: the same nodes with the same
kinds, ranges, children and fields. Whether two calls return the same node
is not part of the outcome, and no action can observe it, by (A3)
([Memoization](../runtime/parsing.md#memoization)).

**Insertion.** In a parse with insertion the two parses make the same
insertions at the same sites and positions, so they return the same `missing`
values and the same errors for them, and they take the same number of
attempts: the limit of missing tokens stops both parses or neither, whatever
the memo holds. The memo of such a parse holds only results of rules that are
not inserting, which are the results that those rules have in any insertion
state.

**Leaders and members.** A result of a rule of a cycle that read the current
result of a growth open at its start is not stored in the table by (S), and
what (D) keeps of it is dropped with the first growth at its position. This
holds for another leader of the cycle too: a later call of it at that position
grows it again. The result of a call therefore never depends on which calls
the parse evaluated before it.

**Variables.** A call is answered from an entry only with an equal $\eta$, so a
rule that reads variables is memoized per combination of their values. The
exception of Left Recursion, where every call of a growing leader at its
position reads the current result whatever $\eta$ is, holds in both parses
alike.

**Order of storing.** The theorem holds for every choice of which outcomes to
store, so deferring memoization to the second call at a position, or not
memoizing a rule that is called from one place, leaves the result unchanged. The
[linear-cost proof](linear-cost.md) relies on one choice, which
[Conditions for Linear Cost](../runtime/parsing.md#conditions-for-linear-cost)
states as a condition of its bound: of the evaluations of a memoized rule at a
position outside every context of growths, only the first leaves no result.

**Threshold entries.** The [linear-cost proof](linear-cost.md#setting) assumes
a parse that also keeps **threshold entries**: a parse without insertion stores
the result of an evaluation of a threshold rule, a rule that calls no rule,
when the evaluation is long, and looks the key up at every call of the rule. In
an ordinary parse and in a stream the rule is one that the specification does
not memoize; in a Document the same holds of the value-less lexical threshold
rules. Such a parse is an instance of $\mathcal{M}$:

- (S) holds. A read of an open growth inside a call is the answer to a call of
  its leader, and a threshold rule calls no rule and is on no left-recursion
  cycle, so no evaluation of it reads a growth.
- (L) holds, since the key of a threshold entry has the lookahead state, and an
  entry answers only calls in its state.
- (C) and (D) ask nothing, since the rule is on no cycle and no result of it
  reads a growth, and (N) holds, since a parse with insertion keeps no
  threshold entry.
- The key of the entry has the rule or its value-free twin, the position, the
  level restriction and the values of the variables that the rule reads, so it
  is the key $\kappa$ of the call, a twin being a rule of its own.

Which evaluations are long only chooses which outcomes to store, which the
conditions leave free: whether an evaluation is long is known when it ends, it
is a function of the steps that the evaluation took, and no step inside an
evaluation reads it. So the theorem holds of a parse that keeps threshold
entries, with a table that holds them beside the other entries.

An answer from a threshold entry also leaves the examined range of the
evaluation that it replaces, not only a range that contains it. The evaluation
that stored the entry made no call, so no entry answered a part of it, and a
walk of a site inside it that took a record has the examined range of the walk
evaluated in full ([Scope](#setting)). In a Document, an iteration that a run
reuses makes no call either, so the range recorded with it is that of its
evaluation, and an edit that keeps the iteration or the entry moves the range as
it moves the evaluation, by [Lemma 1 of the Documents
proof](documents.md#lemma-1-locality). So the range is that of the evaluation
of the same key in $\mathcal{R}$, which is the same in both lookahead states by
Lemma 1.
