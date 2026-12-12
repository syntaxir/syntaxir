# 092. Two-Tier Generated Go Parsers

- **Status**: Proposed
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
- **No new observable behavior.** No entry point, option or default changes. The selected tier is invisible except
  in time and in the instructions spent.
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

- Reader inputs, streams, Documents, `ParsePrefix`, missing-token insertion, expectations, observation and a finite
  `Memory` limit. They keep the exact tier, which serves them today.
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
- `Memory` resolves to `Unlimited`;
- the option set is valid. An invalid option, such as `Unlimited` depth on a parser that nests calls on the host
  stack, keeps the exact tier's error.

The position unit of `WithUnit` and the context of `WithContext` do not prevent the fast tier; both are served as
below. Otherwise the entry point runs the exact tier, which is unchanged.

```go
func Recognize(input string, opts ...sxirruntime.ParseOption) error {
	if o, ok := rt.ResolveFast(input, opts); ok { // proposed helper: selection above, limits resolved once
		switch r := fastRecognize(input, o); r {
		case rt.FastAccept:
			return o.Finish() // report the units of the fast tier
		case rt.FastInterrupted:
			return o.Err() // a context error or LimitCompute, decided as below
		}
		// rt.FastBail: fall through
	}
	return exactRecognize(input, opts)
}
```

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

- **Input advanced over** is the difference of byte positions. Under `CodePoints`, the code points are that difference
  less the continuation bytes passed. The parser keeps the continuation bytes in a running count `adj`, updated only
  by terminals that can advance over non-ASCII input.
- **A skipped alternative.** An alternative that dispatch never enters counts the static units that the evaluation of
  it would count before failing, as given by the failure summary of record 095.
- **A shared prefix.** A prefix of rules that call no rule, shared by two alternatives or by a loop element and what
  follows the loop, is evaluated once. Its units are counted as many times as the plain evaluation evaluates it.

**Memo.** In the first stage, every rule that an ordinary parse memoizes keeps the memo of the spec in the fast tier:
- the same keys, with twins separate;
- the same call counters;
- the same store policy;
- the same three-evaluation bound.

A call that dispatch skips performs the memo bookkeeping that the call would perform, by the emulation that the exact
tier's guards already use. The unit total therefore depends on the memo state exactly as in the exact tier.

A later stage may remove the door of rules that the evaluation provably never calls twice at a position, under these
conditions:
- the condition is aware of FOLLOW and covers recovery skips and growth bodies;
- it applies in ordinary parses only;
- the exact tier keeps the door and serves as the oracle that the claim holds.

That stage amends this record.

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

1. **On a failure that no enclosing choice, option, loop or lookahead of the fast tier absorbs.** This covers a parse
   that fails, the trailing end-of-input check, and an action or predicate run-time error.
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
   - The fast tier keeps a nesting counter, added once per lowered function with the number of recursive entries the
     function stands for.
   - At each entry it compares the counter plus the function's **static peak** with the limit. The static peak is the
     largest number of further entries that the evaluation can have open at once before the next check of the counter.
   - The peak includes the entries of calls that fail and of alternatives that dispatch skips. The evaluation would
     enter those calls before failing, and an entry that exceeds the limit ends the parse with `LimitDepth` even when
     the call would then fail at its first byte.
   - Calls that the memo answers do not nest, so counting them as entries only makes the bail-out earlier.
   - The bail-out is conservative. The exact tier then reports `LimitDepth` at the exact nesting, or completes.

The bail-out is not an error. It discards the fast tier's work and its units, and the exact tier starts from zero.

### Lowering

The fast tier is a lowering profile of the Exec-stage module. Each step below is a pass or a printer feature with a
registry entry and a control, as record 080 requires. Mechanism G480 is the fast tier as a whole.

- **Lazy diagnostics.** No `Expect`, no farthest failure, no `Where`, no expectation filters. A failure is a return
  value or a jump to the backtrack point.
- **Dispatch.** Consider a choice, an option exit or a loop exit whose alternatives the analysis of record 095 proves
  exclusive by the next byte or by the end of input. The fast tier lowers it to one switch or class-table lookup. Each
  case adds the static units of the alternatives that the evaluation would try and fail before the one selected.
  Other choices keep ordered evaluation with position restore.
- **Shared leaf prefixes.** Alternatives that begin with the same matchers that call no rule share one evaluation of
  them, as above. A shared prefix that calls memoized rules is not shared in a parser with limit controls. The units
  of a second evaluation of such a prefix depend on the adaptive memo state, which sharing would change.
- **Scan loops on locals.** Repetitions of classes, and rules that only scan, are loops over local copies of the
  input and position with one class table per grammar. They write the position once, and they check per chunk of
  at most B units.
- **Calls.** A rule called from one site is inlined. Every other rule is one function, with no wrapper and body pair.
  Position restore happens at the backtrack point that needs it, and not at all where failure bails out.
- **Positions.** The fast tier works on the bytes of the input string. It builds no position index and validates
  nothing in advance.

The first stage prints the fast tier for an entry point only when every rule reachable from its start rule is within
this subset:
- sequences, choices, options, repetitions, lookaheads and terminals;
- calls of rules that are not left-recursive;
- `#recover`, which bails out as above;
- no Operators Rule, predicate, binding, variable or action whose evaluation the twin needs.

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
  evaluation in order (expectations and calls), the memoized calls it makes, and `Depth`, the peak nesting of
  recursive entries it reaches. A skipped alternative adds the units of those events, performs the memo bookkeeping of
  those calls, and adds `Depth` to the static peak of the depth bail-out.

This record owns, in the fast tier's lowering:
- FOLLOW, through call-site continuations;
- the classes of decisions (one byte, after a shared prefix that calls no rule, after a shared prefix that calls
  memoized rules, or ordered);
- the syntactic identity of shared prefixes.

FOLLOW stays here until a second consumer needs it. An analysis result that the fast tier cannot use only leaves a
construct in its general form.

### Compatibility and backend support

- **Callers.** Only generated Go changes, and no caller-visible behavior changes.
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

## Alternatives Considered

- **One tier, protocol costs removed one by one.** This is the current course. Its ceiling is the exact recognizer's
  189 instr/byte on JSON, 4.6 times the hand-written typed parse. Failure registration and `any` values are
  properties of the protocol, not of any one helper.
- **Rule-level bail-out.** It would cost less than a whole re-parse on failing inputs, but it is unsound: the
  farthest failure is global to the parse.
- **A fast tier without units.** It would be faster by about 7% on JSON. But a parse with limit controls must decide
  `LimitCompute` from the units, and a bail-out on every limit would need a bound to prove that the limit cannot trip.
  The units stay until record 079's proof discharges the default limit for Linear grammars.
- **Sharing prefixes that call memoized rules under limit controls.** This would help duckdb and minilang. It changes
  exact units unless the specification defines the second call as memo-answered, so it is kept for parsers without
  limit controls.
- **Validating UTF-8 up front instead of bailing out.** This is the pass that the fast tier removes. Bailing out at the
  first invalid sequence that matters keeps valid input free of that pass.

## Testing

**Differential, against the exact tier.** It covers the corpus grammars and inputs, the generated-parser fuzzers and
the alpha-parsers inputs. Fast-tier acceptance implies exact acceptance with equal units. Exact acceptance with fast
rejection is allowed only as a bail-out, and its rate is reported per grammar.

**An internal hook forces each tier.** With it, every existing generated-parser test runs on both tiers.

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
  - one under `!"�"`;
  - a truncated sequence at the end of input;
  - both position units.
- **Context:** canceled before the call, and canceled after 256 units.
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
