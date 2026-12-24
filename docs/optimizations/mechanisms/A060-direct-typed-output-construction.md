<!-- generated:facts -->
# A060: Direct Typed Output Construction

- **Classification**: optimization ([design record 080](../../design/records/080-optimization-management.md))
- **Path scope**: Typed output of the rules the typed plan prints directly
- **An eligible subset, named under Scope, of**: typed Go, TypeScript

| Control | Kind | Default | Profiles | State | Backends | Record |
|:--|:--|:--|:--|:--|:--|:--|
| `typed-direct-rules` | setting (backend) | on | speed on, memory on, size on | adopted (speed, memory, size) | typed Go, TypeScript | [211](../logs/211-typed-direct-rules-in-typescript.md) |
<!-- /generated:facts -->

Generated Go and TypeScript can construct the requested typed values while
parsing, avoiding an intermediate Node tree and a later conversion walk.

## Mechanism and Invariants

The typed runtime mirrors Node matching, rollback and errors but uses generated
type-specific constructors and typed Match/Error wrappers. Supported grammars
return the same value as Node conversion. Unsupported typed result shapes keep
conversion fallback. Result spans, sharing and freshness follow the typed
contract; direct body inlining and output allocators are separate optimizations.

TypeScript runs the same typed tables, printed with the typed forms of the value
operations, on the parser of its typed library (`typed.ts`). Its values are
classes of that library until the entry point returns, which publishes each one
as the object that the conversion of the Node result gives, once per value.

## Scope

Eligible typed entry points of generated Go and TypeScript. Node parsing
remains available. TypeScript Documents and streams convert the Node results of
their parses. Closure and VMs do not produce these typed values directly.

## Controls and Measurements

`typed-direct-rules` off makes every typed entry point convert the Node result
of its rule, as for a rule whose values have no types of their own. The
parser then has no typed table, and a typed-only parser keeps its Node rules
for the conversion. The choice is made when the tables of the parser are
decided, before any table is built, since it fixes which tables exist.
Bisection asks once per typed rule that an entry point enters: the default
start rule, which `ParseValue`, a typed Document and the default case of
`ParseRuleValue` share, then each other start rule. Results, errors and compute
units stay the same, since both routes run the same Core IR and count the same
units. Record 160 measures the setting within each profile for Go and record
211 for TypeScript.

## Evidence and Implementation

Record 048 compares typed and Node operations and several implementation steps.
JSON typed parsing 9.9 to 7.7 ms returns a different representation, so that is
not a single-mechanism ablation. Direct/conversion retention and allocation must
remain separate.

TypeScript `parseValue` of JSON runs 2.2× fewer instructions and allocates a
third of the heap with the setting on (record 211); its time is not measured.

Evidence records: [048](../logs/048-a-typed-runtime-for-parsevalue.md),
[160](../logs/160-the-typed-direct-rules-setting.md),
[211](../logs/211-typed-direct-rules-in-typescript.md).

Packages: `internal/backend/codegen` (the setting), `internal/driver` (the
decision of each generator), `internal/backend/codegen/golang/print` and
`internal/backend/codegen/typescript/print` (the typed entry points and the
constructors), `pkg/runtime/libgo` and `internal/backend/codegen/typescript/lib`
(the typed runtimes). The typed runtime
design is [record 012](../../design/records/012-typed-values.md).

The [comparison policy](../../design/records/024-optimization-mechanism-controls.md)
distinguishes same-source controls, historical changes and full checkpoints.

Related mechanisms: [A070](A070-typed-output-bootstrap.md), [A250](A250-typed-object-slabs.md), [A260](A260-typed-list-slabs.md).

Related designs: [Typed Go Printing](../../design/implementation/typed-go-printing.md),
[TypeScript Printing](../../design/implementation/typescript-printing.md).

[Optimization Catalog](../README.md)
