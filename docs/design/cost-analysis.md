# Cost Analysis

> [!WARNING]
> This page describes the target architecture. The code may still differ from it.

`sxir lint -classify` tells you how the cost of a parse can grow with the length of the input. This page explains how
that answer is built and how much of it is proved: a normalized view of the grammar that analyses read instead of the
source, a classifier that finds the places where work can repeat, an exclusion analysis that shows many of those places
are harmless, and records that parsers keep so that some of the rest stop being a problem. The contract that a user
relies on is [Classification](../../spec/runtime/parsing.md#classification); the decisions are [record
064](records/064-grammar-complexity.md), [record 069](records/069-exclusion-analysis.md) and [record
067](records/067-repetition-run-records.md).

## The Problem

Memoization bounds how often a rule body runs at one position, and that is not the same as linear time. A repetition
that scans ahead and then fails gives its input back to the choice around it; the next alternative can start inside the
input the scan already read, and read it again. The memo does not share that work because no rule was called twice at
the same position. Values add a second way: an action that copies a growing value at every level of a recursion costs
the sum of all its sizes. A small grammar can therefore be quadratic, cubic or exponential, or build a value whose size
is exponential, and nothing in its source looks wrong.

The classifier has to answer a question that cannot be decided exactly (it would decide whether a grammar's language is
empty). So it is built to be **conservative in one direction**: the two best classes are promises, `polynomial` and
`exponential` are estimates that come with a witness, and `unknown` claims nothing.

| Class | Meaning |
|:--|:--|
| Linear (`linear`) | the cost is at most c · (n + 1) for an input of length n; a promise |
| Linear given an environment bound (`linear-env`) | the cost is at most c · K · (L + 1) · (n + 1); a promise |
| Polynomial (`polynomial`) | an estimate of a bound, with a witness for every condition that fails: the path of calls and expressions that shows each cause |
| Unknown (`unknown`) | no claim: a condition for linear cost fails that no witness accounts for; the degree of the witnesses it has is an estimate from them alone |
| Exponential (`exponential`) | an estimate of growth, with a witness |

