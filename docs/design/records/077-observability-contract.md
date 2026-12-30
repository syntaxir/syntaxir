# 077. Observability Contract

- **Status**: Implemented
- **Author**: @ornew
- **Date**: 2026-11-21

## Summary

The engine, generated Go parsers and generated TypeScript parsers report parses through one contract: one trace event
and one profile, one set of observation options with one meaning, and one examined end per call. The examined end is
exact in every producer. This record supersedes the observability parts of
[014](014-tracing-and-profiling.md) and [043](043-generated-parser-observability.md): the observation API, the event and
profile shapes, and the examined end. Their command-line and measurement content stands. The normative text is
[Tracing and Profiling](../../../spec/runtime/observability.md).

## Motivation

Before this record, the engine and the generated parsers defined separate types. The engine's trace event carried
lookahead and reused elements and the generated one carried an examined-known flag and a skip reason. Profiles were
opaque in one producer and a snapshot in the other. TypeScript had a third shape, and its examined end was not measured
outside a Document parse. A tool that reads traces or profiles needed a code path per producer, and the same option
name could mean a different thing in each. The examined end is the input that a call's result depends on, which is the
quantity that memoization and incremental reuse rely on; a value that is sometimes unknown cannot be trusted by them.

## Decision

### Observation Options

The four options `WithTrace`, `WithProfile`, `WithTraceFilter` and `WithTraceMaxDepth` have the same meaning in the
engine and in generated Go parsers, and TypeScript takes them as fields of its parse options.

- Several trace functions and several profiles each receive the whole parse, in the order given. A nil (or `null`)
  function or profile is ignored.
- The trace filter and the depth limit select only what the trace functions receive. They never change the parse or
  what the profiles record. When one is given twice, the last applies.
- A `Document` keeps the options given at its creation as defaults. Trace functions and profiles given to one parse
  add to the defaults. A filter or depth limit given to one parse replaces the default for that parse only.

### Events and Profiles

Trace events and profiles are defined once in the shared package `instrument` (`syntaxir.dev/sxir/pkg/runtime/instrument`),
and every producer uses those types. The engine and generated Go re-export them; TypeScript exports the same fields
under their JSON keys in camelCase.

- An event is `enter`, `exit` or `skipped`. A skipped call carries a typed skip reason, which the engine never emits.
- A field that only some producers can fill is documented in the specification with the producer that fills it. The
  generated parsers report `reusedElements` as 0; lookahead is filled by every producer.
- A profile is opaque. Each parse records into its own recorder, and a snapshot is an owned copy with rules sorted by
  name. Profile time excludes the trace functions, and TypeScript reports it in milliseconds.

### Examined End

`examined` is the exact exclusive end of all input that the call examined: every unit below it can change the call's
result or its examined range, and nothing beyond it was looked at by the call or by a call it used. There is no
"known" flag and no unknown state in any producer.

The generated `Document` reuse frontier is a different quantity. It bounds what a reused result may depend on, is
kept for reuse, and is not reported in traces or profiles.

### Cost

Observation has a cost only when it is requested. An observed parse runs a separate traced path that records exact
examined ends; a plain parse, in any producer, records nothing extra. A parse with a profile but no trace function
pays for the profile's counts, not for the event delivery.

## Alternatives Considered

- **Keep a per-producer shape with an examined-known flag.** Rejected: two producers would mean two meanings for
  `examined`, and every consumer would need to handle an unknown state.
- **Report the generated Document's reuse frontier as `examined`.** Rejected: the frontier is conservative and is
  larger than the examined end, so the trace would report input the call did not look at.
- **Record exact examined ends in every parse.** Rejected: unobserved parses would pay for data no one reads. The
  separate traced path keeps plain parses at their previous cost.
- **Give TypeScript its own trace shape with fewer fields.** Rejected: one shape lets a tool read traces from any
  producer, and the fields a producer cannot fill are documented as such.
- **Let the trace filter and depth limit change what profiles record, or apply to some trace functions only.**
  Rejected: a profile that depended on the selection would not describe the parse, and a selection per function would
  need a second way to name a function. The selection belongs to the parse and applies to every trace function.
- **Match a perturbed parse with the original by call key in the oracle.** Rejected: a key hides context that the trace
  does not show, such as the values of variables and the seed a growth reads, so it can flag correct ends or pair calls
  from different contexts. The oracle matches the two parses in lockstep.
- **Leave token insertion and Documents after edits out of the oracle.** Rejected: the examined end is part of the
  contract on every observed route, and reuse after an edit is where an inexact end causes harm.

## Testing

- `TestTSObservationsAgreeWithEngine` compares TypeScript events and profiles with the engine's over parse, recognize,
  document and edit routes.
