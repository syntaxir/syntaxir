# Incremental Parsing

`Parser.Parse` parses a whole text from scratch. An editor, a language server or a live preview parses a text that
changes a little at a time, and most of each new parse repeats the last. A `Document` holds the text and the memo table
of its last parse and applies edits. Individual `Edit` calls reuse unaffected results; `EditBatch` atomically
commits several replacements and starts the next parse with fresh reuse state. The result is the same as parsing
the new text from scratch.

|  |  |
|:--|:--|
| Input | A text in memory that is edited again and again |
| Engine API | `Parser.NewDocument`, `Document.Edit`, `Document.EditBatch`, `Document.Version`, `Document.Parse`, `Document.Stats`, `Document.CacheStats`, `Document.ResetHistory` |
| Grammar | Any grammar (some are much faster to reparse than others) |
| You get | A full tree for every version of the text |
| Saves | Time: unchanged parts are not parsed again |

`NewDocument` returns a `runtime.Document`, which has `Text`, `Unit`, `Edit`, `Parse`, `Stats`, `CacheStats` and
`ResetHistory`. The engine's `Document`, `*vm.Document`, adds `EditBatch`, `Version`, `Snapshot` and change
notifications; assert the returned value to use them, as in `doc := created.(*vm.Document)`.

An engine `Document` works with every backend ([Runtime](running-parsers.md)) and with both position units. It does
not work with `Recognize` (`NewDocument` returns an error). Standalone generated Go parsers support an opt-in
Document with the [`-document` option](generated-documents.md). With `-types`, they
also expose `Document.ParseValue`, which returns typed views over the result of `Parse`
([Typed Views](generated-documents.md#typed-views)). The model, history APIs, performance examples and recipes in these guides describe the engine
Document. A generated Go Document has the methods of `runtime.Document`, and its nodes have `Node.Clone`, without the
engine's `EditBatch`, `Version`, `Snapshot` or change notifications. If the problem is an input too big to hold, see
[Streaming](streaming.md): a `Document` is always parsed as a whole and
`#stream` has no effect on it, so the two do not combine.

To observe edits and parse outcomes for downstream indexes or highlights, enable
the opt-in [Document change notifications](document-changes.md) before editing.

The design is in [design record 007](../design/records/007-streaming-and-incremental-parsing.md).

The model, the API and a walkthrough with `Stats` are below. Three more guides continue: [What Incremental Parsing
Reuses](incremental-reuse.md) explains which results survive an edit and how to write grammars that keep more of them,
[Incremental Parsing Performance](incremental-performance.md) gives measurements and limits, and [Document Change
Notifications](document-changes.md) shows how a tool observes edits and parse outcomes. [Fuzzing
Edits](sampling-and-fuzzing.md#fuzzing-edits) checks a grammar against fresh parses with random edits.

- [The model](#the-model)
- [The API](#the-api)
- [Keeping a result while editing](#keeping-a-result-while-editing)
- [Managing reuse history](#managing-reuse-history)
- [A walkthrough with `Stats`](#a-walkthrough-with-stats)

## The Model

A `Document` is a text plus the memo table of its last parse. The memo table has an entry for every rule call (with one exception, below): the rule,
the position, and the result, together with **the range of input the call looked at** (the matched text, plus every
character that was examined to decide, such as the character after a `+` that ended it, and lookahead). When the text is
edited, an entry stays valid if the edit lies outside the range it examined, and is dropped otherwise. The next `Parse`
runs the grammar from the start rule as usual, but each rule call that finds a valid entry returns its result without
running. A long repetition is not even run element by element: it **resumes** its run from the last parse (see
[What is reused, and why](incremental-reuse.md#what-is-reused-and-why)). The result is always the same as parsing the new text from scratch. For an application-level check, compare the tree, positions and syntax errors after representative edits with a fresh parse.

Intermediate calls in an indirect left recursion can depend on an unfinished
seed whose eventual input range is not part of the call's own range. These
results, and calls that depend on them, are recomputed after any edit. A completed head retains
ordinary range-based reuse when it only used its own growing seed and no
completed seed-dependent calls. This includes independent nested heads. Calls
that read an outer growing seed or completed dependent entries can have less
reuse.

## The API

| | |
|:--|:--|
| `p.NewDocument(text, opts...)` | A document holding `text`. `WithUnit` (also the unit of `Edit`) and `WithExpectations` fix its mode; `WithContext` and `WithLimits` set defaults for initialization and later parses. Fails for an unknown start rule, or interrupted initialization. Nothing is parsed yet. |
| `doc.Edit(start, end, text)` | Replace `[start, end)` with `text`, in the document's unit. `start == end` inserts, an empty `text` deletes. An error if the range is outside the text, and with `Bytes`, if `start` or `end` is inside a character. Does not parse. |
| `doc.Parse(opts...)` | Parse the current text using construction defaults plus invocation overrides. Counters reset per call. Results and errors are those of `Parser.Parse`, including recovered `SyntaxErrors`. |
| `doc.Snapshot(opts...)` | Parse and capture the current revision as an immutable read-only result. Ordinary syntax and recovered errors are stored in the Snapshot; interruption or an option that changes the fixed unit/backend/mode returns no Snapshot. |
| `snapshot.Root()`, `snapshot.Text()`, `snapshot.Error()` | Read the captured root, exact text and diagnostic for that revision. The Snapshot does not move when the Document changes. |
| `snapshot.Materialize()` | Make an independent `Node` graph for existing Node consumers. |
| `doc.Stats()` | Last-parse `ParseStats`: `Evaluated` counts rule bodies run; `MemoHits` and `ResumedElements` count the two kinds of reuse, and `Reused` remains their sum. |
| `doc.CacheStats()` | Read-only, point-in-time reuse-cache counts and an approximate size of its retained backing storage. |
| `doc.ResetHistory()` | Drop memo, repetition and reusable parser history while preserving current text, version, construction options and last-parse statistics. The next parse starts fresh. |
| `doc.Text()` | The current text. |
| `doc.Version()` / `doc.Unit()` | The opaque current text revision and the fixed position unit. A new document starts at sequence 1; parsing does not advance it. |
| `doc.EditBatch(base, edits...)` | Apply a batch of nonoverlapping replacements in coordinates from `base`. A stale/foreign version or invalid edit rejects the entire batch. A successful nonempty batch advances one revision and does not parse. |

Recovered parser-produced syntax diagnostics returned by `Document.Parse` are owned by that call: each `SyntaxError`
and its `Expected` and `Messages` slices are copied before publication. Ordinary parse failures are newly constructed.
Caller-supplied errors such as `Context.Err` retain their identity. Mutating a returned parser diagnostic cannot change
memoized errors or a later parse. This does not detach the returned `Node` graph, which may share nodes with the mutable
document. Parsing and diagnostic publication use the same invocation controls; if publication is interrupted, `Parse`
returns no result and clears reusable state needed for a clean retry.

In byte mode, only the interior of a valid UTF-8 character is excluded as an edit boundary. Each invalid byte is
a separate replacement character, so it can be replaced or have text inserted before or after it. An edit can join
an incomplete prefix and continuation bytes into a valid character; the next parse invalidates results that depended
on the earlier decoding, including a prefix completed by an insertion at EOF. In code-point mode, invalid bytes
have already been replaced with U+FFFD; editing that normalized text does not reassemble the original bytes.

A `Document` is not safe for concurrent use; a `Parser` is, so use one `Document` per goroutine and share the `Parser`.
Several `Edit` calls can precede one `Parse`. Each successful `Edit` advances `Version` once, including a no-op; parsing does not. Both `Edit` and `EditBatch` are outside parse-compute limits.

Use `EditBatch` when one editor transaction contains several replacements. All ranges are measured in the unchanged base text, not adjusted after earlier edits in the batch. Starts must be strictly increasing and ranges nonoverlapping; insertions at the same position are rejected. A failed batch changes nothing. A successful nonempty batch advances the version once, clears reusable parse state, and leaves parsing to the next `Parse` call. Previously returned Nodes keep their positions. Cache reset means batches do not promise the reuse cost of a sequence of `Edit` calls.

```go
base := doc.Version()
err := doc.EditBatch(base,
    input.TextEdit{Start: 0, End: 2, Text: "xy"},
    input.TextEdit{Start: 3, End: 3, Text: "z"},
)
if err != nil {
    return err
}
node, err := doc.Parse()
```

The example assumes `doc` and the `sxir` import are already in scope. The insertion at 3 is interpreted against the original text, even though the earlier replacement is also in the batch.

Piece-backed storage is internal to `Document`; batch parsing and streaming keep
their contiguous input paths. `Document.Text()` and `Node.Text()` keep their
existing meanings. CodePoints initialization decodes and normalizes input; like
any preparation of the input it counts no compute units. For Bytes, a large
immutable input may be kept as an original string-backed piece without scanning
or copying it. A parse across pieces counts the same
[compute units](../../spec/runtime/parsing.md#compute-units) as on contiguous
input.

A pre-execution option error or cancellation leaves existing reusable caches and
the last `Stats` intact. Once parse execution starts, an interruption clears
the whole memo and repetition caches because completed entries can depend on
unfinished left-recursion seeds. Fully completed input tables may remain; partial
line or offset tables are never published and are discarded. The text and
options stay available for retry or editing. A fresh context and limits can
retry the parse; ordinary syntax errors and recovered errors are completed
outcomes and keep their reusable caches. Trace panics still propagate after
cleanup.

`WithContext` cooperatively cancels engine execution, and `WithLimits` bounds
per-invocation work. These are not elapsed-time or
buffered-byte limits. A blocked reader or callback cannot be preempted by the
parser; cancellation is observed after caller code returns. See [Streaming](streaming.md#cancelling-a-stream)
for the reader ownership boundary and [Runtime](running-parsers.md) for option names and
error handling.

## Keeping a Result While Editing

A tree that `Parse` returned keeps its positions, but the text, the diagnostics
and the version of the Document advance with each edit and parse. If a UI must
keep the tree, text, diagnostics, and revision of one parse visible together
while the Document advances, capture them together:

```go
snapshot, err := doc.Snapshot(runtime.WithContext(ctx), runtime.WithLimits(limits))
if snapshot == nil {
    return err // cancellation or a compute limit publishes no partial snapshot
}

text := snapshot.Text()
version := snapshot.Version()
root := snapshot.Root()
parseErr := snapshot.Error() // ordinary syntax/recovery errors accompany a snapshot
if root.Valid() {
    fmt.Println(root.Type(), root.Start(), root.End())
}
```

A normal syntax failure still returns a Snapshot with its text and version, a
zero root, and the copied syntax error. A recovered parse keeps its root and
recovered errors. Cancellation or compute limit exhaustion during parsing or
capture returns a nil Snapshot. The same invocation limits cover parsing,
copying text, freezing the graph, and copying diagnostics. Snapshot getters and
`Materialize` run after capture and have no inherited controller or compute limit.

`SnapshotNode` is a read-only handle on a node of the captured tree, with the node model of
[Nodes and Values](../../spec/runtime/nodes.md). Its zero value represents a nil node. Snapshots and handles can be
read concurrently while the single-owner Document is edited or parsed.

| Method | Meaning |
|:--|:--|
| `Valid()` | False for the zero handle, the handle of a nil value |
| `Kind()` | What the node stands for, as `Node.Kind` says (see [Reading Trees](reading-trees.md#reading-values-and-positions)); it panics on the zero handle |
| `Type()`, `Rule()` | The type name of the node: `"string"`, `"tuple"`, `"list"` and so on, or the name of a struct type; and the rule that produced it, as `Node.Rule` says. Both are empty for the zero handle |
| `Text()`, `IsTerminal()` | The text of a string node, and whether the node is a terminal |
| `Start()`, `End()` | The range of the node in the text of the revision |
| `Len()`, `Value()` | The number of elements of a tuple or list node, counting nil slots, and 0 for other nodes; the value of a node that holds a plain value such as an `int`, or the string of a string node, and `nil` otherwise |
| `ChildCount()`, `Child(i)` | The elements of a tuple or list node. `ChildCount` includes nil slots, and the handle of a nil slot is the zero handle |
| `Field(name)` | The value of a struct field and a presence flag, which distinguishes an absent field from a present nil value. A field that holds a nil node becomes a zero handle, while an untyped nil remains nil |
| `Fields()` | An owned slice of the fields, in original order |

The snapshot graph preserves shared nodes and cycles. It freezes only field
values of dynamic type nil, `int`, `string` or `bool`, and nodes; an
unsupported custom value returns `*runtime.SnapshotCaptureError` and no Snapshot.
`Materialize` makes an independently mutable graph, preserving identities,
cycles, nil slots, and nil versus allocated-empty collections. Use it when an
existing API requires a `Node`; each call creates a separate graph.

## Managing Reuse History

A document drops its reuse history by itself when an edit leaves little of a long text, so what it keeps stays in proportion to its current text. An `Edit` does so when it keeps less than a quarter of the longest text since the last drop, and that text had at least 4,096 units (code points, or bytes in `Bytes`). Replacing a whole file, pasting a text more than three times as long as the rest, and deleting most of a file, in one edit or in many, are such edits; typing in a long file is not. The next parse is then one from scratch. Its values, spans and errors are the same, but every node is a new object once, also in the part of the text that the edit kept, so a cache of your own that uses nodes as keys misses once. `Stats().Reused` counts nothing from the parses before the edit.

An editor can also choose when to release the history. For example, when a file has been idle, call `doc.ResetHistory()` and let the next `doc.Parse()` build a fresh memo. Reset keeps the text, its version, the selected unit and backend, construction defaults and the last parse's `Stats`. Trees returned earlier keep the positions of their revisions, before and after a reset. See [design record 035](../design/records/035-incremental-cache-controls.md) for the cache-control contract.

```go
before := doc.CacheStats()
doc.ResetHistory()
after := doc.CacheStats() // all four fields are zero immediately after reset
_, err := doc.Parse()      // parse the current text with fresh reuse history
_ = before
_ = after
_ = err
```

`CacheStats` describes retained history at the time of inspection:

| Field | Meaning |
|:--|:--|
| `LiveMemoEntries` | Memo entries currently linked for reuse. |
| `RetiredMemoEntries` | Retired memo entries retained for reuse. |
| `RepetitionElements` | Elements retained in resumable repetition runs. |
| `EstimatedBytes` | Approximate cache-owned backing storage. |

`EstimatedBytes` excludes document text, caller-held result trees, shared strings, shared expectation/error/environment payloads, map buckets and allocator overhead. It is neither process heap use nor a memory cap. Inspection traverses the cache and should be done by the same owner that edits and parses the document. `Stats` describes the previous parse instead: `Reused` remains the sum of `MemoHits` and `ResumedElements` for that parse.

## A Walkthrough With `Stats`

<!-- example: program main.go -->
```go
package main

import (
	"fmt"
	"log"

	"syntaxir.dev/sxir/pkg/compiler"
	"syntaxir.dev/sxir/pkg/grammar"
	"syntaxir.dev/sxir/pkg/runtime"
)

const grammarSrc = `@start
rule main =  line* $$
rule line =  [a-z]+ "\n" `

func main() {
	p, err := compiler.Compile(grammar.FromString("grammar.sxir", grammarSrc), compiler.WithStart("main"))
	if err != nil {
		log.Fatal(err)
	}
	doc, err := p.NewDocument("ab\ncd\nef\n", runtime.WithExpectations())
	if err != nil {
		log.Fatal(err)
	}

	step := func(what string) {
		node, err := doc.Parse()
		st := doc.Stats()
		if err != nil {
			fmt.Printf("%-28s {Evaluated:%d Reused:%d}  error: %v\n", what, st.Evaluated, st.Reused, err)
			return
		}
		fmt.Printf("%-28s {Evaluated:%d Reused:%d}  %v\n", what, st.Evaluated, st.Reused, node)
	}

	step("first parse")
	step("parse again")
	doc.Edit(3, 4, "x") // "ab\nxd\nef\n"
	step("edit inside line 2")
	doc.Edit(0, 0, "zz\n") // "zz\nab\nxd\nef\n"
	step("insert a line at the start")
	doc.Edit(0, 3, "") // delete it again
	step("delete it again")
	doc.Edit(1, 2, "!") // "a!\nxd\nef\n"
	step("break line 1")
}
```

```text
first parse                  {Evaluated:5 Reused:0}  ([(["a" "b"] "\n") (["c" "d"] "\n") (["e" "f"] "\n")])
parse again                  {Evaluated:0 Reused:1}  ([(["a" "b"] "\n") (["c" "d"] "\n") (["e" "f"] "\n")])
edit inside line 2           {Evaluated:2 Reused:3}  ([(["a" "b"] "\n") (["x" "d"] "\n") (["e" "f"] "\n")])
insert a line at the start   {Evaluated:2 Reused:4}  ([(["z" "z"] "\n") (["a" "b"] "\n") (["x" "d"] "\n") (["e" "f"] "\n")])
delete it again              {Evaluated:0 Reused:1}  ([(["a" "b"] "\n") (["x" "d"] "\n") (["e" "f"] "\n")])
break line 1                 {Evaluated:2 Reused:0}  error: 1:2: syntax error: expected "\n", [a-z]
```

- **First parse: 5 evaluations.** `main`, three `line`s and the fourth attempt at `line`, which fails at the end of the
  text. Failures are memoized too.
- **Parsing again: 0 evaluations, 1 reuse.** The entry for `main` at position 0 is valid, so the start rule is not even
  run.
- **Editing inside line 2** (`[3, 4)` replaced): 2 evaluations (`main` and the second `line`) and 3 reuses. The first
  line examined only `[0, 3)`, which ends where the edit starts, so it is kept as is. The third line and the failing
  attempt at the end lie after the edit, so they are kept with their positions shifted by the length change (zero here).
  `main` examined the whole text and the second line contains the edit, so both run again.
- **Inserting a line at the start:** `main` and the new line run; the three old lines and the failing attempt at the
  end are reused at their new positions.
- **Deleting it again: 0 evaluations.** The entry for the old `main`, shifted away by the insertion, was shifted back by
  the deletion and is exactly right again. Entries after an edit survive even if the parse after it did not use them,
  so undoing an edit can cost nothing.
- **Breaking line 1:** the result is the syntax error, as from a fresh parse. Nothing after the error is examined, so the
  rest of the memo table is simply left for later.

Reused results are not copied. Unchanged subtrees before an edit are shared with the new tree as they are, and
subtrees after it are shared too: the new tree reaches them under a shift by the edit's change in length, so their
nodes are not changed. A tree returned by an earlier `Parse` keeps the positions and the text of its revision, and it
can be read, also from another goroutine, while the Document edits and parses:

<!-- example: program main.go -->
```go
package main

import (
	"encoding/json"
	"fmt"
	"strings"

	"syntaxir.dev/sxir/pkg/compiler"
	"syntaxir.dev/sxir/pkg/grammar"
	"syntaxir.dev/sxir/pkg/runtime/value"
)

func js(n value.Node) string {
	b, _ := json.Marshal(n)
	return string(b)
}

func main() {
	p, _ := compiler.Compile(grammar.FromString("grammar.sxir", `@start
rule main =  line* $$
rule line =  [a-z]+ "\n" `), compiler.WithStart("main"))
	d, _ := p.NewDocument(strings.Repeat("ab\n", 100))
	t1, _ := d.Parse()
	before := js(t1)
	d.Edit(0, 0, "zzzz\n")
	t2, _ := d.Parse()
	l1, l2 := t1.Elem(0), t2.Elem(0)
	fmt.Println("line 50 starts at", l1.Elem(50).Start(), "and then at", l2.Elem(51).Start())
	fmt.Println("same handle:", l1.Elem(50) == l2.Elem(51))
	fmt.Println("earlier tree unchanged:", js(t1) == before)
}
```

```text
line 50 starts at 150 and then at 155
same handle: false
earlier tree unchanged: true
```

A node handle carries the shift under which it is reached, so `==` on handles of the two trees reports false for a
reused node that an edit moved; compare `Start()`, `End()` and content to see what is the same.
`Clone` is not needed to keep an earlier tree.

## Related Topics

- [What Incremental Parsing Reuses](incremental-reuse.md): which results survive an edit.
- [Document Change Notifications](document-changes.md): observing edits and parse outcomes.
- [Streaming](streaming.md): input too big to hold.
- [Running Parsers](running-parsers.md): backends, position units and the other parse options.
