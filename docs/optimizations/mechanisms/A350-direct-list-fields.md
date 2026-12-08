<!-- generated:facts -->
# A350: Direct List Fields

- **Classification**: optimization ([design record 080](../../design/records/080-optimization-management.md))
- **Path scope**: List fields of the final struct literals of typed Go actions
- **Every parser of**: typed Go

| Control | Kind | Default | Profiles | State | Backends | Record |
|:--|:--|:--|:--|:--|:--|:--|
| `go-list-fields` | setting (action pass) | on | speed on, memory on, size on | adopted (speed, memory, size) | typed Go | [189](../logs/189-direct-list-fields.md) |
<!-- /generated:facts -->

A typed Go action that ends in a struct literal, such as `Object{Members: concat($ms)}`, makes the list value of
each list field and then converts it into the field's Go slice. When the struct is the result of its rule, the
list value is read only by that conversion: its range and its node are dropped as soon as the slice is made.
The pass converts the elements straight into the slice.

## Mechanism and Invariants

The Action pass `go-list-fields` runs on the typed table after `go-struct-call`. It looks at each constructor call
of a final struct (the result of its rule or line). An argument qualifies when it is the list value that `hull`
made of the elements above a mark (`action.elemsAbove`) and nothing else reads that value. For each such
argument, the pass:

- passes the elements to the constructor in place of the list value, marking the field in the constructor's
  operand (`action.New.Elems`, the operation `action.new`*N*`e`*M*);
- removes the `hull`;
- in a parse that counts logical compute units, charges the units that the hull charged with `units.since` on
  the mark, just before the elements are taken.

The printer then handles each marked field in one of two ways:

- A list field whose range the struct does not keep is converted from the elements by the list's converter from
  elements (`tlNe`). The call goes to a constructor that takes those fields as elements (`tmk_T_eM`, M the mask
  of the fields).
- Any other marked field is given the list value of its elements, made as `hull` makes it but charging nothing.

The values, their ranges, the units and the points where they are charged are unchanged. A parse without logical
units charges nothing for the elements, as before.

## Scope

Typed Go parsers: list fields of struct literals that are their rule's result, given as a list made in the
action (a list or concat call, a fused concat, map or filter), and not kept as a range. A list that a rule
returns, a field of a struct that is not final, a tuple, and a list read from a capture keep their list values.

## Controls and Measurements

The setting `go-list-fields` (action pass, typed Go) is the control: off, the output is the same as without the
pass, byte for byte. Its witness is the corpus case `typed list fields` of the backend-claims test.

## Evidence and Implementation

Evidence records: [189](../logs/189-direct-list-fields.md).

Source owners: the Go Action passes, which rewrite the constructor calls; the Action dialect, which declares the
constructor operation with elements; and the Go printer, which writes the constructors and converters.

Related mechanisms: [A060](A060-direct-typed-output-construction.md), [A260](A260-typed-list-slabs.md).

[Optimization Catalog](../README.md)
