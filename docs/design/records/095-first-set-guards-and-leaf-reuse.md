# 095. First-Set Guards and Leaf Reuse

- **Status**: Accepted
- **Author**: @ornew
- **Date**: 2026-12-13

## Summary

Two analyses of the middle end remove work that every backend repeats today, while the value, the errors, the
compute units, the memo and the nesting-limit outcome of every parse stay those of the plain evaluation. The memory
count stays that of the plain evaluation too, except that leaf reuse counts its slots, storage of its own.

- **First-set guards** (G530). A guard today skips an
  alternative only when the alternative must begin with one terminal. The analysis generalizes the first terminal
  to a **first set** and a **failure summary**: the characters that can begin the alternative, computed through
  sequences, options, repetitions, choices and calls, and the fixed events that its evaluation makes where the next
  character is outside the set (the calls it enters, the expectations it records, the depth it nests). A skip makes
  exactly those events.
- **Leaf reuse** (G540). A rule that the parse does not
  memoize is evaluated again after every backtrack. For a **leaf rule** (no variables, no recursion, no recovery,
  no repetition whose walk keeps state, calling only leaf rules), a parser keeps the last evaluation of each rule and answers a later call at the same
  position from it, counting the units of the evaluation again, when it can prove that the expectations and the
  farthest position the evaluation would record are already recorded or would be dropped.

The analysis is one module of the Core IR package: the `First` attribute of a node and the leaf policy of a rule,
which every backend reads: the closure, the virtual machines (through Flow IR), and generated Go and TypeScript. The deterministic
counters of the closure backend attribute to these two cases 3 to 21% (first-set) and 8 to 20% (leaf reuse) of the
node evaluations on the language corpus; the second share counts rules with scan sites, such as `ws`, which leaf
reuse excludes (Leaf Reuse), so it bounds what reuse can save, and the share without them is measured before reuse
is built. Both are settings of record 080, on by default once their parity tests pass.

(Amended 2026-12-22: the measurement of the leaf share rejected leaf reuse, as Decision 2 provides for. Slots
would answer at most 2.2% of the rule evaluations of the corpus samples, and 0.14% of the work by the evaluations
nested in them ([log 218](../../optimizations/logs/218-leaf-reuse.md)). Leaf reuse, its setting `leaf-reuse`, its
mechanism G540 and the leaf policy of rules are not built; the sections on them below stay as the design that was
measured.)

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

The analysis of the Core IR package computes `First`, the single terminal that a node must begin with, through the
first item of a sequence, captures, texts, discards, terminal regions and calls of rules other than a leader or an
Operators Rule. The pass `guards` copies it to `Alt.Guard`; the same package lists the calls on the way to the terminal and finds the
guard through leading trivia. The pass `dispatch`, in the Flow planning package, decides per lowering which guards a
table keeps and what their skip makes. The skip records the
terminal's expectation; under logical units it makes the effects of the calls on the way: one unit for each call of
a rule the parse does not memoize (`SkipUnits`), and for a memoized rule the memo protocol of the call
(the chain walk of the Go library: the unit, the key, the seen mark, an answering entry or a stored failure). The
closure refuses a skip that passes a memoized rule under limit controls; the virtual machines keep only the guards
whose skip makes no call.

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
  the outcome of the nesting limit and of every limit check but the memory limit (below), and the trace of a parse that observes, and the memo, with or without limit controls: the memo is observable in every parse, through the
  nesting limit (a call that the memo answers does not nest) as well as through the units and the memory count with
  limit controls and through a Document (owner decision; leader ruling on the rule below). The specification
  (spec/runtime/parsing.md, Evaluations of Rules) states it: "A skip leaves the memo as the evaluation that it skips
  would leave it, with or without limit controls. With limit controls it also counts the compute units of that
  evaluation. A parser that cannot do both evaluates the alternative." The proof of interruptions
  (spec/proofs/interruptions.md, rule (B)) relies on it: "A parser that skips an alternative without evaluating it
  leaves what a parse can observe as the evaluation would have left it: it counts the events that the evaluation
  would have counted, and it stores what the evaluation would have stored wherever the memo is observable, as it is
  through the units in every parse with limit controls." Traces and profiles differ only by the skipped calls
  themselves. A leaf reuse leaves the memo as the evaluation does because a leaf's evaluation makes no memo effect:
  no rule it calls is memoized in an ordinary parse, and Documents evaluate every leaf call.
- The memory count of a parse is that of the plain evaluation, plus the slots of leaf reuse where it is on (Leaf
  Reuse): the outcome of a memory limit differs only for a parse whose count is within the size of the slots of the
  limit.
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
- Reuse in Document parses, streams, parses that insert missing tokens and observed parses (Leaf Reuse). The
  first-set skips apply in every parse, Documents, streams and parses that insert missing tokens included (Guards).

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
| Capture, text, discard, `#atomic` (a terminal region) | That of the expression | That of the expression |
| Call of a rule at no binding level | That of the rule's body, which must fail | Enters the call, then the body's events; fails |

Every other expression has no first set, and neither has an expression that contains one in a place that the
outcome reaches: a lookahead, a predicate, a binding, an action, a cut, an anchor, an expression with an `@`
attribute, `#recover`, `#missing`, `#stream`, a call of a leader or an Operators Rule, a call with a level, a call
whose body can succeed outside its set, and a repetition that is a skip-run site, a run site or a scan site, whose
walks keep records. The outcome stops at the first item of a sequence that fails, so what follows it is not
constrained: `("-" / "+")? [0-9] rest` has the set `-+0-9` whatever `rest` is.

Nor has an outcome whose way takes storage that its failure does not give back: an expression that succeeds before
the failure and builds a value (a repetition of no iteration, an empty literal, a text or a terminal region, a sequence once its first item has succeeded) or writes a capture. A sequence that builds its value
takes the storage of its elements once its first item succeeds, on every backend, so one whose first item fails
takes nothing. Such storage is counted toward `Memory` and kept after the failure, so a skip that made none would
change the count. On the corpus grammars (the module of the default compilation), 5783 of the 5790 alternatives
whose outcome is a failure keep their first set, all 5208 guards of a first terminal, and 128 of the 130 line bodies
of Operators Rules. Storage events in the summary, replayed by every backend, were rejected for that share: the rule
keeps the summary independent of how each backend stores values.

