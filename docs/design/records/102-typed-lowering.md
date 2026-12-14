# 102. Typed Lowering

- **Status**: Proposed (2026-12-14: the owner decided the control, Decision 1; the other questions are open)
- **Author**: @ornew
- **Date**: 2026-12-14

## Summary

The typed table of a generated Go parser builds the values that `ParseValue` returns while it parses, but it carries
them in the library's dynamic value model. Every typed rule function returns `(any, bool)`. A terminal's value is a
match cell that a later step publishes. A repetition gathers its elements as `any` on a kid stack. Each action fills an
evaluation context and reaches the public types through converters that test types at run time. The result is plain
Go data. The way to it is a dynamic protocol, with a conversion at every edge.

This record lowers the values of the typed table to Go types. Each value register of the table's Exec-stage module gets
the static type that the type checker already gives it, and a Go representation that serves every reader of the
register:

- a rule function of the value's Go type;
- a capture of a terminal as two offsets until a reader needs a node;
- a list gathered on a typed scratch stack and copied once into exact-size result storage;
- an action as straight Go over those registers, with its compute units in closed form;
- a value built once, in its published form, when its rule can no longer fail.

A register whose Go type is `any`, or whose value crosses a frame that the library owns, keeps the dynamic form at a
static boundary.

The lowering is one Exec-stage pass on the typed table, `typed-lowering`. It runs after `execlower` and before the
printers, so the exact tier prints it and the fast tier of [record 092](092-two-tier-generated-go-parsers.md) prints
the same module with its own target. Results, errors, expectations, compute units and limit decisions stay identical.
`Memory` falls by the storage the parse no longer takes.

The target, from the gap probe, is at most 150 instructions per value built, against about 890 on JSON and 1,110 on CSV
today.

## Motivation

### Where a Typed Parse Spends

The gap probe of 2026-12-13 counts the instructions retired with the collector off, as 20 parses less 0 parses, twice
within 0.1%, on a copy of main of that evening. It uses the committed benchmark parsers and inputs, limit controls on,
and positions in code points.

| Workload | Bytes | typed `ParseValue` instr/B | `Recognize` instr/B | Values built | (typed − `Recognize`) per value |
|:--|--:|--:|--:|--:|--:|
| JSON | 262,220 | 344 | 189 | about 45,600 | about 890 |
| CSV | 211,425 | 270 | 99 | about 32,600 | about 1,110 |

