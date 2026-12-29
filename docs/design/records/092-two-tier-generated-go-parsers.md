# 092. Two-Tier Generated Go Parsers

- **Status**: Accepted; the [amendment on finite memory limits](#proposed-amendment-finite-memory-limits) is Proposed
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
- It has one exit it cannot decide itself, the **bail-out**. On a syntax failure, a recovery that fires, an invalid
  UTF-8 sequence, or a nesting that could reach the depth limit, it abandons its work. The entry point then parses
  the whole input again in the exact tier, which decides the normative outcome.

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
  time and in the instructions spent. With `Memory` unlimited, `Used` of a `LimitCompute` error may also differ within
  the overshoot of the checks, as it may between backends; the decision is the same. With a finite `Memory` it does not
  differ ([Compute Stops](#compute-stops)).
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

- Reader inputs, the stream entry points, Documents, `ParsePrefix`, missing-token insertion, expectations and
  observation. They keep the exact tier, which serves them today. The batch entry points of a grammar with `#stream`
  keep the fast tier: there `#stream` is an ordinary repetition.
- Deciding a finite `Memory` limit. Only the exact tier reports `LimitMemory`; the fast tier hands over to it
  ([Finite Memory Limits](#proposed-amendment-finite-memory-limits)).
- The VM and generated TypeScript. TypeScript gets the same lowering profile in a later stage. The VM is unchanged.
- Changing the memo policy, the unit table or any other normative definition. The fast tier reproduces them.
- A second analysis. The fast tier consumes the FIRST-set and failure-summary analysis of record 095, shared with
  the exact tier's skip widening and leaf reuse.

## Design

### Selection

An entry point that has a fast tier resolves its options as today, and checks the `Input` limit before any work, as
today. It runs the fast tier only when all of these hold:

- the entry point is `Recognize`, `Parse` or `ParseValue` on a string input (the first stage prints `Recognize`
  only);
- no `WithMissingTokens` limit is set;
- no expectations, trace, profile or other observation is requested;
- `Memory` resolves to `Unlimited`, or is finite and not below the count that the fast tier starts with
  ([Finite Memory Limits](#proposed-amendment-finite-memory-limits));
- the option set is valid. An invalid option, such as `Unlimited` depth on a parser that nests calls on the host
  stack, keeps the exact tier's error.

The position unit of `WithUnit` and the context of `WithContext` do not prevent the fast tier; both are served as
below. Otherwise the entry point runs the exact tier, which is unchanged.

```go
func Recognize(input string, opts ...sxirruntime.ParseOption) error {
	if p, ok := rt.StartFast(recRules[0], input, opts); ok { // selection above, the host taken and started
		q := fastParser{src: input, p: p}
		if err, done := rt.FinishFast(p, q.main); done { // accepted, or stopped by the context or the compute limit
			return err // after the final check and the report of the units
		}
		// a bail-out: fall through
	}
	return exactRecognize(input, opts)
}
```

**The host.** The fast tier's state is the generated `fastParser`: the input string, the byte position, `adj`, the
lookahead depth, and `p`, the **host**. The host is a `*rt.Parser` of the exact tier, which `StartFast` takes from the
library's pool and starts with the options it resolved, over the input prepared as the exact tier prepares it. The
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
   that the memo answers. The fast tier bails out as [Bail-outs](#bail-outs) states, and the exact tier then reports
   `LimitDepth` at the same entry and count, or completes.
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
     `p.Pos` and calls `FastLookup`, and `FastStore` after its body. Both are printed by the library's printer from the
     operations of the Exec IR function `call` that prints `Call`, for no Document, observation, missing tokens, values,
     expectations, recovered errors or left-recursion context.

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

A limit or context error that a check raises, in the fast tier's code or inside the host, ends the fast parse as an
interruption, which `FinishFast` reports. Since the counter is exact at every check and the checks are the exact
tier's, a `LimitCompute` error raised inside the host reports the `Used` that the exact tier reports at the same
check. A bail-out returns the host to the pool, and the exact tier parses with a parser of its own. `StartFast`,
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

With `Memory` unlimited, `Used` may differ from the exact tier's within the overshoot, as it may between backends. A
hostile input that trips the limit therefore costs one parse, not two ([Decisions](#decisions), 1). With a finite
`Memory`, a stop at the compute limit is reported only under the conditions of [Compute Stops](#compute-stops).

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
4. **Before any call whose nesting could exceed the `Depth` limit.**
   - The nesting count is the host's `p.Depth` ([The host](#selection)). A lowered function adds at once the number
     of recursive entries it stands for.
   - At each entry it compares the counter plus the function's **static peak** with the limit. The static peak is the
     largest number of further entries that the evaluation can have open at once before the next check of the counter.
   - The peak includes the entries of calls that fail and of alternatives that dispatch skips. The evaluation would
     enter those calls before failing, and an entry that exceeds the limit ends the parse with `LimitDepth` even when
     the call would then fail at its first byte.
   - Calls that the memo answers do not nest, so counting them as entries only makes the bail-out earlier.
   - The bail-out is conservative. The exact tier then reports `LimitDepth` at the exact nesting, or completes.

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
  call stores one, and returns the end of the match, or the position of the call for a failure. Only a left-recursion
  leader has a function for its body too, since its growth evaluates the body repeatedly.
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

Other grammars keep the exact tier only, and the generator states the first construct outside the subset. Later
stages widen the subset in this order: typed lowering for `ParseValue`, the Operators Rule, then positions and nodes
for `Parse`.

The Operators Rule will be lowered as precedence climbing:
- the carry of record 087 provides the settled outcomes;
- the loop records the failure;
- any line whose operator parts are not literals falls back, per Operators Rule, to the general evaluation.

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
  those calls, and adds `Depth` to the static peak of the depth bail-out.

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
- **Default.** Off while the first stage lands.
- **Lifecycle state.** Experiment while the first stage lands: off in every profile, with its parity tests. The
  record that measures it in a window decides the state.
- **Expected values.** On in `speed` and `memory` and off in `size`, because the fast tier adds code. These are
  expectations, not decisions: the adoption record sets the profile values from its measurements.
- **Objective.** Speed of successful batch parses.
- **Axes.** Instructions retired, time, allocations, bytes allocated, generated code size and compile time.
- **Backends.** The Go recognizer in the first stage. The Go Node and typed Go backends join in the later stages.
- **Witnesses.** The corpus grammars inside the stage's subset.
- **Acts with.** None.
- **Independence.** The fast tier reads the analysis of record 095 whatever the values of `first-sets`, `leaf-reuse`
  and `guards`, and turning those off changes only the exact tier. In the same way, the Flow passes that inline literals (`inline-*`) and build class tables (`class-tables`) shape
    only the exact tier. The fast tier prints its own dispatch and class tables, so with those passes off it is
    unchanged.
- **Decides line of the stage's log.** ``- **Decides**: `go-fast-tier` experiment``. When a window shows the gain,
  the log changes the Decides line to adopted, with the profile values.

### Parsers without limit controls

A parser generated with `-no-limits` counts no units: its fast tier has no counter, no compute checks and no context
(the options reject a context and a finite `Compute` there, as today). The host's `UnitsCheck` is the largest
`uint64`, so the checks that remain in shared code never call `PollUnits`.
- It keeps the depth counter and the depth bail-out, and the UTF-8 bail-out.
- It may share prefixes that call memoized rules, since it counts no units ([D3](#alternatives-considered)).

The differential tests run every corpus grammar both with and without limit controls.

### Compatibility and backend support

- **Callers.** Only generated Go changes. No caller-visible behavior changes, except `Used` of a `LimitCompute` error,
  within the overshoot. [Optimization settings](../../../spec/runtime/optimization-settings.md) states this
  exception.
- **Library.** The library interface grows by `rt.StartFast`, `rt.FinishFast`, `FastFirst`, `FastLookup`,
  `FastStore` and `FastSkip`, under a new protocol version.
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
     context, nesting peak and the UTF-8 bail-out;
   - the differential tests;
   - a timed window for JSON, calculator, minilang and golang `Recognize`.
4. **Typed `ParseValue`.**
5. **Operators Rule** precedence climbing.
6. **Positions and nodes** for `Parse`.
7. **The default limit discharged** for Linear grammars, after record 079's proof.
8. **TypeScript.**
9. **Memo-door elision** in the fast tier.

Each step amends this record and lands on its own.

## Proposed Amendment: Finite Memory Limits

**Status: Proposed.** It needs the memory count of record 106 (a default memory limit), which counts working stacks at
the observations of the limit, and lands after it. Until it is implemented, a call whose `Memory` is finite runs the
exact tier.

A default memory limit makes `Memory` finite in every call that does not ask for `Unlimited`, so a fast tier that
requires `Unlimited` would serve no ordinary call. With this amendment a finite `Memory` no longer prevents the fast
tier, for the three entry points `Recognize`, `ParseValue` and `Parse`. The tier never decides the memory limit. It
hands over to the exact tier, by a bail-out, as soon as the count of the exact tier could be above the limit.

### The Count

At an observation of the memory limit, the fast tier compares U = F + A/2 + H + G + L with the limit.

- **F, the storage in use**, is the count that the host makes today (`memoryUsed`), of the storage that the fast tier
  takes from the exact tier's allocators.
- **A** is the part of F that the chunk allocators of values counted. The term A/2 is there only in a table that leaves
  out values which the exact tier builds; the generator says so when it starts the host.
- **H, the working stacks**, is the largest value, over the observations so far, of W · (d + 2) + h. Here d is `p.Depth`
  at the observation. W is a constant of the table: the most bytes of working stacks that the exact tier holds between
  two entries that count nesting, over every path through the rules, including the alternatives that dispatch skips and
  the calls in them. h is what open loops hold.
- **G, the stacks counted by capacity**, is 3 · g · (D + 257 + e) bytes. D is the largest `p.Depth` at an observation. g
  is a constant of the table: the most bytes of open growths and open lookaheads between two entries that count
  nesting, and 0 in a grammar without left recursion. e is the largest number of entries in an alternative that
  dispatch skips.
- **L, the storage left out for good**, is a counter of the host for values that the exact tier builds and the fast
  tier does not.

Only two operations are on the path of the parse:

- *A loop* whose iterations leave elements on a working stack of the exact tier adds their bytes to h at the start of
  each iteration, the failing one included, whose frame stays as well. h is set back to its value from before the loop
  no earlier than where the exact tier gives the elements back: at the end of the loop for children; at the end of the
  rule's body for the trail; and for capture frames and their slots after the rule's action and the conversion of its
  value, on success and on failure.
- *A value left out* adds 3/2 of its size to L where it is left out.

A function adds nothing at its entry. H and G are computed at observations only. A parser without limit controls
(`-no-limits`) has no memory limit and prints none of this.

### The Terms

The table lists every term of the exact tier's count (`memoryUsed` and what it adds up), with the code that charges
it. *Same* means that both tiers run the same operation of the library at the same events, so F holds the exact
amount. *None* means that a fast parse which has not bailed out has none, and neither has the exact parse of the same
input up to the same event.

| Term | Charged by | In U |
|:--|:--|:--|
| Nodes; child lists; fields; field values; side records | `buildNode`, `NewTerminal`, `NewBranch`; `Nodes`; `fields`; `values`; `NewSide` | F for those taken; A/2, L and one chunk at the start for those left out |
| Cells of boxes | `NewBox` | Same; L for one left out |
| Growth of fields, lists converted to pairs | `countFieldWrites` | Same; L for one left out |
| Typed values: chunks that grow | `Chunk.MemoryBytes` | Same: the typed table leaves out no typed value. A table that does takes A/2, L and 2,048 elements for each type at the start |
| Typed library: nodes, value lists, fields, match cells | `arena.bytes` | Same, on the same condition; else A/2, L and one chunk each at the start |
| Typed library: capture frames and their slots | `arena.bytes`, in the arena of value lists | None: the subset of the typed table has no frame. A frame would change how the lists of that arena are packed, so admitting one needs A/2 and L for it |
| Strings that actions make | `chargeValueBytes` | Same |
| Struct values under construction | `created`, by capacity | Same |
| Capture frames of the Node library | `frameScratch.bytes`: the chunks up to the top. Frames are taken by `invoke` for a rule with captures, and by the elements of repetitions and the parts of a body with captures of their own | H, and one chunk at the start |
| Capture slots of the Node library | `frameScratch.bytes`, in chunks of requests of different lengths | H with twice their size, and one chunk of the longest request or of 1,024 slots at the start |
| Trail; saved captures; stack of children | `stackBytes`, by length; in the typed library `TParser.heldBytes` (`tstackPeak`) | H, with the element sizes of the library |
| Stacks of the generated typed parser | `Stack.MemoryBytes` | Same: the table leaves out no operation on them |
| Expectation stack | `stackBytes`, by length: without recorded expectations, at most one entry for each open record, which each memoized call opens | H. W counts each record that the exact tier opens (`Isolate`) and the host does not: those of memoized calls and of `@error`. The walks of run sites open theirs in the host |
| Kept sets of expectations | `Keep`: without recorded expectations every set has the one entry `ExpFar`, and the last equal set is reused | One chunk of 1,024 entries at the start |
| Growth records | `growBegin`, by the capacity of `gamma` | G |
| Lookahead records | `lookBegin`, by the capacity of `looks` | G |
| Dependencies, context tables and guards of left recursion | `pushFrame`, `addDep`, `ctxPop`, `useMem` | None: a growth has no context (record 098, Lemma A2) |
| Memo slots, entries, side records, chain indexes, first calls | `memoTable.chargedBytes` | Same: `FastDoor` and `FastStore` make the lookups and stores of the exact call |
| Memo of the typed library | `memoSlab`, `memoSides`, `memoIndexBytes` and the slots | Same |
| Records of scan sites | `scanBytes` | Same: the walks are calls of the host |
| Walks and records of run sites | `skips`, `skipBytes`, `skipTables` | Same, except that a stored record of the exact tier can keep the one entry `ExpFar` (`countedBytes`): the host adds its 4 bytes to L for each record that it stores |
| Walks and records of skip-run sites | the same | None: only a `#recover` whose body failed walks them, and it bails out |
| Position index | `posIndex.bytes`, 5 bytes for each started block of 64 bytes of input | The index of the whole input at the start, under `CodePoints`. Under `Bytes` only decoded text builds it (next row) |
| Decoded text of an input with invalid UTF-8 | `decodeInput`, once, at the first text over an invalid byte | F if the fast tier decodes it; otherwise L, once, where it first reads such a text without decoding: 3 bytes for each byte of input, 4 for each started block of 64, and under `Bytes` 5 more for each block, for the position index |
| Table of line starts | `lines`, for the line of an error | None: a parse with an error bails out |
| Recovered errors and their lists | `Recovered`, `errs`, `memoHeld` | None: a recovery bails out |
| Keys of memo entries, environments of variables | `chargeMemoHeld`, `Env` | None: bindings and variables are outside the subset |
| Documents, streams, missing tokens | `retained`, `pending`, `memKept`, `Document`, `Stream`, `missing` | None: they select the exact tier |

The reference build that takes capture frames from a slab (`sxir_reference_node_frames`) keeps the exact tier for a
finite `Memory`: its frames are never given back.

A test keeps the table complete: it fails when `memoryUsed`, `heldBytes` of either library, or `MemoryBytes` of the
generated typed storage reads a counter that has no row.

### Why U Is Never Below the Exact Count

Both tiers perform the same events in the same order up to a bail-out, and the fast tier observes the limit at every
event at which the exact tier does ([Compute Stops](#compute-stops) states this as an obligation). Take the terms at
such an event.

**Values in chunks.** Let S be the elements that the exact tier takes from one allocator, k of them also taken by the
fast tier and o left out: S = k + o.

- A chunk is closed only when a request does not fit in it. The allocators serve a request of more than a quarter of a
  full chunk on its own, so a closed full chunk is at least three quarters used, and the closed chunks have at most
  4/3 · S elements.
- With chunks of one size c, the exact count is therefore at most 4/3 · S + c.
- A chunk that grows has at most max(c, T/32) elements, where T is what the allocator handed out before it. T is at most
  4/3 · S and, for the chunks of typed values, the fewer than 1,024 elements of the first chunks, which double from 8 or
  64. The exact count is then at most 33/32 · 4/3 · S + 2,048 = 11/8 · S + 2,048 elements, with c at most 1,024.
- Both are at most 3/2 · S and the chunk at the start. A counts at least the k elements, so A + A/2 covers 3/2 · k, and
  L has 3/2 · o. This holds whatever the order of the requests, so it covers the change in packing that a request left
  out causes.

**Working stacks counted at observations.** The exact count is the largest number of bytes that the stacks had in use
at an observation. Take the exact tier's stacks at one observation.

- Between two entries that count nesting, the open calls are of rules on no cycle, so they form a path without
  repetition through the call graph. Outside loops, each function on it holds a number of elements that its code
  bounds. W is the maximum over these paths. d entries make d + 1 of them. The exact tier takes an entry off the
  nesting count before the action of the rule runs and gives back the frames of the body after it, so at an observation
  inside an action one more path still holds its frames: d + 2.
- A loop also holds what its iterations leave, which h counts from the start of each iteration. What an iteration holds
  only while it runs is in W.
- A skipped alternative is on no open path of the fast tier, but the exact tier can observe the limit inside it. It
  fails at its first character, so its calls are bounded by the generator, as for the nesting limit
  ([Bail-outs](#bail-outs), 4), and W includes them with their callees.
- Slots are requests of different lengths in chunks that are given back in the reverse order. Two chunks in a row hold
  more than the length of the first, so the chunks up to the top have at most twice the slots in use and one chunk.

**Stacks counted by capacity.** Growth records and lookahead records count by the capacity of a slice, which keeps the
largest length since the start of the parse, also one between two observations.

- An open growth evaluates its leader's body, which is on a cycle, so each open growth except the last has an entry of
  its own that counts nesting. An open lookahead is in the body of an open call.
- Every entry that counts nesting counts one unit and is checked. An observation runs at the first check after 256
  units, so at most 256 such entries follow an observation before the next, and `p.Depth` never passes D + 256 + e.
  This needs a unit and a check for each entry. The levels of an Operators Rule add entries without them, so admitting
  Operators Rules to the subset needs a new constant.
- A slice that grows by appending one element at a time has a capacity below three times its largest length, the
  rounding to size classes included.

**The other terms** are the same in both tiers, are absent, or are in the start value.

U never falls: F and A only grow in a batch parse of a string, L only grows, and H and G take the largest value so far.
The exact count never falls either.

### The Hand-Over

The start value, the sum of the constant terms, is compared with the limit before the fast parse starts. A limit below
it runs the exact tier directly, since the fast tier could not complete.

Every observation of the memory limit in the fast tier is the one comparison of U with the limit, after the context and
before the compute limit. The observations are those of the exact tier:

1. at the start of the parse;
2. at a check, once 256 units have been counted since the last observation, and inside a walk of the host after 256
   steps that count no unit;
3. at the end of the parse, before the end check of the counter;
4. for `ParseValue`, after the value of the start rule is complete and after its conversion to the result type.

If U is above the limit, the tier hands over. It never raises `LimitMemory`. A default limit that stands on a lower
bound of the input's length is resolved before the comparison decides, as in the exact tier.

A hand-over is possible until the entry point returns the outcome. At the start it makes `StartFast` report that the
exact tier must run. After the end of the parse, including after the conversion, it discards the finished value. The
units are therefore reported only after the last observation. A hand-over never leaves the library as a panic.

**A parse that completes** has the exact tier's outcome. U was at most the limit at each observation, and the exact
count was at most U there, so the exact tier would not have reported the memory limit.

**A parse that hands over** has the outcome of the exact tier, which parses from the start with a count of its own. An
input whose exact count ends exactly at the limit succeeds, whether or not U is above the limit.

### Compute Stops

A fast parse that finds the counter above the `Compute` limit while `Memory` is finite reports the stop only when both
hold, and hands over otherwise:

- *U is at most the limit at the stop.* The tier compares it before it reports the stop, also when fewer than 256
  units have been counted since the last observation. Then no observation of the exact tier up to the stop found the
  memory limit exceeded, and the exact tier does not report `LimitMemory` in its place.
- *The exact tier has a check at the same count.* Then it stops there too, with the same `Used`.

**The obligation on the lowering.** The fast tier has a check wherever the exact tier has one, with the same count. The
code printed today meets it, since both tiers are printed from the same lowered function with the same checks. A
lowering that moves, merges, adds or removes checks has to do one of the following:

- An added check may bail out, but it reports no compute stop and it is no observation: it does not start a new
  interval of 256 units.
- A moved, merged or removed check takes away an observation at which H and D are measured. The lowering replaces both
  by bounds that hold between observations, or keeps the exact tier's checks when `Memory` is finite.

Without the second rule even the argument for a parse that completes fails: the stacks could be at their largest at an
observation that only the exact tier makes.

A stop at the context depends on time. The two tiers may observe a cancellation at different events, as two runs of
one tier may, so nothing is claimed for it beyond the error of the context. A run-time error of an action is no stop of
the fast tier: it bails out, and the exact tier reports it ([Bail-outs](#bail-outs), 1).

### Storage at a Hand-Over

**The two parses are never held together.** The fast tier drops or gives back all its storage before the exact tier
starts:

- the host clears its references to values, lists, fields, memo entries and the chunks they are in, and to the storage
  of typed values, which no pool keeps after a hand-over;
- the scratch memory of the host goes back to the pool within its budget, cleared, where the next parse takes it. It
  refers to no value of the abandoned parse;
- the entry point keeps neither the host nor the value of a parse that handed over after its end.

So when the exact tier starts, nothing reachable belongs to the abandoned parse. The bound on the storage that a call
holds is a bound on what is reachable: at any time that is the storage of one parse, which the limit bounds. When the
collector frees the abandoned storage is not part of the bound.

### What a Caller Sees

- **Units.** `WithComputeReport` reports the units of the fast parse if it completes, and those of the exact parse
  after a hand-over. Both are the units of the exact tier. The units of an abandoned fast parse are not reported.
- **Memory.** A `LimitMemory` error always comes from the exact tier, so its `Limit` and `Used` are the exact tier's. U
  appears in no report, and a successful parse reports no memory count.
- **Time.** An input costs at most one extra parse: the fast parse up to the hand-over, whose units are at most those
  of the exact parse, then the exact parse. The factor of two of [Goals](#goals) covers it. If the default limit stands
  on a lower bound of the input's length, each of the two may count the length once.

### Cost

The path has one addition for each iteration of a loop that holds stack elements and for each value left out, and a
store where h is set back. With `Memory` unlimited they remain, because the printed functions are the same. The rest is
arithmetic at an observation. The instructions are not measured yet.

### Acceptance

These are measured before the amendment is accepted, for each entry point:

- the number of corpus inputs that hand over under the default limit of record 106, which has to be zero;
- the largest U divided by the exact count, and by the default, for each input. The target is that U is at most a
  quarter of the default.

The inputs include `,,,,` for CSV and `[1,1,...]` and `[[[[...]]]]` for JSON, where the count is large for each byte of
input, besides the benchmark corpus.

### Tests

A test hook records, for each observation of a parse in either tier, the units and the count of each term of the
table, and the number of hand-overs. A hand-over cannot be seen from outside.

- **Terms.** At every observation, each term of U is at least the same term of the exact count. A sum could hide a term
  that is too low behind the slack of another.
- **Observations.** The two tiers have the same sequence of units at observations. Mutants: a check removed, added and
  moved.
- **Hand-overs.** None on the corpus and the inputs of [Acceptance](#acceptance) under the default, and at most one for
  any call.
- **Limits.** For each entry point and both position units: the exact count, one byte less, U and one byte less, a limit
  below the start value, and a limit that is first passed at the start, at the end, and after the conversion of
  `ParseValue`. The outcome, the error with its `Limit` and `Used`, and the units are those of the exact tier, and
  nothing panics.
- **Compute with memory.** Both limits exceeded within one interval, in both orders. Mutant: a compute stop reported
  without the comparison of U.
- **Packing.** Lists just below and just above a quarter of a chunk, with small lists left out between them. Mutants:
  A/2 left out; the factor 3/2 of L left out.
- **Growing chunks.** More than 8,192 elements of one type, with the last request of the fast tier at each chunk
  boundary and one element left out. This tests the allocator directly while no table leaves out a typed value.
- **Stacks.** Nested growths (`((((`), nested lookaheads, and nested loops with captures. And a rule whose loop takes
  200 frames in fewer than 256 units and whose action then concatenates long strings, so that the first observation is
  inside the action, for a rule on a cycle and one on none. The capacity of appended growth and lookahead records is
  below three times their length, for each length up to 4,096. Mutants: growth records left out of g; lookahead records
  left out of g; h not increased; h not increased for the failing iteration; h set back before the action; W taken d +
  1 times.
- **Skipped alternatives** whose callee holds a frame. Mutant: W without the callee.
- **The default on a lower bound** of the length, with non-ASCII input under `CodePoints`: U between the limit of the
  bound and the resolved limit does not hand over. Mutant: the comparison before the limit is resolved.
- **Storage.** After a hand-over and before the exact tier starts, a collection frees the first and the last value
  chunk of the abandoned parse, seen through weak pointers, for a hand-over at a check and one after the conversion.
  Mutant: the host keeps a chunk.

### Alternatives

- **Deciding the limit in the fast tier.** It would need the exact count, with the storage that the tier does not take.
  It would save the second parse only for inputs that end near or above the limit.
- **A constant for each compute unit** in place of H and L. It costs nothing on the path, since the units are already
  counted. But the constant has to cover the worst function of the grammar at each unit, so the bound would reach the
  default on inputs whose real count is far below it.
- **Adding the stacks of a function at each entry, and never taking them back.** It needs no nesting depth and no equal
  observations for a parse that completes. But it costs an addition at each entry, and the sum over all calls is a
  multiple of what the stacks hold at any time: by estimate it passes the default on Go source from about 32 KiB.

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
  - each case passes with the depth bail-out taken or not taken.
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

The evidence is in [Motivation](#motivation). None of it is a timing. The first stage measures `Recognize` in a
timed window and records log 212 with the G480 page.

## Decisions

1. **Interruptions in the fast tier.** The fast tier ends the invocation itself with a context error or
   `LimitCompute`, as [Checks](#what-the-fast-tier-reproduces) states. The alternative, a bail-out to the exact tier,
   would cost a hostile input two parses for the same decision.
2. **The control of G480** is the setting `go-fast-tier`. Turning it off prints the exact tier only.

## Limitations and Open Questions

- **Typed adapters.** How the fast tier calls the general evaluator for predicates and actions outside the compiled
  subset is left to the typed stage.
- **Two parses of a failing input.** A failing input costs two parses. Callers that mostly parse invalid input use a
  Document, or generate with `go-fast-tier` off.
- **Unverified so far.**
  - Units of a hand-lowered Operators Rule.
  - Instruction counts of the generator's output, as opposed to the hand-lowered prototypes.
  - Any timing.