A failure counts its calls up to 2^30 and has no first set beyond: the calls can double with each rule
(`r_i <- r_{i+1}? r_{i+1}`), and the count saturates rather than overflow. This bounds an integer, not the cost of a
skip.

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
	// Steps are the events: an expectation recorded (Rule < 0, Frame nil), a capture frame taken (Frame) or a
	// call entered (Rule >= 0), whose body fails with Body, the failure of the rule's body, shared by every
	// call of the rule.
	Steps []FailStep
	// Exps are the expectations recorded at the position, in the order they are first recorded, without
	// duplicates, the calls' included.
	Exps []ExpID
	// Calls is the number of calls entered, the calls' own included; Depth the largest number of calls of
	// recursive rules (Policy.Rec) nested on the way, which must stay within the nesting limit, and the
	// levels of the call stack that the way takes (record 094).
	Calls, Depth int
	// Memo reports that a call on the way is of a rule that ordinary parses memoize; DocMemo, of a rule that
	// Documents memoize (Policy.Memo), so DocMemo holds wherever Memo does.
	Memo, DocMemo bool
	// Decodes reports that a terminal of the failure decodes the character; Lits are the first characters
	// of its literals that compare bytes. They give the input that the failure examines.
	Decodes bool
	Lits    []rune
	// Frames reports that the failure takes a capture frame: the element frame of a repetition with a scope
	// of its own whose first element the fixed path enters (a Frame step, in order with the other steps),
	// or the frame of the body of a rule called on the way that has a scope of its own (taken by the call).
	Frames bool
}

// FrameTake is the element frame of a repetition: its slots, and whether a frame of no slots is a frame
// of its own (FreshFrame) rather than the shared empty frame, which is no take.
type FrameTake struct {
	Slots int
	Fresh bool
}

