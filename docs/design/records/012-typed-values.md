# 012. Typed Values in Generated Parsers

- **Status**: Implemented
- **Author**: @ornew
- **Date**: 2026-10-08

## Summary

With `sxir gen -types` (`codegen.Go{Types: true}`), a generated parser also defines a Go type for each type of the grammar
and a function `ParseValue`, which parses like `Parse` and returns the result of the start rule as values of those
types instead of `*Node`.

## Design

### Where the Types Come From

The type checker already infers a type for every rule and checks every action against the declared types (see
[spec/language/types.md](../../../spec/language/types.md)). It now keeps what it inferred (`Program.typed`: the type of each rule, the
fields of each struct type and the resolved alias types), and the generator maps those types to Go:

| Grammar type | Go type |
|:--|:--|
| `int`, `string`, `bool` | the same |
| struct type `T` | `*T`, a struct with the same fields and an embedded `Span` (its range) |
| terminal type `T` | `*T`, a struct `{Span; Text string}` |
| `Match`, `Error` | `*Match`, `*Error` (`Error` also has `Message`) |
| join `U = A \| B` of node types | an interface `U` that `*A`, `*B` and `*Error` implement through a marker method |
| `[]T` | `[]T'` |
| `*T` | `*int`, `*string` or `*bool` for basic types; otherwise the Go type of `T`, which is already nilable |
| `Seq`, `List`, `Operator`, records | `*Node`, unchanged |
| `node`, `terminal`, `_`, other joins | `any`, holding the converted value |

The types are declared in the package `types`, apart from the names that `parser.go` and `api.go` declare, so a
grammar type keeps its name whatever it is (`Node`, `Parse`, `Walk`, ...). The names `types` declares itself (`TNode`,
`Error`, `SXIRHooks`, and `Unit`, `TupleN` and `SXIRNodeTypes` where used) are an error for a grammar type.

Every declared alias is exported as a Go alias to its resolved value representation: `type Alias = Word` in the
grammar becomes `type Alias = *Word` in Go, and a list alias becomes an alias to the corresponding slice. Chained,
scalar, optional and CST aliases follow the same mapping. Node joins with the same normalized representation
share one canonical interface and marker-method set; the other declared names alias that interface. This preserves
assignment compatibility without duplicating runtime kinds, converters or marker methods. Name collision handling
applies to alias names as well as struct and terminal declarations.

`Error` implements every join so that a `#recover` inside a list of a join type (`[]Stmt`) keeps the error in the
list. Where a struct or terminal type is expected, an `Error` node becomes `nil`; it is reported in the
`SyntaxErrors` that `ParseValue` returns anyway.

### The Typed Runtime

When every value `ParseValue` can return has a Go type of its own (`libOK`: no `Seq`, `List`, `Operator`, record,
`node`, `terminal` or `_` in the result type or in any struct field) and no action or predicate reads a field of a
struct whose type has no plain form (a typed value keeps its fields converted, so reading back a `node`, a named node
type, a join, an `any` or a record would differ from the node's field) other than to copy it, the generated parser
builds the values directly. A copy writes `x.F`, where every value of `x` has one struct type, in a place that holds a
value of the declared type of `F`: the value of a field of that type in a struct constructor and, in such a place of a
list type, an argument of `concat` or, for an element, an argument of `list` or the result of the function of `map`.
The read converts the Go value back into a value of the typed runtime and the place converts it to the same type
again; converting to a type a value that the conversion to that type made gives the same value (an `Error` that
became `nil` where a struct is expected stays `nil`, one that a join keeps stays), so the place holds what the
conversion of the node's field gives. A value of a named node type reads back through `SXIRHooks.Back`, which the types
package completes in an `init` function, since the conversions of those values refer to the hooks themselves. A field of a plain type (an `int`, `string` or `bool`, an optional one, a struct, and a tuple or list of
these, declared with one type by every struct that has a field of the name) reads as it does from a node: a list or
struct field that a constructor leaves out is a nil slice or pointer, which a read turns into the zero value of the
type, an empty list or the struct with no field set; a tuple field that one leaves out, whose Go zero value would read
as a tuple of nils, reads as the tuple of the zero values of its elements, for which the struct keeps whether the field
was set. `pkg/runtime/libgo/typed.go` is a second runtime that mirrors `pkg/runtime/libgo/lib.go` step by step, with values of type
`any` instead of `*Node`: a value is a pointer to a struct or terminal type, `*Match`, `*Error`, an int, string or
bool, nil, or a `*tnode` for the CST values that actions consume (Seq, List and Operator nodes, which never reach the
result). `tparser` embeds the parser and redefines only the methods that handle values, so matching, expectations,
errors and memoization decisions are literally shared. The generator writes the rules a second time for it
(`trules`), with the expression code of the Node runtime and these differences:

- **Constructors.** `T{...}` evaluates the fields in the order written and calls a generated `tmk_T` with them in
  declaration order, which converts each value to the field's Go type; a constructor that makes an action's result
  takes the rule's range directly. `Match` and `Error` values carry their freshness in internal wrappers (`tmatch`,
  `terror`), so the public types have no unexported fields.
