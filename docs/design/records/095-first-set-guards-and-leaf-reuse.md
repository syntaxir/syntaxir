# 095. First-Set Guards and Leaf Reuse

- **Status**: Proposed
- **Author**: @ornew
- **Date**: 2026-12-13

## Summary

Two analyses of the middle end remove work that every backend repeats today, while the value, the errors, the
compute units, the memo and the nesting-limit outcome of every parse stay those of the plain evaluation.

- **First-set guards** ([G530](../../optimizations/mechanisms/G530-first-set-guards.md)). A guard today skips an
  alternative only when the alternative must begin with one terminal. The analysis generalizes the first terminal
  to a **first set** and a **failure summary**: the characters that can begin the alternative, computed through
  sequences, options, repetitions, choices and calls, and the fixed events that its evaluation makes where the next
  character is outside the set (the calls it enters, the expectations it records, the depth it nests). A skip makes
  exactly those events.
- **Leaf reuse** ([G540](../../optimizations/mechanisms/G540-leaf-reuse.md)). A rule that the parse does not
  memoize is evaluated again after every backtrack. For a **leaf rule** (no variables, no recursion, no recovery,
  calling only leaf rules), a parser keeps the last evaluation of each rule and answers a later call at the same
  position from it, counting the units of the evaluation again, when it can prove that the expectations and the
  farthest position the evaluation would record are already recorded or would be dropped.

The analysis is one module of Core IR, `core.Analyze`'s `First` attribute and the leaf policy of a rule, which every
backend reads: the closure, the virtual machines (through Flow IR), and generated Go and TypeScript. The deterministic
counters of the closure backend attribute to these two cases 3 to 21% (first-set) and 8 to 20% (leaf reuse) of the
node evaluations on the language corpus. Both are settings of record 080, on by default once their parity tests pass.

## Motivation

### Measurements

The counts come from the closure backend at `3d902fbf9`, one corpus input per grammar, with a node-evaluation
counter ("steps"). Steps are a proxy for work, not time; no timing was made.

| Grammar | Alternatives failing at their first character (% steps) | Alternatives with a first set but no guard | Re-evaluations of rules the memo never covers (% steps) |
|:--|--:|--:|--:|
| json | 9.8 | 3 | 0.6 |
| xml | 16.4 | 25 | 0 |
| golang | 3.2 | 216 | 16.0 |
| python | 16.0 | 230 | 18.9 |
| typescript | 5.4 | 439 | 8.1 |
| yaml | 5.9 | 115 | 2.9 |
| cel | 7.4 | 73 | 18.2 |
| cue | 9.7 | 190 | 4.9 |
| duckdb | 20.7 | 362 | 3.5 |

The first column is what failing alternatives spend before they fail at their first character. Part of it is
already skipped by the guards; the second column counts the alternatives that have a non-empty first set but no
guard, because their first item is an option (`"-"? digit`), a choice (`"true" / "false"`), a repetition, or a call
of a rule whose body is one of these. The third column is the steps of the repeated evaluations of rules outside
the memo's policy, mostly `ws`: in typescript it is evaluated 9,748 times out of 17,097 calls, each time from a
position where it already ran.

### The Guards Today

`core.Analyze` computes `First`, the single terminal that a node must begin with, through the first item of a
sequence, captures, texts, discards, terminal regions and calls of rules other than a leader or an Operators Rule
(`internal/ir/core/attrs.go`). The pass `guards` copies it to `Alt.Guard`; `core.GuardCalls` lists the calls on the
way, and `core.TriviaGuardOf` the guard through leading trivia. The pass `dispatch` (`internal/middleend/flowplan`)
decides per lowering which guards a table keeps and what their skip makes (`lowerdata.Guard`). The skip records the
terminal's expectation; under logical units it makes the effects of the calls on the way: one unit for each call of
a rule the parse does not memoize (`SkipUnits`), and for a memoized rule the memo protocol of the call
(`skipCalls` of the Go library: the unit, the key, the seen mark, an answering entry or a stored failure). The
closure refuses a skip that passes a memoized rule under limit controls (`state.Parser.SkipGuarded`); the virtual
machines keep only the guards whose skip makes no call (`lowerdata.GuardsEvent`).

