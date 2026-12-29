<!-- generated:facts -->
<!-- /generated:facts -->

A call of a rule in generated typed Go is a call of the rule's function. It counts a unit, takes a nesting level when the
rule is on a cycle, saves the position, evaluates the body, returns the value through two results and gives the level
back. Many rules are called from one place only: an alternative that a grammar names for its action, such as `neg` and
`power` in `unary = neg / power`, or a chain of rules from an operand to a literal. For these the call buys no sharing
of code.

## Mechanism and Invariants

The build marks a rule R that is called from one place, without a binding level. R is no start rule, no leader and no
Operators Rule, reads no variables, and is memoized only by Documents, if at all. Its body binds no variable, can append no recovered
error and holds no recovery, inlined call or `#stream` repetition. A call of R then does nothing but count its unit,
take its nesting level and evaluate its body, and a failed one restores nothing but the position, the level and
captures that are R's own.

The Flow lowering evaluates a marked rule in the function that calls it
([Rules in Place](../../../spec/flow-ir/lowering.md#rules-in-place)): it counts the units of the call, clears R's
captures, takes the level, lowers the body in a scope of its own, at whose top a cut is discarded, gives the level back
and makes R's value as the end of R's function does. On failure it gives the level back and restores the position. The
events and their checks keep their order, so values, errors, expectations, compute units and the points where a limit
stops the parse are those of the call.

The size stays bounded: the function of a rule in place calls its rules, so each body is lowered at most twice, in the
function of its rule and in the one function that holds the chain above it.

R keeps its own function for the parses that enter it otherwise. A rule that can run in the committed frame of a reader
parse is called, since its commit points belong to that frame.

## Scope

The typed table of generated Go, in ordinary parses: in the function of a rule without a runtime frame, and in the
[growth loop](M223-growth-loops.md) of a leader. Documents, observed parses and parses that insert missing tokens call
every rule. The recognizer and the Node table, TypeScript and the engines call every rule too.

`typed-lowering`, an experiment, gives a called rule a result of its static type. A value made in place is a dynamic
local of the function, so for a rule that both apply to, the two settings compete.

## Controls and Measurements

`in-place-rules`, a build setting, off by default and experimental. Off, no rule is marked and the generated parser is
the one without the setting. Bisection asks about each rule. Nothing is measured yet: neither instructions, nor time,
nor the size and the compile time of the larger functions.

## Evidence and Implementation

Record [252](../logs/252-in-place-rules.md) introduces the setting.

The elaboration marks the rules, the Flow lowering chooses among the marked ones for the options of a table and lowers
them with `flow.callUnits`, `flow.enterRule` and `flow.leaveRule`, and the Go printer prints these as in a growth loop.

Related mechanisms: [Growth Loops](M223-growth-loops.md), whose loops evaluate their step rules in the same way.

[Optimization Catalog](../README.md)
