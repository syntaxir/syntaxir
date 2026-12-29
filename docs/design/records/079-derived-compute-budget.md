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

`c * n + k`, with `c = K * sum over rules r of E(r) * (B(r) + 2 * W * A(r))` and `k = c + 2`.

`A(r)` and `W` are the charge of the actions of `r` for each byte of the input that they read and the bytes of a
position unit ([The Charge of an Action](#the-charge-of-an-action)).

`n` is the length of the input in the position unit of the parse, as it is for the default of `Compute`. The constants
count a literal in bytes and a character, class or `.` as four, the widest UTF-8 encoding, which is at least what a
code-point position unit advances, so one bound holds for both units.

`k` has two terms. The first is `c`: the proof bounds the cost by `K * (n + 1)` times a constant, and the `+ 1` is the
position at the start (and after the last unit) where the cost of a parse does not depend on the input. This is the
grammar-size term. `c` sums `E(r) * B(r)` over every rule that the start rule reaches, and `E(r)` is at least 1 for
each of them, so `c` contains one evaluation of every reached rule with the memo keys of its calls: a grammar whose
memo keys read 280 variables has a large `c` and therefore a large `k`, which is why the default of 2^20 rejects it on a
one-character input. The second term, 2, is the two events that no position carries: the entry call of the start rule
and the final syntax error of a failed parse (the first and the eighth rows of the table of record 076). The key of the
entry call counts with it where the start rule is not transient and reads variables (amended 2026-12-29).

`B(r)` is the events of one evaluation of the body of `r` as the grammar writes it. The class comes from the
[cost view](../../../spec/runtime/parsing.md#cost-view), but the view drops work that the parser does: it factors the call
of `a "1" / a "2"` into one, while the parser calls `a`, and counts its key, for each alternative that it tries. The
rules reached, the call sites of `E(r)` and the charges of the actions are those of the written rules too (amended
2026-12-29: the record first counted the events of the view, so with enough such alternatives the units of a parse
passed the bound):

| Part of the body | Events |
| --- | --- |
| A call of a rule | 1, and the units of the callee's memo key if the callee is not transient: 1 for each variable, and for a string variable the size of the largest value that it can hold, its initial value included (amended 2026-12-29) |
| In a repetition that is a run site keyed by variables: the walk, and each iteration if the element binds a variable of the key | the units of that key, counted as those of a memo key (added 2026-12-29) |
| A literal | its length in bytes, and 1 for the syntax error that a failed match can build |
| A character, a class or `.` | 4, and 1 for the error |
| A capture, a predicate, a binding | 1, and the constant `k` of the charge of the predicate or the binding, which for a binding of a string variable includes the size of the new value (amended 2026-12-29) |
| A recovery | 2: the syntax error that it builds, and the same error as one of the `P` errors that Lemma 14 charges once more at a take. Its skip expression is part of the body and counts as any other part |
| In a grammar with a recovery: a call | 1 more, for the list of recovered errors that the call may record when it reuses a result (the `A` of Lemma 14) |
| In a grammar with a recovery: the body of a rule | 1 more for the take at the store that ends its evaluation, and for an Operators Rule 1 more for each line (the `S` of Lemma 14) |
| The action of the rule, and the action of each line of an Operators Rule at the line | the constant `k` of its charge |
| Inside a repetition whose list an action reads | the charge `i` of each iteration, counted as a part of its body |
| Inside a repetition | the events of its body count once more, for the iterations cover each position twice, and once more for each repetition that encloses it |

`E(r)` is the evaluations of the body of `r` at one position, for each combination of the variables. `V(r)` is the
variants of `r` that the memo keys apart: 2 when `r` can have a value-free twin (it has no action, is not an Operators
Rule, has no `#stream` and is on no left-recursion cycle) and a rule calls it, and 1 otherwise. `l(r)` is the number of
distinct binding levels of the calls of `r`, a call without a level counting as one, and the entry call of the start
rule counting as a call without a level. Lemma 3 counts the binding levels of the whole grammar for every rule; `l(r)`
counts those of `r` alone, which is tighter and as sound: the memo keys an evaluation of `r` by the binding level of
the call that evaluates it, a level-restricted call names its level in the grammar, and every other call, the entry
call included, has none (the loosest level, which a call that names the first level also selects). So the keys of `r` at a position carry only the levels of its calls, at most `l(r)` of them.

| Rule | Evaluations |
| --- | --- |
| Memoized, or the start rule | `3 * V(r) * l(r)` |
| In a left-recursion cycle of `m` rules | `3 * l(r) * (m + 1)` |
| Any other | the sum, over its call sites, of the evaluations of the rule that holds the site |

(Amended 2026-12-13: the table first took 2 evaluations of a memoized rule, while Lemma 3 allows three for each variant,
level and combination, the first of which may leave no result. In the Linear grammar

```text
rule main = item* [b]? $$
rule item = &(x:r) &r (y:r "!")? (-r "!")? -r => 1
rule r = "a" &"aaaa...a" s
rule s = ""
```

with 100 letters in the lookahead of `r`, `r` is evaluated three times at each position for each of its two variants,
and a parse of 1,000 letters counts 372,605 units against the former bound of `248 * n + 250`.)

Every constant comes from a lemma of [the proof](../../../spec/proofs/linear-cost.md) and is to be confirmed by it:

| Constant | Value | Lemma |
| --- | --- | --- |
| Evaluations of a memoized rule | 3 per variant, binding level and combination, so `6K` for one level of a rule with a twin | Lemma 3 |
| Cover of a repetition | 2: the spans of one scanning construct overlap only at their ends | Lemmas 4 and 13 |
| Growth steps of a cycle | one for each rule of the cycle, plus one | Lemma 5 |
| Evaluations of a rule that is not memoized | as often as its call sites in its callers | Lemma 10 |
| The memo key and the key of a walk | 1 per variable, and the size of the largest value of a string variable, a constant in the class Linear (amended 2026-12-29) | Lemma 2 and record 076 |
| A value that an action builds | its charge `k + a * u + sum of i * it`, with `a` counted `2 * W` times for each position | Lemma 6 |
| The width of a class | 4 | the UTF-8 encoding |
| Units of the recovered errors | at most `P + A + S`: the errors built, the lists recorded and the takes | Lemma 14 |

### The Charge of an Action

(Amended 2026-12-13: the table first counted 1 for an action, a predicate and a binding, while the
[Compute Units](../../../spec/runtime/parsing.md#compute-units) count each element of a list or a tuple and each byte of a string
that they build. The Linear grammar `rule main = a:[a-z]* $$ => text($a) + text($a) + ...`, with 40 operands joined
from the left, counts 820,001 units on 1,000 letters against a bound of `24 * n + 26`, 24,026.)

Each action expression, the action of a rule, of an operand or an operator line, a predicate and a binding, has a
**charge**: a bound on the units of one evaluation of it,

`k + a * u + sum over the repetitions s of the rule of i_s * it_s`

where `u` is the **read input** of the evaluation in bytes, as Lemma 6 defines it: the own span of the evaluation of the
rule, and the own spans of the evaluations of the same recursion that it reaches through the values of calls on the
recursion; and `it_s` is the number of iterations of the repetition `s` of the rule in the evaluation. `k`, `a` and
`i_s` are constants of the grammar.

The classifier derives the charge from the structure of the expression and the unit table. Each value that the
expression reads or builds has a **size form** of the same shape for three quantities: its size (the bytes of a string,
the elements of a list or a tuple), the bytes of its text, and a deep size that bounds every part that a member, an
element, `.Value` or an index reaches and the sum of the deep sizes of the elements of a list.

| Form | Units | Size |
| --- | --- | --- |
| `l + r` of strings | size of `l` plus size of `r` | the same |
| a comparison of strings | the size of one operand, the smaller form | none |
| `len` of a string value | its size | none |
| `text(x)` | nothing, and its size in a stream | the bytes of the range of a node, or the size of a string |
| `list`, `[]T{...}`, a tuple literal | 1 for each element | the number of elements |
| `concat` | the sum of the sizes of its arguments | the same |
| `map(xs, f)`, `filter(xs, f)` | 2 for each element of `xs`, and the charges of `f` summed over them | the elements of `xs` |
| `foldl`, `foldr` over `xs` | 1 for each element of `xs`, and the charges of `f` summed over them | the values of the initial value and of `f` |
| a struct, a constant, a scalar operation, a member, a cast, a conversion, a variable | nothing | a struct its fields |

A binding of a string variable counts the size of its value besides the charge of its expression, for the comparison
with the value that the variable holds (amended 2026-12-29).

Each `+` counts the string it builds, so a left-associated chain of `m` operands of size `s` counts
`(m * (m + 1) / 2 - 1) * s`: quadratic in the operands, which the grammar fixes, and linear in the input.

The size of a capture comes from its match:

- a match that holds no call on a recursion with the rule lies in the own span: its text is at most its bytes, a list
  of a repetition has at most one element more than its bytes, and the value of a call has the form of the value of
  the callee with each of its quantities bounded by the bytes of the match;
- the list of a repetition of the rule that holds such a call has `it_s` elements;
- the value of a call on the recursion has the form of the value of the callee one level down: the bytes of its own
  span count in `u`, and the iterations of one of its repetitions too when each iteration consumes a byte outside the
  calls on the recursion. A quantity that holds the value of a call on the recursion again has no size, nor do
  `$lhs`, `$rhs` and `$value` of an Operators Rule.

In `map`, `filter` and the folds over a list whose elements are distinct matches (a repetition, and `map`, `filter` and
`concat` of such lists), the terms that the charge of the lambda reads from the element add up to those of the list, and
its constant counts once for each element; over a list of `c` elements that the grammar bounds, the charge counts `c`
times. A term that the lambda reads from outside it and that is not a constant has no such sum.

**Placement.** The constant `k` counts in `B(r)` at the place of the expression, as any other part. `i_s` counts as a part
of the body of `s`, once for each iteration. `A(r)`, the sum of the `a` of the expressions of `r`, counts once for
each byte of read input that each evaluation of `r` reads, and the evaluations of `r` that read a byte are the `E(r)`
evaluations at a position, times the cover 2: Lemma 6 counts the read input of a copy as activations of a scanning
source (Lemma 4). A byte is a position unit of a byte parse and at most `W` of a code-point parse, with `W` the widest
UTF-8 encoding of a character that a terminal the start rule reaches can consume: 1 for a grammar of ASCII terminals,
and 4 with `.`, a negated class or `#ignorecase`.

**Soundness.** By induction on the expression, its units are at most its charge, given the size forms of the values
it reads, which hold by induction on the values. Over the evaluations that the parse keeps, a byte lies in the own
span of one evaluation of each recursion, and an expression that reaches it through a chain of `d` calls on the
recursion reads it from the evaluation `d` levels up, once; the levels are the terms of `a`. An iteration of `s`
belongs to one evaluation, whose expressions read it once each. The evaluations that are repeated or abandoned are
those that `E(r)` and the cover count for every part of the rule. A value that a recursion builds and copies again at
each level has no size form: condition 4 makes such a grammar polynomial, as
`rule e = ("(" x:e ")" => text($x) + "!") / ("a" => "a")` is. When the classifier finds a grammar Linear and a charge
reads a quantity that has no size form, it derives no budget and reports the expression.

The derivation applies to the class Linear only, where every value of a string variable is built from literals, so that
`L` in the theorem is a constant of the grammar (amended 2026-12-29: the record said that the class has no string
variable). A count
that passes what a counter holds makes the bound absent, not wrong.

### The Report

`sxir lint -classify` prints a line `budget: at most c * n + k compute units for an input of n position units`, and its
JSON output has a member `budget` with `perUnit` and `fixed`. `lint.Classification.Budget` carries the same two numbers.
All three are absent for a class other than Linear. They state that the bound is derived and is not the default. For a
Linear grammar whose charge of an action reads a value with no size form, the line is `budget: not derived:` with the
expression, the JSON member `noBudget` and `lint.Classification.NoBudget` carry the same text, and the class stays
Linear.

### The Default

The default stays `max(2^20, 1024 * n)`. When the proof confirms the constants, the default of a parse of a grammar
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

whose derived bound is `192 * n + 194`, a parse of `d` nested parentheses around `x` with an insertion limit of 1 inserts
no token, and its units double with each level of `d`:

| d | Bound | Units without insertion | Units with insertion |
| --- | --- | --- | --- |
| 4 | 1,922 | 46 | 186 |
| 8 | 3,458 | 86 | 3,066 |
| 12 | 4,994 | 126 | 49,146 |
| 16 | 6,530 | 166 | 786,426 |

Without insertion a `#missing` literal is an ordinary literal, and the bound covers it.
The measured soundness of the bound (below) stays as a test after the switch.

## Alternatives

- **Calibrating `c` from measured units.** It would be tight on the corpus and unsound for any input that the corpus
  does not hold. Rejected: a default tighter than the true bound rejects valid inputs.
- **A bound for every class.** For the other classes no constant of the grammar bounds the cost.

## Validation

- The derivation has unit tests for each part of the table, with the memo key term checked against a grammar with and
  without a variable.
- The charge of an action has unit tests for each form of the units table, and for a list of a repetition on a
  recursion and a value with no size form. Two witnesses are parsed on the closure and the bytecode backends in both
  position units: the joined text above, and the grammar of the amendment of `E(r)`. The budget bounds each, and the
  mutant that charges 1 for each action, or that counts two evaluations of a memoized rule, does not. Further witnesses
  hold a string in the key of a memoized rule, of a left-recursive rule and of a walk, and call one rule at the start of
  many alternatives; the mutants that count no byte of a key, or the events of the cost view, do not bound them.
- A long-tier property test derives the budget of random Linear grammars with actions (joins of up to 128 operands,
  lists, `map`, `filter`, `concat`, folds, comparisons and `len`, over a flat list and over nested parentheses whose
  levels hold the lists of the levels below) and of JSON, and checks it against parses of valid and truncated random
  inputs on both backends in both position units. With the mutant that charges 1 for each action, some of the grammars
  with long joins exceed the budget.
- The bound is at least the measured units of the Linear grammars of the logical-unit corpus on generated Go, in the
  units of record 076 (the benchmark package's soundness test): valid, truncated and damaged inputs, at several sizes, in both
  position units, for `Parse` and `ParseValue`. XML (unknown), chain (polynomial) and keyed (linear-env) have no budget.
  The test logs the largest ratio of measured units to the bound. The recover grammar recovers errors that the stores
  of the memo take and that reused results record; its units are those of the per-event reference and of the engine's
  backends on the same inputs (the logical-unit exactness tests):

  | Grammar | Bound | Inputs | Largest measured / bound |
  | --- | --- | --- | --- |
  | JSON | `1740 * n + 1742` | 68 | 0.007 |
  | policy | `120 * n + 122` | 5 | 0.025 |
  | recover | `369 * n + 371` | 53 | 0.022 |

  The bound is 40 to 143 times the largest count. A bound with half the constants still holds on this corpus, so the
  mutant divides them by 256 and must be exceeded by some parse of each grammar; this also fails a derivation that grows
  looser than that.
- The lint package's test of missing-token insertion classifies the grammar above as Linear, checks that the units
  without insertion stay within the bound and that those with insertion grow by at least 15 times for four more levels
  and pass the bound.
- The proof's confirmation of each constant is the gate of the default.

## Limitations

- The bound is on the units of record 076 and of the [Cost](../../../spec/runtime/parsing.md#cost) section that adopts
  them. A backend that still charges the earlier per-operation units can report `Used` above it; the report is true of
  a backend once it has adopted them, and the measured-soundness test (Validation) is its check on generated Go.
- The bound is loose: it adds every part of every rule, takes three evaluations for each variant, level and
  combination of each rule, and charges each action by the largest value that its form allows.
- It holds only if the constants of the table hold. Until the proof confirms them it is a report.
