<!-- generated:facts -->
# E050: Projected Repetition Values

- **Classification**: optimization ([design record 080](../../design/records/080-optimization-management.md))
- **Path scope**: Repetitions whose readers need one projection of the elements
- **An eligible subset, named under Scope, of**: closure, recursive VM, iterative VM, Go Node, typed Go, TypeScript

| Control | Kind | Default | Profiles | State | Backends | Record |
|:--|:--|:--|:--|:--|:--|:--|
| `projections` | setting (build) | on | speed on, memory on, size on | adopted (speed, memory, size) | closure, recursive VM, iterative VM, Go Node, typed Go, TypeScript | [158](../logs/158-the-projections-setting.md) |
<!-- /generated:facts -->

A captured repetition often builds an element record only so an action can
extract one field. Projection collects that field while matching, avoiding
intermediate records and the later field traversal.

## Mechanism and Invariants

`RuleProjections` accepts a capture used only as `map($x, (e) => e.$f)`. No
predicate may read `$x`, positional body values must be unused, both capture
names must occur once, and every element must produce a non-nil `f`. These
checks prevent replacing a field-access error with a successful projection.
Operators Rule bodies are excluded. The VM lowers collection through `NEXT` mode
3; Go and TypeScript emit equivalent collection and action rewrites. Matching
and capture rollback still run normally.

A Document parse resumes a projected repetition exactly where it resumes the
repetition as written, recording the projected value of each element in its
run. The projection therefore changes neither the elements a reparse reuses,
nor the Document's statistics, nor its compute units.

## Scope

Eligible repetitions in closure, recursive VM, iterative
VM, generated Go Node, typed Go and TypeScript. It does not make arbitrary `map`
calls into fused operations.

## Controls and Measurements

`projections` off makes the build of the Core IR build every captured
repetition as written: each element builds its record, and the action maps over
them. The closure engine, both VMs and the generated Go Node, typed Go and
TypeScript parsers then give the same results, compute units and Document
statistics, including the elements a reparse resumes, as with projections. A Go
recognizer builds no values, so the setting does not reach it. Bisection asks
about each projected capture, labeled with its rule and capture name. Record
158 measures the setting within each profile.

The internal compilation option `NoProjections` remains the reference of the
differential tests: it leaves out projections already in the checked program,
which the corpus comparisons of every backend are measured against.

## Evidence and Implementation

Historical record 052 reports generated CSV changing from 3.9 to 2.7 ms and 14.0
to 8.7 MB; 053 reports closure CSV from 6.1 to 4.7 ms and smaller improvements
in both VMs. Corpus checks compare against the no-projection engine. Those
historical timings do not establish the current isolated effect or TypeScript
timing.

Evidence records: [052](../logs/052-projected-repetitions-in-generated-parse.md),
[053](../logs/053-projected-repetitions-in-the-engine-and-the-vms.md),
[157](../logs/157-resuming-projected-repetitions-in-documents.md),
[158](../logs/158-the-projections-setting.md).

Source owners: the rule projections in the front end's check package, the decision in
the build of the Core IR (the front end's elaborate package),
[`closure.Builder.ProjectRepeat`](../../../internal/backend/closure/builder.go), the projected
repetitions of the bytecode compiler,
[`Flow projectRepeat`](../../../internal/middleend/flowlower/lower.go), which lowers the
projected repetitions of generated Go and TypeScript.

The [comparison policy](../../design/records/024-optimization-mechanism-controls.md)
distinguishes same-source controls, historical changes and full checkpoints.

Related mechanisms: [E010](E010-value-free-rule-bodies.md), [E060](E060-concat-input-fusion.md).

[Optimization Catalog](../README.md)
