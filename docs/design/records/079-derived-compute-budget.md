# 079. Derived Compute Budget

- **Status**: Partially Implemented: the derivation and its report have landed, and the derived value is not the default until the linear-cost proof confirms its constants
- **Author**: @ornew
- **Date**: 2026-11-22

## Summary

For a start rule that the classifier classifies as Linear, the classifier derives a bound on the compute units of a
parse, `c * n + k`, from the structure of the grammar, in the logical events of [record 076](076-logical-compute-units.md).
`sxir lint -classify` and `lint.Classify` report it. The default of `Limits.Compute` stays `max(2^20, 1024 * n)`
until the linear-cost proof confirms the constants of the derivation; then the derived bound, with a stated safety
factor, replaces the default for a Linear grammar. A parse with missing-token insertion is outside the classes, has no
such bound and keeps the default. A parse that exceeds its compute limit names its hotspot
([record 078](078-limit-error-hotspot.md)); it does not name the rule that was being evaluated when the limit was found
exceeded, which record 078 plans as `LimitError.Rule`.

## Motivation

The default `max(2^20, 1024 * n)` is a guess. It is too small for a grammar whose single evaluation costs more than it
(a grammar with 280 variables needs about 6.57 million units on a one-character input, because the memo key of each
call reads every variable), and too loose to stop an attack on a small grammar. [Record 064](064-grammar-complexity.md)
planned a constant `c_G` from the classifier, and [record 066](066-limits-by-purpose.md) reserved the place for it in the
defaults of `Compute`. Neither fixed the units or the formula. Record 076 fixes the units: the logical events, the same
on every backend. A default tighter than the true bound would reject valid inputs, so the bound must come from the
proof and not from measurements.

## Goals

- A bound that is a function of the grammar alone, in the units of record 076, the same on every backend.
- A bound that is reported before it is applied, so that its soundness can be tested against measured units.
- No effect on a parse until the proof confirms the constants: the default stays as it is and `Unlimited` stays
  explicit.
- An exceeded limit tells the user where to look, at no cost to a parse that stays within its limits.

## Non-Goals

- A derived bound for a grammar that is not Linear. A class of linear given an environment bound depends on the bound
  of the environment, and the other classes have no bound that a constant of the grammar gives. The caller sets
  `Compute` for them.
- Naming the rule that repeats its work when a limit is exceeded. [Record 078](078-limit-error-hotspot.md) does.
- Changing the proof. The constants below are the classifier's reading of the lemmas, to be confirmed.

## Design

### The Bound

For a grammar of the class Linear, with `K` the bound that the classification reports on the combinations of the values
of variables with finite values, the units of a parse of `n` position units are at most

`c * n + k`, with `c = K * sum over rules r of B(r, E(r))` and `k = c + 2`.

`n` is the length of the input in the position unit of the parse, as it is for the default of `Compute`. The constants
count a literal in bytes and a character, class or `.` as four, the widest UTF-8 encoding, which is at least what a
code-point position unit advances, so one bound holds for both units.

`k` has two terms. The first is `c`: the proof bounds the cost by `K * (n + 1)` times a constant, and the `+ 1` is the
position at the start (and after the last unit) where the cost of a parse does not depend on the input. This is the
grammar-size term. `c` sums `B(r, E(r))` over every rule that the start rule reaches, and `E(r)` is at least 1 for
each of them, so `c` contains one evaluation of every reached rule with the memo keys of its calls: a grammar whose
memo keys read 280 variables has a large `c` and therefore a large `k`, which is why the default of 2^20 rejects it on a
one-character input. The second term, 2, is the two events that no position carries: the entry call of the start rule
and the final syntax error of a failed parse (the first and the eighth rows of the table of record 076).

`B(r, e)` is the events of `e` evaluations of the body of `r` at one position, each part counted as often as those
evaluations evaluate it there (its multiplicity, below). A multiplicity has the form `f + p * e`: `p` for each
evaluation, and `f` for each position whatever the number of evaluations, the activations of a scanning source that the
proof counts over the whole parse. The parts are those of the rule bodies of the
grammar, not of the cost view on which the classification decides: the laws of the view keep what a parse matches, not
the units it counts.

