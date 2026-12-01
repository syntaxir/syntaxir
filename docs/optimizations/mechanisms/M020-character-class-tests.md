<!-- generated:facts -->
# M020: Character-Class Tests

- **Classification**: optimization ([design record 080](../../design/records/080-optimization-management.md))
- **Path scope**: Character classes in the engines
- **Every parser of**: closure, recursive VM, iterative VM

| Control | Kind | Default | Profiles | State | Backends | Record |
|:--|:--|:--|:--|:--|:--|:--|
| `class-forms` | setting (backend) | on | speed on, memory on, size on | adopted (speed, memory, size) | closure | [156](../logs/156-the-class-forms-setting.md) |
| `sxir_reference_class_masks` | reference build tag | — | — | — | recursive VM, iterative VM | [156](../logs/156-the-class-forms-setting.md) |
<!-- /generated:facts -->

A character class should not repeatedly walk its complete range table when a
small comparison or ASCII bit lookup can decide membership.

## Mechanism and Invariants

Closure compilation specializes common one- and two-range classes into captured
constant comparisons. Larger closure classes use an ASCII bitmap and a copied
range fallback. VM program preparation builds 128-bit ASCII masks once;
non-ASCII characters retain range tests. Generated Go and TypeScript emit class
comparisons from the grammar: a chain of range comparisons, with no mask form.
In lean typed Go, a class with enough ranges can instead be matched through a
membership table, whose ASCII bitset is the representation of the table, not a
separate fast path; that is the class-table mechanism
([M160](M160-class-tables.md)), which `class-tables` controls. Negation and
out-of-input behavior must remain identical on every route; an ASCII mask does
not replace Unicode membership.

## Scope

The specialized forms are those of the closure engine and of the two VMs.
Generated Go Node, recognition, typed Go and TypeScript parsers print the class
comparisons of the grammar. Generated
direct Go bodies can also read ASCII characters of the input in place, a
separate access optimization.

## Controls and Measurements

The mechanism has a control of each kind, by backend. On the closure engine,
the setting `class-forms` off tests every class by a walk of its ranges instead
of the constant comparisons and the bitmap; each class of the module is one
site, so a bisection can turn off a single class. On the recursive and the
iterative VM, the masks are built when a module is loaded, so their control is
the reference build tag `sxir_reference_class_masks`: in that build the VMs
build no masks and walk the ranges for every character. Generated Go and
TypeScript have no mask form to turn off, and the Go class tables are
`class-tables`. Record 156 measures the setting within each profile.

## Evidence and Implementation

Historical record 017 measures 1.3–4.6% faster VM recognition on four workloads.
Record 031 measures 1.2–4.9% faster closure full parsing and 1.6–9.4%
recognition. Record 011 includes generated inline comparisons among several
changes. These backend-specific results do not isolate every current generated
class path.

Evidence records: [011](../logs/011-generated-parsers-catch-up-with-changes-410.md),
[017](../logs/017-ascii-bitmaps-for-character-classes-in-the-vms.md),
[031](../logs/031-specialized-character-class-tests-in-the-closure-backend.md),
[156](../logs/156-the-class-forms-setting.md).

Source owners: [`closure.ClassAccept`](../../../internal/backend/closure/class_accept.go), [`newASCIISet
and VM class tests`](../../../internal/runtime/vm/vm.go), [`class test
emission`](../../../internal/backend/codegen/golang/print/generator.go), [`TypeScript class test
emission`](../../../internal/backend/codegen/typescript/print/generator.go).

The [comparison policy](../../design/records/024-optimization-mechanism-controls.md)
distinguishes same-source controls, historical changes and full checkpoints.

Related mechanisms: [M070](M070-vm-predecoded-match-data.md), [M040](M040-character-scan-loops.md), [M080](M080-direct-code-point-access.md).

[Optimization Catalog](../README.md)