- **Rule calls.** Each rule gets methods of its own for call, invoke and finish, which call the body and the action
  directly and finish the value as the rule's kind requires.
- **Projections.** A repetition captured only to be taken apart by `map($rest, (r) => r.f)` (the usual
  `first:x rest:(-"," r:x)*` list) gathers the values of `f` directly instead of a record per element (the
  conditions are in performance.md, change 52; generated `Parse` does the same).
- **Scratch memory.** CST nodes, value lists, capture frames (freed when their rule returns), memo entries and the
  decoded input are pooled with the parser across parses, since the result never refers to them; a parse allocates
  little more than the values it returns.
  Discarded undo-trail entries are cleared after rollback, rule return and captured repetition elements, including
  generated call methods. Live caller undo entries remain available. Recycling clears the full trail and Operators Rule
  saved-capture backing slices, since their lengths may have shrunk after retaining overwritten values. This releases
  discarded captures from pooled scratch while preserving returned terminals/structs; it does not rely on a later pool GC.
- **Flat rules** (`internal/backend/codegen/golang/print/rule_shapes.go`). Eligible rule bodies are inlined into the
  method that calls the rule (`s<id>`, `v<id>` or `i<id>`), each expression
  jumping to a label when it fails, with captures in Go variables instead of a
  frame. Where the general code resets to a mark, which undoes the trail, a
  direct rule restores the position, recovered-error count, variable
  environment when assigned, and capture variables the expression may set.
  A repetition element with its own captures clears them at each iteration and
  attaches them as before when its value is used. The action is a Go expression
  over those variables; a struct action uses the rule range directly.
  Character tests and short literals read decoded code points without calling
  `peek` or `matchLiteral`.

  The typed direct path now supports ordinary local cuts as well as rules
  without cuts. It emits scope-local cut state for choices, optionals and
  repetitions; nested scopes and callees retain their own cut boundaries.
  Failed alternatives restore captures, variable bindings and recovered
  errors. The generated wrappers retain rule call depth, memo and result
  ownership. Ordinary cut-bearing rules use the scoped direct path
  ([record 78](../../optimizations/logs/078-local-cuts-in-typed-direct-rules.md)).
  Eligible left-recursion leaders can inline their unfinished typed body
  while the runtime retains seed growth and invocation ownership
  ([record 79](../../optimizations/logs/079-inline-eligible-typed-left-recursion-bodies.md)).
  Eligible unfinished operand, operator and skip matchers on typed Operators Rule lines
  can also be inlined ([record 80](../../optimizations/logs/080-inline-eligible-typed-operators-rule-lines.md)).
  Eligible cut-bearing left-recursion and Operators Rule bodies use a separate framed
  route ([record 81](../../optimizations/logs/081-scoped-cuts-in-unfinished-typed-go-bodies.md)).
  Frame-layout collection now follows the general emitter's build,
  predicate-capture, projection and slot-order rules, including dead syntax.
  It enables additional left-recursion, Operators Rule and owned-repetition bodies
  without changing runtime frame ownership ([record 82](../../optimizations/logs/082-match-typed-direct-frame-layouts.md)).
  Eligible unfinished ordinary, left-recursion and Operators Rule bodies containing
  `#recover` also use a structural typed path
  ([record 83](../../optimizations/logs/083-inline-typed-recovery-bodies.md)). Generated
  recovery control flow preserves expectation handling, full-mark
  rollback and progress checks through the existing runtime helpers;
  unsupported layouts remain general.
  Ordinary typed direct rules also use the complete capture-name layout from
  shared Node-rule metadata. Owned repetition and projected-repetition element
  scopes use the general emitter's collector at the same build mode, including
  captures in dead syntax, so omitted slots retain their zero/nil value without
  allocating a runtime frame ([record 84](../../optimizations/logs/084-complete-typed-local-capture-layouts.md)).
  Each Operators Rule line owns its `toperatorsRuleLine.scope`; the runtime retains precedence,
  longest-match selection, frames and action finalization. Left-recursion
  runtime frames and growth remain in place; eligible callees can use either
  path.

