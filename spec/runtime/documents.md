# Incremental Documents

A `Document` holds a text that changes over time, applies edits to it and parses
the current text. Reparsing after an edit reuses results of the previous parse
that the edit did not affect. Reuse never changes the outcome: a parse of a
document that completes is the same as a parse of the current text from
scratch with no compute, memory or nesting limit ([Reuse](#reuse)). This chapter
defines the document API, its versions and snapshots, change notifications and
reuse-history controls.

## Scope and Terminology

A **document** is a `Document`, created by `Parser.NewDocument`. The **text** is
the current content of the document. A **version** is the opaque token returned
by `Document.Version`. A **snapshot** is an immutable capture of one revision's
text, parse outcome and value graph. A **batch** is a set of replacements that
apply simultaneously to one base revision.

Positions and edit ranges use the document's position unit, which is fixed when
the document is created; see [Positions](parsing.md#positions).

## Contract

### Construction and Ownership

| Operation | Behavior |
|:--|:--|
| `p.NewDocument(text, opts...)` | Returns a document holding `text`. `WithUnit` fixes the position unit (also the unit of edits) and `WithExpectations` fixes whether syntax errors [record expectations](parsing.md#recording-expectations) (a later `Parse` or `Snapshot` that asks for the other mode is an error); `WithContext` and `WithLimits` set defaults for initialization and later parses. It fails for an unknown start rule and when initialization is interrupted. Nothing is parsed |
| `doc.Text()` | The current text. In `Bytes` it holds the exact bytes of the initial text and the replacements; in `CodePoints` each invalid UTF-8 byte of them is replaced with U+FFFD |
| `doc.Unit()` | The fixed position unit |
| `doc.Version()` | A comparable opaque token identifying the current text revision. A new document starts at sequence 1. Parsing does not advance the version. The token does not retain the document, the text or parse caches |

A `Document` has one owner and is not safe for concurrent use; a `Parser` is safe
for concurrent use. A document is always parsed as a whole: `#stream` has no
effect on it, apart from where a [recovery pass](#recovery) resumes, and it is
not a stream parse. `WithMissingTokens` fixes the
missing-token limit of every parse ([Missing Tokens](#missing-tokens)), and
`WithoutRecovery` makes every parse [strict-only](parsing.md#strict-only-parses)
([Recovery](#recovery)).

For `Bytes`, construction can charge no budget, because a large immutable
input need not be scanned or copied. For `CodePoints`, initialization decodes and
normalizes the input, and the inspected input is charged.

### Edits

`doc.Edit(start, end, text)` replaces `[start, end)` with `text`, in the
document's unit. `start == end` inserts and an empty `text` deletes. It returns
an error if the range is outside the text and, in `Bytes`, if `start` or `end`
lies inside a character. In `CodePoints`, invalid UTF-8 in `text` is
normalized, one replacement character per invalid byte. It does not parse. A successful `Edit` advances the
version once, including an edit that changes nothing. A failed edit changes
nothing.

`doc.EditBatch(base, edits...)` applies replacements simultaneously to the text
identified by the token `base`, a `DocumentVersion` that `doc.Version()` returned. Each
edit is an `input.TextEdit`, which replaces `[Start, End)` with `Text`.

- Every range uses coordinates in the original base text and the document's unit.
- Starts MUST be strictly increasing and ranges MUST NOT overlap. A repeated
  start, including several insertions at one position, is rejected.
- A token from another document or from an older revision is rejected, even for
  an empty batch.
- An empty valid batch changes neither text nor version. A successful nonempty
  batch advances the version once and does not parse. Version sequence overflow
  is rejected before any change.
- The complete batch is validated and prepared before it is published. A
  rejected batch leaves the text, version, statistics, reusable state and
  previously returned nodes unchanged.
- In `Bytes`, endpoints are checked against character boundaries of the base
  text. Replacements can create or remove UTF-8 sequences at their seams; the
  next parse decodes them. In `CodePoints`, invalid UTF-8 in replacement text is
  normalized, one replacement character per invalid byte.
- After a successful batch the next parse equals a fresh parse of the resulting
  text. Committing a batch clears reusable parse caches; it does not promise the
  reuse that the same replacements applied as separate `Edit` calls could give.

In `Bytes`, only the interior of a valid UTF-8 character is excluded as an edit
boundary. Each invalid byte is a separate replacement character, so text can be
replaced at it, or inserted before or after it. An edit can join an incomplete
prefix and continuation bytes into a valid character; the next parse
invalidates results that depended on the earlier decoding, including a prefix
completed by an insertion at the end of the text. In `CodePoints`, invalid bytes
have already been replaced with U+FFFD, and editing the normalized text does not
reassemble the original bytes: an invalid byte is one replacement character
whether it stands alone or belongs to an incomplete or ill-formed sequence, so a
replacement never joins with the text around it.

`Edit` and `EditBatch` are outside parse compute limits.

### Parsing

`doc.Parse(opts...)` parses the current text using the construction defaults
overridden by the options of the call; `WithLimits` overrides only the nonzero
fields it sets ([Default Limits](parsing.md#default-limits)). Context, limits and
tracing MAY vary per call; the unit, backend, start rule, non-recognition mode,
missing-token limit and strict-only selection MUST NOT, and an option that tries to change them is an
error. Counters reset on
each call. Results and errors are those of `Parser.Parse`, including recovered
`SyntaxErrors`.

`Parse` publishes recovered parser-produced syntax diagnostics as caller-owned
values: it copies each `SyntaxError` and its `Expected` and `Messages` slices, so
a caller's mutation cannot change memoized errors or a later parse. Ordinary parse
failures are newly constructed; caller-supplied errors such as `Context.Err` keep
their identity. Nodes that a parse returns are never changed by a later parse of the
document. A later parse shares the nodes it reuses and places them at their new
positions without changing them, so a tree from an earlier parse keeps the positions
and the text of its revision, and it can be read, also from another goroutine, while
the document edits and parses.
A generated parser's `Document.ParseValue` parses as `Parse` does and returns
the typed view of that result: the typed values read from its nodes, with the
positions of that result, and no typed value of its own that a later parse could
change. Reading a view polls no control and counts nothing; the generated Go
parser's `MaterializeValue` returns the plain typed values, which share nothing
with the document (see [Generated Parsers](generated-parsers.md#incremental-documents)).
Parsing and diagnostic publication use the same invocation controls. If publication
is interrupted, no result is returned and reusable execution state is cleared for
retry.

Under a finite [memory limit](parsing.md#memory-limit), the count of a `Parse`
starts at the bytes the document retains from earlier parses: its memo table,
its repetition records and edits, with [recovery](#recovery) enabled those of both memos. The stacks that a document keeps for the next
parse are empty working stacks, which count nowhere between parses: the parse
that takes one counts it at the most it holds at once, whatever room an earlier
parse left it, and `EstimatedBytes` reports their storage. If the retained bytes
alone exceed `Memory`, the document drops them before parsing, as `ResetHistory`
does, and the parse runs from scratch; with recovery enabled it drops the
recovery memo first, and the rest only if that still exceeds `Memory`. Retained bytes within `Memory` are kept, so a parse
that reuses them can exceed the limit where a parse from scratch would not; that
interruption clears them, and the next parse starts without them. The retained
bytes are counted as the memory limit counts storage, not as `EstimatedBytes`
estimates it. A parse of a generated Go document counts its memo table, its repetition records and its
edits, and `ParseValue`, which is that parse, counts the same; a generated TypeScript document counts
its memo slots and entries, its repetition records and its edits. The counts follow the representation that a parse
builds, as [Memory Limit](parsing.md#memory-limit) lets them.

The count does not include the values that the memo entries and the repetition
records refer to or the texts of those values, the errors and expectations of the
entries, the text of the document, or what its change notifications keep. A
document therefore keeps more than the count says; the next section states a bound
for all of it except what the change notifications keep.

### Retained Storage

However many edits a document has had, at whatever places, the storage that it
keeps between two calls is at most a constant times the storage that it would
keep after the first parse of the longest text that it has had since its history
was last dropped, plus its edit log. `ResetHistory`, a batch of edits, the edit
that finds 65,536 edits in the log
([Work of a Document Parse](#work-of-a-document-parse)), the memory limit
([Parsing](#parsing)) and the interruption of a parse drop the history, so the
log holds at most 65,536 edits.
The constant depends on the grammar and the backend, not on the text or the edits
(not implemented for nested values and for lists with a common end, see below).
The bound is in the longest text, not in the current one: after a deletion of most of a long text, a document
can keep the values of its last parse from scratch until its history is dropped.
Results that the caller keeps are outside the bound. Each stays valid and
unchanged for as long as the caller keeps it. [Change
notifications](#change-notifications) keep two more things, outside the bound: the
queue, up to its limit, with the replacement texts of its events, and the last
snapshot until the next outcome replaces it, also across a drop of the history.

Until the bound is implemented for them, the storage can exceed it in two cases,
by a factor that can grow with the text.

**Nested values.** A parse from scratch builds a value and the values inside it
with shared storage. When edits change each level of a nest in turn, from the
inside out, with a parse after each, the entry of each level can keep storage of
its own for everything inside that level. The factor is up to the nesting depth
of the values:

- a copy of the moved value, on the backends that copy a reused value that an edit
  moved: both forms of generated TypeScript;
- a copy of the text, where each level has a value with its whole text, in the
  engine and in generated Go.

**Lists with a common end.** Where a rule repeats the rest of a list and is called
at each of its elements, the lists of one parse share storage in the engine and in
generated Go, unless the repetition can be resumed ([Reuse](#reuse)). When edits
change the elements in turn, from the last to the first, with a parse after each,
each parse makes storage of its own up to the common end, and the entry of each
element can keep that of another parse. The values need not be nested. The factor
is up to the number of elements of the list.

A pass whose memo is empty can build the values that it keeps in storage that they
share, since the memo is dropped as a whole. With [recovery](#recovery) enabled each pass
decides this by its own memo and run records alone. A recovery pass whose memo is empty
does so although its values can contain values of the strict memo: no strict
entry refers to a value of a recovery pass, so dropping the recovery memo lets go of all that
those passes built. The converse does not hold: a recovery memo that stayed after a drop of the
strict memo could keep the storage of every strict pass that started from empty since, so
the two then go together ([Recovery](#recovery)).

Edits at the innermost level of a nest alone stay within the bound, and so do edits
at places side by side that are not elements of such a list.

### Statistics

| Operation | Behavior |
|:--|:--|
| `doc.Stats()` | `ParseStats` of the last parse, in total and for each [pass](#recovery). `Evaluated` counts the rule bodies that the parse ran, not those whose evaluation it skipped, `MemoHits` and `ResumedElements` count the two kinds of reuse, and `Reused` is their sum |
| `doc.CacheStats()` | Point-in-time counts of the retained reuse cache, for each [memo](#recovery), read by the owner of the document |
| `doc.ResetHistory()` | Drops memo, repetition and reusable parser history and keeps the text, the version, the construction options and the last statistics. The next parse starts fresh. No threshold applies; the caller chooses when to reset. Nodes returned earlier keep the positions of their revisions |

`ParseStats` has the fields `Evaluated`, `Reused`, `MemoHits` and
`ResumedElements`, and `Strict` and `Recovery`, each a `PassStats` with those
four counts for one pass. Each count of `ParseStats` is the sum of the counts of
the two passes. `Recovery` is zero when no recovery pass ran. A parse of a
Document without [recovery enabled](parsing.md#strict-first-recovery), or
[strict-only](parsing.md#strict-only-parses), has all its counts in `Strict`.

`CacheStats` has the fields `LiveMemoEntries` (memo entries linked for reuse),
`RetiredMemoEntries` (retired entries retained for reuse), `RepetitionElements`
(elements in resumable repetition runs) and `EstimatedBytes` (approximate
cache-owned backing storage), as totals over the memos, and `Strict` and
`Recovery`, each a `MemoCacheStats` with those four counts for the strict memo or
the recovery memo and the records and buffers kept beside it. The three entry and
element counts are the sums of those of the two memos. `EstimatedBytes` also
counts what the memos share, the edit log among it, so it can exceed the sum of
the two. A Document without recovery enabled, or strict-only, has its one memo in
`Strict` and a zero `Recovery`. All counts are zero immediately after
`ResetHistory`.
`EstimatedBytes` excludes the text, caller-held result trees,
shared strings, shared expectation, error and environment payloads, map buckets
and allocator overhead; it is neither process heap use nor a limit.

### Snapshots

`doc.Snapshot(opts...)` captures the current text revision, parse outcome and
value graph in one immutable `Snapshot`. It resolves invocation overrides once
over the construction defaults, with the same variable and fixed options as
`Parse`. Parsing and freezing use the same cancellation context and memory
limit. Copying the text, freezing nodes and fields, copying diagnostics and
comparing the output with the previous one are
[work of the Document](#work-of-a-document-parse) that a parse from scratch does
not do: no `Compute` limit counts it, and the polls for cancellation and the
memory limit count its steps, so the compute limit stops only the parse. A
snapshot MAY share immutable records with the previous one of the same document;
whether it does is not observable except in memory, and the work it reserves for
sharing is the same whether or not the previous snapshot is still alive: it is a
function of the document and of the new graph alone.

A normally returned parse outcome produces a snapshot, including an ordinary
syntax error and a recovered error. For an ordinary syntax failure the snapshot
keeps the text and version, has a zero root as `Document.Parse` does, and exposes
a defensive copy of the `SyntaxError`. A recovered outcome keeps its root and
`SyntaxErrors`. A parse that nests deeper than the depth limit is a normally returned
outcome too: the snapshot keeps a copy of its `LimitError` of kind `LimitDepth`.
Cancellation or an exhausted memory limit during parsing or freezing, or an
exhausted compute limit during parsing, returns a nil snapshot and a fatal interruption error, which grammar
choice, predicates and recovery cannot absorb. No partial graph, text or
diagnostics are published. If execution began, reusable execution state is
cleared before retry; completed input tables MAY remain and partial tables are
discarded. An error before execution keeps existing caches and statistics.
Cleanup is not charged. A trace callback panic propagates unchanged after
cleanup. Snapshot accessors and `Materialize` run after capture and do not
inherit its context or compute limits.

| Accessor | Meaning |
|:--|:--|
| `snapshot.Root()` | The captured root, a `SnapshotNode` |
| `snapshot.Text()` | The exact text of the revision |
| `snapshot.Version()` | The revision token |
| `snapshot.Error()` | The diagnostic of that revision |
| `snapshot.Materialize()` | A new independent `Node` graph. Each call creates a separate graph |

`SnapshotNode` is a read-only handle. Its zero value represents a nil node.
`Kind`, `Len` and `Value` answer as `Node.Kind`, `Node.Len` and `Node.Value` do
for the node that was frozen ([Node Model](nodes.md#node-model)), and each takes
constant time: `Kind` is what the node stands for, `Len` is `ChildCount` for a
tuple or list and 0 for any other node, and `Value` is the value of a `KindValue`
node or the string of a `KindString` node and nil for any other. On the zero
value `Len` is 0 and `Value` is nil, and `Kind` panics, as `Node.Kind` does not
accept a nil node.
`ChildCount` and `Child` address the elements of a tuple or list node, and `ChildCount` includes nil slots. `Field(name)` returns a value and a
presence flag that distinguishes an absent field from a present nil value; a field
that holds a nil node becomes a zero handle and an untyped nil stays nil. `Fields()`
returns an owned slice of `SnapshotField` values, each a `Name` and a `Value`, in original order. Handles and snapshots are immutable and
safe for concurrent reads while the document has one editing and parsing owner.

Freezing preserves shared node identities, cycles, nil child slots and nil versus
allocated-empty collections. It accepts field values of dynamic type `nil`, `int`,
`string`, `bool` and nodes, including a nil node; a boxed value
may have type `nil`, `int`, `string` or `bool`. Any other dynamic
type returns no snapshot and a `*SnapshotCaptureError` that contains the
deterministic path and the `reflect.Type`, without retaining the unsupported
value; the error also carries a defensive copy of the ordinary parse error, if one
existed, and preserves `errors.Is` and `errors.As` behavior for it. `Materialize`
preserves identities, cycles, nil slots and nil versus allocated-empty
collections.

### Interruption

A cancellation or option error detected before execution touches reusable state
preserves valid caches and the last statistics. A memory stop there keeps the
statistics too, but clears the caches, which the limit does not fit together with
the text ([Memory Limit](parsing.md#memory-limit)). Once execution starts, an
interruption clears memo and repetition state before the next attempt, because
entries can depend on unfinished left-recursion work. Fully completed input
tables MAY be retained; incomplete tables are never published. The text and
options stay available for retry or editing. A retry with fresh controls MUST
produce the result of parsing the current text from scratch. Syntax errors and
recovered errors are completed outcomes and keep their reusable caches.

### Recovery

A Document with [recovery enabled](parsing.md#strict-first-recovery) keeps two
memos, each with its records of runs: the **strict memo** and the **recovery
memo**. Each `Parse` and `Snapshot` runs the strict pass on the strict memo, and,
only when that pass fails, the recovery pass on the recovery memo. Each parse
that completes returns what a parse of its text from scratch returns. The strict
pass of the first parse counts at most the total of the strict pass of that parse.
The recovery pass, of the first parse or a later one, counts the events that it
performs and can count more than the recovery pass of a parse from scratch.

- The strict pass reads and stores only the strict memo, which follows the reuse
  rules of a parse without insertion. So a Document with insertion reuses, on a
  valid text, the results of rules that reach `#missing`.
- The recovery pass looks up a call in the recovery memo. When that lookup finds no
  entry of the call's key, or only one that an edit dropped, and the rule is
  [pass-independent](parsing.md#pass-independent-rules), it reads the strict memo,
  and when it finds an entry there that answers the call, it answers the call from
  it. Such an answer counts a memo answer and stores nothing. When the recovery
  memo has an entry of the key that no edit dropped and that does not answer the
  call, the pass evaluates the call and does not read the strict memo.
- The recovery pass stores the results that it computes only in
  the recovery memo, those of pass-independent rules included, and none in the
  strict memo. The recovery memo keeps no result that depends on insertions
  ([Missing Tokens](#missing-tokens)).
- A read of the strict memo by the recovery pass changes no entry that a lookup
  finds. It does not
  count as finding the entry. It applies the edits since the entry was stored or
  last found by a strict pass to a copy, again at each read. For the
  [comparison of growing results](parsing.md#evaluations-of-rules), one stored
  value read at one distance is one value in the pass, whichever entry it is read
  from: two entries can hold the same value, as those of `p` and `q` do with
  `p = q`. So the strict
  pass of a later parse finds what the strict pass of a Document with recovery off
  finds, except where it evaluates the call of a `#stream` start rule that an entry
  would answer (below). The read compares at most the first 32 entries at the
  position that do not lag, uses no index, and may unlink the entries that lag. An
  entry that an edit dropped counts among the 32 while it stays in the chain
  ([Reuse Model](#reuse-model)). A read that stops there is a miss: the pass evaluates
  the call and stores the result in the recovery memo, where a later lookup of the key
  finds it.
- An edit applies to both memos by the same rule ([Reuse Model](#reuse-model)).
- Whatever drops the strict memo drops the recovery memo with it, with the runs of both and
  the edit log ([Retained Storage](#retained-storage)): `ResetHistory`, a batch, an edit that
  finds the log full, and what is said below of an interruption and of the memory limit. The
  recovery memo can be dropped alone, with its own runs. The strict memo, its runs and the
  edit log then stay, so later passes go on reusing the strict entries under the edits made
  since.
- A parse that an [interruption](#interruption) ends, in either pass, clears
  both. A recovery pass that stops at the limit of missing tokens clears the recovery memo
  alone ([Missing Tokens](#missing-tokens)). A parse that returns a memory `LimitError` because it released its
  checkpoint and its strict pass then failed clears both: that pass completed, but a memo kept
  from it would count in the next parse from its start.
- The memory of a Document is what its two memos hold, with storage that both share
  counted once: releasing one memo frees only what neither the other memo nor the
  pass in progress still holds. When the retained bytes alone exceed a finite `Memory`
  before a parse, the Document drops the recovery memo, and the strict memo only if
  they still exceed it, as those of a Document without recovery would. And
  during the strict pass, the Document releases the recovery memo, which comes from
  earlier parses, before it reports a memory stop. So a Document with recovery enabled stops on a valid
  text only where a Document without recovery does, except in a parse after an
  interruption that cleared both memos: when the interruption was one of the recovery
  pass, or of a parse that had released its checkpoint, a Document without recovery had
  none there and still has its memo, while this parse starts from empty and can count
  more. The Document releases the recovery memo as a whole,
  with its runs and all storage kept only for them: entries share the storage of their
  values, so releasing some of them need not lower the count. The recovery pass
  releases nothing of it: passing `Memory` there is a memory stop of the recovery
  pass. The release in the strict pass leaves recovery on, since a recovery pass can
  still answer from the strict memo and evaluate the rest. Only the release of
  [retained input or a checkpoint](parsing.md#memory-limit) makes a parse go on
  strict-only.

What an edit costs when it changes whether the text is valid follows from what each
pass reads:

- **From valid to invalid.** The recovery pass evaluates each call of a
  pass-dependent rule that the recovery memo does not answer and each call of a
  pass-independent rule that neither memo answers. The strict memo answers only from
  entries that a strict pass stored or found within the last 128 edits
  ([Reuse](#reuse)). A strict pass that resumes a [run](#reuse-model) looks up no
  entry of the iterations that it reuses, so it does not find them. With
  `program = stmt*`, after 129 edits of valid text with a parse each, the entries of
  the untouched statements lag, and the edit that makes the text invalid evaluates
  the whole text again.
- **From invalid to valid.** The strict pass reads only the strict memo, in which
  the strict passes of the invalid text stored nothing behind the farthest position
  that they examined. It evaluates every call behind that position that no entry of
  an earlier strict pass answers, although the recovery memo may hold results of
  those calls. A Document that was first parsed with an error in the middle of its
  text evaluates the second half when an edit corrects the error, as a Document with
  recovery off does.

A Document with a [`#stream`](streaming.md#recovery-in-a-stream) start rule
resumes its recovery pass as a batch parse does. Its strict pass answers the call
of the start rule at call depth 1 from the strict memo only when that entry is a
success that reaches the end that the parse needs, the end of the input for a
whole-input parse. Otherwise it evaluates the call, so that the
[checkpoint](streaming.md#recovery-in-a-stream) exists.

A [strict-only](parsing.md#strict-only-parses) Document and a Document without
recovery enabled keep only the strict memo. `WithoutRecovery` and the
missing-token limit are fixed at construction. Each is compared as it resolves,
independently of the precedence between them: a call that passes a value that
resolves to another one than the construction's changes a fixed setting
([Parsing](#parsing)).

### Missing Tokens

With a positive `WithMissingTokens(n)` at construction, the recovery pass of
every parse of a Document inserts missing tokens for
[`#missing`](../language/pragmas.md#missing) as a parse of its text from scratch
with that limit does: each `Parse` and
`Snapshot` has the whole limit `n`, and attempts of earlier parses do not count.
No result that depends on insertions reaches a later parse. A recovery pass
with insertion memoizes no inserting rule other than a leader, and the memo answers
no call of an inserting leader ([Evaluations of
Rules](parsing.md#evaluations-of-rules)): a call of an inserting rule is
evaluated, or answered by a growth in progress in the same pass ([Growths of
Left Recursion](parsing.md#growths-of-left-recursion)). Such a pass also
records no run during which a `#missing` literal failed to match its text in an
iteration, in a lookahead or the `skip` of an Operators Rule too, or an
iteration restored an insertion ([Reuse Model](#reuse-model)); so a result that
a later parse reuses has neither inserted a token nor taken an attempt. A
recovery pass that stops at the limit makes the parse return the syntax error of
its strict pass and no result. It clears the recovery memo and its runs and keeps
the strict memo and its runs;
`Snapshot` returns a nil snapshot, so the snapshot published before stays the
latest. A grammar that uses `#missing` parses with strict literals when the
limit is zero.

### Reuse

Reuse never changes a result: every parse that completes returns what a parse
of the current text from scratch returns, run with no compute, memory or
nesting limit. The limits bound the work of the Document parse itself, not that
of the parse from scratch: a result that a parse reuses counts fewer units than
its evaluation, and a call that a reuse answers does not nest, so a Document
parse can complete where a parse of its text from scratch is stopped by the
compute limit or the [nesting limit](parsing.md#limits). Its tree can then nest
deeper than the nesting limit, so code that recurses over the tree must not rely
on that limit to bound its own depth. The other way round, a Document parse
can be stopped by the nesting limit where the parse from scratch is not: a call
that no kept entry answers, such as one whose entry lags, is evaluated on a
deeper path than in the parse from scratch, whose own memo answers it. A recovery pass
can also be stopped by the compute limit where that of the parse from scratch is
not ([Recovery](#recovery)). Such a
parse is stopped by its limit as any parse is, and returns no result to
compare. Reuse does change the
[compute units](parsing.md#compute-units) of a parse. A later parse counts
only the events that it performs: a result that it reuses counts one call, and
its key if the rule is memoized, and a result that it evaluates again counts
the events of its evaluation. Which results a parse reuses is therefore
normative, and the same on every backend:

- the results that a parse stores, under the rules of
  [Evaluations of Rules](parsing.md#evaluations-of-rules) and the transient
  rules that only a Document memoizes ([Reuse Model](#reuse-model));
- the examined range that each entry records, as [Reuse Model](#reuse-model)
  defines it;
- what each edit does to an entry: keep it, shift it or drop it
  ([Reuse Model](#reuse-model));
- the entries that a lookup treats as absent: one that lags behind by more
  than 128 edits, and every entry after the edit that finds 65,536 edits in the
  log or after a batch ([Edits](#edits));
- the results that never reach a later parse: those that read the growing
  result of a left recursion, and every result of a parse that does not
  complete;
- that a store never narrows the calls that the entry it finds answers;
- the entries of the strict memo that the recovery pass answers from
  ([Recovery](#recovery));
- the run records: which runs a parse records, with at least 16 iterations,
  and which recorded iterations a repetition resumes, at most once for each
  record in a parse ([Reuse Model](#reuse-model)).

These decisions are the whole of the reuse policy. They depend on the text, the
edits and the parses since the Document was created, never on the backend,
the storage or the order in which a backend does its work, so a parse of the
same Document after the same operations counts the same total on every
backend. How a backend carries them out is free and counts nothing
([Work of a Document Parse](#work-of-a-document-parse)): it may apply an edit
to an entry at once or when a lookup finds it, place a reused value under a
shift or copy it, index a chain or walk it, and unlink an entry that a lookup treats as absent
whenever it meets it. Reuse is observable through the statistics and the
compute units, not through results.

A lookup that finds a memo entry
applies the edits since the entry was stored or last found, one unit of work
for each edit it applies, which no `Compute` limit counts
([Work of a Document Parse](#work-of-a-document-parse)). An entry that lags behind by more than 128
edits is treated as absent and the call evaluates again, so a lookup applies at most 128 edits and the
[linear cost proof](../proofs/linear-cost.md#setting) bounds their work by that
constant. An edit applies itself at once only to the entries at the positions it replaced
([Reuse Model](#reuse-model)). The memo keeps the slots of its positions in chunks. A
store past the last chunk adds chunks of 2,048 positions, the last of which is shorter where the text
ends, and an edit that makes chunks anew gives them up to 4,095. After edits a chunk has at most 4,096
positions and, but for the first and the last, at least 512. So an edit takes time in proportion to its text, to the positions that it replaces, as far as
an earlier parse reached them, and to their entries; it moves the slots of a constant number of
chunks besides, and takes one step for each chunk behind it, to move the start of the chunk. The
number 128 is where reuse stops paying when the edits are
spread over the whole text; it is one constant shared by every backend, and every backend counts
the lag of each entry from the parse that stored it or last found it in its own memo; a
recovery pass's read of the strict memo does not count ([Recovery](#recovery)).

A result that read the growing result of a left recursion in progress when it
started depends on that growth, not only on the text. A parse keeps it only
while the growth at its position lasts (see
[Evaluations of Rules](parsing.md#evaluations-of-rules)), so a later parse
evaluates it again, even when the text is unchanged. A result that a later
parse reuses read no such growing result.

### Reuse Model

The engine and the generated runtimes reuse the results of a Document parse in
the following way. Wherever a rule below keeps a result, evaluating again would
give the same result; wherever it does not, the parse evaluates again.
[Reuse](#reuse) states the guarantee that results do not change.

**Slots.** Slot i of a text of length n is the character at position i
when i < n, and the end of the text when i = n. A terminal, a character
class, `.`, an anchor or the decoding of a character **examines** a slot when
its result depends on what the slot holds:

- matching a character examines its slot, and rejecting one examines it too;
- testing for the end of the input or of a line at i examines slot i;
- testing for the beginning of a line (`^`) or of the input (`^^`) at i
  examines slot i − 1, or at i = 0 the absence of one, written slot -1;
- decoding the character at position i in bytes examines the bytes from i up
  to the first that completes it or makes it invalid, or slot n when the text
  ends inside a valid prefix of a character, and no byte before i.

In bytes, a slot is a byte, and only what decodes a character examines more than
one slot at a time: a character class, `.`, and the `U+FFFD` of a literal, which
matches one invalid byte. Any other character of a literal is compared byte by
byte with its UTF-8 encoding, so a literal that differs at a byte examines no byte
after it, and testing for the end of a line examines the one byte at i. Skipping
an alternative or a call by the character at i is a shortcut of evaluating it and
examines what the evaluation would.

**Examined range.** The examined range of an evaluation is the interval
[l, h) from the least to one past the greatest slot that it, or a call
within it, examined; an evaluation at p that examined no slot has the empty
range [p, p). For an evaluation at p, l ≤ p ≤ h. Every failure that an
evaluation records is at a slot that it examined. The range is sound: every
slot whose content can change the outcome of the evaluation lies in it, so
an edit that changes only slots outside it leaves that outcome as it was.
Every Document records l and h exactly, except that a call at p that reuses
a result kept in a left-recursion context records p − 1 as examined when that
result examined a slot before p, instead of the slots it examined there: those
slots lie inside the growth that made the result, which the call examines too.

**Position-free evaluations.** An evaluation is **position-free** when no
action or predicate in it, or in a call within it, reads a position (the
`.Start` and `.End` members), and its outcome has no recovered errors, whose
lines and columns depend on positions. **Shifting** the outcome of a
position-free evaluation by δ adds δ to its end, to the ranges
of its nodes and to its farthest failure.

**Entries under edits.** At each edit that replaces [a, b) and changes the
length of the text by δ, a memo entry with recorded range [l, h) is:

- kept unchanged if h ≤ a;
- shifted by δ, together with its position and its range, if l ≥ b
  and its evaluation was position-free;
- dropped otherwise.

The values of `Parse` are nodes and basic values, and every backend brings their
positions up to date, by placing the reused value under a shift or by copying it
([Work of a Document Parse](#work-of-a-document-parse)).
`Document.ParseValue` reads its typed values from the nodes of a parse, so it
keeps no entries of its own.

Edits are applied to an entry in order, either all at once or when the entry is
next looked up. Every backend applies them to an entry when a lookup finds it, and
at once to the entries at the positions a to b, both included. An entry found to be
dropped stays where it is, where no lookup returns it, until a store under
its key replaces it, a later edit whose positions include its position drops
it, a walk of its chain finds that it lags behind by more than 128 edits or
that it is out of reach (below)
([Work of a Document Parse](#work-of-a-document-parse)), or the whole memo is
dropped. Each rule of this section applies to the strict memo and to the
recovery memo ([Recovery](#recovery)). A batch is one edit for the text and drops
every entry and run ([Edits](#edits)).

**Results that are stored.** A parse stores entries under the rules of
[Evaluations of Rules](parsing.md#evaluations-of-rules), except that it also
memoizes the rules that the first exception there leaves unmemoized in an
ordinary parse (the transient rules); since a leader is memoized in every
case, no leader is memoized only by a Document. The key of a transient rule
holds, for each string variable that the rule reads, the assignment that bound
its value: each assignment of a string that changes the variable is one of its
own over the life of the Document, and backtracking restores the assignments of
the variables with their values. A lookup of a transient rule finds an entry
only where each such variable holds the value of the same assignment, or the
initial value of the variable on both sides, at a constant cost for each
variable; an equal string that another assignment bound, in the same parse or
an earlier one, is a miss, and the rule is evaluated again. A parse starts with
the initial values, and every binding that changes a string variable is a new
assignment, so no variable ever holds the value of an assignment of an earlier
parse. An entry of an earlier parse whose key holds an assignment is therefore
**out of reach**: no lookup of this parse or of a later one finds it. An
initial value is no assignment. The key holds the value itself for it, the same
in every parse of the Document, so an entry whose key holds only initial values
and values of other types is never out of reach, and a later parse can find it.
A variable that a binding gave another value and a later binding its initial
value again holds an assignment, which no initial value equals in a key; a
variable that no binding changed, or whose bindings backtracking undid or a
return left behind, holds its initial value. A result that read the growing
result of a left recursion is dropped within the parse and never reaches a
later one. A parse that does not complete, because it is
[interrupted](#interruption) or aborted by a run-time error of an action, the
nesting limit or another fatal error, drops the memo entries and the runs, and
publishes no partial table.

**Runs.** A **run record** of a repetition at p holds, for each iteration
that matched, its start, its end, its examined range, its value, and its
farthest failure with its expected items. A Document records only runs of
at least 16 iterations.

- *Recording.* A run is recorded for a repetition that matched outside a
  lookahead and a `skip`, whose element has no predicate, calls no rule that
  reads variables, and writes no capture to an enclosing scope. No recovered
  error remains at the end of the run. For a **seeded** repetition (below),
  during the run no call read the current result of a growth, directly or
  through an entry stored by a call that did, even of a growth that started
  and ended within the run, nor reused a result that read one; a run of a
  seeded repetition during which such a read or reuse happened is not
  recorded. What the parse that recorded a run read is no read of a run that
  reuses it. A repetition that is not seeded has no condition on reads. In a
  recovery pass with missing-token insertion, for every repetition, no
  `#missing` literal failed to match its text during an iteration, whether it
  then inserted, found its insertion on the path already or failed, and also
  where the parse backtracked over it; and no iteration restored an insertion
  ([Missing Tokens](#missing-tokens)). This holds in a lookahead and the `skip`
  of an Operators Rule too, where nothing is inserted: a call of an
  inserting leader there may have grown the leader without insertion, while the
  same call reads the current result of a growth where the repetition runs again
  inside that growth
  ([Growths of Left Recursion](parsing.md#growths-of-left-recursion)).
- *After a resume at a commit point.* In a recovery pass that
  [resumes](#recovery) at the last commit point of the strict pass, the run of
  the `#stream` repetition begins at that commit point, not where the repetition
  begins. The pass resumes a record there as if the repetition were at that
  position, and records its own run there: the record holds only iterations of
  the recovery pass, and only those count towards the 16.
- *Seeded repetitions.* A repetition is seeded when its element may read the
  current result of a growth that is open where the element starts. The
  grammar decides it: the rule that contains the repetition is on a
  left-recursion cycle and may evaluate the repetition before it consumes
  input, and the element makes a [left
  call](../core-ir/attributes.md#rule-facts) of a rule of the same cycle.
  Both are found as left calls are, in the sequences with a nullable prefix,
  lookaheads, recoveries and operator lines that the walk for left calls
  follows, and a repetition is seeded if they hold of the left calls of a
  parse with missing-token insertion or of those of a parse without it. So
  `stmt*` is not seeded in `rule main = stmt* $$` whatever left recursion
  `stmt` uses, nor is `(expr ",")*` in
  `rule expr = expr "(" (expr ",")* ")" / name`, which `expr` reaches only
  after it consumed `(`; `x*` is seeded in `rule r = x*` with
  `rule x = r "c" / "c"`.
- *Resuming.* A repetition resumes a record only outside a lookahead and a
  `skip`, in one of two ways. **Whole**: the record of the same repetition at
  the same position, stored earlier in the same parse, or by an earlier parse
  of the same text with no edit since; it reuses every recorded iteration.
  **Across one edit**: the record of the previous parse when exactly one edit
  of [a, b) by δ came since, stored at p when p ≤ a, or at p − δ when
  p ≥ b + δ; at a position between them no record is resumed. It reuses the recorded iterations from the first on
  while their examined range ends at or before a, whatever δ is. It
  then evaluates iterations, possibly none. When the current position is
  s + δ for the start s of a recorded iteration j such that every
  recorded iteration from j on examined only slots at or after b, it reuses
  those iterations shifted by δ, which requires δ = 0 or
  position-free iterations. After the reused iterations it goes on as a
  repetition does.

### Work of a Document Parse

A Document parse, on every backend, does work that a parse of the same text
from scratch does not: it applies pending edits, walks and indexes the chains of
memo entries that earlier parses left, shifts or copies the values it reuses,
works through the records of runs, grows the memo table, copies diagnostics and
decodes the characters of its text. A `Snapshot`, and a `Parse` with
[change notifications](#change-notifications), also capture and compare the
output, as [Snapshots](#snapshots) describes. None of this work is an event of the parse
([Cost](parsing.md#cost)): no `Compute` limit, the default or an explicit one,
counts it, and it does not change the units that a parse reports, so a parse
reaches the same decision on the same limit whichever way a backend does it:
placing a value under a shift, copying it, applying an edit at once or when a
lookup finds the entry. What a parse counts is its calls, their keys and the other events of the
table in [Cost](parsing.md#cost); a result that it reuses counts one call and
its key, whatever the work to bring it up to date.

This section bounds that work instead, in units of work: the steps that an
implementation makes and that the polls for cancellation and the memory limit
count, as they count the steps of any parse. Each bound is an upper bound: an
operation may do less. The bounds are what keeps the time of a Document parse
proportional to what the parse counts, plus the bound of each operation, even
though no limit counts the work. Several of them still grow with what the
Document retains; [Bound of a Document Parse](#bound-of-a-document-parse) states
the bound that the whole work of a parse is to meet.

The work is a function of the logical state, as for every parse: the same
Document after the same operations does the same work for its next parse.

A **chain** is the sequence of memo entries at one position, live or dropped
([Reuse Model](#reuse-model)), in the order a lookup passes them. An entry
**lags** when it lags behind by more than 128 edits, the entry that a lookup
treats as absent ([Reuse](#reuse)).

**Edits.** An edit does no work that a parse counts. A Document keeps a log of the edits since
its memo was last dropped. The edit that finds 65,536 edits in the log drops the
memo entries and the run records and empties the log instead of adding to it, so
a parse finds at most 65,536 pending edits.

**Lookups.** A lookup counts nothing for finding an entry: the call of the rule
paid for the lookup of its key ([Cost](parsing.md#cost)), whatever the lookup
compares. The work of a lookup stays bounded by that payment:

- it passes the entries of the chain and compares the keys of the entries of the
  same rule. In the key of a rule that only a Document memoizes, a string
  variable is compared and hashed by the assignment that bound its value, at a
  constant cost whatever the length of the string, and another assignment of an
  equal string is a miss. An initial value is compared and hashed by its bytes.
  It is a literal of the grammar, so its length does not depend on the text, and
  each variable costs at most a constant of the grammar;
- it removes from the chain, without comparing it, each entry that it
  meets that lags or is out of reach ([Reuse Model](#reuse-model)); each entry
  is removed once, after the counted call that stored it. A generated TypeScript
  parser takes the storage of the entry off the count of the
  [`Memory` limit](parsing.md#memory-limit), which held it as a part of what the
  Document retained. The engine, and `Parse` of a generated Go parser, keep that
  storage with the memo, and count it until the memo is dropped. `ParseValue` of
  a generated Go parser is that `Parse` and counts the same;
- it compares at most 32 of the entries that stay. On a chain that holds more, it
  goes on to the **index** of the position, hashes its own key and probes the
  index, comparing its key with at most as many entries as the chain holds.
  So a lookup finds the entry of its key, whatever stands in front of it. This
  holds of the rules that only a Document memoizes too. Such a rule could
  be evaluated again without changing a result, but the units of the evaluation
  do not bound its work: an evaluation that resumes a recorded run counts nothing
  for the iterations that it reuses;
- an index belongs to one parse. It is dropped when the parse ends, so a Document
  keeps none, and counts no memory for one, between parses, and no parse probes
  an index that holds entries that are out of reach for it;
- where the position has no index, a lookup that goes past 32 entries makes
  the **full walk** first: it removes every other entry of the chain that lags
  or is out of reach and, if more than 32 entries stay, builds the index,
  which hashes the key of each of them. An index thus tells that the full walk
  is done. No entry starts to lag or goes out of reach during a parse, and no
  edit is made during one, so nothing is removed from the chain after that,
  nothing drops the index before the parse ends, and the stores of the parse
  keep it up to date. A parse therefore builds the index of a position at most
  once. A full walk that leaves at most 32 entries builds none. It leaves no
  entry to remove either, so a later walk that goes past 32 entries builds the
  index, and a parse makes at most two full walks at a position, the first of
  which then passes at most 32 entries besides those that it removes;
- when the entry it finds does not account for every edit of the log, it
  applies the pending edits to the entry, one unit of work for each, at most 128
  ([Reuse](#reuse)), since an entry that lags is never found. This is the only
  work of a lookup beyond the bound above, and no limit counts it;
- a read of the strict memo by the recovery pass ([Recovery](#recovery)) does the
  work of a lookup that stops after 32 entries that do not lag. It applies the
  pending edits, at most 128 units of work, at every read, since the entry does not
  keep them. The bound of a lookup holds of it where it removes the lagging entries
  that it passes; a read that leaves them passes them again.

**Stores.** A store does only bounded work: it walks and indexes the chain as a
lookup does to find the entry it replaces, and links the new entry. When the
entry it replaces lies beyond the first 32, it walks the chain up to it; when
it lies among them and the position has an index, it hashes the key it
replaces. A store of a rule that only a Document memoizes does the same, with
the comparison and the hash of its lookup, so it replaces the entry of its key
wherever that stands, and adds an entry only for a key that the chain does not
hold. A store never narrows the calls that the entry it finds answers
([Evaluations of Rules](parsing.md#evaluations-of-rules)): when that entry was
computed outside a lookahead and the new one inside one, it keeps that entry
and links nothing. In the reference implementation it first applies to that
entry the edits that it does not account for, as a lookup does; an entry that
cannot take them is replaced. A store at a position beyond the slots of the
memo table grows them, which counts nothing, as in any parse
([Cost](parsing.md#cost)).

**Entries at a position.** The work on a chain grows with the entries that it
holds, which are of these kinds:

- *Entries of this parse.* Each was stored after an evaluation that the parse
  counted. An assignment that backtracking has undone binds nothing again, so
  the entries under it are found no more, but they stay in the chain until the
  next parse, for which they are out of reach.
- *Entries of earlier parses.* Those that lag and those that are out of reach are
  removed where a walk meets them, before a comparison or a hash. What stays was
  stored, or last found, at most 128 edits ago, under a key without an
  assignment. A chain holds one such entry under one key, and one more for each
  edit that joined the entries of two positions.

So an assignment of an earlier parse adds nothing to the chain that an index is
built from, and the entries under it are not hashed again in each parse. A probe compares
the entries whose keys have the hash of its own, the copies of one key that edits
joined among them, and those that stand in its way because their hashes lie just
below.

**Shifts.** A lookup that finds an entry whose value an edit shifted
([Reuse Model](#reuse-model)) places the value under one shift, at one unit of
work. The shift carries the distance by which the edits since the value was
placed moved the entry, so no edit is replayed for a node of the value, and the
entry keeps it: the entry then accounts for every pending edit, and a later
lookup in the same parse returns the same value. A run that reuses a recorded
iteration after the edit places the value of the iteration under one shift in
the same way, at one unit. A parse visits no node of a reused value to bring its
positions up to date and changes no stored node: a node of a result is a stored
node read at a distance ([Identity](nodes.md#identity)). This is the work of the
engine as built for release and of a generated Go parser, whose `ParseValue`
returns the view of the result of `Parse` and copies no value; a build
of the engine that copies for comparison copies instead each stored node that a
result reaches at a distance, once for each node and distance in a parse. A read of
the strict memo by the recovery pass places the value under one shift at each read,
which gives the same node at the same distance. An
action reads a member of a shifted node at the same distance, at one shift. Until
the reads of the elements of a shifted list and of the children of a shifted node
take constant work, such a read builds every element at its distance, in work
proportional to their number.
The `ParseValue` of a generated Go parser is that `Parse` and the view of its
result, so it copies no reused value. A generated TypeScript parser copies a
reused value that an edit shifted in two steps, one that
checks the value and one that copies it, each of which does one unit of work
for each distinct node it visits and one for each child and field of it. It
keeps, until the pass ends, a table from each stored value
and distance to its copy, so it copies each at most once in a pass, and a read
of a value that it has copied, or of one inside it, returns that copy. The
table and the copies count toward the [memory limit](parsing.md#memory-limit)
of that backend, whose counts depend on the representation. They count no unit,
and the units of a parse are the same on every backend.

**Runs.** The operations of a repetition that may resume a record
([Reuse Model](#reuse-model)) merge the expected items of an iteration into
those of the farthest failure. The operations of runs reserve no unit on any
backend, and a resumed element is no event: its work is bounded in steps, as
follows, but no limit counts it. A **merge** takes one step for each item, and,
when the Document records expected items (`WithExpectations`), at most one more
step for each item that the record of the farthest failure holds when it adds
the item: it may look for the item among them. That record holds each item at
most once, so a merge does at most one plus the number of distinct expected
items of the grammar for each item it merges. The operations take:

- starting the run, and starting the evaluation of an iteration: nothing;
- each attempt to reuse the next recorded iteration: one step, and when it
  reuses one, the merge of its expected items, and, for an iteration after the
  edit, the shift of its value;
- ending an evaluated iteration: the merge of its expected items, and, when it
  matched, at most two steps for each expected item that it records (it
  compares them with the last set of expected items that the parse kept and
  copies them unless the two are the same) and, when the number of new
  iterations that it then holds is a power of two, the number that it held
  before;
- looking for a recorded iteration after the edit, before an iteration after the
  edit is evaluated: one step for each recorded iteration that it passes.
  Scanning recorded iterations charges nothing; each recorded iteration is
  scanned at most once per parse, by the search for the iteration that starts
  where the next one would, and at most once more by the check that it and the
  iterations after it examined only input after the edit, since the search
  resumes where it last stopped and an iteration that fails the check bars every
  later look up to it; when it passes them all the run reuses them;
- keeping the values of the iterations that it reuses: one step for each, and
  growing the stack of values as any parse does;
- recording the run when it ends: one step for each iteration, and nothing for a
  run too short to record.

A reuse, and each recorded iteration that the look for an iteration after the
edit passes, counts toward the interval at which the parse observes its context
and its memory limit ([Checks and
Interruptions](parsing.md#checks-and-interruptions)), as a unit does,
without charging it.

A parse resumes a record across one edit at most once: resuming it removes it
from the records that the parse can resume. A record that a parse resumes whole
stays, so it can resume the same record whole any number of times.

This work of growing storage is a function of lengths and of the operations of the parse: the capacity that
earlier parses left in storage that the Document keeps for its next parse
changes no work.

**Decoding.** A parse in `Bytes` positions that decodes a character of the text
of a Document does, besides the unit of a parse from scratch, one unit of work for
each further byte that it reads for the decoding: at most three more units for
each examination of the input.

### Bound of a Document Parse

A parse of a Document after edits is to keep the linear bound that a parse of
its text from scratch keeps ([Cost](parsing.md#cost)), however often the Document has been
edited and whatever it keeps from earlier parses. This section states that
bound, a finer bound in terms of what a parse evaluates again, and the
conditions under which they hold. The items marked (not implemented) are
targets that the implementation does not yet meet; the end of this section
lists where it exceeds them.

Let P be a parse of a Document, t the text that it parses and n the length of t.
Let U₀ be the total ([Compute Units](parsing.md#compute-units)) of an ordinary
parse of t from scratch, neither a Document nor a stream parse, with the
grammar, the start rule, the position unit, the expectation mode, the
missing-token limit and the strict-only selection of the Document, run with no compute, memory or nesting
limit; it is the same on every backend. Let U be the total of P. The **work** of
P is its compute units together with the units of work of
[Work of a Document Parse](#work-of-a-document-parse) that it does from the
start of `Parse` to its outcome, the publication of its diagnostics included.
Let:

- J be the length of the text that P copies for the texts of values
  ([Cost](parsing.md#cost)): to make constant those that cross the pieces of its
  text and, in a parse that starts with results of earlier parses, to give the
  texts of more than 64 bytes storage that does not keep the text of a revision
  alive ([Retained Storage](#retained-storage)). J is at most a constant times n,
  and 0 when P takes no such text;
- R be the number of recorded iterations that P reuses when it resumes runs
  ([Reuse Model](#reuse-model));
- D be the number of recovered errors that P publishes, with their expected
  items.

Then, for a constant c:

1. **Units.** The units of the strict pass of P are at most those of the strict pass
   of the parse from scratch. So U is at most U₀ when P runs no recovery pass. P counts
   the events that it performs: a result that it reuses counts its call, and its key if
   an ordinary parse memoizes the rule, which the parse from scratch counts at that call
   too, and a result that it evaluates again counts its evaluation ([Reuse](#reuse)).
   This is argued and checked by the tests on random edits, not proved: which calls a
   parse evaluates also depends on the state of that parse, the memo entries that it
   stores, the evaluations of a key that it keeps and the records of its run sites with
   the walks that make a site keep them ([Run Sites](parsing.md#run-sites)), and that
   state differs between P and the parse from scratch. The recovery pass of P can count
   more than that of the parse from scratch ([Recovery](#recovery)): an entry of the
   strict memo answers a call without the entries and records that its evaluation
   leaves, and a later call or walk then counts in full. It is to count at most c · U₀,
   which is not proved.
2. **Work.** When the parse meets the
   [conditions for linear cost](parsing.md#conditions-for-linear-cost), the work of P
   is at most c · K · (L + 1) · (n + 1) (not implemented), the form of the bound of a
   parse from scratch. K is the greatest of the K of
   [Classification](parsing.md#classification) for t, the K_R of P and K_T, the largest
   number of combinations of the values of the variables that one rule that calls no
   rule reads, among the calls of the reference parse of t at one position. L is that of
   P. The [linear cost proof](../proofs/linear-cost.md#theorem-linear-cost) defines all
   of them. In the class Linear it is at most c · (n + 1). The bound compares P with no
   other parse. [Document Reparse Cost](../proofs/document-reparse.md) proves it under
   the assumptions that it lists, for the reference engine and a parse without a
   recovery pass. That the bound holds with a recovery pass is not proved. A parse whose
   recovery pass inserts is outside the conditions, and item 3 is its bound.
3. **Work after edits.** The work of P is at most c · (U + R + D + J)
   (not implemented). R is at most U₀ where the parse from scratch evaluates
   each iteration that P reuses, or copies it as a suffix copy of a run site,
   which counts one unit for each element ([Cost](parsing.md#cost)); where a
   record of its own lets the parse from scratch take an iteration in another
   way, this is not proved, and it fails for some grammars without linear cost
   ([Classification](parsing.md#classification)). In a parse without missing-token
   insertion, D is at most c · U₀, since the parse from scratch lists the same
   errors and an outcome reports at most a constant times the input that its
   parse matched; with insertion the specification gives no such bound. What P
   evaluates again follows from the edits and the examined ranges
   ([Reuse Model](#reuse-model)): P evaluates a call again only where no kept
   entry answers it, and an edit of [a, b) keeps an entry only when its
   examined range ends at or before a, or starts at or after b and its
   evaluation is position-free. So after one edit P evaluates again, among
   others, the calls whose examined ranges overlap the replaced range or, for
   an insertion, cover the slots on both sides of it, the calls at positions
   inside the replaced range, the calls after the edit whose results read
   positions or hold recovered errors, which are dropped even when the edit
   does not change the length of the text, the calls that no earlier parse
   made, and those whose entries lag.

Item 3 bounds the work by U, R, D and J; a reparse after a local edit is
fast only if these stay small, and the Reuse Model and the model of values
decide that, not this section. Today they need not: a resumed repetition takes each
reused iteration and builds the list of its values again with every element
(R); the dropped entries after an edit are evaluated again (U); and the long
texts that a parse after an edit takes are copied, so that a parse after
each edit that takes the text of the whole result copies the whole text (J). Beyond item 3, the reads of the elements of a shifted
list or of the children of a shifted node, and the backends that copy reused
values, do work that grows with the length of the reused value (see the lists
below).

The constant c depends only on the grammar and the backend. It does not depend
on n, on the edits since the previous parse or on the length of the edit log,
or on anything that the Document retains from earlier parses: its memo entries,
live, dropped or lagging, and the chains that hold them, its run records, the
nodes and values that these reach, the slots of its memo table, the capacity
of the storage that it keeps and the texts of earlier revisions.

The bounds are to hold on every backend that provides a Document (the three
backends of the engine, the `Parse` and `ParseValue` of a generated Go parser
and the `parse` and `parseValue` of a generated TypeScript parser), in either
position unit, with or without the recording of expectations and with
missing-token insertion. They are to hold for a parse that completes, for one
that ends in a syntax error or a run-time error of an action, and for one that
a cancellation or a limit interrupts, counting the work up to the interruption
and the clearing of its state. A parse after a batch, after `ResetHistory` or
after the memory limit drops what the Document retains is a parse from scratch
with the work of the Document added.

Two kinds of work lie outside the bounds. The capture of a `Snapshot` and the
comparison of change notifications follow the outcome and are proportional to
the text and to the graph that they capture, which includes the values that the
parse reused ([Snapshots](#snapshots)). An edit does its own work outside every
parse: in proportion to its text, to the positions that it replaces, as far as an
earlier parse reached them, and to their entries and to the chunks of the memo's
slots behind it ([Reuse](#reuse)), and,
once the text is held in pieces, a walk over the pieces, a copy of the rest of the
initial text or of an inserted one when edits have removed more than three quarters
of it and, when the number of the pieces passes a bound, a copy of the whole text
into one piece. Generated Go copies the pieces that an edit touches. A drop of the
history can copy the text once, to let go of the storage of a longer one. A backend meets the
bounds without moving work of a parse into the edits beyond that.

Until the bounds are implemented, these bounds of
[Work of a Document Parse](#work-of-a-document-parse) exceed item 2, since they
grow with what the Document retains:

- the removal of the entries that lag or are out of reach, the indexes of chains
  and their probes, and the walk of a store to the entry it replaces, which grow with the entries
  that earlier texts left at a position;
- the search in a recorded run of the previous parse, which passes the
  recorded iterations of that parse.

This exceeds item 3 on every backend, whatever the Document retains. Whether it stays within item 2 is
not proved:

- the chunks that a parse adds for the slots of its memo table where it stores past the positions that earlier
  parses reached ([Reuse](#reuse)), one for each 2,048 positions of the text between, and a copy of the list of
  the chunks when it grows. A reused entry can take the parse over
  all of that text at one call, which U counts as one event and R, D and J not at all.

This exceeds item 2 for some grammars without linear cost:

- the iterations that a parse reuses from recorded runs that overlap, one run
  for each position at which a repetition started: they are part of R, and the
  parse from scratch can take them from the records of a run site;
- the iterations that a rule that only a Document memoizes reuses when a parse
  evaluates it again at one position under another assignment of an equal
  string: each evaluation can take one recorded run whole. They are part of R
  too.

These exceed items 2 and 3, since they grow with the length of a reused value:

- the reads of the elements of a shifted list and of the children of a shifted
  node, which build every element at its distance;
- the generated TypeScript runtime, which copies a reused value instead of
  placing it under a shift.

The engine also clears, at the end of each Document parse, the whole capacity
of its stack of repetition values, which grows with the longest stack of an
earlier parse, against the rule above that the capacity left by earlier parses
changes no work.

## Change Notifications

Notifications are off by default. `doc.EnableChanges(limit)` turns them on for
one document before the edits and parses to be observed. The positive `limit`
bounds the number of queued events; it does not bound the bytes of replacement
text or the size of the comparison snapshot. Enabling twice is rejected.
`doc.DrainChanges()` transfers owned records out and clears the queue. Tracking
retains one comparison snapshot. A record is a `DocumentChange`: its `Kind` (an
`input.DocumentChangeKind`), the versions `From` and `To`, the position `Unit`, the
`Edits` of an edit event as `input.TextEdit` values, `FullRefresh`, the conservative
`Invalidated` and `Reevaluation` of an edit, and the `Output` comparison of an outcome
(an `input.OutputChange`).

There are three kinds of event.

| Kind | Meaning |
|:--|:--|
| `ChangeEdit` | An accepted edit or atomic batch. `From` is the coordinate base and `To` the resulting source revision. Batch edits remain simultaneous replacements in the base coordinates and original order. Failed operations and empty batches emit nothing. Identity edits still advance the version and emit an event |
| `ChangeOutcome` | A `Parse` or `Snapshot` outcome. `From` identifies the preceding comparable capture and `To` the current revision. It MAY cover several previously delivered edits and does not advance an edit-replay cursor, so source revisions and displayed-output revisions are tracked separately |
| `ChangeFullRefresh` | Replaces history that overflowed the limit. Consumers rebuild from the latest state; the marker cannot reconstruct dropped edits or intermediate comparisons. A gap in edit revisions also requires a rebuild |

Edit events mark the whole output conservatively invalidated, and their
re-evaluation is reported as `unknown`, because invalidation and memo statistics
cannot establish execution ranges. Notifications never promise minimal tree
differences.

The first capture reports `OutputMayHaveChanged`. Later complete captures report
`OutputUnchanged` or a conservative `OutputChanged`, comparing immutable node
metadata, positions, string text, elements, scalar fields, syntax diagnostics
and graph sharing. Alias topology and nil versus empty collection differences
count as changes; this is a refresh policy and not language value equality.
Unknown non-syntax diagnostic types count as changed. Source text and parse
statistics are not part of output equality.

With tracking enabled, both `Parse` and `Snapshot` capture and compare under the
invocation's context and memory limit; the capture and the comparison are
[work of the Document](#work-of-a-document-parse), which no `Compute` limit counts.
A cancellation, a memory limit, or a compute limit during the parse returns nil and emits `OutputUnavailable`, which clears comparison
continuity: the next successful capture reports `OutputMayHaveChanged`. Completed
syntax failures stay comparable. Unsupported captures also report unavailable.

Snapshots that consumers retain stay immutable. `Parse` returns a `Node`
that later parses do not change, but which shares nodes with them; a
`Snapshot` never changes.
The `To` of a `ChangeEdit` is the document version after the edit, and the `To` of a
`ChangeOutcome` is the document version when the `Parse` or `Snapshot` ran. The
version of the latest outcome can therefore be older than the version of the latest
edit: edits that follow an outcome are not part of it.

## Validation and Errors

| Condition | Result |
|:--|:--|
| `NewDocument` with `Recognize`, an unavailable backend or an unknown start rule | Error; no document |
| A negative `WithMissingTokens` limit in `NewDocument` | Error; no document |
| `Edit` range outside the text, or inside a character in `Bytes` | Error; text and version unchanged |
| `EditBatch` with a foreign or stale version, unordered or overlapping edits, repeated starts or invalid ranges | The whole batch is rejected |
| Parse option that changes unit, backend, start rule, mode, missing-token limit or strict-only selection | Error before execution; caches and statistics kept |
| Missing-token limit exhausted during `Parse` or `Snapshot` | The `*SyntaxError` of the strict pass, no result and a nil snapshot; recovery memo cleared, strict memo kept ([Missing Tokens](#missing-tokens)) |
| Cancellation, or a compute or memory limit, during `Parse` | Error and no result; execution state cleared |
| Cancellation or a memory limit during `Snapshot`, or a compute limit during its parse | Nil snapshot and a fatal error |
| Unsupported field value type while freezing | Nil snapshot and `*SnapshotCaptureError` |
| `EnableChanges` twice | Error |
| Stream diagnostic options (`WithDiagnosticCallback`, `WithDiagnosticLimit`) | Rejected |

## Compatibility and Support

All three engine backends and both position units support documents. Generated Go
parsers provide an opt-in `Document` with `NewDocument`, `Text`, `Edit`, `Parse`,
`Stats` and `Node.Clone`, and, with typed values, `Document.ParseValue`; they have
neither `EditBatch`, `Version`, `Unit`, `Snapshot`, `CacheStats`, `ResetHistory`
nor change notifications. `Parse` reuses memoized results and resumes runs as
the engine does, and their `Stats` counts both; `ParseValue` is `Parse` followed by
the typed view of its result.
Generated TypeScript parsers provide an opt-in `Document` with `createDocument`,
`text`, `bytes`, `edit`, `parse`, `stats` and, with typed values, `parseValue`.
`text` and `bytes` return the current text as `doc.Text()` defines it, in
`CodePoints` with each invalid UTF-8 byte replaced with U+FFFD. It
reuses the memoized results of earlier parses and resumes runs as the generated Go
`Parse` does, in `parse` and in `parseValue`, which converts the result of such a
parse, and its `stats` counts both. See
[Generated Parsers](generated-parsers.md#incremental-documents).

## Conformance

The behavior is established by the document tests of the repository, which
compare random edits with fresh parses, and by the edit fuzzer of
`sxir edit-fuzz`, which compares every reparse with a fresh parse.
