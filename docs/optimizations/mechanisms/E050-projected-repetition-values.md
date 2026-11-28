<!-- generated:facts -->
# E050: Projected Repetition Values

- **Classification**: optimization ([design record 080](../../design/records/080-optimization-management.md))
- **Path scope**: Repetitions whose readers need one projection of the elements
- **An eligible subset, named under Scope, of**: closure, recursive VM, iterative VM, Go Node, Go recognizer, typed Go, TypeScript
- **Controls**: none yet; a release needs a control on every backend the mechanism acts on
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

Internal compilation option `NoProjections` constructs a same-source general
route for differential tests. Corpus comparisons use that engine reference to
check all optimized backends. It is not a public parser option or a standalone
disable selector for every generated output.

## Evidence and Implementation

Historical record 052 reports generated CSV changing from 3.9 to 2.7 ms and 14.0
to 8.7 MB; 053 reports closure CSV from 6.1 to 4.7 ms and smaller improvements
in both VMs. Corpus checks compare against the no-projection engine. Those
historical timings do not establish the current isolated effect or TypeScript
timing.

Evidence records: [052](../logs/052-projected-repetitions-in-generated-parse.md),
[053](../logs/053-projected-repetitions-in-the-engine-and-the-vms.md),
[157](../logs/157-resuming-projected-repetitions-in-documents.md).

Source owners: the rule projections in the front end's check package,
[`closure.Builder.ProjectRepeat`](../../../internal/backend/closure/builder.go), the projected
repetitions of the bytecode compiler,
[`Flow projectRepeat`](../../../internal/middleend/flowlower/lower.go), which lowers the
projected repetitions of generated Go and TypeScript.

The [comparison policy](../../design/records/024-optimization-mechanism-controls.md)
distinguishes same-source controls, historical changes and full checkpoints.

Related mechanisms: [E060](E060-concat-input-fusion.md).

Related designs: [Value-Free Twins](../../design/implementation/value-free-twins.md).

[Optimization Catalog](../README.md)