The value counts are estimates from the allocation profile (JSON: 27.4k string nodes, 13.6k members and 4.6k
containers). A hand-lowered JSON parser returns `reflect.DeepEqual` values and the same compute units on every accepted
input. It spends 44 instructions per byte for the whole parse, or 253 per value
([record 092](092-two-tier-generated-go-parsers.md#where-the-instructions-go)). `encoding/csv` spends about 380 per
field for its whole parse.

In CPU profiles of the same probe, 30% (JSON), 36% (XML) and 36% (CSV) of the typed samples have one of these on the
stack: `NewMatchOrdinary`, `ScopeValue`, `TConvertResultOwned`, `tmk_*`, `tv*`, `tl*`, `publish`, `UseCtx`, `Finish`,
`ActionPushItems`, `Kids`, `tvalItems` and the arena. This is the largest single cause of the typed gap against the
standard library on three of the five typed rows of the board of 2026-12-09:

- JSON 1.22×, XML 1.19× and CSV 3.31× the standard library's time;
- the targets are under 1.0× for JSON and XML and at most 2.0× for CSV.

Without this cause CSV cannot reach its row.

### What the Typed Table Does per Value

The generated JSON parser of `internal/bench/parsers/json` (base `8c25111a5`) does the following.

| Step | Today | Work that the result does not need |
|:--|:--|:--|
| A rule returns | `(any, bool)` | Interface words; no register of the value's type |
| A string node (`chars`, `number`) | A match cell from the scratch arena (`NewMatchOrdinary`), `TFreshNode`, `ScopeValue` with a shaper, `TSetFresh`, `TConvertResultOwned`; later `tv4` tests the node-type index and `TMatchAs` copies the node into result storage ([record 090](090-scratch-match-cells.md)) | The cell, the copy, the shaper, the freshness state, the index test |
| A repetition | `PushKid(any)`, then `NewNodeOrdinary("list", …)` makes a `TSeq` | The `TSeq` and the `[]any` |
| `concat(list($first), map($rest, (r) => r.$m))` | `ActionPush`, `UnitsOfItems`, `ActionPushItems` push the items on the kid stack again, and `ActionHullLogical` makes a second `TSeq` with the hull of the ranges | A second gather, a second node, a hull that no reader reads |
| `Object{Members: concat($ms)}` | `ActionPushItems` gathers a third time, and `tmk_Object_e1` converts each element with `rt.TAs` | Two of three gathers, a type assertion per element |
| `Member{Key: $k, Value: $v}` | `tmk_Member` converts `$k` through `tv4` and `$v` through `tv0`, a type switch and a second switch on the node-type index | Both switches |
| An action | `UseCtx(TActCtx{…})`, `p.Where = …`, the body, `c.Finish(v)` | The context, and the finish that clears freshness of values that the action built itself |
| A memo entry | `tmemoEntry.val any` | Nothing: for a struct it already holds the published value |

The matching skeleton is shared with `Recognize` and is not the subject of this record: terminals, guards, units of
terminals and calls, expectations, the first-call record and nesting.

### What the Static Types Allow

The checker gives every rule, capture and action expression a type (Type Soundness), and the typed API proof gives each
type one Go row. A typed table exists only for an entry rule "whose every value has a Go type of its own" (setting
`typed-direct-rules`, mechanism A060). So the Go type of nearly every register is known before the parser runs.

A static count of the generated typed tables at base `8c25111a5` gives these forms. The bench parsers are generated at
the base. The alpha-parsers are pinned at `721804f`, protocol 53, so their counts are of shape only.

| Grammar | Flat typed functions | Framed bodies (leaders, recovery) | Operators Rule lines | Struct fields of Go type `any` |
|:--|--:|--:|--:|--:|
| JSON, CSV, XML (bench) | 26, 6, 117 | 0 | 0 | 0 |
| calculator, left-recursive calculator, minilang (bench) | 4, 19, 49 | 1, 2, 2 | 7, 0, 17 | 0 |
| cel, cue, duckdb, golang (alpha) | 80, 406, 1,718, 546 | 2, 1, 7, 4 | 12, 17, 64, 29 | 0 |
| python, typescript, yaml (alpha) | 585, 874, 249 | 3, 6, 0 | 21, 55, 0 | 0 |

Flat functions are 93 to 96% of the typed functions of the large grammars (cue, duckdb, golang, python, typescript),
85 to 100% of the others, 72% of minilang's, and 4 of 12 of the Operators Rule calculator's. The framed bodies and the
Operators Rule lines run under frames that the library owns, and they are the static boundary of this record's first
stages. So the first stages reach JSON, CSV, XML and most rules of the language grammars. They reach little of the
Operators Rule calculator, whose values are built by its lines (stage 6).

## Goals

- **Values without a dynamic protocol** on every register of the typed table whose Go type is not `any` and that no
  library-owned frame holds:
  - no match cell;
  - no `any` on the way up;
  - no kid stack of `any`;
  - no converter that tests a type at run time;
  - no evaluation context.
- **Identical observable behavior**, at every setting and in both position units:
  - values, by typed equality;
  - syntax errors, expectations and messages;
  - compute units, both the total and every limit decision;
  - nesting and context decisions.

  This holds for every entry point that runs the typed table (`ParseValue`, `ParseValueReader`, `ParseValueReaderAt`,
  `ParseRuleValue`), with and without limit controls and with `spanless-values`.
- **Units exact.** Every event of [Compute Units](../../../spec/runtime/parsing.md#compute-units) is counted where it
  happens today, in the same amount, with the same checks. This follows the record 080 invariants and the rule that
  units are identical on every backend.
- **One representation for both Go tiers.** The exact tier and the fast tier print one lowered module.
- **Acceptance.**
  - At most 150 instructions per value built on JSON and CSV, in code points, with limit controls, in the exact tier,
    measured as in [Performance](#performance-and-results) on top of record 100 part 1.
  - Before that part lands: at most 300 per value, and the figure with positions as they are is reported.
  - No typed parse of the corpus retires more instructions with the setting on than off.

## Non-Goals

- **Typed Documents.** Record 082 (Decision 3) makes `Document.ParseValue` a view over the Node result and removes the
  typed memo and typed runs of Documents. See [Open Question 2](#limitations-and-open-questions) for the time until
  then.
- **Typed streams.** `ParseStreamValue` converts each committed Node element (`RunParseStreamWithBudget`). It runs no
  typed table and is unchanged.
- **TypeScript.** It has no typed table: its typed API converts the Node result. The same lowering for TypeScript is a
  later record.
- **The matching skeleton.** Failure tracking, dispatch, scan loops and memo-door elision belong to records 092, 095,
  098 and 099.
- **Retention.** Truncating result storage on backtracking, with the marks and pins of the typed-values memo, changes
  what a result keeps and not the work per value. It is a later amendment with a storage control
  ([Implementation Sequence](#implementation-sequence)).
- **Library-owned frames.** Typed locals inside left-recursion growth, recovery frames and the Operators Rule
  interpreter come with the records that print those constructs (098 F2, and the record that prints each
  Operators Rule as functions of its own). Until then their values cross a static boundary.

## Design

### Place in the Pipeline

The pipeline of a Go target (`internal/driver/generate/testdata/pipeline-go.txt`) runs on each table, the typed table
included:

1. `go-tables` and the Core passes;
2. the Action segment (`actionlower`, `field-compare`, `go-struct-call`, `go-list-fields`, `go-in-place`,
   `action-finish`);
3. `dispatch` and `plan`;
4. for each planned table: `flowlower`, the Flow passes, `execlower`, `trivia-skips` and the Exec passes, then the slot
   `target-passes`, which is empty for Go;
5. `print-go`.

`typed-lowering` is an Exec pass in `target-passes`. It runs on the typed table only: its feature is `TypedFeature`,
which the Action passes of the typed table already use. Its unit is the table's Exec-stage module together with the
table's Action module, since the printer evaluates each rule's action in place and the action is where most values are
built.

This placement was checked against the code at the base:

- **Both Go tiers read this module.** The fast tier's printer of record 092's first stage prints "from the
  same lowered recognizer table as the exact tier's … with another Target". A representation fixed at the Exec stage is
  therefore printed by both tiers. A representation chosen in a printer would have to be chosen twice.
- **No Flow-stage reader needs typed values.**
  - The bytecode VM runs the Flow stage of the Node table.
  - TypeScript has no typed table (`ts-printable`).
  - The Flow passes (dispatch, match form, inlining, class runs, canonicalization) read no value beyond liveness.

  Typing the registers at the Flow stage would make the Flow dialect and verifier carry a distinction that no Flow
  consumer reads.
- **The printers do not transform.** [Code Generation for Host Languages](../host-code-generation.md) keeps
  transformations out of the printer. The choice of representation is a transformation with an obligation, so it is a
  pass with a verifier.
- **Each Exec value operation is static per rule.** The dynamic operations of a rule end take the rule's shaper,
  result type and node type as immediates (`ScopeValue(sh31, …)`, `TConvertResultOwned(trules[8], …)`). The pass can
  read what they do from the rule's facts without running them.

### Value Types in Exec IR

Code IR has scalar types and opaque handles. Today every value of the typed table is the handle `value` of the
component `host`: "a node or a typed value".

- **Value types.** The lowering adds a type kind for the **static value types** of the table. A register of such a type
  holds the Go row of one language type: struct, named node type, `node[T]`, tuple, list, join interface, `int`,
  `string`, `bool`, or an optional of one of them. The type indexes a type table that the typed table's module carries
  as an attribute. The plan builds that table from the checked program, as the types package is built today, so the
  Go names printed for a type and the names in the types file come from one source.
- **Value operations.** A component `tval` holds the operations on typed registers. Each has a typing rule that the
  verifier checks against the type table.

| Operation | Meaning |
|:--|:--|
| `tval.new` | A struct, named node or `node[T]` value in result storage, with its fields zero |
| `tval.set`, `tval.field` | A field store and a field read, by static field index |
| `tval.span` | The range of a value from two offsets, through the position conversion of the parse |
| `tval.str` | The string node of a range: offsets, text and node type in one value |
| `tval.push`, `tval.mark`, `tval.cut`, `tval.take` | The typed scratch stack of an element type: push, its length, truncation to a length, and an exact-size list of the elements above a length in result storage |
| `tval.len`, `tval.at` | Length and element of a list |
| `tval.up`, `tval.as` | A member of a join to the join (static), and a join to a member: an assertion, with the failure of a cast, or the `nil` that an error value becomes where a struct type is expected |
| `tval.box`, `tval.unbox` | The static boundary to and from `value`: the dynamic form that the library holds |
| `tval.text` | The input between two offsets |

- **Postcondition.** After the pass, no dynamic value operation takes or yields a typed register, and a typed register
  meets a `value` only through `tval.box` and `tval.unbox`. The Exec verifier checks it, and an error names the pass.
- **Compositions.** The compositions of action expressions (`binary`, `unary`, `equal`, `index`, `logic`, `length`,
  `text`, …) keep their semantics. The pass selects the operation that each applies by the static types, as the
  compositions select it by the value kind at run time.

### Representation Selection

For each register the pass picks the cheapest Go form that serves every reader of the register. The selection is total,
and its fallback is the Go row of the static type.

| Register | Readers | Representation |
|:--|:--|:--|
| A capture of a terminal, a class or an `#atomic` rule of string node type that no missing token can replace | `text`, `len`, a comparison, or a node field | Two offsets. The node is built by `tval.str` where a reader needs a node, once per register |
| The value of a rule without a declared type whose value is a list, when the rule is not memoized and no library frame holds the value | Only `concat`, `map` or `filter` reading elements, in the calling rule | A range of the scratch stack of the element type: its start and its length at the callee's return. No list is made. Ranges read out of order or interleaved with other pushes are gathered by copying |
| The same | `.Start`, `.End`, `text` of the node, or a store into a field of node type | The `*TNode[[]E]` (or the slice and two offsets when only the range is read) |
| An optional of pointer or interface type | Any | The pointer, `nil` when absent |
| An optional scalar | Read as a value | The scalar and a `bool`; a `*int` only where it is stored |
| A tuple | Element reads | Its elements in separate registers until something stores the tuple |
| A value whose Go row is `any` | Any | `value`: an island in the dynamic form |
| Anything else | Any | The Go row of its static type |

A capture that can be a `*Missing` has a join type, so it is never the two offsets. An insertion at that site makes the
`*Missing` through the library operation of today.

### What the Generator Emits per Rule

The printer prints the lowered module as it is. In the exact tier a flat rule prints as today's pair of the wrapper (unit
of the call, check, memo door, position restore) and the body, with these differences:

- **Signature.** The body and the wrapper return `(R, bool)`, where R is the representation of the rule's value register.
  A value-free twin is unchanged.
- **Rule end.** The value of the rule is built in its published form in the body's epilogue, after the last terminal or
  call that can fail:
  - a rule with an action ends with the action's lowered code;
  - a rule whose value is a capture or a single element returns that register;
  - a rule of a named node type over a terminal builds that node with `tval.str` and the node type, instead of
    converting a string node in place.

  `ScopeValue`, `TFreshNode`, `TSetFresh`, `TConvertResultOwned` and `c.Finish` do not appear. Their decisions are
  constants of the rule, which the pass evaluates statically (see [Open Question 3](#limitations-and-open-questions) on
  sharing this with record 101).
- **Failure.** It returns the zero R and `false`, and cuts each scratch stack that the rule pushed to its entry mark.
- **The memo door.** The library's door keeps the memo and its policy. The typed value crosses it at the boundary:
  - a store boxes the register with `tval.box`, and a hit unboxes it;
  - for a pointer or interface representation the box is the interface word, with no allocation, and the unbox is an
    assertion on the hit path only;
  - a non-pointer representation (a slice, an offset pair, a scalar, a tuple) of a memoized rule is stored in a per-rule
    side slab of the generated parser, and the entry holds a pointer to the slot. A value is immutable after its rule
    ends, so a hit never copies.
- **Framed bodies and Operators Rule lines.** They are lowered inside. A value that enters or leaves the library's frame
  crosses with `tval.box` or `tval.unbox`: the result, a capture slot, `$lhs` and `$rhs`, a seed, an attempt.
- **Entry points.** `ParseValue` returns the start rule's register through the static conversion of its type. For a
  join it is `tval.up`, so `tv0` disappears. The conversion functions of the types package remain only for islands and
  boundaries.

An excerpt of the lowered JSON parser, as a proposal of the printed form in the exact tier (limit controls, code
points):

```go
func i4(p *rt.TParser) (*types.Member, bool) { // rule member
	var start int
	var k *types.String
	var v types.Value
	var m *types.Member
	var ok bool
	start = p.Pos
	p.Enter()
	if k, ok = u7(p); !ok {
		goto fail
	}
	// ws ":" ws as today
	if v, ok = u1(p); !ok {
		goto fail
	}
	m = rt.Alloc(&p.Out.tMember)
	m.Key, m.Value = k, v
	m.Span = p.Span(start, p.Pos)
	p.Depth--
	return m, true
fail:
	p.Depth--
	return nil, false
}

func i3(p *rt.TParser) (int, bool) { // rule members: its value is p.Out.sMember[mark:] at the return
	var mark, n int
	var first *types.Member
	var ok bool
	mark = len(p.Out.sMember)
	if first, ok = u4(p); !ok {
		goto fail
	}
	p.Out.sMember = append(p.Out.sMember, first)
	// the loop of (-ws -"," -ws m:member)*: each m appended to p.Out.sMember, restores as today
	n = len(p.Out.sMember) - mark
	p.UnitsSized(1)           // list($first) builds 1 element
	p.UnitsSized(2 * (n - 1)) // map visits and builds n-1 elements
	p.UnitsSized(n)           // concat builds n elements
	return mark, true
fail:
	p.Out.sMember = p.Out.sMember[:mark]
	return 0, false
}
```

`members` is not memoized and is read only by `concat($ms)` in `object`, so its representation is a range of the scratch stack. `object`
then takes them with `tval.take` into exact-size storage of `[]*types.Member`, and the stack is cut back. The three
`UnitsSized` lines are the event counts of the language. They are not counts of the work the code does: the lowered
code builds no list for `list($first)` and none for `map`, yet counts what the evaluation builds. Whether the printer
merges them into one call within the rules of [Units](#compute-units-and-checks) is a printing choice.

### What the Generator Emits per Action Form

Each form of [Actions](../../../spec/language/actions.md) lowers to Go over typed registers. The units of each form are
the events of the language, added where the action performs them, as today.

| Form | Lowered | Units |
|:--|:--|:--|
| `$x`, a variable | The register | None |
| `T{F: e, …}` | `tval.new`, one `tval.set` per field, `tval.span` from the range of [Value and Range Details](../../../spec/language/actions.md#value-and-range-details): the rule body's range for a whole-rule result, otherwise the hull of the node fields' ranges or the build range | None for the struct |
| A named node or `node[T]` value | `tval.new` with the node type, `Value` and the range | As for its parts |
| `[]T{…}`, `list(…)` | Push on the scratch stack of the element type; `tval.take` where a reader needs the list | 1 per element |
| `concat(a, …)` | The arguments' elements gathered on one scratch stack; a lone list that only `concat` reads is that list (lists are immutable) | 1 per element of the result, also when no element is copied |
| `map(xs, (r) => e)` | A loop over the elements with `e` inline. A projection `r.$m` of a projected repetition reads the capture of the element | 1 per element visited, plus what `e` builds |
| `filter`, `foldl`, `foldr` | Loops with the lambda inline | 1 per element visited, plus what the lambda builds |
| `len(x)` | `len` of the string or the list | The bytes of a string; 0 for a node or a list |
| `text($x)` | `tval.text` of the offsets | None outside a stream |
| `x.F` | `tval.field`. A read of an unset struct field whose result a reader uses as a value with a range makes that value where it is read, with the build range | None |
| Casts | `tval.as`, with the run-time error of [Casts](../../../spec/language/actions.md#casts) on the error path | None |
| Arithmetic, logic, comparisons | Go operators, with the checks of [Types and Errors](../../../spec/language/actions.md#types-and-errors) printed on the error path | A string comparison counts the bytes of the shorter operand |
| String concatenation | Go concatenation | 1 per byte built |
| Predicates and bindings in a flat rule | In place over the same registers; captures as offsets, as in record 098 | As above |
| A run-time error | `p.Where` set to the constant rule name on the error path only, and the error raised with the rule body's start | As today |

Under `spanless-values` the `tval.span` operations do not exist. A range is kept as two offsets only where an action
reads `.Start`, `.End` or `text`. This follows the decision on spanless values: output without ranges, and ranges kept
internally only where they are read.

### How Values Flow Without Cells

- **Terminals.** A terminal advances the position, and the captures of its rule hold the offsets. Nothing is built
  until a reader needs it. A string node is built once, in result storage, by the rule end or the action that reads it,
  after the rule can no longer fail. Neither a cell nor a copy exists. Record 090's publication copy remains only for
  island and boundary values.
- **Rule results** are returned in registers of their representation. A memo entry holds the boxed published value.
- **Lists.** Elements are pushed on the generated parser's scratch stack of their Go type. Nested lists of one type
  interleave on it, and a length is a mark. A list is made only where a reader needs it, by one copy into exact-size
  storage from the slab of its element type (A260). A failed alternative, a repetition's failed iteration and a failed
  rule cut the stacks they pushed back to their marks. The pass knows statically which stacks a construct can push, and
  saves only those marks.
- **Result storage.** The slabs, chunk growth and bootstrap of A250, A260, A070 and A280 stay as they are. The scratch
  stacks are working stacks, kept by the pooled parser and counted by capacity.
- **Islands and boundaries.** At `tval.box` a pointer or interface is stored as it is. At `tval.unbox` the library's
  conversion (`TPubIn` and the `tv*` of today) runs, and only there.

### Positions

`tval.span` and `tval.str` convert their offsets through the parse's position conversion:

- **Exact tier.** The constant-time index of record 100 part 1.
- **Fast tier.** `pos − adj` on its locals ([record 092](092-two-tier-generated-go-parsers.md#what-the-fast-tier-reproduces)).

A typed value converts its range once, when its rule builds it in its published form. This is exactly the
"offsets until publication" of record 100 part 2: typed lowering realizes it for typed values by construction. Part 2
is then needed only for Node trees and Documents.

### What Stays Identical

#### Compute Units and Checks

The value work of the typed table counts only these events:

- elements and bytes that an action, a predicate or a binding builds;
- string comparisons;
- `len` of a string;
- the visits of `map`, `filter`, `foldl` and `foldr`.

Each is a function of lengths that the lowered code holds. The pass adds the same amount at the same point of the
action as today's helper does (`UnitsSized`, `UnitsOfItems`, the units of `hull` and `push`). The rules are these:

- Each sized event keeps its check right after it, so the overshoot of a check and `Used` at a `LimitCompute` stop are
  those of today.
- The values that the parse builds rather than an action, and the conversion to typed values, count nothing today and
  nothing after.
- A `concat` that the lowering fuses, or a list that it does not make, still counts the elements that the evaluation
  builds.

The events of terminals, calls, keys, recovery and missing tokens are made by operations that the pass does not touch.
The total is therefore the same for every grammar, option set and input, and every limit decision with it.

#### Memoization, Left Recursion and Operators Rules

The memo answers the same calls with the same store policy. Only the form of the value in an entry changes, and an
entry's value is immutable either way, so sharing is not observable ([Memoization](../../../spec/runtime/parsing.md#memoization)).
Seeds, growth steps, carried attempts and Operators Rule attempts are entries of the library's frames. Their values
cross the boundary boxed as they are, and the library's control of growths, carries and attempts runs unchanged on
them, so its decisions do not depend on the form that the generated code gives a value.

#### Recovery and Missing Tokens

`*Error` and `*Missing` values are made by the library operations of today. They are published values and members of
every join interface, so a register of a join type holds them directly. Recovered-error entries, the replay of
insertions and their units are control records and are unchanged. A rule that recovers is a framed body, and its
value crosses the boundary.

#### Errors, Expectations, Depth, Context

These are made by terminals, calls and checks, which the pass does not touch.

- `p.Where` is read only by a run-time error of an action, a predicate or a binding. The lowered code sets it on that
  path to the same constant.
- The final conversion's interruption checks (`tslabs.spend`) remain where a conversion remains: at an island or a
  boundary.

#### The Typed Direct Route Proof

[Typed Direct Route](../../../spec/proofs/typed-direct.md) proves that the direct route returns the conversion of the
rule's value. It does so from nine properties of the parser. Two of them change form:

- **(D2) Working values.** Under the lowering, a register of static type T holds $\mathrm{pub}_T(w)$ of the working
  value w that the proof names, instead of w. The exceptions are a cell, held as its two offsets and its node type until
  it is published, and a sequence under construction, held as a range of a scratch stack. Type Soundness gives
  $w : T$ for the register's static type, so $\mathrm{pub}_T(w)$ is defined, and the register's Go form is that value.
  (D3) then becomes the identity on every register except islands, and the conversions at `tval.unbox` and the
  `ParseValue` entry are the (D3) of the boundary.
- **(D8) Scratch.** It gains the typed scratch stacks, which a mark restores as it restores the kid stack today.

(D1), (D4) to (D7) and (D9) keep their statements. The proof is amended with stage 1, before the setting leaves the
experiment state.

#### Reader Inputs

`ParseValueReader` and `ParseValueReaderAt` run the same typed table over a reader source. They are covered without a
change of their own.

#### Memory

The count follows the storage taken into use:

- match cells, the `matches` arena, the kid stack and the `TSeq` storage of the typed table disappear on lowered paths;
- the scratch stacks are counted by capacity;
- the memo side slabs are counted as typed values.

Counts depend on the generated artifact, as the specification already allows. They are expected to go down, since a
cell (40 bytes per terminal) and the kid stack's interface words are larger than what replaces them. Each stage
reports the counts on the witnesses. The fast tier runs only with `Memory` unlimited.

### Relation to Other Records

- **[Record 090](090-scratch-match-cells.md).** Its cells and the publication copy become the island case.
- **[Record 091](091-node-value-representation.md).** It is about Node values; typed values are plain Go data. No
  interaction except the library protocol number.
- **[Record 092](092-two-tier-generated-go-parsers.md).** Its step 4, typed `ParseValue` in the fast tier, becomes:
  print the lowered typed table with the fast-tier target. The fast tier's subset grows by the `tval` operations, which
  read no diagnostic state. Its open point "typed adapters" is answered by the boundary operations.
- **Record 098.**
  - Predicates in place use the offset captures of this record.
  - F2 (growth as a loop) for a typed leader needs a typed local for the seed, which this record provides. F2 is the
    only path for the left-recursion typed row.
- **Record 100.** Part 1 is the conversion that `tval.span` calls in the exact tier. Part 2 is
  realized for typed values by this record.
- **Record 101 (per-rule printed node constructors).** It decomposes the end of a rule into what the rule needs for
  Node `Parse`, with `rule-ends`. Its `direct-lists` analysis decides where the elements of a repetition stay on the
  working stack until an action takes them. Record 101 leaves typed Go unchanged.
  - Typed lowering needs the same two facts: the static decisions of a rule end, and which repetitions only a `concat`
    reads. Each fact should have one source ([Open Question 3](#limitations-and-open-questions)).
- **Mechanisms A060, A320 and A350, and the passes `go-struct-call`, `go-list-fields` and `field-compare`.** These are
  partial lowerings of the dynamic model: typed constructors, converted list fields, unboxed field comparisons.
  - On lowered paths they find nothing to do. They keep their meaning in the off form of the setting and at islands.
  - After the setting is adopted, record 080's rules decide whether they are retired. Their registry entries then
    become former mechanisms.

### The Control

A setting under [record 080](080-optimization-management.md), as the owner decided (see [Decisions](#decisions)).

| Field | Value |
|:--|:--|
| Setting | `typed-lowering`, kind `exec pass` |
| Mechanism | A new mechanism of the A series, "Typed Value Registers", page and log with the first stage |
| Default | Off while the stages land |
| Lifecycle state | Experiment, with its parity tests, until a window measures it |
| Expected values | On in `speed`, `memory` and `size` (expectation: the converters and the context go away; the window decides) |
| Objective | Speed and bytes of typed parses |
| Axes | Instructions retired, instructions per value, time, allocations, bytes allocated, `Memory`, generated code size, compile time |
| Backends | Typed Go: both tiers |
| Witnesses | The corpus grammars with a typed table; JSON, CSV, XML, the calculators and minilang above all |
| Acts with | `typed-direct-rules`: without a typed table there is nothing to lower. `spanless-values`: no `tval.span`. `go-fast-tier`: prints the same module |
| Off form | Every register of the typed table keeps `value`, as today. This form is maintained anyway for islands, boundaries and Documents, so the setting costs no second implementation |

### Compatibility and Backend Support

- **Callers.** No API, value, error or unit changes. `Memory` counts change with the storage, as [Memory](#memory) says.
- **Library.** The Go library gains the typed scratch-stack helpers that the printed code calls and the position
  conversion of a range for typed values. The protocol number
  changes once for each landing that changes the library. The repository's generated parsers, the embedded library
  copy, and the alpha-parsers and bench repositories are regenerated.
- **Generated code.** Each rule body is specialized to its types, actions are printed inline, and the `tmk_*`, `tl*`
  and `tv*` converters remain only where islands and boundaries call them. The window measures the net size.
- **Closure engine, VMs, TypeScript, Node `Parse`, `Recognize`.** Unchanged.
- **Documents.** The typed table of a grammar generated with typed Documents follows
  [Open Question 2](#limitations-and-open-questions).
- **Docs.** These change with the code:
  - [Intermediate Representations](../intermediate-representations.md): value types and the `tval` component;
  - [The Pass Pipeline](../pass-pipeline.md): the pass on the typed table;
  - [Typed Go Printing](../implementation/typed-go-printing.md): registers, boundaries, scratch stacks;
  - [Typed Direct Route](../../../spec/proofs/typed-direct.md): (D2), (D3) and (D8) as above;
  - `spec/exec-ir/` ([Values](../../../spec/exec-ir/values.md) and [Operations](../../../spec/exec-ir/operations.md)):
    the typed operations and their typing rules;
  - the mechanism page and its logs.

  [Generated Parsers](../../../spec/runtime/generated-parsers.md) needs no change: "A generator MAY build typed values
  directly … the result is the same either way" already covers it.

### Implementation Sequence

Each stage is a landing of its own. It keeps equal values, errors and units, and it is measured by instructions per
value (shared job, no window) and in the window that follows its train.

0. **Census and probe.**
   - The probe of [Performance](#performance-and-results) in the repository, with the values-built count.
   - The static census above extended to the register level: the share of value registers per representation, and
     of boundary crossings per parse on the witnesses.
1. **Typed registers.**
   - Value types and the `tval` component in Exec IR, with the verifier.
   - The pass `typed-lowering` on flat functions: typed signatures, static conversions, constructors with typed
     arguments, actions inline without a context.
   - The memo door with boxing, and boundaries at framed bodies and Operators Rule lines.
   - The amendment of the typed direct route proof.

   This removes `any` returns, `tv*`, `tl*`, `TAs`, `UseCtx` and `Finish` on lowered paths. Acceptance:
   - equal values and units on the corpus and the fuzzers;
   - no witness slower in instructions.
2. **Lists.** Typed scratch stacks for repetitions and for the list built-ins, `tval.take` into exact storage, and
   closed-form units. This removes the kid stack, `TSeq` and the triple gather. Acceptance: at most 300 instructions
   per value on JSON and CSV.
3. **Build at success.** Offset captures, `tval.str`, and named node types built directly. This removes match cells,
   shapers, freshness and the publication copy on lowered paths. Acceptance: at most 150 instructions per value on
   JSON and CSV on top of record 100 part 1.
4. **Fast tier.** Record 092 step 4 prints the lowered module with the fast-tier target. That record's amendment owns
   it.
5. **Retention**, an amendment of this record: marks and pins of result storage, with a storage control.
6. **Framed bodies and Operators Rules.** Typed locals across the frames, with 098 F2 and the printed Operators Rule.

## Alternatives Considered

- **Type the registers in `flowlower` (Flow stage).**
  - It would make the Flow dialect, the Flow verifier and every Flow pass carry value types that no Flow consumer
    reads. The VM runs the Node table, and TypeScript has no typed table.
  - The selection still needs the readers of each register, which are known only once the module is complete.
  - Rejected.
- **Choose the representation in the printer.**
  - The printers do not transform, and the fast tier would have to repeat the choice.
  - Without a verifier, a wrong choice is found only by a differential test.
  - Rejected.
- **Typed values only in the fast tier (record 092 step 4 as first written).**
  - The fast tier bails out on any failure, recovery, invalid UTF-8 or deep nesting, and does not run under a finite
    `Memory`, with expectations or with observation. Those parses would keep the whole dynamic cost.
  - The representation would exist only in one printer.
  - Rejected. Both tiers print one module.
- **Generic library functions over `T`.** Go instantiates by GC shape, so pointer types share one instantiation with a
  dictionary. Field stores and constructors cannot be specialized by type, and the value model stays dynamic inside the
  library. Rejected.
- **Keep `any` and only remove the cells (record 090 continued).** It leaves the interface words, the type switches of
  `tv*`, the context and the triple gather, which are most of the profiled share. Rejected as the end state. It is the
  island form.
- **Lists by `append` into the result slice.** It reallocates, leaves the old arrays as garbage or dead slab storage,
  and gives results spare capacity. The scratch stack costs one `memmove` of the pointers. Rejected.

## Testing

- **Parity by setting.** Every corpus grammar with a typed table is generated with `typed-lowering` on and off,
  and the results are compared:
  - outcomes, errors with positions, lines and messages, and expectations;
  - unit totals with `WithComputeReport`;
  - typed values by typed equality;
  - in both position units, with and without limit controls, with `spanless-values`, and with both library modes.

  At a `LimitCompute` stop the decision and `Used` are both compared, since the checks do not move.
- **Against the conversion route.** `typed-direct-rules` off converts the Node result of the same grammar. The lowered
  typed result must equal it. This is an oracle that does not share the typed library.
- **Against the reference evaluator of actions.** The action seeds (`action_seeds_test`, the action differential) run
  with the setting on, so that a lowered form differs from the reference evaluator of action expressions and not only
  from a backend that shares its lowering.
- **Boundaries.**
  - A left-recursive grammar, a recovering rule, an Operators Rule with actions over `$lhs` and `$rhs`, and a predicate
    through the library's evaluator.
  - A join that holds `*Error` and `*Missing`, and `#missing` at a captured terminal.
  - A memoized rule of each non-pointer representation: a list, a scalar, a tuple, an offset pair.
- **Ranges.** Every row of [Value and Range Details](../../../spec/language/actions.md#value-and-range-details): a
  struct returned directly, a nested constructor with and without node fields, `map` elements with and without ranges,
  an unset field read as a value, and multi-byte input before each range.
- **Backtracking.** Failure of an alternative, an iteration and a rule after pushes on one scratch stack, with nested
  lists of one element type. The next list must not see stale elements.
- **Limits.**
  - `Compute` equal to the total and one less, on an action that builds a list longer than 4,096 elements.
  - A context canceled before the call and after 256 units.
  - Depth at the peak and one above.
- **Fuzzing.** The generated-parser fuzzers and the edit fuzzer's typed checks, with the setting on, in the long tier.
- **Mutants.** A test hook turns off each part of the lowering as the fast tier's tests do (`fastLowerings`). The parity
  tests must kill every mutant:
  1. the units of `map` visits left out;
  2. `concat` of one fused list counting 0 instead of its length;
  3. an offset capture built with the rule's end instead of the capture's end;
  4. a whole-rule struct given the hull of its fields instead of the rule body's range;
  5. a scratch stack not cut at a failed iteration;
  6. a scratch stack not cut at a failed alternative inside a repetition of the same element type;
  7. a memo hit returning the zero value of a non-pointer representation;
  8. a memo side slot overwritten by a later store of the same rule;
  9. `tval.as` of a join holding `*Error` returning it as a non-nil member;
  10. an island read without the boundary conversion;
  11. a string comparison counted by the longer operand;
  12. the check after a sized event left out (killed by the `Compute` boundary case and the context case).

## Performance and Results

No timing exists. The method and the expected figures follow.

**Instructions per value.**

- Generate the witness from one commit twice, `typed-lowering` on and off, with `-types -recognize`, limit controls,
  the default code-point unit, and `-lib import`.
- For each artifact, count the instructions retired by a process that parses the benchmark input N = 20 times and by
  one that parses it 0 times, with `GOGC=off` and `GOMAXPROCS=1`, twice. Use `/usr/bin/time -l` on macOS, and
  `perf stat -e instructions:u` on Linux. The two runs must agree within 0.5%.
- Do this for `ParseValue` (I_typed) and for `Recognize` of the same artifact (I_rec).
- **Values built** V is the number of distinct struct and node objects that the returned result reaches: pointers to a
  grammar struct type, a named node type, `TNode`, `*Error` or `*Missing`, deduplicated by address. A reflective walk
  of the result counts it. Lists are not counted: each belongs to the struct or node field that holds it.
- Instructions per value = (I_typed − I_rec) / (20 · V).

The count is deterministic and needs no window. The command `bench/value-instructions` takes it
([Instructions per Value](../../performance.md#instructions-per-value)), as a shared queue job:

- workloads: JSON, CSV, XML, the calculator, the left-recursive calculator and minilang;
- modes: on and off (`-compare typed-lowering`), code points and bytes, with and without the limit controls.

The numerator also holds what the typed table does beyond values that `Recognize` does not do: value-carrying wrappers,
and memo doors of rules that the recognizer twins differently. The probe therefore also reports I_typed − I_rec for the
grammar's `-no-limits` artifact and the raw instr/B, so that a change outside the value path is visible.

**Expected figures.** These are estimates from the profile shares and the hand-lowered parser, not measurements.

| Workload | Today | After stages 1–3, positions as today | With record 100 part 1 | Hand-lowered whole parse |
|:--|--:|--:|--:|--:|
| JSON per value | about 890 | about 250 to 300 | 80 to 150 | 253 |
| CSV per value | about 1,110 | about 250 to 300 | 80 to 150 | unmeasured |
| JSON typed instr/B | 344 | about 240 | about 205 to 215 | 44 |
| CSV typed instr/B | 270 | about 140 | about 115 to 125 | unmeasured |

The floor per value is set by what the result needs:

- a bump allocation;
- three to five stores;
- two position conversions, about 20 instructions with record 100 part 1 and none in bytes;
- for a list element, one push, one copy and its share of a units call.

That sums to 30 to 60 instructions. The rest of the 80 to 150 is the typed table's wrappers and doors, which the fast
tier then removes.

Against the board's rows, with the board's ratio of wall time to instructions of 2026-12-09 kept (an estimate, to be replaced
by the window):

- JSON typed reaches about 0.6× `encoding/json`;
- CSV typed reaches about 1.5× `encoding/csv`, inside the 2.0× target, which nothing else in flight reaches.

**Window.** Typed `ParseValue` on the witnesses, on and off, with the board's method, in the window of the train that
carries stage 3. The window's log sets the lifecycle state and the profile values.

## Decisions

1. **A control, not an implementation design.** Typed lowering is the setting `typed-lowering`, kind `exec pass`, as
   in [The Control](#the-control), in the experiment state until a window measures it. Record 080, as amended on
   2026-12-04, makes a representation of data an implementation design with no control when keeping the old form
   would mean a second implementation kept only for comparison. That reason does not hold here: the off form is the
   dynamic form that the typed table keeps anyway for islands, boundaries and, until record 082 Decision 3 lands,
   Documents, and it is the oracle of the parity tests at no extra maintenance. Rejected: an implementation design
   with no control. If the dynamic form ever exists only for islands, the setting can be retired then under record
   080.

## Limitations and Open Questions

The numbering continues from the decided questions.

2. **Grammars generated with typed Documents.** A typed Document runs the same typed table, and its memo, runs and
   moves (`typed_document_move.go`) work on the dynamic forms (`TMatch`, `TSeq`).
   - **(a)** Lower the Document specialization too, with generated movers of published values. The movers would be
     removed when record 082 Decision 3 lands.
   - **(b)** The generator keeps `typed-lowering` off for a grammar generated with typed Documents, and says why, until
     record 082 Decision 3 (typed Documents as views over the Node result) lands. That decision removes the typed
     Document memo, and with it the case.
   - **(c)** Print two typed tables for such grammars, the lowered one for ordinary entry points and today's for the
     Document.
   - **Recommendation: (b).** Its end state is the ideal one, it writes no code that record 082 deletes, and it doubles
     no code. Its cost is that grammars with typed Documents (minilang's Document variant among the witnesses) wait
     for record 082 to get the gain.
3. **One source for rule-end decisions and list fusion, shared with record 101.**
   - **(a)** Typed lowering reads the rule's facts and the Core facts of fusion itself, now.
   - **(b)** A rule-end analysis over Core facts (finish kind, action, shape, node type, splice) and the `direct-lists`
     analysis of record 101 are one analysis each, defined by whichever record lands first and consumed by both.
   - **(c)** Typed lowering waits for record 101's Flow operations.
   - **Recommendation: (b).** It costs nothing in schedule over (a) and avoids two implementations of "what a rule end
     decides", which would have to agree forever. (c) puts the typed critical path behind a record that does not need
     it.
4. **Acceptance thresholds.** At most 150 instructions per value on JSON and CSV with record 100 part 1, at most 300
   before it, and no witness slower in instructions at any stage.
   - Alternatives: a time-based acceptance in the window only, or per-stage thresholds without positions.
   - **Recommendation:** the thresholds as stated. The count is deterministic, available without a window, and it is
     the quantity that the cause is measured in.
5. **Retention stage.** Marks and pins (stage 5) change what a result keeps and the `Memory` count, not the work per
   value.
   - **Recommendation:** an amendment of this record with a storage control, after stage 3, measured on the language
     grammars where abandoned values are common.

Limits of the evidence:

- The census counts functions, not registers. The share of island and boundary registers per parse is stage 0's
  measurement.
- The values-built counts of today are estimates from an allocation profile.
- The expected figures add effects that overlap in part (positions sit inside the value path).
- The gap probe's source commit is not recorded, and it predates the inlining fix of the exact tier's character read.
- Whether representation selection covers the large grammars (duckdb, typescript) without islands beyond the framed
  bodies is unverified until stage 0.
