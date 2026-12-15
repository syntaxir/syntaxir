<!-- generated:facts -->
# G450: Lazy Field Records of TypeScript Nodes

- **Classification**: optimization ([design record 080](../../design/records/080-optimization-management.md))
- **Path scope**: The fields of the nodes of a TypeScript parse: shared layouts of names, arrays of values, and records made on the first read
- **An eligible subset, named under Scope, of**: TypeScript

| Control | Kind | Default | Profiles | State | Backends | Record |
|:--|:--|:--|:--|:--|:--|:--|
| `ts-lazy-fields` | setting (printer) | on | speed on, memory on, size on | adopted (speed, memory, size) | TypeScript | [206](../logs/206-lazy-field-records-of-typescript-nodes.md) |
<!-- /generated:facts -->

A node of a TypeScript parse keeps its fields as a shared layout of names and an array of values, and makes the
records of `fields` only when they are read.

## Mechanism and Invariants

The layout of a node's fields is the list of their names in the order they were set; extending a layout by a name
returns the one layout of that extension, so that nodes of one shape share it. A field is read by its index in the
layout. The first read of `fields` makes its records from the layout and the values and keeps them on the node; every
read returns that array, and a field set later updates or appends its record. A node that a Document copies to move
its positions makes its own records.

## Scope

The nodes with fields of generated TypeScript parsers, in a parse, a Document parse and a stream.

## Controls and Measurements

With `ts-lazy-fields` off, a node makes the records of its fields as they are set. With it on, a parse of the
TypeScript benchmarks makes no records. A timed run measured it together with the other four settings of records 202
to 206; the ratios are in record [206](../logs/206-lazy-field-records-of-typescript-nodes.md).

## Evidence and Implementation

Record [206](../logs/206-lazy-field-records-of-typescript-nodes.md). Source owners: `Node`, the setting of
fields and the layouts of field names in the TypeScript library.

Related mechanisms: [G310](G310-shared-empty-field-lists.md).

[Optimization Catalog](../README.md)