type FailStep struct {
	Exp   ExpID
	Rule  int
	Body  *Fail
	Frame *FrameTake
}
```

The first terminal of today is the case whose failure is a chain of calls ending in one expectation (a
**chain**). The list of the calls on the way and `First.Exp` are replaced by the summary. The trivia guard keeps its terms, each the `First`
of a literal or a class.

The set is computed by a fixpoint over the rules as `First` is today: a rule whose set is being computed has none
(a left call cycles through a leader, which has none). The summary of a rule is computed once and shared, so a
summary is a tree of size linear in the rules it reaches. A call of a rule `r` contributes a depth of one where `r`
is recursive, as the evaluation's `Enter` does.

### The Interface of the Consumers

The virtual machines (counted guards and first-byte dispatch) and the fast tier of the generated Go recognizer
(record 092) read the analysis and compute none of their own:

- **Summaries as a table.** The Flow lowering flattens the summaries of a program into one table indexed by
  integers, with no pointers: an entry is `{Steps, Exps, Calls, Depth, Memo, DocMemo, Decodes, Lits, Frames}` and a step is an expectation, a frame take
  or a call with the index of its body's entry. The order is stable: the rules in declaration order, and in each the
  alternatives in order, so a grammar change moves only the entries it touches. A primitive of Flow IR names an entry; the
  bytecode keeps the table as a section of its own once the virtual machines run the walk.
- **No site walks.** A summary never starts the walk of a scan site, a run site or a skip-run site, not even a walk
  of no iteration: a hot site may make or take a record on such a walk, which changes the units of later walks, so
  a skip over it would be observable. A repetition that is a site has no outcome, so neither has an alternative
  whose outcome reaches one, and an alternative has a `First` only where its outcome starts no site walk. Every
  consumer reads this one fact: the skips of this record and the decisions of the fast tier of the generated Go
  recognizer (record 092) alike. The sites are numbered before the Core module is analyzed, and the verifier
  recomputes `First` from the module, so a site numbered later makes the attribute stale and is rejected.
- **The constant case.** An entry that calls no rule the parse memoizes (`Memo` false outside a Document, `DocMemo`
  false in one) is a constant: `Calls` is every unit of the skip and `Exps` every expectation, so a guard may carry
  them inline. Only the other entries need the walk, which has a path for the Document's store (Guards). Each entry
  carries, per summary node, whether some terminal under it decodes the character, and otherwise the first
  characters of the literals under it, from which the walk computes the examined input of the entries it stores.
- **Depth.** `Depth` is the peak number of nested calls that count toward the nesting limit (calls of recursive
  rules) that the failing evaluation reaches. It needs no check of its own: a skip whose summary has `Depth` above
  zero makes its calls through `SkipFail` (Guards), whose replaced body keeps the invocation's entry, which checks
  the nesting limit at the call where the evaluation's does.
- **Recursion of the walk.** The walk recurses along the summary tree, whose depth is at most the number of rules
  (a summary never enters a call of a rule already on its way), so it is bounded by the grammar, not the input.
- **Start sets.** The Core IR package gives, from a fixpoint over the rules, the set of characters that can begin a match of
  any expression and the **null set**: the next characters, and the end of the input, before which it can succeed
  without consuming input. It is defined for every expression, lookaheads and anchors included: a positive
  lookahead adds the condition of its body's set, a negative lookahead of a literal of one character, a class or
  `.` removes those characters from the null set, `$$` gives only the end of the input, and where no refinement is defined the
  expression is taken as able to begin with, and to succeed empty before, any character. A guard needs a failure,
  so `First` is defined only where the outcome is one; dispatch over option exits and nullable alternatives reads
  the start set.
- **Lead bytes.** One helper of the Core IR package gives the bytes that can begin the UTF-8 encoding of a member,
  split into **exact** bytes (an ASCII byte, which decides membership alone) and **maybe** bytes (the lead byte of a
  multi-byte member, which needs the test of the character), and whether the end of the input is in a null set. A
  set holding U+FFFD includes every byte that can begin an invalid sequence (0x80-0xC1, 0xF5-0xFF and truncated
  leads) as maybe bytes, since the input decodes such a sequence as U+FFFD; a case-insensitive literal gives both
  cases.

### Guards

The pass `guards` sets `Alt.Guard` to `First` where the summary is a chain of calls ending in one expectation: the
guards of today, less those whose chain passes an inlined call (a `Nest`), whose scope no summary describes. A new Core pass, `first-sets`, runs after `trivia-guards` and gives its guard to every
other alternative whose outcome is a failure and that has neither a guard nor a guard through trivia (the guard
through trivia stays the more precise one). With `first-sets` off the module is the one of today. The pass `dispatch`
decides, per lowering, what the skip makes, by the summary:

- **The constant skip.** A summary that calls no rule that the parse memoizes (`!Fail.Memo` outside a Document,
  `!Fail.DocMemo` in one), calls no recursive rule (`Depth` zero) and takes no capture frame (`!Fail.Frames`) is a
  constant: the skip
  records `Exps` at the position (dropped where the parse is silent, `Silent > 0`, and before the farthest failure,
  as `Expect` drops them) and counts `Fail.Calls` units as one sized event followed by a check, as `SkipUnits` does
  today. The evaluation checks at every unit it spends, so the skip's check comes after the units where the
  evaluation's would have come among them: the overshoot past the check point is bounded by the sized-event clause
  of the interruption proof (its rewrite at c55ea16e6, on docs/proof-interruptions-rewrite), on which this
  depends. `Fail.Calls` can grow exponentially with the nesting of rules (a fixed path whose rules each call two
  rules on it before failing), so the clause must bound the event by its size, not by a constant.
  On a virtual machine the constant skip also replays the machine's requests of the calls on the way (below).
- **The walk (`SkipFail`).** Every other summary is skipped by `SkipFail`, a function composed in Exec IR and
  printed for the engine, the Go library and the TypeScript library, as the call protocol is: it is the call
  protocol of each call on the way with the rule's body replaced by the walk of the call's summary node. Each call
  therefore counts its unit and its key, checks the units and the nesting limit, marks a first call seen, looks up
  the memo and the contexts of left recursion, isolates its expectations and stores its failure exactly where the
  evaluation's call does, with or without limit controls; a call that an entry answers ends its part of the walk
  with the entry's expectations. The replaced body is the invocation of the rule with the evaluation of its body
  left out: it takes the frame of the rule's scope, enters a recursive rule (the nesting check), records the
  examined input of the terminals under the call (below), makes the summary's steps in order (each expectation
  into the call's record, each element frame through the parser's own frame request, each call on through
  `SkipFail`), and gives back the frames and leaves the rule as the invocation does on a failure. Whether it enters
  is decided by the rule's `Rec` attribute, through an operation of its own or a mapping of the engine's that is
  split from the cyclic-rule test: the engine's printed form takes every rule as cyclic, so a walk that entered by
  that test would enter a level at every call on its way. It does not count
  the body as evaluated. The entries it stores count toward `Memory` as the evaluation's would. The memo's answer is the
  failure that the evaluation would compute, so the expectations recorded are `Exps` either way.
- **The call stack.** Record 094's stage 6 counts the call stack as a working stack on every backend, each
  nesting level once at its peak and independently of how deep calls run: the TypeScript library's peak of
  nesting, whose growth charges a level's bytes, and, once stage 6 adds them, the counts of the engine and the Go
  library, tied to the entry of a recursive rule (the engine's enter operation and the Go library's depth entry);
  the virtual machines count it the same way, the peak of the nesting times the grammar's static bytes of a level.
  The levels are those of the nesting of recursive rule calls, the nesting limit's, so on every backend a skip's
  effect on the call stack is the level peak that the summary's `Depth` gives: a skip whose fixed path nests calls
  deeper than the peak that the parse has reached raises the peak exactly as the evaluation would. The walk raises
  it through the invocation's entry that the replaced body keeps, at each call whose rule is recursive, as the
  evaluation does; the constant skip has `Depth` zero and takes no level. This is the same principle as the
  capture frames and the recursive virtual machine's registers: every working request of the evaluation's way is
  made by the skip.
- **Capture frames.** A skip takes the capture frames that the evaluation takes on its fixed path, in the same
  order and sizes, through the same requests (`ScopeFrame` of the rule's scope and of each element scope), and
  gives them back where the evaluation does: with the frames of the call that took them, at the call's end. The
  capture-frame stack (the engine and the Go library by default) then grows, chunk by chunk, exactly as the
  evaluation grows it, and the frame slab of the Go library's reference build and the TypeScript library's
  allocations count each request as the evaluation's does. The frames are taken in the replaced body, so the
  constant skip is only for summaries that take none (`!Fail.Frames`). The typed forms free the rule's frame where
  the typed invocation frees it (`FreeFrame`), so the lists of closed frames that later requests take from are the
  evaluation's. Replaying the requests, rather than growing the stacks to a
  static peak, keeps the chunk ends where the evaluation has them: a frame that does not fit the rest of a chunk of
  slots starts a new chunk, so the count depends on the order of the requests, which the summary keeps. The frame
  of a line of an Operators Rule, and of its parts, is made by the line around a skipped match (Lines of Operators
  Rules), and a summary enters no Operators Rule, so no skip takes such a frame.
- **Documents.** A Document parse takes every first-set skip, as the owner's decision of 2026-12-13 asks of a
  skip that is unobservable. A summary with `DocMemo` is walked through the Document's
  store by `SkipFail`, whose calls run the Document's call protocol: each counts what a call counts in a Document
  parse (one unit, and its key where an ordinary parse memoizes the rule; a transient rule's key is Document work),
  under the protocol's key, which for a transient rule is a run-time value of the Document, and a call that a kept
  entry answers counts that, extends the enclosing examined range by the range that the entry recorded, as the
  protocol's reuse does, and ends its part of the walk; whether an entry made in a silent context answers a call
  follows the protocol's lookup rule; and every other call stores, through the Document's
  store and under its policy for transient rules, the entry that its evaluation would store, which is static but
  for its examined input: the failure, the summary's `Exps` under that call, the call's silence, and the examined
  range from the position to the end of the input that the terminals under the call examine there (the decoded
  character where one of them decodes it, and otherwise the furthest byte that the literals under it compare, as
  `MatchChar` compares them). The guard has read that input already, so the walk computes the range from the
  summary's flags without reading more. An edit that touches the range invalidates the entry as it would the
  evaluation's.
- **Insertion and observation.** A parse that inserts missing tokens takes every guard, the chain guards included,
  which it keeps none of today. The outcome of an expression that reaches `#missing` is undefined, so no guarded
  alternative or line has a literal on its failure path that the parse could insert, and every rule on the path
  fails there as in a parse that inserts nothing; the memo key of a call under insertion is the call protocol's.
  An observed parse takes a guard and reports each call that the skip passes over exactly once, as a
  `TraceSkipped` event (`flow.observeSkip`) at the call's position and depth, in the walk's order: the calls are not
  made, so the skip variant of the call protocol leaves out its traced path and its enter, exit and memo-hit
  events. A constant skip reports the calls of its summary the same way.

