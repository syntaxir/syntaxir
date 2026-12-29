# 101. Per-Rule Printed Node Constructors

- **Status**: Accepted (2026-12-28: the design follows from its requirements, with [Decisions](#decisions) 1 to 7;
  measurements decide which profiles turn each setting on)
- **Author**: @ornew
- **Date**: 2026-12-14

## Summary

A generated Go parser ends most rules that succeed by one call into its library, which makes the rule's value. That
call decides, each time, from the rule's entry in the rule table, what to build: no value, the value of an action, a
splice, a tuple of the body's elements or its one element, the captures attached as fields, the rule's name on the
kind under source information, and the conversion to a named node type. An action runs through a closure in the rule
table and a shared evaluation context, and its result goes through a search of the values that the action made.
Every one of these decisions is a constant of the rule. Only the rules that the planner lowers to local functions
have an end made for them alone, and it still goes through the library's general steps.

The record proposes two changes, measured against what `Parse` spends today and after record 091:

- **Rule ends and node constructors.** The lowering from Core IR to Flow IR, which already makes the end of a local
  function from the rule's facts, makes the end of every rule, with operations finer than the general steps. Each rule
  gets a **rule end** that does only what the rule needs, and below it **node constructors** build a value of a static
  kind, form and field layout from arguments alone. The values, the units and the storage requested are those of
  today; `Memory` falls only by the record of made values that a literal result no longer enters. The constructors
  are also what the fast tier of [record 092](092-two-tier-generated-go-parsers.md) needs to build
  `Parse` values from its locals.
- **Direct list building.** After record 091, a `Parse` allocates 1.3 to 1.9 times what `ParseValue` does, while the
  values that the result holds would alone be 0.97 to 1.12 times. Most of the difference is lists that the parse
  builds and then copies: the list of a repetition that an action concatenates, and a list that an action
  concatenates whole into another. Concat input fusion already pushes the elements of `list`, `map` and `concat`
  arguments without building their lists, but a repetition that such an argument reads still builds its list first.
  Direct list building leaves the elements of that repetition on the parser's working stack until the action takes
  them, and lets a concatenation of one list keep that list. A Core analysis decides it once for every backend, and
  each backend's `Memory` count goes down by the storage that the backend no longer allocates.

The measured cost that the rule ends remove is the dispatch of the end of a rule. The measured cost that carries the
time of a `Parse`, beyond the parse's own code, is the preparation of fresh memory by the Go runtime and the stops of
the collector, which follow the bytes allocated; record 091 and direct list building reduce those.

## Motivation

### Where Parse Spends

Instructions are counted as in record 092: `/usr/bin/time -l` with GC off, 20 parses less the run of 0 parses, twice,
at `e1684b5ee`. Bytes and allocations come from `runtime.MemStats` over 20 parses after one warm-up parse, at
`8c25111a5`, and at `0474ba7e7`, the landing branch of record 091 with its four stages. The parsers are the committed
benchmark parsers with their default controls; the inputs are the benchmark suite's generated inputs. No figure here
is a timing.

| Input | Bytes | `Parse` | `ParseValue` | `Recognize` | Standard library |
|:--|--:|--:|--:|--:|--:|
| JSON | 262,220 | 504 instr/byte | 344 | 189 | 261 (`encoding/json` into `any`) |
| CSV | 211,425 | 315 | 270 | 99 | 58 (`encoding/csv`) |
| XML | 262,163 | 540 | 371 | 229 | 294 (`encoding/xml` tokens) |
| Calculator | 133,457 | 851 | 839 | 539 | 279 (`go/parser`) |

What `Parse` spends beyond `Recognize` is 63% of its instructions on JSON, 69% on CSV, 58% on XML and 37% on the
calculator.

| Input | `Parse` bytes/input byte | After record 091 | Held by the result after record 091 | `ParseValue` | Standard library |
|:--|--:|--:|--:|--:|--:|
| JSON | 35.4 | 14.9 | 9.9 | 8.9 | 8.3 |
| CSV | 26.6 | 11.3 | 7.8 | 8.0 | 5.7 |
| XML | 45.3 | 18.6 | 10.7 | 9.6 | 9.7 |
| Calculator | 70.0 | 27.3 | 23.3 | 21.6 | 18.1 |

"Held by the result" is computed from a walk of the result, nodes at 32 bytes, struct fields at 16 and elements at 8,
which is record 091's representation: JSON's result holds 57,755 nodes, 37,318 fields and 20,436 elements. Before
record 091, a `Parse` allocates 3.2 to 4.7 times what `ParseValue` does. After it, 1.3 to 1.9 times, and the values
the result holds would alone be 0.97 to 1.12 times. The rest, 15% of a calculator parse's bytes, 32 to 33% of a JSON
or CSV parse's and 42% of an XML parse's, is storage that the result does not reach.

A `Parse` of JSON makes 10,242 allocations, against 214 for `ParseValue`, both before and after record 091.

### Allocation Sites

By allocation site after record 091, from an alloc-space profile of the same parses (sampled every 4 KiB,
21 parses), in shares of the bytes of a JSON parse:

| Site | Share | Reached by the result |
|:--|--:|:--|
| String nodes of terminals | 30% | Mostly; the rest are terminals of alternatives that fail |
| Struct nodes | 20% | Yes |
| Struct field values | 19% | Yes, with the unused tail of each chunk |
| Element lists | 13% | About a third: the elements are copied from the repetition's list into the working stack and out into a new list, twice |
| List and tuple nodes that actions make | 8% | About two thirds: each JSON list is made twice, once by the rule that concatenates the elements and once by the rule that concatenates that list into its struct |
| List nodes of repetitions | 6% | No: the action copies their elements |
| One closure per concatenated argument | 4% | No |

The last row is about 8,400 of the 10,242 allocations of a JSON parse: the library makes a closure of 16 bytes each
time an action takes the elements of a list, which the compiler's escape analysis reports. It is a defect of the
library, with no bearing on the values, and is fixed on its own ([Implementation Sequence](#implementation-sequence)).

XML has the same rows with more repetitions: list nodes of repetitions are 14% of its bytes, list and tuple nodes that
actions make 15%, element lists 10%. CSV spends 46% on terminals and 23% on element lists. On the calculator, an
Operators Rule grammar without lists, 15% is not reached, mostly the tails of chunks and the values of failed operator
attempts.

### Time

A CPU profile of 300 parses with the collector on, after record 091, spends 16 to 34% of its samples in the parse's own
code, 26 to 32% preparing fresh memory for the allocator (`madvise` under span allocation) and 15 to 27% in the
collector's start-the-world. The last two follow the bytes allocated, not the work of the parse.

Within the parse's own samples, the end of a rule takes 31% on JSON, 38% on XML and 34% on CSV. Most of that is the
work of the actions themselves, building structs and lists and copying list elements: 60 to 80% of the end of a rule.
The dispatch around them, the fill of the evaluation context, the search of made values, the conversion of the range,
the shaping of the scope and the conversion to a named node type, is the rest. The profiles hold 1.0 to 1.8 seconds of
samples, so these shares are coarse, to about a tenth of their size.

### What the End of a Rule Decides

When a rule's body succeeds, the library's end of the rule takes the rule, its capture frame, the body's value and the
start offset, and goes through these steps, each a test of the rule's entry in the rule table or of the value:

1. At the top call of the start rule of a stream, no value.
2. A rule without a value: none.
3. A rule with an action: the evaluation context is filled in, the action's closure runs, and its result is checked.
   A value that is not a node is boxed with the rule's range. A node that the action made itself, found by a search of
   the values that the action recorded as made, takes the rule's range. The node is then no longer fresh. For an
   Operators Rule, the folded value is passed in.
4. A splice rule: the body's value, no longer fresh.
5. Otherwise the value of the scope: the tuple of the body's elements or its one element, by the expression's static
   shape. The non-nil captures are attached as fields, after wrapping the value in a tuple when it is not fresh or is
   itself a capture. Under source information a fresh value takes the kind named by the rule, and the value is no
   longer fresh.
6. A rule with a named node type converts the value to that type, in place when the value is fresh and its own.

Every branch except the tests of the value itself is fixed by the grammar. In the struct-building actions of JSON,
for example, the action records the struct it makes and widens the struct's range over each field value, and the end
of the rule then finds the struct among the recorded values and overwrites the range with the rule's. For a struct that
is the action's result, both the widening and the search are dead.

## Goals

- **Rule ends that do only what the rule needs**, for every rule of a generated Go parser, and for generated
  TypeScript through the same Flow lowering.
- **Node constructors** that build a value of a static kind and form from arguments alone, for the rule ends and for
  the fast tier of record 092.
- **`Parse` allocating about what `ParseValue` allocates**: within the values that the result holds plus the
  unavoidable values of failed alternatives and chunk tails, on the four inputs above.
- **The same values** on every input and option set: equal by `value.Equal`, with the same kinds under source
  information, the same ranges, captures and labels.
- **The same compute units** and limit decisions, the same memo reports, the same action errors.
- **`Memory` by storage**: at most today's under the rule ends, by exactly the slots and chunks not taken, which for an
  Operators Rule includes the storage of the [operator values that no action reads](#operator-lines); lower by the
  dropped storage under direct list building, by the same rule on every backend.
- **No new observable behavior** beyond `Memory`: no entry point, option or default changes.

## Non-Goals

- **Node bytes.** [Record 091](091-node-value-representation.md) owns the node and field representation, and its
  figures are taken here as landed.
- **Typed values.** Typed Go prints its constructors per type already; [record 090](090-scratch-match-cells.md) owns its
  match cells.
- **Positions.** Lazy positions are record 100's. The constructors take offsets and convert them through the library,
  in the one place that record 100 changes.
- **Terminals of failed alternatives.** A terminal is built when it matches, before its alternative's outcome is known.
  Building it later would need the alternative's outcome to decide when a value is made, which is a change to the
  evaluation, not to construction.

## Design

### Rule Ends and Node Constructors

**Node constructors** build one value:

| Constructor | Arguments | Builds |
|:--|:--|:--|
| String | kind, start and end offsets, text | A terminal of the kind, fresh |
| Elements | tuple or list kind, or a node type over one, start and end offsets, elements | A tuple or list node with the elements, fresh |
| Struct | kind with its layout, number of fields | An empty struct of the kind with room for its fields |
| Field by slot | struct, slot, value | The value at the slot of the layout, where the literal writes the layout in order; elsewhere the write by name of today |
| Box | value, start and end offsets | A box node, as today |

A constructor reads no parser state except the slabs and the conversion of offsets to positions. Its kind is a
constant of the generated parser, resolved once when the grammar is loaded, as record 091 resolves struct kinds. Under
source information a rule's named kind is a second constant, chosen by one test of the option.

**Rule ends** are one per rule. Each is the end of a rule with the rule's constants folded in:

| Rule | Its end |
|:--|:--|
| No value | Nothing; already printed so today for plain rules |
| Start rule of a stream artifact | The test of the top call, then the end below |
| Action whose result is a struct literal it makes | The action's function, called directly with the frame and the range as arguments. The struct takes the rule's range and is no longer fresh. No record of made values, no search, and no widening of the struct's own range, which the rule's range replaces. Widening stays for literals nested in fields |
| Action whose result is a list or tuple it makes | The action's function, called directly. The list keeps the range that covers its elements, as the general end leaves it, since the record of made values holds only structs; it is no longer fresh |
| Action whose result is a capture, a variable or a field read | The value, no longer fresh; a value that is not a node is boxed with the rule's range, as the general end does. The analog of [A310](../../optimizations/mechanisms/A310-direct-capture-actions.md) in the engines |
| Action whose result is a scalar | The value boxed with the rule's range |
| Action whose result only the run time can classify | The general handling of the result |
| Splice | The value, no longer fresh |
| Scope, tuple | The Elements constructor over the body's elements, by the static shape |
| Scope, one element | The element, read through the general end's test of a flat value, and its slow read for chunked lists and shifted values |
| With captures | The non-nil captures attached by the scope's static names; the tests of the value (nil, fresh, itself a capture) stay |
| Named node type, body a terminal that the rule builds | The String constructor with the node type's kind, instead of a terminal converted in place |
| Named node type, other bodies | The conversion of today |
| Operators Rule | The general end, until record 092's Operators Rule stage lowers it. (Amendment proposed 2026-12-29, not yet accepted: see [Operator Lines](#operator-lines)) |

The units of an action are its function's own: its sized events, the elements that `hull` and `map` count, the items
of a concatenation. A rule end adds none and drops none, since building a value counts nothing
([Cost](../../../spec/runtime/parsing.md#cost)). The search of the values made that `flow.finishMade` leaves out
charges nothing today on any backend: not in the Go library's Node or typed action context, not in the engine's action
result, which the closure engine and both VMs share, and not in the TypeScript library. Leaving it out therefore keeps
the units. The cost of `flow.ctxFinish` declares a bound in the number of values made, which no backend reaches.

### Where Rule Ends Live

**Today's two paths.** A generated parser ends a rule in one of two ways:

- **Local functions.** The planner lowers a rule that is neither a left-recursion leader nor an Operators Rule, and
  that holds no `#recover` or nesting, to a local function: in typed Go, any such rule; in Node parsers, only a plain
  value-free rule whose calls are eligible. The lowering from Core IR to Flow IR appends the rule's finish to the
  body
  ([Flow IR lowering](../../../spec/flow-ir/lowering.md)): nil for a value-free rule; the action evaluated in a fresh
  context (`flow.useCtx`, `flow.eval`) and finished with `flow.ctxFinish`, which searches the values that the context
  made, or, for a struct that the action makes, a drop of the structs made inside it; the body's value for a splice;
  the scope value of the body (`flow.scopeValue`) with the captures attached; and `flow.convertResult` last. The action
  is printed in place, but `flow.ctxFinish`, `flow.scopeValue`, the attachment and the conversion are the library's
  general steps.
- **Framed functions.** Every other rule, and a local function's fallback, is a framed function of its body only. The
  rule's end is the library's general end: in Go, the printed wrapper of a plain rule calls it, and the library's
  call protocol calls it for a memoized or scoped rule; in TypeScript, the library's call protocol calls it. The
  action runs as a closure from the rule table.

**Rule ends.** The lowering's finish becomes the end of every rule. A rule that is lowered to a framed function gets
its end as a Flow function of its own, which takes the frame, the body's value and the start, and which the rule table
holds; the printed wrapper and the call protocol call it where they call the general end today, so the order of the
end against the restoring of the cut flag, the trail and the frames stays the same. A local function keeps its end in
place. The finish uses finer operations where the facts allow, and the general ones elsewhere:

- `flow.finishMade` for an action whose result is a struct literal it makes: the struct takes the rule's range and is
  no longer fresh, with no search;
- `flow.finishRead` for a result that is a capture, a variable or a field read, and `flow.box` for a scalar result;
- the Elements constructor for a scope tuple, and the scope's static names for the attachment;
- the String constructor for a named node type whose body is a terminal that the rule builds.

**The facts** are those the lowering already reads: the rule's finish kind, its action expression, the shape of its
scope, the slots of its scope and its named node type, all of Core IR. The form of an action's result is the type of
its Core action expression. Nothing new is carried to later stages: the Exec lowering lowers the new Flow operations
into compositions like the others, and the Go and TypeScript printers print them.

**Why the Flow lowering.** The lowering's finish is already the one place that ends a rule from its facts, for the local
functions of typed Go, whose actions it prints in place. Extending it to framed functions keeps one definition of the
end of a rule; an Exec-stage alternative is under [Alternatives Considered](#alternatives-considered).

### Operator Lines

*(Amendment proposed 2026-12-29, not yet accepted.)*

An Operators Rule makes a value at each application of an operator and at each operand line with an action. The library
makes each through a closure of the line, a context and a deferred release of the values made, so on arithmetic this
path runs more often than the end of any other rule. The proposal extends `rule-ends` to it:

- one function for each Operators Rule applies its operators. It has a case for each line, which evaluates the line's
  action in place over the operands, the captures and the range of the application;
- an operand line whose action or value has a form of the table above has a function of its own;
- the form of an action's result decides how it becomes the value, by the rows of the table above and with the same
  operations. A node type of the rule converts each application after that.

The range, the values, the units, the errors and the order of the releases are those of the library's application.
`Memory` is at most that of the library's application. One rule gives the difference in the storage of values: the
line's function makes no value for an operator that its action does not read. The library makes one unless the
operator's value is its text, and takes for it

- a node, where the operator has no value: its value is then an empty tuple;
- a list of fields and a side record, where the operator has captures, which the library attaches to its tuple. The
  line's function reads them from the frame;
- a node, where the operator is the call of a rule with a hidden name: its value is a copy of that rule's tuple.

The line's function takes none of these, nor any other storage that the library would need to make the value of an
unread operator. It takes the same storage as the library for everything else: the values that the operator's expression
makes when it matches, the operands and the result. The library keeps a line without an action, an action that reads an
operator whose value is not its text, and a result that only the run time can classify.

It needs no setting of its own: the choice is the same one, made from the same facts, and no use is known for one half
without the other. Rejected: waiting for the Operators Rule stage of record 092, which covers the fast tier only, while
the general tier runs these lines in every parse that the fast tier does not take.

### What the General End Keeps

- The Operators Rule's end, which receives the folded value, and the lines that [Operator Lines](#operator-lines) names.
- Values whose form only the run time knows: chunked lists of Documents
  ([record 081](081-incremental-list-actions.md)), shifted values
  ([record 082](082-relative-positions-of-reused-values.md)), and the tuple that a shared splice result copies.
- The error values of recovery and of missing tokens, which the library builds. Rule ends pass them on as values.
- Action results that the Action module cannot classify statically.

### Direct List Building

The JSON grammar builds each list as `concat(list($first), map($rest, (r) => r.$v))`, and its struct rules then take
`concat($ms)`. Today, with concat input fusion on:

1. The loop of `rest` pushes each projected element on the parser's working stack, then copies them into a new element
   list and makes a list node of it.
2. The action, fused, pushes `first` and the elements of `rest` onto the working stack without building the lists of
   `list` and `map`, copies them into another element list and makes the result's list node.
3. The rule of the struct copies the elements of that list onto the working stack, into a third element list, and makes
   a third list node.

Only the third list reaches the result. Concat input fusion removes the lists of the arguments that are calls; it
does not remove the list of the repetition that an argument reads (step 1), nor the copy of a list that is an argument
as it is (step 3). Direct list building removes those two, in two parts.

**Stack-held repetitions.** A capture of a repetition is **stack-held** when:

- the rule has an action, so its captures are not attached to its value;
- the action reads the capture once, outside every lambda, as the list of a `map`, whether the list that the `map` makes
  is an argument of a concatenation, a field of a struct or the value itself: `map` reads the elements in order and
  keeps neither the list nor its element list;
- nothing else reads it: no predicate, binding or other expression of the action;
- no path through the body captures the name twice. The capture holds one place on the stack, and undoing the second
  capture, as a failed alternative does, would have to bring back the first;
- the capture is not in another capture, a repetition or a lookahead. A captured sequence attaches the captures made
  inside it to its value, which would then need the list;
- the repetition is not the `#stream` repetition of a stream artifact's start rule. In a stream parse the top call's
  action never runs and the repetition delivers its elements one at a time, so no action takes a segment; the analysis
  excludes it for every parse of the artifact;
- the artifact is not a Document artifact. A Document keeps the list of a repetition as a persistent value, which its
  per-segment reuse of list actions needs ([record 081](081-incremental-list-actions.md)). The generator decides this
  for the artifact: a Document artifact never takes the segment form, and no parse decides it.

The mark does not depend on concat input fusion. A `map` that fusion takes into a concatenation and one that makes a list
of its own read the segment by the same operations; without fusion the list of the `map` is made and copied, and that of
the repetition still is not.

The loop of a stack-held capture leaves its elements on the working stack and the capture holds their place: the
segment's start and length. The `map` reads the segment where it would read the list's elements, and no
element list or list node is made for it. The segment stays valid until the end of the rule: values that later
expressions of the body push lie above it and are taken off before the action runs, a failure of the body restores the
stack below it, and the action takes it off.

**A concatenation of one list.** `concat(x)` makes a list with the elements of `x` and the range that covers the
ranges its elements add, or the empty range at the start of the action's range when none adds one. It returns `x`
itself only when the analysis proves, from the grammar, that the copy would equal `x`:

- `x`, as its rule publishes it after its own rule's finish, is a list that an action's list-building function made
  (`list`, `concat`, `map` or `filter`), whose range the finish leaves as the one that covers its elements; not a
  rule's scope value, a repetition's list or a conversion, whose range covers the whole match, delimiters included,
  such as a leading or trailing delimiter;
- every element of `x` is a node, so that each adds a range and the two ranges agree. A box of a scalar adds none, and
  a list of scalars takes the empty range at the start of the build range of the action that made it, not of the
  concatenation;
- `x` is not empty; nil and the empty list make the empty list as today;
- the artifact is not a Document artifact. A Document's list may be a chunked persistent list
  ([record 081](081-incremental-list-actions.md)) or a value shifted by its reuse
  ([record 082](082-relative-positions-of-reused-values.md)), whose copy is a flat list of its own; the generator
  decides this for the artifact.

Otherwise, outside a Document artifact, the concatenation makes a list node of its own over the element list of `x`: its
range is the one that the copy would have, and its elements are those of `x`, or of the tuple `x`. This is the form of
`Content: concat($cs)` in XML, where `$cs` is the value of a repetition. A concatenation of one `map` or `list` that
concat input fusion takes builds one list as before, and a Document artifact copies, as today. Values are not changed
after they are published, and a result that holds the same node twice already occurs when the memo answers two calls with
one value. A caller can see that `x` is shared, by comparing two handles: an action that takes one list twice gives one
node in both places, where copies are two. The specification leaves this open for equal lists that actions make
([Identity](../../../spec/runtime/nodes.md#identity)).

**Units.** Both parts keep every event that the plain evaluation counts: `map` counts the elements it visits and
builds, the concatenation counts its items, and `hull` counts the elements of the list it makes. The counts are taken
from the number of elements, which is the same in the segment and in the list.

**Where it lives.** A Core analysis, of kind `pass`, decides both parts and marks the repetition (the Core repetition
node) and the concatenation, as the projection of a repetition is marked on the node today. The Action lowering and the
Flow lowering both read the mark, so that the loop that leaves its elements on the stack and the action that takes them
always agree; a choice made in one lowering only could not bind the other. Each backend's runtime holds a capture as a
segment of its working stack: the engines' parser state, the Go library and the TypeScript library. A rewrite in one
backend only would make the engines, which are the reference for the values a parse builds, build them another way, and
would need a copy for each host language.

**Memory.** The working stack is counted at the most elements it has held at once
([Memory Limit](../../../spec/runtime/parsing.md#memory-limit)). Its peak can grow by the segments that wait for their
action, which the count includes. The list nodes and element lists that are no longer made are no longer counted.
On each backend, the count of a parse changes by the storage that the backend no longer allocates, less any growth of
its working stack's peak: the rule of record 091, that the count follows the storage. Backends count their
working stacks and slabs in their own units, so the change is equal across backends only in the list nodes and
element lists that are not made, which are the same values on every backend.

A held list is a node of 32 bytes, the place of its elements and the pointer to both, 48 bytes in all, where a list that
is made is a node of 32 bytes. Both count 8 bytes for each element. Lists held one after another reuse one place, so each
further list counts 32 bytes and its elements less than without the setting: 96 bytes less for a list of eight elements,
the same on the engines and in generated Go. Lists held inside each other are all held at once, so each further level
counts 16 bytes more than without the setting. This is the one case in which `Memory` rises, and a `Memory` limit can
then end a deeply nested parse that passes without the setting.

### Storage of the Rule Ends

**Same slabs, same requests.** Constructors take nodes from the parse's node slab, element lists from its pointer slab,
and field values or pairs from the slab of the struct's form, with the same sizes as today: a struct literal requests
its number of fields, a tuple its number of elements. The slabs are counted by capacity when a chunk is taken. The rule
ends therefore request no new storage, and the counters of the node, pointer and field slabs, which record 091 pins
equal between the engine and generated Go, stay equal for the ends of rules. The lines of Operators Rules request less,
by the storage of the operator values that no action reads ([Operator Lines](#operator-lines)). Another count changes
for both: a struct that an action's result makes is no longer recorded among the values that the action made, so the
record of made values, and in Go the working stack that the general end uses, can have a lower peak. With `rule-ends`
on, `Memory` is at most what it is off, and the difference is exactly the slots of the record of made values and of the
working stack that are not taken, and the chunks that the unread operator values would have taken.

**Nothing is rewound on backtracking.** A value built in an alternative that later fails is abandoned, not returned,
and the specification counts abandoned storage. The memo and the seeds of left recursion keep values built inside
alternatives that fail and reuse them later, so a rewind of the slabs to the start of a failed alternative would need a
proof, per value, that nothing reaches it, and would change `Memory`. It is not proposed.

**What survives.** Every value that a rule end builds can survive the rule: the caller, the memo and the growth of left
recursion hold it. After direct list building, the intermediate values of the measured grammars are gone, and what the
result does not reach is the terminals of failed alternatives and the tails of chunks.

### Interaction with Other Records

- **Record 092, the two tiers.** The rule ends are an exact-tier change first. The fast tier's `Parse` stage calls the
  node constructors with the positions it keeps in locals, and prints its own rule ends from the same lowering with
  captures from locals instead of frames. The fast tier runs only with `Memory` unlimited and without Documents or
  streams, so its rule ends fold those branches away, and stack-held repetitions apply to every parse it serves. A
  bail-out abandons what the fast tier built, which nothing counts. The first stage of record 092 adds functions of its
  own for the recognizer and leaves the exact tier's rule functions and the end of a rule alone, so the two changes do
  not touch the same code.
- **Documents.** A Document artifact prints rule ends with the Document parts of the end of a rule kept: the stamps of
  values, the per-segment reuse of list actions and the relative positions of reused values. A value that a Document
  reuses is not rebuilt; a rule end runs only for a body that was evaluated. A Document artifact never takes the
  segment form of direct list building: the generator decides it for the artifact, not each parse.
- **Streams.** The start rule's end keeps the test of the top call. Nodes come from the same chunks, which the stream's
  count of node chunks follows, so the memory window of a stream is unchanged by the rule ends. A segment of the
  working stack is taken off by its action before the element that contains it is delivered.
- **Recovery and missing tokens.** A `#recover` that fires and a missing-token insertion produce values that the
  library builds. Rule ends pass them on as values, and their identity per activation stays the library's. A recovery
  inside a repetition restores the working stack as a failure does, so a stack-held segment keeps its elements.
- **Left recursion.** Growth compares the values of successive attempts. The rule ends and direct list building build
  equal values, so the comparisons and the growth decisions are unchanged. Each attempt evaluates its body anew, with
  its own segments.
- **Record 091.** The constructors use its node, side records and layouts. The Field by slot constructor is its
  values-only write with the slot known statically.
- **Record 100.** Offsets go to the library's conversion; lazy positions change that conversion only.

### Controls

Neither mechanism is a representation, so each has a control under
[record 080](080-optimization-management.md).

| Field | Rule ends | Direct list building |
|:--|:--|:--|
| Setting | `rule-ends`, kind `flow pass` | `direct-lists`, kind `pass` (a Core analysis) |
| Default | Off while the stage lands | Off while the stage lands |
| Lifecycle state | Experiment, with its parity tests | Experiment, with its parity tests |
| Expected values | On in `speed` and `memory`; `size` from the measured code size | On in every profile |
| Objective | Speed of `Parse` | Bytes and allocations of `Parse`, and its speed |
| Axes | Instructions retired, time, allocations, bytes, code size, compile time | Allocations, bytes, `Memory`, time |
| Backends | The Node and recognizer tables of generated Go parsers, then generated TypeScript | Closure, recursive VM, iterative VM, generated Go Node, generated TypeScript |
| Witnesses | The corpus grammars and the rule-end matrix of [Testing](#testing) | The corpus grammars whose actions concatenate repetitions |
| Acts with | None | None |

The fast tier of record 092 uses the constructors whether `rule-ends` is on or off, since its `Parse` stage has no
general end of its own. The expected values are expectations; the record of each stage's window sets them.

### Compatibility and Backend Support

- **Callers.** Values, units and errors do not change. `Memory` never goes up with `rule-ends`, and with
  `direct-lists` goes down by the dropped storage less the growth of the working stack; a limit tuned to today's counts
  lets more parses finish on the measured grammars.
- **Library protocol.** The Go library gains the constructors, the operations of the finer finish and the segment
  captures, and its call protocol calls a rule's end from the rule table. The protocol number changes once for each
  landing that changes the library, and the generated parsers of the repository, the self-hosted grammar parser, the
  specification's internal parsers, the embedded library copy, and the alpha-parsers and bench repositories are
  regenerated against it.
- **Generated code.** Grows by one rule end per valued rule; the action closures of the rule table become direct
  functions. The window measures the net size.
- **VM and closure engine.** Unchanged by `rule-ends`. They take `direct-lists` in their parser state.
- **Typed Go.** The typed table is unchanged: its lists are typed slices that the generated code builds. The Node
  table that a typed parser also has takes both mechanisms.
- **TypeScript.** Rule ends from the same lowering in their own stage; `direct-lists` in its library.
- **Specification.** The values, the units and the rule that `Memory` counts storage stay. The normative text of the
  representations changes with each stage: the [Flow IR lowering](../../../spec/flow-ir/lowering.md) gives every rule
  its finish, and the [Flow IR operations](../../../spec/flow-ir/operations.md) gain the operations of the finer
  finish; the call protocol's end of a rule ([Exec IR operations](../../../spec/exec-ir/operations.md)) calls the rule's
  end; the [Exec IR compositions](../../../spec/exec-ir/compositions.md) of action expressions push the elements of a
  segment and return the list of a concatenation of one list; and the
  [bytecode specification](../../../spec/bytecode/README.md) states how the VMs hold a segment capture and run a
  repetition that leaves its elements on the working stack.

### Implementation Sequence

1. **The closure per concatenated argument**, removed in the Go library as a fix of its own, outside this record's
   stages: no change to values, units or `Memory`, about 8,400 fewer allocations per JSON parse.
2. **This record**, reviewed and accepted.
3. **Rule ends for framed functions.** The lowering's finish, unchanged, becomes the end of a framed function's rule,
   called from the rule table by the Go and TypeScript call protocols, behind `rule-ends`. Values, units and storage
   stay; a protocol change.
4. **Go finer finish and constructors**: the constructors, the finer operations and their Go printing, with the parity
   tests and the rule-end matrix. Counted allocations, then a
   timed window for `Parse` on JSON, CSV, XML and the calculator.
5. **Direct list building** behind `direct-lists`, on every backend at once: the analysis, the segment captures in
   each runtime, the concatenation of one list. Counted bytes, allocations and `Memory` on every backend, then a timed
   window.
6. **TypeScript finer finish**, printed from the same lowering.
7. **The fast tier's `Parse`**, record 092's stage, on the node constructors.

Stages 4 and 5 are independent once stage 3 lands. Each stage amends this record when it lands.

## Alternatives Considered

- **Keep the general end and tune it.** Caching the rule's flags in one word and reordering the tests removes a few
  branches. The action's closure, the evaluation context, the record of made values and the dead widening stay,
  because they are what the general end is for.
- **Specialize in the Go printer only.** Faster to build. The TypeScript library has the same general end and would
  keep it, and two printers would carry two copies of the logic of the end of a rule.
- **An Exec composition of the general end, specialized per rule by an Exec pass.** It would carry the Core facts of
  each rule down to the Exec stage or recover them there, and it would be a second definition of the end of a rule
  beside the Flow lowering's finish, which local functions use.
- **Direct list building in the generated Go parsers only.** Only they would save the storage, the engines that are the
  reference for the values would build them another way, and TypeScript would need its own copy.
- **Fusing `concat(list($first), map($rest, …))` into the loop** so that the loop pushes `first` too and the action
  takes the stack segment as its whole list. It saves one more copy of the elements, on the working stack, not in the
  slabs, and holds only when the concatenation's arguments are captured in the body in their order. The stack-held
  segment covers every order and keeps the copy, which allocates nothing.
- **Rewind the slabs on backtracking.** Unsound without a reachability proof, since the memo and left recursion keep
  values from failed alternatives, and it changes `Memory`, which counts abandoned storage.
- **Exact-size allocations per value.** Fewer bytes at the tail of a slab, many more allocations and more work for the
  collector. The slabs waste at most the tail of the last chunk.
- **A region of the host's allocator per parse,** such as Go's experimental arenas. Freeing the region would free the
  result, which the caller holds after the parse, and the experiment is not part of a standard Go build. The parse's
  slabs are already its region, and the collector frees them with the result.
- **Build the typed value, then convert it to a node.** Builds every value twice.

## Testing

The obligations, each with the test that proves it:

- **Values.** For every row of the rule-end table, a grammar that exercises it: with and without captures, public and
  not, values nil, fresh and not fresh, a capture returned as the result, a scalar result, a named node type over a
  terminal and over a tuple, a splice, a stream start rule, an Operators Rule. `Parse` dumps with and without source
  information, in both position units, are identical with each setting on and off, and identical to the closure engine.
- **Stack-held segments.** Grammars where the capture is read twice, read by a predicate, read with source
  information, used in a Document, held over a later repetition of the same rule, under a failure after the loop, under
  a `#recover` inside the loop, and in a left-recursive rule; and concatenations of one list that is empty, nil, a
  tuple and a list; a list `x` of scalar elements, a list with a leading and one with a trailing delimiter in its
  rule's match, and an `x` that is a rule's value, each of which must make a list node of its own; a stream grammar whose start rule's
  action concatenates its `#stream` capture, parsed as a stream and as a whole input; and every case again with
  `concat-fusion` off. Each compared on and off and with the closure engine.
- **Corpus.** Every corpus grammar and input, `Parse` with and without source information, compared on and off by
  dumps and `value.Equal`, in both library modes, on every backend that the setting reaches.
- **Units.** `WithComputeReport` totals equal on and off, and the decision of a `Compute` limit set to the total and to
  one less, on the witnesses above and on a rule whose action's result is a struct literal that makes other values
  first, so that the search that `flow.finishMade` leaves out would compare more than one value.
- **Memory.** Exactness is on the counters of each runtime, at the granularity at which storage is taken: the peak of a
  working stack or a chunk not taken. `Memory` itself may stay the same when no chunk is saved and no peak falls. With
  `rule-ends`, the counters of node, pointer, field and side record chunks are equal on and off for the ends of rules,
  and `Memory` on is at most `Memory` off, the difference being exactly the slots of the record of made values and of
  the working stack that the counters of each report as not taken. For the lines of Operators Rules the difference has
  also the chunks of nodes, pointers, fields and side records, and the numbers taken from them are lower by exactly the
  storage of the [operator values that no action reads](#operator-lines): witnesses are an operator with captures, one
  without a value and one that is the call of a rule with a hidden name, applied once and many times. With
  `direct-lists`, on each backend, the difference on and off equals that backend's storage of the list nodes and element
  lists not made, less the growth of its working stack's peak, as the counters of its runtime report; the number of list
  nodes and element lists not made is the same on every backend.
- **Memo.** Memo reports equal on and off.
- **Action errors.** An action that fails at run time reports the same message and rule.
- **Documents.** Edit sequences on the Document witnesses: dumps after each reparse, reuse statistics and `Memory`
  equal on and off.
- **Streams.** Delivered elements and the memory window equal on and off for `rule-ends`; the window no larger for
  `direct-lists`.
- **Fuzzing.** The generated-parser fuzzers with each setting on and off, in the long tier.
- **Alpha-parsers.** Regenerated and checked against their inputs.

## Performance and Results

### Expected

Inferred from the profiles above, not measured:

- **Bytes.** Direct list building removes the list nodes of repetitions, the second list node of each concatenated
  list, two of the three element lists, and their copies: about 20% of a JSON parse's bytes after record 091 and about
  30% of an XML parse's. With record 091, a JSON `Parse` would then allocate about 11 to 12 bytes per input byte, 1.2 to
  1.3 times `ParseValue`, the rest being the values of failed alternatives and chunk tails.
- **Allocations.** The closure fix takes a JSON `Parse` from 10,242 allocations to about 1,800, and direct list
  building takes away the element lists too large for the slab.
- **Time.** The preparation of fresh memory and the collector's stops are 40 to 60% of the samples of a `Parse` with
  the collector on, and both follow the bytes. The rule ends remove the dispatch of the end of a rule, the smaller part
  of the third of the parse's own samples that the end of a rule takes.
- **Rule ends and bytes.** None: the rule ends request the same storage.

### Measurement Plan

- Counted: bytes, allocations and `Memory`, each setting on and off, on the four inputs above and the board's
  grammars.
- Timed: a measuring window for `Parse` with each setting on and off, fresh process and warm, with the board's method.
- Instructions retired on and off, with the method of record 092.
- Generated code size on and off.

## Decisions

1. **One record for both mechanisms.** Rule ends and direct list building stay in this record: direct list building
   carries the bytes and the rule ends the dispatch, and they share witnesses and tests. Rejected: a record of its own
   for direct list building.
2. **The setting names** are `rule-ends` and `direct-lists`.
3. **The `Memory` obligations** are those of [Testing](#testing): with `rule-ends`, `Memory` on at most `Memory` off, by
   exactly the slots and chunks not taken, which include the storage of the operator values that no action reads; with
   `direct-lists`, on each backend a change of exactly that backend's dropped storage less the growth of its working
   stack, the dropped list nodes and element lists being the same on every backend. Rejected: counts equal to the
   engine's, which the specification does not require, since counts depend on the backend.
4. **TypeScript** takes its finer finish at step 6 of the [Implementation Sequence](#implementation-sequence), after
   Go.
5. **Direct list building is a Core analysis**, a setting of kind `pass`: it marks the repetition and the concatenation,
   and the Action and Flow lowerings both read the mark, as they read the projection of a repetition. Rejected: an
   action pass or a flow pass, neither of which can make a choice that both lowerings must obey. The mark holds whether
   concat input fusion is on or off. Rejected: marking only the repetitions that a fused concatenation reads, which keeps
   the list of a repetition that a `map` alone reads, such as the attributes of an XML element.
6. **Rule ends are a setting of kind `flow pass`**: they are the Flow lowering's finish extended to framed functions.
   Rejected: an Exec composition specialized by an Exec pass
   ([Alternatives Considered](#alternatives-considered)).
7. **Acceptance.** The end of a rule has one definition, in the Flow lowering, for every rule and both languages, and
   direct list building is one analysis that every backend obeys. The values, the units and the errors are those of
   today, and `Memory` follows the storage. The alternatives either keep a second definition or bind one backend
   only. Acceptance covers the design. Each setting stays off until its counts and timed runs decide its value in each
   profile, and the prototype count of direct list building comes before its stage.

## Limitations and Open Questions

- **Other intermediate values.** The measured grammars build intermediate lists only. Grammars whose actions copy
  structs or strings are not profiled here.
- **The mechanism IDs and the protocol numbers** are allocated when the stages land.
- **TypeScript's share** of the end of a rule is not profiled here.
- **Unverified so far:** any timing; the instructions of the rule ends as opposed to the general end; code size; the
  estimates of direct list building, which a prototype counts before stage 5 is adopted.
