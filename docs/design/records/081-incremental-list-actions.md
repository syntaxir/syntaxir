# 081. Incremental List Actions

- **Status**: Accepted
- **Author**: @ornew
- **Date**: 2026-11-28

## Summary

A Document reparse resumes a long repetition and reuses every element that the edit left valid. The action that reads
the list of that repetition, such as `ss:(-ws s:stmt)* => map($ss, (x) => x.$s)`, is still evaluated on every element:
it visits each one and builds a new list of the same length. On a Minilang Document of 100,000 lines, that action
accounts for 15,386 of the 15,780 compute units of a one-digit edit. The units of a reparse therefore grow with the
length of the list, although the parse reuses all but one element.

This record makes list values persistent and chunked inside Documents, and lets an **element-wise** action reuse its
own result on the elements that the repetition reused.

- **Proof.** The compiler proves that an occurrence is element-wise from its action expression. A loaded bytecode
  module is checked against the same rules.
- **Units.** Reuse is normative. A resumed repetition has at most two **reused spans**: the elements it reused before
  the edit and those it reused after it. An occurrence that reuses its result on a span counts 1 unit for it instead of
  the units of its elements.
- **Expected Minilang reparse.** About 398 units for a same-length edit and 248 for a length-changing one.
- **Work.** For a `Parse` without a snapshot or change notifications, the work of a reparse becomes proportional to
  the edit and the reused spans, times the height of the trees. It no longer grows with the length of the list, apart
  from the moves of values after a length-changing edit, which stay as they are.

## Motivation