The constant c depends on the grammar and the backend, not on the input. K is the largest number of different
combinations of variable values with which a parse of the text from scratch reaches one position;
[Classification](../../spec/runtime/parsing.md#classification) has the exact definition. L is the length of the longest
string in a variable that the parse copies or compares, and 0 when no variable holds a string. L is at most in
proportion to n, so the second bound can be quadratic even when K is a constant, and higher when K grows with the input.
Only the first class promises linear cost.

The asymmetry is deliberate. A promise that is wrong costs a user an outage; an estimate that is pessimistic costs a
user a look at a grammar. Where the analysis cannot be exact it over-approximates: it assumes that every predicate can
both succeed and fail and that every continuation is reachable.

## What Is Proved

The [Linear Cost](../../spec/proofs/linear-cost.md) proof goes from the
[conditions](../../spec/runtime/parsing.md#conditions-for-linear-cost) to the two bounds. It has no open hypothesis, but
it has premises, and the steps before and after it have a different standing.

| Statement | Standing |
|:--|:--|
| The conditions and the premises on records give the two bounds on the cost | Proved |
| The compute units of the parse have a bound of the same form | Proved for a parse that is not a stream; for a stream the total length of the texts it takes is added |
| The parsers keep the records that the proof needs of repetitions | Proved from the rules of the specification, for parses without missing-token insertion; that each backend follows the rules is checked by conformance tests |
| The parsers store the results of long evaluations of **threshold rules** | Required by the specification of every parser, outside a Document and missing-token insertion, and checked by conformance tests; a Document is an exception, described below |
| The classifier reports the two classes only when the conditions hold | Checked by tests, which measure random grammars and controls; not proved |
| The time of a parse is in proportion to its cost, and its memory to its cost plus the input | Required by the specification of every backend, outside a Document and missing-token insertion, the time in expectation, times the [search factor](../../spec/runtime/parsing.md#searches-by-hash) and apart from the walks to [replaced entries](../../spec/runtime/parsing.md#replaced-entries); the proof that the lowering meets the requirement is pending |

**Threshold rules.** These are rules that call no rule, have a scan without an upper bound, and are not covered by the
records of repetitions, for example because of an action or a predicate on the text of a capture; an Operators Rule without calls is
one. A parser stores the result of an evaluation of such a rule that goes far, 16 position units or more, as a
[threshold entry](../../spec/runtime/parsing.md#threshold-entries), and a later call at the same position, with the same
values of the variables that the rule reads, takes it. With these entries the promises cover the rules too.

A Document keeps no such entries. It stores every result of these rules, but it can miss one, for example when two
bindings gave a variable equal strings. When the start rule reaches no threshold rule, other than the scan-only rules
that the specification exempts, and no covered rule that reads a variable, the promises hold for a Document in full.
When it reaches one, they hold for the cost
apart from the evaluations of these rules, and no bound of those evaluations together is promised. The classification
does not tell the two cases apart. [Classification](../../spec/runtime/parsing.md#classification) has the details.

**Compute units.** The bound is about logical events that the specification lists, so it is the same number on every
backend, and a [compute limit](../../spec/runtime/parsing.md#cancellation-and-compute-limits) counts the same events. A
grammar of the class linear also gets a **budget**, the bound with constants that the classifier derives from the
grammar. The proof gives the form of the bound; the constants themselves are checked by tests, and
[record 079](records/079-derived-compute-budget.md) has their derivation. The constants are too small for one kind of
parse: they do not count the walks below the hot span that later calls of a leaf rule at one position repeat. The bound
on the class holds there, and the budget does not. The budget is reported and never applied.

**Kinds of parses.**

- *Whole input*: the bounds hold as stated.
- *Streams*: a text costs its length there, so the total length of the texts is added to both bounds.
- *Documents*: after any sequence of edits, the compute units of a parse have the same bound, with the exception for
  the rules above. A Document also does work that no unit counts, such as applying edits to stored results,
  searching the results that earlier parses left and moving values. The proof bounds that work only for the engine and
  for parses whose actions do not read the elements of a list, or the children of a node, that an edit moved, and only
  in terms of what the Document retains and, where the start rule reaches a threshold rule other than the scan-only
  rules or a covered rule that reads a variable, of the steps that the parse makes. Where `map`, `filter`, a fold or
  `concat` makes such a read, it places every element again each time, and no bound covers it. That a parse after edits
  costs at most a constant factor more than a fresh parse is a
  [target](../../spec/runtime/documents.md#bound-of-a-document-parse), not a result:
  [Document Reparse Cost](../../spec/proofs/document-reparse.md) derives it from assumptions that are still open, and
  shows by a counterexample that one of them fails where another does not hold.
- *Missing-token insertion*: such a parse keeps fewer results and records, and is outside the promises.

## Units, Continuations and Scanning Sources

The classifier works with three notions for repeated scans.

- A **scanning source** is an expression whose cost is the length of the input it examines: a repetition without an
  upper bound, the skip of a `#recover` that is not a [reused skip](../../spec/runtime/parsing.md#skip-runs), the growth
  of a left-recursive rule at a new position, the operators that an Operators Rule applies, and a copying operation
  whose operand is not bounded in size. A fold counts as a copy of the list that it visits, although it builds nothing
  from the list.
- A **unit** is an expression after whose failure the parser continues at the position where the unit started: an
  alternative of a choice other than the last, one iteration of a repetition, the expression of an option or of a
  lookahead, the base of a `#recover`.
- A **continuation** of a unit is what the parser can evaluate next at that position: the later alternatives of a
  choice, the next iteration of the enclosing repetition, what follows an option.

A unit is **committing** for a continuation if abandoning it means that nothing the parser evaluates next can read what
the scan read again, and nothing copies again what the two matched together. It can be committing in four ways: its
first characters and those of the continuation differ once the calls that both make first are set aside; all its scans
lie inside those shared calls, which the continuation reuses; the word it begins with, such as a keyword, rules out the
continuation before the end of the word; or the [exclusion analysis](#the-exclusion-analysis) shows that the two part
within a few symbols. The first three do not hold when both evaluate one copying operation on the input of the shared
calls: a copy costs the size of what its captures hold, which lies before the character at which the two part. Nor does
a word rule out a continuation that can evaluate a copying operation of the unit before the end of the word. The paths
that the classifier compares therefore keep the predicates, the bindings and the actions of the rules that they look
into. A grammar whose units are all committing, and whose other conditions hold, is linear. A unit that contains a
scanning source and is not committing, because a continuation can start again inside the input the source examined, is a
cause. Causes nested in one another through rule calls raise the degree: a repetition restarted inside a restarted
repetition is cubic. When they nest in one another without bound through a recursion, no degree follows and the class is
unknown.

```mermaid
flowchart TD
  G[Grammar as written] --> V[Normal view]
  V --> C[Collect units, sources, bindings]
  C --> K{Committing for each continuation?}
  K -- first characters differ after shared calls --> OK[Linear]
  K -- every scan lies inside the shared calls --> OK
  K -- its words exclude the continuation --> OK
  K -- exclusion analysis: they part within a few symbols --> OK
  K -- no --> W[Cause with a witness]
  W --> P[Polynomial or exponential, or unknown]
```

## Values and Copies

An action costs the size of what it builds or examines. Joining strings, `concat`, `map`, `filter`, a fold and a cast to
a list type are **copying operations**. Taking the text of a node is not one: outside a stream it denotes a range of the
input. A copying operation is harmless when all its copies in a parse add up to at most the input. The classifier shows
that with a few ideas.

- **Own values.** A value is own when its size is at most in proportion to the input that its match consumed. Own values
  of different matches add up to the input. A value that holds a capture from a positive lookahead is not own, because
  the match does not consume that input, and neither is the value of a variable. An action keeps its value own only if
  it reads each recursive call at most once.
- **Held reads.** Names hide copies: a capture, a member, a variable or a lambda parameter can all hold the value of the
  same recursive call.
  The classifier therefore counts reads by the call, not by the name, and follows these reads:
  - A read of a capture, a member or an index is a read of every call whose value that part can hold. A part that is
    not known exactly counts as every call that it can hold.
  - A read of a variable, or of the value of a called rule that returns one, is a read of what the bindings that can
    reach it bind.
  - A read of a lambda parameter is a read of what the elements of its list hold, and a read of the accumulator of a
    fold, of what the initial value and the values of the lambda hold.

  All reads of one call add up. The exceptions are reads that exclude each other and reads of parts known to hold
  different values, such as two different constant indexes: of these only the part read most counts. So the count can be
  too high. When each level copies the value of the level inside once, the class is quadratic or higher, because the
  sizes of all levels add up. When a copy that goes into the value of the rule reads it twice, the value doubles at each
  level, and the class is exponential.
- **Folds.** A fold visits its whole list, and its accumulator is copied at each step if the lambda joins to it. The
  classifier bounds one step by how the size, the largest element and the number of elements of the accumulator depend
  on their earlier values. From that it reads whether the accumulator keeps its size, grows by a polynomial or can
  double.

When it cannot bound the size of a value, the class is unknown.

## Variables and Guards

The memo keeps one result for each combination of the variable values that a rule reads, so the number of values is a
factor of the cost. A binding that reads the variable's own earlier value and passes the result down a recursion can
make a new value on every path, which is exponential.

A variable with **finite values** avoids both: a `bool`, a variable bound only to constants, or an `int` whose values
the classifier can enumerate. A **guard** makes an `int` finite: a predicate directly before or after the binding that
compares the bound value with constants, with nothing between them that reads input or calls a rule. The class is then
linear, and the report shows the bound on the combinations as `K`. A guard elsewhere does not count, since a call could
see the value before the test rejects it. Variables without finite values give the class linear given an environment
bound, if their bindings do not feed on themselves.

## Left Recursion

A left-recursive rule grows its result step by step, and each step evaluates the bodies of its cycle again at the same
position. Two things keep that linear: no scan runs again at that position in each step, and the growth, once it has
read to some end, is not thrown away and started again from inside. The classifier therefore treats a growth at a new
position as a scanning source and each step after the first as a unit. In a cycle where several rules grow, it also
requires that one growth does not carry another that a step can drop. A left-recursive rule that is called once at a
position is linear; the usual cause is a caller that abandons it and moves on by one character.

## The Cost View

Spelling hides equality. Whitespace written as an unrolled loop and whitespace written as a repetition are the same
language, and an analysis that compares shapes sees two different things. The classifier therefore reads not the grammar
but its **normal view**, the grammar rewritten by normalization rules whose laws are proved in
[grammar-laws](../../spec/proofs/grammar-laws.md): spliced groups, flattened choices, duplicate and subsumed
alternatives dropped, runs of single-character alternatives merged into a class, repetitions merged, and alternatives
that begin alike left-factored. A parser never runs the view. It exists so that analyses compare shapes and not
spellings.

An analysis of what a rule *matches* needs the view to preserve meaning: the same match or failure, the same end, the
same environment. The classifier needs a second property: the view must keep the **cost** of the grammar within a
constant factor, or an improvement of the view would be a way to hide a slow grammar. A rule of the view that drops an
evaluation is allowed to do so only when that evaluation was one the grammar never makes, or one it makes again in a
state where it already made it, and only if the repeated evaluation calls no rule that the memo leaves unanswered. Then
its second evaluation costs at most what its first cost, and the first is kept, so the drop cannot compound through
recursion. Rules that change what the runtime sees (the labels `@error` and `@diagnostic`, inlining) are off for the
classifier, because they change expectations and which evaluations the memo answers.

The view shares every node that no rule changes with the grammar and keeps the source positions of the nodes it
rewrites, so a message of the classifier points into the grammar as written. What the runtime decides from the grammar
as written (the cycles of left recursion and their leaders, the memoized rules, the rules that call no rule, the
variables that key the memo, the run sites) stays decided from the grammar, not from the view.

The tests check the first property on the bundled grammars, apart from the proofs: every rule of a view is entered as a
start rule and must match exactly where the rule of the grammar matches, and end where it ends. The inputs are the
inputs written for the grammar, inputs generated for its rules, the input at each place where a parse of those calls a
rule, whether the call matches or fails, and variants of them: changed by one character, repeated, or with a literal of
the rule before or after. They check the view that the classifier reads, the view for analyses of matching, and the view
of each law alone, so that a difference names its law; a broken variant of each law, which changes what its rewrites
match, must make the check fail on every grammar where a parse can reach a rewrite of the law.

## The Exclusion Analysis

Comparing the first characters of a unit with those of its continuations misses a common, harmless shape: two
alternatives that both begin with a call to the same rule, such as an identifier, and part one or two symbols later at a
literal. The first characters are the same, so the character test cannot call the unit committing, and yet the work that
repeats is a call to a rule that the memo answers.

The exclusion analysis compares **symbols** instead of characters, where a call of a rule is one symbol. It enumerates
the paths of a unit and of each continuation, and asks whether they **part**: after the symbols that both evaluate
alike, do they reach a symbol that at most one of them can pass? If every pair of a unit and a continuation parts within
a few symbols, and the symbols evaluated before they part are cheap (a constant cost, or no more than the unit paid for
them at the same position), then the continuation repeats only cheap work and the unit is committing.

Three properties define its character.

- It is a **cost argument, not a rewrite**. It changes no parser and inserts no cut. It only lets the classifier say
  linear in more cases.
- It is **bounded**. The number of paths, the length of a path, the number of rule bodies expanded for a pair and the
  total steps of one comparison are all limited. A comparison that exceeds its limit is *undecided*, which leaves the
  unit a cause. The analysis never guesses; it gives up.
- It treats **whitespace by convention**. A rule whose shape makes it trivia (a greedy repetition that depends only on
  the position and the variables it reads) is recognized from its body and its calls are compared by position.

The classifier uses the analysis by default. The proof covers units that commit in this way as the conditions define
them. That the analysis decides that definition correctly is checked by measurement: random grammars that the classifier
calls linear are measured, with a family built to share prefixes, separators, trivia calls and lookaheads.

## Run Records

Some units are neither committing nor cheap. A scan really is read again. A parser can make that cheap if the second
read is a lookup.

A **run site** is a repetition that records, for each position (and the values of the variables its iterations read or
bind) where a walk of its iterations began, where the walk ended and what it collected: the elements, the recovered
errors, the farthest failure and the input it examined. A later walk that reaches a recorded position with equal values
of those variables takes the rest from the record instead of walking again. The idea generalizes the skip runs of
whitespace and comments to ordinary repetitions.

A record may replace a walk only if the rest of the walk is a function of the position, the variables and the input, and
replaying it leaves the parse exactly as the walk would. A repetition is therefore a run site only when:

- it has no maximum and no cut applies to it from inside its element;
- its element has no Operators Rule, stream, missing-token insertion or diagnostic label, because what they do depends
  on more than position;
- everything unbounded in its element is itself a run site or repeats one character, and every rule the element calls is
  called without a level, is not left recursive and meets the same conditions;
- some iteration can be reached again, because a repetition that is walked once per position has no walk to reuse.

The conditions are eligibility, not heuristics: a repetition that does not meet them runs as before. The mechanism is
exact, so it never changes a result, an error or an expectation; it changes how many times the parser reads the same
input. [Run Sites](../../spec/runtime/parsing.md#run-sites) is the contract and
[optimization 133](../optimizations/logs/133-run-records-of-restarted-repetitions.md) is the measurement.

The engine and the generated parsers keep these records, and count the same compute units with them. For a repetition of
one character in a rule that calls no rule they keep **scan sites**, simpler records that answer a later walk from the
same start.

The classifier relies on records in two places:

- A rule that only scans, such as one for whitespace, can be called again at the same position by every level of a nest,
  because its records make each later call cheap.
- The skip of a `#recover` that calls no rule and meets the other conditions of a
  [reused skip](../../spec/runtime/parsing.md#skip-runs) is no scanning source, because its **skip runs**, the records of
  its repetitions, answer the later walks.

It does not rely on run records for a repetition that restarts at later positions, which stays a scanning source even if
it is a run site. Such a grammar can cost linear steps and still be classified polynomial.

## Reading the Report

The class line gives the class of the start rule, and with it the bound on `K` or the degree.

- A **budget** follows the class linear.
- Each **witness** names one cause: the scan or the copy, the unit that is abandoned after it, the continuation that
  starts again, and the repetition or recursion that repeats this. The place to change is usually the abandoned unit.
- Each **reason** of the class unknown names the condition that could not be shown and where. It is no evidence of
  growth.
- An unknown class with witnesses shows their largest degree as the witnessed degree.

A witness follows from the shape of the grammar alone, so it can be checked by measurement: compute units are the same
on every machine, and doubling the input shows the growth. The recipe [Rewrite a Grammar to Linear
Cost](../cookbook/linear-rewrites.md) has a grammar for each cause, its rewrite, and the units of both.

| Cause | Direction of the rewrite |
|:--|:--|
| A scan restarts after an alternative fails | Scan once, and put what may follow into the same alternative |
| A lookahead scans at each iteration | Test once after the repetition, or look at a bounded part |
| A left-recursive rule or an Operators Rule is abandoned and called again | Factor the caller, so that it calls the rule once at a position |
| A value is copied at each level or step | Return the node and take its text once |
| A variable has many or long values | Bind a guarded `int`, a `bool` or a constant |
| A variable or a value doubles | Keep the property that is needed, such as a count |

## Known Limits

- **Classes that are too high.** The classifier assumes that every predicate can fail and every continuation can be
  reached, compares a bounded number of paths and symbols, and does not count on run records for restarted repetitions.
  The slow input that a witness describes may not exist.
- **Unknown grammars.** Large grammars often are unknown: of the ready-made parsers, only JSON is classified linear. A
  grammar of the class unknown can be linear.
- **Two linear cases in one class.** The report does not say whether a grammar reaches a threshold rule, or a covered
  rule that reads a variable, on which the promise for a Document depends.
- **Predicted, not measured.** The constants are not part of the class. A parse usually stays far below its budget,
  but one that repeats short walks of a leaf rule can pass it (see [Compute units](#what-is-proved)).

The [compute limit](../../spec/runtime/parsing.md#default-limits), on by default, bounds a parse whatever its class.

## Where the Pieces Are

| Piece | Where | Contract |
|:--|:--|:--|
| Normal view | The cost view, a Core IR module derived by the laws, in `internal/analysis/complexity` | the laws of [grammar-laws](../../spec/proofs/grammar-laws.md), [cost view](../../spec/core-ir/cost-view.md) |
| Classifier | `internal/analysis/complexity`, reached through the lint package and its `super-linear` check | [Classification](../../spec/runtime/parsing.md#classification), [linear-cost](../../spec/proofs/linear-cost.md) |
| Exclusion analysis | `internal/analysis/complexity` | [record 069](records/069-exclusion-analysis.md) |
| Run sites | The site numbers are an analysis on Core IR in `internal/middleend/corepass`, shared through the analysis manager; the run records are kept by the shared parser state in `internal/runtime/state` | [Run Sites](../../spec/runtime/parsing.md#run-sites), [run-sites](../../spec/proofs/run-sites.md) |

The cost view is a module of its own, apart from the Core module that the optimizations rewrite, because the proofs of
the classification speak about the view; [Architecture](architecture.md#static-analysis) places it among the tools.

## Related Topics

- [Linting](../guide/linting.md#classifying-the-parse-cost): reading the classification of your own grammar.
- [Linear Rewrites](../cookbook/linear-rewrites.md): turning a cause into a linear grammar.
- [Record 064](records/064-grammar-complexity.md): the cost model, the classifier and its safeguards.
- [Record 066](records/066-limits-by-purpose.md): the limits that bound what the classifier cannot.
- [Record 071](records/071-doubled-recursion-values.md): when copies of a value of a recursion make it exponential.
