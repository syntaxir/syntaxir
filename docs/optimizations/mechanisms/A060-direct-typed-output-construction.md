<!-- generated:facts -->
# A060: Direct Typed Output Construction

- **Classification**: optimization ([design record 080](../../design/records/080-optimization-management.md))
- **Path scope**: Typed output of the rules the typed plan prints directly
- **An eligible subset, named under Scope, of**: typed Go

| Control | Kind | Default | Profiles | State | Backends | Record |
|:--|:--|:--|:--|:--|:--|:--|
| `typed-direct-rules` | setting (backend) | on | speed on, memory on, size on | adopted (speed, memory, size) | typed Go | [160](../logs/160-the-typed-direct-rules-setting.md) |
<!-- /generated:facts -->

Generated Go can construct the requested typed structs while parsing, avoiding
an intermediate Node tree and a later conversion walk.

## Mechanism and Invariants

The typed runtime mirrors Node matching, rollback and errors but uses generated
type-specific constructors and typed Match/Error wrappers. Supported grammars
return the same value as Node conversion. Unsupported typed result shapes keep
conversion fallback. Result spans, sharing and freshness follow the typed
contract; direct body inlining and output allocators are separate optimizations.

## Scope

Eligible generated Go typed entry points. Node parsing remains available
and TypeScript typed exports use their own Node-conversion implementation.
Closure and VMs do not produce these generated Go structs directly.

## Controls and Measurements

`typed-direct-rules` off makes every typed entry point convert the Node result
of its rule, as for a rule whose values have no Go types of their own. The
parser then has no typed table, and a typed-only parser keeps its Node rules
for the conversion. The choice is made when the tables of the parser are
decided, before any table is built, since it fixes which tables exist.
Bisection asks once per typed rule that an entry point enters: the default
start rule, which `ParseValue`, a typed Document and the default case of
`ParseRuleValue` share, then each other start rule. Results, errors and compute
units stay the same, since both routes run the same Core IR and count the same
units. Record 160 measures the setting within each profile.

## Evidence and Implementation

Record 048 compares typed and Node operations and several implementation steps.
JSON typed parsing 9.9 to 7.7 ms returns a different representation, so that is
not a single-mechanism ablation. Direct/conversion retention and allocation must
remain separate.

Evidence records: [048](../logs/048-a-typed-runtime-for-parsevalue.md),
[160](../logs/160-the-typed-direct-rules-setting.md).

Packages: `internal/backend/codegen/golang` (the decision and the setting),
`internal/backend/codegen/golang/print` (the typed entry points and the
constructors) and `pkg/runtime/libgo` (the typed runtime). The typed runtime
design is [record 012](../../design/records/012-typed-values.md).

The [comparison policy](../../design/records/024-optimization-mechanism-controls.md)
distinguishes same-source controls, historical changes and full checkpoints.

Related mechanisms: [A070](A070-typed-output-bootstrap.md), [A250](A250-typed-object-slabs.md), [A260](A260-typed-list-slabs.md).

Related designs: [Typed Go Printing](../../design/implementation/typed-go-printing.md).

[Optimization Catalog](../README.md)
