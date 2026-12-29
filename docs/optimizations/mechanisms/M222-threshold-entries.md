<!-- generated:facts -->
# M222: Threshold Entries

- **Classification**: optimization ([design record 080](../../design/records/080-optimization-management.md))
- **Path scope**: Rules that call no rule and hold a repetition without an upper bound that no site record answers, a #recover or operator parts
- **Every parser of**: closure, recursive VM, iterative VM, Go Node, Go recognizer, typed Go, TypeScript

| Control | Kind | Default | Profiles | State | Backends | Record |
|:--|:--|:--|:--|:--|:--|:--|
| `threshold-store-all` | setting (build) | off | speed off, memory off, size off | experiment | closure, recursive VM, iterative VM, Go Node, Go recognizer, typed Go, TypeScript | [235](../logs/235-the-threshold-store-all-control.md) |
<!-- /generated:facts -->

A rule that calls no rule is transient: a parse outside a Document evaluates it at every call. A
threshold rule is such a rule whose evaluation can go far from its start without a site record that
answers it: its body holds a repetition without an upper bound, a `#recover` or the parts of an
Operators Rule. The language stores the evaluations of a threshold rule that went far, so that the
alternatives that call the rule from one start share one long evaluation.

## Mechanism and Invariants

The build of the Core IR marks the threshold rules ([Threshold
Entries](../../../spec/runtime/parsing.md#threshold-entries)). An evaluation of one is **long** when
a repetition without an upper bound that consumed input ends 16 position units or more past the
start of the evaluation, or the skip of a `#recover`, an operand or the application of an operator
part does, whether or not the right operand of the part then succeeds. A parse that reads no
Document and inserts no missing token stores the result of a long evaluation in the memo and marks
its start in the **start table**, one bit for each unit of the input that the backend addresses; a
call of a threshold rule looks an entry up only at a marked start. An evaluation that is not long
stores nothing and marks nothing, and none of its repetitions that consumed input, skips and
operator parts ended 16 position units or more past its start.

A memo whose stores are all at marked starts is kept by entry, with a slot for each position that
holds an entry and a map that finds it, and turns dense, with a slot for each position, at its first
store at a position without a mark. A grammar whose only entries are threshold entries therefore
allocates in proportion to the entries that it stores, and the start table of a parse that has its
whole input is allocated once.

The decisions depend only on the positions in position units, so the stores, the lookups and the
compute units are the same on every backend; the Memory count of the start table follows the unit of
the backend.

A Document memoizes these rules at every call, under a key that holds the assignment of each string
variable, so the entry of an equal string that another assignment bound does not answer. Each parse
of a Document therefore keeps threshold entries of its own for the threshold rules whose key holds a
string variable, by the values of the variables: in a second memo table that is always kept by entry,
which the first store of the parse makes and the end of the parse drops. A start is marked when that
table holds an entry there, so a Document has no start table. A result of a long evaluation that the
memo answers with is stored there too
([Reuse Model](../../../spec/runtime/documents.md#reuse-model)).

## Scope

Every backend: the closure engine, both VMs, the generated Go Node, typed and recognizer parsers and
the TypeScript parsers. A Document memoizes a threshold rule at every call, and keeps threshold
entries beside its memo only for the rules with a string variable in their key. A parse that inserts
missing tokens keeps no threshold entry and evaluates the rule at every call, and the start rule of
a stream keeps no entry at its top call.

## Controls and Measurements

The policy is part of the language, so no setting turns it off. `threshold-store-all` makes every
evaluation of a rule long, as with a threshold of 0 position units; bisection asks about each
threshold rule. The tests of the engine and of the generated parsers compare the results, the stores
and the units of every backend just below, at and above the threshold, in bytes and in code points.

## Evidence and Implementation

Record [235](../logs/235-the-threshold-store-all-control.md) introduces the control. The design is
[design record 097](../../design/records/097-threshold-entries-for-leaf-rules.md).

The elaboration of the Core IR decides the threshold rules; the Flow IR tests the end of each
repetition, skip and operator part of their bodies (`flow.reach`); the call of a threshold rule is
the `threshold` composition of the Exec IR, which the engine's parser state, the Go library and the
TypeScript library run. A generated Go parser prints the method of the call of a threshold rule
without captures as it prints that of a plain rule ([M050](M050-plain-rule-calls.md)), with the
parts of the same composition folded around the body: the lookup at a marked start before it and the
store of a long evaluation after it, so the entries and the units are those of the library's call. A
parser that parses no stream tests only the kind of the parse (no Document, no insertion of missing
tokens) before those parts; one that parses streams also tests for the start rule of the stream.

### The Expectations of an Evaluation

An entry keeps the expectations that its evaluation recorded, so the evaluation records them apart
from those of the callers. The call does not set the record aside when the farthest position of the
record is before the start of the call (`exp.isolateFrom`); it shares the record, and the end of the
call reads from it what the evaluation recorded (`exp.unisolateFrom`): the record itself if its
farthest position is the start or later, and nothing at the start otherwise. This holds for every
threshold rule, and it rests on three facts:

- The body of a threshold rule calls no rule, so it records expectations only at its start or later.
  The first one it records there replaces a record whose farthest position is before the start, and
  a record apart would hold exactly the same entries afterwards.
- Nothing in the body reads the record around the call. A `#recover` reads expectations only through
  an isolation of its own, which sets the record aside at its position, the start or later, and
  restores it as it found it; the merge of what the isolation recorded is a recording at that
  position.
- A parse that records no expectations, and a call in a lookahead, change no record in either form,
  and the end of the call reads an empty set at the start in both.

A record whose farthest position is the start or later is set aside as before: the evaluation could
add to its entries, and the entry would keep the expectations of the callers. Merging the shared
record into itself at the end of the call adds nothing, so a generated Go parser skips the end of a
shared isolation when the evaluation was not long.

[Optimization Catalog](../README.md)
