# 097. Threshold Records for Leaf Rules

- **Status**: Proposed
- **Author**: @ornew
- **Date**: 2026-12-13

## Summary

A rule that calls no rule is not memoized in an ordinary parse: it is evaluated as often as it is called. The
[linear cost proof](../../../spec/proofs/linear-cost.md) bounds what such a rule costs only when it is a scan-only
rule, whose scan and run sites keep records. For every other such rule, such as the trivia rule of a language
grammar with comments, the proof assumes a bound on the evaluations from one start, and the theorem inherits the
assumption.

In this design an evaluation of such a rule that goes far stores its result, and a later call at the same start
takes it. An evaluation is **long** when a repetition of its body ends 16 or more position units past its start.
Only long evaluations store, so the stored results are few: about 0.003 to 0.006 for each byte of Go and Python
source, against 0.16 to 0.18 for memoizing these rules at every call. A stored result is a memo entry of the kind
that a Document already keeps for these rules, so every backend has the mechanism, and an evaluation is never left
from inside. The design gives the proof the property that it has for scan-only rules, removes the assumption, and
lets the classifier share calls of these rules where evaluations nest, as it shares calls of scan-only rules.

The design is feasible on every backend. It changes the compute units of a parse and the store policy of the memo,
so it is a change of the specification, with the questions under [Decisions](#decisions) for the owner.

## Motivation

### The Gap in the Proof

Let `R` be a rule that calls no rule and is not scan-only, and let `m(p)` be the number of evaluations of `R` from a
start `p`. The proof needs the sum over the starts of `m(p)` times the cost of one evaluation from `p` to be linear.
It has the sum of `m(p)` (Lemma 10) and a bound on the starts that reach one position, but not the product: the
evaluations from one start can each walk far.

The memo does not bound `m(p)`. In `e = "(" e? (ws ")")?` on `(` n times followed by n blanks, each level of the
nest is one key, evaluated once, and each calls `ws` at the same position after the level inside it ends. So `ws`
is evaluated n times from one start. With `ws = [ ]*`, a scan-only rule, the grammar is Linear because the records of
the scan site answer all but a constant number of those walks. With a `ws` that is not scan-only, the conditions
refuse to share the call where evaluations nest, and the grammar is not Linear. For the rules that are not
scan-only, `m(p)` is therefore bounded only if that refusal catches every nest, which the proof has not shown.

### The Rules Concerned

The trivia rules of the Go and Python grammars of the corpus are such rules: a repetition of blanks, comments and
line continuations, with lookaheads and predicates, and in Python a read of a variable. They are called after
recursive rules and from the `skip` of Operators Rules, so they are no bounded scans. The largest number of calls
of one of them at one position, measured on the two grammars, is 19 for Go and 24 for Python.

### Memoizing Them at Every Call

Memoizing these rules as any other rule closes the gap: the calls of `R` at a position are the same with and without
the memo, since `R` calls nothing, so the memo answers all but a constant number of them. Measured on the two grammars, it
costs about one more lookup for every five calls and 0.16 to 0.18 entries for each byte of input. Nearly all of
those entries hold a walk of one or two characters, which costs less to evaluate again than to store and find.

## Goals

- For every rule that calls no rule, all but a constant number of the evaluations from one start cost at most a
  constant, in every parse that the classes cover.
- Entries and lookups only where an evaluation went far.
- The same results, errors and expectations as without the records, and compute units that are exact and the same
  on every backend.
- One mechanism on every backend, built from the memo that the backends have.

## Non-Goals

- Records for rules that call a rule. The memo covers them.
- Records in a parse with missing-token insertion, which is outside the classes.
- A change to scan sites, run sites or skip runs.

## Design

### Recorded Leaf Rules

A **recorded leaf rule** is a rule that calls no rule, is not a scan-only rule, has no `#stream` in its body, and
whose body has a repetition without an upper bound, a `#recover` or is an Operators Rule. A leaf rule without these
costs at most a constant of the grammar for each evaluation and needs no record. A scan-only rule keeps the records
of its sites and needs none either.

The definition reads the grammar as written and uses no result of the classifier, so every backend and every
generator finds the same rules. A recorded leaf rule stays one of the rules that an ordinary parse does not
memoize: the definitions that read that property (the value-free twin, the text capture, the skip of an alternative
through leading trivia) are unchanged.

### Long Evaluations

An evaluation of a recorded leaf rule from a start `s` is **long** when one of these ends at `s + T` or later, with
`T = 16` position units:

- the last iteration of a repetition without an upper bound of its body, at any depth, inside a lookahead and inside
  an alternative that later fails included, whether or not the repetition then succeeds;
- the skip of a `#recover`;
- an operand or the application of an operator part, in an Operators Rule.

An evaluation that is not long costs at most a constant of the grammar and of `T`. Each of its repetitions without
an upper bound starts at `s` or later and ends before `s + T`, so it has fewer than `T` iterations that consume
input; the repetitions of one evaluation that start inside one iteration of another number at most a constant of
the body; and outside those constructs a body without calls advances a bounded number of units.

A backend finds whether an evaluation is long with one comparison where a repetition, a skip or an application ends,
in the bodies of recorded leaf rules only. It needs neither the examined range nor the compute units, which an
ordinary parse does not always keep.

`T = 16` is the constant of scan sites, so a grammar has one threshold. A walk shorter than 16 units costs about
what a store and a lookup cost, and the estimate below shows that raising `T` to 32 or 64 saves little, because the
long walks of source text are comments and deep indentation, which are far longer than 16. The proof holds for any
constant.

### Store and Lookup

A recorded leaf rule is memoized with the **threshold policy**:

- An evaluation stores its result when it ends, success or failure, exactly when it is long. The count of repeated
  calls, which defers the first store of a memoized rule, does not apply.
- A call looks up the entry of its key and takes it if there is one. A call that takes an entry evaluates nothing.
- The key is the key of the memo: the rule or its value-free twin, the start, the binding level, the values of the
  variables that the rule reads, and whether the call is inside a lookahead or the `skip` of an Operators Rule. A
  result computed outside them answers every call and one computed inside them only the calls inside them, and a
  store keeps one entry for both as the memo does.

So the entry, the lookup and the store are those of [Evaluations of Rules](../../../spec/runtime/parsing.md#evaluations-of-rules), with
another rule for which evaluations store. An entry holds what a memo entry holds: the outcome, the end, the value,
the expectations with the farthest position that the evaluation recorded, and the recovered errors as one entry. A
call that takes it leaves what the evaluation would leave, as for any memo answer, so a parse with threshold
records gives the result of a parse without them, with the same errors and expectations.

An evaluation that crosses `T` is not changed by storing: it runs to its end as without records, and the store
copies its result. No evaluation is left from inside. A lookup at the start is enough for the bound, since after
the first long evaluation from a start, in each of the two lookahead states and for each variant, every call there
takes the entry.

### The Start Filter

The memo is observable only through the compute units and through a Document, so a backend is free in how it
avoids lookups that cannot hit. An entry of a recorded leaf rule exists only at a start from which an evaluation was
long. A backend can keep, for the recorded leaf rules together, one bit for each position unit that tells whether
such an entry exists at that start, allocated when the first entry is stored, and look up the memo only where the
bit is set. A call then costs one test of a bit where no evaluation was long, and the bits take an eighth of a byte
for each unit of input in a parse that stores at least one entry. The filter is guidance. A backend that looks up at
every call gives the same parse.

### Compute Units

The units stay exact and the same on every backend, because which evaluations are long and which starts hold an
entry depend only on the grammar and the input.

- A call of a recorded leaf rule counts 1, as every call does.
- A call that takes an entry counts nothing of the body.
- The key of a recorded leaf rule that reads variables counts, by the rule for memo keys, at each call at a start
  where an entry of the rule exists, whatever its variables, and at each evaluation that stores. It counts nothing
  at the other calls, so the calls of a short trivia rule cost what they cost today (Decision 2).
- Storing takes the recovered errors of the evaluation as one entry and counts them as a memo store does.

The total of a parse is at most its total without the records.

### Memory

An entry is a memo entry and is counted as one. The bits of the start filter are storage of the parse and count as
such.

### Kinds of Parse

- **Lookahead.** The state is part of the key, as above. The expectations that a lookahead silences are in the
  entry and are silenced when a call inside a lookahead takes it, as for the memo.
- **Left recursion.** A recorded leaf rule calls no rule, so it is on no cycle, and a call of it is in no context of
  growths: the memo answers and stores it at the position of a growth as anywhere else. Each step of a growth that
  evaluates the rule there takes the entry after the first.
- **Operators Rules.** A call from a `skip` is inside the `skip`, which is part of the key. The carry is unchanged:
  it shares the `skip` inside one evaluation, and the entry shares it across calls.
- **Streams.** A stream stores as an ordinary parse does under this policy, and drops the entries before the input
  that it commits, with the rest of its memo.
- **Reader input.** The entries before the input that the parse drops are dropped, as the records of scan sites are.
- **Documents.** A Document memoizes the transient rules that carry a memo at every call, and that is unchanged.
  The transient rules that a Document does not memoize follow the threshold policy in a Document too, with entries
  that the Document keeps and edits as its other entries (Decision 3).
- **Missing-token insertion.** A parse that inserts missing tokens keeps no threshold records, as it keeps no
  records of scan sites.

### Feasibility

Every backend already memoizes these rules in a Document parse, so each has the key, the entry, the lookup and the
store for a rule that calls no rule. The design adds three things to each.

| Backend | The test for long | The store | The lookup |
|:--|:--|:--|:--|
| Bytecode VM and closure backend | A comparison where the repetition, skip or application ends, in the code of recorded leaf rules | At the return of the rule, by the store that a Document uses | At the call, after the start filter |
| Generated Go | The same comparison in the function of the rule, kept in a local | At the returns of the function | At the call site or the entry of the function |
| Generated TypeScript | As Go | As Go | As Go |

No backend needs to leave an evaluation from inside, so nothing new is asked of the frames of the VMs or of the
functions of the generated parsers. The reference build of the engine, which runs without the optimizations, keeps
the policy, because the policy decides the compute units.

The design is feasible. What is not known is its time: the comparison, the test of a bit at each call of a recorded
leaf rule and the stores of the long evaluations are small against the lookups that they replace, but none is
measured.

### The Classifier

With the records, evaluating a call of a recorded leaf rule again at a position costs at most a constant after a
constant number of evaluations, which is what the conditions ask of a scan-only rule. So the two places of
[Conditions for Linear Cost](../../../spec/runtime/parsing.md#conditions-for-linear-cost) that except a scan-only rule can except a recorded
leaf rule that reads no variable as well:

- a call of a rule that is not memoized at the call and contains a scanning source is shared, where the continuation
  reaches it after the end of a rule body, in what follows a call that nests at one end, or after an operand of an
  Operators Rule that nests, when the rule is scan-only or a recorded leaf rule that reads no variable;
- such a call is cheap in the strict conditions under the same exception.

A rule that reads variables stays outside the exception, as a call of it is not shared today.

The test cases are eight families with `ws = ([ ]+ / "#" [a-z]*)*`, a recorded leaf rule, each of which makes the
calls of `ws` at one position grow with the input. The classifier rejects all eight today.

| Family | Grammar | Today | With the change |
|:--|:--|:--|:--|
| 1 | `e = "(" e? (ws ")")?` | Degree 2 | As with `ws = [ ]*` |
| 2 | `e = "(" (e ws "x" / e) / "."` | Unknown | As with `ws = [ ]*` |
| 3 | `e = "(" f / "x"`, `f = e g`, `g = (ws ")")?` | Degree 2 | As with `ws = [ ]*` |
| 8 | An Operators Rule `x` with `skip ws`, the operands `"(" x?` and `"a"` and an infix `"+"` | Unknown | As with `ws = [ ]*` |
| 4 | `main = (A / "(")* $$`, `A = "(" X ws "x"`, `X = "(" X / ""` | Degree 2 | Unchanged |
| 5 | `main = (&(X ws "x") .)* $$`, `X = "a" X / ""` | Degree 2 | Unchanged |
| 6 | `E = E A T ws "x" / E A / "a"`, `A = "a"`, `T = "a" T / ""` | Unknown | Unchanged |
| 7 | `E = !(X ws "x") E "a" / "a"`, `X = "a" X / ""` | Unknown | Unchanged |

Families 1, 2, 3 and 8 are rejected only because the call of `ws` is not shared in a nest, so the change gives each
the class that it has with a scan-only `ws`, which is the oracle of the test. Families 4 to 7 fail for an overlap of
first characters that does not involve the call of `ws`, and stay rejected.

The classifier change is separate from the records: the records alone close the gap of the proof for the grammars
that the classifier accepts today (Decision 4).

## Proof

The proof gains a property beside (R4) of its Setting, and no other lemma changes its form.

**(R4′)** For every recorded leaf rule and every start, all the evaluations of its calls there but a constant number
cost at most a constant each, and each call that takes an entry costs a constant and the size of its key.

It follows from the policy. From one start and one combination of the values of the variables, at most one
evaluation in each lookahead state and of each variant is long without finding an entry, four in all; every later
call there takes the entry. An evaluation that is not long costs at most the constant of
[Long Evaluations](#long-evaluations).

The bound on `m(p)` is then not needed. The calls of a recorded leaf rule at a position are the same with and
without the records, because the rule calls nothing and an entry answers as the evaluation would, so Lemma 10 still
bounds their number. With `w(p)` the cost of one evaluation from `p`, `C` the constant of an evaluation that is not
long and `K` the combinations of values at one position, the cost of all the evaluations and calls of the rule is
at most

- four times `K` times the sum of `w(p)` over the starts, which the bound on the starts that reach one position
  makes linear, and
- `C` plus the size of a key for each call, which Lemma 10 makes linear.

This closes the first two open parts of step 1 of the proof, the count of the runs and of the links at one start,
for every rule that calls no rule. With the classifier change, the claim of the proof on calls of scan-only rules in
a nest is read with (R4′) for the recorded leaf rules. The conformance of each backend to the policy is shown as for
the memo: by tests that hold the evaluations of a recorded leaf rule to what the policy leaves, each with a mutant
that it must fail.

Not closed by this record: the third open part of step 1 and the other open steps, which do not concern these rules.

## Estimate

The estimate is static. It counts, in source text, the maximal runs that a trivia rule matches and the share of
them that are 16 units or longer, which is the number of starts that can hold an entry. The text is 3.57 MB of the
Go standard library (five packages, 245 files) and 1.22 MB of the Python standard library (59 files); the runs are
found by patterns that approximate the trivia rules of the two grammars. No parser was run.

| Text | Trivia rule | Runs per byte | Runs of 16 or more | Of 32 or more | Of 64 or more |
|:--|:--|--:|--:|--:|--:|
| Go | Blanks, newlines and comments | 0.085 | 0.0026 | 0.0021 | 0.0013 |
| Go | Blanks and comments on one line | 0.089 | 0.0056 | 0.0047 | 0.0020 |
| Python | Blanks | 0.097 | 0.0037 | 0.0002 | 0 |
| Python | Blanks, newlines and comments | 0.080 | 0.0043 | 0.0014 | 0.0008 |

An entry exists for each long start, state and variant that the parse evaluates, so the entries are at most a small
multiple of the fourth column: about 0.003 to 0.006 for each byte, against 0.16 to 0.18 for memoizing at every call,
some thirty to sixty times fewer. Lookups of the memo happen only at those starts. Every other call of a recorded
leaf rule pays the test of the filter. The figures of a landing come from the engine's own counts on the corpus.

## Alternatives Considered

- **Memoize these rules at every call.** It closes the same gap and is simpler to state. It stores and looks up the
  walks of one or two characters that make up nearly all calls. It is the fallback if the timed runs show that the
  threshold policy costs more than it saves.
- **Look up after `T` units, inside the evaluation.** A scan site does this within one repetition. For a whole rule
  body it means leaving an evaluation from inside, with the captures, bindings and expectations made so far, on
  every backend. The lookup at the start gives the same bound without it.
- **A threshold on the examined range or on the compute units.** Both measure the work more directly. An ordinary
  parse keeps neither on every backend, and the units are not counted without limit controls.
- **A wider scan-only class.** Letting the element of a run site hold a repetition would cover some trivia rules,
  but not those with lookaheads, predicates or variables, which the corpus grammars have.
- **Keep the assumption.** The class Linear would then promise its bound only under a count that no test or proof
  establishes.

## Testing

- Conformance tests of the policy on each backend, in ordinary parses, streams and Documents: the evaluations of a
  recorded leaf rule at each start equal those that the policy leaves, with a mutant of the test for long and one of
  the store.
- Equality of results, errors, expectations and compute units across the backends on the corpus and on the eight
  families above, at inputs around the threshold (15, 16 and 17 units).
- The classifier cases of the table, each compared with its scan-only form.
- A scaling test of family 1 with the non-scan-only `ws`: the evaluations of `ws` that are not answered stay
  constant for each start as the input doubles.

## Implementation Sequence

1. Specification: the policy in Evaluations of Rules, the units, Documents, streams, and (R4′) in the proof.
2. Engine: the test for long, the store and the lookup in the bytecode and closure backends, with the start filter.
3. Generated Go and TypeScript, with their conformance tests.
4. Measurement of entries, lookups and time against the base and against memoizing at every call.
5. The classifier change and its cases, if Decision 4 takes it.

## Decisions

Open for the owner. Each has a recommendation.

### 1. The Threshold

`T = 16`, the constant of scan sites. Alternatives: 32 or 64, which save at most a third of the entries on the
estimate and leave walks of up to 63 units repeated. **Recommended: 16.**

### 2. The Units of the Key

For a recorded leaf rule that reads variables, the key counts (a) at each call at a start where an entry of the rule
exists and at each store, or (b) at every call, as for a rule that an ordinary parse memoizes. Under (b) every call
of the Python trivia rule counts one more unit. **Recommended: (a).** It is exact on every backend, and it charges
the key where a backend compares it.

### 3. Documents

The transient rules that a Document does not memoize follow (a) the threshold policy in a Document as well, or (b)
no policy, as today. Under (b) a Document parse keeps the unbounded count for those rules. **Recommended: (a).**

### 4. The Classifier Change

Take the change of [The Classifier](#the-classifier) (a) with the records, or (b) after the records have landed and
the proof text is revised. **Recommended: (b).** The records are needed for the grammars accepted today; the wider
class is a gain that can wait for the reading of the nest claims with (R4′).

### 5. Control

The policy decides compute units, so it is part of the language and is no optimization setting: it is on in every
build, the reference build included. The start filter is an implementation choice under it.
**Recommended: as stated.**

## Limitations and Open Questions

- Time is not measured. The estimate of entries is static and uses approximations of the trivia rules.
- The bound uses the sum of the costs of one evaluation from each start, which the proof takes from its bound on the
  starts that reach one position. With the classifier change, that bound has to be read again for the nests that the
  change admits, as it was for scan-only rules.
- A recorded leaf rule that reads variables keeps one entry for each combination of values at a start. The class
  Linear Given an Environment Bound already counts that factor.
- The definition of a long evaluation counts a repetition by where it ends. An evaluation whose lookahead examines
  far through literals alone is not long, and it costs a constant.
