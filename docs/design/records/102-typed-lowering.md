# 102. Typed Lowering

- **Status**: Accepted (2026-12-14: accepted after review, with [Decisions](#decisions) 1 to 5; the owner decided the
  control, Decision 1. Amended 2026-12-18: the owner decided the list half of Decision 3 and the acceptance of
  stage 2. Amended 2026-12-19: the acceptance of stage 3. Amended 2026-12-21: memo entries hold the match cell of
  offsets, and only held joins hold offsets, in Selection rule 3. Amended 2026-12-22: stage 6 is split into 6a,
  Operators Rules, and 6b, framed bodies. Amended 2026-12-30: record 082
  Decision 3 is implemented, which ends the case of Decision 2. Amended 2027-01-01: the setting is on by default in
  every profile, and stage 3 is accepted with a rise of `Memory` as a stated cost
  ([Implementation Sequence](#implementation-sequence)))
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
- a string node as two offsets until it is stored into a struct, a list or the result;
- a list gathered on a typed scratch stack and copied once into exact-size result storage;
- an action as straight Go over those registers, with its compute units in closed form;
- a value built once, in its published form, when its rule can no longer fail.

A register whose Go type is `any`, whose readers need what a Go row loses (a node's captures, a list's range), or whose
value crosses a frame that the library owns, keeps the dynamic form at a static boundary.

The lowering has two halves under one setting, `typed-lowering`: a module-level step in the Action segment, which adds
a typed variant beside each action function over the checker's types, and a table-level step on the typed table's Exec
module, which lowers rule returns, captures and gathers over the same type table and picks the variant each rule
calls. A named analysis, the selection, decides the representation of every register for both. The exact tier prints the result, and the fast
tier of [record 092](092-two-tier-generated-go-parsers.md) prints the same module with its own target. Results,
errors, expectations, compute units and limit decisions stay identical.
`Memory` falls by the storage the parse no longer takes.

The gap probe measures about 890 instructions per value built on JSON and 1,110 on CSV today. A hand-lowered
prototype in stage 0 decides whether the record goes on and fixes its acceptance figures.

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
`ActionPushItems`, `Kids`, the read of a list's elements and the arena. This is the largest single cause of the typed gap against the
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
| `Object{Members: concat($ms)}` | `ActionPushItems` gathers a third time, and the generated constructor of `Object` converts each element with `rt.TAs` | Two of three gathers, a type assertion per element |
| `Member{Key: $k, Value: $v}` | The generated constructor of `Member` converts `$k` through `tv4` and `$v` through `tv0`, a type switch and a second switch on the node-type index | Both switches |
| An action | `UseCtx(TActCtx{…})`, `p.Where = …`, the body, `c.Finish(v)` | The context, and the finish that clears freshness of values that the action built itself |
| A memo entry | Its value, as `any` | Nothing: for a struct it already holds the published value |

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

- **Values without a dynamic protocol** on every register of the typed table that the selection gives a Go form: its
  Go type is not `any`, no reader needs a node's captures or a list's range, and no library-owned frame holds it:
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
  - Instructions per value built on JSON and CSV, in code points, with limit controls, in the exact tier, measured as
    in [Performance](#performance-and-results), at or below the figures that the stage-0 prototype fixes, with the
    skeleton residue reported.
  - No typed parse of the corpus retires more instructions with the setting on than off.
  - No rise of `Memory` or of the retained heap of results from stage 3 on.

## Non-Goals

- **Typed Documents.** Record 082 (Decision 3) makes `Document.ParseValue` a view over the Node result and removes the
  typed memo and typed runs of Documents. A Document parses with the Node table, which has no typed values to lower;
  the typed table of the same grammar is the table of the ordinary parse and is lowered as any other
  ([Decisions](#decisions), Decision 2).
- **Typed streams.** `ParseStreamValue` converts each committed Node element (`RunParseStreamWithBudget`). It runs no
  typed table and is unchanged.
- **TypeScript.** It has no typed table: its typed API converts the Node result. The same lowering for TypeScript is a
  later record.
- **The matching skeleton.** Failure tracking, dispatch, scan loops and memo-door elision belong to records 092, 095,
  098 and 099.
- **Marks and pins.** Truncating result storage on backtracking, with the marks and pins of the typed-values memo, is a
  later amendment with a storage control. The lowering itself must not make retention worse
  ([Retention](#retention)).
- **Library-owned frames.** Typed locals inside left-recursion growth, recovery frames and the Operators Rule
  interpreter come with the records that print those constructs (098 F2, and the record that prints each
  Operators Rule as functions of its own). Until then their values cross a static boundary.

## Design

### Place in the Pipeline

The pipeline of a Go target (`internal/driver/generate/testdata/pipeline-go.txt`) runs on each table, the typed table
included:

1. `go-tables` and the Core passes;
2. the Action segment (`actionlower`, `field-compare`, `go-struct-call`, `go-list-fields`, `go-in-place`,
   `action-finish`), configured per table by `action-config`, whose key is `TypedFeature`;
3. `dispatch` and `plan`;
4. for each planned table: `flowlower`, the Flow passes, `execlower!`, `trivia-skips!`, then per function the slots
   `exec-passes` and `target-passes`;
5. `print-go`.

Typed lowering has two halves, one in each segment that owns the facts it needs.

- **The action half** is a module-level Action step of the typed table, `typed-actions!`, placed after the
  per-function slots, beside `go-in-place!`. It runs where the feature of typed
  tables is defined (the step `action-config` of the driver). The module that `actionlower` makes carries the static value types
  of the type table and the static type of each action's value (see [Types of Registers](#types-of-registers)). The step reads the functions as the slots left them and adds, beside
  each action function, its **typed variant**: the same action over typed registers (constructors, field reads, the
  list built-ins, casts and the compositions), which reads its captures in the types of the registers that hold them
  (`tval.capture`) and returns its
  result in the representation that the selection gives its rule's value register. The dynamic function stays as it
  is. A typed variant has a site form of its own. This follows `go-in-place!`, which adds the in-place function of
  each rule's action beside it as a module step.

  - **Why after the slots.** An expression that stays an island in a variant needs the forms that the slots give the
    dynamic function: the typed library has no other form of a struct constructor than the one `go-struct-call` makes,
    and `field-compare`, `text-dispatch` and `go-list-fields` make the forms that an island would otherwise lose
    against the off form. A variant added before the slots would need each of those passes to select its islands and
    skip the rest of it. After the slots, an island is the code of the dynamic function, with its unit events where
    those passes left them.

  - **Two input forms.** `concat-fusion` is a parameter of `actionlower`, so a function comes fused or unfused. The
    typed variant counts the same units from either form, as the dynamic functions do.
  - **Ranges from actions.** Whether a rule's value may be a `range<E>` (Selection rule 4) depends on a post-plan fact:
    whether the rule has a memo door. The action half does not know it, so a variant whose result is a list read only
    for its elements leaves the elements on the stack and returns their range. When the rule turns out memoized, or
    its value boxed, the rule half adds the `tval.take` after the call of the variant, which makes the list in
    exact-size storage and cuts the stack to the range's mark.
- **The selection** is a named analysis, `typed-selection`, that decides the representation of every register of the
  typed table ([Representation Selection](#representation-selection)). Its pre-plan inputs are the checker's types,
  the readers of each register in actions and rule bodies, the shared Core facts of rule ends and `direct-lists`, and
  the commit sites of record 088. Its post-plan inputs are the plan of the typed table: which
  functions are framed bodies, Operators Rule lines and memo doors. The action half reads the pre-plan part, which
  fixes the Go row of each action's result type, and makes a variant for every action whose result type has one. The
  rule half reads the whole analysis.
- **The rule half** is a table-level step at the Exec stage, `typed-rules`, placed after `trivia-skips!` and before
  the per-function slots. It handles what lies outside actions: rule signatures and returns, captures, gathers of
  repetitions, scratch stacks, memo doors, framed bodies and the calls of action functions. At each call of an action
  function it picks the variant: the typed one in a function that the selection lowers, the dynamic one in a function
  that stays in the off form. It removes a variant that no call selects. It runs on the typed table only
  and reads the type table that the Action module carries, so both halves agree on one type per
  register.

Neither half can be a per-function pass. The slots `action-target-passes` and `target-passes` run per function, and
their units go back through `Module.PutFuncUnit`, which rejects a unit that changes a declaration other than its
operations; the Action segment's write-back of a function unit also rejects a unit that adds a function.
A typed variant is a new function with typed parameters, and rule signatures, register types and the type table are
module declarations. `execlower!`, `trivia-skips!` and `go-in-place!` are steps for the same reason.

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
  result type and node type as immediates (`ScopeValue(sh31, …)`, `TConvertResultOwned(trules[8], …)`). The rule
  half reads what they do from the rule's facts without running them.

### Types of Registers

One type table serves both halves. The elaboration builds it from the checked program, as the types package is built
today, so the Go names printed for a type and the names in the types file come from one source, and records it in Core
IR with the static type of each rule's value. The middle end reads no type of the front end: `actionlower` copies the
table to the Action module, and the rule half takes it from there to the table's Exec module. Each register gets its type from
one place:

| Register | Type from |
|:--|:--|
| An action expression, a variable, a lambda parameter | The checker's type of the expression ([Type Soundness](../../../spec/proofs/type-soundness.md)), attached by `actionlower` |
| A capture `$x` | The checker's type of the captured expression |
| A rule's value, a call's result | The rule's type, declared or inferred |
| An element pushed by a repetition | The element type of the repetition's capture |
| A predicate's or binding's operand | As an action expression |
| A register whose value comes from the library | `value` |

The types are never re-derived from Exec operations. A register whose type is `any`, `_` or an alias of them keeps
`value`.

### Value Types in Exec IR

Code IR has scalar types and opaque handles. Today every value of the typed table is the handle `value` of the
component `host`: "a node or a typed value".

- **Value types.** The lowering adds a type kind for the **static value types** of the table. A register of such a type
  holds the Go row of one language type: struct, named node type, `node[T]`, tuple, list, join interface, `int`,
  `string`, `bool`, or an optional of one of them. The type indexes the shared type table.
- **Stack types.** Each typed scratch stack has an element type. A **mark** of a stack is a register of type
  `mark<E>`, and a **range** of a stack is a register of type `range<E>`: a mark and a length.
- **Offsets.** A string node type is a static value type too: a named node type whose value is a string and which
  has no captures. A register of type `str<T>` holds a value of the string node type T as the two offsets of its
  match, of which no node is made yet.
- **Value operations.** A component `tval` holds the operations on typed registers. Each has a typing rule that the
  verifier checks against the type table.

| Operation | Meaning |
|:--|:--|
| `tval.new` | A struct, named node or `node[T]` value in result storage, from all its fields and its range, which are the rule body's two offsets through the position conversion of the parse. One operation makes the whole value, so no register holds a value that is partly made |
| `tval.capture` | A capture that the caller of the action function holds in a register of its static type |
| `tval.eval` | The value of a rule's action, by its typed variant, over the captures in the registers of the rule |
| `tval.field` | A field read, by static field index |
| `tval.span` | The range of a value that an action reads, from two offsets |
| `tval.offsets` | A value of a string node type as the two offsets of its match, a `str<T>`, or on reader input as its match cell: no node is made |
| `tval.str` | The node of a `str<T>` in result storage: its text, its range through the position conversion, and the node type. Of a held join, the value of the join: that node, or the value of another member |
| `tval.hold` | A value of a held join (Selection rule 3), in the register of the join in the offsets form |
| `tval.scratch` | The storage of the scratch stacks of the parse |
| `tval.push`, `tval.mark`, `tval.cut` | Push on the stack of an element type, a string node in the offsets form; its length as a `mark<E>`; truncation to a mark |
| `tval.range`, `tval.end` | A `range<E>` from a mark to the top; the mark at which a range ends |
| `tval.part`, `tval.join` | The range that a capture gives a list, in the function of the action; the range of ranges that follow each other |
| `tval.take`, `tval.made` | An exact-size list, in result storage, of ranges that follow each other, with the nodes of string node elements; the units of a list that a function leaves as a range |
| `tval.gather` | A copy of ranges to the top of the stack, in the order given. No stage has it yet ([Implementation Sequence](#implementation-sequence)) |
| `tval.len`, `tval.at` | Length and element of a list, with the index error of [Actions](../../../spec/language/actions.md) |
| `tval.up` | A member of a join to the join (static); from offsets, the join in the offsets form |
| `tval.as` | A join or a boxed value to a member type: an assertion, with the run-time error of a failed cast |
| `tval.errnil` | The `nil` that an error value becomes where a struct type is expected (R4), as distinct from a failed cast |
| `tval.box`, `tval.unbox` | The static boundary to and from `value`: the dynamic form that the library holds |
| `tval.text` | The input between two offsets |

- **Postcondition.** After the pass, no dynamic value operation takes or yields a typed register, and a typed register
  meets a `value` only through `tval.box` and `tval.unbox`. The Exec verifier checks it, and an error names the pass.
- **Stack discipline.** The typing rules bind each mark and range to the stack of one list type. The verifier of a
  table then follows every way through each function that uses a stack, and checks:
  - no mark or range is read after a cut below it, or where some way did not assign it;
  - the ranges that an action takes or joins for one list follow each other on the stack, with no other element between
    them;
  - the function leaves each stack at the height that it had at its entry, where it fails and where it succeeds, except
    that a function that returns a range leaves the elements of that range above the height, and nothing else.

  The last rule is what a caller relies on: a call changes a stack only by the range that it returns. So
  [Lemma R](#lemma-r-ranges-across-a-rule-return) holds of a table when each of its functions passes the check.
- **Compositions.** The compositions of action expressions (`binary`, `unary`, `equal`, `index`, `logic`, `length`,
  `text`, …) keep their semantics. The pass selects the operation that each applies by the static types, as the
  compositions select it by the value kind at run time.
- **Reference semantics.** The reference interpreter of the Exec dialect (`internal/ir/code/exec/ref`) and the
  conformance suite (`internal/ir/code/exec/conform`) compare implementations that a library has. They gain each
  operation that the Go library implements, which start with the stacks of stage 2, the failing cast and `tval.errnil`
  included. The stacks are checked against a model of the stacks in the reference package, and not through the
  interpreter: `tval.mark` and `tval.push` name the list type of their stack in an immediate, which the interpreter of
  Code IR does not pass to a library call. So each case is a Go function that runs every operation on the model and on
  the implementation in lock-step and compares the stacks and the lists taken. An operation that the printer writes in
  place, such as `tval.new`, has no implementation to bind, as `action.new` has none today: its typing rule has verifier
  tests, and its meaning is checked by the parity with the engine.

### Representation Selection

For each register the pass picks the cheapest Go form that serves every reader of the register. The selection is total,
and its fallback is `value`, the form of today. The rules are applied in order; the first that matches decides.

1. **Dynamic readers.** A register stays `value` when a reader needs what a Go row loses:
   - a capture of a node, read as `x.$y` on a value that is not a repetition element of the same rule (the register of
     `x` stays `value`, and so does the result of the call that made it);
   - the range of a list or tuple, read by `.Start`, `.End` or `text`, or taken into the hull of a constructor that
     has no rule range to override it, or into the range of a list or tuple that holds it
     ([Value and Range Details](../../../spec/language/actions.md#value-and-range-details));
   - a library frame, as the value of a framed body, a capture slot of one, an operand or operator of an Operators Rule
     line, a seed or an attempt, when the value is one that the frame cannot receive by a conversion at the crossing:
     a list, a tuple, or a join register that may hold a string node already published by `tval.str`, whose cell the
     library would read and which a published node no longer has. A struct pointer, and a string node that the
     register still holds as offsets, cross with the conversion of [Boundaries](#boundaries) instead, and their
     registers keep their Go rows.

   The demand propagates. A register that holds a call's result stays `value` when any reader of it does, and then
   the callee returns `value`, so every other caller of the callee receives `value` too and converts at its own reads.
   The demand for the range of a list or tuple field is decided per (struct type, field) over the whole grammar, as
   (D5) of [The Typed Direct Route Proof](#the-typed-direct-route-proof) reads it: when any reader needs the range of
   field F of a value of struct type S, by `.Start`, `.End`, `text` or a hull, every constructor of S in the grammar is
   today's constructor.
2. **Reader parses with commits.** A capture of a string node whose register is live across a commit site of
   [record 088](088-utf8-input-in-place.md) is built as a string node at the match. The commit sites counted are those
   in the register's own function and those reached through the calls made while the register is live: a commit site
   of a committed frame below such a call ([Reader Inputs](../../../spec/proofs/reader-input.md), committed frames). Its text is then copied before the
   commit point drops the input, which (T) of [Reader Inputs](../../../spec/proofs/reader-input.md) requires. The commit
   sites are the static ones of record 088. Without commit sites in the grammar, the rule does not apply.
3. **String nodes.** A capture of a terminal, a class or an `#atomic` rule of string node type, and the value of a
   rule of string node type, that no missing token can replace, is **two offsets and a node type**. The node is built
   by `tval.str` only when the value is stored into a struct field or the result, or by `tval.take` when the list that
   holds it is made, once per register. A memo entry of such a rule holds the match cell of the offsets, as the
   runtime's entry does, and a hit hands out that cell, so a memoized match has one node however often a parse stores
   it. Building at the store rather than at the rule end leaves no node behind when a caller backtracks. A push on a
   scratch stack is not the store: the rule that pushes may still fail, so the stack holds the offsets until the list
   is made.

   A join that holds a string node type is **held** when a function may drop a value of it on a way that the parse
   goes on from: a way from an assignment of a register of the join reaches another assignment of the register, the
   end of a body that gives another value, or a failure of a body that the parse may go on from, without reading the
   register. The parse may go on from every failure of a rule's body except where each call of the rule is a branch
   that fails its caller with it, in a body whose failure the parse may not go on from either; the body of the start
   rule, which no rule calls, is one. The property is static, decided per join over the lowered module. A register
   of a held join holds the offsets of a string node in the same form until a store takes the join's value. A
   register of any other join holds the value, made where the register takes it: every value it takes is read
   wherever the parse goes on, so the node made there is the one that a read would make, and the register costs no
   more than the join's own Go type. (Amended 2026-12-21: the memo entry first held the offsets in a side slot of
   their own, and every join held the built node. A slot charges memory that the runtime's entry does not, and a join
   that held the node built one on every way that failed after its register took it, which grammars that try a field
   before an expression at one position do on most inputs.)
4. **Lists read only for their elements.** The value of a rule whose value is a list, when the rule is not memoized
   and the only readers are `concat`, `map` or `filter` reading elements, in the calling rule, is a `range<E>` of the
   scratch stack. No list is made. Ranges read out of order or interleaved with other pushes are gathered by copying.
   Which rule values qualify, also across rules, is the shared `direct-lists` analysis
   ([Relation to Other Records](#relation-to-other-records)).
5. **Optionals, tuples, scalars.**
   - An optional of pointer or interface type is the pointer, `nil` when absent.
   - An optional scalar read as a value is the scalar and a `bool`; a `*int` only where it is stored.
   - A tuple whose range no reader needs is its elements in separate registers until something stores it; stored, it
     is the `TupleN`.
6. **Anything else** is the Go row of its static type.

A capture that can be a `*Missing` has a join type, so it is never the two offsets. An insertion at that site makes the
`*Missing` through the library operation of today.

**Per-function fallback.** Lowering a function is worth it only when the work it removes exceeds the boundary work it
adds. For each flat function the pass counts, by a static cost model, the dynamic value operations it removes and the
`tval.box` and `tval.unbox` it inserts on each path, weighting a box of a non-pointer by its side-slot store and an
unbox by its conversion. A function where the inserted work exceeds the removed work stays in the off form, and its
callers meet it at a boundary. This keeps grammars whose values are mostly built by library frames, such as the
Operators Rule calculator, at the off form until stage 6, and it is what makes "no witness slower" hold there.

### What the Generator Emits per Rule

The printer prints the lowered module as it is. In the exact tier a flat rule prints as today's pair of the wrapper (unit
of the call, check, memo door, position restore) and the body, with these differences:

- **Signature.** The body and the wrapper return `(R, bool)`, where R is the representation of the rule's value register.
  A value-free twin is unchanged.
- **Rule end.** The value of the rule is made in the body's epilogue, after the last terminal or call that can fail:
  - a rule with an action ends with a call of its lowered action function, which the printer may inline;
  - a rule whose value is a capture or a single element returns that register;
  - a rule of a named node type over a terminal returns the offsets with the node type, which `tval.str` builds where
    the value is stored.

  `ScopeValue`, `TFreshNode`, `TSetFresh`, `TConvertResultOwned` and `c.Finish` do not appear. Their decisions are
  constants of the rule, which the pass reads from the shared Core facts of the rule end
  ([Decisions](#decisions), Decision 3).
- **A struct returned directly.** A whole-rule action whose result is a constructor literal sets the struct's range to
  the rule body's range at the constructor, with no record of made values and no search. An action that returns a
  struct it made on some paths and a value it did not make on others (a `foldl` that returns `$first` when the list is
  empty, a conditional) carries a `made` flag in a register, set where it constructs the result. The range is set only
  when the flag is set. This is what `TActCtx.Finish` does today with `p.Created`.
- **Failure.** It returns the zero R and `false`, and cuts each scratch stack that the rule pushed to its entry mark.
- **The memo door.** The library's door keeps the memo and its policy, through a split API (see
  [Boundaries](#boundaries)):
  - a lookup returns the entry or a miss, with the units, the replay of insertions and recovered errors, and the
    context-sensitive seeds of today;
  - on a hit, the generated code asserts the entry's value to R, and only there;
  - on a miss, it calls the lowered body directly and stores the result;
  - a pointer or interface R is stored as the interface word, with no allocation;
  - the offsets of a string node, alone or held by a join, are stored as their match cell, which the runtime's entry
    holds for a node of the runtime too (Representation Selection rule 3), and a hit hands out the cell;
  - another non-pointer R (a slice, a scalar, a tuple, a range is never memoized) is stored in a per-rule side slab of
    the generated parser, and the entry holds a pointer to the slot. A value is immutable after its rule ends, so a hit
    never copies.
- **Framed bodies and Operators Rule lines.** They stay in the off form until stage 6. Their values cross as
  [Boundaries](#boundaries) says.
- **Entry points.** `ParseValue` returns the start rule's register through the static conversion of its type. For a
  join it is `tval.up`, so `tv0` disappears. The conversion functions of the types package remain only for islands and
  boundaries.

An excerpt of the lowered JSON parser, as a proposal of the printed form in the exact tier (limit controls, code
points):

```go
func i4(p *rt.TParser) (*types.Member, bool) { // rule member
	var start int
	var k0, k1 int // the capture k:string, as offsets
	var v types.Value
	var m *types.Member
	var ok bool
	start = p.Pos
	p.Enter()
	if k0, k1, ok = u7(p); !ok {
		goto fail
	}
	// ws ":" ws as today
	if v, ok = u1(p); !ok {
		goto fail
	}
	m = rt.Alloc(&p.Out.tMember)
	m.Key = tstrString(p, k0, k1) // the string node is built where it is stored
	m.Value = v
	m.Span = p.Span(start, p.Pos)
	p.Depth--
	return m, true
fail:
	p.Depth--
	return nil, false
}

func i3(p *rt.TParser) (rt.Range, bool) { // rule members: its value is a range of p.Out.sMember
	var mark, n int
	var first *types.Member
	var ok bool
	mark = len(p.Out.sMember)
	if first, ok = u4(p); !ok {
		goto fail
	}
	p.Out.sMember = append(p.Out.sMember, first)
	// the loop of (-ws -"," -ws m:member)*: each m appended to p.Out.sMember, restores as today
	// the action runs after the loop, as today, with its three sized events in its order:
	n = len(p.Out.sMember) - mark
	p.UnitsSized(1)           // list($first) builds 1 element
	p.UnitsSized(2 * (n - 1)) // map visits each element of $rest and builds one: one event, as today
	p.UnitsSized(n)           // concat builds n elements
	return rt.Range{Mark: mark, Len: n}, true
fail:
	p.Out.sMember = p.Out.sMember[:mark]
	return rt.Range{}, false
}
```

`members` is not memoized and is read only by `concat($ms)` in `object`, so its representation is a range of the scratch
stack. `object` then takes it with `tval.take` into exact-size storage of `[]*types.Member`, and the stack is cut back.
The `UnitsSized` calls are the event counts of the language, each at the point where the evaluation of today counts it,
each with its check. Today the whole action of `members` runs after the loop, so its three events follow the loop in
the action's order: 1 for `list($first)`, one event of 2·(n−1) for `map`, and n for `concat`. The push of `$first` before
the loop counts nothing, as the capture counts nothing today. They are not counts of the work the code does: the lowered code builds no list for `list($first)`
and none for `map`, yet counts what the evaluation builds. The printer never merges two sized events into one call:
a merge would move a check, and with it the overshoot of a stop and `Used` (see
[Compute Units and Checks](#compute-units-and-checks)).

### What the Generator Emits per Action Form

The action half lowers each form of [Actions](../../../spec/language/actions.md) to Go over typed registers. The units
of each form are the events of the language, added where the action performs them, as today. A form whose row says
**island** keeps today's dynamic evaluation for that expression, with `tval.box` and `tval.unbox` around it.

| Form | Lowered | Units |
|:--|:--|:--|
| `$x`, a variable, a lambda parameter | The register | None |
| `T{F: e, …}` | `tval.new` of the fields, with the range of [Value and Range Details](../../../spec/language/actions.md#value-and-range-details): the rule body's range for a struct returned directly, otherwise the hull of the node fields' ranges or the build range. A list or tuple field whose range enters the hull makes the constructor an island (Selection rule 1) | None for the struct |
| `N{x}`, a `node[T]` value | `tval.new` with the node type, `Value` and the range; from offsets, `tval.str` | As for its parts |
| Tuple literals | The elements in registers; stored, a `TupleN` in result storage. A tuple whose range a reader needs is an island | 1 per element |
| `[]T{…}`, `list(…)` | Push on the scratch stack of the element type; `tval.take` where a reader needs the list | 1 per element |
| `concat(a, …)` | The arguments' elements gathered on one scratch stack. A lone argument is returned as it is only under the three conditions of record 101 (a list that a list-building function made, every element a node, not empty); otherwise it is copied | 1 per element of the result, also when no element is copied |
| `map(xs, (r) => e)` | A loop over the elements with `e` inline. A projection `r.$m` of a projected repetition reads the capture of the element | 1 per element visited, plus what `e` builds; a projection counts its visits and the list it builds as one event of 2 per element, as today |
| `filter`, `foldl`, `foldr` | Loops with the lambda inline. A result that is sometimes made by the lambda carries the `made` flag of [What the Generator Emits per Rule](#what-the-generator-emits-per-rule) | 1 per element visited, plus what the lambda builds |
| `len(x)` | `len` of the string or the list | The bytes of a string; 0 for a node or a list |
| `text($x)` | `tval.text` of the offsets | None outside a stream |
| `x.F` | `tval.field`. A read of an unset struct field whose result a reader uses as a value with a range makes that value where it is read, with the build range | None |
| `x.$y` | The capture's register when `x` is a repetition element of this rule. Otherwise the register of `x` is `value` by Selection rule 1, and the read is today's dynamic read (an island) | None |
| `.Value`, `.Start`, `.End` | The node's `Value` field; the node's range, or `tval.span` of the offsets of a register that holds offsets. Of a list or tuple: an island | None |
| `x[i]` | `tval.at`, with the index error of today | None |
| `expected`, `message` | `tval.field` of `*Missing` or `*Error` | None |
| Casts to a member type | `tval.as`, with the run-time error of [Casts](../../../spec/language/actions.md#casts); `tval.errnil` for an error value where a struct type is expected | None |
| Casts from `_` or `any` | `tval.unbox`, then `tval.as`. To `[]T`, a loop that checks each element and fails at the first that is not a `T`, as today | None |
| Arithmetic, logic, comparisons | Go operators, with the checks of [Types and Errors](../../../spec/language/actions.md#types-and-errors) printed on the error path | A string comparison counts the bytes of the shorter operand |
| String concatenation | Go concatenation | 1 per byte built |
| Predicates and bindings in a flat rule | In place over the same registers; captures as offsets, as in record 098 | As above |
| The whole-rule action of an Operators Rule, and actions of its lines | Island until stage 6: they run in the library's frame | As today |
| A run-time error | `p.Where` set to the constant rule name on the error path only, and the error raised with the rule body's start | As today |

Under `spanless-values` the `tval.span` operations do not exist and `tval.new` sets no range. A range is kept as two offsets only where an action
reads `.Start`, `.End` or `text`. This follows the decision on spanless values: output without ranges, and ranges kept
internally only where they are read.

### Boundaries

A boundary is where a lowered register meets a value that the library holds. At each, one form crosses, the library
reads it as today, and the conversion has a stated cost.

| Boundary | What the library reads today | Form that crosses | Conversion, cost and `Memory` |
|:--|:--|:--|:--|
| The result of a framed body (`invoke`, then `Finish`) | `TFreshNode`, the end of the frame (`ScopeValue`, `AttachCaptures`) and `TConvertResultOwned` read cells and sequences (`*TMatch`, `*TSeq`) and their freshness | The dynamic form: the framed body is in the off form until stage 6, so its registers are `value` from their definition (Selection rule 1) | None at the crossing; the framed body costs what it costs today |
| A value that a framed body or a line reads from a lowered callee | The working forms above, and structs, which implement `TVal` | A struct pointer as it is. A string node that the register holds as offsets: `NewMatch` of the offsets at the crossing. A list, a tuple, or a join register that may hold a published string node: no conversion exists, so Selection rule 1 applies and the callee returns `value` | A string node: one cell, 40 bytes, counted as today. Nothing else |
| A capture slot of a library frame (`f.Vals`) | Working forms, by `AttachCaptures` and the actions of the frame | As the row above | As above |
| `$lhs`, `$rhs`, `$op` of an Operators Rule line (`operatorsRuleBuild`) | `AsTval(lhs).TSpan()` for the range; action-less lines build a `TSeq` of (lhs, op, rhs) | The dynamic form, as above | None at the crossing. Under `spanless-values` the line takes the range of `lhs` where the library takes it today: from the internal range that the range-demand analysis keeps on the operand, or from the offset `lstart` of the attempt. The lowering does not change which, since `lhs` crosses in today's form |
| A seed and a growth step of a left-recursion leader | The end position, to decide growth; the value only to store and return it | The dynamic form (a leader is a framed body) | None |
| A carried attempt of an Operators Rule | The attempt record; its value only to pass on | The dynamic form | None |
| `p.Created`, for the range of a struct that an action returns directly | The list of values that the action made | Not reached on lowered paths: the action half sets the range itself (constructor literal or `made` flag). Library actions keep it | None |
| A memo entry | Nothing: the library returns the value on a hit | A pointer or interface as it is; the offsets of a string node, alone or in a held join, as the match cell that stands for them, which the runtime's entry holds too | None: the entry holds what the runtime's entry holds |
| A value from the library into a lowered register (`tval.unbox`) | — | — | Today's conversion (`TPubIn`, the `tv*` of the types package), at that site only |

**The memo door split.** `CallMemo(r, inv)` runs the body through a function value and returns `any`, so every call
pays the assertion. The library gains a split of it with the same policy and the same units: a lookup that returns a
hit with its entry or a miss with the state to store, and a store. The generated code asserts on hits only and calls
its body directly on misses. `CallMemo` remains for the off form and stays one implementation with the split: the
library prints `CallMemo`, `CallMemoBegin` and `CallMemoEnd` from three Exec IR functions of the `compose` package
built from the same steps (reuse, evaluate, finish), and `CallMemo` calls neither half.

### How Values Flow Without Cells

- **Terminals.** A terminal advances the position, and the captures of its rule hold the offsets. Nothing is built
  until a value is stored into a struct, a list or the result (Selection rule 3), or until a commit site needs its text
  (rule 2). A string node is built once, in result storage. Neither a cell nor a copy exists. Record 090's publication
  copy remains only for island and boundary values.
- **Rule results** are returned in registers of their representation. A memo entry holds the value that the
  runtime's entry holds: the pointer of a struct, or the match cell that stands for the offsets of a string node.
- **Lists.** Elements are pushed on the generated parser's scratch stack of their Go type. Nested lists of one type
  interleave on it, and a length is a mark. A list is made only where a reader needs it, by one copy into exact-size
  storage from the slab of its element type (A260). A failed alternative, a repetition's failed iteration and a failed
  rule cut the stacks they pushed back to their marks. The pass knows statically which stacks a construct can push, and
  saves only those marks.
- **Result storage.** The slabs, chunk growth and bootstrap of A250, A260, A070 and A280 stay as they are. The scratch
  stacks are working stacks, kept by the pooled parser and counted at their joint peak
  ([Memory](#memory)). A parse that a limit stops leaves its stacks with elements above zero; the pooled parser
  cuts every scratch stack to zero when it starts a parse, as it resets the kid stack today.
- **Islands and boundaries.** As [Boundaries](#boundaries) says.

#### Cuts on the Success Path

A construct that succeeds may read ranges and then cut the stack back. In `rule pair = a:listA b:listB =>
Pair{A: concat($a), B: concat($b)}`, where both rules return ranges of one stack of `E`, the action takes `$a`'s range
and then `$b`'s. A cut between the two reads would drop `$b`'s elements. The rule half therefore cuts a stack on a
success path at one place only: after the last read (`tval.take` or `tval.gather`) of every range of that stack that the
function holds, to the lowest mark of those ranges, which is the height of the stack before the construct that pushed
the first of them. In the example both ranges are taken and the stack is then cut to the mark of `$a`. A function that
returns a range of a stack does not cut that stack on its success path, and leaves no other element there: a function
that would keep others below the range does not take this form.

**Lookaheads.** A positive lookahead restores the position when it succeeds, but its captures stay readable after it
([Lookahead](../../../spec/language/parser-expressions.md#lookahead)). So a successful `&e` whose captures hold a range of
a stack does not cut that stack: the range is then held like any other by the enclosing function, under the rule above.
A successful `&e` whose captures hold no range of a stack cuts that stack to its entry mark, since nothing pushed inside
it is read afterwards. A failed lookahead cuts as any failed construct. A negative lookahead contains no captures and
cuts to its entry mark on both outcomes.

#### Lemma R: Ranges Across a Rule Return

*Statement.* Let a call of a rule return a range `[m, m + n)` of the stack of `E`. Until the caller takes or gathers
it, the stack holds the same `n` elements at `m … m + n − 1`.

*Proof.* The stack changes only by `tval.push`, which writes above the top, and by `tval.cut` to a mark. A push after
the return writes at `m + n` or above, since the top is `m + n` at the return and only grows by pushes. A `tval.gather`
copies to the top, which is above `m + n`. A cut after the return that goes below `m + n` cuts to a mark taken before the
call returned, so the mark belongs to a construct that encloses the call: an alternative, an iteration, an optional, a
lookahead or a rule. The cut is one of three kinds.

- *A failure cut*, when that construct fails. The range's register is assigned inside the failed construct, and the
  restore of that construct resets it, so no read of the range follows the cut.
- *A success cut* ([Cuts on the Success Path](#cuts-on-the-success-path)). It follows the last read of every range of
  the stack that its function holds, the range at hand included if the function holds it. If the function does not
  hold the range, the range lives in a function that the cutting function called, which has returned, so its registers
  are gone; or it was returned to the cutting function's caller, and then the cutting function makes no success cut of
  that stack.
- *A lookahead cut* on success. It happens only when no capture of the lookahead holds a range of the stack, so the
  range is not read after it.

So every read of the range sees the elements that the callee pushed. $\square$

### Positions

`tval.new`, `tval.span` and `tval.str` convert their offsets through the parse's position conversion:

- **Exact tier.** The constant-time index of record 100 part 1.
- **Fast tier.** `pos − adj` on its locals ([record 092](092-two-tier-generated-go-parsers.md#what-the-fast-tier-reproduces)).

A typed value converts its range once, when it is built in its published form. This is the "offsets until
publication" of record 100 part 2, realized for typed values by construction; part 2 is then needed only for Node
trees and Documents. Record 100 converts at the build in a reader parse with commits. Selection rule 2 is the same rule
for text: a value that a commit can poison is built before the commit.

### What Stays Identical

#### Compute Units and Checks

The value work of the typed table counts only these events:

- elements and bytes that an action, a predicate or a binding builds;
- string comparisons;
- `len` of a string;
- the visits of `map`, `filter`, `foldl` and `foldr`.

Each is a function of lengths that the lowered code holds. The pass adds the same amount at the same point of the
action as today's helper does (`UnitsSized`, `UnitsOfItems`, the units of `hull` and `push`). The rules are these:

- Each sized event keeps its own call and its check right after it, so the overshoot of a check and `Used` at a
  `LimitCompute` stop are those of today. Two sized events are never merged into one call, even when nothing runs
  between them.
- The values that the parse builds rather than an action, and the conversion to typed values, count nothing today and
  nothing after.
- A `concat` that the lowering fuses, or a list that it does not make, still counts the elements that the evaluation
  builds.

The events of terminals, calls, keys, recovery and missing tokens are made by operations that the pass does not touch.
The total is therefore the same for every grammar, option set and input, and every limit decision with it.

#### Memoization, Left Recursion and Operators Rules

The memo answers the same calls with the same store policy, through the split door. Only the form of the value in an
entry changes, and an entry's value is immutable either way, so sharing is not observable
([Memoization](../../../spec/runtime/parsing.md#memoization)). Seeds, growth steps, carried attempts and Operators
Rule attempts are entries of the library's frames. Their values cross in today's form ([Boundaries](#boundaries)), and
the library's control of growths, carries and attempts runs unchanged on them.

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
rule's value, from nine properties of the parser. The amendment restates these:

- **(D2) Working values.** A register of static type T that the selection gives a Go row holds $\mathrm{pub}_T(w)$
  of the working value w that the proof names. Type Soundness gives $w : T$, so $\mathrm{pub}_T(w)$ is defined. The
  Go row loses two parts of w: the captures of a node and the range of a list or tuple. Selection rule 1 keeps every
  register that a reader of either part reaches, through returns and callers, as the working value itself, so no
  read needs a part that the register lost. A register of string node type may hold the offsets and node type of the
  cell instead, which `tval.str` publishes. A sequence under construction may be a range of a scratch stack, whose
  elements are the publications of its elements, or the offsets of string nodes, which `tval.take` publishes.
- **(D3) Publication** is the identity on every register with a Go row. The conversions at `tval.unbox` and at the
  entry point are the (D3) of the boundary.
- **(D4) Constructors.** A lowered constructor sets each field to the field's Go value and gives the struct the range of
  (S2): the hull of its node fields, whose ranges the field registers hold, or the build range. A constructor whose
  hull needs the range of a list or tuple field is today's constructor (rule 1).
- **(D5) Reads of fields.** A plain read gives $\mathrm{back}_T(g)$ as before. The range that (D2) records for a list or
  tuple of a field is read only through a struct that rule 1 kept in today's form, so a lowered struct never needs the
  record. A transfer is unchanged.
- **(D6) The entry point** returns the start rule's register through `tval.up` or the identity, which is
  $\mathrm{pub}_{T_s}$ of its working value by (D2).
- **(D7) Writes.** A lowered value is written only by the operation that makes it: `tval.new`, `tval.str`,
  `tval.take`. The range of a struct returned directly is set before the struct leaves the rule, by the
  constructor or under the `made` flag, which holds only for a struct that the action made. A rule of a named node
  type builds its node with the type, so no node is renamed after it is made.
- **(D8) Scratch.** It gains the typed scratch stacks, which a mark restores as it restores the kid stack today, and
  Lemma R for a range held across a rule return.

(D1) and (D9) keep their statements. (Amended 2027-01-01: the proof of the route covers the values in these forms. That
the forms of the two steps keep the properties is proved, given the contracts of their operations, for every table that
passes the check of its calls and scratch stacks, which every build runs; see
[Typed Lowering](../../../spec/proofs/lowering.md#typed-lowering).)

#### Reader Inputs

`ParseValueReader` and `ParseValueReaderAt` run the same typed table over a reader source. A reader parse with commits
drops its input below each commit point, so a text taken after a commit of a range below it would read freed input.
(T) of [Reader Inputs](../../../spec/proofs/reader-input.md) excludes such texts except for string nodes, "whose text
the parser copies when it builds it". Offsets are not a built node, so the exception would no longer hold for a
string node held as offsets. Selection rule 2 restores it: a string-node capture live across a commit site, in its own
function or in a committed frame below a call made while it is live, is built at the match. The proof is amended with stage 3, when offsets first exist. (T) becomes:

> **(T) Texts.** No predicate or action that runs after the commit point takes the text of a range that begins before
> it, unless the value is a string node that the parser built before the commit point. A typed parser that holds a
> string node as offsets builds it at its match when a commit site lies between the match and a read of it.

The closing argument's "unless the capture holds a string node, whose text the parser copies when it builds it" gains
"and the parser built it before $c$", which Selection rule 2 gives.

#### Memory

The count follows the storage taken into use:

- match cells, the `matches` arena, the kid stack and the `TSeq` storage of the typed table disappear on lowered paths;
- the scratch stacks and the kid stack do the work of one stack that holds elements of every type, so they are
  counted together, at the most bytes that all of them have held at one moment. The sum of their own peaks would count
  lists of different types that one parse makes one after another as if it held them together. A parser
  with limit controls sums them before it cuts one of them and when a check reads the count, so a push costs nothing,
  and a check in a growing list counts what the list holds then;
- a memo entry of a string node holds a match cell, counted as the runtime's cell of the entry is. A side slab for
  another non-pointer form, which no stage has needed yet, would be counted as typed values.

The joint peak is the greatest sum of the bytes on these stacks, elements times element size, at any moment of the
parse. Only a push raises the sum, so its maximum lies just before a cut or is still there when the count is read:
`Stack.CutHeld`, `Kids` and `DropKids` record the sum before they cut, and a check of the count records it as well. A
parser without limit controls has `Stack.Cut` in place of `CutHeld` and no method that sums, and its copy of the library
leaves out the test in `Kids` and `DropKids`, so it pays nothing; if it imports the shared library, which has every
feature, those two test one pointer. A parser with the controls tests that pointer at each cut, and does no more unless
the parse has a finite `Memory` limit. Instructions of a whole parse against stacks that each count at their own peak:

| Parse | JSON, code points / bytes | CSV, code points / bytes |
|:--|--:|--:|
| without limit controls, no difference beyond the spread | −0.08% / +0.02% | −0.04% / −0.04% |
| with controls, no `Memory` limit, no difference beyond the spread | −0.05% / −0.07% | −0.05% / +0.05% |
| with a finite `Memory` limit | +0.4% / +0.4% | +0.6% / +0.8% |

Counts depend on the generated artifact, as the specification already allows. They are expected to go down, since a
cell (40 bytes per terminal) and the kid stack's interface words are larger than what replaces them. The count of a
parse can also rise. The elements of a list wait on their stack until the action of the rule takes them, where the
dynamic form has them already in a list in an arena chunk that is counted whole, or, for a single element such as `$f`
in `list($f)` or `concat(list($f), ...)`, in a local that is not counted:

- In the first case the dynamic form has taken an arena slot of 16 bytes for each waiting element and gives none back.
  As far as the lowered form takes no more of any other counted storage, the rise is below one chunk if the elements
  take at most 16 bytes on their stack, and a wider element adds what it takes above 16 bytes. The test document of XML
  counts 16 bytes more; XML elements nested up to 300 levels with one attribute each never count more.
- In the second case a single element waits in a local here too where it can, and goes on the stack just before the
  action, so the rules nested in its rule never add theirs to it. The elements of a list lie on the stack in their order
  and without others between them, so two kinds of single element go there at their match: one that a repetition or a
  captured list follows in its list, and one that follows such a part in its list while a later list of the same type
  has such a part too. Nothing offsets these elements: each adds its whole size on the stack. One rule can keep several
  of them, so there is no bound for a level of nesting, and the sum grows with the nesting. Of nested list targets of
  Python up to 199 levels, 63 depths count more, at most 2,160 bytes in 1,628,817 at 138 levels, and the others the
  same or less, down to 54,384 bytes less at 188.

An element takes the size of its Go type: 8 bytes for a pointer to a struct, 16 for a union, 24 for a list, 16 for each
string of a tuple. A string node takes 16, for its two offsets and its match cell. The lists of the ten measured
grammars have only structs, unions and string nodes. Rules nested 5,000 levels deep that keep such elements, and fail
before their actions, count as follows; those with `concat` fail before their repetition begins:

| Elements of each level | Element | Setting off | Setting on |
|:--|:--|--:|--:|
| the element of `list($f)` | pointer, 8 bytes | 95,225 | 84,985 |
| the element of `list($f)` | tuple of two strings, 32 bytes | 586,857 | 576,617 |
| the element of `list($f)` | empty list, 24 bytes | 422,985 | 412,745 |
| first element of `concat(list($f), map($r, ...))` | pointer, 8 bytes | 95,225 | 124,985 |
| first element of `concat(list($f), map($r, ...))` | tuple of two strings, 32 bytes | 586,857 | 736,585 |
| 64 elements of a repetition | pointer, 8 bytes | 10,881,435 | 7,900,571 |
| 64 elements of a repetition | tuple of two strings, 32 bytes | 41,472,123 | 46,171,243 |

Making the lists earlier would bring back the copies that the setting removes. Each stage
reports the counts on the witnesses. The rises above are an accepted cost of the setting
([Implementation Sequence](#implementation-sequence)).
The fast tier runs only with `Memory` unlimited.

#### Retention

[Record 090](090-scratch-match-cells.md) keeps a parse's abandoned values out of the result's storage: cells are
scratch, and only a published value takes result storage. A lowering that built nodes at each rule end would put the
node of every rule that a caller then abandons into result storage, where it stays as long as the result. Selection
rule 3 avoids that for string nodes, the most numerous values: they stay offsets until a store. Structs and lists are
built at their rule's end, as today's structs are; the abandoned ones are counted by the stage-0 census of dead values,
and stage 3 accepts no retention regression on record 090's witnesses.

### Relation to Other Records

- **[Record 090](090-scratch-match-cells.md).** Its cells and the publication copy become the island case. Its
  retention guarantee is kept by Selection rule 3 and checked at stage 3.
- **[Record 091](091-node-value-representation.md).** It is about Node values; typed values are plain Go data. No
  interaction except the library protocol number.
- **[Record 092](092-two-tier-generated-go-parsers.md).** Its step 4, typed `ParseValue` in the fast tier, becomes:
  print the lowered typed table with the fast-tier target. The fast tier's subset grows by the `tval` operations, which
  read no diagnostic state. Its actions and predicates cross by the boundary operations.
- **Record 098.**
  - Predicates in place use the offset captures of this record.
  - F2 (growth as a loop) for a typed leader needs a typed local for the seed, which this record provides. F2 is the
    only path for the left-recursion typed row.
- **Record 100.** Part 1 is the conversion that `tval.span` calls in the exact tier. Part 2 is realized for typed values
  by this record. Its rule for reader parses with commits is Selection rule 2's rule for positions.
- **Record 101 (per-rule printed node constructors).** It decomposes the end of a rule into what the rule needs for
  Node `Parse`, with `rule-ends`, and its `direct-lists` analysis decides where the elements of a repetition stay on the
  working stack until an action takes them.
  - The static decisions of a rule end are one analysis over Core facts. `flowlower`, `actionlower` and typed lowering
    read them; none re-derives them from Exec. Where the elements of a list stay, the case across rules included, each
    table decides on the form that it rewrites: typed lowering on its Exec form, record 101's `direct-lists` for Node
    parses ([Decisions](#decisions), Decision 3, as amended on 2026-12-18).
  - The three conditions under which record 101 returns the operand of `concat` itself hold for typed lowering too.
- **Mechanisms A060, A320 and A350, and the passes `go-struct-call`, `go-list-fields` and `field-compare`.** These are
  partial lowerings of the dynamic model: typed constructors, converted list fields, unboxed field comparisons.
  - On lowered paths they find nothing to do. They keep their meaning in the off form of the setting and at islands.
  - After the setting is adopted, record 080's rules decide whether they are retired. Their registry entries then
    become former mechanisms.
- **Record 082.** Decision 3 removes the typed Document memo, before the setting enters a profile
  ([Decisions](#decisions), Decision 2).

### The Control

A setting under [record 080](080-optimization-management.md), as the owner decided (see [Decisions](#decisions)).

| Field | Value |
|:--|:--|
| Setting | `typed-lowering`, kind `backend` |
| Mechanism | A new mechanism of the A series, "Typed Value Registers", page and log with the first stage |
| Default | On in `speed`, `memory` and `size` (amended 2027-01-01; off while the stages landed) |
| Lifecycle state | Adopted, by [optimization record 256](../../optimizations/logs/256-typed-value-registers-by-default.md). It is timed in all three profiles |
| Objective | Speed and bytes of typed parses |
| Axes | Instructions retired, instructions per value, time, allocations, bytes allocated, `Memory`, retained heap, generated code size, compile time |
| Backends | Typed Go: both tiers |
| Witnesses | The corpus grammars with a typed table; JSON, CSV, XML, the calculators, minilang and the Go grammar above all |
| Acts with | `typed-direct-rules`: without a typed table there is nothing to lower. `spanless-values`: no `tval.span`. `go-fast-tier`: prints the same module. Documents: a grammar generated with typed Documents gets the setting in its typed table, since its Documents parse with the Node table (record 082 Decision 3) |
| Off form | Every register of the typed table keeps `value`, as today. This form is maintained anyway for islands, boundaries, the per-function fallback and Documents, so the setting costs no second implementation |

The kind is `backend`, as for `typed-direct-rules`. The setting is read by a module-level Action step and by a
table-level step on the Exec module, both of the Go backend, and it decides the form of the Go typed table. Neither
`action pass` nor `exec pass` describes both.

### Compatibility and Backend Support

- **Callers.** No API, value, error or unit changes. `Memory` counts change with the storage, as [Memory](#memory) says.
- **Library.** The Go library gains the typed scratch-stack helpers that the printed code calls, the position
  conversion of a range for typed values, and the split memo door. The protocol number changes once for each landing
  that changes the library. The repository's generated parsers, the embedded library copy, and the alpha-parsers and
  bench repositories are regenerated.
- **Generated code.** Each rule body is specialized to its types, actions are printed as lowered functions, and the
  `tmk_*`, `tl*` and `tv*` converters remain only where islands and boundaries call them. The window measures the net
  size.
- **Closure engine, VMs, TypeScript, Node `Parse`, `Recognize`.** Unchanged.
- **Documents.** The Node table of the Documents is not lowered; the typed table of the grammar is (record 082 Decision 3).
- **Docs.** These change with the code:
  - [Intermediate Representations](../intermediate-representations.md): value and stack types and the `tval` component;
  - [The Pass Pipeline](../pass-pipeline.md): the Action step, the selection analysis and the table-level step on the
    typed table;
  - [Typed Go Printing](../implementation/typed-go-printing.md): registers, boundaries, scratch stacks;
  - [Typed Direct Route](../../../spec/proofs/typed-direct.md): (D2) to (D8) as above, and Lemma R;
  - [Reader Inputs](../../../spec/proofs/reader-input.md): (T) as above;
  - `spec/exec-ir/` ([Values](../../../spec/exec-ir/values.md) and [Operations](../../../spec/exec-ir/operations.md)):
    the typed operations, their typing rules and the stack discipline;
  - the mechanism page and its logs.

  [Generated Parsers](../../../spec/runtime/generated-parsers.md) needs no change: "A generator MAY build typed values
  directly … the result is the same either way" already covers it.

### Implementation Sequence

Each stage is a landing of its own. It keeps equal values, errors and units, and it is measured by instructions per
value (shared job, no window) and in the window that follows its train.

0. **Census, probe and prototype.** This stage decides whether the record goes on.
   - The probe of [Performance](#performance-and-results) in the repository, with the values-built count
     (`bench/value-instructions`).
   - A census of boundary crossings per parse on the witnesses: the calls of rules whose typed function is a memo
     door, a framed body or an Operators Rule line, over all rule calls, from the rule profile of an observed parse.
   - A census of dead values: the typed values that a parse builds and its result does not reach, on the witnesses.
   - A hand-lowered prototype of the JSON typed table, written as the excerpt above prints, measured with the probe
     against the generated parser of the same commit, with a skeleton-residue control (see
     [Performance](#performance-and-results)). Its instructions per value are the go/no-go of the record, and they fix
     the acceptance figures of stages 2 and 3.
     - It measures the JSON grammar only, in the form of the excerpt: flat rules, memo doors, offsets and scratch
       stacks. It has no framed body, Operators Rule or island, so it says nothing about their boundaries.
     - The split memo door does not exist yet. The prototype calls today's `CallMemo` through an adapter that boxes
       the lowered result, so its door cost is an upper bound on that of the split door.
     - Its parity test compares values and unit totals with the generated parser, also at `Compute` stops inside the
       loop of `members`, where the three sized events of the excerpt follow the loop.
1. **Typed registers.**
   - Static value types and the `tval` operations that this stage uses (constructor, capture, join, box, unbox and the
     call of a typed variant), with their typing rules in the verifier. The stack types `mark<E>` and `range<E>`,
     their operations, their discipline and their conformance cases come with stage 2, their first user; `tval.str` and
     `tval.text` with stage 3.
   - The Go rows of this stage are struct pointers and joins whose members are all structs: the dynamic form of such a
     value is the published value itself, so a boundary converts nothing. A register of any other type stays `value`
     until the stage that gives it a row. A list, tuple or string node that a lowered constructor stores is converted
     at the field store by today's conversion of its type.
   - The static types in Core IR and in the Action module, and the action half's typed variants of flat rules' actions:
     the final constructor, and an action that passes on a capture. Field reads, casts, nested constructors and
     compositions stay islands, which cost what they cost today, and become typed with the rows of their operands in
     stages 2 and 3.
   - The rule half on flat functions: typed signatures, and typed locals where only values of one static type reach a
     local on every way to its reads. The rows of this stage make both decisions local to a rule and its callees, as
     the greatest fixpoint over the rules. The analysis `typed-selection` and the per-function fallback come with
     stage 2, whose rows have a boundary cost to weigh.
   - A typed variant that reads only captures and constants takes no context; a variant with an island that reads the
     context keeps it.
   - Constructors are functions of the generated parser, one for each struct and set of fields taken in their own
     types, as today's constructors are, and not code in line: their field conversions are those functions' bodies
     today, and the Go compiler decides what it inlines.
   - Boundaries at framed bodies, Operators Rule lines and memo doors. The door calls today's `CallMemo` through an
     adapter that boxes the result. Its split comes with stage 3, where the entry of a string node takes another
     form than the one that the library keeps.
   - A value that comes back into a static register, from the door, a dynamic capture or a dynamic body value, is
     asserted: a value of another type, or none, stops the program, since only an error of the generator can give one.
   - The traced copy of the table, which an observed parse runs, is lowered as the table is. The Node tables of
     Documents and the table that inserts missing tokens are not.
   - The verifier of a table checks each call of a typed variant, its captures and its result, against the variant, and
     each rule call against the result of the rule. The step is required, so this check runs on a lowered table only with
     the verification after every pass (`-verify-each`), as for every required step. The long tier generates the corpus
     that way, with observability.
   - The amendment of the typed direct route proof, for the rows of this stage.
   - The pass reports, as its own counters (`sxir gen -stats`), the typed variants, the rules and registers of static
     types, and the boxes and unboxes it inserts.

   For the rules whose value has a Go row of this stage, this removes the `any` return, the conversion of the fields
   of such a type, and, where no island reads it, the action's context and `Finish`. The kid stack, match cells and the
   conversions of lists and string nodes stay, so a workload whose values are mostly string nodes in lists, such as
   CSV, gains little before stages 2 and 3. Acceptance:
   - equal values, errors and units on the corpus and on sampled inputs ([Testing](#testing));
   - no witness slower in instructions.

   Result ([record 227](../../optimizations/logs/227-typed-value-registers.md)): instructions per value of JSON at
   0.983 (code points) and 0.971 (bytes) of the off form, XML at 0.995 and 0.994, CSV and the calculators unchanged. These
   are ratios of the plain metric. The deciding ratio of stage 1 ([Performance](#performance-and-results)) is unknown:
   it needs a skeleton of the generated parser, which was not measured, and the recognizer does not stand for it, as
   the negative residue of stage 0 shows. A skeleton of the generated parser is measured before that ratio judges
   stage 2.
2. **Lists.** Typed scratch stacks for repetitions and for the list built-ins, `tval.take` into exact storage, and
   closed-form units. This removes the kid stack, `TSeq` and the triple gather. Acceptance:
   - equal values, errors and units on the corpus and on sampled inputs ([Testing](#testing));
   - no witness slower in instructions;
   - no rise of `Memory` or of the retained heap of `ParseValue` results on the witnesses;
   - CSV with limit controls at or below 187.6 instructions per input byte in code points and 148.7 in bytes, the figures
     of a hand edit of the generated parser that gathers its lists on typed stacks.

   (Amended 2026-12-18: the owner decided this acceptance. It first was the stage-2 figure that the prototype fixes. The
   prototype's deciding ratios, 0.46 in code points and 0.32 in bytes, measure lists and string nodes together, so they
   judge the end of stage 3.)

   As built:
   - A flat rule whose action makes a struct gathers the lists of its fields on the scratch stack of each list type: the
     elements of a repetition, a capture that `list` or `concat` adds, the elements of a captured list, and a `map` whose
     function only projects its element. A single element goes on the stack just before the action, or at its match where
     the order of the elements on the stack needs that ([Memory](#memory)).
   - A **list rule** returns the range of its elements: a flat rule whose value is a list that a struct field has, or an
     unnamed node around such a list without captures, if every call of it gives a part to a rule that gathers. The set
     of list rules is the greatest one that satisfies this. The caller holds `null` as the empty range, and cuts the
     stack to the end of the range that it keeps when an iteration or an alternative after it fails.
   - Each sized event of the units keeps its own call and check, so the totals and the stops are those of the dynamic
     form.
   - The stacks are working stacks of the pooled parser, counted in `Memory` at the most bytes that they and the kid
     stack have held together ([Memory](#memory)) and kept by the rule of the kid stack: cleared over
     their capacity within the same bound, and not kept under a finite `Memory` limit.

   These keep the dynamic form, each with the same result as before:
   - a memoized list rule, which a rule called at several places usually is, a start rule, and a rule whose body is
     framed;
   - a repetition that a later evaluation may resume from a record of its iterations;
   - `filter`, and `map` with a function that computes more than a projection: no rule of the corpus uses `filter`;
   - `foldl`, `foldr`, and lists that a predicate or another operation reads;
   - a list whose range an action reads, or of a field that some action reads;
   - ranges that do not follow each other on the stack, in place of `tval.gather`;
   - a list rule called in a loop or inside a lookahead, and a capture that is not at the top level of its rule;
   - every list of a struct with a field whose list is one of these, or the empty `list()`.

   Each is a missed gain and not a different value; the largest grammars of the corpus have many such lists.

   Result ([record 228](../../optimizations/logs/228-lists-on-scratch-stacks.md)): `ParseValue` takes 15% fewer
   instructions on JSON and CSV and 20% fewer on XML in code points, and 16%, 17% and 20% fewer in bytes; Minilang takes
   0.6% fewer, and the calculators do not change. The least `Memory` of a parse falls by a third on the three, with the
   same retained heap. With a skeleton of the generated parsers of JSON and CSV, the deciding ratio is 0.86 (code points)
   and 0.85 (bytes) for JSON, and 0.75 and 0.68 for CSV. The prototype measured lists and string nodes together, so it
   gives no figure for this stage alone.
3. **Build at the store.** Offset captures and rule results, `tval.str` at stores, the commit-site rule, named node
   types built directly, and the split memo door. This removes match cells, shapers, freshness and the publication copy on
   lowered paths.
   The amendment of (T) of Reader Inputs. Acceptance:
   - equal values, errors and units on the corpus and on sampled inputs ([Testing](#testing));
   - CSV with limit controls at or below 139.4 instructions per input byte in code points and 100.2 in bytes, with a
     margin of 2%;
   - JSON and XML judged by their instructions per value against stage 2, as the generator prints them;
   - no rise of the least `Memory` of a parse, and no rise of the retained heap of `ParseValue` results, on JSON, CSV,
     XML and record 090's witnesses.

   The CSV figures are those of the record's own form, measured before the pass on a hand edit of the parser that
   stage 2 generates with limit controls: the field rule returns the two offsets of its match, and the node is built
   only where the record stores it, in typed result storage that `Memory` counts. Its values, errors and unit totals
   equal those of the generated parser on the workload, 59 smaller inputs and edge cases with quotes, carriage
   returns, a byte order mark and errors, in both units. Instructions are those retired per call, the difference of
   21 calls and one divided by 20, with the collector off, each count taken twice, on `inputs.CSVInput(5000)` (211,425
   bytes, 35,008 values):

   | | Code points | Bytes |
   |:--|--:|--:|
   | Stage 2, per byte | 185.8 | 146.9 |
   | Built at the store, per byte | 139.4 | 100.2 |
   | `Recognize`, per byte | 66.2 | 66.1 |
   | Per value, stage 2 → built at the store | 722 → 442 (0.61) | 488 → 206 (0.42) |

   The least `Memory` of the parse falls from 2,480,728 to 1,251,608 bytes, and the retained heap of the result stays
   at 1,293,200 bytes (1,293,104). The prototype's deciding ratios of stage 0 ([Performance](#performance-and-results))
   are reported beside these at the end of this stage, for stages 2 and 3 together.

   (Amended 2026-12-19: the acceptance first was the stage-3 figure that the prototype fixes, on top of record 100
   part 1. The prototype measured lists and string nodes together and only JSON, so the figure of this stage is taken
   from its own form.)

   As built:
   - A flat rule of a string node type returns the two offsets of its value (`tval.offsets`): of the match of its body,
     or of a capture that its action gives on. A rule without a type of its own whose value is that of rules of one
     string node type, directly or through a choice, has that type, as the type checker gives it.
   - A local keeps the offsets where its one read makes one value: the push of an element, the store into a struct
     field, the end of a rule that gives them on, or a copy. A capture that a rule saves before alternatives and
     restores where one fails keeps them as well: a save that runs before any assignment of the capture, outside every
     loop, reads null, so it and the restores of its local are assignments of null.
   - A held join (Selection rule 3) has an offsets form of its own: a register of the join holds either a value of a
     struct type or the offsets of a string node (`tval.hold` puts a struct value in it, and `tval.up` from a string
     node type the offsets). `tval.str` makes the value of the join where a struct or a list stores it, an action
     reads it, or the parse publishes it, so a way that fails after its join register took offsets builds no node,
     as a match cell held in a join built none in stage 2. The Go register is a type per join: two `int32` offsets,
     which the Input limit bounds, the match cell of a memo entry, and the join's value, which for offsets is a nil
     pointer of the string node's type and so marks them without a field of its own. Every other join register holds
     the join's Go type, and the parser is the same, byte for byte, as one whose lowering holds no join wherever no
     function names a held join. The lowering decides the held joins by starting again from the module as it was,
     as it does for Selection rule 1, until no function drops a value of a join that is not held.
   - A scratch stack of string nodes holds two `int32` offsets and the match cell for each element, 16 bytes in place of
     the 8 of a pointer. The cell is the element's own: on reader input each match makes one, and on string input each
     memoized match has one, so a stack has no cell in common. `tval.take` makes the nodes. A parse of DuckDB's inputs
     of 256 KiB makes the 28,006 and 22,814 string nodes that its result reaches and no other, with the retained heap
     of the dynamic form; made at the push they were 33,903 and 27,999, and 3.3% and 2.8% more heap.
   - The reason is memory: with the setting on, no input of the ten grammars keeps more heap than with it off, to within
     50 bytes. Made at the push, the nodes of rules that failed later were 2% to 4% more heap on DuckDB SQL.
   - It costs `Memory` while a string node waits: 8 bytes more on the stack for each. That is at most 8 bytes for each
     field of the widest row of CSV: 24 bytes on the test file, and 400,000 on one row of 50,000 fields, whose least
     `Memory` is 2,421,029 bytes against 6,080,845 with the setting off. Of the 42 inputs of the ten grammars that
     parse no other counts more.
   - It costs instructions on CSV against nodes made at the push: at most 0.14% on rows of string input, 0.3% to 0.4% on
     rows of reader input, and 0.4% to 0.6% on one row of 50,000 fields on either. The other nine grammars differ by at
     most 0.13% on inputs of 2 KiB or more, in no direction. The take of a list looks at the kind of the input once and
     has a loop for each: one loop that converts every element in the general way cost readers 1.8% to 3.0%.
   - It saves instructions only in code points on string input whose text is not ASCII, where the end of the struct is
     converted after its elements: 3.3% on the CSV of the measurements of this record, where 5% of the characters are
     such, and 8.9% on short rows with one in each. ASCII text and offsets in bytes gain nothing.
   - A push could make the node at once where no failure that the parse goes on from follows it, which would keep the
     stack at 8 bytes an element for some lists. The generator does not tell these lists apart: a row of CSV would be
     one of them only by an argument on the end of the input that no other of the ten grammars needs, and making its
     nodes at the push is expected, not measured, to lose the instructions saved in code points.
   - The stack of a list of a **held** join holds the join's values, so a string node of such a join is still made at
     the push, and a rule that fails after it leaves the node behind. An element would hold the join's register, 32
     bytes, on every list of the join.
   - `tval.str` builds the node in the storage of the parse's published string nodes, the storage that record 090's
     publication copies into, so a node built at the store and a node published from a cell are alike.
   - A memoized rule of a static type calls its body between the two halves of the split door, `memoBegin` and
     `memoEnd` of the Exec IR (`CallMemoBegin` and `CallMemoEnd` of the Go library), which share the steps of
     `CallMemo` and keep the state of the call in a record of the caller. A memo entry of a string node type, or of a
     join in the offsets form that holds offsets, holds the match cell of the offsets, made where the entry is stored
     unless a hit of another entry handed the offsets out with their cell. Every hit hands on that cell, which a store
     publishes, so a memoized match has one node however often it is stored, as in stage 2.
   - A register of a join that would be boxed for the library, which cannot read a node built at the store, is the
     type of no rule (Selection rule 1): the pass starts again without it until no such box is left.
   - Selection rule 2 applies per function. The commit sites of reader parses exist for the VMs only, so a Go parser
     holds offsets in every function.

   These keep the dynamic form, each with the same result as before:
   - a capture that a predicate reads, which the library's evaluator reads as a value, such as the name that XML's
     `element` compares with its end tag;
   - an optional field of a string node type, which a capture that may not be made, or no capture, fills;
   - a join of string node types whose values reach an action of the library.

   Result ([record 229](../../optimizations/logs/229-string-nodes-built-at-the-store.md)): CSV with limit controls takes
   140.7 instructions per input byte in code points and 101.9 in bytes, within 2% of 139.4 and 100.2. Against stage 2,
   the instructions per value fall to 0.40 (code points) and 0.11 (bytes) on JSON, 0.17 and 0.05 on XML, and 0.62 and
   0.44 on CSV. The prototype's deciding ratios, with a skeleton of the generated parsers of stage 3, are 0.455 (code
   points) and 0.310 (bytes) for JSON, at or under the prototype's 0.46 and 0.32, and 0.444 and 0.261 for CSV; at the
   end of stage 2 they were 0.86 and 0.85 for JSON and 0.75 and 0.68 for CSV. The least `Memory` of a parse falls from
   2,480,728 to 1,251,608 bytes on CSV, from 3,113,982 to 1,846,462 on JSON and from 6,523,549 to 5,662,349 on XML,
   with the same retained heap. JSON and CSV hold no join, and
   print the parser that they print with every join in the form of its values; XML holds two joins of its document
   type declarations, which the benchmark input does not reach, and counts the same instructions within 0.1%. Of record
   090's witnesses, cue's string literals take 0.84% more instructions with its three held joins than with every join
   in the form of its values, and its expressions 0.31% more, with the least `Memory` and the retained heap of stage 2;
   the other witnesses differ by at most 0.5%, and none rises in `Memory` or in retained heap. The figures of record
   090's witnesses were taken before captures of terminals, classes and `#atomic` expressions kept their offsets, which
   changes the parsers of cue, DuckDB, Go, Python and TypeScript; JSON, CSV and XML generate the same parsers.

   Reader input (`ParseValueReader` and `ParseValueReaderAt`) keeps the match cell in place of the offsets. The text of
   a reader's input is a copy that `Memory` counts, and a short text is a slice of one snapshot of up to 1024 bytes,
   which the next texts share while they lie in it. A store takes a text after the rest of its rule, so the key of a
   nested object would begin before the snapshot and copy a new one, which its node would keep alive. `tval.offsets`
   therefore makes the match cell at the match on such an input, with the constant of a captured literal, and the
   register carries it as it carries the cell of a memo entry. So the texts are copied as in the dynamic form, in the
   same order, and a store publishes the cell. String input, whose texts are slices, keeps the offsets, at the cost of
   one test for each. `TestTypedLoweringCaptureCosts` compares the least `Memory` on and off through both entry points,
   and `TestTypedLoweringReader` the values, errors and units with those of string input.

   The test of the input at each match adds two conditions. (Amended 2027-01-01: the decision to
   turn the setting on by default replaces the first for the least `Memory`. The rise, with the larger ones of deeply
   nested lists ([Memory](#memory)), is a stated cost of the setting.)
   - not met for the least `Memory`, met for the retained heap: the least `Memory` and the retained heap of the
     witnesses on reader input do not rise. The least `Memory` rises by 16 bytes (at most 0.022%) on 1 of the 30 files
     of the corpus that parse, on string and on reader input alike: the test document of XML. The elements of a
     list wait on their stack there until the action takes them ([Memory](#memory)). The retained heap does not rise: a
     string node pushed on a stack is made with the list, so a rule that fails after the push leaves none behind. The
     stack of a held join is the exception: it leaves the nodes of its pushes behind ([Memory](#memory)), which raises
     the heap of no input measured. The figures of stage 2, which show no rise, are of string input too, and only of
     CSV, JSON and XML made for the measurement, from 50 records or 4 KiB to 256 KiB; they say nothing of the small
     files of the corpus;
   - met: CSV on string input stays at or below 139.4 instructions per input byte in code points and 100.2 in bytes,
     with the margin of 2%, so at or below 142.2 and 102.2. It takes 136.5 and 102.11, the medians of seven counts. In
     bytes that is 0.09 below the limit, less than the counts differ among themselves (101.95 to 102.24), and before
     the elements of a list waited on their stack it was the same, 102.13. It holds because a rule that does nothing
     between its value and its return returns the cell from the test itself; with one exit for both inputs, CSV took
     142.3 and 103.0, above it.
4. **Fast tier.** Record 092 step 4 prints the lowered module with the fast-tier target, as its section
   [Typed `ParseValue`](092-two-tier-generated-go-parsers.md#typed-parsevalue) states. It covers rules whose bodies
   have no frame.
5. **Marks and pins**, an amendment of this record: truncation of result storage on backtracking, with a storage
   control.
6. **Operators Rules and framed bodies**, in two parts that land apart.

   **6a. Operators Rules.** The functions of an Operators Rule of its own (the printed Operators Rule) hold the rule's
   values in registers of its static type, and apply its operators by the typed functions of their actions.
   - **Selection.** An Operators Rule is typed when all of these hold; otherwise the whole rule keeps today's form, and
     its values cross as [Boundaries](#boundaries) says:
     - the rule has functions of its own, a value, a static value type S that is a struct type or a join, no action
       of its own, and no named node type of the rule or of its operators; it is no left-recursion leader, and the
       parser has no Documents, no observation and values with ranges;
     - each operand line is one that the flat lowering takes (no recovery and no inlined call), and it gives a value
       that S holds: by an action that has a typed function, or by one element, whose register has a static type or
       holds the value of a rule;
     - each operator line is span-valued, has no captures, and has an action with a typed function that reads its
       operands in the type S, does not read the context of the action, takes no list from a scratch stack (it
       has no `tval.part`, whose elements the loop would have to push), and reads the operator only as its node,
       in the type `node[string]` or as a value of the runtime;
     - every call of the rule leaves its function where it fails or discards the value, and no call of a memoized
       rule names a binding level, which the split memo door does not key.

     The decision is part of the fixed point of the pass: a typed Operators Rule gives its callers a register of S, and
     an Operators Rule whose join would be boxed for the library is not typed (Selection rule 1). The loop drops
     values where the parse goes on, as a failed attempt does, so a join that holds a string node type is held in the
     offsets form before the rule is typed (Selection rule 3), and no line of the rule may reach a commit point that
     drops the text of offsets (Selection rule 2).
   - **Operand lines.** The plan of the typed table lowers every operand line that the flat lowering takes as the
     flat function of a rule whose body, capture scope and end are the line's, when all the lines of the rule are
     planned; the functions of a rule that is not typed call it for the value of the runtime. In a typed rule its
     captures are locals, its action is evaluated in place by its typed function, and the function returns the
     register of S. No frame is opened for it, and `opr.lineValue` does not appear. A cut at the top level of the line
     still reaches the loop, which fails the expression on a failed line that cut, as today.
   - **Registers of the loop.** The parse, level, expression and operand functions of the rule return the register of
     S, in the offsets form where S is a held join; the left and right operands are locals of that type. The attempt of
     a longest match and the carry are unchanged: an operator line of a typed rule has no value and no captures, so an
     attempt holds the operator, the two offsets of its match, the environment, the cut and the recovered errors, and
     no value of S. The carried-match contract of record 087 reads only those.
   - **Application.** In place of `opr.buildTyped`, the loop selects on the operator of the attempt and evaluates the
     typed function of that operator's action over three operands: `$lhs` and `$rhs` in registers of S, of which a
     held join gives the action the node of its offsets, and `$op` of the attempt's two offsets: the node that
     `tval.str` makes of the `str<node[string]>` of the two offsets where the action stores it in a field of
     `node[string]`, without a match cell; the match that the application makes as the library's does where the
     action reads it as a value of the runtime; and nothing where the action does not read it. An action reads it
     in one of the two forms. The struct of an application is made by `tval.new` with the range of the application.
   - **The range of an application.** It runs from the start of the left operand's range, or from the operator's start
     for a prefix operator, to the position, or to the operator's end for a postfix operator, as today. The loop carries
     the start beside the left operand as a position, in the register that carries the left operand's start today:
     the operator's start after a prefix application; unchanged after an infix or postfix application; the line's start
     after an operand line whose action makes its struct, which takes the line's range; and the start of the offsets of
     a string node. Only an operand line that passes on a value made elsewhere (`"(" e:expr ")" => $e`) reads the start
     from the value, once: a field read of a struct type, a selection over the members of a join, and for the string
     node that a register of a held join holds, the start of its match cell's range if it has one, which a
     memo entry handed out or, on reader input, the match made, and the position of its offsets otherwise. Both give
     the cell and leave the offsets unset, so the cell is tested first, as everywhere a register of offsets is read. A
     cell reaches this read from an operand line
     that is the call of a rule alone, which passes the register on. An action that passes on a capture takes the node
     of its offsets, which has a range of its own, and so does every line that calls its own rule: it consumes input
     first, and only an action passes on one value of a sequence. An operand line whose action may give a value that
     it did not make reads it in the same way, and so does the application of an operator whose action may give one of its
     operands (`prefix "+" => $rhs`): the application returns the start with its value, which is the start it was
     given where the action makes the value. No application that makes its value reads the range of an operand.
     A parser with `spanless-values` keeps today's form: its typed Operators Rules follow when the storage of
     published string nodes covers the node of an operator.
   - **Calls.** A call of a typed Operators Rule is a call of a rule of a static type that takes the binding level:
     it counts the unit of the call and runs the rule's parse function as the plain invocation of the library does,
     behind the split memo door of stage 3 if the rule is memoized. The door keys calls without a binding level only,
     so a memoized rule that some call enters at a named level is not typed. The table's own entry of the rule, which
     only an entry point of the parser runs, gives the value as the library holds it.
   - **What stays identical.** The loop is the composition that it is today, with the same order of trivia, longest
     match, carry, checks of the units, cuts, resets and depth. The typed function of an action has the units and the
     failures of the function in place. `Memory` counts the struct of an application as today, and the match of its
     operator where the action reads it as a value of the runtime. It may be lower than with the setting off: an
     application whose action reads the operator in the type `node[string]` makes no match cell, and an operand line
     that returns its value keeps its captures itself, so the loop opens no capture frame for it.
   - **Tests.** The parity of this record on the corpus and on sampled inputs, with a witness grammar that has prefix,
     postfix, left, right and non-associative operators, a parenthesized operand that passes its value on, an operand
     that is a member of the join by a string node type and one by a struct type, a cut inside an operand line, and an
     input on which a carried match decides an outer level, a second one whose type is a join of struct types in the
     form of its values, a third whose operators pass their operands on, and two whose left operand comes from a memo
     hit: of an Operators Rule, the rule itself or another, called by three operand lines at one position, and of a
     string node rule that failed alternatives called before. Mutants: the start of an application after
     a passed-on operand taken from the line's start; an application that starts at its operator; one that ends at its
     start; an operand that an operator passes on taken to start where the application does; the start of an operand
     from a memo entry read from its unset offsets; the operator of another line applied. A test of the printed code
     counts the applications that make the node of their operator, the verification after every pass covers the typed
     Operators Rules of the corpus, and a parser is generated at every bisection limit around the decisions. The stage
     is accepted with equal values, errors, expectations and units, and no witness slower in instructions, counted by
     `go run ./bench/value-instructions -compare typed-lowering` on the calculator and Minilang. That condition is
     met. Counted at `def1762226`, in code points and bytes, with limit controls and without, the calculator takes 30%
     to 32% fewer instructions with the setting on, Minilang 4.1% to 4.6% fewer, and the left-recursive calculator,
     which has no Operators Rule, 1.1% to 1.3% fewer.

   An Operators Rule with a typed operand line that the flat lowering does not take, or with captures in an operator
   line, waits for 6b.

   **6b. Framed bodies.** Typed locals across the frames of left-recursion leaders and of rules that recover, with
   098 F2.

## Alternatives Considered

- **Lower everything in one Exec-stage pass, actions included.** The first form of this record.
  - The action forms and `TypedFeature` live in the Action segment; at the Exec stage the pass would re-derive the
    type of every action register from Exec operations, a second source of types.
  - The slot it would run in, `target-passes`, is per function, and `PutFuncUnit` rejects changes of declarations,
    which typed signatures are.
  - Rejected for the split into an action half and a table-level rule half over one type table.
- **The action half as a pass in `action-target-passes`.** That slot runs per function, and its write-back rejects a
  unit that adds a function or changes a declaration, which a typed variant is. Rewriting each action function in place
  would also leave no dynamic function for the off form. Rejected for a module-level step that adds the variants beside
  the dynamic functions.
- **Type the registers in `flowlower` (Flow stage).**
  - It would make the Flow dialect, the Flow verifier and every Flow pass carry value types that no Flow consumer
    reads. The VM runs the Node table, and TypeScript has no typed table.
  - Rejected.
- **Choose the representation in the printer.**
  - The printers do not transform, and the fast tier would have to repeat the choice.
  - Without a verifier, a wrong choice is found only by a differential test.
  - Rejected.
- **Typed values only in the fast tier (record 092 step 4 as first written).**
  - The fast tier bails out on any failure, recovery, invalid UTF-8 or deep nesting, and does not run under a finite
    `Memory`, with expectations or with observation. Those parses would keep the whole dynamic cost.
  - Rejected. Both tiers print one module.
- **Build string nodes at the rule end.** Simpler, but every rule result that a caller abandons would take result
  storage, a retention regression against record 090. Rejected for building at the store.
- **Carry list and tuple ranges and node captures beside Go rows.** It would keep more registers typed, at the cost of a
  second representation per type and a larger proof. The readers that need them are rare in the witnesses. Rejected
  for now; a census after stage 2 can reopen it.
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
  - in both position units, with and without limit controls, with `spanless-values`, with `concat-fusion` on and
    off, and with both library modes.

  At a `LimitCompute` stop the decision and `Used` are both compared, since the checks do not move.
- **Against the conversion route.** `typed-direct-rules` off converts the Node result of the same grammar. The lowered
  typed result must equal it. This is an oracle that does not share the typed library.
- **Against the reference evaluator of actions.** The action seeds (`action_seeds_test`, the action differential) run
  with the setting on, so that a lowered form differs from the reference evaluator of action expressions and not only
  from a backend that shares its lowering.
- **Exec IR.** The conformance cases of each `tval` operation and verifier rule against the reference semantics: the
  interpreter of the Exec dialect, and for the stacks the reference package's model of them in lock-step
  ([Value Types in Exec IR](#value-types-in-exec-ir), Reference semantics).
- **Boundaries.**
  - A left-recursive grammar, a recovering rule, an Operators Rule with actions over `$lhs` and `$rhs` and an
    action-less line, and a predicate through the library's evaluator, each with and without `spanless-values`.
  - A join that holds `*Error` and `*Missing`, and `#missing` at a captured terminal.
  - A memoized rule of each non-pointer representation: a list, a scalar, a tuple, an offset pair.
  - A function that the per-function fallback keeps in the off form, called from a lowered one and calling one.
- **Ranges.** Every row of [Value and Range Details](../../../spec/language/actions.md#value-and-range-details): a
  struct returned directly, by a constructor and by a `foldl` that returns `$first` on an empty list, a nested
  constructor with and without node fields and with a list field, `map` elements with and without ranges, an empty
  list's range, an unset field read as a value, `x.$y` on a call's result, and multi-byte input before each range.
- **Reader inputs.** `ParseValueReader` with a grammar that has commit sites and an action that takes the text of a
  capture made before a commit, on record 088's poisoned input, which overwrites dropped blocks.
- **Backtracking.** Failure of an alternative, an iteration and a rule after pushes on one scratch stack, with nested
  lists of one element type, and a range returned by a callee then followed by another push before it is taken.
  Success-path cuts: two ranges of one stack taken by one action in both orders (`Pair{concat($a), concat($b)}` and the
  reverse), a rule that takes one range and returns another of the same stack, and a successful positive lookahead
  with and without a capture of a range that is read after it.
- **Limits.**
  - `Compute` equal to the total and one less, on an action that builds a list longer than 4,096 elements.
  - A context canceled before the call and after 256 units.
  - Depth at the peak and one above.
  - A pooled parser that a limit stopped with elements on its scratch stacks, then a parse that must not see them.
- **Sampled inputs.** In the long tier, the typed parsers with the setting on against the engine, over the grammars of
  the typed corpus: values, errors and units on inputs that `pkg/sample` draws from each grammar and on edits of them,
  for a fixed seed and a fixed number of inputs per grammar, with a wrong range as the negative control. The edit fuzzer
  is no substitute: it edits Documents of the engine and runs no generated typed parser.
- **Mutants.** A test hook turns off each part of the lowering as the fast tier's tests do. The parity
  tests must kill every mutant:
  1. the units of `map` visits left out;
  2. `concat` of one fused list counting 0 instead of its length;
  3. an offset capture built with the rule's end instead of the capture's end;
  4. a whole-rule struct given the hull of its fields instead of the rule body's range;
  5. a scratch stack not cut at a failed iteration;
  6. a scratch stack not cut at a failed alternative inside a repetition of the same element type;
  7. a scratch stack not cut at a failed rule;
  8. a memo hit returning the zero value of a non-pointer representation;
  9. a memo hit that hands out the offsets of a string node without the match cell of the entry;
  10. `tval.errnil` and `tval.as` swapped: a join holding `*Error` returned as a non-nil member, or a failed cast
      returning `nil`;
  11. an island read without the boundary conversion;
  12. a boundary value crossing in the wrong form (a published node where the library reads a cell);
  13. a string comparison counted by the longer operand;
  14. the check after a sized event left out, and two sized events merged into one call (killed by the `Compute`
      boundary case and the context case);
  15. a text read after a commit point from offsets (the commit-site rule off), killed by the reader-input case;
  16. a list's range taken as the hull of its elements where it should be the empty range at the build start, and the
      reverse;
  17. an offset used as a position, killed by multi-byte input;
  18. an interleaved stack range read without `tval.gather`;
  19. the reset of the scratch stacks at the start of a pooled parse left out, killed by the limit-stop case;
  20. the `made` flag ignored: a `foldl` result that the action did not make given the rule's range;
  21. a success cut placed after the first take instead of after the last, killed by the `Pair` case;
  22. a successful positive lookahead that cuts a stack whose range a capture of it holds.

## Performance and Results

The times are in [optimization record 256](../../optimizations/logs/256-typed-value-registers-by-default.md). The method
of the counts and the figures expected before the prototype follow.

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

- workloads: JSON, CSV, XML, the calculator, the left-recursive calculator, minilang, and the Go grammar of
  `testdata/grammars` as the language-grammar witness with framed bodies;
- modes: on and off (`-compare typed-lowering`), code points and bytes, with and without the limit controls.

The numerator also holds what the typed table does beyond values that `Recognize` does not do: value-carrying wrappers,
and memo doors of rules that the recognizer twins differently. The probe therefore also reports I_typed − I_rec for the
grammar's `-no-limits` artifact and the raw instr/B, so that a change outside the value path is visible.

**The prototype and the skeleton residue.** Stage 0 writes the JSON typed table by hand in the form of the excerpt
in [What the Generator Emits per Rule](#what-the-generator-emits-per-rule), in two variants:

- **lowered**: every rule as the lowering would print it;
- **skeleton**: the same functions, signatures, wrappers and memo doors, with every value operation removed, each rule
  returning its zero value.

Both are measured with the probe beside the generated parser of the same commit. The skeleton's instructions less
`Recognize`'s are the **skeleton residue**: what the typed table costs beyond the recognizer when it builds nothing.
The lowered parser's instructions less the skeleton's, per value, are the cost of the values alone. The residue is
reported with every figure of a stage except stage 1, which did not measure it ([Implementation
Sequence](#implementation-sequence)), so that a gain in the per-value figure that comes from the skeleton, or a loss
hidden in it, is visible. The prototype's figures are the go/no-go of this record: if the lowered prototype does not
reach at most half of today's instructions per value on JSON, the record stops at stage 0 and reports why. Otherwise
its figures, rounded up, become the acceptance figures of stages 2 and 3.

**Stage 0 result.** `bench/value-instructions -prototype` on the JSON benchmark input (262,220 bytes, 52,423 values,
spread at most 0.11%) counts, in instructions per value:

| Unit | Generated (typed − rec) | Lowered (typed − rec) | Values alone (lowered − skeleton) | Plain ratio | Deciding ratio |
|:--|--:|--:|--:|--:|--:|
| code points | 651.7 | 170.1 | 301.1 | 0.26 | 0.46 |
| bytes | 509.9 | 31.0 | 162.1 | 0.06 | 0.32 |

The skeleton residue is negative: the skeleton runs about 6.9 million instructions per call fewer than `Recognize` in
both units, because the typed table's control path (the memo doors' inline first-call check, one saved position per
choice, list loops without run-site records) is leaner than the recognizer's. The plain ratio, lowered against
generated with `Recognize` subtracted from both, therefore credits that difference to the lowering. The deciding figure
is the ratio of the values alone to today's figure, (lowered − skeleton) / (generated − rec): 0.46 in code points and
0.32 in bytes, both under the 0.5 bar, with little margin in code points. The record goes on, on the condition that
the prototype's parity and Compute-stop tests pass ([Testing](#testing)). No stage may count on the leaner control
path: the deciding ratio is measured again, with a skeleton of the generated parser, before it judges stage 2, and
stages 2 and 3 take their acceptance figures from it. (Amended 2026-12-18: stage 2 has its own acceptance, see
[Implementation Sequence](#implementation-sequence); the prototype's ratios judge the end of stage 3.)

**Memory and retention.** Each stage reports, on and off, the `Memory` count of a parse (the least `Limits.Memory` with
which it completes, found by bisection) and the retained heap of `ParseValue` results (`settingsprobe -what retained`).
Stage 3 accepts no rise of either on the witnesses and on record 090's.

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
carries stage 3. The window's log sets the lifecycle state and the profile values. (Amended 2027-01-02: all three
profiles are timed. In the size profile, the parsers without the setting take 1.110 times as long over 12 rows, as a
geometric mean. Six rows are faster with it, by the ratio of on to off: JSON 0.706, CSV 0.647, XML 0.684, YAML 0.979,
CEL 0.973 and TypeScript 0.994. The other six have no claim.)

The expected figures above were written before the prototype; stage 0 replaces them.

## Decisions

1. **A control, not an implementation design.** Typed lowering is the setting `typed-lowering`, in the experiment state
   until a window measures it. (Amended 2027-01-01: it is on by default in every profile, and can be turned off.) Record
   080, as amended on 2026-12-04, makes a representation of data an implementation design with no control when keeping
   the old form would mean a second implementation kept only for comparison. That reason does not hold here: the off
   form is the dynamic form that the typed table keeps anyway for islands, boundaries, the per-function fallback and,
   until record 082 Decision 3 lands, Documents, and it is the oracle of the parity tests at no extra maintenance.
   Rejected: an implementation design with no control. If the dynamic form ever exists only for islands, the setting can
   be retired then under record 080. The decision is that the setting exists; its kind, `backend`, follows from the
   placement ([The Control](#the-control)).
2. **Grammars generated with typed Documents.** The generator keeps `typed-lowering` off for a grammar generated with
   typed Documents, and says why, until record 082 Decision 3 (typed Documents as views over the Node result) lands.
   That decision removes the typed Document memo, and with it the case. Record 082 Decision 3 is scheduled before the
   setting enters a profile, and the control's "Acts with" lists Documents. Rejected: lowering the Document
   specialization with generated movers of published values, which record 082 would delete; and two typed tables per
   such grammar, which doubles the code.
3. **One source for rule-end decisions; list representations are chosen per table.** The static decisions of a rule end
   (finish kind, action, shape, node type, splice) are one analysis over Core facts, defined by whichever record lands
   first; `flowlower`, `actionlower` and typed lowering read it, and none re-derives it from Exec. Where the elements of
   a list stay until an action takes them is a choice of representation, and each table makes its own: typed lowering on
   the Exec form that it rewrites, and the `direct-lists` analysis of record 101 for Node parses.

   A rule of the typed table may return the range of its elements under these conditions, all of them decided on the
   form that is rewritten:
   - its value has one list type, which a struct field has, and is a list value or an unnamed list node without
     captures;
   - nothing keeps the value: the rule is flat, is not a start rule, and neither a memo nor a resumed repetition
     holds it;
   - every call of the rule gives a part of a list that the caller makes, and the caller reads the value once, for its
     elements alone: not its range, kind, name or captures, and it does not test it for `nil`, which counts as no
     elements;
   - where the field is the captured list itself and some way leaves the capture `null`, the field would be `null` too,
     which a range cannot say: the rule keeps the dynamic form;
   - no action or predicate reads the field by name, since the struct would have to keep the range of its list;
   - the function leaves the elements of its range on the stack and nothing else, on every way, and the caller reads
     them before any cut below them, in the order of the list. The stack verifier checks this last condition on
     each function only when the pipeline verifies after each pass (`-verify-each`); an ordinary generation does not
     run it;
   - each event of the compute units that depends on the length of a list is counted at the same point of the action,
     with the same size, as in the dynamic form.

   A rule that fails a condition keeps the dynamic form, whose result is the same. Neither analysis reads the answer of
   the other, and each table has its own Action functions. So where the two differ, one table gathers a list that the
   other does not. That changes the work of a parse and its `Memory` count, which already depends on the artifact, and
   so whether and where a finite `Memory` limit stops it. It changes no value, compute unit or error other than that of
   a `Memory` limit. Rejected: one Core analysis for both. Typed lowering needs the conditions
   on the form in any case, since ranges must follow each other on the stack, so the Core facts would be a second
   test of the same rules and not a replacement.

   (Amended 2026-12-18: the owner decided that each table chooses where the elements of its lists stay, on the form
   that it rewrites, and that the stack verifier checks the choice. The decision first made the `direct-lists` facts
   of record 101 one analysis over Core facts too, which typed lowering would read.)
4. **Acceptance.** Instructions per value stays the acceptance metric. Its figures are fixed after the stage-0
   prototype ([Performance](#performance-and-results)), not before.
5. **Retention.** Marks and pins of result storage are a later amendment with a storage control, but stage 3 accepts no
   retention regression ([Retention](#retention)).

## Limitations

- The census counts functions, not registers. The registers per representation are counters of the pass (stage 1),
  and the boundary crossings per parse are a stage-0 census.
- The values-built counts in [Motivation](#motivation) are estimates from an allocation profile; the probe replaces
  them.
- The expected figures add effects that overlap in part (positions sit inside the value path), and they predate the
  prototype.
- The gap probe's source commit is not recorded, and it predates the inlining fix of the exact tier's character read.
- Whether representation selection covers the large grammars (duckdb, typescript) without islands beyond the framed
  bodies, and how many registers Selection rule 1 keeps dynamic, is unverified until stage 1's counters.
- The verifier checks the stack discipline of a table only with the verification after every pass (`-verify-each`), as
  for every required step. A normal build relies on the tests that generate the corpus that way.
- **The storage of a parse grows by a constant.** A typed parse allocates one object that holds the chunks of its
  values, and with the setting on also the scratch stacks of its lists, one for each element type that a rule gathers.
  Every parse allocates it, however small the input, and the `Memory` count does not hold it. The heap rounds its size up
  to one of its size classes, so the rise is a step, or nothing where both sizes fall into one class. In bytes, for ten
  grammars with typed values only, without limits and without Documents:

  | Grammar | Speed profile, setting off | on | Memory profile, setting off | on |
  |:--|--:|--:|--:|--:|
  | CEL | 768 | 896 | 32 | 80 |
  | CSV | 288 | 320 | 32 | 80 |
  | CUE | 1,408 | 1,536 | 32 | 128 |
  | DuckDB SQL | 9,472 | 9,472 | 32 | 320 |
  | Go | 2,304 | 2,688 | 32 | 128 |
  | JSON | 320 | 384 | 32 | 80 |
  | Python | 4,096 | 4,096 | 32 | 160 |
  | TypeScript | 6,528 | 6,784 | 32 | 352 |
  | XML | 1,152 | 1,408 | 32 | 208 |
  | YAML | 640 | 704 | 32 | 80 |
