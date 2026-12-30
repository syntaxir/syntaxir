# Node Layout

<!-- former-mechanism A010: Every backend that builds Nodes reads this layout, and it is the public representation of a Node; a parser without it would need a different Node -->

Every Node carries its names, positions, children and fields. The layout keeps them compact and shares the kind
metadata between Nodes, without changing the names a tree reports or its JSON form.

## Design and Invariants

The fields of a Node are an ordered slice of name and value pairs, not a map per Node. A Node kind interns the pair of
type and rule, and each rule computes its kind once, so matching does no interning lookup. Positions are 32-bit; the
names are read through the type and rule accessors. Field lookup and the sorted JSON output keep their contracts. Slab
storage of Nodes and the records of Document snapshots are separate mechanisms built on this layout.

## Handles and Stored Nodes

A parse builds **stored nodes** (`valueimpl.Node`), and the runtime packages, the engine, its virtual machines and
generated Go parsers hold pointers to them. Programs never see a stored node: the public `value.Node` is a 16-byte
comparable handle of a pointer to a stored node, a 32-bit distance added to every range that the node and the values
it reaches hold, and a 32-bit field index. The zero handle stands for nil. Accessors follow an edge by building
another handle at the same distance, so reading a tree does not allocate.

A scalar in a field (an `int`, a `string` or a `bool`, or any other Go value that a program stored) is kept inline in
the field of the node that holds it and has no stored node of its own. Its handle refers to the holding node and
carries the index of the field plus one; such a handle reads as a stored `KindValue` node of that scalar would, except
that its range is the holding node's. The alternative, a stored box for each scalar field, would allocate when the
parse builds a struct or when a field is read. A handle in an `any` allocates too, so `Field` and `Fields` return
handles and not `any`. A scalar element of a list is a stored `KindValue`
node with its own range, and its handle is an ordinary one.

A stored node does not know the distance at which it is read, so it has no JSON of its own: encoding one with
`encoding/json` fails, and only the handle writes JSON. This keeps a stored node that reaches an encoder by mistake
from being written as an empty object.

## The Mark of an Own Node

The end of a rule gives the node that its body made the rule's kind or, for a named node type, its type, in place. The
value of a body can also be a node that something else holds: the value of a call, which a memo entry of a Document may
hold and an earlier tree shows, or a capture, a list element or an operator. Such a node must not be written, since
another goroutine may read the earlier tree while the Document parses.

A stored node therefore has a mark, `FlagFresh`, that says that the rule which made the node still owns it. The
compiler decides where a node gets it: the Core attribute [Own](../../../spec/core-ir/attributes.md#own-values) holds of
the expressions whose value can become the value of their rule or operand line, and the lowering passes it as an immediate
to the operations that make nodes. The end of the rule clears the mark before the value reaches a memo entry, a result, a
capture or a list, and writes to a node only if it has the mark. The invariant is that **no node that a result, a memo
entry or a record holds is marked**. The end of a rule can then write every node that it finds marked, and a parse
never writes a node of an earlier tree, not even to clear the mark.

The alternative, to mark every node and to clear the mark wherever a value is stored, writes the nodes that captures,
lists and hidden rules pass on, some of which earlier trees hold. The mark cannot be replaced by knowledge of the
compiler alone, since a choice between a sequence and a call gives a body value that is own in one parse and not in the
next.

Where no clearing write is left because no node with the mark can arrive, a check holds that fact: the
Core verifier recomputes the attribute, and the validation of a bytecode module follows the nodes that each body makes:
it rejects a node that is stored with the mark, and one that reaches the end of its rule without it.

Captures follow the same rule. They become fields of a node in place only if the node is a tuple that was made for their
scope and that nothing else holds: a marked tuple at the end of a rule or an operand line, and in any other scope the
tuple that the scope has just made, which the same checks require. Any other value is wrapped in a new tuple.

The tuple of a hidden rule is shared by every use of its result, so the end of a rule takes a copy of it. Where a Document
reuses the result at another position, the copy holds its elements, each with the distance in a shift node of its own,
since a shift node can take neither a name nor captures. Memory then counts one shift node for each such element.

Typed Go results are not stored nodes, but the same rule serves them: each match, tuple and list of the typed library has
a mark of its own, which the generated code sets and the end of the rule clears in the same places.

## Scope

The Nodes of the closure engine, both VMs and generated Go Node parsers. Typed Go results are structs of their own,
and TypeScript builds JavaScript objects; neither shares this layout.

## Why It Is a Design

The layout is what every public `Node` handle reads, and every backend that builds Nodes, the slabs and the
Document snapshots depend on it. A parser without it would need another Node representation, not a slower form of the
same one, so there is nothing a control could switch off.

## Evidence

Record 003 reports the JSON allocation volume falling from 72 to 64 MB when maps were replaced. Record 063 measures
11–20% lower Go allocation volume with timing within about 3%; record 064 records the reductions in generated parsers,
with mixed small timing effects. The 88-byte Node of those records is specific to the host and layout and does not
imply an equal reduction of the total heap.

Evidence records: [003](../../optimizations/logs/003-node-fields-as-a-slice-54a5774.md),
[063](../../optimizations/logs/063-a-smaller-node.md),
[064](../../optimizations/logs/064-a-smaller-node-in-generated-parsers.md).

Packages: `pkg/runtime/value` (Nodes), `pkg/runtime/value/impl` (their representation and kinds) and
`pkg/runtime/libgo` (the Nodes of generated Go parsers).

Related: [Node and list slabs](../../optimizations/mechanisms/A020-node-and-list-slabs.md),
[expectation sets](expectation-sets.md).
