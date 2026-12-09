<!-- generated:facts -->
# G310: Shared Empty Field Lists of Converted TypeScript Nodes

- **Classification**: optimization ([design record 080](../../design/records/080-optimization-management.md))
- **Path scope**: Nodes of a TypeScript parser that convert to a named node type
- **An eligible subset, named under Scope, of**: TypeScript

| Control | Kind | Default | Profiles | State | Backends | Record |
|:--|:--|:--|:--|:--|:--|:--|
| `ts-shared-empty-fields` | setting (printer) | on | speed on, memory on, size on | adopted (speed, memory, size) | TypeScript | [185](../logs/185-shared-empty-field-lists-of-converted-typescript-nodes.md) |
<!-- /generated:facts -->

A node of a TypeScript parser that converts to a named node type shares the empty field list of its source
instead of copying it.

## Mechanism and Invariants

The library's `retypeNode` copies a node to the named type. When the source has the shared empty list `noFields`, the
copy takes it, and setting a field replaces that list rather than changing it, so no node sees the fields of another. The
counted memory of the copy is the same.

## Scope

Generated TypeScript, in the library.

## Controls and Measurements

With `ts-shared-empty-fields` off, the library is assembled with the copy of the field list. Time is not yet
measured in a window.

## Evidence and Implementation

Record [185](../logs/185-shared-empty-field-lists-of-converted-typescript-nodes.md). Source owners: the library
assembly and `retypeNode` in the TypeScript backend.

[Optimization Catalog](../README.md)
