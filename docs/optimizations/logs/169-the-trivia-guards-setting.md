# 169. The Trivia-Guards Setting

- **Status**: Adopted
- **Date**: 2026-11-30
- **Mechanisms**: [M010](../mechanisms/M010-first-character-dispatch.md)
- **Flags**: `trivia-guards`
- **Decides**: `trivia-guards` adopted

## Problem and Mechanism

An alternative that begins with optional trivia has no first character: in the calculator,
`unary = neg / power` with `neg = ws op:("-" / "+") #atomic x:unary` and `ws = [ \t\r\n]*`, the
first-character guard of `neg` cannot rule it out, because `ws` matches the empty string. So every
`unary` calls `neg`, which calls `ws`, which scans the trivia, and then fails at the sign where the
next character after the trivia is no sign. On the 20,000-term calculator input that is 26,642 of
the 29,082 calls of `neg`, each with its call of `ws`.

The setting `trivia-guards` gives such an alternative a guard through its trivia ([first-character
dispatch](../mechanisms/M010-first-character-dispatch.md)): the way to the first terminal of the
alternative passes calls of rules that no parse from scratch memoizes, and ends in the call of a
scan rule, whose body is a repetition of one character class and which makes no value, followed by a
literal, a class or a choice of them. The guard reads the run of the class from the position and the
character after it without advancing, and skips the alternative where no term can begin there and
the calls on the way stay within the nesting limit. The skip makes what the evaluation would: one
unit for each call on the way and the position units of the run, the expectation of the class and of
each term where the run stops, and nothing in the memo. Documents, observed parses and parses that
insert tokens evaluate the alternative.

Every backend takes the guard. The closure tests it before it tries the alternative. The virtual
machines run one table for every parse, so the guard is one instruction (`TRIVIAGUARD`, or
`TRIVIAGUARDJUMP` before a jump), which takes it only in a parse from scratch that is not observed
and inserts no tokens; a module compiled without the setting has no such instruction and evaluates
the alternatives. The generated Go and TypeScript parsers spell the guard out in Flow operations in
the functions that parses from scratch run; their observed parses run traced copies without it.

## Reproduction

```sh
go test -run 'TestTriviaGuardOf' ./internal/ir/core
go test -run 'TestEqualUnits|TestTriviaGuards' ./internal/testing/opttest
go test -run 'TestEqualUnitsCorpus|TestTriviaGuardsAtTheNestingLimitGenerated' ./internal/backend/codegen/golang/print
go test -run 'TestEqualUnitsTSCorpus|TestTriviaGuardsAtTheNestingLimitTS' ./internal/backend/codegen/typescript/print
go test -run 'TestPassedActions' ./internal/testing/opttest ./internal/backend/codegen/golang/print ./internal/backend/codegen/typescript/print
go test -tags sxir_long -run 'TestTriviaGuardMutantsFail' ./internal/testing/opttest
```

The Core test checks which ways get a guard, and which are refused: a memoized rule, a leader, a
rule that reads variables, a call at a binding level, a scan with a minimum, a scan rule with an
action, an empty literal, and a terminal that is not a literal, a class or a choice of them. The
engine tests compare the results, expectations and compute units of every engine with the setting on
and off on the equal-units corpus, in plain, traced and Document parses, with the statistics of the
Document, which counts the evaluations, and do the same with a small nesting limit on nestings that
reach it, below the limit, at it and one past it. The loaded-module test writes the modules of both
builds to files, checks that only the module of the default build holds the instruction, and
compares what both parse and recognize on the two virtual machines. The generated parsers' tests
compare them with the engine on the corpus and with the parsers built without the setting at the
nesting limit. The `TestPassedActions` tests compare random grammars whose rules have actions that
fail or count units, on the engines with each setting changed and in generated parsers with and
without the guards. The long-tier test breaks the skip in the closure, in the virtual machines and
in the lowering of the generated parsers (no nesting limit, the expectations at the position instead
of after the run, the units of the calls only, one unit too many, literals compared without case
folding, only the first term tested), and lets the guard pass a scan rule with an action, and checks
that these tests fail on each. The order in which the skip records the terms' expectations is not
among them: a parse reports the expected items sorted, and a term carries no message.

## Axes Measured

| Axis | Workloads | Result |
|:--|:--|:--|
| Compute units, results | The equal-units corpus | Equal with the setting on and off |
| Time | — | Not measured yet; the next measurement window times the setting |

## Decision

Adopted in every profile. The setting keeps the units, results and errors of every parse and only
leaves out evaluations whose events the skip makes, so no profile has a reason to keep it off.