- `TestGuardsKeepObservedCalls` and `TestTSGuardsKeepObservedCalls` compare the events and profiles of generated Go
  and TypeScript parsers with those of the same parsers without first-character guards, and
  `TestSkippedCallExaminedEnds`, `TestTSSkippedCallExaminedEnds` and `TestEngineSkippedCallExaminedEnds` check the
  examined end of a call that the failure of a skipped call answers.
- `TestGeneratedTSObservationOptions` checks the meaning of the options in TypeScript, including the Document defaults.
- `TestEngineObservationMutants` checks that the agreement tests fail on deliberately broken observation code in the
  engine, generated Go and TypeScript.
- The examined oracle below checks the examined ends of every producer against definitions that run none of their
  code: `TestExaminedOracle` for the engine, `TestObservedExaminedEndsAreExact` for generated Go and
  `TestTSObservedExaminedEndsAreExact` for generated TypeScript compare each exit with the reference evaluator, on the
  generated corpus and on shapes chosen for the reference in the `codegentest` package.
- `TestEnginePerturbation`, `TestGeneratedPerturbationAndHighWater` and `TestTSPerturbation` check the examined ends of
  the producers by perturbation, and `TestEngineStreamHighWater` and `TestGeneratedPerturbationAndHighWater` by the
  stream high-water mark. The default tier runs the engine's on the shapes of the `codegentest` package; the long tier
  runs all of them on those shapes and a representative part of the generated corpus.
- `TestEngineExaminedMutants` checks that the oracle fails on examined ends that are one slot too small and one slot
  too large in the engine, the generated Go library and the generated TypeScript library (the TypeScript end that is
  too large by the comparison with the reference), and that perturbation and the high-water mark fail on broken checks
  of their own.

## Examined Oracle

The examined end is a release gate, so it is checked against definitions that do not run the producers' code. The
oracle has three parts. Each applies to the observed parses of the engine, on every backend, and of the generated Go
and TypeScript parsers, on their routes (typed value, parse, recognize, stream and Document parses, as each producer
has them), in both position units.

1. **Unmemoized reference evaluator.** A small interpreter of the grammar, in `internal/testing/examinedref`, evaluates
   each rule by the definitions of the language specification, without memo entries, contexts, first-character dispatch
   or generated code, tracks the examined end of each call itself and reports every exit. Every exit that a producer
   reports must be an exit of the reference: a call of the same rule at the same position with the same binding level
   that returned the same match, end and examined end. A key may have several reference outcomes: the steps of a growth
   of left recursion, and calls made with different variable values or token insertions on their paths. A skipped call
   must match a failing evaluation of its key in the reference, not a read of the seed of a growth in progress, and the
   start call must return exactly the reference's result. A producer may make fewer calls than the reference (memo hits,
   resumed repetitions of a Document, calls skipped by their first character) but none that the reference does not make.

   The reference evaluates the whole language: terminals in both units, with the slots that decoding a byte sequence
   examines; anchors; sequences, choices, repetitions, options and lookaheads; cuts; `#recover`; `#missing`, with and
   without token insertion; `#ignorecase`; attributes; inline actions, as calls of their hidden rules; Operators Rules
   and level-restricted calls; predicates and variables; and the action language: Value Actions of rules, inline
   actions, Operators Rule operands and operators (`$lhs`, `$op`, `$rhs`) and whole-rule actions (`$value`), struct and
   named node constructors, zero values of unset fields, casts to every Type, including structs and joins named by
   aliases, the built-in functions, and the `expected` and `message` fields of an inserted token (its message is that of
   a parse that records no expectations, as every route that inserts tokens runs). A runtime error of a Value Action
   aborts the parse, also on a path that is abandoned and inside a lookahead, and recognition runs only the actions that
   predicates read. The reference records each error and goes on. A producer that runs every action must abort at the
   first error in evaluation order: it reports the reference's exits before that action, and its last report is the last
   of them. A recognizer may abort at any error or complete. A route that refuses a grammar, such as missing-token
   recovery outside Closure whole-input parsing, must refuse it before any call, with the refusal's error; any other
   parse is compared. Left recursion grows by the rules of the runtime specification: the leaders of the cycles of left
   calls come from the Rule Facts definitions of the core IR specification, computed for the parse with or without token
   insertion, only leaders grow, and the other rules of a cycle are evaluated again in each step.

