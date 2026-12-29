# 108. Values Nobody Reads

- **Status**: Proposed
- **Author**: @ornew
- **Date**: 2026-12-29

## Summary

A parse builds a value only if something can read it, and the calls under an unread value evaluate the
[value-free twins](../implementation/value-free-twins.md) of their rules. Today the specification lists the places
where this holds ([Evaluations of Rules](../../../spec/runtime/parsing.md#evaluations-of-rules)), and the list leaves
some out: an operator part whose action does not read `$op`, and a capture that is read only by `text` or `len`. This
record derives the list from one rule, the **demand** of a value.

A rule and its twin have separate memo entries, so moving one call to the twin can make a parse evaluate a body twice
that it evaluates once today. The record therefore also states a **gate**: calls move only for a whole rule at a time.
The gate alone does not keep the compute units of every grammar from rising. [Compute Units](#compute-units) shows the
remaining case, its bound and the two options.

Nothing here is built. The counts below come from reading the Core IR that a compiler of 2026-12-24 prints for the
grammars of this revision. The unit counts of the examples come from the specification by hand, or from a small model of
when an ordinary parse stores results, which counts calls and characters and leaves out run sites and lookaheads. No parser
has confirmed them.

## Motivation

In `infix right "?" ws then:expr ws ":" => Conditional{Cond: $lhs, Then: $then, Else: $rhs}` nothing reads the operator,
but the line builds it, so both calls of `ws` build a tuple and lists. Calls that ask for the value of a rule that other
calls evaluate as its twin:

| Rule | With / without value | Where the value goes |
|:--|--:|:--|
| cel `ws` | 11 / 50 | operator parts whose actions do not read `$op` |
| cue `ws` | 18 / 30 | such operator parts, and through `comma` and `sep` the elements of `as1`, `pkg` and `as2` in `file` |
| cue `gs_body` | 1 / 3 | the capture `t` of `gsl_plain`, read by `text` |
| python `ws` | 1 / 427 | `fdebug`, captured as `d` |

duckdb `ws` has 125 calls with the value: 115 in such operator parts and 10 in captures read by `len`, as in
`n:(NOT ws)?` with `len($n) > 0`.

## Goals

- One rule from which every place follows, decided once in the front end and read by every backend from Core IR.
- No result, error or position changes, and every action that runs today still runs, at the same place.
- Compute units rise for no grammar. Only option A of [The Options](#the-options) meets this goal as written.

## Non-Goals

- Sharing memo entries between a rule and its twin.
- Changing the records of repetitions.

## Design

### Demand

The **demand** of an expression is what the readers of its value can ask of it:

| Demand | Readers |
|:--|:--|
| none | No reader |
| match | Only `text(v)`, and `len(v)` where the match decides it |
| fields | Only `v.$f` of the elements of a repetition, for named captures `f`, and `len(v)` |
| value | Anything else |

The readers of a capture are the action and the predicates of its scope. The reader of an operator part is the action of
its line, through `$op`; without an action the operator's tuple reads it. The reader of a rule's body is its action, which
reads captures only, or without an action the caller.

Reads are taken from the source. A read under `false &&`, in a lambda that never runs or in an unreachable alternative is a
read; a lambda parameter with the name of a capture is not. Bindings and inline actions are readers too. `$x == nil`,
`.Start`, `.End`, casts and passing `$x` to anything else have the demand value. All captures of one name in a scope have
one demand, the largest of their reads. An unread capture does not make the captures inside it unread: each has its own.

An expression with the demand none or match builds no value, and the calls under it that no capture contains evaluate
twins where the gate allows. A rule with an action has no twin: it is called and its action runs, as in a discard today.

### Places

| Place | Condition | What stays observable |
|:--|:--|:--|
| Discard, negative lookahead, `#atomic`, value-free lookahead, `skip`, bodies and operand lines with an action, twins | As today | As today |
| **Operator part** (new) | The line has an action that does not read `$op` | The match, the captures inside it, a cut. The part is chosen by the length of its match and refused when empty by its position, never by its value |
| **Unread capture** (new) | No action or predicate of the scope reads it, and the scope's own value is not used | The match |
| **Match capture** (new; contains the text capture) | Demand match, and each alternative that can match is *exact* (below) | `text`, whether it is `nil`, `len` |
| **Element of a projected repetition** (wider) | As today, but `x` may also be read by `len($x)`, and `f` need be captured once in the element, not once in the body | The number of iterations, each value of `f` |

**Exact.** An expression is exact if its value, whenever it matches, is a node with exactly the range of its match. It is
built as the string node of the match, inside the optionals and choices around it, so that an optional that does not match
still gives `nil`. These are not exact and keep their value:

- an expression whose value may be `nil` or another node's: a call of a rule with an action, `x:(-ws y)` where the
  capture holds `y` alone, a discard;
- one that can insert a token or recover an error: the text of a missing token is empty, and `len` of an error is 0;
- any capture in a grammar with `#stream`, where `text` counts units.

**`len`.** `len` of a string node is the length of its match in position units; of a tuple or list node it is the number
of elements, and of `nil` it is 0. So `len($x)` is a match read in two cases only:

- `x` holds a string node, or `nil` where an optional did not match: `len` reads the match.
- `x` holds a tuple whose number of elements k is known from the grammar, elements from hidden rules included and the same in
  every alternative: `len($x)` is k if the capture matched and 0 if not. `x` must then not be read by `text` too, unless it is exact.

The `len` of a repetition, of alternatives with different numbers of elements, or of a value of unknown kind is a value read.

### Effects, Place by Place

| Observable | Operator part, unread capture, match capture | Element |
|:--|:--|:--|
| Matches, spans, errors, expectations | Same: a twin evaluates the body of its rule ([Errors, Lemma 3](../../../spec/proofs/errors.md)) | Same |
| Recovery, insertion | Same events. Match captures that can insert or recover stay out | Same |
| `len`, `text` | Same by the conditions above | Same count of elements |
| Actions, predicates, bindings, user functions | Run as today: rules with an action have no twin | Same |
| Left recursion | Same: rules on a cycle have no twin | Same |
| Trace | Kind, rule and positions of each call are the same. Where a rule moves into a twin that already had calls, a call may be answered from the memo: `Memo` becomes true, and the calls inside it are not reported | Same |
| Default trees, source information | Not reached: the operator has an action, and only its result stays | Same |

**The trace row is a visible change.** It happens only in the merging case below. There `Memo` can become true for a call
that was evaluated, and the calls inside it are then not reported. It can also become false for a call that the memo
answered, which is then evaluated and reports its inner calls. The counts of a profile change with it. A trace reports what
was evaluated, so its rules stay as they are.

### Left Out

- **Captures in a rule without an action, and in its twin.** Only predicates can read the captures of a twin, so the rule would
  leave most of them unbuilt. But the linear-cost proof and the rules covered by records use that every capture of a twin
  builds its value. None of the four grammars needs this, so new places are only in rules and operator lines with an action.
- **A field of a capture that nobody reads.** The demand would have to follow values through functions and calls.

## Compute Units

### Why One Call Must Not Move Alone

`w` calls a rule and is called from three places, so it is memoized. `s1` and `s2` read its value, `u` only its text:

```sxir
type S = { K _ }
type U = { K string }
@start rule main = s1 / s2 / u
rule s1 S = k:w "1" => S{K: $k}
rule s2 S = k:w "2" => S{K: $k}
rule u U = k:w "3" => U{K: text($k)}
rule w = [a-z] part*
rule part = "-" [a-z]+
```

On `a-b3` a parse evaluates `w` twice today: the first evaluation is not stored, the second is, and `u` takes it. If the
call in `u` moves alone, its twin has no entry, and the body is evaluated a third time: 5 units more. A Document stores
the first evaluation, so there it is two instead of one. The move also makes `w` a rule with both forms.

The places of today have this cost already. With `rule u = -w "3"` the parse evaluates `w` three times now. The
specification accepts it, because a rule and its twin count as two rules. This record does not change those places.

### Gate

A rule **moves** if every call that uses its value today, and that a parse can reach, is either in a new place or, outside
every capture, in the body of a rule that moves; and if every rule with a twin whose value its body uses outside every
capture moves too. A call in a capture that is no new place uses the value in the twin's body too, so it keeps its callee
from moving. The entry of a start rule uses its value, so no start rule moves. The set of moving
rules is the largest one that satisfies this. The calls of any other rule in a new place keep using the value, as today.
The compiler decides it from the call graph, for each variant of the program, and no setting changes it.

*The set is unique.* Both conditions ask only that certain rules are in the set. If two sets satisfy them, so does their
union, so there is a largest one. It does not depend on the order of the rules or places. The compiler finds it by starting
with every rule that has a twin and removing rules that break a condition until none does.

*A weaker gate is not enough.* Leaving out only the places that make an unmixed rule mixed still lets the units rise: add
`/ -w "4"` to `main` above, and `w` is mixed today, but moving the call in `u` alone still adds an evaluation.

*What it costs.* On the four grammars, nothing that matters: `ws` moves in all of them, with `comment` and `gs_body` in cue
and `comment` and `block_comment` in duckdb. A script that applies the gate to the printed Core IR gives this; it only
approximates the conditions on exact matches and on recursion.

After the move no call uses the value of a moved rule: a rule that moves is reached only as its twin, and a rule that stays
keeps the form of each of its calls. So the gate makes no rule mixed. For the units there are three cases:

1. **An ordinary parse does not memoize the rule.** Every call evaluates the body, before and after. The units are equal.
   This is cel `ws` and python `ws`.
2. **The twin had no calls.** The twin takes the place of the rule, with the same calls at the same positions. The units
   are equal.
3. **The rule is memoized and its twin had calls.** The two merge. A Document's first parse and a stream store every
   evaluation, so they evaluate at most as often as before. An ordinary parse can count more. This is cue `ws` and
   `gs_body`, and duckdb `ws`. No units were measured, so how often it happens on real input is open.

### The Rise That Remains

An ordinary parse stores first evaluations only once the repeated calls of a rule exceed a sixteenth of its calls. When
two forms merge, so do their counts. With `U`, `w` and `part` from above:

```sxir
@start rule main = (-w ";")* "!" (p1 / p2)*
rule p1 U = k:w "1" => U{K: text($k)}
rule p2 U = k:w "2" => U{K: text($k)}
```

Take 160 times `a;`, then `!`, then pairs `a2`. Today the calls of `p1` and `p2` count alone. The first pair evaluates `w`
twice, and each later pair once. After the merge the 161 calls before them count too, and the first 12 pairs evaluate it
twice: 11 evaluations more. So with the gate alone, "the units rise for no grammar" is false.

The rise is not bounded by a sixteenth of the calls. That share bounds only the repeated calls counted before the rule
starts to store. A position whose first call came before the start can be called again after it, and its body is then
evaluated again. The repeated evaluations can also be the long ones. With `p1` and `p2` as above and
`rule w = "(" w ")" / "a"`, take 160 times `a;`, then `!a2`, then d times `(`, `a`, d times `)` and `2`:

| d | Units today | Units with the gate | Evaluations of `w` |
|--:|--:|--:|--:|
| 100 | 800 | 1,101 | 265 to 366 |
| 1,000 | 3,500 | 6,501 | 1,165 to 2,166 |

**Bound.** *Argument.* A merged rule is evaluated at most once more at a position without lookaheads. Each key (rule,
position, binding level, variables) that is called is evaluated at least once today. After the move only the first evaluation
at a position may leave no result, and each lookahead state stores at most one, so a key is evaluated at most twice without
lookaheads and three times with them. An evaluation costs its own terminals and calls, those of unmemoized rules included.
So a parse stays under twice its units of today, and at most three times with lookaheads. The example approaches the factor
two, so no smaller constant holds. This leaves the records of run sites and scan sites aside, which depend on the walks made
before. It is not a proof.

### The Options

| Option | Units | Cost |
|:--|:--|:--|
| **A. Move only in cases 1 and 2** | Never rise | cue and duckdb stay mixed |
| **B. Gate alone** | Can rise in case 3, within the bound above | The third goal becomes a bound and a measurement |

The choice needs a table for both, on every bundled and benchmark grammar: units, retired instructions and allocations, for
ordinary parses and for Documents.

**Rejected.** A merged twin could keep two counts, one for the moved calls and one for the others, or store every evaluation.
Neither keeps the units from rising. A merged rule is evaluated less often than its two forms were, so a rule called inside
it gets fewer repeated calls and can start to store later. In

```sxir
@start rule main = (-n ",")* "!" (-w "0" / p1 / p2)* "!" ((-n ";")* "1" / (-n ";")* "2")
rule w = "<" n ">"
rule n N = x:z "b" => N{K: text($x)}
rule z = "a"
```

on 27 times `ab,`, `!`, twice `<ab>2`, `!`, 1,000 times `ab;` and `2`, the model counts 7,185 units today, 10,186 with two
counts and 10,174 when every evaluation of `w` is stored. The gate alone gives 10,180. A lookup of the twin that also accepts
an entry of the rule is ruled out, since a rule and its twin do not share entries.

### After an Edit

A Document resumes a repetition of one character only where it builds values; without values it matches as a scan. A rule
such as cel's `ws` can today resume a long comment after an edit where only calls with a value reach it, and its twin counts
the characters again. So the units of a parse **after an edit** can rise, in all three cases, although the first parse does
not. This is accepted: the bound that the specification states for a later parse is the total of a parse from scratch, which
scans the same characters. A repetition that resumes without values would avoid it, and is possible later work.

## Conditions of the Proofs and Other Rules

| Condition | Answer |
|:--|:--|
| 1. Forms, reached, mixed and merged rules are computed after this decision, once for each program | Yes. The gate runs on each program, before any setting |
| 2. A repetition in an unread place has iterations without values | Yes: it is built without a value |
| 3. Merged rules in a Document cover every new place | The wording must name them. A merged rule there is evaluated with its value, which is left out |
| 4. The front end decides, for all backends, without a setting | Yes. `OpUnused` stays a separate setting and decides no form |
| 5. New places only with an action | Yes. Captures of twins are left out |
| 6. Covered rules and run-site conditions read the grammar as written | Yes, unchanged; the classifier's output must be the same bytes |
| 7. Texts that change with the code | parsing.md, the cost-view, errors and Document proofs, documents.md, the Core IR and bytecode specifications |
| 8, 9. Reads are static, and every reader counts | Yes ([Demand](#demand)) |
| 10. `$op`, and captures inside an operator part | Yes. Those captures have their own demand |
| 11. Nested captures | Yes. In cue's `gsl_plain`, `$hs` keeps its value |
| 12. `text` is the text of the range | Only for exact expressions: `x:(-"b" / "c")`, action values, `#missing` and `#stream` are out |
| 13. `len` counts elements | Yes, by the fixed number k |
| 14. Other reads need the value | Yes, `== nil` included |
| 15. Unread calls still run | Yes. No call is skipped |
| 16. Recognition | The rules that build values there stay those that the specification names today, from the grammar as written |
| 17. Types, checker errors and schemas | From the grammar as written. With default values the actions are gone, so those values are read and stay |
| 18. Observers | A twin's calls are reported as calls of the rule. `Memo` can differ, as above |
| 19. Documents | An entry of a twin answers no call that uses the value. A match capture holds a string node, whose range moves with edits as any node's |

One condition's example does not arise with the gate. In `rule m = y:g "?" => text($y)` and `rule k = x:g "!" => $x`,
`g` is called for its value in `k`, so it does not move, and it stays unmixed. With the gate no rule becomes mixed, in any
grammar.

## Implementation Sequence

1. The demand of captures and operator parts, and the gate, in `internal/frontend/check`; `internal/frontend/elaborate`
   builds the result. A match capture becomes a capture of a `Text` node, which every backend has.
2. Operator parts and unread captures; then match captures; then the wider projection.
3. The table of options A and B, and the choice.
4. The specification, the linear-cost and errors proofs, and the two implementation documents.

## Testing

- The two grammars above, as tests that count the units: the first fails if a call moves alone, the second pins
  the rise of option B. The nested example and the rejected options' example, with their units on every backend.
- A capture in a rule that moves, a start rule called only in new places, and mutually recursive rules: the forms reached,
  whatever the order of the rules.
- Differential tests against the reference parser and equal units on every backend, with insertion, streams and Documents
  after edits.
- For each condition, a variant that leaves it out and must fail: `$op` read under a lambda, `x:(-ws y)`, a missing token
  read by `text`, `len` of a repetition, an optional that does not match, `x:(-"b" / "c")` on `b`.
- A check on the bundled and benchmark grammars that no unit count rises, and a list of the rules that stay mixed.

## Limitations and Open Questions

1. Option A or B for case 3.
2. The units after an edit may rise, as above.
3. Whether `ws` moves in all four grammars, and how many captures of duckdb are read by `len`, are to be listed by the
   compiler; the counts above come from a script.
