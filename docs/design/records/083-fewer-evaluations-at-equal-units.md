# 083. Fewer Evaluations at Equal Units

- **Status**: Partially Implemented: Mechanisms A and C are implemented; Mechanism B was prototyped, gained nothing
  measurable and is not implemented
- **Author**: @ornew
- **Date**: 2026-11-30

## Summary

A left-recursive grammar of arithmetic makes many more rule calls than the expression it parses needs. On the
benchmark input of 20,000 terms, `examples/calculator/calc_lr.sxir` makes 496,400 rule calls: about 25 per term,
against 118,070 for the same language written as an Operators Rule (`calc.sxir`). Most of those calls fail at once
or return a result that the parse already holds. The generated Go `Parse` takes 6.8 times as long as
`go/parser.ParseExpr` on this input in the run of 2026-10-29, against a target of 2.0.

The total of compute units is fixed by the grammar and the input ([Compute
Units](../../../spec/runtime/parsing.md#compute-units)): a parser may skip work only if it counts the events that the
skipped evaluation would have counted and leaves the memo as that evaluation would have left it. This record
proposes three mechanisms that cut evaluations under that rule:

- **Guards through leading trivia.** Skip a call whose first terminal follows a run of trivia, such as
  `neg = ws op:("-" / "+") ...`, when the character after the run cannot begin the terminal. The skip counts the
  calls, the input the run advances over and the expectations that the evaluation records.
- **Shared leading calls.** In `power = pow / primary` with `pow = l:primary ...`, inline `pow` with its call
  charged. Answer the second call of `primary` from the memo entry that the first call stored, counted as a call that
  the memo answers, as in the plain evaluation.
- **Direct answers in direct left recursion.** Inside the growth of a leader whose left calls all pass through
  unmemoized rules, such as `expr = add / term` with `add = l:expr ws op r:term`, dispatch the call of `add` and its
  left call of `expr` directly. The left call is answered from the growth's current result by the same operation as
  in the plain evaluation, and the growth's bookkeeping is unchanged.

All three keep the units, the limit decision, the nesting, the memo state, the outcome and the errors of the plain
evaluation.
That is the equivalence that kept dispatch guards
([Obligations of Optimization Passes](076-logical-compute-units.md#obligations-of-optimization-passes)): a parser
keeps a skip exactly when skipping leaves the same observable state as evaluating. Each mechanism is a setting of
[record 080](080-optimization-management.md) on every backend that implements it.

## Motivation

### Where the Calls Go

The counts below come from the engine's profile (`WithProfile`) of one parse of the benchmark input
(`inputs.ArithInput(20000)`, 133,457 bytes), which every backend reproduces. The total is 496,400 calls, 427,079
body evaluations and 110,660 calls answered by the memo or a growing seed. The parse counts 738,794 compute units.

| Rule | Calls | Answered | Failed | Shape |
|:--|--:|--:|--:|:--|
| `ws` | 130,347 | 0 | 0 | `[ \t\r\n]*` |
| `term` | 62,679 | 47,978 | 14,701 | leader: `mul / unary` |
| `primary` | 53,284 | 26,642 | 0 | memoized: `ws p:(number / group)` |
| `unary` | 43,779 | 14,697 | 0 | memoized: `neg / power` |
| `mul` | 41,339 | 0 | 29,402 | `l:term ws op:("*" / "/" / "%") #atomic r:unary` |
| `neg` | 29,082 | 0 | 26,642 | `ws op:("-" / "+") #atomic x:unary` |
| `expr` | 27,982 | 21,343 | 6,639 | leader: `add / term` |
| `number` | 26,642 | 0 | 6,641 | `([0-9]+ ("." [0-9]+)?) #atomic` |
| `pow` | 26,642 | 0 | 26,642 | `l:primary ws op:"^" r:unary` |
| `power` | 26,642 | 0 | 0 | `pow / primary` |
| `add` | 21,340 | 0 | 13,278 | `l:expr ws op:("+" / "-") #atomic r:term` |
| `group` | 6,641 | 0 | 0 | `"(" e:expr ws ")"` |

Three patterns account for most of the calls that do no useful work:

- `neg` fails 26,642 times, each after a call of `ws` that advances over the trivia before the operand. The
  character after the trivia is a digit or `(` in every one of them.
- `pow` fails all 26,642 times after a call of `primary`. `power` then calls `primary` again, and the memo answers
  that call.
- Each growth of `expr` (6,642) and of `term` (14,701) begins with an evaluation in which the left call fails
  (`add` and `mul` fail at once, 21,343 times), then takes a step per operator, and ends with a step that fails
  after `ws` and the operator. Each step is a full evaluation of the leader's body through the generic call
  protocol, and its left call is answered by the seed (21,343 answers for `expr`, part of the 47,978 for `term`).

On the scoreboard of the last full run, the generated Go parser takes 14.7 ms for this input, against 2.17 ms for
`go/parser`. The time is not spent on calls alone. Building the tree takes about a third of it, and the parser's own
work, measured by `Recognize`, about two thirds (record 085). The tree holds 64,876 nodes, and the parse builds about as
many: it discards almost nothing that it builds. Fewer calls shorten the parser's own work only.

### Why Units Constrain the Design

Compute units count logical events: a call (one that the memo or a seed answers included), the key of a memoized
call, the input a terminal advances over, and so on. The total of a parse does not depend on the backend or the
optimization setting. Two rules of the project bind any mechanism that cuts evaluations:

- **Plain evaluation is the reference.** The units are those of the plain evaluation of the grammar under the memo's
  store policy. A dispatch that skips work must reproduce the units and the memo effects of what it skips, or not
  skip.
- **A guard is kept if and only if skipping is equivalent to evaluating.** A guard is kept exactly when the skipped
  path leaves the same observable state as the evaluation: the unit total, the limit decision and the memo entries,
  with their seen marks and policy counts. A keyed memoized callee is handled by the same rule: the skip reproduces
  the key units and the stored failure.

The specification states the same rule for skipping an alternative by the next character ([Evaluations of
Rules](../../../spec/runtime/parsing.md#evaluations-of-rules), its last paragraphs). Record 076 states the static
conditions under which a pass establishes it
([Obligations of Optimization Passes](076-logical-compute-units.md#obligations-of-optimization-passes)): the left
corner of the skipped alternative must be a fixed chain of calls ending in a terminal, with no repetition, choice or
leader on it. The left corner of `neg` begins with a repetition (`ws`), and `expr` is a leader, so neither the
specification nor record 076 admits these skips today.

## Goals

- Cut the calls that the generic call protocol performs on left-recursive and trivia-heavy grammars, keeping on every
  input:
  - the outcome and the value;
  - the expectations at the farthest failure;
  - the recovered errors;
  - the unit total, and the limit decision with its reported units;
  - the nesting at which the nesting limit is reached;
  - the memo state and the state of growths that a later call can read.
- State each mechanism's static conditions, so that a pass can decide where it applies without running the parse.
  Where a dynamic condition is also needed, the mechanism falls back to the general path at run time.
- Make each mechanism a setting of record 080, measurable alone, with a differential test against the plain
  evaluation.
- Leave the specification of units unchanged. Change the specification only to admit the skips of the first
  mechanism: they must be stated as permitted, as skips by the next character are.

## Non-Goals

- Changing the units of any grammar, or adding an exception to their total. A cut that cannot be proved equivalent
  is not made.
- Reordering alternatives, or rewriting the user's grammar in place. The grammar the user wrote stays the reference;
  the mechanisms change only how a backend evaluates it.
- Documents and observed parses. A Document parse records the examined range of every evaluation, and an observed
  parse reports every call. Both keep the general path, as guards do today in Documents.
- The node representation. The parse of this input allocates about 9.4–10.7 MB, against 2.4 MB for `go/parser`.
  The size of a node is the subject of a separate record (see Alternatives Considered).

## Design

### Common Rule: Equivalence to the Plain Evaluation

Each mechanism replaces a fragment of the plain evaluation. For every input and every state in which the
replacement runs, it must leave:

1. the same position, value and success;
2. the same unit total and the same limit decision. The [checks of the
   counter](../../../spec/runtime/parsing.md#checks-and-interruptions) may sit elsewhere, because the decision and the
   reported units do not depend on where they sit. A run of events counted together is checked once after it, as a
   fused scan is;
3. the same nesting: every call that the plain evaluation would enter counts toward the [nesting
   limit](../../../spec/runtime/parsing.md#limits) at the same depth, so the limit is reached at the same nesting of the
   same input;
4. the same expectations: the same items at the same farthest position, or none where recording could not change
   the reported ones (inside a lookahead or the `skip` of an Operators Rule, or before the farthest failure), with
   the farthest position moved as the evaluation moves it;
5. the same memo state: the same seen marks and policy counts, the same stored entries, and the same growing results,
   kept results and reads of growing results in the contexts of growths, in the same order where the order is
   observable;
6. the same recovered errors and insertions. The mechanisms apply only where the fragment can recover none (below),
   so this holds trivially.

Each mechanism applies only where all of the following hold. Otherwise the parser uses the general path:

- **Statically:** the rules involved contain no `#recover`, `#missing`, predicate, binding, variable read or
  `#stream`, and no call names a binding level. Which rules are leaders, which are memoized and which calls are left
  calls is read from the classification that the running parse uses: the analysis of [Left
  Recursion](../../../spec/language/parser-expressions.md#left-recursion) and the memoization rules of [Evaluations of
  Rules](../../../spec/runtime/parsing.md#evaluations-of-rules) for an ordinary parse. The run-time conditions exclude
  the parses that classify otherwise, so a pass decides on one classification and the parse that runs the mechanism
  uses that same classification.
- **At run time:** the parse is not a Document parse, is not observed or traced, and does not insert missing tokens.

**Composition.** Obligations 1–6 describe the whole state that the rest of the parse can read. A mechanism therefore
leaves the state that its fragment leaves, and the evaluation goes on from the same state. Whether a mechanism applies
depends only on the grammar and on that state, so it decides the same way after any other mechanism as after the plain
evaluation. By induction over the events of the parse, any combination of the mechanisms, with each other and with
the existing guards, inlining and dispatch, leaves the state of the plain evaluation. This holds, for example, for an
`Ri` of Mechanism C whose alternatives Mechanism A skips, or a choice of Mechanism B inside a step of a growth. Each
mechanism below proves obligations 1–6 for its own fragment.

### Mechanism A: Guards Through Leading Trivia

**Shape.** An alternative of a choice, and on its way a chain of calls `c1 … ck` (k ≥ 1), outermost first, such
that:

- the way is the one that the existing skip follows: each call is reached through the first item of a sequence, a
  capture, a discard or an `#atomic`, and calls a rule that the classification does not memoize and that is no leader
  and no Operators Rule;
- the body of the last rule, the **scan rule**, is a repetition `C*` of one character class `C` and nothing else, with
  no capture, and the rule makes no value: it has no action, or the call evaluates its value-free twin;
- in the body of the rule of `c(k−1)`, or of the alternative where k = 1, the item after the call `ck` is a
  **terminal** `t`, possibly inside a capture, a discard or an `#atomic`. `t` is a literal that is not empty, a class,
  or a choice of those, and it begins with no lookahead.

In `unary = neg / power` with `neg = ws op:("-" / "+") #atomic x:unary`, the chain is the call of `neg` (`c1`) and the
call of `ws` (`c2`). The scan rule is `ws = [ \t\r\n]*`, and `t` is the choice `"-" / "+"` inside the capture `op`.
Captures on the way and after `t` are allowed: they build a value only after `t` matches, and the skip happens only
where `t` cannot match.

**Guard.** The guard reads the characters from the position while they are in `C`, up to the first one that is not,
`j` position units later (in CodePoints, an invalid byte is one unit, as the scan counts it). It skips the alternative
only where `t` cannot match at `pos + j`: for a choice, where no alternative of it can match there. Each literal or
class is judged as the existing skip judges it, with the case folding of an
`#ignorecase` literal or class. It also skips where no character remains. Reading without advancing counts nothing.
It skips only where the calls of the chain stay within the nesting limit, as the existing skip does: the guard
compares the depth that entering the recursive rules of the chain would reach with the limit. Where the limit would be
exceeded, it evaluates the alternative, which raises the limit error as the plain evaluation does.

**What the skip counts.** It counts what the evaluation would count, in the same order:

- 1 for each call of the chain, outermost first (`k` units; 2 for `neg`);
- the units of the walk of the run as [Scan Sites](../../../spec/runtime/parsing.md#scan-sites) counts it: `j` for
  the input that the scan advances over, except that at a hot site of the scan a walk as long as its hot span or longer looks
  up and stores the records of the site as the scan does, and a record that answers it counts nothing for the
  characters that it skips;
- 0 for `t`, which fails without advancing.

No rule on the chain is memoized, so no key is counted and no position is marked as seen. The counter is checked once,
after the run.

**What the skip records.**

- *Expectations:* the class `C` at `pos + j`, where the scan stops, and the expectation of `t` at `pos + j`. For a
  choice, that is the expectation of every alternative, in the order in which the evaluation tries them. The usual
  exemptions apply. The farthest position moves to `pos + j` if it
  is behind.
- *Memo:* nothing, since no call on the chain is memoized. A chain with a memoized rule is not admitted.
- *Scan site:* the records and the state of the scan site of the repetition, as the walk of the run keeps them. A skip
  that counted `j` without the walk would count more than the evaluation where a record answers it, and leave the site
  cold where the evaluation makes it hot.

**Equivalence sketch.** Every rule on the chain is unmemoized, is no leader, reads no variables and recovers nothing.
So the evaluation of the alternative from `pos` is a fixed sequence:

1. enter `c1 … ck` (`k` units), each recursive rule at one more nesting level;
2. run the scan, which advances over exactly the `j` characters in `C` from `pos`, counting and keeping the scan site
   as its walk does, and records `C` at `pos + j`;
3. return from `ck`, which makes no value, so nothing runs after its body: no action counts units, fails or makes a
   node;
4. fail at `t`, which advances over nothing and records its first items at `pos + j`;
5. fail `c(k−1) … c1`: nothing after `t` runs, no capture is made, no action of these rules runs, nothing is stored;
6. return to `pos`.

The skip produces the same units (1, 2, 4), the same nesting decision (1), the same expectations and farthest position
(2, 4), the same memo state (5) and no value. That is obligations 1–6. The nesting limit cannot be reached inside the
scan rule, which calls nothing.

**Effect on the workload.** The skip applies on 26,642 of the 29,082 calls of `neg`, together with the call of `ws`
inside each of them: 53,284 calls whose evaluation is skipped, with the same units.

### Mechanism B: Shared Leading Calls

**Shape.** A choice whose first alternative `A1` is a call (possibly captured) of a rule `P`, and whose next
alternative `A2` is a call (possibly captured) of a rule `m`, where:

- `P` is unmemoized by the classification, no leader and no Operators Rule, and on no cycle of left calls;
- the body of `P` is a sequence whose first item is a call (possibly captured) of `m`;
- `m` is memoized by the classification, no leader, and on no cycle of left calls.

In `power = pow / primary` with `pow = l:primary ws op:"^" r:unary`, `P` is `pow` and `m` is `primary`.

**Form.** `P` is inlined into the choice, with the call that it replaces charged in full: 1 unit for the call of `P`,
the nesting level of `P` if it is recursive, and its frame for the captures of its body. The parser then evaluates
the call of `m` and the rest of `P`'s body as the plain evaluation does. The order of events is the plain order: the
call of `P` is counted (and checked), then the call of `m` is made. If `A1` fails after the call of `m`, the
alternative `A2` makes its call of `m` at the same position. If the first call stored a memo entry, the parser
answers the second from the entry it already holds, instead of looking it up:

- count 1 for the call, and its key;
- merge the expectations and the farthest position that the entry keeps;
- set the position to the entry's end.

If the first call stored no entry, because its memoization was deferred, the second call is made through the memo as
usual. It then evaluates `m` again and stores it, and the mechanism gains nothing over inlining.

**Equivalence sketch.** Inlining an unmemoized rule that charges its call, its nesting and its frame is equivalent to
calling it: record 076 admits it on that condition. `P` is on no cycle of left calls, so no growth reads it. The second
call of `m` is the call that the plain evaluation makes, at the same position, in the same silence and context. `m` is
on no cycle of left calls, so neither call is in a context of growths: the memo answers and stores both as calls outside
every growth. The memo state that it reads is the one the first call left, because nothing between the two calls stores
an entry of `m` at that position: the rest of `P` starts after `m`'s end, or `A1` fails at `m`. So the memo answers it
from the entry that the first call stored, exactly when that entry exists, with the events listed above. Holding the
entry replaces a lookup, which counts nothing.

**Effect on the workload.** 26,642 calls of `pow` lose their call protocol, and 26,642 memo lookups of `primary` are
answered from the entry in hand, wherever the first call stored one. Where memoization was deferred, only the
inlining remains.

### Mechanism C: Direct Answers in Direct Left Recursion

**Shape.** Take a leader `L` chosen by the analysis that the parse uses, and its cycle of left calls, made of `L` and
rules `B1 … Bn`, such that:

- `L` is not nullable by the analysis, and has no binding level;
- the body of `L` is a choice. Each alternative is either a call (possibly captured) of some `Bi`, or an expression
  in which the analysis finds no left call of a rule of the cycle;
- each `Bi` is unmemoized by the classification, no leader, and called only from `L`'s body. Its body is a sequence
  whose first item is a call (possibly captured) of `L`, and in whose rest `Ri` the analysis finds no left call that
  is a call of `L` or reaches `L` by left calls.

`expr = add / term` with `add = l:expr ws op:("+" / "-") #atomic r:term` has this shape, as do `term` and `mul`, when
the analysis picks `expr` and `term` as the leaders. With the declaration order of `calc_lr.sxir` it does. Where the
analysis picks another leader, for example `add` declared before `expr`, the shape does not hold and the general path
runs.

`L` is not nullable, so a growing result that succeeds ends after `pos`. `Ri` therefore runs after `pos` in every
step, and no call inside it reads the growing result of `L` at `pos` through the left call. A call in `Ri` may still
run before `Ri` consumes input, as `ws` does in `add`: `ws` qualifies, because what the argument needs is that no left
call of `Ri` reaches `L`, and `ws` makes no call of a rule.

**Form.** The growth itself is unchanged. It keeps the growing result recorded for `L` at `pos`, and it compares
each successful step with the result recorded for the leader, level and end, normalizing an equal step to the
recorded result, under the 64-pair cap. It also keeps the kept results and the reads of growing results of the
context, and the step and end bookkeeping of the [growth](../../../spec/runtime/parsing.md#growths-of-left-recursion).
Inside each evaluation of `L`'s body, the mechanism replaces two dispatches by direct code:

- **The call of `Bi`.** The parser counts its unit, enters its nesting level if `Bi` is recursive, and opens its frame
  for the captures of `Bi`'s body. It evaluates the body and finishes `Bi`'s value as the plain call does.
- **The left call of `L` inside `Bi`.** The parser answers it from the growth's current result through the operation
  that answers a call by a growing result. That operation counts the call and the key of `L`, records the read of the
  growing result, merges the result's expectations and farthest position, sets the position to its end, and hands
  over its value. In the first evaluation of the body the current result is the failure.

Every other call, including any call of `L` that is not the left call of a `Bi`, goes through the general path.

**Run-time fallback.** The mechanism runs only where the growth of `L` at `pos` is outside every context of growths of
its cycle: no other growth of `L`'s cycle is in progress at the same position. That is the condition under which the
generic growth takes its steps without a context. The mechanism checks it on the same state that the generic growth
reads. Where another growth of the cycle is in progress at `pos`, the generic growth runs, with its kept results and
step reuse.

**Equivalence sketch.** Fix a growth of `L` at `pos` outside every context.

- *Body evaluations.* The generic growth and the mechanism evaluate `L`'s body the same number of times, because the
  growth's bookkeeping (the comparison, the normalization, the end) is the same code on the same results.
- *A call of `Bi`.* The plain call counts 1 unit, enters `Bi`'s nesting level if `Bi` is recursive, opens a frame,
  evaluates the body and finishes the value. The direct code does the same, in the same order. `Bi` is unmemoized,
  so the plain call reads and stores no memo entry. `Bi` is called only from `L`'s body, so no other call of `Bi`
  shares state with it.
- *The left call.* In the plain evaluation, the call of `L` at `pos` inside `Bi` finds the growth of `L` at `pos` in
  progress, and is answered by its current result through the operation above. The direct code calls the same
  operation with the same arguments. So the units, the key, the read recorded for the context, the expectations, the
  farthest position and the value are the same, including in the first evaluation, where the answer is the failure.
- *`Ri` and the other alternatives* are evaluated by the general path in both, from the same state, so their events
  are the same. `Ri` starts after `pos`, so no call in it is answered by the growing result through the left call.
  Calls that read growing results elsewhere do so through the general path.
- *Errors* are none on both sides, by the static conditions.

The mechanism therefore leaves obligations 1–6 as the generic growth does. The nesting of the left call is the same
too: a call answered by a growing result enters no nesting level in either path. The specification says this of
memo answers ([Limits](../../../spec/runtime/parsing.md#limits)), and this record adds it for growing results (see
Specification Changes).

**Effect on the workload.** The 62,679 calls of `add` and `mul`, and the 62,679 left calls inside them, are dispatched
directly. Their units, keys and growth bookkeeping stay.

### Settings and Backends

Each mechanism is a setting of record 080, on by default where the backend implements it and the static conditions
hold, and turned off by `-no-opt`:

| Setting | Kind | Mechanism |
|:--|:--|:--|
| `trivia-guards` | pass | Mechanism A: guards through leading trivia |
| `shared-calls` | build | Mechanism B: shared leading calls |
| `direct-left-calls` | build | Mechanism C: direct answers in direct left recursion |

`shared-calls` is not registered: Mechanism B is not implemented (Measured Results).

Mechanism A is a Core pass: it marks the alternatives that have a guard through trivia in Core IR, as the pass
`guards` marks first characters, and each backend lowers the skip. Every Flow table holds the skip as the one
operation `flow.triviaSkips`, whose immediate carries the calls of the chain, the class, the scan site of the
repetition and the terms of `t`. The bytecode machine realizes it as `TRIVIAGUARD`, deciding at run time whether the
parse may take it; generated Go and TypeScript realize it in place in the required Exec-stage step `trivia-skips`,
which follows the conversion to the Exec stage and prints the decision loop, the term tests and the walk of the scan
site as the scan rule itself prints them. Mechanisms B and C are build decisions: the
elaboration marks in Core IR, which every backend reads, as it marks plain calls, the step rules of C and their left
calls, and the calls of B that run directly, that hold the memo entry of their rule and that are answered from it. The
runtime chooses between the direct dispatch and the general path. So the closure engine, the VMs,
generated Go (node and typed) and generated TypeScript share them where their printers support the forms. A backend that
prints none of a pass's forms leaves it off, and its listing in the catalog says so. The bytecode backends take
the first two only where the module format can carry their forms. A loaded module that lacks them evaluates the plain
way, which is equivalent by construction.

### Specification Changes

- [Evaluations of Rules](../../../spec/runtime/parsing.md#evaluations-of-rules): admit the skip of Mechanism A. The
  way to the terminal may end with the call of a rule whose body is a repetition of one character class, followed by
  the terminal. The terminal that ends the way may also be a choice of non-empty literals and character classes. The
  skip then applies where no alternative of the choice can match. The sentence on the skipped evaluation is
  restated. Today it reads "it would consume no input, enter
  no repetition, make no call other than those on the way to the terminal". It becomes: it would consume no input
  other than the run of that class, enter no repetition other than that one, make no call other than those on the
  way, and record only the expectation of the class where the run stops and the expectation of the terminal, or of
  every alternative of a terminal choice in order. The
  skip counts the units of the walk of the run as Scan Sites counts it, and keeps the records and the state of the
  scan site as that walk keeps them. The rest of the paragraph holds as it stands: the nesting
  limit, the order of counting and the farthest position.
- [Compute Units](../../../spec/runtime/parsing.md#compute-units): no change. The paragraph "A parser that skips an
  alternative or a call without evaluating it counts the events that the evaluation would have counted" covers
  Mechanism A. Mechanisms B and C skip no evaluation. They make the same calls through other code.
- [Limits](../../../spec/runtime/parsing.md#limits): state that a call answered by a growing result does not nest, as
  a call answered from the memo does (Mechanism C relies on it, and the backends already answer it without entering
  the rule).
- Record 076, Obligations of Optimization Passes: extend the guard conditions with the scan of Mechanism A and with a
  choice of literals and classes as the terminal, which it excludes today. Name the
  direct answer from a held memo entry, and the direct dispatch inside a growth, as forms that keep every event.

## Expected Results

The deterministic effect, on the 20,000-term input:

| Mechanism | Calls affected | Effect |
|:--|--:|:--|
| A | 53,284 | evaluations of `neg` and `ws` skipped |
| B | 26,642 + up to 26,642 | calls of `pow` inlined; lookups of `primary` answered from the entry in hand |
| C | 125,358 | calls of `add` and `mul`, and their left calls, dispatched directly |

That is 205,000–232,000 of 496,400 calls. Their units, 738,794 in total, do not change, and neither do the bytes and
allocations of the parse: 10.6 MB and 767 allocations per parse (`-benchmem`). The parse builds about as many nodes as
the 64,876 of its tree, and none of the affected calls builds a node.

The time effect is an estimate. `Recognize`, which makes the same calls without building the tree, takes about two
thirds of the time of `Parse` on this input (record 085). The own code of `Call` and `invoke` is about a sixth of that.
B and C remove dispatch but keep the bookkeeping, which gives about 5% of the parse. A removes whole evaluations of
`neg` and `ws`, about a tenth of the calls, with their frames and scans, which gives up to about 10% more. So the
mechanisms are expected to shorten the parse by about 5–15%. A timing window measures each mechanism.

**The gap that remains.** These times come from the run of 2026-10-29. In that run the generated parser takes 14.7 ms
and `go/parser` 2.17 ms (6.8 times). The target of 2.0 is about 4.3 ms. The ratio of 6.33 on the scoreboard comes from
another run. Record 085 measures the split: of about 15.7 ms on a loaded machine, the parser's own work (`Recognize`)
takes about 10.2 ms and the tree about 5.5 ms. Even with no tree at all, the parser's own work would have to fall
below 4.3 ms, a cut of more than half. So both parts need work:

- **Allocation:** the compact node representation (record 084). Its candidates are measured by prototype for bytes
  and allocations on this workload, the Operators Rule and CSV.
- **The parser's own code:**
  - this record, about 5–15% of the parse;
  - record 085, which plans the rest with a budget in calls and allocations:
    - inlining of leaf rules that are not memoized, such as `ws` (130,347 calls, the most called rule) and `number`,
      under the same equivalence;
    - avoiding the intermediate values of growth steps;
    - fast paths of the generated call protocol.

## Measured Results

A timing window on 2026-12-01 measured the mechanisms on the generated parsers, each against its base in the same
window.

- **Mechanisms A and C**, as implemented ([trivia guards](../../optimizations/logs/169-the-trivia-guards-setting.md),
  [direct left calls](../../optimizations/logs/168-the-direct-left-calls-setting.md)), 8 rounds: `Parse` and
  `Recognize` of the left-recursive calculator are 5–9% faster on the bytecode machine, the closure engine and
  generated Go. CSV, JSON, Minilang and XML stay within ±1.3%, which is noise. The estimate of 5–15% holds at its
  low end.
- **Mechanism B**, as a hand-edited prototype of the generated calculator parser, the library and the closure engine,
  20 rounds with an A/A control within 1.2%: generated `Recognize` on left recursion 2.0% faster and generated `Parse`
  with a tree 3.0% faster, against generated `Parse` with a tree on CSV 2.5% slower and the closure engine on left
  recursion 1.2% slower. Every other row was within noise. Its gate was a clear gain on the closure engine or on
  untyped generated Go with no typed regression, and it failed. The prototype gave the same results as the plain
  evaluation on the calculator and CSV. Mechanism B is not implemented. The code is kept as the tag
  [`attempt/go-parse-shared-calls`](https://github.com/syntaxir/syntaxir/tree/attempt/go-parse-shared-calls).

## Decisions

These decisions were made on 2026-11-30. This section records the options considered and the reasons for the
choices made.

### 1. Skips Through a Leading Scan Are Admitted

Today a skip may follow only first items, captures, discards, `#atomic` and calls of rules that are not leaders. The
skipped evaluation may "enter no repetition", and a choice is not on the way.

- **Adopted:** the specification admits, as the last call on the way, a rule whose body is one class repetition. It
  also admits a choice of non-empty literals and classes as the terminal that ends the way, skipped where no
  alternative can match. The sentence on the skipped evaluation is restated as in Specification Changes. Skipping
  stays optional, so parsers may still differ in the calls they make, but not in outcome or units. The skip is
  equivalent by the argument above, and record 076 already allows fused scans to count their input in bulk.
- **Rejected:** keeping the specification as it is, and applying Mechanism A only where the trivia rule is inlined
  into the alternative and the terminal is a single literal or class. It needs the grammar to be written that way,
  and it excludes `neg`, whose terminal is the choice `"-" / "+"`.

### 2. Mechanisms B and C Apply on Every Backend

No language semantics change: they make the same calls through other code.

- **Adopted:** every backend, behind their settings, with the differential test as the gate. The engine and
  TypeScript parse the same grammars.
- **Rejected:** generated Go only, where the target is. Other backends would keep the slower path for no reason of
  semantics.

### 3. The Three Mechanisms Are the First Stage Toward 2.0

They give about 5–15% of the left-recursion parse. The target stays at 2.0.

- **Adopted:** the three mechanisms as the first stage. The rest of the gap is assigned, with the arithmetic of
  Expected Results: the tree to record 084, and the parser's own work to this record and record 085. Each
  contribution is tracked on the scoreboard.
- **Rejected:** treating these mechanisms as the whole answer to the gap. They cannot close it alone.

## Alternatives Considered

- **Relax units for skipped work.** Count only the events a parser performs. Rejected: units are the cost of the plain
  evaluation on every backend and setting (record 076), and a skip must reproduce them.
- **Recommend the Operators Rule form.** `calc.sxir` makes 118,070 calls on the same input and is the advised way to
  write expressions. It does not help a user whose grammar is left-recursive, and the target concerns the grammar as
  written.
- **Rewrite direct left recursion into a repetition at compile time.** This is the classic transformation
  (`expr = term (op term)*` with a fold). It changes the evaluations and the memo entries: no step of the growth is
  evaluated, the leader's intermediate results are never stored, and the units differ. Making them equal would need
  the whole bookkeeping of the growth. Rejected in favour of Mechanism C, which keeps the growth and changes only
  how its calls are dispatched.
- **Memoize the failing seed attempts.** The calls of `add` and `mul` in the seed evaluation fail at once, but they
  are calls, and memoizing them would add memo entries and key units. Rejected: this changes units.
- **Shrink the node representation.** The parse allocates 104 bytes per node and 32 per field. It is a change of the
  value representation on every backend, and record 084 takes it up with measured prototypes. It addresses the
  part of the gap that the tree takes, and this record addresses part of the parser's own work.

## Implementation Sequence

1. **Differential harness.** A test runs each grammar of a corpus with each setting on and off, on valid, truncated
   and damaged inputs. It compares the outcomes, values, expectations, errors, unit totals, limit decisions at a
   range of limits, and memo states. Mutants that drop or double a charge of each mechanism, or skip a store, must
   fail it. The corpus includes the calculator grammars, Minilang, JSON, XML and grammars made to hit the boundaries:
   - a trivia rule that is memoized;
   - a chain through a capture;
   - a choice terminal, and an `#ignorecase` terminal;
   - a shared call under deferred memoization;
   - a nullable leader;
   - a leader that the declaration order moves to the intermediary rule;
   - an intermediary rule called from elsewhere, with a nested growth at the same position;
   - a growth inside a context;
   - inputs at the boundary of `Limits.Depth` for each mechanism.

   Mutants must fail it: dropping or doubling each charge, skipping a store, skipping the normalization of a step,
   dropping the expectations of a growing result's answer, and entering one nesting level too few or too many.
2. **Mechanism C** on the engine and generated Go, with the run-time fallback, and its setting. It affects the most
   calls of the left-recursion workload.
3. **Mechanism A** after the specification change of decision 1, on every backend with guards.
4. **Mechanism B** on every backend. Its prototype failed its gate (Measured Results), so it is not implemented.
5. **Specification, record 076 and the optimization catalog** updated with each step. Measurements in the
   optimization log of each setting.

## Testing

- The differential harness above, in the default tier for the calculator grammars and a short corpus, and in the long
  tier for the full corpus.
- Unit totals on the benchmark workloads, checked exactly by the deterministic metrics (`units <workload> <route>`) on
  every route, with each setting on and off.
- Bytes and allocations per parse (`-benchmem`), which must not change, and call counts from the profile, before and
  after, as evidence of the cut. The profile counts calls that the memo or a
  seed answers. The skipped calls are counted as calls made, so the profile of an observed parse, which runs the
  general path, is unchanged.

## Limitations and Open Questions

- The static conditions exclude grammars with recovery, insertion, predicates or variables in the rules involved.
  Extending Mechanism C to recovery needs the stored error lists of each step, and is left open.
- Mechanism A excludes a memoized trivia rule. Record 076's walk would cover it, at the cost of the seen marks and
  failure entries on the skip path.
- The time estimates come from CPU samples on a loaded machine, whose split between the runtime and the parser
  depends on contention. The deterministic numbers are calls, units, bytes and allocations. Each mechanism's time is
  to be measured in a timing window.
- Mechanism C covers leaders that are not nullable and whose intermediary rules are unmemoized. Indirect cycles
  through several intermediary rules, and nullable leaders, keep the general path.
