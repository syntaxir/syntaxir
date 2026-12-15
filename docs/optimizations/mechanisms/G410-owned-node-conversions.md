<!-- generated:facts -->
# G410: Owned Conversions of TypeScript Nodes

- **Classification**: optimization ([design record 080](../../design/records/080-optimization-management.md))
- **Path scope**: Conversions of the values of the rules of a TypeScript parser to their named node types
- **An eligible subset, named under Scope, of**: TypeScript

| Control | Kind | Default | Profiles | State | Backends | Record |
|:--|:--|:--|:--|:--|:--|:--|
| `ts-owned-conversion` | setting (printer) | on | speed on, memory on, size on | adopted (speed, memory, size) | TypeScript | [202](../logs/202-owned-conversions-of-typescript-nodes.md) |
<!-- /generated:facts -->

A TypeScript parser gives a fresh node of a rule's value the rule's named node type in place instead of copying it, as
the Go parsers do.

## Mechanism and Invariants

The library's `finish` makes the value of a rule without an action or a splice, and when that is a fresh string, tuple
or list node, the conversion in place sets its type name and the shape it had (`base`) and ends its freshness; the node
has no rule name yet, as a copy has none. A fresh node is the one the rule made, which no other value refers to until the rule ends. Any other
value is copied. Every node records its shape in `base`, so a node becomes one of a named node type without a change
of its class.

## Scope

Generated TypeScript, in the library: the conversions of the values of rules with a named node type.

## Controls and Measurements

With `ts-owned-conversion` off, the library is assembled without the conversion in place, and every conversion copies.
Each conversion of the TypeScript benchmark workloads is in place with the setting on. A timed run measured it
together with the other four settings of records 202 to 206; the ratios are in record
[202](../logs/202-owned-conversions-of-typescript-nodes.md).

## Evidence and Implementation

Record [202](../logs/202-owned-conversions-of-typescript-nodes.md). Source owners: the library assembly and `finish`
and the conversion in place in the TypeScript backend.

[Optimization Catalog](../README.md)