The parity test generates every corpus grammar twice, with the typed runtime and with conversion (below), and checks
that `ParseValue` returns the same values and errors, also when parsing concurrently. The corpus includes the cases two
reviews found where the first version differed (the typed grammars of the code generator tests): field reads in actions, the order
in which fields are evaluated, projections of names captured twice, of lists that `$n` also reaches and of nil
values, and an `Error` where a list is expected; and grammars for the code paths of direct rules (`direct_*.sxir`).
It runs in both position units.

### Conversion After the Parse

Otherwise `ParseValue` calls `Parse` and converts the tree. The generated converter has one method per type and per
list type, looks fields up by name, and allocates the values of each type, and the elements of lists, in chunks, as
the runtime does nodes. The parse itself is unchanged, so the typed result is exactly the engine's tree in another
form.

### Allocation and Ownership

Both paths allocate typed values in separate chunks for each struct, terminal and list element type. Value chunks
start at 8 elements and double up to 256; list chunks start at 64 and double up to 1,024, accommodating the requested
list length. Lists longer than 256 elements use an exact-size allocation. Each allocator keeps its next chunk size
separately from its unused slice, so exhausting a chunk does not reset growth. A new `ParseValue` invocation starts
fresh allocators; the parser pool never recycles arrays that returned typed values can still reference.

Every handed-out value stays at its original address. Returned lists have capacity equal to their length, so an
append cannot overwrite another returned list. Empty lists remain non-nil and omitted optional fields retain their
zero values. Growing a chunk allocates a distinct zeroed array; it never copies, clears or reuses earlier values,
including values a failed or overwritten capture may still reference. Returned pointers can therefore still retain
discarded siblings in the same array. Allocation granularity does not solve that separate retention problem.

[Design 034](034-typed-output-liveness.md) evaluates cleanup of unreachable typed-output cells. Its measured full-sweep and bounded candidates are not implemented; the current scope and tradeoffs are summarized in [optimization record 094](../../optimizations/logs/094-generated-typed-output-liveness.md).

### Cost

In the earlier benchmark snapshot (Apple M3 Max, min of 6–8 runs), the typed runtime made `ParseValue` 35–55% faster than `Parse`
with a fifth to a third of the memory: JSON (262 KB) 7.2 → 3.3 ms and 12.8 → 2.9 MB, XML 7.5 → 4.0 ms, the
left-recursive calculator 15.1 → 9.8 ms, the outline 4.0 → 2.1 ms; at that time, the Operators Rule calculator used the
general Operators Rule loop and took 6.4 → 5.8 ms. JSON `ParseValue` is faster than `Recognize` (3.8 ms), which builds nothing but runs the
general code. Conversion costs about 6% more than `Parse`.

Direct rules made most of that difference (performance.md, changes 60–62): before them, with every rule run by the
general machinery of rule calls (capture frames and their trail, the evaluation context of actions), `ParseValue` was
about 15% faster than `Parse` (JSON 6.2 ms). A hand-written prototype for JSON that kept captures in Go variables and
built lists directly had taken 4.5 ms.

## Alternatives Considered

- **Statically typed code for every expression** (captures as Go variables of
  their Go types, lists as typed slices, as in the prototype). Direct rules
  take the part of it that paid: captures in Go variables and actions in place.
  Values stay `any`, so actions, memo and general code share one representation.
  Ordinary local cuts, eligible left-recursion leader bodies and eligible
  Operators Rule line matchers have direct paths. Eligible cut-bearing left-recursion
  and Operators Rule bodies use framed direct paths while runtime wrappers retain
  growth, invocation and Operators Rule-selection ownership. Eligible `#recover` bodies
  also use a framed direct path (record 83); unmatched recovery layouts remain
  general. Record 82 adds eligible layouts by reusing the general emitter's
  slot metadata.
- **Converting through JSON.** No generated code, but slower than the parse itself and lossy for joins (the
  member type would have to be decoded from `type`).
- **Exposing typed values from the engine (`engine.Parser`).** Go types cannot be created at run time, so the engine
  can only return `*Node`; typed values are a property of generated code.
- **Sizing every type's first chunk from input length.** Input length does not predict how many values of each
  type will escape. Bounded geometric growth keeps unused types unallocated and limits the first-use cost of rare
  types. Keeping the previous 256-value and 1,024-list-element maximum chunks retains large-output amortization;
  the measured tradeoff is extra allocations while warming up, documented in performance change 74.

## Limitations

- Grammars whose results include CST values convert the tree after the parse, at a small extra cost.
- `ParseValue` is generated for the start rule only (`ParseRule` returns `*Node`).
- Values whose type is not known statically (`node`, `_`, joins with basic members) are `any`.
