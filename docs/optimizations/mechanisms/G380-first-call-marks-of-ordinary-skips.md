<!-- generated:facts -->
# G380: First-Call Marks of Ordinary Skips

- **Classification**: optimization ([design record 080](../../design/records/080-optimization-management.md))
- **Path scope**: Guards of generated Go parsers without limit controls whose skipped alternative calls a memoized rule
- **An eligible subset, named under Scope, of**: Go Node, Go recognizer, typed Go

| Control | Kind | Default | Profiles | State | Backends | Record |
|:--|:--|:--|:--|:--|:--|:--|
| `skip-marks` | setting (pass) | off | speed off, memory off, size off | experiment | Go Node, Go recognizer, typed Go | [197](../logs/197-first-call-marks-of-ordinary-skips.md) |
<!-- /generated:facts -->

A memoized rule defers its memoization to its second call at a position: the first call evaluates the
rule and only marks the position, the second evaluates it again and stores the entry, and the third
reuses it. A generated Go parser without limit controls counts no compute units, so its guards skip an
alternative that the next character rules out without making any effect of the calls the alternative
would make, as no parse observes them. One of those effects still changes the work of the parse: an
evaluation of the alternative would mark the first calls of the memoized rules it calls, and the skip
does not. A later call of such a rule at the position is then a first call, which is not memoized, and
the call after it evaluates the rule once more than after an evaluation of the alternative.

## Mechanism and Invariants

The pass `skip-marks` finds, for each guard of a table without logical units, the calls that the
evaluation of the skipped alternative would make before it fails at its first terminal, and keeps the
memoized rules among them, outermost first. The skip marks the first call of each at the position, as
the call would, and stops at the first rule whose call there is not a first call: that call would
consult and store its entry, which the skip does not make. The marks count no unit, store no entry and
record no expectation, so the result, the error and the expectations of the parse are those without
them; only which later calls are memoized changes. The policy counts of the first-call table count each
mark as a call, as they count the calls of a logical skip.

## Scope

The guards of the generated Go parsers built without limit controls whose skipped alternative calls a
memoized rule before its first terminal. A parser with limit controls makes the calls themselves on a
skip, units and entries included. The virtual machines take no guard whose skip passes over a call, so
they are not affected; the TypeScript parser without limit controls has the same difference and is not
covered yet.

## Controls and Measurements

The setting `skip-marks` is an experiment, off in every profile. Record 197 opens it with untimed
counts of the evaluations of rules and of the allocations of the parses.

## Evidence and Implementation

Record [197](../logs/197-first-call-marks-of-ordinary-skips.md) opens the experiment. The pass lives in
the Flow planning package, the lowering emits `flow.skipMarks` on the skip of each marking guard, and
the Go library marks the calls with the first-call table of its memo.

Related mechanisms: [First-Character Dispatch](M010-first-character-dispatch.md).

[Optimization Catalog](../README.md)
