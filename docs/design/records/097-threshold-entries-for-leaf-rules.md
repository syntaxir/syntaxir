# 097. Threshold Entries for Leaf Rules

- **Status**: Accepted
- **Author**: @ornew
- **Date**: 2026-12-13

## Summary

A rule that calls no rule is not memoized in an ordinary parse: it is evaluated as often as it is called. The
[linear cost proof](../../../spec/proofs/linear-cost.md) bounds what such a rule costs only when it is a scan-only
rule, whose scan and run sites keep records. For every other such rule, such as the trivia rule of a language
grammar with comments, the proof assumes a bound on the evaluations from one start, and the theorem inherits the
assumption.

This record adds the **threshold policy**. An evaluation of such a rule that goes far stores its result as a **threshold
entry**, and a later call at the same start takes it. An evaluation is **long** when a repetition of its body ends 16 or
more position units past its start. Only long evaluations store, so the entries are few: by a static estimate about
0.003 to 0.006 for each byte of Go and Python source, against 0.16 to 0.18 for memoizing these rules at every call. A
threshold entry is a memo entry, the lookup is made at the start of a call, and no evaluation is left from inside.
Outside a Document, the policy gives the proof, for these rules, the property that it has for scan-only rules, and
removes the assumption. It also lets the classifier share calls of these rules where evaluations nest.

