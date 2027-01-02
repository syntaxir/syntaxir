# 092. Two-Tier Generated Go Parsers

- **Status**: Accepted
- **Author**: @ornew
- **Date**: 2026-12-13

## Summary

A generated Go parser speaks a generic protocol to its runtime library on the path of every character. Failures are
registered as they happen. Values travel as `any` through cells. Every rule passes a memo door. Units are charged per
event by library calls. A hand-written parser of the same grammar keeps only `(src, pos)` and typed locals, and it
computes everything else on the rare path.

For JSON, the hand-written form does a typed parse in about 1/8 of the instructions of the generated typed parser,
while it returns the same values and counts the same compute units. The generated recognizer, which builds nothing,
still spends 4.6 times the instructions of that hand-written *typed* parse.

This record adds a second lowering of the same Exec-stage module, the **fast tier**, beside today's generated code,
the **exact tier**:

- The fast tier serves the ordinary batch entry points when the call asks for nothing that only the exact tier
  provides.
- It computes the outcome of a successful parse and its exact compute units.
- It has one exit it cannot decide itself, the **bail-out**. On a syntax failure, a recovery that fires or an invalid
  UTF-8 sequence, it abandons its work. The entry point then parses the whole input again in the exact tier, which
  decides the normative outcome.
- It reports an interruption by the compute limit, the depth limit or the context itself.

The fast tier never reports a syntax error, so a defect in it can only produce a wrong *successful* outcome. A
differential test against the exact tier targets exactly that.

The record fixes the contract of the two tiers: when the fast tier runs, what it must reproduce, when it bails out,
and how it is tested. It also fixes the first stage, a fast tier for `Recognize`. Typed values, Operators Rules,
positions for `Parse` and the elision of memo doors for rules that are never called twice at a position are later
stages. Each stage amends this record.

## Motivation

### Where the instructions go

The measurements below count the instructions retired by the process, not time. Each one runs `/usr/bin/time -l`
with GC off, takes N=40 parses less the N=0 run, and repeats that twice. The base is `e1684b5ee`.

| Input | Generated | Hand-lowered, same values |
|:--|--:|--:|
| JSON typed `ParseValue`, 262,220 bytes | 342 instr/byte (limit controls) | 44.0 with exact units, 40.9 without |
| JSON `Recognize` | 189 | — (`json.Valid`: 27.7) |
| Calculator Operators Rule, typed, 133,457 bytes | 834 | 80 (units not counted) |
| minilang typed, 118,682 bytes | 1529 (limit controls), 1464 (`-no-limits`); `Recognize` 1006 | 78 (units not counted) |
| Go expressions from the golang grammar, typed, 68,466 bytes | 3729 (`-no-limits -expectations`) | 97 (units not counted); `go/parser.ParseExpr` per line 414 |

The hand-lowered parsers return values that are `reflect.DeepEqual` to the generated ones on every input checked. The
JSON variant that counts also reports exactly the units of the generated parser on every accepted input.

The gap is the protocol:
- failure tracking (`Expect`) on the success path;
- a memo door on every memoized rule;
- values as `any` through cells, kid stacks and conversions;
- an action context per action;
- choices as chains of guarded alternatives;
- character access through library calls;
- a position index built before the parse;
- units charged per event;
- the Operators Rule as a table interpreter;
- rule calls as wrapper and body pairs.

A local fix removes one helper call and leaves the protocol in place, which is why tuning the generated recognizer
plateaus near 189 instr/byte.

### What a successful batch parse must reproduce

[Parsing](../../../spec/runtime/parsing.md) makes little observable on a successful batch parse beyond the value, the
limit decisions and, when asked, the units:
- Syntax errors, expectations and messages are observable only when the parse fails or a recovery fires.
- Traces, profiles and observation are observable only when requested.
- Memoization "never changes the result". It is observable only through units and through the nesting limit.

Everything else can be computed on the rare path, by a second parse.

### What the corpus allows

A static classification of the ten corpus grammars plus the calculator and minilang examples gives these shares:

- **Choices whose alternatives are exclusive by their first byte:** 38-70% (golang 40%, JSON and the calculator 100%).
- **Exits of options and loops that the next byte decides:** 20-79%.
- **Decisions decidable after a shared prefix of rules that call no rule:** few, at most four choices per grammar.
- **Decisions decidable after a shared prefix that calls memoized rules:** they matter only in duckdb, with 18
  choices and 80 exits.
- **Operators Rules:** they appear in 8 of the 12 grammars.
- **Linear cost class:** only JSON and the calculator.
- **Memoized rules that a byte-level condition proves are never called twice at a position:** JSON 3/3, the
  calculator 1/1, golang 1/115, every other grammar 0. On sample inputs, many memoized rules are in fact called twice
  at a position, for example golang 60/115 and python 59/117.

So dispatch and the removal of the protocol carry the gain on real grammars, and memo elision does not. Memo elision
comes last.

## Goals

- **The fast tier's outcomes.** On every input and option set that selects it, the fast tier either bails out or
  returns:
  - the outcome of the plain evaluation, which for `Recognize` is success;
  - for later stages, the value of that evaluation, equal by `value.Equal` or typed equality;
  - the compute units that the exact tier would report;
  - the limit decisions that the exact tier would make.
- **No new observable behavior.** No entry point, option or default changes. The selected tier is invisible except in
  time, in the instructions spent, and in `Used` of a `LimitCompute` error. `Used` may differ within the overshoot of
  the checks, as it may between backends; the decision is the same.
- **No cost for what is not asked for.** An option the caller does not use costs the fast tier nothing on its path,
  except the depth counter and, until the default compute limit is discharged statically, the unit counter.
- **Bounded work.** The work on any input is at most the work of the exact tier plus that of the fast tier up to its
  bail-out. Every linear bound keeps a constant factor of two, and the overshoot of a compute limit stays within
  K + B in the fast tier.
