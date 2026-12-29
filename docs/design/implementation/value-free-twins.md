# Value-Free Twins

<!-- former-mechanism E010: The specification decides which calls of a rule body evaluate value-free twins, and twins have memo entries of their own, so building the value of a body that its action leaves unused changes compute units -->
<!-- former-mechanism E020: The specification makes a twin a rule of its own, with its own memo entries and its own call unit; compute units and memo identities depend on it -->
<!-- former-mechanism E030: The specification decides which calls of an Operators Rule operand line evaluate value-free twins, and twins have memo entries of their own, so building the value of a line that its action leaves unused changes compute units -->

A rule can be called where its result is discarded and elsewhere where its tree is needed. A value-free twin of the
rule serves the first kind of call without building the discarded tree and without changing the valued calls. Which
calls are of the first kind is part of the same design: a rule body or an Operators Rule line whose action leaves its
value unused builds no value outside its captures, and its calls there evaluate twins.

## Design and Invariants

The compiler makes a twin for a rule that has no action, is not an Operators Rule, has no `#stream` and is on no
left-recursion cycle (with missing-token insertion, of the analysis with insertion). The twin is a rule with its own identity and its
own memo entries, so its empty result never reaches a valued memo entry. Rules of left-recursion cycles get no twin,
because a seed that grows partly with values and partly without would change the result. A twin never skips the
action of a rule it calls.

A call evaluates the twin where its value is not used. The innermost construct around the call that decides whether
a value is built decides it: a capture builds a value, while a discard, a negative lookahead, an `#atomic`, a positive
lookahead without captures, the `skip` of a `#recover` or of an Operators Rule and the element of a
[projected repetition](projected-repetitions.md) build none. Where no such construct surrounds the call, the body
decides it:

- **Value-free bodies.** The body of a rule that has an action, other than an Operators Rule or a rule with a
  `#stream`, builds no value of its
  own, because an action reads only captures. Its calls outside captures evaluate twins, and its captures still build
  the values that the action reads.
- **Value-free lines.** An operand line of an Operators Rule that has an action is matched in the same way. An operator
  line, whose value is `$op` or its element, builds its value, and the `skip` of an Operators Rule never does.
- **Twin bodies.** The body of a twin builds no value outside its captures, as its rule's body would where the value
  is discarded.

```sxir
type B = { B node[string] }
rule ws = [ ]+
rule b = [a-z]
rule a = ws b:b ws => B{B: $b}
```

`a` has an action, so its two calls of `ws` evaluate the twin of `ws`, which matches the same whitespace and builds no
Node. The capture `b` still builds the value stored in `B.B`. If `ws` had an action, it would have no twin and the
calls would evaluate it with its action.

The build of the Core IR makes these decisions (the Want of each rule and line), and every backend reads them; no
setting changes them.

A parse of a Document makes the calls of some twins as calls of their rules, without the value: those of the **merged
rules** ([Evaluations of Rules](../../../spec/runtime/parsing.md#evaluations-of-rules)), whose run sites both a rule and
its twin would walk. The build computes the set from the call graph and the repetitions that meet the conditions of a run
site, whether or not the sites are numbered, and marks the twins (`core.Policy.Merged`). The call protocol replaces the
twin by its rule at the start of the call, the iterative VM in the frame of the call, and the typed Go functions in the
call of the library that they make. The parsers with Documents print a merged rule wherever they reach its twin.

## Scope

All backends: the closure engine, both VMs, generated Go Node and typed Go, and TypeScript. The valued rule stays.

## Why It Is a Design

The parsing specification defines value-free twins and the calls that evaluate them: a rule and its twin count as two
rules, with memo entries of their own, and a call whose value is not used evaluates the twin
([Evaluations of Rules](../../../spec/runtime/parsing.md#evaluations-of-rules)). A call of a twin is a unit
([Compute Units](../../../spec/runtime/parsing.md#compute-units)). The counted units and the memo identities of every backend
depend on which calls evaluate twins: a body or a line that built the value its action leaves unused would call the
valued rules, which the memo answers separately, so the parse would count other units. Such a parser is not a
maintained form of the same contract, so neither the twins nor the value-free bodies and lines have a control.
Records 154 and 155 measured settings that turned the bodies and the lines off and found that they change units on
every backend.

## Evidence

Record 001 measures twins together with value-free bodies and the transient memo policy, so its JSON reductions of time
and allocation cannot be attributed to twins alone. Record 009 combines value-free lines with trivia discards in example
grammars. Record 154 gives the allocations, retained memory and code size that value-free bodies save on the language
grammars, and record 155 those of value-free lines.

Evidence records: [001](../../optimizations/logs/001-value-free-rule-bodies-value-free-twins-transient-rules-0b2c903.md),
[009](../../optimizations/logs/009-value-free-operators-rule-lines-discarding-trivia-in-example-grammars-936857c.md),
[154](../../optimizations/logs/154-the-value-free-bodies-setting.md),
[155](../../optimizations/logs/155-the-value-free-lines-setting.md).

Packages: `internal/frontend/check` (the twins, their eligibility and the bodies and lines whose values are unused),
`internal/frontend/elaborate` (the calls of twins in the Core IR), and the backends that read it.

Related: [projected repetitions](projected-repetitions.md),
[recognition lowering](recognition-lowering.md),
[transient rule memo policy](transient-rule-memo-policy.md),
[memo chains](memo-chains.md),
[Operators Rule attempt scratch](../../optimizations/mechanisms/A170-operators-attempt-scratch.md),
[left-recursion growth](../../optimizations/mechanisms/M060-left-recursion-growth.md).