The specification allows exactly this (`spec/runtime/parsing.md`, the end of
[Evaluations of Rules](../../../spec/runtime/parsing.md#evaluations-of-rules)): a skip by one terminal, which makes
the units and memo effects of the calls on the way.

### Re-evaluation of Rules Outside the Memo

A rule that calls no rule, or that is called from one place, is not memoized in an ordinary parse, and the
specification says it "is evaluated as often as its calls are evaluated". Those rules are the lexical leaves of a
grammar (`ws`, `identifier`, `number`, comments), and a grammar backtracks over them at every choice whose
alternatives share a prefix. Memoizing them would change the compute units (the store policy decides which calls
the memo answers) and cost a memo entry per call; the measurements of record 083 and of the store policy show that
the memo is the wrong structure for them. Most repeats are short-range: the same rule at the same position within a
few steps.

## Goals

- One analysis in Core IR, computed once per module and read by every backend: first sets, failure summaries and
  the leaf policy. No backend computes its own.
- A skip and a reuse leave what the evaluation would leave, in every parse that takes them: the value, the end, the
  syntax error with its farthest position, expected items and messages, the recovered errors, the compute units,
  the memo (owner decision: a skip leaves the memo exactly as the evaluation would), the outcome of the nesting
  limit and of every limit check, and the trace of a parse that observes.
- Both are settings (`first-sets`, `leaf-reuse`), chosen when the parser is built or generated, with parity tests
  on every backend they act on and a mutant check of each condition.
- Deterministic step and instruction counts for each grammar of the corpus, with each setting on and off.

## Non-Goals

- A dispatch table per choice indexed by the next byte. It is the consumer of the first sets in the virtual
  machines (first-byte dispatch) and in the two-tier generated Go recognizer, each designed in its own lane; this
  record provides the sets and the summaries they need, and the lowering of a guard that they replace.
- Left-factoring, value elision on failing paths, lazy expectations and never-repeated memo proofs: later analyses
  that can reuse the replay rule of leaf reuse but are not part of it.
- Changes to the store policy of the memo, which decides the units.
- Skips and reuse in Document parses, streams and parses that insert missing tokens (below).

## Design

### First Sets and Failures

The analysis defines, for an expression `e`, a first set `F(e)`, a set of characters, and its outcome outside the
set, where the next character is not in `F(e)` or no character remains:

| Expression | `F(e)` | Outcome outside `F(e)` |
|:--|:--|:--|
| Non-empty literal | Its first character; both cases of an ASCII letter of a case-insensitive literal | Fails, recording the literal's expectation |
| Class, class run, `.` | The characters it matches (the first class of a run) | Fails, recording the class's expectation (`.`: `any character`) |
| Empty literal, empty sequence, repetition with maximum 0 | Empty | Succeeds without consuming input, recording nothing |
| Sequence `a b ...` | The union of the items up to the first that fails | The items' events in turn; fails at the first item that fails, succeeds without consuming input if none does |
| Option `a?`, repetition `a*` | `F(a)` | The events of `a`, which must fail; succeeds without consuming input |
| Repetition with a minimum above 0 | `F(a)` | The events of `a`, which must fail; fails |
| Choice `a / b / ...` | The union of the alternatives up to the first that succeeds | The alternatives' events in turn; succeeds without consuming input at the first that does, fails if none does |
| Capture, text, discard, terminal region | That of the expression | That of the expression |
| Call of a rule at no binding level | That of the rule's body, which must fail | Enters the call, then the body's events; fails |

Every other expression has no first set, and neither has an expression that contains one in a place that the
outcome reaches: a lookahead, a predicate, a binding, an action, a cut, an anchor, an expression with an `@`
attribute, `#recover`, `#missing`, `#stream`, a call of a leader or an Operators Rule, a call with a level, a call
whose body can succeed outside its set, and a repetition that is a skip-run site, a run site or a scan site, whose
walks keep records. The outcome stops at the first item of a sequence that fails, so what follows it is not
constrained: `("-" / "+")? [0-9] rest` has the set `-+0-9` whatever `rest` is.

The outcome is a fixed sequence of events: it depends on the grammar only, not on which character outside the set
comes next, because every terminal that it reaches fails there without consuming input. No action, predicate or
binding runs, so no value is built that counts units and no run-time error can happen. An alternative has a **first
set guard** when its outcome outside its set is a failure. Its **failure summary** is that sequence:

```go
// First is what a node must begin with (Attrs.First): the characters that can begin it, and its failure where the
// next character is outside them or none remains.
type First struct {
	// Lit, Rune and Fold: the set is the first character of one literal, Rune or, with Fold, either case of it.
	Lit  bool
	Rune rune
	Fold bool
	// Class is the set otherwise. It is a class of the module when the node begins with that one class, and
	// otherwise a class of the set alone, which is in no node of the module and records no expectation of its own.
	Class *Class
	// Fail is the failure of the node outside the set.
	Fail *Fail
}

// Fail is a failure that consumes no input at the position: the events of the evaluation, in order.
type Fail struct {
	// Steps are the events: an expectation recorded (Rule < 0) or a call entered (Rule >= 0), whose body
	// fails with Body, the failure of the rule's body, shared by every call of the rule.
	Steps []FailStep
	// Exps are the expectations recorded at the position, in the order they are first recorded, without
	// duplicates, the calls' included.
	Exps []ExpID
	// Calls is the number of calls entered, the calls' own included; Depth the largest number of calls of
	// recursive rules (Policy.Rec) nested on the way, which must stay within the nesting limit.
	Calls, Depth int
	// Memo reports that a call on the way is of a rule that ordinary parses memoize; DocMemo, of a rule that
	// Documents memoize (Policy.Memo).
	Memo, DocMemo bool
}

type FailStep struct {
	Exp  ExpID
	Rule int
	Body *Fail
}
```

The first terminal of today is the case whose failure is a chain of calls ending in one expectation;
`core.GuardCalls` and `First.Exp` are replaced by the summary. The trivia guard keeps its terms, each the `First`
of a literal or a class.

The set is computed by a fixpoint over the rules as `First` is today: a rule whose set is being computed has none
(a left call cycles through a leader, which has none). The summary of a rule is computed once and shared, so a
summary is a tree of size linear in the rules it reaches. A call of a rule `r` contributes a depth of one where `r`
is recursive, as the evaluation's `Enter` does.

### The Interface of the Consumers

The virtual machines (counted guards and first-byte dispatch) and the fast tier of the generated Go recognizer
(record 092) read the analysis and compute none of their own:

- **Summaries as a table.** The Flow lowering flattens the summaries of a program into one table indexed by
  integers, with no pointers: an entry is `{Steps, Exps, Calls, Depth, Memo, DocMemo}` and a step is an expectation
  or a call with the index of its body's entry. The order is stable: the rules in declaration order, and in each the
  alternatives in order, so a grammar change moves only the entries it touches. `prim.SkipFail` names an entry; the
  bytecode keeps the table as a section of its own once the virtual machines run the walk.
- **The constant case.** An entry without a memoized call (`Memo` false) is a constant: `Calls` is every unit of the
  skip and `Exps` every expectation, so a guard may carry them inline. Only the other entries need the walk. A
  Document parse refuses an entry with `DocMemo` at run time; the walk itself has no Document path.
- **Depth.** `Depth` is the peak number of nested calls that count toward the nesting limit (calls of recursive
  rules) that the failing evaluation reaches, not the number of such calls on the way: the skip is taken only where
  the current depth plus `Depth` is within the limit, so the limit trips at the same call.
- **Recursion of the walk.** The walk recurses along the summary tree, whose depth is at most the number of rules
  (a summary never enters a call of a rule already on its way), so it is bounded by the grammar, not the input.
- **Start sets.** `core.StartSet(n)` gives, from the same fixpoint, the set of characters that can begin a match of
  any expression and the **null set**: the next characters, and the end of the input, before which it can succeed
  without consuming input. It is defined for every expression, lookaheads and anchors included: a positive
  lookahead adds the condition of its body's set, a negative lookahead of one literal or class removes its first
  character from the null set, `$$` gives only the end of the input, and where no refinement is defined the
  expression is taken as able to begin with, and to succeed empty before, any character. A guard needs a failure,
  so `First` is defined only where the outcome is one; dispatch over option exits and nullable alternatives reads
  the start set.
- **Lead bytes.** One helper, `core.LeadBytes(set)`, gives the bytes that can begin the UTF-8 encoding of a member,
  split into **exact** bytes (an ASCII byte, which decides membership alone) and **maybe** bytes (the lead byte of a
  multi-byte member, which needs the test of the character), and whether the end of the input is in a null set. A
  set holding U+FFFD includes every byte that can begin an invalid sequence (0x80-0xC1, 0xF5-0xFF and truncated
  leads) as maybe bytes, since the input decodes such a sequence as U+FFFD; a case-insensitive literal gives both
  cases.

### Guards

The pass `guards` sets `Alt.Guard` from `First` as today. With the setting `first-sets` off, it keeps only the
guards whose summary is a chain of calls ending in one expectation, which are exactly today's. With it on, every
alternative whose outcome is a failure gets its guard. The pass `dispatch` decides, per lowering, what the skip
makes, by the summary:

- **No limit controls, not a Document.** The skip checks the depth and records `Exps` at the position (dropped
  inside a lookahead and before the farthest failure, as `Expect` drops them). The calls are not observable.
- **Logical units, no memoized call on the way** (`!Fail.Memo`, or a Document parse on a summary without
  `DocMemo`). The skip counts `Fail.Calls` units and records `Exps`. The rules on the way have no key.
- **Logical units, a memoized call on the way.** The skip walks the summary in order, as `skipCalls` of the Go
  library walks a chain today: each call counts its unit, a memoized rule its key, its first call marks the
  position seen, an entry that answers it ends that call's part of the walk with the entry's expectations, and
  otherwise the call's steps run in an isolated record and the call stores its failure with them. Every step that
  follows a call runs after it, so the walk makes the seen marks, the adaptive counters and the stored failures in
  the evaluation's order. The memo's answer is the same failure as the evaluation's, so the expectations recorded
  are `Exps` either way; only the units and the memo depend on the walk.
- **Documents.** A Document parse evaluates an alternative whose summary has `DocMemo`, as today.
- **Insertion and observation.** A parse that inserts missing tokens keeps no guards (as today); an observed parse
  takes a guard and reports the skipped calls as today's skip does (`flow.observeSkip`).

Each backend takes the guard where it takes today's:

- **Closure.** The guard of a set tests the decoded character against the class, as the guard of a class does. The
  walk is a function of `state.Parser` shared with the virtual machines (`SkipFail`), replacing the refusal of
  `SkipGuarded` for memoized chains.
- **Flow IR.** `flow.guardFails` takes the set's class (the lowering registers a set class in the program's
  classes); the skip records `Exps` with one `flow.expect` each, and `flow.skippedCalls` takes the summary instead
  of the list of rules. The recursive and iterative VMs lower both with their existing instructions: a set class is
  a class, and their tables keep `GuardsEvent`, the guards whose summary makes no call, until their lane adds
  counted guards that run `SkipFail`. No ISA change.
- **Generated Go and TypeScript.** The printed skip of a summary with a memoized call is a call of the library's
  `SkipFail` with a static table of the summary; one without is `SkipUnits(Fail.Calls)`, as today.

### Leaf Reuse

A **leaf rule** is a rule that no ordinary parse memoizes (`!Policy.Memo || Policy.Transient`), that is not a
leader, not on a cycle of the call graph (`!Policy.Rec`), reads no variable (`Policy.Vars` empty), has no
`#recover`, `#missing` or `#stream` in its body, is no Operators Rule, and calls only leaf rules. A value-free twin
is a rule of its own and a leaf when its rule is. The analysis marks them `Policy.Leaf`.

A parse with the setting `leaf-reuse` keeps one **slot** per leaf rule: the position, success and end of the rule's
last evaluation, its value, the compute units it counted, the farthest position after it, the **record** it was
made in, and whether it was made inside a lookahead. A call of a leaf rule at the slot's position is answered from
the slot when all of these hold:

1. **Expectations.** The evaluation would record nothing new. Let `G` be the farthest position of the current
   record and `F` the slot's farthest position. Either the call is inside a lookahead (which records nothing), or
   the slot was made outside one and `G > F` (every expectation the evaluation records is before `G` and dropped),
   or `G = F` and the slot was made in the current record (the record's set at `G` only grows, and holds what the
   evaluation recorded there).
2. **Limits.** The units counted after the reuse stay at or below the next point where a check acts
   (`UnitsCheck` of the Go library: the compute limit and the next observation of the context and memory), so no
   check inside the evaluation would have stopped the parse or observed anything.
3. The call is not inside a growth of left recursion that the rule's value could read: a leaf rule calls no leader,
   so this holds for every leaf.

The answer sets the position to the end, returns the value, and counts the units again. Otherwise the call
evaluates the rule and overwrites the slot.

A **record** is the expectation record that `Isolate` opens (a memoized call, a label, a recovery): every record
gets a new number when it opens, and the number of its parent comes back when it closes. Within one record, the
farthest position only grows and the set at it only grows (`Expect`, `MergeExpected`), which is what condition 1
relies on; a record that closes may have dropped or renamed expectations (a label replaces them with its message),
so a slot made in a closed record is not reused for `G = F`. `ExpMark` keeps the parent's number; it narrows `Far`
to 32 bits (positions are below 2^31) so the mark stays three words.

The value is shared, as a memo entry shares it: values are immutable once a rule returns them, and whether two
calls return one node is not observable. A leaf rule recovers no error, inserts no token and builds no stream
element, and it does not nest, so the nesting limit does not depend on reuse. The slot is no memo entry: it
changes no seen mark, no counter of the store policy and no stored result, so the units of later calls do not
depend on it.

Documents, streams, parses that insert missing tokens and observed parses evaluate every leaf call: a Document
memoizes transient rules and records the examined input, a stream drops input and raises its limit with each
demand, insertion changes the result of a rule by the insertions on the path, and an observed parse reports every
evaluation.

Each backend:

- **Closure.** The builder wraps the call of a leaf rule in the slot test when the setting is on; a build without
  it has no test. The slots are an array of the parse, sized by the leaf rules.
- **Flow IR.** The call of a leaf rule lowers to `flow.leafReuse` / `flow.leafKeep` around the call (or around the
  inlined body), so the VMs and the generated parsers share one lowering. The VMs run them as calls of the
  runtime; the generated libraries implement them.

### Specification

`spec/runtime/parsing.md` changes in three places:

- The skip paragraph at the end of [Evaluations of Rules](../../../spec/runtime/parsing.md#evaluations-of-rules)
  replaces the single terminal with the first set and the failure defined above, and states the walk for memoized
  calls on the way.
- A new paragraph after it defines leaf rules and allows reuse with exact replay; the first exception ("evaluated
  as often as its calls are evaluated") refers to it.
- [Compute Units](../../../spec/runtime/parsing.md#compute-units) and
  [Memoization](../../../spec/runtime/parsing.md#memoization) name reuse beside skipping among what a parser may do
  without changing the units, and among what can make traces and evaluation counts differ.

### Compatibility and Backend Support

No grammar, value, error or unit changes. The generated libraries gain `SkipFail` and the leaf slots, so the
library protocol changes (a protocol number from the integrator); the bytecode does not change. The
`internal/testing/factstest` facts print the first set and the summary instead of the terminal. Settings:
`first-sets` (a Core pass flag beside `guards`) and `leaf-reuse` (chosen when the closure is built and when a
parser is lowered), with mechanisms G530 and G540, logs 217 and 218.

### Implementation Sequence

1. The analysis: `First` with sets and summaries, `Policy.Leaf`, their verifier, unit tests on hand-written
   grammars (each row of the table, each excluded expression) and on the corpus (every guard of today is kept with
   the same summary).
2. First-set guards in the closure, Flow IR and the generated libraries; the VMs take the call-free summaries.
3. Leaf reuse in the closure and the generated libraries; Flow operations for the VMs.
4. Differential tests and mutants; deterministic counts; logs 217 and 218.

## Alternatives Considered

- **Memoize the leaf rules.** It changes the units (the store policy decides which calls the memo answers), and a
  memo entry per call costs more than the evaluation of most leaves.
- **Replay the expectations of a slot.** The slot would keep the expectations recorded at its farthest position,
  which needs an isolated record around every leaf evaluation and a copy of its set. Condition 1 needs neither,
  and on the corpus the reuse it refuses is the case where the parse backtracks into a record other than the one
  that made the slot.
- **A per-backend FIRST analysis.** The VM dispatch and the two-tier recognizer each need sets and summaries; two
  analyses would have to agree with the guards and with each other, and their tests would duplicate.
- **A summary as one constant.** Exact only when no memoized call is on the way; the walk covers the rest, and the
  constant remains its fast form.

## Testing

- Core: the table's rows and exclusions; a summary equal to the evaluation's events, checked by a closure parse
  that records calls and expectations at every guarded alternative of the corpus where the guard rejects.
- Parity, setting on and off, every backend: values, syntax errors (position, expected, messages), recovered errors,
  compute units, memo statistics (Document and engine), and the nesting-limit outcome at, below and one past the
  limit, over the equal-units corpus and the hostile inputs; limit checks at every unit count around a reuse.
- Mutants, each killed: a skip without the depth check, without one expectation, with a set one character short,
  with a memoized call counted as plain; a reuse with `G = F` across records, inside a growth, from a lookahead
  slot, across a check point, and without the units.

## Limitations and Open Questions

- The protocol number of the generated libraries.
- The bound on the walk's size per skip: a summary with many memoized calls may cost close to the evaluation. The
  dispatch pass may refuse a summary above a size, which changes no outcome.