- **Degradation per construct.** A construct that the analysis cannot make deterministic keeps ordered evaluation
  with position restore. Only constructs outside the stage's subset (below) make an entry point exact-only. The
  generator reports which constructs those are.
- **Acceptance criteria for the first stage.**
  - `Recognize` of JSON at no more than 30 instr/byte, counting units.
  - Accept ⇔ accept and equal unit totals against the exact tier on the corpus and the fuzzers.
  - No difference at the depth, compute and invalid-UTF-8 boundaries of [Testing](#testing).

## Non-Goals

- Reader inputs, the stream entry points, Documents, `ParsePrefix`, missing-token insertion, expectations, observation
  and a finite `Memory` limit. They keep the exact tier, which serves them today. The batch entry points of a grammar
  with `#stream` keep the fast tier: there `#stream` is an ordinary repetition.
- The VM and generated TypeScript. TypeScript gets the same lowering profile in a later stage. The VM is unchanged.
- Changing the memo policy, the unit table or any other normative definition. The fast tier reproduces them.
- A second analysis. The fast tier consumes the FIRST-set and failure-summary analysis of record 095, shared with
  the exact tier's skip widening and leaf reuse.

## Design

### Selection

An entry point that has a fast tier resolves its options as today, and checks the `Input` limit before any work, as
today. It runs the fast tier only when all of these hold:

- the entry point is `Recognize`, `Parse` or `ParseValue` on a string input (see
  [Positions and Nodes for `Parse`](#positions-and-nodes-for-parse) and
  [Typed `ParseValue`](#typed-parsevalue));
- no `WithMissingTokens` limit is set;
- no expectations, trace, profile or other observation is requested;
- `Memory` resolves to `Unlimited`;
- the option set is valid. An invalid option, such as `Unlimited` depth on a parser that nests calls on the host
  stack, is the error of the entry point, as without the fast tier.

The position unit of `WithUnit` and the context of `WithContext` do not prevent the fast tier; both are served as
below. Otherwise the entry point runs the exact tier, which is unchanged.

```go
func Recognize(input string, opts ...sxirruntime.ParseOption) error {
	o, err := rt.ResolveOptions(sxirRecGrammar, opts) // once, for both tiers
	if err != nil {
		return err
	}
	if p, ok := rt.StartFast(recRules[0], input, o); ok { // selection above, the host taken and started
		q := fastParser{src: input, p: p}
		if err, done := rt.FinishFast(p, q.main); done { // accepted, or stopped by the context or a limit
			return err // after the final check and the report of the units
		}
		// a bail-out: fall through
	}
	return exactRecognize(input, o)
}
```

The entry point resolves the options and passes them to both tiers, because the options of a call are functions of the
caller, which apply once in order: a parse that bails out does not apply them again, and an invalid option is reported
before either tier runs.

**The host.** The fast tier's state is the generated `fastParser`: the input string, the byte position, `adj`, the
lookahead depth, and `p`, the **host**. The host is a `*rt.Parser` of the exact tier, which `StartFast` takes from the
library's pool and starts with the resolved options, over the input prepared as the exact tier prepares it. The
counter, its checks, the observation of the context, the default limit and the nesting limit are therefore those of
the exact tier: one counter and one implementation of the checks, so the fast tier is exact by construction, and a
pooled parser per parse is a cost that the exact tier already pays. The fast tier's code touches the host only here:

1. **The counter.** The fast tier adds its units to `p.Units`, and a check is `if p.Units > p.UnitsCheck {
   p.PollUnits() }` at the points of [Checks](#what-the-fast-tier-reproduces). It may hold the units of the current
   block in a local, but `p.Units` equals the exact count of the events performed so far at every check and at every
   host call of items 3 to 5, not only at the block's exits. Any form of the counter, such as one derived from the
   position and folded at jumps, keeps that invariant.
2. **Nesting.** The nesting count is the host's `p.Depth`, compared with its resolved `p.MaxDepth`. It counts the
   entries that the exact tier counts: one for each evaluated body of a rule on a cycle of calls, none for a call
   that the memo answers. An entry past the limit ends the fast parse with `LimitDepth`, at the entry and the count
   where the exact tier reports it, so no bail-out is needed. A skipped alternative names the peak nesting of the calls
   in it. Where the count plus that peak would pass the limit, the alternative is not skipped but evaluated, so the
   entry past the limit is reached there too.
3. **The memo doors.** A call of a memoized rule makes the events of `Call` in its order: the unit, its check, the key
   units, `FirstCall`, the lookup and, after the body, the store. The generator knows which of them a rule has, and
   prints those only:
   - The unit is a statement of the generated code. Its check is printed for a rule on a cycle of calls, the only
     calls that `Call` checks. A check reads the counter and no position, so `p.Pos` needs no store before it.
   - The key has no units: a memo key holds the variables that its rule reads, and a rule that reads a variable is
     outside the subset.
   - `FirstCall` defers a call by the deferral mode of the parse and the rule's index among the rules that a parse
     defers. `StartFast` sets the mode for every host, since it opens neither a Document nor a stream, and the index
     is known when the parser is generated. So a rule with an index calls `FastFirst(pos, index)`, and another rule,
     such as a leader, has no such event.
   - A deferred call evaluates its body and stores nothing. Only a call that is not deferred stores its position into
     `p.Pos` and calls `FastLookup`, and `FastStore` after its body, for a match with its end in `p.Pos`. Both are
     printed by the library's printer from the operations of the Exec IR function `call` that prints `Call`, for no
     Document, observation, missing tokens, values, expectations, recovered errors or left-recursion context.

   `FastFirst` serves both forms of the first-call record. In the dense form it tests and sets one bit of the bit set.
   In the sparse form, which a parse with more than 64 deferred rules on a long input selects, it compares the page
   number of the position with that of the rule's last visited page, and tests and sets one bit of the page: one load
   and one comparison more. In both, the call is decided there if it is the first at its position and the storage
   exists. Every other call goes to the record's general function, which finds the record unchanged: a repeated call,
   an eager rule, a position past the storage, another page of a sparse record, and a counter at its rescaling. The
   form is chosen per parse by the length of the input, so the generated code is the same for both.
4. **The walks of sites.** The library's `RunHot`, `RunBegin` (building nothing), `RunWalked`, `ScanReach` and
   `ScanEnd`.
5. **Skipped alternatives.** The memo bookkeeping of a skipped alternative, by the exact tier's guard emulation
   (`SkipUnits`, `SkipCalls`), with no expectation. Where a skipped call is of a memoized rule, the generated code
   makes the units, checks and first-call records of the chain of calls as item 3 does, and `FastSkip` makes the lookup
   and the store of the first call that is not deferred, around the calls inside it. The calls inside a rule's are a
   function of their own, one for each end of a chain, which `FastSkip` takes and which the guards over the rules of
   the chain share. The code for skipped calls is therefore linear in the number of rules and guards.

Before each host call of items 3 to 5 that reads them, the fast tier stores its position into `p.Pos` and its lookahead depth into
`p.Silent`, and after it reads `p.Pos` back. The lookahead depth is stored because the host keys state on it: an
entry stored inside a lookahead answers only calls inside a lookahead, and each site keeps a separate hot state and
records for its walks inside a lookahead. No other field of the host is read or written: no cells, frames, captures,
expectations or recovered errors.

A limit or context error that a check or the entry of a rule raises, in the fast tier's code or inside the host, ends
the fast parse as an interruption, which `FinishFast` reports. Since the counter is exact at every check and the
checks are the exact tier's, a `LimitCompute` error raised inside the host reports the `Used` that the exact tier
reports at the same check. A bail-out returns the host to the pool, and the exact tier parses with a parser of its own. `StartFast`,
`FinishFast`, `FastFirst`, `FastLookup`, `FastStore` and `FastSkip` are a new library interface, under a new protocol
version.

### Soundness of the bail-out

A batch parse of a string is a pure function of the grammar, the options and the input: it has no deliveries and no
callbacks. Its outcome is that of the plain evaluation, which the exact tier implements.

The fast tier returns success only when it has completed the successful path of that evaluation with no recovery.
Otherwise the exact tier parses again from position 0 with fresh memo, counters and units. So the outcome, the
syntax errors and the units reported are those of one exact parse.

A rule-level bail-out, which would re-run only the failed rule in the exact tier, is not sound. The farthest failure
is global to the parse, and a `#recover` reports the farthest failure of everything evaluated before it.

### What the fast tier reproduces

**Events and units.** The fast tier counts the events of the plain evaluation that it performs, in the position unit
of the call. It adds them in blocks, as [Checks and
Interruptions](../../../spec/runtime/parsing.md#checks-and-interruptions) allows: at a block's exits, never before
the event.

- **Input advanced over** counts each time a terminal advances, also when the alternative that contains it later fails
  and the input is read again after a backtrack. A block therefore adds, at each of its exits, success and failure
  exits alike, the input that its terminals advanced over since the block was entered: the difference between the
  position at the exit and the position at the entry, taken before any restore. Under `CodePoints` the units are that
  byte difference less the continuation bytes passed in it. The parser keeps the continuation bytes before the
  position in a running count `adj`, updated only by terminals that can advance over non-ASCII input. Every point
  that saves the position for a backtrack saves `adj` with it, and every restore restores both.
- **Alternatives that the evaluation would try and that dispatch does not enter.** Take a choice that dispatch
  decides on the next character c, selecting alternative i.
  - Each alternative k before i fails at c. Its units are added when the case is selected.
  - If i fails, the evaluation then tries the alternatives j after i at the same position c. Each of them fails at c
    too, because the decision is exclusive. Their units are added at each failure exit of i, before the failure
    propagates.
  - The same holds for an option and for a loop. An element that is not entered at c adds its units at the exit.
  - The units of such an alternative are those of its failure summary in record 095. Where the summary contains calls
    of memoized rules, the walk of those calls performs their memo bookkeeping and adds the units that the bookkeeping
    decides, since a call answered from the memo counts other units than one that evaluates its body.
- **A shared prefix.** A prefix of rules that call no rule, shared by two alternatives or by a loop element and what
  follows the loop, is evaluated once. Its units are counted as many times as the plain evaluation evaluates it.

**Memo.** In the first stage, every rule that an ordinary parse memoizes keeps the memo of the spec in the fast tier:
- the same keys, with twins separate;
- the same call counters;
- the same store policy;
- the same three-evaluation bound.

A call that dispatch does not enter, before or after the selected alternative, performs the memo bookkeeping that the
call would perform, by the emulation that the exact tier's guards already use. The unit total therefore depends on
the memo state exactly as in the exact tier.

A later stage may remove the door of rules that the evaluation provably never calls twice at a position, under these
conditions:
- the condition is aware of FOLLOW and covers recovery skips and growth bodies;
- it applies in ordinary parses only;
- the exact tier keeps the door and serves as the oracle that the claim holds.

That stage amends this record.

**Site records.** The records of [skip-run sites](../../../spec/runtime/parsing.md#skip-runs),
[run sites](../../../spec/runtime/parsing.md#run-sites) and [scan sites](../../../spec/runtime/parsing.md#scan-sites)
change the units: a walk that takes a record counts none for the iterations and the input that it skips. The fast tier
keeps the records of the specification for every site that it walks, with the same sites, the same hot span `T`, the
same slots and the same moments of recording, so that the units and the decision of the `Compute` limit are those of
the exact tier.
- There is one implementation of the records. The fast tier keeps them in the library's site state, which the exact
  tier and the engine share, through value-free calls at the start, the iterations and the end of each walk. It
  passes its position and its lookahead state at those calls, and builds no elements, expectations or examined
  ranges for them.
- Skip-run sites are walked only by a `#recover` whose body has failed, which bails out, so the first stage never
  walks them. Run sites keyed by variables do not occur in the first stage's subset.
- A shared prefix that walks a site is not shared, since its second evaluation may take a record that its first one
  made.
- A decision whose skipped alternative would start a walk of a site at the position of the decision keeps ordered
  evaluation, since that walk may make or take a record. The failure summary of record 095 reports such walks.
- Leaf reuse (record 095) excludes leaves that contain sites: the records of a site depend on the walks before it, so
  a replayed leaf would not replay them.

**Checks.** The fast tier checks at the points of the specification:
- the entries of rules on a cycle of the call graph;
- loop back-edges;
- every chunk of at most B = 4096 units of a scan;
- after sized events;
- at the end of the parse, before it returns.

Between two checks it keeps the units of a path within K = max(4096, A) and never splits a literal. The final check is
kept even when the counter already passed the last back-edge check.

**Context.** When a context is given, a check observes it as the exact tier does: when at least 256 units have been
counted since the last observation, and at the final check. The context comes before the compute limit.

**Interruptions.** A check that observes a context error, or finds the counter above the `Compute` limit, ends the
invocation in the fast tier with that error. Its `Used` and the report of `WithComputeReport` are the counter. This
needs no bail-out:
- the counter is the exact sum of the events performed, which are those of the plain evaluation;
- the counter only grows, so the total exceeds the limit too;
- the decision "depends only on the events".

`Used` may differ from the exact tier's within the overshoot, as it may between backends. A hostile input that trips
the limit therefore costs one parse, not two ([Decisions](#decisions), 1).

**Default limit under `CodePoints`.** The default `Compute` limit depends on the input length in code points. The fast
tier resolves the limit as the exact tier does, including any lazy count of the input.

### Bail-outs

The fast tier bails out:

1. **On a fatal failure**, defined in [Fatal failures](#fatal-failures-and-position-restores). This covers a parse that
   fails, the trailing end-of-input check, and an action's run-time error. A predicate's run-time error is a failure
   point like any other, and is fatal only where the fixpoint makes it fatal.
2. **When the body of a `#recover` fails.** The recovery would fire, so its error is "the syntax error that would
   have ended the parse", which only the exact tier knows.
3. **At the first invalid UTF-8 sequence that a terminal able to match U+FFFD examines.** Such terminals are a
   character class or `.` whose set contains U+FFFD, and a literal that contains U+FFFD.
   - Every other terminal cannot match an invalid byte, so its byte comparison already fails exactly where the
     evaluation fails.
   - A dispatch on the first byte treats every byte that can begin an invalid sequence as a possible U+FFFD, so it
     never skips such an alternative.
   - The definition of invalid input, one position and one U+FFFD per invalid byte, therefore stays in one place, the
     exact tier.

The `Depth` limit is no reason for a bail-out: the fast tier counts the entries that the exact tier counts and
reports `LimitDepth` itself ([The host](#selection), item 2).

The bail-out is not an error. It discards the fast tier's work and its units, and the exact tier starts from zero.

### Decisions and their classes

A **decision** is a choice, the exit of an option, or the exit of a loop: a point where the evaluation tries an
expression at a position and continues differently by its outcome. For an expression e, `start(e)` and `null(e)` are
the sets of `StartSet(e)`: the characters that can begin a match of e, and the characters and the end of input before
which e can match empty. Outside `start(e) ∪ null(e)`, e fails at the position, with the events of its failure
summary. Each decision has one class:

- **One byte.** The decision tries alternatives a1 … an: the alternatives of a choice, or the element of an option or
  a loop. Their sets `start(ak) ∪ null(ak)` are pairwise disjoint.
  - At a character c, the only alternative that can succeed is the one whose set holds c. If none does, every
    alternative fails.
  - The lowering is a switch on the next byte: on its `LeadBytes` exact bytes, on its maybe bytes after decoding the
    character, and on the end of input.
  - An alternative that is selected and then fails ends the decision as described above. A choice fails, and an
    option or a loop takes its exit.
- **Leaf prefix.** The alternatives begin with the same sequence of matchers that call no rule, and after it they are
  one-byte exclusive. The prefix is evaluated once, and a decision of the first class follows it.
- **Memo prefix.** As for a leaf prefix, but the shared prefix calls memoized rules. It is shared only in a parser
  without limit controls, because a second evaluation of a memoized call counts units that depend on the adaptive
  memo state ([D3](#alternatives-considered)). With limit controls it is ordered.
- **Ordered.** Any other decision. It keeps ordered evaluation, with the position and `adj` saved and restored.

The first stage does not use FOLLOW: the classes above depend only on the decision's own alternatives. FOLLOW, the set
of what can come after an expression through the call sites of its rule, is owned by this record and is defined by the
amendment that elides memo doors, which needs it.

### Fatal failures and position restores

A failure inside the fast tier is **absorbed** when an enclosing construct continues after it:
- a choice with a later alternative;
- an option;
- a loop;
- a lookahead.

This holds through calls: a failure that ends a rule's body is absorbed if the call that entered the rule is at an
absorbed point. A failure point is **fatal** when no construct absorbs it on any path. Formally, the fatal points are
the greatest fixpoint of two conditions:
- no construct of the rule absorbs the point;
- every call site of the rule is at a fatal point, or the rule is the start rule.

Lemma. A position restore can be left out at a failure point if and only if the point is fatal.
- If it is fatal, the parse fails. The fast tier bails out and discards its state, so the position is never read
  again.
- If it is absorbed, the absorbing construct continues at the position where it began. For example, in `x? y`, when
  `x` fails after advancing, the option succeeds empty and `y` must start at the original position.

So the fast tier restores the position, and `adj` with it, at every construct that absorbs a failure, and only there.
A decision of the one-byte class still restores at the construct that absorbs a failure of its selected alternative.
Dispatch removes the evaluation of the alternatives that fail at the first character, not the restore.

### Lowering

The fast tier is one lowering of the Exec-stage module, the backend step of mechanism G480 under the single control
`go-fast-tier`. Its parts are not separate controls:
- each part changes the code of the same functions;
- none has a meaning without the others, since the fast tier's code exists only with the bail-out entry.

They are tested together as one tier against the exact tier.

- **Lazy diagnostics.** No `Expect`, no farthest failure, no `Where`, no expectation filters. A failure is a return
  value or a jump to the backtrack point.
- **Dispatch.** A decision of the one-byte or leaf-prefix class becomes one switch or class-table lookup, which adds
  the units of the alternatives that it does not enter, as stated above. Other decisions keep ordered evaluation with
  position restore.
- **Shared leaf prefixes.** Alternatives that begin with the same matchers that call no rule share one evaluation of
  them, as above. A shared prefix that calls memoized rules is not shared in a parser with limit controls. The units
  of a second evaluation of such a prefix depend on the adaptive memo state, which sharing would change.
- **Scan loops on locals.** Repetitions of classes, and rules that only scan, are loops over local copies of the
  input and position with one class table per grammar. They write the position once, and they check per chunk of
  at most B units.
- **Empty scans.** A rule whose body is one scan loop from zero, with no minimum, never fails. Where it is neither
  memoized nor on a cycle of calls, a call at an ASCII character that is no member of its class has two events, the unit
  of the call and the check at the start of the loop: a walk shorter than the hot span leaves nothing in the records of
  its scan site. The caller tests the first byte in a table and makes these events in place. It enters the rule at a
  member, at a byte past ASCII, whose class only the decoded character decides, and at the end of the input. The caller
  prints nothing for a failure of the call, and nothing that only such a failure reaches: the alternatives after a
  call that is one by itself, their locals, and the functions that only they call.
- **Characters as bytes.** Where all members of a class are ASCII, the test of a character compares the byte at the
  position, without decoding it. The outcome is the same. A byte below 0x80 is a character of one byte. For a byte from
  0x80 up, the decoder gives a character past ASCII or U+FFFD, and neither is a member. The end of the input is no
  member either. A character that matched is one byte long and one unit wide in both position units, so the advance adds
  1 to the position and to the counter. The read of the character is left out only where nothing but such a test and
  its advance uses the character, its size, or whether there is one. It has no other effect that a later step could
  see: the tier serves a string that is read in place and not tracked, and the host position is stored before every
  host call that reads it. The guards of a choice share one read. That read stays, but gives the byte for the
  character, where only guards of such classes use it.
- **Stretches.** A scan loop checks the counter, tests a character, advances and counts at each character. It takes a
  run of ASCII members at once: a table of the class gives the end of the run, and its length is added to the position,
  the counter and the count of characters. An ASCII member is one byte long and one unit wide in both position units.
  Any other character ends the run and goes through the loop. The run is no longer than the units that are left until
  the check has something to do. The check before it leaves the counter at or below that count, so none of the checks
  that the run passes over would have done anything, and the next one that does happens in the loop at the same count.
  At a scan site the loop looks at the records when its count reaches the hot span. A run that starts below the span
  ends one character before it, so the loop takes the character that reaches it. Nothing else happens between two
  characters of a run. Where all members are ASCII, a character that ends the run before these bounds ends the loop: it
  is no member, and the check before its test would have nothing to do. Where every character past ASCII is a member,
  such a character needs its size but no test. Which loops have a stretch from the first character is a matter of
  speed alone: those of a class with at least 26 ASCII members. The runs of a smaller class, such as digits, are
  mostly short, so its loop has one only from the hot span on.
- **Calls with one outcome.** Some rules never fail, such as an option or a repetition, and some never match, such as
  one that begins with the negative lookahead of a rule that never fails. The ends of a rule's body that are reached
  give its outcomes, and those of the rules it calls decide which are reached, so the outcomes are computed over all
  rules until none changes. What a caller does for an outcome that a call never has is left out. No path reaches it, so
  no event is lost, and the function keeps no local that only such code reads, which Go would refuse. The outcome of a
  growth is not that of one evaluation, so leaders and step rules count as having both.
- **Calls.** A rule called from one site is printed in place of the call: the events of the call, the body with locals
  of its own, and at each end of the body the end of the call. These are the statements that a function of the rule
  would have, in the same order, so every event happens at the same count, nesting and position, and the code does not
  grow. The conditions say where that can be printed: the call is the only one, the caller tests it for a failure that
  leaves the statements or the call has one outcome, and nothing else uses the outcome. The start rule, which the entry
  calls, keeps its function, and so do memoized rules, whose door returns from it, left-recursion leaders and their
  step rules, and the scan rules above, whose loop stays out of the caller. No rule is printed
  in itself: a cycle of calls in which each call is the only one of its rule is not reached from the start rule. Every
  other rule is one function, with no wrapper and body pair.
  Each exit of its body ends the call there: it leaves the nesting count that the call entered, stores the result if the
  call stores one, and returns the position and the outcome. After a match the position is its end. After a failure it
  is unspecified, where `flow.callRule` leaves it unchanged, and nothing reads it: the construct that absorbs the
  failure restores its own position, a rule without one fails too, and the memo entry of a failure has no end. Only a
  left-recursion leader has a function for its body too, since its growth evaluates the body repeatedly.
  Position restore happens at the backtrack point that needs it, and not at all where failure bails out.
- **Positions.** The fast tier works on the bytes of the input string. It builds no position index and validates
  nothing in advance.

The first stage prints the fast tier for an entry point only when every rule reachable from its start rule is within
this subset:
- sequences, choices, options, repetitions, lookaheads and terminals;
- calls of rules that are not left-recursive, and since stage F2 of record 098 calls of eligible left-recursion
  leaders and of their step rules;
- `#recover`, which bails out as above;
- no Operators Rule, predicate, binding, variable or action whose evaluation the twin needs;
- no `#cut`: this record defines no lowering for it, so an entry point that reaches a cut stays exact-only. Lowering
  cuts needs an amendment of its own, whose fixpoint must not treat a choice committed by a cut as absorbing.

Captures, `#atomic`, and the attributes `@error` and `@diagnostic` are within the subset. The attributes change only
diagnostics, which the fast tier never reports. Captures change more than values: whether a call's value is used
decides whether it evaluates the rule or its value-free twin, two rules with memo entries and counters of their own,
so captures change the units. The fast tier calls the rule or the twin exactly where the exact tier does, from the same
Exec-stage module, so its memo and units are the same.

[Record 098](098-fast-tier-left-recursion-and-predicates.md) widens this subset with left recursion, and with
predicates, bindings and variables.

Other grammars keep the exact tier only, and the generator states the first construct outside the subset. `Parse` and
`ParseValue` have subsets of their own, which their sections below state. A later stage widens the subsets with the
Operators Rule.

The Operators Rule will be lowered as precedence climbing:
- the carry of record 087 provides the settled outcomes;
- the loop records the failure;
- any line whose operator parts are not literals falls back, per Operators Rule, to the general evaluation.

### Positions and Nodes for `Parse`

The fast tier of `Parse` is printed from the lowered table that builds nodes. A function `fastNK(p, pos, adj)` returns
the value of rule K, the end of the match and the outcome. One function matches the body of the rule and makes its
value.

- **Position.** It is a local, `pos`. Beside it, `adj` is the number of continuation bytes of UTF-8 before it, so
  `pos - adj` is the position in code points and no range of a node converts an offset. In a parse in bytes `adj` stays
  0. Every offset that a function keeps has its own `adj`. An operation of the library that reads the position of the
  parser is preceded by a store into the host, and one that moves it is followed by a load.
- **Nodes and values.** The library makes them with the operations of the exact tier, or with ones that make the same
  node from a range in positions, in the same order. Their storage and the units of actions need no second statement.
- **Captures.** They are locals, one for each slot of each frame that the function opens. The frame current at a capture
  is known from the control flow. A mark that restores the captures saves them in locals.
- **Actions** run in place over the locals. An action that fails ends the fast parse without an outcome.
  Parts of an action have a direct form, which makes the same value with the same events of units in the same order. A
  value is plain if it is nil or a node that is no box, whose elements are one slice, and that no shift stands for.
  The generator proves it for a local from every assignment of the local, over all rules at once: terminals, the
  nodes of repetitions and sequences, structs and the lists that an action makes are plain, a capture or a call of a
  rule is plain if all that it can hold is, and any other value counts as not plain.
  - A list of elements and of the elements of lists takes them directly if each comes from a plain capture. Such a
    value never fails as an element or a list and is no scalar to box, so there is no failure to check. The elements
    are copied once, into the slice of the list. The range of the list still covers its elements, and an element
    that is a box still adds the range of the rule.
  - The struct that is the result takes its values and the range of the rule in one step. The values are in the order
    of its layout, since the layout is made of the names of the literal as written and no literal names a field twice.
  - A result that is a plain capture is returned as it is: a captured node is final.
  - An action whose remaining operations do not read the action context opens none.

  An action outside these conditions keeps the code of the exact tier.
- **Invalid UTF-8** ends the fast parse. The text of a match is therefore its bytes in the input.
- **Memo.** `FastLookupNode` and `FastStoreNode` are `FastLookup` and `FastStore` with a value.
- **Runs of ASCII.** A scan loop that builds no value reads a stretch of ASCII members of its class in one inner loop.
  The stretch ends before the character at which its site looks for a record, and before the next check of the counter.
- **Empty walks.** A run site whose element begins with a literal leaves out the walk where the literal does not match
  and the site keeps no records. It counts the failed iteration's unit.
- **Subset.** Operators Rules, left recursion, bindings, `#cut`, recovery, line anchors, U+FFFD in a literal and the
  operations of streams and Documents are outside. The generated `Parse` states the first construct outside.
  `#missing` is inside: it has no effect in a parse that inserts no missing tokens, and one that inserts them runs the
  exact tier. The fast tier of `Recognize` leaves a rule with `#missing` outside.
- **Rule ends.** The function of a rule is made from the rule's end as the setting `rule-ends` of
  [record 101](101-per-rule-printed-node-constructors.md) prints it. With `rule-ends` off, `Parse` has no fast tier, and the
  generated `Parse` states why.
- **Entry.** `StartFast` applies the selection above, and `FinishFastNode` runs the parse. The entry points that read a
  stream, `ParseRule` and Documents run the exact tier.

### Typed `ParseValue`

The fast tier of `ParseValue` is printed from the lowered typed table of
[record 102](102-typed-lowering.md), whose values are locals of static types. A function
`fastTypedK(p, pos)` returns the value of rule K in the representation of the exact tier's function, the end of the
match and the outcome. The printer is that of `Recognize`, with its calls printed in place, scan rules, byte reads and
stretches; the points below are the differences.

- **Values.** The operations that build values are the exact tier's, in the same order: a struct is built at its
  rule's end, a string node stays offsets until a store, and lists gather on the scratch stacks. Their storage, their
  charges and the units of actions therefore need no second statement.
- **Position.** It is a local. A statement with an operation of the library that reads the position of the parser is
  preceded by a store into the host, and one that moves it is followed by a load. A value ends at the local position.
- **Diagnostics.** The operations of expectations are left out. A function that uses the result of one has no fast
  tier.
- **Predicates and actions** are evaluated as the exact tier evaluates them, over the same values. No in-place
  fragment is needed, so any predicate is within the subset.
- **Calls printed in place.** The value of a rule that is printed in its caller reaches the caller through a local of
  its own, assigned at the end of the body.
- **Memo.** A memoized rule uses the memo door of `Recognize` in a form whose entries hold values. The entry of a
  failure has no end, as for `Recognize`. The entries live in the host and end with it: no entry of a fast parse
  reaches the exact tier.
- **Bail-outs.** A syntax failure, input after the match, an action that fails at run time and a conversion to a node
  type that fails end the fast parse without an outcome. The exact tier starts from offset 0 with its own host and its
  own storage of values.
- **Subset.** Every rule reachable from the start rule has a body without a frame, and is no left-recursion leader and
  no Operators Rule. Variables, bindings, recovery, `#missing`, `#cut` and the operations of streams and Documents are
  outside. The generated `ParseValue` states a construct outside, or that it converts nodes and why.
- **Entry.** `TStartFast` applies the selection above and starts a typed host, and `TFinishFast` runs the parse and
  converts its value as the exact tier does, with the checks before and after the conversion. The entry points that
  read a stream, and Documents, run the exact tier.

### Consumed analysis

The fast tier takes from the analysis of record 095, which the exact tier's guards share:

- **`StartSet(n)`**, defined for every expression: the characters that can begin a match of `n`, and its null set,
  the characters and the end of input before which `n` can match empty.
  - A positive lookahead conditions on its body's set.
  - A negative lookahead of one literal or class removes its first character.
  - `$$` gives the end of input.
  - Anything else is every character, nullable.
- **`LeadBytes(set)`**, the helper shared with the exact tier's guards. It gives the **exact** bytes, ASCII bytes that
  decide membership alone, and the **maybe** bytes: the non-ASCII lead bytes, plus every byte that can begin an
  invalid sequence when the set holds U+FFFD. It also gives the end of input. A dispatch case on an exact byte selects
  its alternative directly. A case on a maybe byte decodes the character, and bails out on an invalid sequence.
- **The failure summary `Fail`** of an expression whose next character is outside its set: the fixed events of its
  evaluation in order (expectations and calls), the memoized calls it makes, whether it starts the walk of a site,
  and `Depth`, the peak nesting of recursive entries it reaches. A skipped alternative adds the units of those events, performs the memo bookkeeping of
  those calls, and is skipped only where `Depth` more entries stay within the depth limit.

This record owns, in the fast tier's lowering:
- the classes of decisions;
- fatal failures;
- the syntactic identity of shared prefixes;
- FOLLOW, from the elision stage.

An analysis result that the fast tier cannot use only leaves a construct in its general form.

### The control

The control of G480 under record 080 is described below.

- **Setting.** `go-fast-tier`, kind `backend`: a choice of the step that makes the Go parser from the Exec-stage
  module.
- **Default.** On.
- **Lifecycle state.** Adopted, by [record 212](../../optimizations/logs/212-the-go-fast-tier-setting.md).
- **Profile values.** On in `speed` and `memory` and off in `size`, because the fast tier adds code. Record 212 gives
  the measurements that decide them.
- **Objective.** Speed of successful batch parses.
- **Axes.** Instructions retired, time, allocations, bytes allocated, generated code size and compile time.
- **Backends.** The Go recognizer, the Go Node backend and the typed Go backend.
- **Witnesses.** The corpus grammars inside the stage's subset.
- **Acts with.** None.
- **Independence.** The fast tier reads the analysis of record 095 whatever the values of `first-sets`, `leaf-reuse`
  and `guards`, and turning those off changes only the exact tier. The fast tier prints its own dispatch and class
  tables, so the Flow pass `class-tables` shapes only the exact tier. The passes that inline literals (`inline-*`)
  shape both tiers: the fast tier is printed from the table that they changed, so with `inline-literals` off its
  functions call the library to compare a literal, and its gain is smaller.
- **Decides line of the log.** ``- **Decides**: `go-fast-tier` adopted``.

### Parsers without limit controls

A parser generated with `-no-limits` counts no units: its fast tier has no counter, no compute checks and no context
(the options reject a context and a finite `Compute` there, as today). The host's `UnitsCheck` is the largest
`uint64`, so the checks that remain in shared code never call `PollUnits`.
- It keeps the depth counter, the error of the depth limit and the UTF-8 bail-out.
- It may share prefixes that call memoized rules, since it counts no units ([D3](#alternatives-considered)).

The differential tests run every corpus grammar both with and without limit controls.

### Compatibility and backend support

- **Callers.** Only generated Go changes. No caller-visible behavior changes, except `Used` of a `LimitCompute` error,
  within the overshoot. [Optimization settings](../../../spec/runtime/optimization-settings.md) states this
  exception.
- **Library.** The library interface grows by `rt.StartFast`, `rt.FinishFast`, `FastFirst`, `FastLookup`,
  `FastStore` and `FastSkip`, under a new protocol version; for `Parse` by `FinishFastNode` and its operations on
  positions, under another one; and for typed parses by `TStartFast`, `TFinishFast` and the forms of the memo doors
  on `TParser`, whose entries hold values, under a third one.
- **Generated code.** It grows by roughly the size of a compact hand-written parser per entry point. The setting
  `go-fast-tier` turned off prints the exact tier only and keeps today's size.
- **Serialized formats, the VM and generated TypeScript.** No change.
- **Docs.** The [generated parsers](../../../spec/runtime/generated-parsers.md) specification gains a paragraph:
  selection is unobservable, and a failing input may be parsed twice. The optimization catalog gets the G480 page and
  log 212.

### Implementation sequence

1. **This record**, reviewed and accepted.
2. **The analysis of record 095**, with the items above.
3. **The fast `Recognize`** behind the G480 control:
   - selection, bail-out, lazy diagnostics, dispatch, shared leaf prefixes, scan loops, block units, checks,
     context, the nesting count and the UTF-8 bail-out;
   - the differential tests;
   - a timed window for JSON, calculator, minilang and golang `Recognize`.
4. **Typed `ParseValue`**, as [Typed `ParseValue`](#typed-parsevalue) states.
5. **Operators Rule** precedence climbing.
6. **Positions and nodes** for `Parse`, as [Positions and Nodes for `Parse`](#positions-and-nodes-for-parse) states.
7. **The default limit discharged** for Linear grammars, after record 079's proof.
8. **TypeScript.**
9. **Memo-door elision** in the fast tier.

Each step amends this record and lands on its own.

## Alternatives Considered

- **One tier, protocol costs removed one by one.** This is the current course. Its ceiling is the exact recognizer's
  189 instr/byte on JSON, 4.6 times the hand-written typed parse. Failure registration and `any` values are
  properties of the protocol, not of any one helper.
- **Rule-level bail-out.** It would cost less than a whole re-parse on failing inputs, but it is unsound: the
  farthest failure is global to the parse.
- **A fast tier without units.** It would be faster by about 7% on JSON. But a parse with limit controls must decide
  `LimitCompute` from the units, and a bail-out on every limit would need a bound to prove that the limit cannot trip.
  The units stay until record 079's proof discharges the default limit for Linear grammars.
- **D3: sharing prefixes that call memoized rules under limit controls.** This would help duckdb and minilang. It changes
  exact units unless the specification defines the second call as memo-answered, so it is kept for parsers without
  limit controls.
- **Validating UTF-8 up front instead of bailing out.** This is the pass that the fast tier removes. Bailing out at the
  first invalid sequence that matters keeps valid input free of that pass.

## Testing

**Differential, against the exact tier.** It covers the corpus grammars and inputs, the generated-parser fuzzers and
the alpha-parsers inputs. Fast-tier acceptance implies exact acceptance with equal units. Exact acceptance with fast
rejection is allowed only as a bail-out, and its rate is reported per grammar.

**Parity by setting.** The parity tests generate each grammar with `go-fast-tier` on and off and compare, as the parity
tests of other settings do. No run-time option chooses the tier.
- They compare outcomes, errors and unit totals.
- At a `LimitCompute` interruption they compare the decision, and `Used` when a check inside the host raised it;
  elsewhere `Used` may differ within the overshoot.
- A `Compute` limit equal to the total and one less, for an input whose limit is crossed inside a memo door.
- A `Depth` limit equal to the peak nesting and one less, for a grammar whose recursion passes memoized calls.

**Dispatch after a failed selected alternative.**
- Grammar: `outer = x "z" / "a" "c"`, `x = A / B`, `A = "a" "b"`, `B = m "c"`, with `m` a memoized rule.
- Input `ac`. Dispatch in `x` selects `A`, which fails after advancing. The units of `B`'s failure, and `m`'s memo
  bookkeeping, are added at `A`'s failure exit.
- The test checks the units, and the memo report of `SetMemoReport`, against the exact tier.

**Restores.** `x? y` with `x` failing after advancing, and the same under a loop and a choice, each with non-ASCII
input before the failure, so that `adj` is restored.

**Boundaries:**
- **Depth:**
  - `{"a":` repeated 25,000 times, `1`, then `}` repeated 25,000 times;
  - `[` repeated 33,333 times;
  - the nesting limit set to the peak, and to the peak less one;
  - the fast tier itself reports the error at the peak less one.
- **Compute:**
  - a limit equal to the total, and one less;
  - a scan longer than 4096 units;
  - a literal longer than 4096 bytes.
- **Invalid UTF-8:**
  - an invalid byte at a dispatch;
  - one inside a scan;
  - one under a negative lookahead of the literal U+FFFD;
  - a truncated sequence at the end of input;
  - both position units.
- **Context:** canceled before the call, and canceled after 256 units.
- **Without limit controls:** the corpus generated with `-no-limits`, outcomes compared.
- **Recovery:** a `#recover` that fires, and one that does not.

**Long tier.** Large inputs and the fuzzer corpora run in the long tier.

## Performance and Results

The evidence for the design is in [Motivation](#motivation); none of it is a timing.
[Record 212](../../optimizations/logs/212-the-go-fast-tier-setting.md) holds the timings, the instruction counts, the
memory and the sizes of the generated parsers, and the decision on the profiles.

## Decisions

1. **Interruptions in the fast tier.** The fast tier ends the invocation itself with a context error or
   `LimitCompute`, as [Checks](#what-the-fast-tier-reproduces) states, and with `LimitDepth` at the entry past the
   limit ([The host](#selection), item 2). The alternative, a bail-out to the exact tier, would cost a hostile input
   two parses for the same decision.
2. **The control of G480** is the setting `go-fast-tier`. Turning it off prints the exact tier only.

## Limitations and Open Questions

- **Two parses of a failing input.** A failing input costs up to two parses, in time and in allocated bytes: measured
  on JSON, XML and CSV, up to 1.83 times the instructions and up to 1.85 times the bytes of the exact tier alone. The
  bytes of the first parse are garbage when it ends; the peak of the live heap is within 3% and at most a few
  kilobytes are retained. Callers that mostly parse invalid input use a Document, or generate with `go-fast-tier` off.
- **A finite Memory limit.** A parse with one runs the exact tier only, since the fast tier does not count the bytes
  that the limit bounds. A default Memory limit would therefore send every call with default options to the exact tier
  until the fast tier has a bound of its own.
- **Unverified so far.**
  - Units of a hand-lowered Operators Rule.