2. **Perturbation.** For an observed parse of an input x of length n, each distinct examined end c of an exit with 0 <=
   c < n is a change point for substitution and truncation, and n is always the change point of extension, whether or
   not an exit reports it: an end that a producer under-reports at the end of the input shows only there. A perturbation
   of x at c agrees with x on every slot below c and differs from x in every slot at or beyond c that either input has:
   every unit from c replaced by another (substitution), x cut at c (truncation), or x followed by one unit of the
   alphabet of the grammar's characters, the units of x and NUL, or by x itself (extension), which changes slot n and
   every slot after it. In code points, a perturbation whose first c units do not decode as those of x is dropped and
   counted. The parse of x is run twice, which must give the same events, and the parse of the perturbation once; the
   events are compared in order. Up to their first difference the two parses made the same calls with the same
   results, so a call whose result is a function of the input from its position on was the same computation in both,
   and the read of a changed slot that caused the difference happened inside it if it is running at that point: each
   such call's exit, in each parse that has it, must have an examined end greater than c. A difference with no running
   call, such as the whole-input check after the start call returned, constrains nothing. Two kinds of calls depend on
   more than that input, and are not checked:

   - In a grammar whose predicates read variables, a call is checked only when c is at least the largest end of a
     matched exit reported before the call's enter event, since a variable can carry input read before the call into
     it.
   - Inside a growth of left recursion, a call of a rule of the growing cycle at the growth's position depends on the
     seed and the step of the growth as well. A growth step ends without an event, so a step that one parse completes
     and the other does not can be followed by identical events, and such a call can be entered in different steps of
     the two parses. A call is not checked when an enclosing running call at its position belongs to the same cycle of
     left calls, from the Rule Facts that the reference grows by. The enclosing calls, which decide the steps, are
     checked, and part 1 checks the exits of the exempt calls exactly.

   Perturbation shows examined ends that are too small; an end that is too large is the stream high-water mark's to
   show.

   Perturbation runs on every route that a producer has, the reparse of a Document after an edit included: the
   Document of x is edited to the perturbation from c on and parsed again, against the same edit of x to itself.

3. **Stream high-water mark.** A stream parse reads from a reader that delivers one byte per read and returns the end
   of the input only on a read after the last byte. Let `Needed(e)` be the input a parse must have read to have
   examined the slots below `e`, as [Tracing and Profiling](../../../spec/runtime/observability.md#engine-tracing)
   defines it. When an exit is reported, the parse has read `Needed(Examined)` of the call; the parse reports exactly
   one exit of the start call; and when it returns, it has read exactly `Needed(H)`, where `H` is the greater of the
   start call's examined end and, when the start call matched and the parse requires the whole input, its end plus
   one. The whole-input check belongs to the parse, not to the start call, so the start call's examined end does not
   include the slot it examines.

Independence: the reference reads the grammar through the frontend only (the parsed grammar, not Core IR, Exec IR or
any lowering), and its matching, growth and examined rules are written from `spec/language`, `spec/runtime` and
`spec/core-ir`. Perturbation and the high-water mark use only the producers' events and the input. None of them shares
code with the engine, the backends, the memo or the generated runtimes, so an error in those cannot agree with them by
construction. Each part is checked by mutants of its own rules and of its comparison (`TestReferenceMutants` and the
mutants of perturbation and the high-water mark), which must make the oracle fail. A mutant of the reference must fail
a shape that the oracle passes without it, so that a shape on which a producer differs cannot hide it. A rule whose
breaking changes only the shape of a value, such as the associativity of an operator, has no mutant: no exit carries
that shape.

The reference evaluates the whole action language itself, from `spec/language/actions.md` and
`spec/language/types.md`, rather than only the values that matching determines.
The producers' evaluator of actions runs on the state of a parser: it needs the capture frames of a compiled program, the
parser's variables, node arena and budget, and terms lowered through the middle end. Reusing it would tie the
reference to that state through an adapter that is itself a second interpreter boundary. Action values are not the
property under test, but predicates read them and so decide matches and examined ends: a grammar whose predicates read
action values has exact examined ends like any other, and the oracle checks every grammar of the corpus. A construct
that the reference cannot evaluate fails the test.

The oracle's review found gaps in the language specification, which the reference follows as it now states them. The
leader of a cycle of left calls depends on declaration order only, and the hidden rules that the inline actions of a
rule lower to are declared right after it, in the order of their numbers, so such a rule never leads a cycle
([Growths of Left Recursion](../../../spec/runtime/parsing.md#growths-of-left-recursion) and
[Actions](../../../spec/language/actions.md)). A cut failure of an infix or postfix candidate fails the expression, as
one of a prefix candidate does ([Operators Rule](../../../spec/language/operators-rule.md)). `#ignorecase` is lexical:
it reaches the expression of an inline action written inside it but not the rules that expression calls
([Pragmas](../../../spec/language/pragmas.md)).

Limits of the claim: the frontend is outside it.

## Limitations and Open Work

- Perturbation leaves out the calls that depend on more than the input from their position on (variables, and calls of
  a cycle inside its growth). Their exits rest on the comparison with the reference evaluator alone.
- Only the engine and generated Go parsers have stream parses, so the stream high-water mark checks those two; an
  examined end of the generated TypeScript parsers that is too large rests on the comparison with the reference.
- The reference evaluates the values of Value Actions as well as the values that matching determines
  (the values of the `examinedref` package), so a grammar whose predicates read action values is compared like any
  other.
- The specification's limitations list the remaining differences between the backends, such as first-character skips
  of calls that fail on the next character.
