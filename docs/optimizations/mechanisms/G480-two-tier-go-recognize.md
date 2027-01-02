<!-- generated:facts -->
# G480: Two-Tier Go Parsing

- **Classification**: optimization ([design record 080](../../design/records/080-optimization-management.md))
- **Path scope**: Batch Recognize and Parse of a string by generated Go parsers, without diagnostics, traces or a finite Memory limit
- **An eligible subset, named under Scope, of**: Go Node, Go recognizer, typed Go

| Control | Kind | Default | Profiles | State | Backends | Record |
|:--|:--|:--|:--|:--|:--|:--|
| `go-fast-tier` | setting (backend) | off | speed off, memory off, size off | experiment | Go Node, Go recognizer, typed Go | [212](../logs/212-the-go-fast-tier-setting.md) |
<!-- /generated:facts -->

A generated Go recognizer evaluates every rule through the call protocol of the exact tier: the
position lives in the parser, each terminal that fails records what it expected at the farthest
position, and each failure of a rule merges or renames those expectations. A parse that succeeds
reports none of them, so a successful parse pays for the diagnostics and the protocol without using
them.

## Mechanism and Invariants

With the setting on, the generator prints a second lowering of the recognizer's Exec-stage table,
the fast tier ([design record 092](../../design/records/092-two-tier-generated-go-parsers.md)). Each
rule reachable from the start rule gets one function that takes the byte position as a local, makes the
events of the call, evaluates the body and returns the end of the match with the outcome. A rule that only
one call reaches is printed in place of that call, with the same events, and has no function of its own,
unless it is memoized, the start rule, a scan rule, or part of a left-recursion growth. The functions
read the input string directly, keep no expectations and build no values, and leave out the operations of diagnostics. A rule
that only takes a run of the characters of one class, such as the whitespace between tokens, is called
only at a byte that is a member, at every byte past ASCII, whose class only the decoded character decides,
and at the end of the input: at any other byte the caller itself makes the events of the
empty run, the unit of the call and one check of the counter. The code that only an outcome that a call never
has could reach, such as the alternatives after a rule that never fails, is left out. A character that
is only tested against classes whose members are all ASCII is compared as the byte at the position, without
decoding it: no byte past ASCII begins a member, and a member is one byte long and one unit wide. A loop over
the characters of a class takes a run of ASCII members at once, up to the count at which a check has something
to do and up to the character before the hot span of its scan site, from the first character for a class with
at least 26 ASCII members and from the hot span on for a smaller one. A capture
that a predicate reads is held as the offsets of its match, and a predicate of the in-place fragment
of [design record 098](../../design/records/098-fast-tier-left-recursion-and-predicates.md) is
evaluated over them, with the units of its string comparisons. An eligible left-recursion leader of
the same record has a function for its body too, and grows in a loop in its call function: a local holds the end of the current result,
each step evaluates the leader's body with it, and the left calls read it instead of entering the
call protocol. Each step and each left call counts its unit, and the last result goes to the memo as
in the exact tier. Recognize runs a batch parse of a string with the fast tier first. On any outcome
other than success or an interruption, the exact tier parses the input again from its start.

The fast tier runs on a host: a parser of the exact tier that `StartFast` takes from the pool and
starts as the exact tier starts a parse. The host holds the compute counter and its checks, the
nesting count and its limit, the lookahead depth, the memo and the records of skip runs, run sites
and scan sites. The fast tier calls the host only at the memo doors of memoized rules (`FastFirst`,
`FastLookup`, `FastStore`), at the walks of sites, and at the bookkeeping of skipped alternatives. It
stores its position in the host before each such call that reads it, and reads back a position that the
call moves. The generator knows the flags of each rule, so it prints only the events that a call of the
rule has: the unit, the check of the counter for a rule on a cycle of calls, the record of the first
call for a rule whose memoization a parse defers, and the lookup and the store for a call that is not
the first at its position. A call of a threshold rule looks its entry up only at a start that the start
table marks, and stores a long evaluation with `FastThreshold`. It counts
units into the host's counter at the events where the exact tier counts them, so the counter is exact
at every check and at every host call. Both tiers therefore decide the compute and depth limits at
the same events, with the same count. The fast tier reports its outcome only when the exact tier
would report the same outcome: success, or an interruption by the compute limit, the depth limit or
the context.

## Scope

The Recognize entry point of generated Go parsers, for grammars whose rules reachable from the start
rule are within the fast tier's subset: sequences, choices, options, repetitions, lookaheads,
terminals, calls of rules that are not left-recursive, calls of eligible left-recursion leaders,
captures, the walks of sites, and predicates of the in-place fragment over captures that no action
builds, in grammars with or without `#stream`. A leader is eligible when it reads no variable, is not
nullable and has a choice as its body, whose alternatives either begin with its left call, in place
or in a step rule of their own that is no start rule, or do not reach it by left calls; the record
gives the full conditions.
Operators Rules, other left recursion, variables, bindings, `#cut`, `#missing`, line anchors, actions that
a predicate's capture runs, other predicates and other operations keep the exact tier only, and the
generated Recognize names the first construct outside the subset in its comment.

The Parse entry point, for grammars whose rules reachable from the start rule build their nodes without
the constructs that [design record 092](../../design/records/092-two-tier-generated-go-parsers.md#positions-and-nodes-for-parse)
lists as outside. Every predicate and action is within its subset. Its functions keep the captures in
locals, and the number of continuation bytes before the position beside it, so that a range in code
points is not converted. The generated Parse names the first construct outside the subset in its
comment. Each entry point has a fast tier or has none on its own.

A call
that asks for missing-token insertion, expectations, a trace or a profile, or that sets a finite
Memory limit, runs the exact tier only. So do ParseValue, the entry points that read a stream, Documents and
the other backends.

A package generated with typed values also holds Parse, unless it is generated with typed entry points
only, and the setting prints the fast tier of that Parse too. ParseValue itself has none.

## Controls and Measurements

The setting `go-fast-tier` is an experiment, off in every profile. With it off, the parser carries no
fast tier, and Recognize and Parse run the exact tier. Record 212 holds the state and the measurements of the
first stage, and record 223 those of left recursion.

## Evidence and Implementation

Record [212](../logs/212-the-go-fast-tier-setting.md) opens the experiment, and record
[223](../logs/223-growth-loops-of-the-go-fast-tier.md) adds left recursion. The printer of generated
Go code prints the fast tier from the lowered recognizer table with a target of its own. The library
of generated parsers holds the entry of the fast tier and its bail-out (`StartFast`, `FinishFast`,
`FastBail`), the memo doors printed from the Exec IR of the call protocol, and the helpers of its
terminals.

Related mechanisms: none.

[Optimization Catalog](../README.md)