[Record 157](../../optimizations/logs/157-resuming-projected-repetitions-in-documents.md) made projected repetitions
resume as the repetitions they were written as, and measured what remains. Compiled without actions, a reparse of a
2,000-function Minilang Document counts 52 units; with actions it counts 4,058, that is 2 × 2,000 + 6 more. The
2 × N units are the action of the list rule: `map` visits every element (1 unit each) and builds a list of every
element (1 unit each) ([Compute Units](../../../spec/runtime/parsing.md#compute-units)). The rule that holds the list
spans the edit, so its body is evaluated again. Its repetition resumes and reuses N − 1 elements at no unit, and the
action then counts all N.

The work behaves the same way. Besides the action, a resumed repetition takes one step for each element that it
reuses: it keeps the value of each reused element, merges its expected items, and records the run again with every
element ([Work of a Document Parse](../../../spec/runtime/documents.md#work-of-a-document-parse)). Item 3 of
[Bound of a Document Parse](../../../spec/runtime/documents.md#bound-of-a-document-parse) admits this as the term
R, the number of reused iterations, and names it as one reason why a local edit is not yet fast.

The performance target for Documents ([Strategy](../../strategy.md)) is an edit and reparse at 100,000 lines within
1 ms at the 99th percentile for same-length edits. Its mechanism is "edits and reparses that do not grow with the
document". A reparse whose units and work are proportional to the number of top-level statements does not meet that
mechanism, whatever its constant.

## Goals

- **Units.** After a local edit, the units of a reparse do not grow with the length of a resumed list that an
  element-wise action reads. They count the elements the parse evaluates again, plus 1 for each non-empty reused
  span that an occurrence takes.
- **Same units everywhere.** The units stay exact and normative. They are the same on every backend that resumes
  runs (the three engine backends, generated Go `Parse` and `Document.ParseValue`, and generated TypeScript `parse`
  and `parseValue`) and under every [optimization setting](../../../spec/runtime/optimization-settings.md).
- **Results.** Results do not change: every parse returns what a parse of its text from scratch returns
  ([Reuse](../../../spec/runtime/documents.md#reuse)).
- **Proof in the compiler.** The compiler decides, once and from the action expression, whether an occurrence may
  reuse its result. A loaded module that claims more than the rules allow is rejected. Neither the grammar author nor a
  backend has to follow a convention.
- **Work.** The work of resuming a repetition and of building its list is bounded per reused span, by a logarithm of
  the length of the list, instead of per reused element.
- **Other parses.** Ordinary parses, streams and typed parses outside a Document keep their representation of lists
  and their speed.

## Non-Goals

- **Moves after a length-changing edit** (the term M of the bound). A reused value that holds nodes after the edit is
  moved node by node, as today. Removing that work needs positions relative to an enclosing part, which changes the
  model of values, and is the subject of the next record (Decision 2 in [Decisions](#decisions)).
- **Folds.** `foldl` and `foldr` are not element-wise; see [Alternatives](#alternatives-considered).
- **Lists from elsewhere.** An action whose list is not the list of a resumed repetition is not reused, for example
  `concat($a, $b)` of two lists that other rules returned. Its elements count as today.
- **Typed TypeScript conversion.** `parseValue` of a TypeScript Document converts the whole Node result into typed
  values. That conversion is proportional to the tree today and stays so.

## Design

### Element-Wise Actions

An occurrence of a built-in in an action is **element-wise** when its result on a list is the concatenation of its
results on the elements of the list, each computed from that element alone. The specification defines the rules
below; the compiler applies them after type checking, to the representation that every backend is lowered from, and
marks each occurrence. A verifier of that representation rejects a mark that the rules do not give, so a later pass
cannot add one.

A call `map(L, f)` or `filter(L, f)` is element-wise when all three hold:

1. **`L` is span-tracked.** It is one of:
   - the capture of a repetition of the same rule body that a Document can resume (the repetitions of
     [Runs](../../../spec/runtime/documents.md#reuse-model)), bound by that repetition alone and not by an alternative
     that can bind it to another value;
   - the result of an element-wise `map` or `filter` of a span-tracked list in the same action.
2. **`f` reads only its own parameter.** `f` is a lambda of one parameter whose body reads nothing but that
   parameter, constants and the parameters of lambdas nested in it: no capture of the enclosing rule, no Operators
   Rule local, no variable of the grammar.
3. **Built-ins apply only to that parameter or to values built in the body.** Every built-in in the body of `f` is one
   the language defines on values: `list`, `concat`, `map`, `filter`, `foldl`, `foldr`, `len`, `text`, conversions,
   casts, constructors, tuples and the scalar operations.

The action language has no state and no effect other than a run-time error. A lambda that satisfies rules 2 and 3
therefore computes, for one element value, one result or one error, whatever else the parse has done.

Only occurrences outside every lambda body are element-wise. An occurrence inside a lambda runs once for each call of
that lambda, and one kept result per occurrence cannot stand for all of them. So in the rule `try_stmt` of the Python
grammar (`testdata/grammars/python/python.sxir`), the `map` of `$xs` inside the lambda of the `foldl` counts every
element of `$xs` on each call, whatever its list. (There its list is not span-tracked either: the element of the
repetition calls `clause_sep`, which reads a variable, so no Document resumes it.)

An element that a repetition reuses has the same value as in the parse that recorded it: the same nodes, unchanged
except for the positions that a move shifts. So the result of `f` on a reused element is the result recorded for it,
with one exception. When the body of `f` reads a position (`.Start` or `.End` of a node), its result on an element
that an edit moved is not the recorded one. The analysis records this: such an occurrence is element-wise and **reads
positions**.

A `map` whose element has no range of its own builds over the build range instead. The values that `f` builds for an
`int`, `string`, `bool` or `nil` element take the build range in effect where `map` is called, the range of the rule
body ([Value and Range Details](../../../spec/language/actions.md#value-and-range-details)), and any edit that moves
an end of that range, a same-length edit included, changes them. The analysis records this too: an element-wise `map`
whose lambda's parameter type admits an `int`, a `string`, a `bool` or `nil` **reads the build range**. A `filter`
returns its elements as they are and never reads it, and a lambda nested in a `map` over node elements uses the range
of the outer element. (Amended 2026-11-30: the record first reused such an occurrence's result whenever the edit kept
the length of the text, or shifted it with its part, which gives the wrong ranges when the end of the rule body moves;
see [record 082](082-relative-positions-of-reused-values.md#amendment-to-record-081).)

`text` reads the input of the element, which a reused element has not changed, so it does not read a position in this
sense, as in [position-free evaluations](../../../spec/runtime/documents.md#reuse-model). A run-time error of `f` on
an element ends the parse, so a kept result never comes from an element on which `f` failed.

`concat` is not reused, since its arguments differ between occurrences, but it takes each reused span of a
span-tracked argument whole, without visiting its elements.

A projected `map` reads the list only as one field of each element
([Projected Repetitions](../implementation/projected-repetitions.md)). It is the identity on the list of
projected values, which is span-tracked, so it is element-wise with the same spans as the `map` it replaces.

The marks are static and conservative: a span-tracked list has spans only when its run resumed a record. Some
repetitions keep no record, and their lists never have spans, so their actions count every element as today:

- a run of fewer than 16 iterations;
- a repetition whose element has a predicate, calls a rule that reads variables or writes a capture to an enclosing
  scope;
- a run that recovered errors, read the result of a growth or reached an insertion;
- a repetition inside a lookahead or a `skip`.

### Value-Free Twins and Memo Identity

[Evaluations of Rules](../../../spec/runtime/parsing.md#evaluations-of-rules) makes the choice between a rule and its
value-free twin part of the cost: the two have memo entries of their own, and which of them a call evaluates is fixed by
the grammar. This record changes no such choice, and it places spans and kept results so that they never cross from one
to the other:

1. **Kept results exist only where values are read.** An element-wise occurrence is in the action of a rule, and only
   a rule without an action has a twin. So a rule that keeps results has no twin, and a twin body keeps none.
   Operators Rules, which have no twin either, keep none in this record: an occurrence in the action of an Operators
   Rule line is not element-wise in v1 (see [Limitations](#limitations-and-open-questions)).
2. **A span comes only from a walk with values.** A span-tracked list is a capture, and a capture builds the value of
   what it captures, in a rule and in a twin alike. Its repetition is therefore walked with values. The record of a
   walk without values holds no elements, no parts with values and no kept results. As
   [Run Sites](../../../spec/runtime/parsing.md#run-sites) already states for records, a walk with values never takes
   it. A twin and its rule walk the same run sites, but neither keeps results there, since neither has an action that
   could. Kept results are read only by the occurrences of the action that stored them.
3. **Calls in a span keep their identity.** Inside the element of a span-tracked repetition, a call evaluates the rule
   or its twin as [Evaluations of Rules](../../../spec/runtime/parsing.md#evaluations-of-rules) decides:
   - a call inside a capture evaluates the rule;
   - a call outside one in the element (in a rule with an action, whose body runs value-free outside its captures)
     evaluates the twin;
   - a call inside a discard, a lookahead or an `#atomic` evaluates the twin, as anywhere else.

   Reusing an iteration replays it and answers no memo lookup of these calls: a reuse counts no unit
   ([Runs](../../../spec/runtime/documents.md#reuse-model)). Reusing a kept result calls no rule at all, since `f` is
   a lambda over values: it never evaluates a rule or a twin.

The units claim of this record rests on that choice being normative, and the section
[Evaluations of Rules](../../../spec/runtime/parsing.md#evaluations-of-rules) makes it so. The section, not this
record, states which rules have a twin and
which calls evaluate it. Among the places whose value is not used, it names the element of a projected repetition,
the operand lines of an Operators Rule that have an action, and the bodies of rules with an action. Value-free rule
bodies, value-free Operators Rule lines and projected repetition values are thereby semantics defined by the
specification, with no settings. This record keys spans and kept results to the value-reading copy under that rule:
a twin body keeps none. Its units claim covers every setting that the registry keeps, since none of them changes which
of a rule and its twin a call evaluates.

### Parts and Reused Spans

The run of a repetition that resumes a record ([Runs](../../../spec/runtime/documents.md#reuse-model)) is a sequence
of **parts**, in order:

1. the recorded iterations it reuses from the first on;
2. the iterations it evaluates;
3. the recorded iterations it reuses after the edit, shifted by δ;
4. the iterations it evaluates after them.

A whole resumption is one part of reused iterations. A part may be empty, and parts are never merged: when the run
evaluates no iteration between the two reused parts, they stay two parts.

The **reused spans** of a span-tracked list are its non-empty reused parts:

- **The list of a run.** Its reused spans are its non-empty parts 1 and 3. An empty part is not a span and counts
  nothing.
- **A derived list.** The result of an element-wise occurrence has one part for each part of its operand. Each part
  holds the results of that part's elements: for `map` exactly as many, for `filter` those it keeps. A part of the
  result is reused when the occurrence reused its result on the operand's part; otherwise it is evaluated. The reused
  spans of the result are its non-empty reused parts. A `filter` that keeps nothing of a span leaves an empty part,
  which is not a span of its result.

An element-wise occurrence **reuses its result on a span** of its operand when both hold:

- **Kept result.** The record that the run resumed holds the occurrence's result on the iterations of that span (see
  [Reuse Keys and Invalidation](#reuse-keys-and-invalidation)).
- **Positions.** The span is part 1, or the edit did not change the length of the text, or the occurrence does not
  read positions and the iterations of the run are position-free. The last case is the condition under which the run
  itself shifts the iterations.
- **Build range.** The occurrence does not read the build range, or the build range that its record kept, shifted by
  the distance at which the parse places the span, equals the build range in effect now. The record keeps the build
  range of the parse that built the result, and a part that fails the comparison is evaluated again; the comparison is
  two integers per part. A chunk of the result carries a flag when one of its elements took the build range, and its
  cached summary of ranges leaves those values out; the hull of the list joins the build range in effect when a chunk
  carries the flag. (Amended 2026-11-30, with record 082.)

The occurrence then takes its result on the span from the record, and evaluates `f` only on the elements of the
other parts. The record keeps, for each part of a result, the number of elements of the operand that it came from,
so a part is found by the index of the iterations for `filter` as for `map`. The result is the concatenation, in
order, of the parts. It is the same list that the occurrence returns on the whole list.

If an occurrence reuses its result on only one of two spans (an occurrence that reads positions, after a
length-changing edit), the other span is evaluated. In the result that part is an evaluated part, not a span, so the
occurrences that read the result count its elements.

### Compute Units

[Compute Units](../../../spec/runtime/parsing.md#compute-units) gains one row, and two rows change:

| Event | Units |
|:--|:--|
| A value that an action, a predicate or a binding builds | 1 for each element of a list and each byte of a string that it builds; a list that takes a reused span whole counts that span as below, not its elements |
| A built-in function that visits the elements of a list (`map`, `filter`, `foldl` and `foldr`) | 1 for each element it visits; a `map` or a `filter` that reuses its result on a reused span visits none of the elements of the span |
| A reused span (a non-empty reused part of a resumed list, [Runs](../../../spec/runtime/documents.md#reuse-model)) that an element-wise `map` or `filter` reuses its result on, or that a `concat` takes whole, in a [Document](../../../spec/runtime/documents.md) parse | 1 for each span; an empty part counts nothing |

How a chain counts:

- Each occurrence counts 1 for each span of its operand that it reuses its result on, and the usual units for the
  elements of its other parts.
- Spans are not inherited across empty parts. For `map(filter(map($ss, f), g), h)`, suppose a run has one span on
  which `g` keeps nothing. The inner `map` counts 1 and `filter` counts 1. The result of `filter` has an empty part
  there, which is not a span, so `h` counts nothing for it: no unit and no visit.
- `concat` counts 1 for each span of each span-tracked argument, and its other elements as today.

The specification also gains:

- **Element-wise occurrences.** The definition, with the three rules of
  [Element-Wise Actions](#element-wise-actions).
- **Compute Units, paragraph on Documents.** "An element-wise `map` or `filter` that reuses its result on a reused
  span of its operand counts 1 for the span instead of the visits of its elements and the elements of its result, and
  a `concat` that takes a reused span of its argument whole counts 1 for it instead of its elements. An empty part is
  not a span ([Runs](../../../spec/runtime/documents.md#reuse-model))."
- **[Cost](../../../spec/runtime/parsing.md#cost) list.** Under the size of the values that actions build: "the
  reused spans that an action takes in a Document parse, one each".

Projected and fused forms count the same as the forms they replace:

- A projected `map` that reuses a span counts 1, as the `map` of the lambda does.
- The fused form of `concat(list(...), map(...))` builds no list for the `map`. It counts what the unfused form counts:
  1 for each element it pushes outside the spans, and 1 for each span the `map` reuses and the `concat` takes. The
  unfused form counts the same 1 + 1 for the span, so the fused form counts 2 for it.

**Item 1 of the bound, U ≤ U₀, still holds.** A span is non-empty. The parse from scratch, which has no spans,
counts at that occurrence at least 1 for each element of the span:

| Occurrence | Units from scratch, for a span of L elements |
|:--|:--|
| `map` | 2L |
| `filter` | at least L, for the visits |
| `concat` | L |

The span counts 1, so the inequality holds occurrence by occurrence along a chain. An empty part counts 0 on both sides.

### Documents: Runs, Work and Bound

[Runs](../../../spec/runtime/documents.md#reuse-model) gains, after *Resuming*:

> *Parts and reused spans.* A run that resumes a record has four parts, possibly empty and never merged: the recorded
> iterations it reuses from the first on, the iterations it evaluates, the recorded iterations it reuses after the
> edit, and the iterations it evaluates after them. A whole resumption is one part. Its reused spans are its non-empty
> reused parts. A record also keeps, for each element-wise `map` or `filter` of the list of the repetition, its result
> on each part of the iterations of the record ([Compute Units](../../../spec/runtime/parsing.md#compute-units)). Such an occurrence reuses
> its result on a span when the record holds that result, and the span precedes the edit, or the edit did not change
> the length of the text, or the occurrence reads no position and the iterations are position-free. It evaluates its
> function on the elements of its other parts. A record that a parse drops drops the results it keeps.

[Work of a Document Parse](../../../spec/runtime/documents.md#work-of-a-document-parse): the operations on runs
change from steps per iteration to steps per span. With L the number of iterations of the record and E the number of
distinct expected items of the grammar, each of these takes at most c · E · log₂(L + 2) steps:

- finding the last recorded iteration that the run reuses before the edit, and merging the expected items of the
  iterations before it, which each part of a record keeps merged at its farthest failure;
- the search for the recorded iteration after the edit at which the run resyncs, and the check that every recorded
  iteration from there on examined only slots at or after b. Both use a cursor that only moves forward, and the parts
  of a record answer them by the least slot that their iterations examined;
- keeping the values of a reused span, taking the result of an occurrence on it, and taking a span whole in `concat`;
- recording the run when it ends, which shares the parts of the reused spans with the record it resumed.

Appending an evaluated iteration to the run or to the result of an occurrence takes amortized constant
steps, and at most c · E · log₂(L + 2) for any one of them: a builder cuts a leaf after every 32 elements, as
[Persistent Chunked Lists](#persistent-chunked-lists) describes. Finishing a builder or joining it to a
span takes c · E · log₂(L + 2). The list of the run copies the values of the evaluated iterations when the run ends,
one step for each, as the end of every repetition that builds a list does. A shift of the iterations after the edit is recorded once for the part that holds them,
not for each iteration. The values of those iterations are still moved node by node when a length-changing edit
shifts them (Moves).

A node can be reachable both from an iteration and from a kept result, as when `f` returns its parameter `x`. Such a
node is moved once in a parse: the move is the generation-stamped move of today, which visits no node that the parse
has already moved.

The move of a kept part after a length-changing edit counts toward M as follows:

- **Nodes with a range.** These are the nodes that the [language](../../../spec/language/actions.md) gives a range:
  string, tuple and list nodes, recovered values and named node types, all built by the parse of the element and not
  by `f`. The move shifts each of them once, and M counts each distinct one, with its children and fields, as today.
- **Values that `f` builds.** They take their ranges from the element, as
  [Value and Range Details](../../../spec/language/actions.md#value-and-range-details) gives them. A struct without
  node fields, and the value node of an `int`, `string` or `bool` that `f` returns, have the range of `x` when `x`
  has one. A list, tuple or struct covers the ranges that its elements and node fields add. The move shifts each of
  them once with the element, passing through it to reach the nodes it holds.
- **The change to M.** The definition of M in [Bound of a Document Parse](../../../spec/runtime/documents.md#bound-of-a-document-parse)
  is made exact to include those passes. M becomes the sum of one plus the number of children, elements and fields of
  each distinct value that P moves, copies or passes through to bring a reused value up to date. An empty node is
  counted once however often it is copied.
- **Parts that need no move.** A kept part needs no move where the target holds no range for it: the `int`,
  `string` and `bool` elements of a typed list, which have no value node. Every other value of a kept part has a
  range that follows its element.

The `ResumedElements` statistic still counts the reused iterations, which the parse knows from the lengths of the
spans.

[Bound of a Document Parse](../../../spec/runtime/documents.md#bound-of-a-document-parse) keeps items 1 to 3 and
gains item 4. Let S be the number of reused spans that P's occurrences and runs take, and n the length of the text.

1. **Units, U ≤ U₀.** Shown above.
2. **Work, items 2 and 3 as they stand.**
   - Each operation on a span takes at most c · E · log₂(L + 2) steps, where L is at most R plus the iterations it
     evaluates.
   - Each such operation replaces at least one step per reused iteration of the current bound, and
     log₂(L + 2) ≤ c · (L + 1).
   - So the work of P stays within c · (U + M + R + D + J) and c · (U₀ + J), with c depending on the grammar through
     E, as before.
3. **Work after local edits (new item 4).** The work of P is at most c · (U + M + D + J + S · log₂(n + 2)), with c a
   function of the grammar (E among it) and the backend. This holds for a `Parse` without a snapshot and without
   change notifications, whose capture lies outside the bounds ([Snapshots](../../../spec/runtime/documents.md#snapshots)).
   - Each span costs c · E · log₂(n + 2) steps, whatever its length.
   - Every other step of a run is charged to an evaluated iteration, which counts at least one unit.
   - Each run has at most two spans. Each occurrence takes at most as many spans as its operand has. A run and its
     occurrences belong to an evaluated rule body, which counts its call and holds at most a constant of the grammar of
     repetitions and occurrences. So S ≤ c · U.

A sketch of the remaining argument:

- **Height.** Every leaf but a root leaf holds 16 to 32 elements, and every inner node but the root 16 to 32
  children. So a chunked list of height h ≥ 2, counted in levels with the leaves, has at least 2 · 16^(h−1) elements,
  and h ≤ 1 + log₁₆(L / 2) for L ≥ 2. That is at most four levels for up to 65,536 elements and at most eight for up
  to 2³¹ − 1, the largest input.
- **Splits and joins.** Splitting at an index and joining two lists copy at most four nodes per level: the node on
  the path, the sibling that rebalancing takes entries from or merges with, and the two halves of a split. They keep
  the fill (see Rebalancing under [Persistent Chunked Lists](#persistent-chunked-lists)), on which Height rests.
- **Summaries.** The summaries of a part of a record are a fold of an associative operation: minimum, maximum, and
  the union of the expected items at the greatest farthest failure, with a shift applied to the positions of a part.
  The union holds at most E items, so a path from the root answers a query of a prefix or a suffix of the record.
- **Cursor.** The search after the edit moves its cursor only forward, so its steps are at most the number of
  evaluated iterations plus one descent.

The paper proof of item 4 belongs with the proofs of the specification; it is not part of this record.

The paragraph after the items, which begins "Item 3 bounds the work by U, M, R, D and J" and says "Today they need
not", names R as "a resumed repetition takes each reused iteration and builds the list of its values again with every
element". It becomes:

> Item 3 bounds the work by U, M, R, D and J, and item 4, for a `Parse` without a snapshot or change notifications,
> replaces R by the reused spans. A reparse after a local edit is fast only if U, M, D, J and the spans stay small,
> and the Reuse Model and the model of values decide that, not this section. Today they need not: a length-changing
> edit moves every later value that P reuses (M); the dropped entries after an edit are evaluated again (U); and a
> text that crosses the pieces of an edited text is copied, so that a parse after each edit that takes such a text,
> the text of the whole result for one, copies up to the whole text (J). A resumed repetition and the element-wise
> actions on its list take each reused span in steps logarithmic in its length, not each reused iteration.

The paragraph on the backends that the bounds hold on says that item 4 excludes generated Go `ParseValue` of a
Document. In the list that follows "Until the bounds are implemented", the item "the search in a recorded run of the
previous parse, which passes the recorded iterations of that parse" is removed, since the search becomes logarithmic
in the record.

### Persistent Chunked Lists

In a Document parse, two kinds of list are **chunked lists**: the list of a repetition whose run the Document
records, and the result of an element-wise occurrence on it. A chunked list is a balanced tree whose leaves are all
at the same depth: its leaves hold consecutive elements, and its inner nodes hold children and the number of elements
below each.

- **Fill.** Every leaf but a root leaf holds 16 to 32 elements, and every inner node but the root holds 16 to 32
  children. A root inner node holds 2 to 32 children, and a list of fewer than 16 elements is a single root leaf.
- **Rebalancing.** Every split and join restores the fill on the nodes it copies, from the bottom up:
  - a node with more than 32 entries is split into two halves, each with at least 16;
  - a node with fewer than 16 entries, other than the root, takes entries from an adjacent sibling, or merges with
    it when the two together hold at most 32;
  - a root inner node left with one child is replaced by that child.

  Each of these touches the node and at most one sibling at its level, so a split or a join copies a bounded number
  of nodes per level. Joining two lists of different heights descends the taller one along its edge to the height of
  the other, joins there and rebalances upward. Nodes off the copied paths are shared unchanged, and they already
  hold the fill.

- **Sharing.** A chunked list is immutable once built, so two lists share every chunk that holds the same elements.
  The list of a resumed run shares the chunks of its spans with the list of the record it resumed. Splitting at the
  end of a span, or joining the parts, copies only the path from the root to that point.
- **Ownership.** Every node of a list or a record owns the array of its entries: a split or a join that keeps some
  entries of a node copies them. A piece that the join copies into another node needs no copy of its own. A node that
  referred to a part of a longer array would keep the entries beside it, each with all that it holds, after an edit
  removed them. So a chunked list or the tree of a record refers to nothing but its own elements and nodes, whatever
  edits led to it. By the fill, its nodes are at most a constant times its elements, which holds for the storage of a
  tree after any number of edits as after the first parse. The cost is a copy of at most 64 entries for each level of
  a split or join.
- **Records.** A record keeps the iterations of its run in a tree of the same shape. Each part of the tree carries
  the summaries above: the least slot examined, the greatest slot examined, the merged farthest failure, and positions
  relative to the part, so that a shift is one change per part.
- **Building.** A run builds the tree of the iterations it evaluates while it evaluates them, whether or not it
  resumes a record, so no later step converts a record of any length:
  - The run holds the last evaluated iterations in an array. When 64 of them are there and another one comes, the
    first 32 become a leaf with its summary, and the array keeps the rest.
  - The leaves wait in a row, and so do the nodes of each height above them. A row that holds 64 nodes when another
    one comes gives its first 32 to a node of the next height. So an iteration moves at most 64 entries of each
    height, and an amortized constant in all.
  - At the end of the run, every row under another holds 33 to 64 entries, and fills two or three nodes of the
    next height. The end of a run therefore takes steps logarithmic in its length for the tree.
  - A run of at most 32 iterations stays the array of its elements in the record. The first search of a run that
    resumes the record makes the one leaf of it, and the record keeps the leaf.
  - The list that a run returns in the tree of the parse is a flat list when the run reused no iteration. The record
    keeps its values in a chunked list of its own when the run has more than 32 iterations.
- **Other lists are flat.** Every other list is the flat array of today: in every parse outside a Document, and in a
  Document for repetitions that are not recorded. Every operation that builds a list from a flat list builds a flat
  one. A Document chooses a chunked list only where a span can come from, so an ordinary parse pays nothing.

How the values are seen:

- **Go `Node`.** `Len`, `Elem` and `Elems` read the elements of either form.
  - `Len` takes constant time.
  - `Elem(i)` descends the tree, at most four levels for a list of up to 65,536 elements (see Height in the sketch of the bound).
  - `Elems` iterates in constant time per element.
  - `Clone`, `MarshalJSON` and the snapshots of a Document read the elements in order, and produce the same output as
    for a flat list.
  - A tree that an earlier parse returned keeps its chunks, which no later parse changes. The nodes they hold move as
    they do today ([Parsing](../../../spec/runtime/documents.md#parsing)).
- **TypeScript `Node`.** `children` stays an own, enumerable property of the node, at its place in the key order
  (Decision 3 in [Decisions](#decisions)).
  - **Accessor.** For a chunked list, `children` starts as an own, enumerable, configurable accessor.
  - **First read.** It builds the array from the chunks once, keeps it, and replaces itself with a writable data
    property that holds that array. Every later read returns the same array.
  - **Assignment.** An assignment before the first read replaces the accessor with a data property holding the
    assigned value, as an assignment to a data property would.
  - **Frozen nodes.** On a node frozen before the first read, the accessor stays, and returns the array it keeps.
  - **What the reader sees.** `JSON.stringify`, `Object.keys`, `Object.entries`, spread, `structuredClone` and
    deep-equality checks read the property through its getter. They see the same keys, in the same order, and the
    same values as for a flat list.
  - **What can tell the difference.** The property is a different kind of property until it is first read. This is
    visible through `Object.getOwnPropertyDescriptor`, `Object.getOwnPropertyDescriptors`, and checks of frozenness
    or writability on a node frozen before the read. The record does not claim that the difference is invisible.
  - **Reading the list.** The parse itself reads the chunks. Building the array is not part of the cost or the work of the parse, as
    materializing a text value as a host string is not ([Cost](../../../spec/runtime/parsing.md#cost)).
  - The first read of `children` of a chunked list costs time in proportion to its length, after each reparse that
    built the list. Like the capture of a Snapshot, it lies outside the bounds of a Document parse: it is the work of
    the reader.
  - A reused value whose position an edit moved is copied by the TypeScript runtime, as today. A copy keeps the
    chunks of the copied list and copies the nodes they hold.
- **Typed Go values.** Typed values are slices with capacity equal to their length, built by typed code that does not
  run in a Document's Node parse.
  - `ParseValue` outside a Document is unchanged.
  - `Document.ParseValue` keeps a typed memo and runs of its own, which it reuses and resumes as `Parse` does. Its
    lists are typed slices, so it builds no chunked list, and it counts the units that `Parse` counts.
- **Typed TypeScript values.** `parseValue` of a Document converts the Node result into arrays and objects. It reads
  the chunks of a chunked list in order, produces the same values as for a flat list, and counts no unit.

### Reuse Keys and Invalidation

A kept result is found through the record and the occurrence:

- **The record.** A run resumes the record by its own key: the repetition, its position, and the generation of the
  parse that stored it.
- **The occurrence.** Its identity within the record. Nothing else keys the result: the element values are those of
  the record's iterations by construction, and the occurrence reads nothing else.

A kept result is valid exactly as long as the record that holds it, and its validity changes in three ways:

- **Dropped with the record.** By a batch, `ResetHistory`, the edit that finds 65,536 edits in the log, a parse that
  does not complete, a memory limit that drops what the Document retains, or a second edit before the next parse
  ([Edits](../../../spec/runtime/documents.md#edits)).
- **Replaced by a resuming parse.** A parse that resumes the record replaces it with the record of its own run. For
  each occurrence that ran on the new run, the new record keeps the parts of its result on the spans it reused and its
  results on the evaluated elements. For an occurrence that did not run on it, the new record keeps nothing.
- **Never kept.** If the rule evaluation failed after the run, so that the action did not run, the record keeps no
  result for that action, and the next parse evaluates it on every element.

### Memory Accounting

A memory limit can drop what a Document retains, and dropping a record drops its spans. So the retained bytes of
records, kept results and chunked lists must not depend on how chunks are shared. Otherwise the default
representation and its reference control (see [Classification](#classification)) would drop history at different
parses, and their units would differ.

The memory count ([Memory Limit](../../../spec/runtime/parsing.md#memory-limit)) therefore counts these logically, as
the flat form would hold them. This applies both to the storage a parse takes into use and to the retained bytes of a
Document ([Parsing](../../../spec/runtime/documents.md#parsing)):

- **Chunked lists.** Each chunked list value that the parse builds, the list of a resumed run and the result of an
  element-wise occurrence alike, counts one list slot for each of its elements when it is built. That is as many as
  the flat list of the same elements, whether its chunks are new or shared with other lists. The reference control
  counts its flat lists by the same rule, even where its flat list shares a recorded suffix without a copy. A list
  that the Document retains counts its elements once, however many records and results hold it.
- **Records.** Each recorded iteration of a record counts at the size of an iteration of the flat record.
- **Kept results.** Each element of a kept result counts one list slot.
- **Values in kept results.** The values that a kept result holds and that `f` built count as other retained values
  are counted.

The tree nodes of chunked lists and records, the sharing of chunks, and the summaries count nothing. The logical count
of a list is known from its length, so counting it takes constant time. `EstimatedBytes` reports the physical storage,
which is approximate and no limit.

With this accounting, two configurations drop history on the same parse, and a test checks it with a memory limit
close to the retained bytes:

- the three engine backends, which share the runtime;
- the default build and its reference control.

The counts of the rest of a Document, such as its memo table, still depend on the backend and the artifact, as
[Memory Limit](../../../spec/runtime/parsing.md#memory-limit) states. See [Limitations](#limitations-and-open-questions).

### Bytecode and Loaded Modules

A compiled grammar carries the marks and the operations on kept results, so a loaded module resumes the same spans
and counts the same units. [The bytecode specification](../../../spec/bytecode/README.md) changes as follows, with a
new instruction-set version, the one after that of the current bytecode:

- **Action code gains two instructions.**
  - `SPANS`: given the span-tracked list a[A] and the occurrence B, s[D] holds the elements of the parts that the
    occurrence evaluates. It takes the kept parts, and counts 1 compute unit for each span it reuses.
  - `SPANJOIN`: builds the result of the occurrence from its kept parts and the elements gathered for the other
    parts, and keeps the result in the record.
  - The counted loop over s[D] between them is the body of `f`, as for an unmarked `map` or `filter`.
- **The action table gains, for each occurrence:**
  - whether it is a `map` or a `filter`;
  - whether it reads positions;
  - whether it reads the build range (amended 2026-11-30);
  - its operand: a capture slot, or the result of another occurrence of the same action code.
- **`concat` taking a span** uses `PUSHALL` on a span-tracked operand. It pushes each span as one piece and counts
  1 for it.

Load-time validation re-derives the marks from the action code and the Flow bodies, as it checks plain rules today. It
rejects a module that breaks any of these:

| Rule | Check |
|:--|:--|
| V1 | The operand of a `SPANS` is either the result of another `SPANS` occurrence of the same action code, or the `CAP` of a capture slot. Such a slot is written in the Flow body of the rule only by the value of one repetition that `RESUMESTART` names. |
| V2 | The loop body between `SPANS` and `SPANJOIN` reads no `CAP`, `VAR` or `LOCAL` instruction. It reads no register defined outside it but the loop's list, element and index, and the constants and pools. The index and count registers of the loop are read only by the `ITEMAT` that loads the element, the `KEEP` that gathers it (both on the loop's list) and the `ENDLOOP`. |
| V3 | The occurrence's reads-positions bit equals whether the loop body has a `MEMBER` whose member kind reads a position. Its reads-build-range bit equals whether it is a `map` whose element type admits an `int`, a `string`, a `bool` or `nil` (amended 2026-11-30). |
| V4 | `SPANS` and `SPANJOIN` pair up, in order, around one counted loop, with the same occurrence, and a `filter` occurrence's loop gathers through `FILTER` and `KEEP` only. |
| V5 | Only a module of the Document mode has `SPANS`. The occurrence numbers are in range and distinct within an action code. |

`map($ss, (x) => x.$s + $other)`, marked by a stale or hand-built module, reads `CAP` of `$other` in its loop body and
fails V2. A module whose loop body computes with the index, through `ADD`, `LT`, `EQN`, or an `ITEMAT` of another list,
also fails V2.

The index is forbidden rather than keyed. The position of an element in the list changes whenever an earlier part
changes its number of elements, not only after a length-changing edit. A result keyed by the index would therefore be
dropped for every element after any such part, and the language has no lambda that could read the index: `map` and
`filter` pass one parameter, the element. Rule 2 already makes the compiler emit no such read, so forbidding it costs
nothing and makes the result of an element depend on its value alone. Each rule has a negative test with a module built by hand that breaks only that rule.

### Classification

Under [record 080](080-optimization-management.md), the record has two parts:

- **The specification part.** Element-wise occurrences, parts, spans, their units and their reuse conditions are
  normative. They are not a mechanism and have no setting, since a setting cannot change units. The element-wise
  analysis is the compiler's implementation of that definition, so it is not bisected either.
- **R190, Chunked Document Lists and Run Records.** The representation and the work are a separable runtime
  mechanism: chunked lists, records as trees of parts with summaries, and kept results as shared parts.
  - **Classification:** optimization.
  - **Reach:** closure, recursive VM, iterative VM, Go Node and TypeScript Documents.
  - **Control:** a reference control, the build tag `sxir_reference_flat_document_runs`. It keeps flat lists,
    per-iteration records, and kept results as flat arrays aligned with the iterations. It computes the same parts,
    spans and units with a step per reused element. The tag selects the flat form in the engine, in the Go library
    and in the TypeScript library that the generator embeds, so the same source is compared on every backend.
  - **Parity:** the parity tests of a reference control compare printed configurations, results, statistics and
    units across the two builds.
  - **Why no setting:** the choice is made in the runtime libraries, and a setting would add a test on the default
    path.

### Every Backend

The analysis and the marks are made once, before lowering, and every backend lowers the same occurrences:

- **Engine closure backend and both VMs.** They share the runtime state of runs and the value model of Go, so they
  share the chunked list, the tree of a record and the kept results. Each lowers a marked occurrence into the
  operations above; the VMs run `SPANS` and `SPANJOIN`.
- **Generated Go.** It prints the same operations from the same lowered program. It uses the chunked list and the run
  records of its runtime library, which is the engine's.
- **Generated TypeScript.** Its runtime library implements the chunked list, the tree of a record and the kept
  results with the same parts, spans and units.
- **Without limit controls.** A parser generated without limit controls counts no units, and reuses the same spans.

The units are the same on every backend by construction, since parts, spans and the conditions of reuse are facts of
the Reuse Model and of the marks.

### Expected Results

These are expected values, computed from the measurements of record 157 and the items above. They are not measured.

The reparse of the 2,000-function Minilang Document after a one-digit edit evaluates one element of the top-level list
again, which counts 2 units in the action, and reuses two spans, which count 1 each:

| Edit | Units before | Units expected | Resumed | Memo hits |
|:--|--:|--:|--:|--:|
| Same length | 4,058 | 62 | 1,999 | 31 |
| Length-changing | 4,059 | 63 | 1,999 | 31 |

The Minilang Document of 100,000 lines (7,693 functions), averaged over the 200 edits of record 157:

| Edit | Units before | Units expected | Reused iteration steps before | Work of the spans expected |
|:--|--:|--:|--:|:--|
| Same length | 15,779.6 | 397.6 | 7,692 | a descent of at most four levels for each operation |
| Length-changing | 15,630.1 | 248.1 | 7,692 | the same, plus the moves of the values after the edit |

Each expected value of units subtracts the 2 × 7,693 units of the action of the list rule, then adds 2 for the
element it evaluates and 2 for the spans. An edit in the first or the last function has one span, so the averages are
upper estimates by less than one unit. The memo hits stay 46.0 and 50.9, and the resumed elements stay 7,692.

For a same-length edit, the work of a `Parse` then no longer grows with the number of functions, except by the height
of the trees. A length-changing edit still moves every node of the values after the edit. That work is proportional
to the rest of the tree and dominates the reparse; this record does not change it. Timing waits for a measurement
window, and the optimization log of R190 reports it.

## Decisions

These decisions were made on 2026-11-29. This section records the options considered and the reasons for the
choices made.

### 1. A Reused Span Counts One Unit

The span count depends on the history of the Document, as memo hits do, and the units already depend on that history
through them.

- **Adopted:** 1 unit for each non-empty reused span. This is consistent with a memo hit, which counts its call.
- **Rejected:** 0 per span. It also keeps U ≤ U₀, but it would make the reuse of an action the only reuse that counts
  no event.
- **Rejected:** 1 per chunk. It would make the chunk size normative, and its units would grow with n / 32.
- **Rejected:** per element, as before. It does not meet the goal.

### 2. Relative Positions Get the Next Record

The moves after a length-changing edit (M) are the remaining work that grows with the document. Removing them needs
positions relative to an enclosing part, read through the accessors of nodes. That changes the Go and TypeScript
`Node` models and the moves.

- **Adopted:** a separate record, the next one after this one. This record lands on its own, and each review covers
  one change of the model.
- **Rejected:** folding it into this record. That would double the scope and the risk of one change.
- **Rejected:** deferring it until after the release. The stretch target for length-changing edits would stay unmet.

### 3. TypeScript `children` Is a Lazy Own Accessor

For a chunked list, `children` is an own accessor that becomes a data property on its first read
([Persistent Chunked Lists](#persistent-chunked-lists)). The choice is visible to users, since it decides what
property descriptors show.

- **Adopted:** the lazy own accessor.
  - It keeps the work of a reparse within item 4.
  - It gives the same keys and values to every reader of values.
  - It differs only for readers that inspect property descriptors before the first read, and it stays an accessor
    on a node frozen before that read.
- **Rejected:** an eager array at the end of each parse. It differs from a flat list in nothing observable. But every
  reparse would build an array of every element of each chunked list it returns, which is the per-element work this
  record removes, so TypeScript Documents would not meet item 4.
- **Rejected:** a `Proxy` over an array. `Array.isArray` holds for it and its reads are lazy per element. But
  `structuredClone` rejects a proxy, and every read of the array goes through traps, which slows readers that never
  edit.

### 4. Moved Elements Are Reused After a Length-Changing Edit

- **Adopted:** reuse in v1, decided on design merit since it trades no user-visible behavior.
  - The run already reuses those elements after a shift.
  - An occurrence that reads no position gives the same result on them.
  - The reuse condition above covers the occurrences that read positions.
- **Rejected:** leaving them out. Length-changing edits would stay at 2N units, for no gain in correctness.

## Alternatives Considered

- **One unit for each reused chunk.** It needs no spans, but its units grow with n / 32. The size of chunks and the
  rule that splits and merges them would also become normative, so the representation could not change without
  changing the units. Rejected: spans are already facts of the Reuse Model, and their number does not grow with the
  list.
- **Counting nothing for a reused span.** It keeps U ≤ U₀ as well. Rejected for consistency with the memo: a memo hit
  counts its call, so the reuse of an action's result on a span counts 1.
- **Keeping the result of an action for each element in the record.** It is simpler and gives the same units, but
  its work is a step per reused element, the term R that this record removes. It stays as the reference control.
- **Chunked lists in every parse.** One representation everywhere, but an ordinary parse would pay for the tree on
  every list and every access, with no reuse to pay for it. Rejected: the choice is made where a span can come from.
- **A persistent list type in the typed Go and TypeScript APIs.** It would carry the sharing to typed values. But it
  replaces `[]T` and arrays, which users index, range over and pass to the standard library, and it breaks the
  guarantee that every slice of a result has capacity equal to its length. Rejected.
- **An eager TypeScript `children` array, or a `Proxy`.** Rejected; see Decision 3 in [Decisions](#decisions).
- **Reusing folds.** `foldl` and `foldr` could reuse a prefix when their function is associative with an identity.
  The language declares neither, and proving it from an arbitrary lambda is not decidable in general. Rejected: `map`
  and `filter` cover the lists of statements and arguments, and a fold stays a visit per element.
- **Lambdas that read captures of the enclosing rule.** A reuse would be keyed by the values of those captures. But a
  capture of a rule evaluated again is a new value, so the key would rarely match, and comparing values costs in
  proportion to their size. Rejected: such a lambda is not element-wise.
- **Purity declared by the author** (an attribute on the action). The compiler can decide it from the expression, and
  a wrong declaration would make results differ from a parse from scratch. Rejected.
- **Trusting the marks of a loaded module.** A stale or hand-built module could mark an action that reads a capture,
  and its results would differ from a parse from scratch. Rejected: the loader re-derives the marks.
- **Changing grammars instead,** by writing lists without actions. The contract is that a projection or an action does
  not change what reuse costs, so a grammar should not have to be rewritten for it. Rejected.

## Implementation Sequence

The main branch never states a normative behavior that no backend implements, and never carries a test that no gate
runs. The units of a parse must be the same on every backend, so the text that changes what a parse counts becomes
true only once every backend counts it. The stages therefore land in two ways:

- **Separate landings.** A stage that changes no observable units, values, statistics or outputs lands on its own,
  with evidence that they did not change. Of these stages only stage 3 changes a memory count, as it says below.
- **The units train.** Everything that changes what a parse counts lands in one train, which ends with the stage that
  makes the last backend count it. The specification commit comes first within the train.

The specification commit and the conformance test are kept on a work branch, rebased onto the main branch, until the
train lands.

1. **Chunked list in the Go value model** (separate landing). Every reader of lists goes through the accessors. The
   units, values, statistics and memory counts stay the same, and benchmarks of ordinary parses show no change.
   Generated actions and the Exec IR operation `seq.items`, which `map`, `filter`, the folds and the concatenation of
   lists use, still take the elements as a slice, which they materialize from a chunked list. An index and a cast take
   only the elements that they examine (`list.at`, `node.reader`). No parse builds a chunked list before stage 3, so
   this costs nothing until then.
2. **The analysis of element-wise occurrences** (separate landing). Its marks and their verifier, with tests of the
   rules on the grammars of the repository. No lowering reads the marks yet, so nothing that a parse observes changes.
3. **Records as trees of parts, in the Go runtime** that the engine and generated Go share (separate landing). The
   resumed run takes its spans whole, and the reference control keeps the flat form. The steps per reused iteration
   go, but units, results and statistics do not change. The memory count of a reparse may: a span that the run takes
   whole builds nothing for its elements, so the count is often lower, and it is up to about 12% higher where an action
   takes the elements of a moved list as a slice (`seq.items`), since writing the list out makes an object for each
   element under a distance. An index, a length and a cast to `[]_` do not write it out. Stage 4 defines the logical
   count.
4. **The units train.** In this order:
   - **Specification.** This covers:
     - element-wise occurrences, parts and spans in Compute Units and Cost;
     - Runs;
     - Work of a Document Parse;
     - Bound of a Document Parse, with item 4, the exact definition of M, its rewritten paragraph after the items,
       the backend paragraph and the list of where the implementation exceeds item 2;
     - the logical memory count of Document lists, records and kept results.

     Evaluations of Rules already defines value-free bodies, lines and projections, so this builds on it without
     changing it.
   - **Lowering and kept results** on the engine closure backend, both VMs and generated Go, with the bytecode.
     Generated actions and the Exec IR operations read a chunked argument through the accessors and no longer
     materialize it. The
     bytecode specification, the next instruction-set version, `SPANS` and `SPANJOIN`, and the load-time rules V1 to V5
     change in this commit and not with the rest of the specification. The tests of the repository tie the bytecode
     specification to the runtime: its instruction-set version, its action-code table and its Flow table must match
     what the runtime writes and accepts.
   - **The TypeScript runtime.** Chunked lists, records, kept results and the `children` property.
   - **The conformance test,** which passes on every backend. It is written on the work branch against the
     specification commit and lands only when it passes.
5. **The optimization log of R190.** The deterministic counts before and after, and the timing in a measurement
   window.

Before these stages, a fast test in the default tier checks the oracle that the conformance test uses. The units of a
grammar with an element-wise action are compared with those of the same grammar whose action returns the capture as it
is. From scratch, the Compute Units table gives the difference: 2N units for a `map` over N elements, which visits and
builds one element each; N + K for a `filter` that keeps K of them; and their sum for a chain, such as N + 3K for a
`map` over that `filter`. This holds before and after the units train.

Each stage keeps two checks: every Document parse is compared with a parse from scratch under random edits, and the
edit fuzzer runs.

## Testing

- **Conformance of every backend.** Statistics and units after each parse of seeded edits, against the engine. It runs
  under every setting that the registry keeps, as the engine test of the build settings does, and under the reference
  control. The grammars cover `map`, `filter`, nested `map`, chains, the fused `concat`, a lambda that reads
  positions, one that builds structs, and one that returns its parameter.
- **Twins.** A grammar in which a memoized rule is evaluated as its twin and as itself at the same positions, inside
  the elements of a span-tracked repetition:

  ```sxir
  @start
  rule file = items:(&lead i:item)* => map($items, (x) => x.$i)
  rule item = pre:lead name:ident ";" space* / -lead "!" name:ident ";" space*
  rule lead = "@" space*
  rule space = [ \t\n] / comment
  rule comment = "#" [^\n]*
  rule ident = [a-z]+
  ```

  `lead` calls a rule and is called from three places, so it is memoized. By construction, all three calls are at the
  position where an element starts:
  - the lookahead `&lead`, which has no captures, evaluates the twin there;
  - the first alternative of `item` evaluates the rule itself there, inside the capture `pre`;
  - on input such as `@!b;`, where that alternative fails, the second alternative evaluates the twin there again,
    inside the discard `-lead`. This call is outside a lookahead, so the twin's entry from inside the lookahead does
    not answer it: Evaluations of Rules keys a result computed inside a lookahead to the calls inside one. After seeded edits, including edits inside
  `lead`, the test checks four things:
  - the units, the memo hits and the resumed elements equal the engine's on every backend;
  - U ≤ U₀ holds against a parse from scratch;
  - the reference control counts the same;
  - an observed parse reports the calls of `lead` and of its twin as a parse from scratch makes them, with no entry of
    one answering a call of the other.
- **Parts and spans.**
  - A `filter` that keeps nothing of a span, followed by a `map`, whose `map` counts nothing for that part.
  - A `concat` of the spans of two span-tracked arguments.
  - A length-changing edit after which an occurrence that reads positions reuses only the span before the edit.
  - `map($xs, (v) => Bar{N: v})` over captured `int` elements: an edit inside the rule that moves the end of its body,
    of any length, after which no part is reused; an edit that leaves the body's range unchanged, after which the parts
    are reused (amended 2026-11-30).
  - Two reused parts with no evaluated iteration between them.
  - A run too short to record, whose action counts every element.
- **Moves.** A length-changing edit with a lambda that returns `x`, checking that every node is shifted exactly once.
- **Results.** Compared against a parse from scratch, under random edits and the edit fuzzer.
- **Memory.** With a memory limit near the retained bytes, the three engine backends and the reference control drop
  history on the same parse and report the same units. The memory count of a reparse that resumes a list of N
  elements counts N list slots for it in both builds. `EstimatedBytes` and the retained bytes are released by
  `ResetHistory`.
- **TypeScript `children`.** For a chunked list, these give the same output as for a flat list: `JSON.stringify`,
  `Object.keys`, `Object.entries`, spread, `structuredClone` and a deep-equality check. Further checks:
  - the first read replaces the accessor with a data property, and later reads return the same array;
  - an assignment before the first read stores the assigned value;
  - a node frozen before the first read still returns the elements.
- **Bytecode.**
  - A round trip of a module with marks.
  - One negative test for each of V1 to V5, including a hand-built mark on `map($ss, (x) => x.$s + $other)` and a
    loop body that computes with the loop index.
  - A module of the previous instruction-set version is rejected.
- **Mutants that a test must kill:**
  - a span counted as its elements;
  - a span counted twice;
  - an empty part counted;
  - a kept result taken after a length-changing edit by an occurrence that reads positions;
  - a kept result taken after a same-length edit that moves the end of the rule, by an occurrence that reads the
    build range (amended 2026-11-30);
  - a `filter` part taken at the wrong index;
  - a kept result that survives a dropped record;
  - a mark on a lambda that reads a capture;
  - a double shift of a node shared by an iteration and a kept result;
  - a validator that accepts a read of the loop index;
  - a kept part of values with no range that is moved anyway, or one with nodes that is not moved.
- **The analysis.** Each rule of [Element-Wise Actions](#element-wise-actions) is accepted and rejected on small
  grammars, and the verifier rejects a mark that the rules do not give.

## Limitations and Open Questions

- **Operators Rule lines.** An occurrence in the action of an Operators Rule line is not element-wise in v1: its
  captures belong to one evaluation of the line, and the record keeps results per rule body. Lines can be added when a
  grammar of the repository needs them.

- **Moves.** After a length-changing edit, moves stay proportional to the values after the edit (Decision 2).
- **Lists from elsewhere.** A list that does not come from a resumed repetition is not span-tracked, even when another
  rule reused it from the memo. Extending spans to such lists would need a normative piece structure of every list
  value, which this record avoids.
- **Typed Go Document.** It resumes no runs, so its units and work after a local edit still grow with its lists.
  Giving it runs is a separate change, after which its lists would be built as slices at publication: a copy per
  element that this record does not remove.
- **TypeScript typed conversion.** The conversion of a TypeScript Document result into typed values is proportional
  to the tree.
- **Memory limits and cross-artifact units (open).** The retained bytes of a Document depend on the backend and the
  artifact. So a memory limit that drops history can do so at different parses in the engine, in generated Go and in
  generated TypeScript, which then count different units for that parse. This predates this record. The logical
  accounting above keeps records and kept results from adding to it, but the units contract of Documents should state
  whether it covers parses under a finite memory limit. That is a question for the specification of Documents, not
  for this record.
