<!-- generated:facts -->
# M170: Direct Left-Recursion Steps

- **Classification**: optimization ([design record 080](../../design/records/080-optimization-management.md))
- **Path scope**: Step rules of a left-recursion leader whose body is a choice
- **An eligible subset, named under Scope, of**: Go Node, Go recognizer, typed Go

| Control | Kind | Default | Profiles | State | Backends | Record |
|:--|:--|:--|:--|:--|:--|:--|
| `direct-left-calls` | setting (build) | on | speed on, memory on, size on | adopted (speed, memory, size) | Go Node, Go recognizer, typed Go | [161](../logs/161-the-direct-left-calls-setting.md) |
<!-- /generated:facts -->

A left-recursive rule written as a choice of step rules, such as `add = sum / mul` with
`sum = add "+" mul`, spends most of each growth step in the call protocol: the leader's body calls
the step rule through the generic dispatch, and the step rule's left call looks up the growth of the
leader in progress before it answers with the result grown so far.

## Mechanism and Invariants

The build of the Core IR marks a step rule of a leader L when L reads no variables, is not nullable
and its body is a choice; each alternative either calls a step rule Bi, possibly captured, or makes
no left call that reaches L; each Bi is not memoized in an ordinary parse, is no leader, reads no
variables, is called from that alternative only, and its body is a sequence that begins with the
left call of L, possibly captured, and makes no other left call that reaches L. Neither L nor any Bi
contains recovery, a `#missing` literal, a predicate, a binding or a `#stream` repetition. The left
call of each step rule is marked too.

A parse that is not a Document, not observed and inserts no tokens calls a step rule from L's body
directly: it charges the call, runs the body and restores the position and the recovered errors on
failure, as the plain call does. The marked left call answers from the growth on top of the growth
stack when that growth is L's, started at the current position, at level 0, not the growth of an
Operators Rule, and not one of several growths of one cycle at the position. It charges the call and
the memo key, notes the seed read and returns the seed. In every other case both go through the call
protocol. When the check passes, the call protocol would find the same growth and return the same
seed, so results, errors, expectations and compute units are the same; a run that the check refuses
is the plain call itself.

## Scope

Generated Go Node parsers, recognizers and typed parsers. A typed rule other than a leader has a
call wrapper of its own, which already calls its body directly, so typed Go takes only the direct
answer. The Document rules keep the call protocol. The closure engine, the VMs and TypeScript do not
implement it yet.

## Controls and Measurements

`direct-left-calls` off makes the build mark no step rule and no left call, so every call of the
leader and of its step rules goes through the call protocol. Bisection asks about each step rule.
The generator tests compare the units, results and errors of the parsers with and without it on the
equal-units corpus. Record 161 holds the measurements.

## Evidence and Implementation

Record [161](../logs/161-the-direct-left-calls-setting.md) introduces the setting. The design is
[design record 083](../../design/records/083-fewer-evaluations-at-equal-units.md).

The elaboration of the Core IR decides the step rules, the Go library has the direct call and the
direct answer, and the Go printer prints them.

Related mechanisms: [Plain Rule Calls](M050-plain-rule-calls.md),
[Left-Recursion Growth State](M060-left-recursion-growth.md).

[Optimization Catalog](../README.md)