The policy is feasible on every backend. The engine has the entry, the lookup and the store, which it uses for these
rules in a Document. The generated parsers emit memo code only for the rules that an ordinary parse memoizes, so
they gain new code for these rules. The time is not measured. The policy changes the compute units and the `Memory`
count of a parse, so it is a change of the specification; [Decisions](#decisions) settles its open questions.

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

Memoizing these rules as any other rule closes the gap: the calls of `R` at a position are the same with and without the
memo, since `R` calls nothing, so the memo answers all but a constant number of them. Measured on the two grammars, it
costs about one more lookup for every five calls and 0.16 to 0.18 entries for each byte of input. Nearly all of those
entries hold a walk of one or two characters. To evaluate such a walk once more costs less than to store its entry and
find it once, and each entry takes memory ([The Value of `T`](#the-value-of-t)).

## Goals

- For every rule that calls no rule, all but a constant number of the evaluations from one start cost at most a
  constant times `L + 1`, in every parse that the classes cover. `L` is the largest size of a variable's value, as in
  [Classification](../../../spec/runtime/parsing.md#classification); it is 0 when no variable holds a string.
- Entries and lookups only where an evaluation went far.
- The same value, positions, errors and expectations as without the entries.
- Compute units that are exact and the same on every backend and at every optimization setting, and a `Memory`
  count that is exact and, within one backend, the same at every optimization setting.

## Non-Goals

- Entries for rules that call a rule. The memo covers them.
- Entries in a parse with missing-token insertion, which is outside the classes.
- A change to the rules of scan sites, run sites or skip runs. Their rules stay, but the walks of the sites inside
  a threshold rule change: a call that takes a threshold entry makes no walk, so the sites of such a rule make fewer
  walks and fewer records, and the units that their walks count change with that
  ([Compute Units](#compute-units)).
- A change to Documents, which memoize these rules at every call.

## Design

### Threshold Rules

A **threshold rule** is a rule that calls no rule, is not a scan-only rule, has no `#stream` in its body, and whose body
has a repetition without an upper bound, a `#recover` or is an Operators Rule. A value-free twin of a threshold rule is
a threshold rule of its own. A leaf rule without these constructs costs at most a constant of the grammar times `L + 1`
for each evaluation and needs no entry. A scan-only rule keeps the records of its sites and needs none either.

The definition reads the grammar as written and uses no result of the classifier, so every backend and every
generator finds the same rules. `w = ("  " @error("pair"))*` is a threshold rule: its repetition repeats two
characters under an attribute, so it is neither a scan site nor a run site, and no record covers it.

(Amended 2026-12-28: a rule whose repetitions are all scan sites and run sites is covered by records also when one
of them holds another, and also with a minimum above 0 where its walks build no list. Such a rule is no threshold
rule. The exceptions for scan-only rules and for `#stream` no longer hold. See
[Amendment: Rules Covered by Records](#amendment-rules-covered-by-records).)

### Long Evaluations

An evaluation of a threshold rule from a start `s` is **long** when one of these ends at `s + T` or later, with
`T = 16` position units:

- a repetition without an upper bound of its body that consumed input, at any depth, inside a lookahead and inside
  an alternative that later fails included, whether or not the repetition then succeeds;
- the skip of a `#recover` that consumed input: one that matches without consuming any recovers nothing and does not
  make the evaluation long;
- an operand or the application of an operator part, in an Operators Rule. A part is applied when it has matched and
  before its right operand is parsed, so its application counts whether or not that operand then succeeds.

A repetition consumed input when it ends after the position where it began. The test reads these two positions
and the start of the evaluation, and nothing else. It does not read the number of iterations: the records of skip
runs and run sites keep a failed iteration and an empty one alike, so a parse that resumes a repetition from a
record cannot tell whether an iteration at its end was empty, and a test on the last iteration would make the
entries, and with them the compute units, depend on whether a record answered. A repetition whose iterations were
all empty, or that matched none, does not make an evaluation long wherever it stands; it costs a constant.

An evaluation that is not long costs at most a constant of the grammar and of `T`, times `L + 1`. Each of its
repetitions without an upper bound that consumed input ends before `s + T`, so it has fewer than `T` iterations that
consume input; the repetitions of one evaluation that start inside one iteration of another number at most a constant
of the body; and outside those constructs a body without calls takes a bounded number of steps. A step that reads the
value of a string variable can copy or compare all of it, which costs up to `L`, and every other step costs a
constant. The test does not see this cost, since it reads only where repetitions, skips and applications end, and it
need not: the bound of the class Linear Given an Environment Bound has the factor `L + 1` for each evaluation, and in
the class Linear the string values that a rule reads are bounded by the grammar.

A backend finds whether an evaluation is long with one comparison where a repetition, a skip or an application ends,
in the bodies of threshold rules only. It needs neither the examined range nor the compute units, which an ordinary
parse does not keep on every backend.

`T` is in position units, bytes or code points as the parse counts positions, because the test compares two positions.
The `T` of scan sites is 16 characters, counted by the walk as it matches them; counting characters between two
positions of a parse whose unit is the byte would need a pass over the input. The two thresholds have the same number
and different units, and they are two constants of the specification. [The Value of `T`](#the-value-of-t) says what
depends on the number.

### The Value of `T`

The linear bound holds for every fixed `T`, 1 included, which stores every evaluation with a repetition that consumed
input. It needs a `T` that does not grow with the input. `T` enters only the constant of an evaluation that is not
long, the `C` of [Proof](#proof), which depends on the grammar and on `T` alone. Each of its repetitions without an
upper bound makes fewer than `T + 2` iterations, so the matching takes at most a constant of the grammar times
`(T + 2)^d` steps, where `d` is the depth at which the repetitions of the body nest, lookaheads included and an
Operators Rule counted as one level. An action adds the cost of its operations on what the evaluation matched. That is
bounded too, but not by this power: a fold that doubles its accumulator is exponential in `T`. The bound has `C` times
`L + 1` for each call of a threshold rule. The other part of the bound, the first evaluation from each start, does not
depend on `T`. So no part of the guarantee selects 16.

What `T` balances is the cost of an entry against the cost of evaluating again:

- *A larger `T`* makes the worst case dearer: every further call at a start evaluates again what lies below `T`, at a
  cost of up to `C`.
- *A smaller `T`* stores more entries. Each one costs a store, whether or not a call comes back for it, and about 44
  bytes: a cell of 24 and 20 for its slot and its place in the map. Evaluations that follow each other and each match
  `T` units or more therefore take at most `44 / T` bytes for each unit of input, 2.75 at 16, for each combination of
  variables and states at a start.

The costs of one call, in instructions, for three synthetic threshold rules, `("  " @error("b"))*`, a trivia rule of
blanks and comments with an attribute, and `("a" / "-")+` with its list. Ten alternatives of one rule call them at one
start:

| Backend | Store | Take an entry | Evaluate 2 units | 8 units | 14 units |
|:--|--:|--:|--:|--:|--:|
| Generated Go | 1,330 | 650 | 1,050 to 1,520 | 1,650 to 3,160 | 2,240 to 4,780 |
| Closure engine | 1,250 | 1,030 | 2,160 to 3,450 | 3,540 to 7,480 | 4,910 to 11,500 |

Taking an entry costs less than evaluating again at every length in the table, so the time of repeated calls alone asks
for no threshold. The store does: where no call comes back it is lost. The table gives a general reason for a range:

- *From below.* From about 5 units on in generated Go, and from the shortest walks on in the closure engine, the store
  costs no more than the evaluation before it, so an entry that no call takes at most doubles the cost of its
  evaluation. One call that comes back pays for the store from 4 to 11 units on in generated Go, and from 3 or fewer in
  the engine.
- *From above.* Just below 16 units a further call costs 3 to 7 times what taking an entry costs in generated Go and 5
  to 11 times in the engine. The factor grows nearly in proportion to `T`: in generated Go a further call costs 11 to 28
  times as much at 64 units.

Above the lower end no cost names a value, only a price of entries against repeated work, and **16 is a choice**. It was
taken over from scan sites, so that the language has one number. Their `T` of 16 characters was a choice too: [log
134](../../optimizations/logs/134-records-of-single-character-scans.md) records no comparison with other values. It was
not fitted to a grammar: no parser was run for it, and the [Estimate](#estimate) of the runs in Go and Python source
came with the proposal as a check on the number of entries.

The corpus does not single it out either. Of eight corpus grammars, Go, Python, YAML, DuckDB, TypeScript, Minilang, CEL
and CUE, only the parse of Go source changes its units with `T`. On three files of the Go standard library
(`net/http/server.go`, `go/parser/parser.go`, `go/types/expr.go`), against `T = 16`:

| `T` | Instructions, generated Go | Instructions, closure engine | Least `Memory`, generated Go |
|:--|--:|--:|--:|
| 1, every evaluation that consumed input | -2.5% to -2.1% | -4.2% to -3.5% | +1.7% to +3.9% |
| 2 | 0.0% to +0.3% | -0.1% to +0.1% | -0.8% to +2.0% |
| 4 | 0.0% to +0.1% | -0.1% to 0.0% | -0.1% to 0.0% |
| 8 | -0.1% to 0.0% | 0.0% | 0.0% |
| 32 | +0.1% to +0.3% | 0.0% to +0.4% | 0.0% to +0.2% |
| 64 | +0.2% to +0.8% | +0.2% to +0.9% | +0.1% to +1.2% |

So from 2 to 32 the value hardly matters there. Storing the runs of one unit too, the single blanks, executes 2% to 4%
fewer instructions on Go source than `T = 16` and takes up to 4% more memory: in that grammar enough calls come back to
one blank to pay for its entry. Where they do not, each such entry is lost, so the threshold is kept. These counts are
instructions and not times.

### The Threshold Policy

A parse that is not a Document parse and inserts no missing token keeps threshold entries:

- **Store.** An evaluation of a threshold rule stores its result when it ends, success or failure, exactly when it
  is long. The count of repeated calls, which defers the first store of a rule that an ordinary parse memoizes, does
  not apply.
- **Lookup.** A call of a threshold rule at a start that the start table marks (below) looks up the entry of its
  key and takes it if there is one. A call that takes an entry evaluates nothing.
- **Key.** The key is that of the memo: the rule or its twin, the start, the binding level, the values of the
  variables that the rule reads, and whether the call is inside a lookahead or the `skip` of an Operators Rule. A
  result computed outside them answers every call and one computed inside them only the calls inside them, and a
  store keeps one entry for both, as the memo does. A threshold rule that is an Operators Rule has one entry for
  each binding level at which it is called.
- **Entry.** A threshold entry holds what a memo entry holds: the outcome, the end, the value, the expectations
  with the farthest position that the evaluation recorded, and the recovered errors as one entry of the sequence.

A call that takes an entry leaves what the evaluation would leave, as for any memo answer. So a parse with the
policy gives the value, the positions, the recovered errors, the syntax error and the expectations of a parse
without it. As for the memo, one thing can differ: a call that an entry answers does not nest, so a parse that
comes close to the nesting limit of [Limits](../../../spec/runtime/parsing.md#limits) inside a threshold rule that
is an Operators Rule, whose levels nest, can succeed with the policy where it would fail without. The policy is part
of the language, so every backend agrees on which.

An evaluation that crosses `T` is not changed by storing: it runs to its end as without entries, and the store
copies its result. No evaluation is left from inside. A lookup at the start is enough for the bound, since after
the first long evaluation from a start, in each of the two states and for each variant and binding level, every
call there takes the entry.

A call of a threshold rule saves, at its start, the state of the expectations, the farthest position and the index
of the recovered errors, so that a long evaluation can store what it recorded apart from what the caller recorded
before it. It saves them at every call, since a call does not know whether its evaluation will be long. The setting
`plain-calls` ([M050](../../optimizations/mechanisms/M050-plain-rule-calls.md)) lets a call of an unmemoized rule
run in its caller's frame without that isolation. A threshold rule is not eligible: its calls isolate whatever the
setting says, and the policy, its entries and its units are the same with `plain-calls` on and off.

### The Start Table

The **start table** is one bit for each unit of the input, shared by the threshold rules of the parse. A
store of a threshold entry at a start sets the bit of that start. A call looks up only where the bit is set.

The unit of the table is the unit by which the backend addresses its input: the position unit in the engine and in
the parsers generated as TypeScript, and the byte of the UTF-8 input in the parsers generated as Go, which address
the input by byte offsets whatever the position unit. The marked starts, the lookups, the entries and the compute
units are the same on every backend; only the bytes that `Memory` counts for the table follow the backend's unit,
as its other counts do. Where this section says position units of the table, read the backend's unit. A backend
that addresses by offsets finds whether an evaluation is long exactly: a distance below `T` offsets is below `T`
position units, a distance of four times `T` bytes or more is `T` code points or more, and between the two it
counts the position units of fewer than `4T` bytes.

The table is normative, because it is storage that the `Memory` count includes. Counts depend on the backend, but
within one backend they do not depend on the optimization settings
([record 080](080-optimization-management.md)), and the marked starts decide the compute units of keys, which are the
same everywhere. A filter that a backend or a setting chose would break both. So every backend keeps the table, and
no setting removes it.

A parse that knows the length of its input takes the table into use at its first store of a threshold entry, at one
byte for each eight position units of the input, rounded up. A parse that stores no entry has no table. A stream
and a parse from a reader do not know the length at the first store. There the table covers the input that the
parse holds: from the first store on, it has one byte for each eight position units from the first unit that the
parse holds to the last that it has read, rounded up. It grows when the parse reads input, by exactly the bytes
that the units read add, and the bytes before the input that the parse drops are returned with that input. `Memory`
counts those bytes as it counts the input that a reader parse holds, with no capacity beyond them, so the count is
exact for a given artifact, input and options.

A reader parse that drops its input below a commit point can still call a rule below it, at the start of a choice
whose later alternatives fail at their first terminal. The anchor that keeps the input of such a start keeps its bit
of the table too, and a store at that start sets it there. Without it, a call of a threshold rule that reads
variables would count its key in a parse that keeps its input and not in the one that dropped it.

An **entry exists** at a start for a call when the memo of the parse holds a threshold entry of the rule at that
start which the parse has not dropped. A stream drops the entries before the input that it commits, with the rest
of its memo, where the parse makes no later call. Documents keep no threshold entries, so an entry that lags behind
edits does not arise.

A parse that has its whole input takes the words of the table at once, at its first store. A table that grew with
the positions marked would be copied again and again in a parse that stores along its input.

### The Storage of the Entries

A memo holds its entries in chains by position, and a memo that the rules memoized at every call fill has a slot
for each position of the input. A grammar whose only entries are threshold entries stores at few positions: a
slot for every position would cost eight bytes for each unit of the input in a parse that stores a handful of
entries, where the parse without the policy allocated no memo at all.

So a memo is **kept by entry** while it holds threshold entries only: it holds one slot for each position with an
entry, and a map from the position to the slot. The first store of a rule
memoized at every call makes the memo **dense**: every position gets its slot, the chains move there, and the slots by
entry are dropped with their map. That holds also for a store at a marked start. The mark tells that the start has a
threshold entry, not that the store is one: a rule memoized at every call can begin with a call of a threshold rule, so
both store at one start. A memo with slots by position takes every threshold entry there, and it never returns to the
other form, except that a stream whose prune leaves it without slots starts again.

The slots by entry are a part of their own beside the slots by position, and one of the two is empty. A lookup and a
store go by position first. Only one that finds no slot there asks for the other part: a lookup, which finds nothing
in most cases, and a store, which has to make a slot anyway. The slots by position know nothing of the other part, and
what the memo keeps of a position beside its slot, the hash index of a long chain, is found by the position in both
forms, so it stays where it is when the memo becomes dense.

`Memory` counts the slots by their number, with the position that each keeps, and the map by its keys and values: twenty
bytes for each position with an entry in the engine and in the parsers generated as Go. The parsers generated as
TypeScript count the map as their other maps. A memo that becomes dense, and a prune, return those bytes in the same
step.

A prune of a stream costs in proportion to the input committed since the last one and to the entries that it drops, and
never to those that stay. A lookahead can read far ahead of the first element, and then its entries outlast many prunes:
a walk over them at each would take quadratic time. So the slots by entry and the hash indexes of the long chains keep
their positions as they are in the input, with the floor of the memo beside them, and a prune moves none. It looks at
the positions that it discards one by one, or at everything the map holds if that is less. A Go map keeps the room of
the most entries that it held, so a prune goes on with a new map if the room is more than 1,024 entries and more than
four times what the map held. The entries that it copies are then under a third of those dropped since the map had that
many, which pay for them. The prunes of a stream therefore take work in proportion to its input and its stores.

The form changes no lookup, no entry and no unit. A Document and a parse that inserts missing tokens store no threshold
entry, so their memos have slots by position from their first store.

### Compute Units

The units are exact and the same on every backend and setting, because which evaluations are long and which starts
are marked depend only on the grammar, its options and the input.

- A call of a threshold rule counts 1, as every call does.
- A call that takes an entry counts nothing of the body.
- The key of a threshold rule that reads variables counts, by the rule for memo keys, at each call at a marked
  start and at each evaluation that stores. It counts nothing at the other calls, so the calls of a short trivia
  rule count what they count today (Decision 2).
- A store takes the recovered errors of the evaluation as one entry and counts one unit for each entry taken, as a
  memo store does.

The total of a parse with the policy can be below or above its total without. It is below by the events of the
bodies that entries answer. It is above by at most the keys counted at stores and at calls at marked starts and the
entries of recovered errors taken at stores; for a rule that reads no variable and recovers no error that is
nothing. The scan sites and run sites inside a threshold rule count their walks by their own state, which the
answered calls change: a site that would have been walked several times from a start is walked once and then
answered by the entry of its rule. Their units follow from the walks that the parse makes under the policy.

### Readings of "Memoized"

A threshold rule stays one of the rules that an ordinary parse does not memoize, the first exception of
[Evaluations of Rules](../../../spec/runtime/parsing.md#evaluations-of-rules). The specification and the proofs read
that property in several places. Each is read as follows.

| Place | Reading for a threshold rule |
|:--|:--|
| The value-free twin and the text capture | Unchanged: the rule is not memoized in an ordinary parse. A text capture still evaluates the twin, which is a threshold rule. |
| The key of a call "of a rule that an ordinary parse memoizes, whether or not the call looks it up" | Does not apply. The key counts as [Compute Units](#compute-units) states. |
| The skip of an alternative by the next character, which counts the calls on the way and the keys of the memoized ones | A threshold rule on the way is passed as an unmemoized rule where its start is not marked. At a marked start the skip counts the key of a threshold rule that reads variables, as the evaluation would; no entry can answer the call and nothing is stored, because the evaluation that a skip stands for consumes no input and enters no repetition, so it is never long. |
| The skip through leading trivia | No threshold rule is on the way: every rule on the way but the last calls a rule, and the last is a scan rule, which is scan-only. |
| The constant skip of record 095 | A summary that calls a threshold rule that reads variables is not a constant skip, since the key counts at marked starts only. A threshold rule that reads no variable leaves the summary constant. |
| Leaf reuse of record 095 | A threshold rule is not a leaf of that record, so no slot answers it: a reuse would leave out the entry that the evaluation stores, and the units would depend on the setting. This is a requirement on record 095: its definition of a leaf excludes threshold rules. |
| Lemma 10 of the linear cost proof, the rules that are not memoized | A threshold rule is among them. Each call evaluates the body at most once, and an entry answers some calls instead, so the count of the lemma holds. |
| "Not memoized at the call" in the conditions | A threshold rule is not memoized at the call. The exceptions of [The Classifier](#the-classifier) name it. |
| Counted rules and condition 3 | Unchanged: the rule is not memoized. |

### Kinds of Parse

- **Lookahead.** The state is part of the key. The expectations that a lookahead silences are in the entry and are
  silenced when a call inside a lookahead takes it, as for the memo.
- **Left recursion.** A threshold rule calls no rule, so it is on no cycle, and a call of it is in no context of
  growths: the policy answers and stores it at the position of a growth as anywhere else. Each step of a growth
  that calls the rule there takes the entry after the first.
- **Operators Rules.** A call from a `skip` is inside the `skip`, which is part of the key. The carry is unchanged:
  it shares the `skip` inside one evaluation, and the entry shares it across calls.
- **Streams and reader input.** As [The Start Table](#the-start-table) states. The start rule of a stream, where it
  is a threshold rule, keeps no entry of its top call, which is made once and whose `#stream` repetition delivers
  its elements.
- **Guards.** A parser that skips an alternative on its guard counts the units of the evaluation. An evaluation
  that a guard skips fails at its first terminal, so a threshold rule on its way is not long, stores nothing and
  has no entry of its key at the position: its call counts 1. If the rule reads variables, the call also counts its
  key where the start is marked, which the skip cannot know statically, so a parse that counts compute units
  evaluates such an alternative, on every backend.
- **Observed parses.** Tracing, profiles and the recording of expectations do not change which evaluations store or
  which calls take an entry, as they do not change the memo of an ordinary parse. A trace shows a call that an entry
  answers as a call that the memo answers.
- **Documents.** Unchanged. A Document memoizes every transient rule at every call, the threshold rules among them,
  and looks them up by the same key. A Document keeps no threshold entry and no start table, and no bound is promised
  there for a threshold rule that is not scan-only, nor for a covered rule that reads a variable (decision 6).
- **Missing-token insertion.** A parse that inserts missing tokens keeps no threshold entries, as it keeps no
  records of scan sites.

### Feasibility

| Backend | What exists | What the policy adds | Cost |
|:--|:--|:--|:--|
| Bytecode VMs and closure backend | The key, entry, lookup and store of transient rules, used in Document parses; the isolation of a call | The test for long in the code of threshold rules; the store at the return; the test of the start table and the lookup at the call; calls of threshold rules leave the plain route | The isolation at every call of a threshold rule, which `plain-calls` removes today |
| Generated Go, Node and recognizer | Memo code only for the rules that an ordinary parse memoizes; code for transient rules only in a parser generated for Documents | Lookup and store code for the threshold rules in every generated parser; the test for long in their functions; the start table in the library | More generated code for each threshold rule; the isolation as above |
| Generated Go, typed | Typed memo slots for the rules that an ordinary parse memoizes | A typed entry slot for the value of each threshold rule that builds one, beside the above | A slot type for each such rule |
| Generated TypeScript | As Go; Documents are an option of the generation | As Go, in a parser generated without Documents too | As Go |

No backend needs to leave an evaluation from inside. The reference build of the engine keeps the policy, because
the policy decides the compute units.

The policy is feasible. Its time is not known. Against today, each call of a threshold rule gains the isolation and
the test of a bit, each long evaluation a store, and each call at a marked start a lookup; it loses the evaluations
that entries answer. By the lookups counted above, about one call in five on source text is of such a rule, so the
isolation at every call is the cost to measure first. If it does not pay, memoizing at every call is the fallback,
and it pays the same isolation.

### Control

The policy decides compute units and `Memory`, so it is part of the language and is no optimization setting: it is
on in every build, the reference build included, and the start table is part of it (Decision 4).

For the comparison with memoizing at every call, the implementation adds one experiment control under
[record 080](080-optimization-management.md), off in every profile: with it on, every evaluation of a threshold
rule stores, as with `T = 0`. The control is a decision of the build of each rule, as the other controls of
that record are, so a bisection can turn it on for one rule. Its units differ from the language's, so it is compared
within its own mode, as a bisection is, and the optimization record that decides the comparison removes the control or
replaces the policy.

### The Classifier

With the entries, evaluating a call of a threshold rule again at a position costs at most a constant after a
constant number of evaluations, which is what the conditions ask of a scan-only rule. So the two places of
[Conditions for Linear Cost](../../../spec/runtime/parsing.md#conditions-for-linear-cost) that except a scan-only
rule can except a threshold rule that reads no variable as well:

- a call of a rule that is not memoized at the call and contains a scanning source is shared, where the continuation
  reaches it after the end of a rule body, in what follows a call that nests at one end, or after an operand of an
  Operators Rule that nests, when the rule is scan-only or a threshold rule that reads no variable;
- such a call is cheap in the strict conditions under the same exception.

A rule that reads variables stays outside the exception, as a call of it is not shared today.

The test cases use `ws = ([ ]+ / "#" [a-z]*)*`, a threshold rule. In each, the calls of `ws` at one position grow
with the input, and the classifier rejects each today. The oracle of a case is the class of the same grammar with
the scan-only `ws = [ ]*`.

| Case | Grammar | Today | With `ws = [ ]*` | With the change |
|:--|:--|:--|:--|:--|
| 1 | `e = "(" e? (ws ")")?` | Degree 2 | Linear | The oracle |
| 2 | `e = "(" (e ws "x" / e) / "."` | Unknown | Linear | The oracle |
| 3 | `e = "(" f / "x"`, `f = e g`, `g = (ws ")")?` | Degree 2 | Linear | The oracle |
| 4 | `e = "(" e? ("b" ws ")")?` | Degree 2 | Linear | The oracle |
| 5 | An Operators Rule `x` with `skip ws`, the operands `"(" x?` and `"a"` and an infix `"+"` | Unknown | Unknown | Unknown |
| 6 | `main = (A / "(")* $$`, `A = "(" X ws "x"`, `X = "(" X / ""` | Degree 2 | Degree 2 | Unchanged |
| 7 | `main = (&(X ws "x") .)* $$`, `X = "a" X / ""` | Degree 2 | Degree 2 | Unchanged |
| 8 | `E = E A T ws "x" / E A / "a"`, `A = "a"`, `T = "a" T / ""` | Unknown | Unknown | Unchanged |
| 9 | `E = !(X ws "x") E "a" / "a"`, `X = "a" X / ""` | Unknown, degree 2 witnessed | Unknown, degree 2 witnessed | Unchanged |

Cases 1 to 4 are rejected because the call of `ws` is not shared in a nest; case 4 is the nest in which the call
follows a literal that the levels share. Case 5 is no oracle: it is Unknown with a scan-only `ws` as well, so it
stays only as a case that the change must not turn Linear. Cases 6 to 9 keep their class with a scan-only `ws`, so
the change leaves them as they are: the unit that fails in each begins with a character that its continuation also
begins with, before any call of `ws`; case 9 also evaluates `ws` inside a lookahead at the position of a growth.

The classifier change is separate from the policy: the policy alone closes the gap of the proof for the grammars
that the classifier accepts today (Decision 3).

## Proof

The proof gains one property beside (R4) of its Setting and one lemma, and no other lemma changes its form. The
changes land with or after the revision of the proof that states step 1 in terms of `m(p)`.

**(R4′)** In a parse that is not a Document parse, for every threshold rule and every position `p`, all the
evaluations of calls of the rule at `p` with one binding level and one combination of the values of the variables that
it reads but a constant number take at most a constant number of steps each, and each step costs at most a constant
times `L + 1`. Each of the others takes at most a constant factor of the steps, and costs at most a constant factor,
of what the first evaluation of the rule at `p` would without entries. Each call that takes an entry takes a constant
number of steps and costs at most a constant and the size of its key.

The number of steps is stated beside the cost because the cost alone does not bound it: a constant times `L + 1` would
allow a number of steps that grows with a string.

It follows from the policy. From one start, one binding level and one combination of the values of
the variables, at most one evaluation in each of the two states and of each variant is long without finding an entry;
every later call there takes the entry. An evaluation that is not long takes a number of steps bounded by the grammar
and `T`, each at most a constant times `L + 1`, by [Long Evaluations](#long-evaluations). A long evaluation makes the
walks of the first evaluation, or takes records that its sites keep, so its steps and its cost are at most a constant
factor of the first.

(R4′) is not claimed for a Document. There the rule is memoized at every call, as
[Documents](../../../spec/runtime/documents.md#reuse-model) requires of every transient rule, but a lookup misses
an earlier result that another assignment of an equal string keys. So the evaluations from one start are not
bounded by the keys. The specification keeps its reservation for the threshold rules of a Document that are not
scan-only, until a rule for Documents settles it ([Decisions](#decisions), decision 6).

**Lemma A (Calls of a Rule That Calls No Rule).** The calls of a threshold rule at a position are the same in the
parse with the policy and in the parse without it.

*Proof.* The rule calls no rule, so an evaluation of it makes no call. An entry answers a call as the evaluation
would, with the same outcome, end, value, expectations and errors. So replacing an evaluation by an answer removes
only the body evaluation and leaves every other evaluation of the parse as it was, by induction on the order of the
calls. The lemma is stated for parses that stay within the nesting limit in both. ∎

By Lemma A, Lemma 10 bounds the calls of a threshold rule as before. With `w(p)` the cost of the first evaluation
from `p`, `C` the constant of an evaluation that is not long and `K` the combinations of values at one position,
the cost of all the evaluations and calls of the rule is at most

- a constant times `K` times the sum of `w(p)` over the starts, and
- `C` times `L + 1`, plus the size of a key, for each call. Lemma 10 bounds the number of the calls, so this sum is
  within the bound of the class, which has the factor `L + 1`.

The first sum is the cost of one evaluation from each start. Step 1 of the proof reduces it, through the starts
that reach one position, to the sum over the positions `q` of the quantity `X_q` of that step. So the first two
open parts of step 1, the count of the runs and of the links at one start, close for the threshold rules, with the
sum of `X_q` left as for every source. With the classifier change, the claim of the proof on calls of scan-only
rules in a nest is read with (R4′) for the threshold rules.

The conformance of each backend to the policy is shown as for the memo: by tests that hold the evaluations of a
threshold rule to what the policy leaves, each with a mutant that it must fail.

Not closed by this record: the third open part of step 1 and the other open steps, which do not concern these rules.

## Estimate

The estimate is static. It counts, in source text, the maximal runs that a trivia rule matches and the share of
them that are 16 bytes or longer, which is the number of starts that can hold an entry. The text is 3.57 MB of the
Go standard library (five packages, 245 files) and 1.22 MB of the Python standard library (59 files); the runs are
found by patterns that approximate the trivia rules of the two grammars. No parser was run.

| Text | Trivia rule | Runs per byte | Runs of 16 or more | Of 32 or more | Of 64 or more |
|:--|:--|--:|--:|--:|--:|
| Go | Blanks, newlines and comments | 0.085 | 0.0026 | 0.0021 | 0.0013 |
| Go | Blanks and comments on one line | 0.089 | 0.0056 | 0.0047 | 0.0020 |
| Python | Blanks | 0.097 | 0.0037 | 0.0002 | 0 |
| Python | Blanks, newlines and comments | 0.080 | 0.0043 | 0.0014 | 0.0008 |

An entry exists for each long start, state, variant and combination of values that the parse evaluates, so the
entries are a small multiple of the fourth column: about 0.003 to 0.006 for each byte, against 0.16 to 0.18 for
memoizing at every call, some thirty to sixty times fewer. Lookups happen only at marked starts. The start table
adds an eighth of a byte for each position unit. The figures of a landing come from the engine's own counts.

## Alternatives Considered

- **Memoize these rules at every call.** It closes the same gap and is simpler to state. It stores and looks up the
  walks of one or two characters that make up nearly all calls. It is the fallback, and the experiment control
  measures it.
- **Look up after `T` units, inside the evaluation.** A scan site does this within one repetition. For a whole rule
  body it means leaving an evaluation from inside, with the captures, bindings and expectations made so far, on
  every backend. The lookup at the start gives the same bound without it.
- **A start filter that each backend chooses.** Within one backend, `Memory` must not depend on the optimization
  settings, and the starts that a filter marks decide the units of keys. A filter that a backend or a setting chose
  would break one or the other. So the table is part of the policy.
- **A threshold on the examined range or on the compute units.** Both measure the work more directly. An ordinary
  parse keeps neither on every backend, and the units are not counted without limit controls.
- **A wider scan-only class.** Letting the element of a run site hold a repetition would cover some trivia rules,
  but not those with lookaheads, predicates or variables, which the corpus grammars have.
- **Keep the assumption.** The class Linear would then promise its bound only under a count that no test or proof
  establishes.

## Testing

- Conformance tests of the policy on each backend, in ordinary parses and streams: the evaluations of a threshold
  rule at each start equal those that the policy leaves, with a mutant of the test for long, one of the store and
  one of the start table.
- Equality of results, errors, expectations and compute units across the backends, and of `Memory` within each
  backend across the optimization settings, with `plain-calls` on and off, on the corpus and on the cases above, at
  inputs around the threshold (15, 16 and 17 units, in bytes and in code points).
- A Document parse of the same inputs keeps no threshold entry.
- The classifier cases of the table.
- A scaling test of case 1 with the threshold rule `ws`: the evaluations of `ws` that no entry answers stay constant
  for each start as the input doubles.

## Implementation Sequence

1. Specification: the policy and the start table in Evaluations of Rules, the units, `Memory`, streams, the readings
   of "memoized", and (R4′) and Lemma A in the proof.
2. Engine: the test for long, the store, the start table and the lookup in the bytecode and closure backends, with
   the experiment control.
3. Generated Go and TypeScript, with their conformance tests.
4. Measurement of entries, lookups and time against the base and against the experiment control.
5. The classifier change and its cases, after the policy has landed (Decision 3).

## Decisions

The owner decided the questions of the proposal as recommended:

1. **The threshold.** `T = 16` position units, a choice within a range and not a derived value ([The Value of
   `T`](#the-value-of-t)). Rejected: 32 or 64, which leave walks of up to 63 units repeated and save, on the estimate,
   16% to 19% of the entries of Go source with 32 and 50% to 64% with 64, and most of the few of Python source; and 16
   characters, the unit of scan sites, which needs a count of the characters between two positions in a parse whose unit
   is the byte.
2. **The units of the key.** For a threshold rule that reads variables, the key counts at each call at a marked
   start and at each store. It is exact on every backend, since the start table is normative, and it charges the key
   where a backend compares it. Rejected: counting the key at every call, as for a rule that an ordinary parse
   memoizes, which adds one unit to every call of the Python trivia rule.
3. **The classifier change.** The change of [The Classifier](#the-classifier) follows after the policy has landed
   and the proof's claims on nests are read with (R4′). The policy is needed for the grammars accepted today; the
   wider class is a gain that can wait. Rejected: taking the change with the policy.
4. **Control.** The policy and the start table are part of the language, on in every build, with one experiment
   control for the comparison with memoizing at every call, as [Control](#control) states. Rejected: the policy as
   an optimization setting, which would make the compute units depend on a setting.

The owner decided the cases that the proof of linear cost raised afterwards:

5. **`#stream` in a leaf rule.** A rule that calls no rule and has a `#stream` repetition is a threshold rule;
   outside the top call of a stream the repetition is an ordinary one.
6. **Documents.** A Document looks a threshold rule up as every other transient rule: by the assignments of the string
   variables that the rule reads. No bound is promised for a threshold rule in a Document that is not scan-only, as
   before this record. The policy gives ordinary parses and streams their bound without it. (Amended 2026-12-30: the
   same holds of a rule covered by records that reads a variable, which the
   [amendment](#amendment-rules-covered-by-records) takes out of the threshold rules. A covered rule that reads no
   variable has the bound in a Document too, also one with a predicate on the length of a capture, which was a threshold
   rule without one.)

   The rule for Documents is open and follows as a change of its own. It has to settle first what a comparison of
   two strings of a key counts. A lookup already finds the entry of its key however many other entries the position
   holds, so the assignments are all that keeps an earlier result from a call.

   An earlier form of this decision keyed a transient threshold rule that reads string variables by the interned value
   of each string and not by the assignment that bound it, so that its evaluations from one start are bounded by the
   combinations of values. For that, the Document numbered every string at each binding of a variable that a threshold
   rule reads, in a table that lives as long as its memo. This is rejected for two reasons.

   The work of a parse was not bounded by its units. Finding the number of a string reads the whole string, at every
   binding, whether or not a lookup needs it, and no unit counts it. The decision held that the parses had counted the
   construction of each string, but an assignment `v := w` constructs none:

   ```
   var v string
   var w string
   @start
   rule main = x:[a-z]* {w := text($x)} ("," {v := w} {v := ""} t)* $$
   rule t = {v != "q"} [0-9]*
   ```

   On `n` letters and `n` commas, each of the `n` iterations binds `v` to a string of `n` bytes and overwrites it before
   `t` is called. No call of `t` sees the long string, the units are linear in `n`, and the bindings read n² bytes.

   The table also grew with the parses and not with the text: it held one entry for each distinct string bound since
   the memo was last dropped, in parses of texts that the Document no longer has.

   A comparison of the strings in the key that no unit counts stays rejected, since its cost grows with the strings.
7. **The unit of the start table and the exact test.** The table has one bit for each unit by which the backend
   addresses its input, and a backend that addresses by offsets tests for a long evaluation exactly, as
   [The Start Table](#the-start-table) states. Rejected: a table in position units on every backend, which would
   need an index from offsets to positions that the parsers generated as Go do not keep.
8. **Repetitions that consumed input.** A repetition makes an evaluation long only if it consumed input, decided
   from two positions, as [Long Evaluations](#long-evaluations) states. Rejected: a test on the last iteration,
   which depends on whether a record answered.

## Limitations and Open Questions

- Time is not measured; [Remaining cost](#amendment-rules-covered-by-records) counts instructions. The estimate of
  entries is static and uses approximations of the trivia rules.
- If Documents stop memoizing the twins of lexical rules that build no value, those twins have no bound on their
  evaluations from one start in a Document, unless the Document keeps the entries of their long evaluations, as an
  ordinary parse does. The threshold is exact, unlike a threshold on the examined length, which was rejected for
  Documents because it is hard to keep normative. This record changes nothing for Documents: the change that takes these
  twins out of the memo has to specify those entries, or another bound. [Log
  257](../../optimizations/logs/257-documents-that-store-only-far-lexical-twins.md) measured such a change and rejects
  it.
- With the classifier change, the bound on the starts that reach one position has to be read again for the nests
  that the change admits, as it was for scan-only rules.
- A threshold rule that reads variables keeps one entry for each combination of values at a start. The class
  Linear Given an Environment Bound already counts that factor.
- A long evaluation is found by where a repetition ends. An evaluation whose lookahead examines far through
  literals alone is not long, and it costs a constant. One that reads long string variables outside its repetitions is
  not long either, and it costs up to a constant times `L + 1`.

## Amendment: Rules Covered by Records

2026-12-28. This amendment changes which rules are threshold rules. The text above is kept as it was accepted; where
it says which rules are threshold rules, or gives figures for a grammar whose rules are now covered, this section
decides. It makes four changes, the last of 2026-12-30:

1. **Nested run sites and minimums without a list.** A rule whose repetitions are all scan sites and run sites is
   covered also when they nest, and with a minimum above 0 where the walks build no list. This narrows the set, for
   the reason below.
2. **No exception for scan-only rules.** The accepted text excepts them. Whether a rule is scan-only is a result of the
   classifier, so the set, and with it the compute units, `Memory` and the generated code, would change whenever the
   classifier improves. The set now follows from the grammar as written. Most scan-only rules are covered. One that is
   not, as `ws string = [ ]* => "s"` with its action, keeps entries beside the records of its sites, which is safe.
3. **`#stream` in a leaf rule.** The accepted text excepts a rule with `#stream` in its body. It is a threshold rule,
   by the decision of 2026-12-19, which is no part of the narrowing: outside the top call of a stream, `#stream` is an
   ordinary repetition. The start rule of a stream keeps no entry of its top call.
4. **Predicates that read variables, and lengths of captures.** A rule is covered also with predicates, as long as
   they read a capture only as the operand of `len`. This narrows the set further, for the reason given under
   *Predicates and variables* below.

**Reason for the first change.** The record gave entries to every rule that calls no rule and has a repetition inside
the element of another, since the proof of the records asked of the element of a run site that it has no repetition
without an upper bound. The proof does not need that: the records of the inner repetition bound what one iteration of
the outer one costs again, and so on outward ([Lemma
9](../../../spec/proofs/run-sites.md#lemma-9-rules-covered-by-records) of the Run Sites proof). An entry for such a
rule buys nothing for the bound, and costs the isolation of the call, the test for long, the store and the start table.
The policy ran 23 to 29% more instructions for the recognition of CSV in generated Go, after the cost of its calls had
been reduced, and CSV's only threshold rule was of this kind: 29% with bytes as the unit and no limits, 23% with code
points and limits.

**Definition.** A threshold rule is a rule that calls no rule, whose body has a repetition without an upper bound, a
`#recover` or is an Operators Rule, and that is not covered by records. A value-free twin of a threshold rule is a
threshold rule of its own. A rule is **covered by records** when

- it binds no variable, it has no action or inline action, and its body has no `#recover` and no `#stream` and is no
  Operators Rule;
- its predicates read a capture only as the operand of `len`, and may read variables; and
- each repetition without an upper bound in its body, at any depth, is a scan site or a run site, and each of the run
  sites has a minimum of 0 or stands in the expression of an `#atomic`, a discard, a negative lookahead or a
  value-free positive lookahead, with no capture between, so that its walks build no list. A positive lookahead is
  value-free when it contains no capture outside its nested repetitions; any other can build the values of its whole
  expression. This is the test by which the builder decides whether a lookahead uses values
  ([Evaluations of Rules](../../../spec/runtime/parsing.md#evaluations-of-rules)), and no second one.

The definition reads the grammar as written and no result of the classifier. It reads the body of the rule and the
numbering of the sites, and the numbering reads the callers: a repetition is a run site only where something can reach
it again, and a rule is a pure scan rule only when it is called from two places. So a call added elsewhere can make a
rule covered. The numbering is that of the language, not one with the records of the sites switched off. The definition
is stated in [Rules Covered by Records](../../../spec/runtime/parsing.md#rules-covered-by-records). A repetition that
no iteration and no recursion reaches is no run site unless its rule is a pure scan rule, so a rule that has one is a
threshold rule still, unless the repetition is a scan site.

**Predicates and variables.** The rules that a grammar calls most are its white space and its indentation, and there
the policy costs work at every call: the call is isolated and not inlined, the start is noted and the end is tested. In
Python, `ws` alone caused almost all of the 0.6% that the policy added, and nothing was gained, since the records of its
sites answer the later walks already. A variable does not stand in the way of the records: a rule that binds none keeps
its values during an evaluation, and the records of a run site whose element reads a variable are kept by those values.
So all but a constant number of the evaluations from one start with one combination of values are cheap, which is the
property that the entries gave, with the same number of combinations. The length of a capture costs a constant, since
a capture of a rule without calls and actions is a node, a list or `nil`. Its text does not: it costs its length in a
stream, and an expression that builds a string from it costs that length anywhere, at every evaluation. A rule with
such a predicate stays a threshold rule. So does a rule that binds a variable, since the proof reads the values as
fixed during an evaluation; no example is known in which the records of such a rule fail.

A Document keys a string variable by its assignment, so it can evaluate a rule that reads one again for equal strings.
This holds of a covered rule as of a threshold rule, and the promises for a Document leave out both.

**Threshold rules of the corpus grammars under this definition.**

| Grammar | Threshold rules | Why |
|:--|:--|:--|
| JSON, CSV, XML, YAML, TypeScript, CEL, CUE | None | |
| Go | `ws`, `sp`, `dirNum`, `dirUint` | Predicates that read the text of a capture |
| Python | `hex_lit`, `oct_lit`, `bin_lit` | A minimum of 1 and a list |
| DuckDB | `quoted_ident` | A minimum of 1 and a list |

No longer threshold rules are the `field` of CSV, `char_data`, `comment_text`, `cdata` and `pi_data` of XML, `ws`,
`sp` and `rawTemplateCharacters` of TypeScript, `ws` of CEL, `ws`, `raw_str_body` and `raw_bytes_body` of Python,
`nb_single_one_line`, `s_indent` and `s_flow_line_prefix` of YAML, `g_interp_open` and `gs_quote` of CUE, and
`sq_cont` and `u_string` of DuckDB.

The second change adds two of these rules, `dirNum` and `dirUint` of Go: the classifier finds them scan-only, and their
predicates keep them from being covered. Every other scan-only rule of these grammars that has a repetition without an
upper bound is covered. The third change adds none, since no rule that calls no rule has a `#stream`.

**(R4′).** The property holds of the threshold rules by their entries, as above, and of the covered rules by the
records of their sites. All but at most `N` of the evaluations of a covered rule from one start with one combination
of values cost at most `D * (L + 1)`, and each of the `N` costs at most a constant times the first evaluation there
without records, the keys of its walks left out. `N` and `D` depend only on the rule, and `L` is that of
[Classification](../../../spec/runtime/parsing.md#classification), 0 where no variable holds a string. The proof reads
the starts of both kinds of rule alike.

**Compute units.** A covered rule counts the units that it counts without the policy, on every backend alike, since
the records and their units are part of the language. Compared with entries for the same rule the units can be
higher, where a call would have taken an entry: at most `N` evaluations from each start walk again, and each other
evaluation there counts at most a constant. The derived budget of [record 079](079-derived-compute-budget.md) does not
bound them: its constants leave out the walks below the hot span that the later calls from one start repeat, for the
covered rules as for the rules with entries, whose short evaluations leave none. The class and its bound with some
constant hold.

**Memory.** A covered rule has no entry and marks no start. A grammar with no threshold rule has no start table, so
the `Memory` count and the allocations of its parses are those without the policy. The CSV grammar is one: figures
that this record gives for CSV under the policy are of the definition before this amendment.

**The skip through leading trivia.** The table of [Readings of "Memoized"](#readings-of-memoized) says that no
threshold rule is on the way, since the last rule is scan-only. Now a scan rule with an action is a threshold rule. A
skip would leave out the entry of its long evaluation, so an alternative whose way ends in such a rule is evaluated and
not skipped.

**Unchanged.** Results, errors, expectations and the classes that the classifier reports. In a Document the covered
rules are memoized at every call, as before. The policy itself, the test for long, the start table and the keys are
unchanged for the rules that remain.

**Measured.** In `e = "(" e? (r ")")?` on `(` k times and 4k characters that `r` matches, every level of the nest
calls `r` at one start. Walking to a record and taking it count no unit here. The least `Compute` limit under which
the parse completes, for each character, without the policy:

| `r` | k = 100 | k = 200 | k = 400 |
|:--|--:|--:|--:|
| `field` of the CSV grammar, covered | 6.65 | 6.65 | 6.66 |
| `([a-y]+ / "-" [a-y])*`, covered | 5.41 | 5.40 | 5.40 |
| `(([a-y]+ / "-" [a-y])+) #atomic`, covered | 5.79 | 5.79 | 5.80 |
| `("a" / "-")+`, a threshold rule: a minimum of 1 and a list | 82.2 | 162.2 | 322.2 |
| The same, recognized without values | 5.60 | 5.60 | 5.60 |

The fourth row is what an entry is for. The fifth is the same rule where its value is not used, and it needs no entry:
the records of its run site bound it without the policy, at 5.60. Its value-free twin is a threshold rule all the
same, by the definition, so with the policy entries answer the later calls and it counts fewer units. The classifier
does not call that grammar Linear today.

**Remaining cost.** Instructions for one parse with the policy against the parse of the revision before it, with the
collector off, in generated Go where the row names no other backend. They count work and not time. In both revisions
the memo of a typed parse was a chain of entries for each position and not the table of [Memo
Chains](../implementation/memo-chains.md), so the figures do not describe what a store costs in that table. "Repeat"
is the parse of the earlier revision counted a second time, so a difference of its size is noise. The rows are the
parse and action benchmarks of the `bench` module.

| Parse | With the policy | Repeat |
|:--|--:|--:|
| JSON, nodes | +0.06% | -0.76% |
| JSON, typed values | +0.53% | +0.42% |
| JSON, recognition | +0.04% | -0.07% |
| JSON with Japanese text, nodes | +0.12% | +0.15% |
| JSON with Japanese text, typed values | -0.10% | -0.03% |
| JSON with Japanese text, recognition | -0.26% | -0.16% |
| CSV, nodes | +0.35% | +0.15% |
| XML, nodes | +0.08% | +0.04% |
| Arithmetic with an Operators Rule, nodes | +0.10% | -0.05% |
| Minilang, nodes | +0.21% | -0.12% |
| Actions, heavy: nodes | +0.18% | +0.04% |
| Actions, heavy: typed values | +0.23% | -0.01% |
| Actions, heavy: closures | +0.09% | +0.08% |
| Actions, heavy: bytecode | -0.21% | -0.09% |
| Actions, elements: nodes | +0.45% | +0.01% |
| Actions, elements: typed values | +0.50% | -0.22% |
| Actions, elements: closures | -0.12% | +0.04% |
| Actions, elements: bytecode | +0.05% | +0.01% |

In generated Go the largest differences beyond the repeat are those of the "elements" actions, +0.45% for nodes and
+0.50% for typed values; the engine shows none. The typed parse and the recognition of the corpus grammars and of two
calculators were counted three times each in generated Go, with code points and bytes as the unit and with and without
limits. The rows give the lowest and the highest difference of the medians over these four forms.

| Grammar | Typed parse | Recognition |
|:--|--:|--:|
| Python | +0.62% to +0.81% | +0.31% to +0.40% |
| YAML | +0.68% to +0.98% | +0.26% to +0.49% |
| Go | -12.46% to -11.74% | -7.93% to -7.23% |
| DuckDB | +0.36% to +0.55% | +0.27% to +0.47% |
| TypeScript | +0.18% to +0.69% | +0.19% to +0.31% |
| Minilang | +0.85% to +0.94% | +0.46% to +0.52% |
| JSON | +0.18% to +0.27% | -0.06% to +0.06% |
| CSV | +0.09% to +0.24% | -0.30% to +0.16% |
| XML | +0.22% to +0.27% | +0.07% to +0.17% |
| Calculator with an Operators Rule | +0.12% to +0.23% | -0.05% to +0.12% |
| Calculator with left recursion | +1.02% to +1.07% | +0.49% to +0.54% |

Three counts of one parser differ by up to 0.4% in the typed parse and 0.6% in the recognition. Every typed parse
except that of Go is above the earlier revision in all four forms, by up to 1.1%, so the policy has a cost there. The
generated parsers of Minilang and of the two calculators have no threshold rule and are the same in both revisions
except for the protocol version, so their difference comes from the library: a store takes one more argument, which
says whether the entry is that of a threshold rule, and asks the memo for its slot through a function that knows both
kinds of storage. Which of these steps costs how much is not measured. In the Go grammar the entries save more than
the policy costs. The inputs of CUE and CEL are too short for a stable count.

A lookup and a store of the memo that find their slot by position do not ask for the slots by entry ([The Storage of
the Entries](#the-storage-of-the-entries)). Only one that misses does, which in a parse with slots by position is a
lookup or a store past the last slot. The loops of the Go library for Operators Rules ask at run time whether a rule
is a threshold rule. The parsers of the five grammars Python, YAML, DuckDB, Minilang and TypeScript do not call those
loops, and what the question costs a parser that does is not counted.

**Alternatives.** The entry "A wider scan-only class" of [Alternatives Considered](#alternatives-considered) was
rejected because the trivia rules of the corpus have lookaheads, predicates or variables. Lookaheads do not keep a
repetition from being a run site, and neither do variables or most predicates keep a rule from being covered, so the
wider class is taken for the rules that it does cover. The scan-only rules of the classifier are not widened. Two others
were considered:

- *Rules that are called a bounded number of times from one start.* They need no entry either. The test follows the
  callers, the repetitions and the end of the input, and depends on which calls the memo answers, and on the corpus it
  adds no rule that the definition above does not cover.
- *Any predicate that copies nothing.* A comparison of a capture with `nil`, or of its start with a number, costs a
  constant too. No corpus grammar has such a rule, and the test would have to list what each operation costs, where
  one form, `len`, is enough.
- *Actions that copy nothing.* An action makes a value for the caller at every evaluation, and the argument for lists
  without a copy would have to be made for each constructor. This is left open.
