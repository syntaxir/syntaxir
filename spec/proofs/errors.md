# Errors

Arata Furukawa · Last revised 2026-12-31

This proof shows that the errors of a parse are a function of the grammar, the
start rule, the position unit, the input, whether the parse records
expectations and whether it inserts missing tokens: the position of a syntax error, its expected items and the
messages of [`@error`](../language/attributes.md#error), the errors that
[`#recover`](../language/pragmas.md#recover) recovers, and the run-time error of
an action that ends a parse. They do not depend on memoization, on the records
of run sites and skip runs, on the reuse of a [Document](../runtime/documents.md),
on the alternatives that a parser skips by the next character or through
leading trivia, on the lines that the longest match of an Operators Rule passes
over, on the calls that evaluate a value-free twin, or on the
backend that runs the parse. The error of a parse that exceeds the nesting
limit does depend on what the memo holds, and the proof shows that it is the
same on every backend (*The Nesting Limit*). A parse that skips the actions whose values
nothing reads reports the same errors apart from the run-time errors of those
actions (*Recognition and default values*).

## Setting

Fix a grammar, a start rule, a position unit, an input $t$ and a recording
mode, which records [expectations](../runtime/parsing.md#recording-expectations)
or not. The proof covers the parses that no limit stops, with or without the insertion of
[`#missing`](../language/pragmas.md#missing) tokens: [Interruptions](interruptions.md) shows what
a parse that a compute limit, a memory limit or a cancellation stops reports, *The Nesting Limit*
below treats a parse that the nesting limit stops, and *The Limit of Missing Tokens* a parse that
the limit of missing tokens stops. In a parse with insertion the recovered errors of an outcome
include the errors of the insertions on its path, in the order in which they were recorded, and
the reference parse $\mathcal{R}$ inserts with no limit of attempts. A
[stream parse](../runtime/streaming.md) is not treated: the proof covers the
parses that return one result for the whole input, and the
[streaming proof](streaming.md) relates the errors of a stream to them.

A [parse from a reader](../runtime/parsing.md#reader-input) whose reader
returns no error is covered. When it keeps all the input that it has read, it
examines the input $t$ that the reader yields, whatever the sizes of the
reads, so it is a parse of $t$. When it drops input below commit points, it
makes the steps of the parse of $t$ as a string, apart from the operations of
commit points, and ends with the errors of that parse, by the theorem of the
[Reader Input](reader-input.md) proof. That theorem covers the parses that no
compute, input or memory limit, cancellation or read error stops, with the
parses that the nesting limit or the limit of missing tokens stops among them,
and so every reader parse that this proof treats. Either way the
proof treats it as the parse of $t$ as a string.

**Outcomes.** The evaluations of expressions and calls have the outcomes
$\omega = (s, q, v, \varepsilon, o)$ of the [memoization
proof](memoization.md#setting), or abort with a run-time error $E$ of an
action. In $o = (f, X)$, $X$ is a sequence of items without duplicates, in the
order in which the parse first records them at $f$, combined by the operation
$\cdot$ of [Skip Runs](skip-runs.md#setting). An item is an expected item, a
literal, a character class, `any character`, an anchor or a name of
[`@diagnostic`](../language/attributes.md#diagnostic), or the message of an
`@error` that applies at $f$
([Syntax Errors](../runtime/parsing.md#syntax-errors)). A parse that does not
record expectations records no item, and every $X$ of it is empty; it tracks
$f$ all the same.

**The error part of a result.** A parse that fails reports the syntax error at
the farthest failure $f$ of its outcome, with its line and column, with
`Expected`, the expected items of $X$ ordered as
[Syntax Errors](../runtime/parsing.md#syntax-errors) states, and with
`Messages`, the messages of $X$ in the order of $X$. A parse that succeeds
reports the errors $\varepsilon$ that its result keeps, each with its
position, its expected items and messages, and the range of the error value.
A parse that aborts reports $E$. Each of these is read from the outcome of the
evaluation of the start rule at the start of the input, the end of input that
[Whole input](../runtime/parsing.md#whole-input) expects after it included.
So two parses whose outcomes of the start rule are equal, or that abort with
the same run-time error, report the same errors.

**The reference parse.** Let $\mathcal{R}$ be the parse that evaluates every
call, every iteration of every walk and every alternative that it tries, by
the rules of [Parsing](../runtime/parsing.md) and of the language, in the
recording mode fixed above. At every call it evaluates the rule itself, and
it builds the value of every expression. This is the parse $\mathcal{R}$ of
the [memoization proof](memoization.md#setting).

## Lemma 1 (Reference Parse)

The outcome of every evaluation that $\mathcal{R}$ makes is a function of
the expression, the position, the state in which it is evaluated (the
variables, the captures, the lookahead state and the open growths with their
current results, and in a parse with insertion the insertion state of the
[memoization proof](memoization.md#setting): the insertion path, the
activation and the label of the `@error` in force), the grammar, the input,
the recording mode and whether the parse inserts missing tokens. In a parse
with insertion the outcome includes the events that the evaluation appends
to the insertion path. In `rule main = x x $$` with `rule x = "]" #missing`,
on the empty input, the first call of `x` inserts and the second, at the same
position with the same variables, does not, since the path then holds the
insertion of its site for an activation of `x` that began there: the two
calls differ in the insertion path. The top call of the start rule begins
with an empty path, no activation and no label. So the errors that $\mathcal{R}$ reports are a
function of the grammar, the start rule, the position unit, the input, the
recording mode and whether the parse inserts.

*Proof.* By induction on the order in which the evaluations complete. Each
rule of evaluation that the specification gives determines the outcome of an
expression from the outcomes of the evaluations that it makes, in an order
that it fixes, and from the input: a terminal compares characters in the
position unit; a sequence evaluates its elements in order, a choice its
alternatives in order up to the first that matches, and a repetition its
iterations up to the first that fails or consumes nothing
([Combinators](../language/parser-expressions.md#combinators)); a lookahead
and a cut follow their rules, and a `#recover` its steps
([`#recover`](../language/pragmas.md#recover)). An Operators Rule tries its
parts in the order that [Parsing
Rules](../language/operators-rule.md#parsing-rules) fixes and selects the
longest match, the first declared among equals. A call evaluates the body of
its rule, and a call of a leader grows the seed, whose result is unique
([Left-Recursion Growth](left-recursion.md)). An action computes its value
from the values that it reads with the operators and built-in functions,
which are functions of their operands, and raises its run-time errors for
given operands ([Types and Errors](../language/actions.md#types-and-errors));
no operation reads which node is which, by (A3) of the [memoization
proof](memoization.md#assumptions). The record $o$ is built by $\cdot$ from
the records of the failed terminals, of the `@error` and `@diagnostic` that
apply, and of the evaluations made, in the order of evaluation, and nothing
is recorded inside a lookahead or the `skip` of an Operators Rule (A1). The
order of the evaluations is the one that these rules fix, so the order of
$X$ is too. With insertion, each step that
reads or changes the insertion state is a function of the state, by (A4) of
the [memoization proof](memoization.md#assumptions), and the error of an
insertion is made from its literal, its position and the label of the
`@error` in force, which is part of that state, so $\varepsilon$ is fixed with the rest. The errors are
read from the outcome of the start rule (Setting). $\square$

## Lemma 2 (Reuse)

A parse that answers calls from its memo, that reuses the records of run
sites or skip runs, that shares the evaluations of the levels of an Operators
Rule through carries, or that is a parse of a Document after any sequence of
edits, with or without insertion, reports the errors that $\mathcal{R}$
reports.

*Proof.* The [memoization
theorem](memoization.md#theorem-memoization-never-changes-the-result) shows
that a parse that answers calls from a table of sound entries, an empty one
for an ordinary parse, returns the value, the recovered errors and the syntax
error of $\mathcal{R}$, or aborts with the same run-time error, with or without insertion, making the
same insertions. Its outcomes carry $o$ with the order of $X$, so the order of the messages is the same as
well. Its proof treats each walk that reuses a record as the walk that
evaluates its iterations, by [Lemma 1 of Run
Sites](run-sites.md#lemma-1-exactness) and [Lemma 1 of Skip
Runs](skip-runs.md#lemma-1-exactness), which show that a reused record leaves
the enclosing result with the outcome of those iterations. The same holds of
the record of a [scan site](../runtime/parsing.md#scan-sites), by [Lemma 4 of
Run Sites](run-sites.md#lemma-4-exactness-of-scan-records): a walk that takes
the record ends where the walk that went on would end, with the same outcome,
farthest failure and expectations. A parse with insertion keeps no records of
run sites, skip runs or scan sites
([Skip Runs](../runtime/parsing.md#skip-runs),
[Scan Sites](../runtime/parsing.md#scan-sites)), so with insertion this case
is empty. A parse that keeps the [threshold entries](memoization.md#consequences) that
the linear-cost proof assumes is a parse of that theorem too (*Threshold
entries* there), so the lemma holds of it. It treats each
round of an Operators Rule that takes a carry as the round that evaluates its
settled outcome, and each level that takes a recorded failure as the level that
parses the right operand again, by the [Operator Carries
theorem](operator-carries.md#theorem-carries-keep-the-outcome), which shows
that the parse with carries returns what the parse without them returns, with
the same insertions, when the limit of missing tokens does not stop the parse
without them; $\mathcal{R}$ has no limit of attempts, so that premise holds of
it. The
[Documents theorem](documents.md#theorem-document-parses-equal-fresh-parses)
shows that a parse of a Document returns what a parse of its current text from
scratch returns, and the [theorem with
insertion](documents.md#theorem-document-parses-with-insertion) shows the same
of a Document with a limit of missing tokens, with the same insertions.
$\square$

## Lemma 3 (Values That Are Not Built)

A parse that evaluates the value-free twin of a rule at the calls whose
values are not used, that builds the value of a text capture from its match,
and that projects repetitions, as
[Evaluations of Rules](../runtime/parsing.md#evaluations-of-rules) states,
reports the errors that $\mathcal{R}$ reports.

*Proof.* **Twins.** The evaluation of the twin of a rule $A$ in a state has
the outcome of the evaluation of $A$ there apart from the value $v$, and
aborts with the same run-time error. This holds by induction on the order in
which the evaluations complete. The twin evaluates the body of $A$ as $A$
does: the same expressions at the same positions, with the same matches and
ends, and at each call the rule that $A$ calls there or its twin, whose
outcome is the same apart from its value by the induction hypothesis. With
insertion, a `#missing` literal of the body inserts where it does in $A$,
with the same event and error, so the twin appends the same events to the
insertion path; only the `missing` value is not built unless a capture builds
it. A rule has a twin only off every cycle of the analysis with insertion
([Evaluations of Rules](../runtime/parsing.md#evaluations-of-rules)). So the
same terminals fail at the same positions, the same `@error` and
`@diagnostic` apply, and $o$ is built from the same records in the same
order. Each `#recover` of the body is evaluated at the same position with the
same matches, so it recovers the same errors, with the same positions,
expected items, messages and ranges, and $\varepsilon$ is the same. A rule
with a twin has no action, so the run-time errors raised in its body are
those of its inline actions, predicates and bindings. These read captures and
variables. Every capture in the twin builds the value of what it captures, as
in the rule, and the bindings are evaluated alike, so they read the same
values, decide alike and raise the same errors.

A call evaluates a twin only where its value is not used: under a discard, a
negative lookahead, an `#atomic`, a positive lookahead without a capture outside
its nested repetitions, the `skip` of a `#recover` or of an Operators Rule, in
the element of a projected repetition, as a text capture, or in a body whose
action reads only captures. Nothing reads the value there: a capture in an
iteration of a repetition can be read in that iteration alone, and builds what
it captures in the twin too. So the evaluation around the call has the same
outcome with the twin as with the rule. A twin has memo entries of its own, and
an entry of one answers no call of the other, so the memoization theorem applies
to a twin as to any rule.

**Text captures.** The call of a text capture `x:a` evaluates the twin of
`a`, and the value of the capture is the string node of the match, of the
type of `a`. Under the conditions of a text capture the value of `a` is that
string node, so the capture holds the value that it holds in $\mathcal{R}$,
and the action and the predicates, which read `$x` only as `text($x)`, read
the same text.

**Projected repetitions.** The value of the capture `x` of a projected
repetition is the list of the values that `f` takes in the elements, which is
what each call `map($x, (e) => e.$f)` returns in $\mathcal{R}$. The action
reads `$x` only as the first argument of those calls and no predicate reads
it, so every action and predicate computes the same values and raises the
same errors. The calls in the element whose values are not used evaluate
twins, as above. $\square$

## Lemma 4 (Skipped Alternatives)

*A parse that skips alternatives of choices, or lines of an Operators Rule, by
the next character, where
[Evaluations of Rules](../runtime/parsing.md#evaluations-of-rules) allows it,
reports the errors of a parse that evaluates them.*

*Proof.* Let a choice at a position $p$ skip an alternative $a$. By the rule
that allows the skip, the evaluation of $a$ would fail at $p$: it would
consume no input, enter no repetition and make no call other than those on
the way to a terminal $x$ that cannot match at $p$, each of which would fail
there, and it would record only the expectation of $x$ at $p$. None of the
expressions on the way, the first item of a sequence, a capture, a discard, an
`#atomic` and a call, is a `#recover`, so it would recover nothing and leave
$\varepsilon$ empty, and a failure has no value and no effect on variables or
captures ([Evaluation](../language/parser-expressions.md#evaluation)). With
insertion it would insert nothing either. The way to the terminal passes no
`#missing` literal where the evaluation could insert: each expression on the
way begins by evaluating the terminal, so no literal is evaluated before it,
and where the terminal is itself a literal that may insert its text, the
alternative is skipped only where the literal cannot match by an insertion
([Evaluations of Rules](../runtime/parsing.md#evaluations-of-rules)). So the
evaluation would append no event and take no attempt. So its
outcome would be a failure at $p$ with $o = (p, [x])$, and the choice would go
on to the next alternative in the same state.

The skip leaves the same state and records the expectation of $x$ at $p$,
except where recording it could not change the expectations that the parse
reports, which leaves $c \cdot (p, [x])$ and $c$ with the same reported
errors in each case. Inside a lookahead or the `skip` of an Operators Rule
recording is the identity (A1). When $p$ is before the farthest failure $f$ of
the record $c$, $c \cdot (p, [x]) = c$. In a parse that does not record
expectations, the item would be dropped, and the farthest position is
tracked either way ([Recording
Expectations](../runtime/parsing.md#recording-expectations)): the rule that
allows the skip requires it to move $f$ to $p$ when $p$ is past it, as the
evaluation would
([Evaluations of Rules](../runtime/parsing.md#evaluations-of-rules)). So each skip leaves
the outcome of its choice, and by induction on the order of completion every
outcome, as the evaluation of the alternative would. Where the parse also
answers calls from a memo, the skip leaves the memo as the evaluation would
leave it, so every later call is answered as after the evaluation.

The same holds of a line that a longest match passes over. By the rule that
allows this, its evaluation would fail at each of its first terminals at $p$ in
turn, make no call, pass no cut and insert nothing, and would record the
expectations of these terminals in the order of the line. The skip records them
in that order, so it leaves the record that the evaluation leaves, which for
several expectations $o_1, \dots, o_k$ at $p$ is
$c \cdot o_1 \cdots o_k$. A line that fails without a cut is no candidate, so the
match selects the same operator in the same state. $\square$

## Lemma 5 (Alternatives Skipped Through Trivia)

*A parse that skips alternatives of choices through leading trivia, where
[Evaluations of Rules](../runtime/parsing.md#evaluations-of-rules) allows it,
reports the errors of a parse that evaluates them.*

*Proof.* Let a choice at a position $p$ skip an alternative $a$ in this way.
The way to the terminal $x$ of $a$ is that of Lemma 4, except that its last
call is of a scan rule, whose body is a repetition of one character class $C$
without bounds and whose evaluation makes no value, and the item after that
call is $x$: a non-empty literal, a class or a choice of those. Let $q$ be the
position where the run of $C$ from $p$ stops. The skip is allowed only where
none of the first characters of $x$ can begin at $q$.

The evaluation of $a$ would enter the calls on the way and walk the repetition
from $p$. The walk matches the run and ends at $q$, where its last iteration
fails and records the item of its test of $C$; a walk that takes the record of
a scan site instead ends at $q$ with the same failure and expectation ([Lemma 4
of Run Sites](run-sites.md#lemma-4-exactness-of-scan-records)). The repetition
has no minimum, so it matches. The scan rule makes no value, so no action runs
after its body and no run-time error ends the parse there; the other rules on
the way fail, and their actions do not run. So $x$ is evaluated at $q$ and
fails there: a literal or a class records its item at $q$, and a choice tries
each alternative in order, each of which fails at $q$ and records its item. No
expression on the way is a `#recover`, a failure has no value and no effect on
variables or captures
([Evaluation](../language/parser-expressions.md#evaluation)), and every rule
called on the way is called at binding level 0, reads no variable and is not
memoized outside a Document, whose parses evaluate the alternative. So the
outcome of $a$ would be a failure at $p$ with $o = (q, [C, x_1, \dots, x_k])$
for the item of $C$ and the items $x_1, \dots, x_k$ of $x$ in order, with no
entry stored in the memo, and the choice would go on to the next alternative in
the same state. A parse that inserts missing tokens evaluates the alternative
([Evaluations of Rules](../runtime/parsing.md#evaluations-of-rules)), so with
insertion no alternative is skipped through trivia.

The skip reads the run and the character at $q$ without advancing, leaves
the position at $p$ and records those expectations at $q$, so it leaves
$c \cdot (q, [C, x_1, \dots, x_k])$ where the evaluation does. Inside a
lookahead or the `skip` of an Operators Rule recording is the identity (A1)
in both. A parse that does not record expectations records no item, and the
skip moves the farthest position to $q$ when $q$ is past it, as the
evaluation would. The skip keeps the records and the state of the scan site
as the walk keeps them, and whichever records a site holds, a walk gives the
same outcome (Lemma 4 of Run Sites), so the later walks of the site are not
changed either. So the skip leaves the outcome of its choice, and by
induction on the order of completion every outcome, as the evaluation of the
alternative would. $\square$

*Threshold entries.* In a parse that keeps the [threshold
entries](memoization.md#consequences) of the linear-cost proof, the skip of
Lemma 4 leaves, by the same rule, the entry that the evaluation would store. The
outcomes do not rest on it: an entry that is stored or left out only changes
which calls the parse evaluates, and the memoization theorem holds for every
choice of the results that are stored. The way of Lemma 5 calls no threshold
rule where its last rule has no action: each rule on it but the last calls a
rule, and the last is a scan rule, whose only repetition is a scan site, so
without an action it is [covered by
records](../runtime/parsing.md#rules-covered-by-records) and keeps no threshold
entry. So no entry is missing after such a skip. A scan rule with an action is a
threshold rule, and a parse that keeps the entries evaluates an alternative
whose way ends in one. Lemma 6 below reads the memo as the specification fixes
it. Whether an evaluation is long is a function of the positions where its repetitions, skips,
operands and applications of operators end, which are the same on every backend, so the
threshold entries are the same on
every backend as well, and its proof holds with them.

In the grammar

```sxir
@start
rule main = stmt+ $$
rule stmt = sp ("foo" / "fob") / sp [0-9] / sp "bar" ";"
rule sp = [ ]*
```

the second `stmt` of `foo   x` begins at column 4, and each of its
alternatives consumes the blanks and fails at column 7. Every parse reports
`1:7: syntax error: expected "bar", "fob", "foo", [ ], [0-9]`, whether it
evaluates the three alternatives or skips them: the class of the run and the
items of each terminal are expected where the run stops, not where the
alternative began.

## Theorem (Errors Do Not Depend on How a Parse Is Run)

Every parse of the grammar from the start rule on the input, in a recording
mode, with or without the insertion of `#missing` tokens, that no limit
stops, that is not a stream parse and, if it reads a reader, whose reader
returns no error, reports the errors that $\mathcal{R}$ reports,
whichever calls it answers from its memo, whichever records it reuses,
whichever Document it parses, whichever calls evaluate a twin, whichever
alternatives it skips by the next character or through leading trivia and
whichever lines of an Operators Rule it passes over. These
errors are a function of the grammar, the start rule, the position unit, the
input, the recording mode and whether the parse inserts missing tokens.

*Proof.* A reader parse reports the errors of the parse of its input as a
string, by the paragraph on reader parses above, so it suffices to show the
theorem for the other parses. Lemmas 2 to 5 compose: the induction of the
memoization theorem holds with the twins of Lemma 3, whose outcomes differ
only in values that nothing reads, and with the skips of Lemmas 4 and 5, which
leave every outcome as the evaluation would, and Lemma 1 gives the function.
$\square$

## The Nesting Limit

A parse that exceeds the [nesting limit](../runtime/parsing.md#limits) ends
with a run-time error and no value. This error is not a function of the
grammar and the input alone. The limit bounds the nesting of the calls that a
parse evaluates, and a call that the memo, a growing result or a Document
answers does not nest, so whether a parse exceeds the limit depends on what
its memo holds ([Memoization](../runtime/parsing.md#memoization)): on the
store policy of its kind of parse and, in a Document, on the earlier parses.
What it does not depend on is the backend.

### Lemma 6 (the Nesting Limit Across Backends)

*Let two parsers run the same kind of parse of the grammar on the input with
the same options, at any optimization settings and with or without limit
controls; if it is a parse of a Document, let the two Documents have the same
history. Let no compute limit, memory limit or cancellation stop either. Then both exceed the nesting
limit or neither does, and if they do, both end with the error of the limit
after the same evaluations.*

*Proof.* The nesting depth at a point of a parse is the number of entries
that are active there of recursive rules, of Operators Rules, and of the
operands that nest like them
([Limits](../runtime/parsing.md#limits)); the twin of a rule is as recursive
as the rule. So it is a function of the evaluations that are open at the
point.

The specification fixes which evaluations a parse makes. Which results the
memo stores and answers is exact and the same on every backend, for an
ordinary parse, a stream and a Document; so is which walks take a record of a
skip run, a run site or a scan site, which levels of an Operators Rule take a
carry, and which steps of a growth are reused, the cap of the comparison
included; and which of a rule and its twin a call evaluates is no choice of a
backend or of a setting
([Evaluations of Rules](../runtime/parsing.md#evaluations-of-rules),
[Compute Units](../runtime/parsing.md#compute-units)). The one choice that
the rules leave to a parser is the alternatives that it skips.

A skip, by the next character or through trivia, is allowed only where the
calls on the way stay within the nesting limit. So the evaluation that it
stands for would not exceed the limit, and a parser that evaluates the
alternative and one that skips it both go on to the next alternative. The
skip leaves the memo as the evaluation would leave it, with or without limit
controls: it marks the positions as seen, counts the calls of each memoized
rule and stores the failures that the evaluation would store. So after the
skip the two parsers hold the same memo, and by induction on the order of
evaluation every later call is answered from the memo on both or evaluated on
both, at the same depth. Where the calls on the way would pass the limit,
neither parser skips, both evaluate the alternative, and both exceed the
limit at the same entry. $\square$

The rule that a skip stores what the evaluation would store is what the
lemma rests on. In the grammar

```sxir
@start
rule main = (a "!" / a "?" / "x") (pre / r) $$
rule pre = "((((" (a / "y") "z"
rule r = "(" r / a / "y"
rule a = "x" a?
```

on the input `x((((y` with a nesting limit of 5, the first two calls of `a`
make the rule store its results. In `pre`, the alternative `a` at the `y`
fails by its first character, and its evaluation stores that failure, so a
skip of it stores the failure too. `pre` then fails at `z`, and `r` nests
five entries down to the `y`, where it calls `a` again. The memo answers the
call, nothing nests, and the parse succeeds on every parser. A skip that left
out the entry would make this call a sixth entry: the alternative could not
be skipped, and its evaluation would exceed the limit.

**Backends.** Each backend of the engine and each generated parser implements
the rules of the specification that Lemma 1 cites, with the memo, the records,
the Documents, the twins and the skips that Lemmas 2 to 5 allow. The proof cites the
specification only, so that a backend follows those rules is its conformance
to the specification, which the tests of each backend check against the
others, and not a statement of this proof. Given it, the theorem holds of
every backend, and two backends report the same errors for a parse that no
limit stops. What a compute limit, a memory limit or a cancellation reports,
and where it stops a parse, are those of [Interruptions](interruptions.md),
and the error of the nesting limit is that of Lemma 6.

**Recording mode.** A parse that does not record expectations reports the same
position, the same line and column, and succeeds or fails exactly when the
parse that records them does: recording changes $X$ and nothing that an
evaluation reads, since no operation reads the expectations, and the
farthest failure is tracked in both. Its recovered errors have the same
positions and ranges.

**Recognition and default values.** A [recognition](../runtime/parsing.md)
and a parse with [default values](../language/actions.md#default-values) do
not run the actions whose values nothing reads, so they raise no run-time
error of those actions
([Whole-Rule Action](../language/operators-rule.md#whole-rule-action)). They
keep the actions of the rules called inside the captures that predicates
read, so every predicate decides as in a parse that runs every action. When
the parse that runs every action ends with no run-time error, the
recognition and the parse with default values therefore make the same
evaluations with the same outcomes apart from the values, and report the same
syntax error and the same positions, ranges, expected items and messages of
the recovered errors.

## The Limit of Missing Tokens

A parse with insertion that takes more attempts than its limit ends with a
`MissingTokenLimitError` and no result. No step reads the count of attempts
but that check, so a parse that the limit does not stop reports the errors of
$\mathcal{R}$, which has no limit. Whether the limit stops a parse does not
depend on its memo: the memoized parse takes the attempts of the parse that
evaluates every call, in the same order
([Memoization](memoization.md#theorem-memoization-never-changes-the-result),
*The budget*), and a parse of a Document takes those of a parse of its text
from scratch ([Documents](documents.md#missing-token-insertion), *Attempts*).
It does depend on carries, which the specification fixes for
every backend: a level that takes a carry attempts no insertion
([Expressions That Repeat Cost](../runtime/parsing.md#expressions-that-repeat-cost)),
so a parse with carries takes at most the attempts of the parse without them
([Operator Carries](operator-carries.md#theorem-carries-keep-the-outcome)).
That every backend takes the same attempts is its conformance to those rules.