| Part of the body | Events |
| --- | --- |
| A call of a rule, or a call that the compiler inlined | 1, and 1 more for each variable of the callee's memo key if the callee is memoized. A rule of a left-recursion cycle other than its leader is memoized at the calls outside the growths of its cycle; its key is counted at every call of it, which covers those calls |
| A literal | its length in bytes, and 1 for the syntax error that a failed match can build; the empty literal, which always matches, 0 |
| A character, a class or `.` | 4, and 1 for the error; a run of classes counts this for each class |
| A capture | 0: the values that the parse builds are free |
| A predicate, an inline action, the action of a line of an Operators Rule | the units of the values that it builds and of its operations on values ([Values of Actions](#values-of-actions)) |
| A repetition that is a run site | 1 for each variable of its key, and 1 more for each variable for each iteration of its body when its element binds a variable of the key; and 1 for each iteration of its body, for the suffix copies |
| A recovery | 2: the syntax error that it builds, and the same error as one of the `P` errors that Lemma 14 charges once more at a take. Its skip expression is part of the body and counts as any other part |
| In a grammar with a recovery: a call | 1 more, for the list of recovered errors that the call may record when it reuses a result (the `A` of Lemma 14) |
| In a grammar with a recovery: the body of a rule | 1 more for the take at the store that ends its evaluation, and for an Operators Rule 1 more for each evaluation of each line (the `S` of Lemma 14) |
| The action of the rule | the units of its values, once |

The multiplicity of a part is `e` outside every scanning source. A scanning source that is evaluated `m` times at one
position has at most `6 + m` activations there over all evaluations (Lemma 4, the cover of a scanning source): 6 for
each position, the 3 evaluations of a memo key in each of the 2 variants, and 1 more for each evaluation, its last,
which does not succeed, plus the growth terms of Lemma 5 that `E` counts. The proof shows this for a source, other than
a bounded scan, in a rule that calls a rule or is memoized at its calls; the derivation takes the same count for a
source in a rule that calls no rule and is not memoized at its calls and for a bounded scan, which it reports as
unproved ([The Report](#the-report)). So the body of a repetition without an upper bound counts `6 + m` for a
repetition of multiplicity `m`, and nested repetitions add: the body of a repetition inside one evaluated `e` times
counts `6 + 6 + e`. A repetition with an upper bound `u` is no scanning source and counts its body `u` times for each
evaluation, `u * m`; an option counts it once. A line of an Operators Rule counts as often as the evaluations of the body evaluate it
at one position. An evaluation of the expression that holds `s` activations of the operators that succeed makes at
most `12 + 39 * s` tries and has at most `13 + 39 * s` levels (Lemma 4, Evaluations of the parts of an Operators
Rule), and the activations that succeed number at most 6 at each position over all evaluations, as those of any
scanning source; a nested activation lies in its own evaluation of the body, which `E` counts. The activations that do
not succeed, the `F` of the cover, are at most `4 + 12 * s` for such an evaluation and are among its `12 + 39 * s`
tries, so the operators count no `1` for each evaluation besides the tries, and no `39 * m` term: `39` multiplies only
the activations that succeed, 6 at each position. So `m` evaluations count `12 * m + 39 * 6 = 12 * m + 234` tries and
`13 * m + 234` levels. A level evaluates its head once (the `skip`,
each prefix line and the operand lines up to the first that matches) and makes a round for each of its tries and a
last round, `25 * m + 468` in all, each of which evaluates the `skip` and each infix and postfix line. A try applies
one operator and evaluates the action of its line once, and the operand that a head matches evaluates the action of
its line once:

| Line | Evaluations of the line | Evaluations of its action |
| --- | --- | --- |
| The `skip` | `38 * m + 702` (the heads and the rounds) | none |
| A prefix line | `13 * m + 234` | `12 * m + 234` |
| An infix or postfix line | `25 * m + 468` | `12 * m + 234` |
| An operand line | `13 * m + 234` | `13 * m + 234` |

`E(r)` is the evaluations of the body of `r` at one position, for each combination of the variables. With `L(r)` the
binding levels at which a place calls `r` (the start rule is called at none, which counts as one level):

| Rule | Evaluations |
| --- | --- |
| The leader of a left-recursion cycle | `(2 + W) * g + 6 * P` with `g = 2 * L(r)` growths at one position, one in each lookahead state and binding level: 2 steps of each outer growth, `W` for the growth activations that start within `W` positions after the growth, and the other successful growth activations, 6 for each of the `P` places that can start a growth of the cycle |
| Memoized by a parse without missing-token insertion | `3 * V(r) * L(r)`, where `V(r)` is 2 when the rule can have a value-free twin (it has no action, is not an Operators Rule, has no `#stream` and is on no cycle) and 1 otherwise |
| Any other, the other rules of a left-recursion cycle included | the sum, over the places in the bodies of its callers that call it, of the multiplicity of the place for `E` of the caller evaluations, and 1 more for the start rule, which the entry call evaluates |

An outer growth with `a` successful growth activations takes at most `a + 2` steps, each of which evaluates the body
of the leader once, and each key has at most two outer growths, one in each lookahead state. So for one leader, binding
level and combination the steps number at most `4 * (n + 1)` plus the successful growth activations, which are the
activations of the scanning source at the call that starts the growth (Lemma 5, part 1). Those whose growth starts
within `c_W` positions before them are at most `c_W` for each growth, where `c_W` is the length in bytes of the longest
word by which the classification found a unit committing (condition 2), 0 when it found none; a length in bytes is at
least one in code points, so the term holds for both position units. The others the derivation counts as the
successful activations of a scanning source, 6 at each position, for each place that can start a growth of the cycle:
every call place of a rule of the cycle and the entry call when the start rule is on it. A call place is its own
scanning source, and the proof bounds the activations at one place, not those of one key over its places, so the
derivation sums over the places rather than counting one start for each key; it counts the left calls too, which start
no growth, and so may count more. This count is the derivation's reading of part 1 and is not proved: the proof states
it through the sequences of its claim *Repeats* without an explicit constant, and it leaves the activations of second
outer growths, of dropped steps, of repeats inside a family of growths and of its part 3 to counts that it states
without constants, conditional on steps 1 and 4 of Open Steps. A growth can be long and its steps many at one position, so no count for each position holds: the bound is
amortized over the input, and the `+ 1` of `c * (n + 1)` holds the steps that no position carries. The other rules of
a cycle are not memoized; in one step, one of them is evaluated at most once for each chain of left calls from the body
of the leader to it through rules other than leaders, and the sum over the places that call it, each weighed by `E` of
its caller, counts every such chain.

A cycle of calls between rules that are not memoized, which the proof excludes, leaves the bound absent, and so does a
left-recursion cycle with more than one pair of a leader and a binding level: a cycle with more than one leader, or a
leader called at more than one binding level. Under condition 3 every growth is at no binding level, so the check
leaves the bound absent exactly for a cycle with more than one leader. Such a cycle nests growths inside the steps of others; the proof bounds
the steps of a nested growth that passes the seed by three times the steps that hold it plus what they consume, but
counts the growths that a step takes again and those whose results do not include the seed by constants that it does
not state ([Evaluations of Rules](../../../spec/runtime/parsing.md#evaluations-of-rules)). No grammar of the class
Linear in the corpus has one.

The iterations of a run site are counted as the parse without records evaluates them: the classification does not
count on the records of run sites, so these iterations include those that a walk takes from a record, of which a
suffix copy copies at most one element each. A classification that counts on the records leaves the bound absent, for a
walk can then copy a suffix of any length for each iteration that it evaluates.

### Values of Actions

An action, a predicate or a binding counts the units of its values ([Compute
Units](../../../spec/runtime/parsing.md#compute-units)): 1 for each element of a list and each byte of a string that an
operation builds (a tuple and a list of `k` expressions count `k`, `concat` the elements of its result, `+` on strings
the bytes of its result), 1 for each element that `map`, `filter`, `foldl` and `foldr` visit, the bytes of the shorter
operand of a comparison of strings, the bytes of a string whose `len` is taken, and in a grammar with `#stream` the length
of the result of each `text`. Structs, conversions, casts, members, arithmetic, literals, captures and `text` outside a
stream count nothing.

The derivation gives each value a size and each operation a cost of the form `c + sum over d of a_d * rho_d`. By Lemma
6, `rho` of an evaluation of an operation is one more than its read input (the own spans of the evaluations that it
reads) plus the iterations of their repetitions; `rho_d` is `rho` over the evaluations that a chain of at most `d`
calls on the recursion of the rule reaches, so `rho_0` is that of the evaluation itself. A capture of a match has the
span of the match as its bytes; a capture of a repetition has `rho_0` elements, and the sizes of its elements add up to
`c * rho_0 + sum over d of a_d * (rho_0 + rho_d)`; a call off the recursion of the rule has the sizes of the value of
the callee in `rho_0`, and a call on it shifts them one level deeper. A lambda passed to `map`, `filter`, `foldl` or
`foldr` is analysed once with its parameters as symbols, and its cost is summed over the elements; a `foldl` or `foldr`
whose step reads the size of its accumulator, other than by keeping it as a part of its result, has no bound. A size
that is not a constant is unbounded for a capture inside a positive lookahead, whose input the parse examines again,
and for a capture that an action reads from inside a repetition that does not enclose the capture, which reads the
same capture at each iteration.

An operation is a scanning source over its read input, so it counts as the body of a repetition at its place: `m`
evaluations at one position of an operation of cost `c + sum over d of a_d * rho_d` count

`c * m + sum over d of a_d * (m + (d + 1) * (6 + m))`

where `m` is the multiplicity of its place, the `m` in the parentheses is the `+ 1` of `rho`, and each of the `d + 1`
evaluations that read the same input counts its activations as those of a scanning source. An operation whose cost reads a size with no bound,
a variable that is not a capture or a parameter, or a construct the analysis does not know leaves the bound absent:
the derivation fails closed.

Every constant comes from a lemma of [the proof](../../../spec/proofs/linear-cost.md) and is to be confirmed by it:

| Constant | Value | Lemma | Status |
| --- | --- | --- | --- |
| Evaluations of a memoized rule | 3 per variant, binding level and combination | Lemma 3 | proved |
| Cover of a scanning source | `6 + m` activations at one position for `m` evaluations of the source, over the whole parse, plus the growth terms of Lemma 5; this counts the iterations of a repetition, the activations of the operators that succeed and the input that an operation reads | Lemma 4, *Cover of a source* | conditional on step 1 of Open Steps for a source, other than a bounded scan, in a rule that calls a rule or is memoized at its calls; unproved for a source in a rule that calls no rule and is not memoized at its calls, which parts (S) and (S′) of step 1 count over the positions without a stated constant, and only in a parse that keeps the records and the threshold entries of the Setting; for a bounded scan, which the claim leaves out; and for the iterations of the walks of a site that keeps records and what lies inside them, which the claim leaves out in a parse that keeps records and Lemma 17 counts without a stated constant; the derivation takes the same count for all three and reports the bound as unproved |
| Evaluations of the parts of an Operators Rule | for `s` activations that succeed: `12 + 39 * s` tries and operator actions, `13 + 39 * s` levels, prefix parts, operand items and operand actions, `25 + 78 * s` rounds and infix and postfix parts, `38 + 117 * s` evaluations of the `skip`; the activations that do not succeed are among the tries | Lemma 4, Evaluations of the parts of an Operators Rule | proved; the activations that succeed counted by the cover |
| Steps of the outer growths of a leader | 2 for each position, lookahead state, binding level and combination, and their successful growth activations | Lemma 5, Steps of the growths of a cycle, part 1 | conditional on steps 1 and 4 of Open Steps |
| Successful growth activations | `c_W`, the longest committing word in bytes, for each growth, and 6 at each position for each place that can start a growth of the cycle | Lemma 5, Steps of the growths of a cycle, part 1 | `c_W` for each growth conditional on steps 1 and 4 of Open Steps; the 6 for each place derived, not proved: the proof gives no explicit constant, and counts second outer growths, dropped steps, repeats inside a family and its part 3 without constants, so a bound with a leader is reported as unproved |
| Evaluations of the other rules of a cycle in a step | 1 for each chain of left calls from the leader through rules other than leaders | Lemma 5, Steps of the growths of a cycle, part 3 | conditional on steps 1 and 4 of Open Steps |
| Nested growths | none: a cycle with more than one pair of a leader and a binding level has no bound | Lemma 5, Steps of the growths of a cycle, part 2 | the proof does not state the constants of the first and third kinds |
| Lookahead states | 2 | Evaluations of Rules | specified |
| Evaluations of a rule that is not memoized | the evaluations of the places that call it, the activations of the scanning sources of the caller that enclose a place included | Lemma 10 | proved |
| The memo key | 1 per variable, a constant for a grammar with no string variable | Lemma 2 and record 076 | proved |
| A value that an action builds | `rho` of `m` evaluations, `m + (d + 1) * (6 + m)` at depth `d` (Values of Actions) | Lemma 6 | derived, not proved: Lemma 6 bounds the sizes by a constant times `K(L + 1) * n` given step 1 of Open Steps, without an explicit constant |
| Iterations of a run site | the cover of the repetition, as without records, each copied at most once | Lemma 17 and (R2) of the Setting; [Lemma 7](../../../spec/proofs/run-sites.md#lemma-7-run-site-walks-again-from-one-start) of the Run Sites proof for the suffix copies | derived, not proved: Lemma 17 bounds the iterations of the recorded walks by a constant that it does not state, so a bound with a site that keeps records is reported as unproved |
| The width of a class | 4 | the UTF-8 encoding | specified |
| Units of the recovered errors | at most `P + A + S`: the errors built, the lists recorded and the takes | Lemma 14 | proved |

Each constant of the table is one named value in the classifier, so that the proof can state the same constant and a
change of its value changes only that value; the counts of an Operators Rule above are derived from its named counts
and the cover.

The derivation applies to the class Linear only, where there is no string variable and `L = 0` in the theorem. A count
that passes what a counter holds makes the bound absent, not wrong.

### The Report

`sxir lint -classify` prints a line `budget: at most c * n + k compute units for an input of n position units`, and its
JSON output has a member `budget` with `perUnit` and `fixed`. `lint.Classification.Budget` carries the same two numbers.
All three are absent for a class other than Linear and for a Linear grammar whose bound the derivation cannot give. They state that the bound is derived and is not the default.
When the bound holds a count for which the proof states no constant, it is also marked as conditional on those
counts. There are five: a scanning source in a rule that calls no rule and is not memoized at its calls; a bounded scan;
a repetition whose walks keep records; the call that starts the growth of a leader, whose 6 at each position for each
place is derived, not proved; and an action, predicate or binding whose units grow with the input, in whatever rule it
stands, because Lemma 6 bounds the values that it builds and reads without a stated constant. An action whose values
have a constant size, such as `list(1, 2, 3)`, adds no such count. The line says
`derived; conditional on unproved counts`, and the JSON member and `lint.Budget` carry `unproved`.
Every Linear grammar of the corpus that has a bound has such a source, the three of the table below among them.

### The Default

The default stays `max(2^20, 1024 * n)`, and the derived bound is a report only: `pkg/lint` and `cmd/sxir` are the
only readers of it, and no parse, generated parser or compile option applies it, by default or otherwise. The cover and
the constants marked unproved above keep it so. When the proof confirms the constants, the default of a parse of a grammar
that is Linear becomes the derived bound times a documented safety factor, and a grammar that is not Linear keeps
`max(2^20, 1024 * n)` with the class reported by `sxir lint -classify`. `Unlimited` disables the bound as it does today.

A parse with [missing-token insertion](../../../spec/language/pragmas.md#missing) keeps `max(2^20, 1024 * n)` whatever
the class of its grammar. Such a parse evaluates again, at every call, each rule that contains `#missing` directly or
through the rules it calls, and is outside the classes ([Classification](../../../spec/runtime/parsing.md#classification)),
so no bound of the form `c * n + k` holds for it. In the Linear grammar

```text
rule main = e $$
rule e = t "+" e / t
rule t = "(" e ")" #missing / "x"
```

whose derived bound is `73 * n + 75`, a parse of `d` nested parentheses around `x` with an insertion limit of 1 inserts
no token, and its units double with each level of `d`:

| d | Bound | Units without insertion | Units with insertion |
| --- | --- | --- | --- |
| 4 | 732 | 46 | 186 |
| 8 | 1,316 | 86 | 3,066 |
| 12 | 1,900 | 126 | 49,146 |
| 16 | 2,484 | 166 | 786,426 |

Without insertion a `#missing` literal is an ordinary literal, and the bound covers it.
The measured soundness of the bound (below) stays as a test after the switch.

## Alternatives

- **Calibrating `c` from measured units.** It would be tight on the corpus and unsound for any input that the corpus
  does not hold. Rejected: a default tighter than the true bound rejects valid inputs.
- **A bound for every class.** For the other classes no constant of the grammar bounds the cost.

## Validation

- The derivation has unit tests for each part of the table. `TestBudgetDerivation` pins the exact bound of small
  grammars, and so the terms that have no switch: the bytes and the error of a literal, the width and the error of a
  class, the error, the list and the take of a recovery (the cases `recovery` and `recovery with a call`), and the
  entry, which every case checks as the difference of the two constants. `TestBudgetMemoKey` pins the memo key term
  against a grammar with and without a variable, and `TestBudgetMemberKey` the key of a rule of a cycle other than its
  leader. `TestBudgetUnproved` pins which counts mark the bound as conditional.
- Eight terms of the derivation have a switch that leaves the term out, and a test that fails without it: the
  activations of the operators, the variants of a memoized rule, the caller cover, the values of actions, the keys and
  suffix copies of run sites, the texts of a stream, the steps of growths and the committing word. The key of a rule of
  a cycle other than its leader has a switch that `TestBudgetMemberKey` reads. For the variants of a
  memoized rule, the caller cover of a rule that is not memoized, the steps of growths, the values of actions and the
  texts of a stream, a
  grammar's parses count more units on every backend of the engine than the derivation without the term allows, and
  stay within the bound with it. The engine evaluates the parts of an Operators Rule, copies the suffixes of run sites
  and takes the growth activations before the first positions of a committing word fewer times than the bound allows,
  so for those three terms the test checks that the term raises the bound by exactly its units and that the parses
  stay within it.
- The bound is at least the measured units of the Linear grammars of the logical-unit corpus on generated Go, in the
  units of record 076 (the benchmark package's soundness test): valid, truncated and damaged inputs, at several sizes, in both
  position units, for `Parse` and `ParseValue`. XML (unknown), chain (polynomial) and keyed (linear-env) have no budget.
  The test logs the largest ratio of measured units to the bound. The recover grammar recovers errors that the stores
  of the memo take and that reused results record; its units are those of the per-event reference and of the engine's
  backends on the same inputs (the logical-unit exactness tests):

  | Grammar | Bound | Inputs | Largest measured / bound |
  | --- | --- | --- | --- |
  | JSON | `1756 * n + 1758` | 68 | 0.007 |
  | policy | `162 * n + 164` | 5 | 0.018 |
  | recover | `355 * n + 357` | 53 | 0.022 |

  The bound is about 45 to 140 times the largest count. A bound with half the constants still holds on this corpus, so the
  mutant divides them by 256 and must be exceeded by some parse of each grammar; this also fails a derivation that grows
  looser than that. The divisor must pass the largest ratio of the bound to the measured units, about 143 for JSON, for
  the mutant to be exceeded at all; 256, the next power of two, leaves JSON a margin of about 1.8, so that a change of
  the inputs or of an exact count does not make the test fail while the bound stays as loose.
- The lint package's test of missing-token insertion classifies the grammar above as Linear, checks that the units
  without insertion stay within the bound and that those with insertion grow by at least 15 times for four more levels
  and pass the bound.
- The proof's confirmation of each constant is the gate of the default.

## Limitations

- The bound is on the units of record 076 and of the [Cost](../../../spec/runtime/parsing.md#cost) section that adopts
  them. A backend that still charges the earlier per-operation units can report `Used` above it; the report is true of
  a backend once it has adopted them, and the measured-soundness test (Validation) is its check on generated Go.
- The bound is loose: it adds every part of every rule, each at the largest multiplicity that the lemmas allow.
- It holds only if the constants of the table hold. Until the proof confirms them it is a report.