A skip counts its units where the evaluation counts them in the walk: per call, through the protocol, with the
protocol's checks, so the units between two checks are those of the evaluation, within the bound K = max(4096, A)
of [Checks and Interruptions](../../../spec/runtime/parsing.md#checks-and-interruptions). The constant skip counts
its units as one sized event followed by a check (The constant skip), whose overshoot the sized-event clause
bounds. No summary is refused for its size.

The walk is the skip of the guards ([M010](../../optimizations/mechanisms/M010-first-character-dispatch.md)), not a
part of `first-sets`: a chain is a summary, and the walk of a chain is what the Go library makes
today. The closure takes it for the memoized chains that it refuses today, a change of
M010's eligible subset in the closure that log 217 counts. With `first-sets` off, every backend skips the chain
guards with the walk; the parser differs from that of `first-sets` on only in the alternatives that the pass
`first-sets` guards.

A guard examines what the evaluation of its alternative would examine, so that a Document records the same examined
input (`ChoiceRead` already keeps this for one terminal). `First` records whether a terminal of the summary decodes
the character (a class, `.`, a literal compared in code points or beginning with U+FFFD). The guard of a set then
decodes the character and tests the set. A set of literals only is tested on the byte at the position where every
literal begins with an ASCII character (each literal compares that byte alone, and a byte at or above 0x80 is in no
such set), and otherwise literal by literal with `ChoiceRead.Literal`, which compares as each literal does.

Each backend takes the guard where it takes today's:

- **Closure.** The guard of a set tests the character as above. The walk is the engine's printed `SkipFail`, a function
  of the engine's parser state shared with the virtual machines, replacing the refusal of `SkipGuarded` for memoized
  chains.
- **Flow IR.** `flow.guardFails` takes the set's class (the lowering registers a set class in the program's
  classes); the skip records `Exps` with one `flow.expect` each, and `flow.skippedCalls` takes the summary instead
  of the list of rules. The recursive and iterative VMs lower both with their existing instructions (a set class is
  a class) and take every summary, the constant ones and those of `SkipFail` alike, as wide as the other backends.
  The VMs count their call stack by the level peak (The call stack, above), which a skip raises through `Depth` on
  the walk's entries of recursive rules; the iterative VM's call frames count nothing beyond it. A call that the
  recursive VM makes also takes the registers of the callee's body from its register banks, which grow by chunks
  and keep their count. That VM's skip replays these requests for every call on the fixed path, in its nesting
  order (the registers taken at the call's entry and dropped at its end), for the constant skip as for `SkipFail`,
  whose walk calls the machine's request at each call it passes. So a skip that reaches a nesting deeper than the
  parse reached before grows the banks and the level peak as the evaluation would, and `Memory` stays exact, by the
  principle of the capture frames.
- **Generated Go and TypeScript.** The printed skip of a summary that needs the walk is a call of the library's printed
  `SkipFail` with a static table of the summary; a constant skip is `SkipUnits(Fail.Calls)`, as today. The Go
  library's hand-written walk of chains is replaced by `SkipFail`.

### Lines of Operators Rules

The lines of an Operators Rule are not alternatives of a choice, so no guard of today covers them. Their guards are
a second consumer of `First`: `First` stays the one fact, and the two consumers are separable optimizations with a
setting and a mechanism each (record 080): `first-sets` (G530) for the alternatives of choices and
`operator-line-guards` (G580, with its own page in the catalog) for the lines. They are not record 087's mechanism C,
the table from the next character to the lines of a list behind the setting `operator-dispatch`, which stays that
record's.

The pass `operator-line-guards` runs after `first-sets` and visits the lines of every Operators Rule: an operand line,
a prefix line and an operator line that follows an operand (infix and postfix) gets a guard, `OpLine.Guard`, its
body's `First`, where the outcome of its body is a failure. The skip line is not guarded and has no decision: its
body is the trivia of the rule, which it may match empty.

The guard is tested at the head of the line's evaluation and replaces only the match of the line's body. Everything
the evaluation of the line does around the match still runs: the frame that the line opens (its scope, or the
shared empty frame), the entry of the line, the carry of record 087's mechanism B and the restore of the frame after
the failure. So the frame storage and the `Memory` count are those of the evaluation, and the guard makes no state
of its own. A match that the rule carries from an earlier attempt (mechanism B) is never guarded: it is not
evaluated. Where the guard rejects, the skip makes the events of the summary, as an alternative's skip does, and
the line fails.

Line guards apply in every parse, as the guards of alternatives do (Guards): a Document parse walks a summary with
`DocMemo` through its store, and a parse that inserts missing tokens takes them, since no failure path reaches
`#missing`. Every other condition of the guards of alternatives holds unchanged: the guard examines the input as the evaluation would (Guards); an observed parse
reports the skipped calls (`flow.observeSkip`); the guard reads the next character as the evaluation's first
terminal does, with the maybe bytes of the lead-byte helper and the bytes that decode to U+FFFD as members where
the set holds them; the nesting limit is checked by the protocol of the walk; and the summary starts no site walk (The Interface
of the Consumers). The interpreter of the Operators Rules in the libraries and the static form of an Operators Rule
that a generated parser prints take the guard at the same place, so both make the same events.

### Leaf Reuse

A **leaf rule** is a rule that no ordinary parse memoizes (`!Policy.Memo || Policy.Transient`), that is not a
leader, not on a cycle of the call graph (`!Policy.Rec`), reads no variable (`Policy.Vars` empty), has no
`#recover`, `#missing` or `#stream` in its body, has no unbounded repetition (a scan included) in its body, is no
Operators Rule, and calls only leaf rules. A value-free twin is a rule of its own, a leaf by the same conditions.
The analysis marks them `Policy.Leaf`. The unbounded repetitions cover the scan, run and skip-run sites, and also
the threshold rules (record 097): a rule that is not scan-only and whose body has an unbounded repetition, a
`#recover` or an Operators Rule, such as `w = ("  " @error("pair"))*`, which has no site. A threshold rule stores a
memo entry after a long evaluation, which a reuse would leave out, so the units would depend on the setting
`leaf-reuse`.

`Policy.Leaf` and every fact derived from `First` are computed on the numbered module, after the sites are numbered
(the build of the Core IR numbers them before the analysis runs), never on the structural module of the checks, on
which every repetition reports no site. The verifier recomputes `First` and the leaf flag from the module it
verifies, so a leaf flag on a rule with a site, or a `First` that reaches one, is rejected.

The sites are excluded because their walks keep state that decides their units: a site that is hot, or that has
records after its threshold, counts a walk differently from a cold one, and the walk makes records and memory of
its own. A reuse would replay the units of one walk and make no record, while the evaluation would walk the site in
its current state: with `start <- ws "a" / ws "b" / ws "c" / ws "d"` and `ws <- [ ]*`, on 40 spaces and `d`,
the plain parse counts the later walks of the hot site at about its threshold and makes its record, and a reuse
would count about 41 units each and make none. A slot whose validity followed the state of the sites would
duplicate the scan mechanism, which already makes such leaves cheap; the first-set table excludes the same sites.
So `ws` of most grammars, a scan site, is no leaf. Before leaf reuse is built (step 3), the deterministic counters
measure what remains: the evaluations of leaf rules without sites that a slot would answer, on the corpus. Leaf
reuse is built only if they show a real benefit; otherwise it is dropped, and the first-set guards stand alone
(Decisions).

A parse with the setting `leaf-reuse` keeps one **slot** per leaf rule: the position, success and end of the rule's
last evaluation, its value, the compute units it counted, the storage it counted toward `Memory`, the farthest
position after it, the **record** it was made in, and whether it was made while the parse was silent
(`Silent > 0`: inside a lookahead or the `skip` of an Operators Rule, where `Expect` records nothing). A call of a
leaf rule at the slot's position is answered from the slot when all of these hold:

1. **Expectations.** The evaluation would record nothing new. Let `G` be the farthest position of the current
   record and `F` the slot's farthest position. Either the parse is silent now (the evaluation records nothing), or
   the slot was made while the parse was not silent and `G > F` (every expectation the evaluation records is at or
   before `F`, so before `G`, and dropped), or the slot was made while the parse was not silent, `G = F` and the
   slot was made in the current record (the record's set at `G` only grows, and holds what the evaluation recorded
   there). A slot made while silent recorded nothing, so it tells nothing about what a call outside silence records,
   under either disjunct: with `A <- &(id "=") id ":"`, the slot of `id` is made inside the lookahead, where it
   recorded nothing, and the call after the lookahead must record its expectations.
2. **Limits.** The units counted after the reuse stay at or below the next point where a check acts
   (`UnitsCheck` of the Go library: the compute limit and the next observation of the context and memory), so no
   check inside the evaluation would have stopped the parse or observed anything.
3. The call is not inside a growth of left recursion that the rule's value could read: a leaf rule calls no leader,
   so this holds for every leaf.

The answer sets the position to the end, returns the value, counts the units again and makes the evaluation's
`Memory` count again (owner ruling: exact replay), in two parts:

- **Retained storage.** The storage that the evaluation took into use and keeps (nodes, values, lists, fields, and
  storage like them) is replayed request by request. Where storage is counted by chunks, the count of a request
  depends on where the chunk stands, so a slot keeps the evaluation's requests to each chunked store in order, the
  size of each, and the large requests apart, and a parse with reuse counts each chunked store by a **shadow** of
  it: a simulation of the store that follows every request, real and replayed, in order, under the store's rules,
  independently of the real fill. The rules differ by store:
  - the node slabs of the engine and of the generated Go library take one node per request from fixed chunks, so
    the shadow is a fill count;
  - the pointer and field slabs of the engine and of the generated Go library take a request whole from the current
    chunk, drop the rest of the chunk when it does not fit and start a new one, and give a request above a quarter
    of a chunk storage of its own, counted by its size;
  - the typed arenas of the generated Go library follow the same three rules with chunks that are fixed or that grow
    with the elements before them;
  - the TypeScript library counts each allocation by its size and has no chunks, so a replay adds the sizes, through
    the same function as the evaluation (`allocValue` for values), which also adds a value's size to the bytes of
    values that a stream retires; a parse with reuse is no stream, so that count is never read there, and the
    replay keeps it the plain parse's all the same.

  The count of each store is that of its shadow, so it is the plain parse's, whatever the real store holds: two
  replayed lists of k elements where the chunk has r free, k ≤ r < 2k, waste r − k in the shadow as in the plain
  parse, and every later chunk end stays where the plain parse has it. The cost, only in a parser built or
  generated with the setting: a shadow position per chunked store (and the size of its chunk where chunks grow),
  updated by every request of the store beside the real position, and the slot's list of requests, a few for a
  leaf.
- **Working stacks.** The working stacks (the capture-frame stack, and the register banks of the recursive virtual
  machine; a leaf calls no recursive rule, so it takes no level of the call stack) are counted by their high-water capacity, which grows only when they first grow; the evaluation's delta does
  not include their growth. The slot keeps instead the peak that the evaluation reached on each stack, relative to
  the depth it started at, and a reuse grows each stack to at least the current depth plus that peak, exactly as the
  evaluation would, which counts what that growth counts and nothing where the stack is already large enough. The
  peak is the evaluation's own, not a static bound of the rule: a leaf calls only leaves, so a static bound exists,
  but a path of the leaf that does not reach it would make a reuse count more than the evaluation.

The slots themselves are storage of the parse, counted once when the parse takes them into use (one slot for each
leaf rule, a constant of the grammar and the backend). So the `Memory` count of a parse with reuse is that of the
parse without it plus the slots, at every point of the parse, and a memory limit stops a parse with reuse where it
stops the parse without it, or, by the size of the slots, earlier.
Otherwise the call evaluates the rule and overwrites the slot.

A **record** is the expectation record that `Isolate` opens (a memoized call, a label, a recovery): every record
gets a new number when it opens, from a counter of the parse that only grows, and the number of its parent comes
back when it closes, so a closed record's number never comes back. Within one record, the farthest position only
grows and the set at it only grows (`Expect`, `MergeExpected`), which is what condition 1 relies on; a record that
closes may have dropped or renamed expectations (a label replaces them with its message), so a slot made in a
closed record is not reused for `G = F`. `ExpMark` keeps the parent's number; it narrows `Far` to 32 bits
(positions are below 2^31) so the mark stays three words. The numbering is part of the setting: a parser built or
generated without `leaf-reuse` has the `Isolate` of today, with no counter and no number in its mark, so the
setting costs nothing where it is off.

The value is shared, as a memo entry shares it, and whether two calls return one value is not observable. A leaf
rule recovers no error, inserts no token and builds no stream element, and it does not nest, so the nesting limit
does not depend on reuse. The slot is no memo entry: it changes no seen mark, no counter of the store policy and no
stored result, so the units of later calls do not depend on it.

A slot keeps the value in the form and with the ownership in which the backend's memo entry keeps a result of the
same rule, so it never points into storage that a later evaluation reuses:

- **Engine (closure and VMs) and Go Node parsers.** The node as the rule returns it, a node of the slabs of record
  091 (with its capture side record when it has captures), which the parse never reuses; the slot marks it shared as
  a memo entry does, so that the caller treats it as a result handed out before. Capture frames are the working stack
  of the call and never in a slot: the call's result is its value, not its frames.
- **Typed Go (`ParseValue`).** The typed value of the rule in the form its memo entry keeps it: a string node by
  its match cell (record 090), which keeps the published copy, so a value handed to the result twice is one value;
  objects and lists of the per-parse slabs. Storage that the typed library rewinds or reuses within a parse (its
  scratch, which a memo entry never keeps either) is never in a slot. The generated slot type is per rule, typed
  with the rule's value type.
- **Recognize and value-free twins.** No value: the slot keeps the end, success, units, storage, farthest position,
  record and silence only.
- **TypeScript.** The value as the TypeScript memo keeps it.

Documents, streams, parses that insert missing tokens and observed parses evaluate every leaf call: a Document
memoizes transient rules and records the examined input, a stream drops input and raises its limit with each
demand, insertion changes the result of a rule by the insertions on the path, and an observed parse reports every
evaluation.

Each backend:

- **Closure.** The builder wraps the call of a leaf rule in the slot test when the setting is on; a build without
  it has no test. The slots are an array of the parse, sized by the leaf rules.
- **Flow IR and the virtual machines.** The call of a leaf rule lowers to `flow.leafReuse` / `flow.leafKeep` around
  the call (or around the inlined body), so the VMs and the generated parsers share one lowering. The operations
  reach the bytecode as two instructions, `LEAFREUSE` (answer the call from its slot or fall through) and `LEAFKEEP`
  (store the evaluation in the slot), with the rule's slot index as their operand: the instruction-set version
  becomes 57 and `spec/bytecode/README.md` documents both. A module lowered without the setting has neither
  instruction.
- **Generated Go and TypeScript.** The libraries implement both operations; a parser generated without the setting
  leaves them and the record numbering out of its embedded library (used library features,
  [G250](../../optimizations/mechanisms/G250-used-library-features.md)).

### Settings

The flags follow record 080:

| | `first-sets` | `operator-line-guards` | `leaf-reuse` |
|:--|:--|:--|:--|
| Kind | setting (pass): a Core pass | setting (pass): a Core pass | setting (backend): a choice of the step that makes each backend's parser (the closure builder, the Flow lowering that the VMs and the printers read) |
| Mechanism | G530 | G580 | G540 |
| Default and profiles | on; `speed`, `memory` and `size` on | on; `speed`, `memory` and `size` on | on; `speed`, `memory` and `size` on |
| Objective | `speed`: parse time, through fewer evaluations | `speed`: parse time, through fewer line matches | `speed`: parse time, through fewer evaluations |
| Backends | closure, recursive VM, iterative VM, Go Node, Go recognizer, typed Go, TypeScript | closure, recursive VM, iterative VM, Go Node, Go recognizer, typed Go, TypeScript | closure, recursive VM, iterative VM, Go Node, Go recognizer, typed Go, TypeScript |
| Witnesses | corpus cases of the grammars of the measurements with unguarded first sets (`python`, `typescript`, `duckdb`), per backend, registered with the flag | corpus cases of the grammars with Operators Rules whose lines fail at their first character (record 087's measurements), per backend | picked after the measurement of the leaf share (Leaf Reuse), per backend |
| Off form | the chain guards, skipped with the walk (Guards) | every line matched | every call of a leaf rule evaluated, `Isolate` without numbering |

Both are on in every profile once their parity tests pass (owner decision). With `leaf-reuse` on, the `Memory` count of a parse is
the count without it plus the storage of the slots: the slots are real storage, and an optimization that keeps
storage of its own counts it (leader ruling, pending the owner's confirmation). The units, the farthest position,
the expectations and the memo stay exact, so the only visible difference is the outcome of a parse whose count is
within the size of the slots of its memory limit. The `memory` profile keeps them: a
first-set guard allocates nothing, and the slots are one per leaf rule, a constant of the grammar, while each reuse
saves the storage of an evaluation. The `size` profile keeps them as well, at the cost of the guards' set classes
and summaries and the slot tests; logs 217 and 218 measure every axis of record 080 (time, allocations, bytes
allocated, retained memory, generated code size, compile time) with each flag on and off, and the decision of a
profile is revised there if one of them grows out of proportion. The logs carry the **Decides** lines:
``- **Decides**: `first-sets` adopted, `operator-line-guards` adopted`` and ``- **Decides**: `leaf-reuse` adopted``.

Bisection numbers the decisions per site (`Ctx.Allow`):

- `first-sets`: one decision for each alternative that the pass would guard, in the order of the rules and, in a
  rule, of the alternatives as the pass visits them, the alternatives inside the bodies of the lines of an Operators
  Rule included, in the order of its lines. A skipped decision leaves the alternative without a guard, as with the
  flag off.
- `operator-line-guards`: one decision for each line that the pass would guard, in the order of the rules and, in an
  Operators Rule, of its lines (the operand lines, then the operator lines by declaration). The skip line has no
  decision. A skipped decision leaves the line without a guard.
- `leaf-reuse`: one decision for each leaf rule, in the order of the rule table (twins after the rules), asked once
  per compilation and backend by the step that makes the backend's parser. A skipped decision leaves that rule
  without a slot: its calls are evaluated, and the slots of the other rules do not depend on it.

### Specification

`spec/runtime/parsing.md` changes in these places:

- The skip paragraph at the end of [Evaluations of Rules](../../../spec/runtime/parsing.md#evaluations-of-rules)
  replaces the single terminal with the first set and the failure defined above, and states the walk for memoized
  calls on the way.
- The memo after a skip, with or without limit controls, in four places: the rule of the skip and the paragraph on
  what the memo is observable through, at the end of Evaluations of Rules; the paragraph of
  [Compute Units](../../../spec/runtime/parsing.md#compute-units) on skips; and the bullet of
  [Memoization](../../../spec/runtime/parsing.md#memoization) on traces and evaluation counts. Each says that a
  skip leaves the memo as the evaluation would, with or without limit controls, because a call that the memo
  answers does not nest (the bullet on the nesting limit in Memoization). The sentences are those of the
  rewrite of the proofs of errors and interruptions (spec/proofs/interruptions.md, rule (B)), which this record
  depends on. The proof and this record are consistent; they do not share sentences, and the specification has one
  wording, which either branch brings first.
- A paragraph after the skip allows the guard of a line of an Operators Rule: the guard skips only the match of the
  line; the frame of the line, its entry and the carry are still made; a carried match is never guarded.
- A new paragraph after the skip defines leaf rules and allows reuse with exact replay; the first exception
  ("evaluated as often as its calls are evaluated") refers to it.
- [Compute Units](../../../spec/runtime/parsing.md#compute-units) and
  [Memoization](../../../spec/runtime/parsing.md#memoization) name reuse beside skipping among what a parser may do
  without changing the units, and among what can make traces and evaluation counts differ.
- [Memory Limit](../../../spec/runtime/parsing.md#memory-limit) counts the slots of leaf rules and states that an
  optimization that keeps storage of its own counts it, and the leaf paragraph counts the storage of a reused
  evaluation again.

### Compatibility and Backend Support

No grammar, value, error or unit changes. The generated libraries gain `SkipFail` and the leaf slots, so the
library protocol changes: protocol 66 for the first-set and line guards (step 2), and protocol 89 for the leaf
slots (step 3), unless both land together under 66. The bytecode changes
with leaf reuse only, to instruction-set version 57 (above); a runtime rejects older modules as for every version
change, and they are compiled again. The facts of the Core IR that the golden tests print show the first set and the summary
instead of the terminal. Mechanisms G530 and G540, logs 217 and 218.

### Implementation Sequence

1. The analysis: `First` with sets and summaries, `Policy.Leaf`, their verifier, unit tests on hand-written
   grammars (each row of the table, each excluded expression) and on the corpus (every guard of today is kept with
   the same summary); the pass `guards` keeps the chains.
2. `SkipFail` composed in Exec IR (the call protocol with the body replaced by the summary walk, its frame takes
   and its examined input) and printed for the engine, the Go library and the TypeScript library; then the passes
   `first-sets` and `operator-line-guards` and their guards in the closure, Flow IR and the generated libraries
   (protocol 66), for alternatives and then for the lines of Operators Rules (`OpLine.Guard`, lowered at the head
   of the line); the VMs take every summary, raising the level peak by `Depth` and replaying the recursive VM's
   register requests.
3. Leaf reuse in the closure, the generated libraries (protocol 89) and the VMs (instruction-set version 57), after
   the measurement of the leaf share, which counts the leaves without unbounded repetitions (Leaf Reuse) and
   decides whether leaf reuse is built (Decisions). (Amended 2026-12-22: the measurement rejected it
   ([log 218](../../optimizations/logs/218-leaf-reuse.md)), so this step builds nothing. The leaf policy that step 1
   added and the program of the measurement are kept as the signed tag
   [`attempt/leaf-reuse`](https://github.com/syntaxir/syntaxir/tree/attempt/leaf-reuse).)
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
- **A summary as one constant.** Exact only when no memoized or recursive call is on the way and no frame is
  taken; the walk covers the rest, and the constant remains its fast form.
- **A walk of its own beside the call protocol** (as the Go library walks chains today). It would
  restate the protocol's units, keys, contexts, Document bookkeeping and memo stores, and drift from it; the
  composed `SkipFail` is the protocol itself with the body replaced.
- **Growing the working stacks to a static peak.** The capture-frame stack grows by chunks of frames and of slots,
  and a frame that does not fit the rest of a chunk of slots starts a new one, so the count depends on the order and
  sizes of the requests, not on their peak alone; replaying the requests is exact and costs a few requests.

## Testing

- Core: the table's rows and exclusions, `#atomic` included; a summary equal to the evaluation's events, checked by
  a closure parse that records calls and expectations at every guarded alternative of the corpus where the guard
  rejects.
- Parity, setting on and off, every backend: values, syntax errors (position, expected, messages), recovered errors,
  compute units, and the nesting-limit outcome at, below and one past the limit, over the equal-units corpus and the
  hostile inputs; limit checks at every unit count around a reuse; the memo statistics (engine and Documents) with
  and without limit controls; the examined input of a Document parse with set guards, sets of literals only
  (ASCII and not) included.
- Memory: the count of a parse with `leaf-reuse` on is that of the parse with it off plus the slots, on every
  backend, with grammars whose leaves capture (the capture-frame stack) and whose reused calls start at a depth
  where the stacks are already large enough and where they are not; a memory limit at that count, one below and one
  above, around a reuse, gives the outcome that the count says. A reuse whose replayed elements cross the end of a
  chunk of a slab (node, list, and a typed slab), and one that does not, keep the count of the plain parse plus the
  slots; several replayed lists across a chunk end that the plain parse wastes keep it too. Mutants that drop the
  waste rule from the shadow, that replay the stacks' growth in the delta, that reserve a static peak, and that count chunks by
  the real fill are killed.
- Insertion: parity with every guard on and off in parses that insert missing tokens, over the `#missing` grammars
  of the corpus and a grammar whose left recursion reaches its leader through an insertion (spec/language/pragmas.md);
  a mutant whose `First` passes a `#missing` literal is killed by an insertion test.
- Documents: parity of units, expectations, examined ranges and the Document memo statistics with the settings on
  and off for summaries with `DocMemo` (calls a kept entry answers, transient rules, literals of ASCII and non-ASCII
  first characters, and decoding terminals), then an edit that touches the position of a skipped call and one just
  past its examined range, each followed by a reparse whose units and result match the setting off; a mutant that
  inverts the decode flag of a summary node is killed by the examined ranges.
- Expectations off (the `ExpectAdvance` reference path): the farthest position with each setting on and off.
- Leaf rules that fail as well as rules that succeed, and the typed `ParseValue` of a grammar whose leaf rules have
  values (a value reused from a slot is the one the result holds, and the result is that of the setting off).
- Capture frames: a rule with captures (a scope of its own) and a repetition whose elements have captures, skipped
  where the capture-frame stack is at the end of a chunk of frames and of a chunk of slots, and where it is not, on
  the engine, the Go library (default and reference build) and the TypeScript library: the `Memory` count and the
  outcome of a memory limit at it, one below and one above, with `first-sets` on and off, are equal. A mutant whose
  replaced body takes no frame is killed by it.
- Storage on the way: an alternative whose guard skips a call of a rule that builds a sequence and fails at its first
  item, taken many times, on the closure, both VMs, the generated Go parser (untyped and typed) and the TypeScript
  parser: the smallest `Memory` limit under which the parse succeeds is equal with the guards on and off. A mutant
  that takes the storage of a sequence before its first item is killed by it on the closure and on the Flow lowering
  that the VMs and the printers read.
- Deepest nesting: a constant skip at the deepest nesting that the parse has reached so far, whose summary enters
  a call, and a `SkipFail` skip whose way nests calls of recursive rules, run with a memory limit placed between
  the count with the setting on and the count without the replay (a mutant that leaves out the requests of the
  calls: the recursive VM's registers, or the call stack's levels): the outcome is that of the setting off, and the
  mutant is killed. The registers' mutant runs on the recursive VM. The levels' mutant can be killed only where the
  levels are counted: the test runs it on both VMs and the TypeScript library at first, and on the engine and the Go library once record 094's stage 6 (the call stack counted as a
  working stack on every backend) adds their counts, on which this part of the test depends.
- Observed parses: the events of a parse with the guards are those of the parse without them less the enter and
  exit events of the skipped calls, plus one `TraceSkipped` per skipped call; no skipped call is reported twice.
- Statistics: `MemoHits`, `ResumedElements` and `Reused` are equal with the settings on and off, in parses from
  scratch and in Document parses; `Evaluated` differs by design (a skipped call is not evaluated).
- Mutants, each killed: a constant skip taken for a summary with `Depth` above zero (the nesting limit), without one expectation, with a set one character short,
  with a memoized call counted as plain, with a set guard that decodes where the literals compare bytes; a reuse
  with `G = F` across records, with a record that closes and opens again under the number it had (the counter
  restored on close), inside a growth, from a slot made while silent (a lookahead, and the `skip` of an Operators
  Rule), across a check point, without the units, and without the storage; a leaf with a scan site; a walk of a
  summary only with limit controls, killed by the outcome of the nesting limit without them (a memoized call on
  the way that a later call at the position finds answered, and so does not nest).

## Decisions

The owner approved the proposal as written:

1. **First-set guards and line guards.** The guards of alternatives (`first-sets`) and the guards of the lines of
   Operators Rules (`operator-line-guards`) are built with the two settings, on by default once every backend
   agrees with the plain evaluation. (Amended 2026-12-22: the line guards were proposed as record 087's mechanism C
   under its setting `operator-dispatch`; they are a mechanism of their own, and that setting stays the table of
   record 087.)
2. **Leaf reuse on evidence.** Leaf reuse is kept only if the corpus measurement of the evaluations that a slot
   would answer, leaving out the leaves with scan sites, run sites or skip-run sites, shows a real benefit.
   Otherwise leaf reuse alone is dropped, as the owner approved for that outcome, and the rest of the record
   stands. A leaf has no unbounded repetition (Leaf Reuse), so no threshold rule (record 097) is a leaf; the
   measurement counts the leaves by that definition. (Amended 2026-12-22: the measurement showed no real benefit
   ([log 218](../../optimizations/logs/218-leaf-reuse.md)), so leaf reuse is dropped and the rest of the record
   stands.)

## Limitations and Open Questions

- The cost of the walk per skip: a summary with many memoized calls may cost close to the evaluation, since the walk
  makes the protocol of every call on the way. No summary is refused for its size (Guards); a bound for cost alone
  changes no outcome and is left to the measurements of log 217.
