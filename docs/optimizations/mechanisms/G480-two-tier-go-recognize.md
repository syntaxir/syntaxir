<!-- generated:facts -->
# G480: Two-Tier Go Recognize

- **Classification**: optimization ([design record 080](../../design/records/080-optimization-management.md))
- **Path scope**: Batch Recognize of a string by generated Go recognizers, without diagnostics, traces or a finite Memory limit
- **An eligible subset, named under Scope, of**: Go recognizer

| Control | Kind | Default | Profiles | State | Backends | Record |
|:--|:--|:--|:--|:--|:--|:--|
| `go-fast-tier` | setting (backend) | off | speed off, memory off, size off | experiment | Go recognizer | [212](../logs/212-the-go-fast-tier-setting.md) |
<!-- /generated:facts -->

A generated Go recognizer evaluates every rule with the diagnostics of its errors: each terminal
that fails records what it expected at the farthest position, and each failure of a rule merges or
renames those expectations. A parse that succeeds reports none of them, so a successful parse pays
for the diagnostics without using them.

## Mechanism and Invariants

With the setting on, the generator prints a second copy of the recognizer's rule table, whose bodies
are printed from the same lowered Exec IR as the exact bodies, without the operations of the
diagnostics: what a terminal expects, and the merging and renaming of the expectations of a rule.
Where the exact body recovers an error, whose report needs those diagnostics, the copy abandons the
parse. Recognize runs a batch parse of a string with the copy first, and with the exact table when
the copy does not complete it.

The copy runs on the parser state of the exact tier
([design record 092](../../design/records/092-two-tier-generated-go-parsers.md)): the call protocol,
the memo, the records of skip runs, run sites and scan sites, the compute counter and its checks, the
depth limit and the memory accounting are those of the exact tier, one implementation for both. The
expectations count no compute units, so a parse of the copy spends the units of the exact parse, and
both decide the compute limit alike. The copy reports its outcome only when the exact tier would
report the same: success, or an interruption by the compute limit or the context. Any other outcome,
a failure, a recovered error or another limit, is reported by the exact tier, which parses the input
again with its diagnostics.

## Scope

The Recognize entry point of generated Go parsers. A call that asks for missing-token insertion,
expectations, a trace or a profile, or that sets a finite Memory limit, runs the exact tier only,
as do the typed and untyped parse entry points and the other backends.

## Controls and Measurements

The setting `go-fast-tier` is an experiment, off in every profile: the parser carries no copy and
Recognize runs the exact tier. Record 212 holds the state and the measurements to take.

## Evidence and Implementation

Record [212](../logs/212-the-go-fast-tier-setting.md) opens the experiment. The printer of generated
Go code prints the copy from the lowered recognizer table, and the library of generated parsers
holds the copy of the table, the bail-out and the entry of the fast tier.

Related mechanisms: none.

[Optimization Catalog](../README.md)
