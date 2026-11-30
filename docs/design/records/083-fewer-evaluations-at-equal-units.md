# 083. Fewer Evaluations at Equal Units

- **Status**: Proposed
- **Author**: @ornew
- **Date**: 2026-11-30

## Summary

A left-recursive grammar of arithmetic makes many more rule calls than the expression it parses needs. On the
benchmark input of 20,000 terms, `examples/calculator/calc_lr.sxir` makes 496,400 rule calls: about 25 per term,
against 118,070 for the same language written as an Operators Rule (`calc.sxir`). Most of those calls fail at once
or return a result that the parse already holds. The generated Go `Parse` takes 6.33 times as long as
`go/parser.ParseExpr` on this input, against a target of 2.0.

The total of compute units is fixed by the grammar and the input ([Compute
Units](../../../spec/runtime/parsing.md#compute-units)): a parser may skip work only if it counts the events that the
skipped evaluation would have counted and leaves the memo as that evaluation would have left it. This record
proposes three mechanisms that cut evaluations under that rule:

- **Guards through leading trivia.** Skip a call whose first terminal follows a run of trivia, such as
  `neg = ws op:("-" / "+") ...`, when the character after the run cannot begin the terminal. The skip counts the
  calls, the input the run advances over and the expectations that the evaluation records.
- **Shared leading calls.** Evaluate a memoized call that begins two alternatives of a choice once, as in
  `power = pow / primary` with `pow = l:primary ...`. The second call is answered by the memo, as it is in the plain
  evaluation, and is counted as a call that the memo answers.
- **Iterated direct left recursion.** Grow a leader whose left calls all pass through one unmemoized rule, such as
  `expr = add / term` with `add = l:expr ws op r:term`, in a loop that holds the seed in a local. The loop counts
  each left call that the seed answers and each step, as the growth does.

All three keep the units, the limit decision, the memo state, the outcome and the errors of the plain evaluation.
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
`go/parser`. The time is not spent on calls alone. In a CPU profile of the parse, the Go runtime's allocation and
collection of the tree take about half of the samples. The rule calls, their memo work and the rest of the parser's
own code take the other half. The tree holds 64,876 nodes, and the parse builds about as many: it discards almost
nothing that it builds. Fewer calls shorten the second half only.

### Why Units Constrain the Design

Compute units count logical events: a call (one that the memo or a seed answers included), the key of a memoized
call, the input a terminal advances over, and so on. The total of a parse does not depend on the backend or the
optimization setting. Two owner decisions bind any mechanism that cuts evaluations:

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
  - the memo state that a later call can read.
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
2. the same unit total, with the counter checked at points from which the decision is the same (record 076, Checks
   and Overshoot): a run of events counted together is checked once after it, as a fused scan is;
3. the same expectations: the same items at the same farthest position, or none where recording could not change
   the reported ones (inside a lookahead or the `skip` of an Operators Rule, or before the farthest failure), with
   the farthest position moved as the evaluation moves it;
4. the same memo state: the same seen marks and policy counts, and the same stored entries, in the same order where
   the order is observable;
5. the same recovered errors and insertions. The mechanisms apply only where the fragment can recover none (below),
   so this holds trivially.

Each mechanism applies only where all of the following hold. Otherwise the parser uses the general path:

- **Statically:** the rules involved contain no `#recover`, `#missing`, predicate, binding, variable read or
  `#stream`, and no call names a binding level.
- **At run time:** the parse is not a Document parse, is not observed or traced, and does not insert missing tokens.

### Mechanism A: Guards Through Leading Trivia

**Shape.** Take an alternative whose left corner is a chain of calls `c1 … ck` (k ≥ 1) of unmemoized, value-free
rules or captures, followed by:

- a **scan**: a repetition `C*` of a character class `C`, in the body of one rule of the chain, and nothing else
  before the end of that rule's body;
- then, in the caller, a **terminal** `t`: a literal or a class that cannot match empty, reached as the next item of
  the sequence after the call that contains the scan.

In `neg = ws op:("-" / "+") ...`, the chain is the call of `neg`, the scan is `ws`'s `[ \t\r\n]*`, and the terminal
is the choice `"-" / "+"`, which begins with two one-character literals. The guard is admitted where the terminal is
a literal, a class, or a choice of literals and classes. A choice is admitted because every alternative is a
terminal, which fails without advancing.

**Guard.** The guard reads the characters from the position while they are in `C`, up to the first one that is not,
at offset `j`. It skips the alternative where the character at `j` cannot begin `t`, or where no character remains.
Reading without advancing counts nothing.

**What the skip counts.** It counts what the evaluation would count, in the same order:

- 1 for each call of the chain, outermost first;
- `j` for the input that the scan advances over;
- 0 for `t`, which fails without advancing.

The chain holds no memoized rule, so no key is counted. The counter is checked once, after the run, as for a
fused scan.

**What the skip records.**

- *Expectations:* the class `C` at `pos + j` (the scan records it where it stops, as every repetition of a class
  does), and the first items of `t` at `pos + j`, in the order the evaluation records them. This is subject to the
  usual exemptions inside lookaheads, the `skip` of an Operators Rule, and before the farthest failure. The farthest
  position moves to `pos + j` if it is behind.
- *Memo:* nothing, because the chain holds no memoized rule. A chain with a memoized rule is not admitted. Admitting
  it would need the seen marks and the failure entries of record 076's walk. That extension is mechanical but not
  needed by the workloads, and it is left for a later record.

**Equivalence sketch.** Every rule on the chain is unmemoized and value-free, and reads no variables. So the
evaluation of the alternative from `pos` is a fixed sequence:

1. enter `c1 … ck` (k units);
2. run the scan, which advances over exactly the characters in `C` from `pos`, `j` of them (j units), and records `C`
   at `pos + j`;
3. return from the calls that end with the scan, which charge nothing more;
4. fail at `t`, which advances over nothing and records its first items at `pos + j`;
5. fail every call of the chain, which stores nothing, since none is memoized;
6. return to `pos` and drop nothing, since nothing was recovered.

The skip produces the same counts (1–2, 4), expectations (2, 4), farthest position (2, 4) and memo state (5). It
produces no value, as the failed evaluation produces none. Items 1–6 are the five obligations of the common rule.

**Effect on the workload.** `neg` is skipped on 26,642 of its 29,082 calls, together with the call of `ws` inside each
of them. The units are unchanged. About 53,000 calls leave the call protocol.

### Mechanism B: Shared Leading Calls

**Shape.** A choice `A1 / A2 / …` where `A1` and a later alternative `Ai` both begin with a call `m` of a memoized
rule at the same position, in the same silence (inside a lookahead or not), and every alternative between them also
begins with `m`. In `power = pow / primary`, `A1` is a call of `pow`, whose body begins with `l:primary`, and `A2`
is `primary`.

**Form.** Evaluate the shared call once, at the choice, as the plain evaluation evaluates it in `A1`. Continue `A1`
with the result. If `A1` fails after the shared call, take the result for `Ai`'s call as the memo would give it:

- count 1 for the call, and its key;
- merge the expectations that the stored entry keeps;
- set the position to the entry's end.

Then continue `Ai`.

**Why the memo answers in the plain evaluation too.** The second call of `m` at the same position is answered by the
memo exactly when the first call stored an entry. The first call stores one unless its memoization is deferred
([Evaluations of Rules](../../../spec/runtime/parsing.md#evaluations-of-rules)): deferred memoization evaluates the
first call and memoizes from the second. The mechanism therefore reads the memo after the first call, as the plain
evaluation does, rather than assuming the answer:

- where the entry exists, the second call is a hit, counted as one;
- where memoization was deferred, the second call evaluates `m` again, with the same events.

The gain lies in skipping the frame, the isolation and the dispatch of the alternatives between, not the hit itself.
`pow` here is unmemoized, so its call is counted (1 unit) and its frame is the caller's.

**Equivalence sketch.** The shared call is the same call at the same position in the same silence, and the rules
read no variables. So its evaluation and its effects (units, key, seen mark, stored entry, expectations) are
identical whether the choice or `A1` makes it. Every later step of `A1` and `Ai` is evaluated as before. The second
call of `m` is made through the memo, as before. The only work removed is the protocol of calls and frames, which
counts nothing.

**Effect on the workload.** 26,642 evaluations of `pow`'s call protocol, and the second dispatch to `primary`, become
a continuation of one call.

### Mechanism C: Iterated Direct Left Recursion

**Shape.** A leader `L` with no binding level, alone in its cycle of left calls except for intermediary rules
`B1 … Bn`, such that:

- `L`'s body is a choice whose alternatives are either a call of some `Bi` or an expression with no left call;
- each `Bi` is unmemoized, is called only from `L`'s body, and its body is a sequence that begins with a capture or
  call of `L` (the left call), followed by an expression `Ri` with no call of `L` at the position where `Bi` started.

`expr = add / term` with `add = l:expr ws op:("+" / "-") #atomic r:term` has this shape, with `R` = `ws op r:term`;
so do `term` and `mul`.

**Form.** A call of `L` at `pos` that the memo does not answer grows in a loop instead of through the generic growth:

1. **Seed.** For each alternative in order:
   - Where it is a call of `Bi`, count the call of `Bi` and the left call of `L` with its key, as the plain
     evaluation counts them when the seed is still the failure. Merge the expectations of the failing seed (none:
     the failing seed of a growth records none). Go on to the next alternative.
   - Otherwise, evaluate the alternative.

   Count the step (1 unit) first, as `grow` counts every evaluation of the body. If every alternative fails, the
   call fails, as the plain growth does.
2. **Step.** Count the step (1 unit). For each alternative in order:
   - Where it is a call of `Bi`, count the call of `Bi` and the left call of `L` with its key; take the seed as the
     value of the left call, with its captures; and evaluate `Ri` directly in `Bi`'s frame.
   - Otherwise, evaluate the alternative as the plain evaluation does.

   The step's result is the first alternative that succeeds. If it ends farther than the seed, it becomes the seed,
   and step 2 repeats.
3. **End.** The seed is the result of the call. It is stored in the memo as the generic growth stores it, with the
   same entry and expectations.

The local seed is the "current result" of the growth. An alternative that calls `L` other than as `Bi`'s left call
reads it through the memo and the growth state as before. The mechanism keeps the general growth state (`gamma`) for
such calls and for nested growths, and only avoids its lookups on the left calls it knows statically.

**Run-time fallback.** The loop is used only where the generic growth would take its steps outside a context. The
generic growth checks for an active growth of the same cycle at an earlier position, and the loop checks the same
condition at its start; where it holds, the generic path runs. The specialized code also has the precondition of
the common rule.

**Equivalence sketch.** Fix a call of `L` at `pos` that grows outside a context. The plain growth evaluates `L`'s body
`s` times (the seed, each step that grows, and the final step). Each evaluation enters the alternatives in order.

- **An alternative that calls `Bi`.**
  - *Plain evaluation:* it calls `Bi` (1 unit), whose body first calls `L` at `pos`. That call is answered by the
    current result of the growth: the failure in the seed evaluation, the seed afterwards. It counts 1 and the key of
    `L`, with no memo store and no seen mark, as a call answered by a growing seed. Then `Bi`'s body evaluates `Ri`
    with the captures of that answer.
  - *Loop:* counts the same two calls and key, and evaluates the same `Ri` from the same position (the seed's end)
    with the same captures.

  The events of `Ri`, its memo effects and its expectations are therefore identical. Because `Bi` is unmemoized and
  called only from `L`, nothing else observes the call of `Bi`.
- **An alternative without a left call** is evaluated identically by both.
- **Steps and the end.** The step count and the comparison "ends farther than the seed" are those of `grow`, so both
  stop at the same step. The memo entry stored at the end is the same.
- **Errors.** The precondition excludes recovery and insertion, so no step records an error, and the errors are
  identical (none).
- **Checks of the counter.** The checks fall at the calls, as in the plain evaluation, because the loop counts the
  same events one by one, in the same order.

**Effect on the workload.** Each growth of `expr` and `term` (21,343 together) avoids:

- the generic call protocol of its seed attempt of `add` or `mul`;
- the protocol of the left call answered by the failing seed;
- in each step, the generic invocation of the leader's body and the left call answered by the seed (about 20,000
  steps that grow, and the final steps).

About 90,000–110,000 calls leave the call protocol. Their units stay, counted directly.

### Settings and Backends

Each mechanism is a setting of record 080, on by default where the backend implements it and the static conditions
hold, and turned off by `-no-opt`:

| Setting | Kind | Mechanism |
|:--|:--|:--|
| `trivia-guards` | flow pass | Mechanism A: guards through leading trivia |
| `shared-calls` | flow pass | Mechanism B: shared leading calls |
| `iterated-growth` | exec pass | Mechanism C: iterated direct left recursion |

The names and kinds are proposals. Mechanisms A and B rewrite Flow IR. Mechanism C marks the growth in Exec IR, and
the runtime chooses between the loop and the general growth. So the closure engine, the VMs, generated Go (node and
typed) and generated TypeScript share them where their printers support the forms. A backend that prints none of a
pass's forms leaves it off, and its listing in the catalog says so. The bytecode backends take the first two only
where the module format can carry their forms. A loaded module that lacks them evaluates the plain way, which is
equivalent by construction.

### Specification Changes

- [Evaluations of Rules](../../../spec/runtime/parsing.md#evaluations-of-rules): add the skip of Mechanism A to the
  skips that a parser may make. A repetition of a class, at the end of the body of a rule on the way, is admitted
  before the terminal. The skip counts the input it would advance over, and records the expectation of the class
  where the run stops.
- [Compute Units](../../../spec/runtime/parsing.md#compute-units): no change. The paragraph "A parser that skips an
  alternative or a call without evaluating it counts the events that the evaluation would have counted" already
  covers all three mechanisms.
- Record 076, Obligations of Optimization Passes: extend the guard conditions with the scan of Mechanism A, and name
  the shared call and the iterated growth as passes that remove calls and charge them.

## Expected Results

These are estimates from the counts above, not measurements. Of 496,400 calls, about 170,000–190,000 would no longer
go through the generic protocol:

- 53,000 by Mechanism A;
- 27,000–53,000 by Mechanism B;
- 90,000–110,000 by Mechanism C.

The units, 738,794, do not change. The calls removed are calls that fail or that a memo or seed answers: they build no
node. They therefore shorten only the parser's own half of the time, by about a third of it. That is a call-count
win of about 15–20% of the parse: about 12 ms instead of 14.7 ms, or about 5.3–5.6 times `go/parser`. This is an
estimate from CPU profiles of a loaded machine. A timing window measures it with each mechanism.

The mechanisms alone do not meet the target of 2.0. Allocation is the main gap: the parse allocates 9.4–10.7 MB for
its tree, against 2.4 MB for `go/parser`, and building and collecting it takes about half of the time. That is a
matter of the node representation, which a separate record takes up. The per-call work that remains after these
mechanisms is a smaller part, a few percent of the parse.

Mechanism A also applies to any grammar whose alternatives begin after trivia: Minilang's statements, JSON's `ws`
before values and XML's attributes. Mechanism B applies to choices of the `x op y / x` form. A measurement on the
benchmark workloads is part of each implementation step.

## Decisions for the Owner

1. **Admit skips through leading trivia (Mechanism A) in the specification.** Today a skip may follow only first
   items, captures, discards, `#atomic` and calls of non-leader rules. The proposal admits a repetition of a class at
   the end of a rule body on the way. Skipping stays optional, so parsers may still differ in the calls they make,
   but not in outcome or units.
   - *Recommendation:* admit it. The skip is equivalent by the argument above, and record 076 already allows fused
     scans to count their input in bulk.
   - *Alternative:* keep the specification as it is and apply Mechanism A only where the trivia rule is inlined into
     the alternative. That is weaker, because it needs the user to write the grammar that way.
2. **Admit Mechanism C under the existing growth rules.** No language semantics change. The question is whether a
   specialized growth, proved equivalent for the shape above, may replace the generic one on every backend.
   - *Recommendation:* yes, behind its setting, with the differential test below as the gate.
   - *Alternative:* only on generated Go, where the target is. That is weaker, because the engine and TypeScript
     parse the same grammars.
3. **Accept that these mechanisms are a call-count win of about 15–20%, and that allocation is the main gap.** The
   record estimates about 5.3–5.6 times `go/parser` with all three mechanisms. Reaching the target needs, above all,
   a smaller node representation.
   - *Recommendation:* keep the target, and track the mechanisms and the node representation separately on the
     scoreboard.

## Alternatives Considered

- **Relax units for skipped work.** Count only the events a parser performs. Rejected: units are the cost of the plain
  evaluation on every backend and setting, by an owner decision, and a skip must reproduce them.
- **Recommend the Operators Rule form.** `calc.sxir` makes 118,070 calls on the same input and is the advised way to
  write expressions. It does not help a user whose grammar is left-recursive, and the target concerns the grammar as
  written.
- **Rewrite direct left recursion into a repetition at compile time.** This is the classic transformation
  (`expr = term (op term)*` with a fold). It changes the evaluations and the memo entries: no step of the growth is
  evaluated, the leader's intermediate results are never stored, and the units differ. Making them equal would need
  everything that Mechanism C does, without the general growth as the fallback. Rejected in favour of Mechanism C,
  which keeps the growth's structure.
- **Memoize the failing seed attempts.** The calls of `add` and `mul` in the seed evaluation fail at once, but they
  are calls, and memoizing them would add memo entries and key units. Rejected: this changes units.
- **Shrink the node representation.** The parse allocates 104 bytes per node and 32 per field. A smaller
  representation would cut about 35–40% of the bytes of this workload. It is a change of the value representation on
  every backend, and a separate record takes it up. Its measurements are kept with that work.

## Implementation Sequence

1. **Differential harness.** A test runs each grammar of a corpus with each setting on and off, on valid, truncated
   and damaged inputs. It compares the outcomes, values, expectations, errors, unit totals, limit decisions at a
   range of limits, and memo states. Mutants that drop or double a charge of each mechanism, or skip a store, must
   fail it. The corpus includes the calculator grammars, Minilang, JSON, XML and grammars made to hit the boundaries:
   - a trivia rule that is memoized;
   - a chain through a capture;
   - a choice terminal;
   - a shared call under deferred memoization;
   - an intermediary rule called from elsewhere;
   - a growth inside a context.
2. **Mechanism C** on the engine and generated Go, with the run-time fallback, and its setting. It applies to the
   largest share of the left-recursion workload.
3. **Mechanism A** after the specification change of decision 1, on every backend with guards.
4. **Mechanism B** on every backend.
5. **Specification, record 076 and the optimization catalog** updated with each step. Measurements in the
   optimization log of each setting.

## Testing

- The differential harness above, in the default tier for the calculator grammars and a short corpus, and in the long
  tier for the full corpus.
- Unit totals on the benchmark workloads, checked exactly by the deterministic metrics (`units <workload> <route>`) on
  every route, with each setting on and off.
- Call counts from the profile, before and after, as evidence of the cut. The profile counts calls that the memo or a
  seed answers. The skipped calls are counted as calls made, so the profile of an observed parse, which runs the
  general path, is unchanged.

## Limitations and Open Questions

- The static conditions exclude grammars with recovery, insertion, predicates or variables in the rules involved.
  Extending Mechanism C to recovery needs the stored error lists of each step, and is left open.
- Mechanism A excludes a memoized trivia rule. Record 076's walk would cover it, at the cost of the seen marks and
  failure entries on the skip path.
- The estimate of the time per remaining call is from one scoreboard run. The effect of each mechanism is to be
  measured in a timing window.
