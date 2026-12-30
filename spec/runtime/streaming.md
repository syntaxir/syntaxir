# Streaming

A stream parse reads its input from an `io.Reader` and hands each element of a
`#stream` repetition to the caller as soon as the element matches. The parser
then forgets the element and the input before it, so the memory a parse retains
depends on the size of one element and not on the size of the input. This
chapter defines the grammar construct, the Go entry points and their results.
The `#stream` pragma itself is listed in [Pragmas](../language/pragmas.md#stream).

## Scope and Terminology

An **element** is the value that one iteration of a `#stream` repetition
contributes to the list of an ordinary parse: the value of the rule if the element
is a rule with an action, and a node (a string, tuple or list node) otherwise. An
element whose expression has no valued element, for example `(-"a")* #stream`, is
the unit `()`.

A **stream parse** is a parse started with `Parser.ParseStream` or
`Parser.Iterate`, or with `sxir parse -stream`. The **streaming repetition** is
the `#stream` repetition of the start rule.

## Contract

### Grammar

| Property | Definition |
|:--|:--|
| Placement | `#stream` MUST annotate a repetition (`*`, `+` or `#repeat(n,m)`) that is the body of a rule, an item of the body's top-level sequence, also of a sequence grouped in such an item (`"h" ("a" items:record* #stream)`), or the expression that such a body or item captures, through any number of nested captures (`items:record* #stream`, `x:(items:record* #stream)`); groups and the attributes `@error`, `@diagnostic` and `#ignorecase` around the body, an item or a capture do not change what is top level, and any other construct around them, such as `#atomic`, `#missing` or a lookahead, does: `(item* #stream) #atomic` is rejected, because its string node would need the input that a stream discards |
| Arguments | `#stream` takes none |
| Multiplicity | A rule body has at most one `#stream` |
| Left recursion | A rule with `#stream` MUST NOT be on a left-recursion cycle, including one that exists only with token insertion (`#missing`). Growing a cycle evaluates the bodies of its rules again from the position where the growth started, which would deliver elements again after `emit` has seen them. Left recursion that the stream rule calls, such as inside an element, or that calls the stream rule after consuming input, is allowed: `rule main = item* #stream; rule item = "a" / main` is rejected, while `rule main = item* #stream; rule item = e ";"; rule e = e "+" "n" / "n"` is accepted |
| Streaming rule | Only the start rule of the parse, at call depth 1, streams. In every other call of a rule that contains `#stream`, the repetition is an ordinary repetition |
| Suffix | After the repetition ends, the rest of the start rule MUST match as in an ordinary parse |
| Reads after the repetition | The predicates of the rule that run after the repetition MUST NOT read a capture that holds the repetition, and MUST NOT take `text` of a capture made before the repetition unless the capture holds a string node (a literal, a character class, `.`, an `#atomic` expression, or a call of a rule without an action or a declared type whose body is one), which holds its text. A `text` of a lambda parameter counts as a text of each capture that its predicate statement reads. A stream leaves the elements it hands over out of the repetition's list and does not hold the input before the last commit point ([Positions and Text](#positions-and-text)), so such reads could decide the parse otherwise than an ordinary parse does. A variable bound before the repetition carries a text across it: `var v string` with `rule main = h:header { v := text($h) } items:record* #stream { v != "" } $$`. A predicate inside the repetition sees only the captures of its own element ([Predicates](../language/predicates.md)), so it cannot read a capture made before the repetition; a variable bound before the repetition carries a value into it. The inline actions after the repetition see only their own captures, and are not restricted. The rule's action is not restricted either: a stream parse does not evaluate it ([Entry Points](#entry-points)). With this rule a stream parse ends as an ordinary parse of its input ends without the start rule's value at its top call: its action and its conversion to the rule's node type ([Streaming proof](../proofs/streaming.md#theorem-stream-parses-follow-batch-parses)) |
| Finite bounds | `#repeat(n,m)` delivers at most `m` elements and fails if fewer than `n` match. `#repeat(0)` executes no elements. Input beyond the maximum is left for the suffix: `"a" #repeat(1,2) #stream "a" $$` accepts `aaa` and delivers two elements. A later suffix or minimum failure does not retract elements already delivered |
| Empty elements | If the maximum permits an element, the first element that matches the empty string is delivered once and ends the repetition. It counts toward the minimum; if the total is still below the minimum, the parse fails without retracting delivered elements. For example, `_ #repeat(2) #stream` on empty input delivers once and fails, as batch parsing fails after one empty iteration |
| Recovery | `#recover` MUST NOT wrap the `#stream` repetition, in either pragma order, because rewinding could reach discarded input. `#recover` inside each repeated element or its rule is allowed. `@error` MAY label the streaming repetition. A compiled grammar that contains the unsafe wrapper is rejected when it is loaded |
| Ordinary parses | `Parse` and every other non-stream entry point treat `#stream` as an ordinary repetition, except that a recovery pass resumes after the elements that the strict pass matched ([Recovery in a Stream](#recovery-in-a-stream)) |
| Recognition | Recognition treats `#stream` as an ordinary repetition, resuming a recovery pass as an ordinary parse does, and invokes no callbacks. Captures that element predicates read are still built; element values are not collected |

### Entry Points

```go
func (p *Parser) ParseStream(r io.Reader, emit func(Node) error, opts ...ParseOption) error
func (p *Parser) Iterate(r io.Reader, opts ...ParseOption) (*StreamIterator, error)
```

`ParseStream` calls `emit` once per element, in input order, and returns only an
error: it returns no tree. The values of whatever precedes or follows the
streaming repetition (a header, a footer) are matched and checked and then
discarded. A stream parse builds no value of its start rule at its top call: it
neither evaluates the start rule's action nor converts the value to the rule's
node type, so an action that would fail or read the list of the streaming
repetition does not change the outcome, and the parse counts none of the
action's [compute units](parsing.md#compute-units). The top call counts the
units of its call and of its key as every call does, but it stores no memo
entry, so it takes no entries of recovered errors where an ordinary parse
stores the result of its start rule, and counts no unit for them. A call of the start rule
inside the stream, which does not stream, builds its value as in an ordinary
parse. The start rule MUST contain a streaming repetition; otherwise
`ParseStream` returns the error `rule main has no #stream repetition` (with the
start rule's name), even if a rule that the start rule calls has one. Another
rule streams when it is made the start rule with `Parser.WithStart`.

`sxir parse -stream` prints each element on its own line (JSON by default, an
S-expression with `-f sexpr`) as it is delivered, then reports the final error,
if any. It cannot be combined with `-recognize`.

`Iterate` is the pull form. It validates the entry point without reading.
`StreamIterator.Next` advances the parse to one committed element or to the
terminal result and returns `(node, ok, err)`; `ok` distinguishes a successful
`nil` element from the end of the stream. After completion, repeated calls
return the same terminal error or a clean end. `Close` is idempotent; after an
early `Close`, `Next` returns `ErrStreamClosed`. The iterator does not close its
reader. One goroutine owns an iterator: calls to `Next` and `Close` MUST NOT
overlap, including from a callback. `Close` cannot interrupt a blocked `Read`.

Every parser that streams returns the one type `runtime.StreamIterator`, which
`runtime.NewStreamIterator(run)` makes: `run` parses the stream, passes each committed
element to its `yield` argument and returns the error that ends the parse, or nil, and
stops once `yield` returns false. `run` starts at the first call of `Next`. Programs
get an iterator from a parser rather than make one.

### Delivery and Finality

- Each element is delivered as soon as it matches, in the middle of the parse and
  before the next element is tried. The parser reads nothing from the reader while
  `emit` runs.
- An element is final. Once `emit` has seen it, the parser never backtracks to
  before it. What the caller receives is provisional until the parse returns a nil
  error, because input after the last element can still be invalid.
- The parser reads input only as far as needed. An element that ends in a fixed
  literal is delivered when its last character arrives. An element that ends in a
  repetition (`+`, `*`, `?`) is delivered after the parser has seen one further
  character, because that character shows that the repetition ended. This holds in
  both position units: decoding an ASCII character or a complete UTF-8 sequence
  does not wait for unrelated later bytes. An incomplete UTF-8 prefix waits for the
  remaining bytes or for the reader's end of input.
- PEG lookahead and buffering MAY cause the parser to read beyond the element
  that a `Next` call returns.

### Positions and Text

`Node.Start`, `Node.End`, `.Start` and `.End` in actions, and `SyntaxError.Pos`,
`Line` and `Col` count from the start of the whole input, regardless of how much
has been discarded; the parser keeps a running line and column for the discarded
part. The position unit option changes all of them to bytes.

The parser keeps no text for the caller. String nodes (literals, classes,
`(...) #atomic`) carry their text in `Node.Text`; tuple and list nodes do not. `text(...)` of a node
other than a string node, whose text is the text it holds, is the input of the
node's range, which the stream holds only from the last commit point (the end of
the last delivered element) on. The rule on [reads after the
repetition](#grammar) keeps every predicate from taking a text of a range that
begins before the commit point, and a stream parse does not evaluate the start
rule's action, which could take one ([Entry Points](#entry-points)). The checker
therefore guarantees that no valid grammar takes such a text: every text that a
stream parse takes is the text that an ordinary parse takes, whatever input
before the commit point the stream still holds, so the text, and the outcome and
compute units of the parse, are the same however the input is split into chunks.
A [compiled grammar](compiled-grammars.md) that was made to take such a text
ends the parse with an error of invalid bytecode where it takes it; that error
does not depend on the chunks either. A text in a stream costs the length of its result, the
text a string node holds or the input of its range, and has that many compute units, so
the cost classes of a grammar promise for a stream their bound
plus the total length of the texts (see [Classification](parsing.md#classification)).

After an element is delivered, the input before it is discarded except for the one
unit before it (a byte with the `Bytes` unit), so `^` (beginning of line) still holds
at the start of the next element. No construct of the language looks further back.

### Options

| Option | Effect in a stream parse |
|:--|:--|
| `WithUnit`, `Limits.Depth` | Apply |
| `WithContext`, `WithLimits` | Apply to the whole stream invocation, including diagnostic callbacks and the retained tail of a [diagnostic limit](#recovered-errors), which the memory count holds ([Memory](#memory)) and which spends no compute units. A zero `Compute` selects the [default budget of a stream](parsing.md#default-limits): `max(2^20, 1024 * d)` for the furthest demanded position `d`, which does not depend on how the reader chunks the input; `Unlimited` disables it. The resolved `Input`, at most the [longest input](parsing.md#default-limits) of 2^31−1 units, fails the stream with `LimitInput` when the parse [demands](parsing.md#checks-and-interruptions) a unit beyond it and the stream has one; a parser that reads ahead past it fails only at that demand. A finite `Memory` bounds the window of the stream, as [Memory](#memory) describes |
| `Recognize` | An error |
| `WithoutRecovery` | The stream is the [strict pass](parsing.md#strict-only-parses) alone, keeps no checkpoints and ends at the first syntax error |
| `WithDiagnosticCallback`, `WithDiagnosticLimit` | Stream-only; see [Recovered errors](#recovered-errors) |

A `Parser` supports any number of concurrent stream parses; each has its own state.

### Recovery in a Stream

A stream cannot go back before an element that it has delivered. So the
[recovery pass](parsing.md#strict-first-recovery) of a start rule with a
streaming repetition **resumes at the last commit point**. The rule is the same
in every parse of such a start rule, whatever the entry point (a stream, a
whole-input or typed parse, recognition, a prefix or reader parse, or a
[Document](documents.md#recovery) parse), so a stream delivers the elements of
the batch parse of its input. It holds of the start rule at call depth 1; a rule
with `#stream` called below that has an ordinary repetition.

A **commit point** is the end of each element of the repetition that the strict
pass matched: in a stream, the point where the element is delivered. At each
commit point the strict pass replaces its **checkpoint** with the state at that
point:

- the position, with its line and column;
- the captures and variables of the start rule;
- the scope of its cuts and the `@error` label in effect at the repetition;
- the number of iterations;
- the start of the start rule's frame, and of each capture, group, `@error` label
  and `@diagnostic` label of the start rule that is open there, each with its line
  and column;
- an insertion state with no insertion on the path and no attempts but with the
  activation of the start rule's body that began at its call, and an empty list of
  recovered errors.

A checkpoint holds no farthest failure and no memo entry. Its size is bounded by
the frame of the start rule, and it counts no compute units, so the strict pass
counts what the parse with recovery off counts.

When the strict pass fails after it matched an element, the recovery pass
continues the start rule from the checkpoint, with recovery on:

- If the repetition can take another element, with the next iteration.
- If the repetition ended at the checkpoint, at the maximum of `#repeat(n,m)` or
  after an empty element, with the end of the repetition, as in any parse. When it
  matched fewer elements than its minimum, which only an empty element can cause
  there, it fails, and the recovery pass fails with it. Otherwise the pass goes on
  with the part of the rule after the repetition.

The recovery pass thereby continues the call of the start rule that the strict pass
made and counted, in a stream, a batch parse and a [Document](documents.md) alike:

- It counts no unit for that call or for its key.
- It neither looks up nor stores a result of that call. So it takes no entries of
  recovered errors for a stored result, and in a Document no later parse finds one of
  a call that continued from a checkpoint.
- The call is active: when the start rule is recursive, it counts as one level against
  the [nesting limit](parsing.md#limits), as in a pass from the beginning of the input.

A [trace or a profile](observability.md) still reports the call once in the recovery
pass, since the pass evaluates the rest of its body.

The elements before the checkpoint keep the values that the strict pass gave
them, and their typed values in a typed parse; the recovery pass appends to the
same list. A stream has delivered them already. When the strict pass matched no
element, the recovery pass starts at the beginning of the input.

The diagnostics of the parse begin with the syntax error of the strict pass, as
for every [recovery pass](parsing.md#recovery-pass). A stream delivers that error
with the first element of its recovery pass, before the element; when the
recovery pass delivers no element, at the end of the stream, before its result.
The first recovered error that equals it, if there is one, is no diagnostic: it
is not listed, the diagnostic callback never receives it and a
[diagnostic limit](#recovered-errors) does not count it. Later errors that equal
it are kept.
When the recovery pass fails with a syntax error or stops at the limit of missing
tokens, the stream ends with the syntax error of the strict pass; any other stop
of that pass ends the stream with its own error. The elements delivered before
stay delivered.

The compute units of both passes add up, as for a batch parse
([Compute Units](parsing.md#compute-units)). An explicit `Compute` limit applies
to the sum, and the default budget of a stream applies to each pass on its own
([Default Limits](parsing.md#default-limits)). The recovery pass
[adopts](parsing.md#pass-independent-rules) the strict pass's memo entries of
adoptable rules that start at or after the position of the checkpoint it continues
from, and none that starts before it. Since a stream stores every result, it defers
no call. A commit of the recovery pass drops an adopted entry before the commit
point as it drops any other result. A finite `Memory` is a hard bound, and what a parse keeps
for a possible recovery pass counts against it: the checkpoint and, for a reader,
the strict entries that it keeps for the recovery pass and, from a source without
a size, the input that the pass would read again. The entries are a cache, which
the parse releases first, and recovery stays on without them. When the count is still
past `Memory`, the parse releases the checkpoint and the input together, which lowers
the [memory count](parsing.md#memory-limit), and goes on strict-only. A success is not
affected. A syntax failure then ends the stream with a `LimitError` of kind
`LimitMemory` whose `Pass` is recovery, not with the error of the strict pass (the
fields are those of the [memory limit](parsing.md#memory-limit)). So the strict pass
stops for memory only where the parse with recovery off does. A
[strict-only](parsing.md#strict-only-parses) stream keeps no checkpoint and does not
resume.

### Missing Tokens

With a positive `WithMissingTokens(n)`, the recovery pass of a stream parse
inserts missing tokens for [`#missing`](../language/pragmas.md#missing) as the
batch parse of its input does: it delivers the elements of the batch result, with
the same insertions and recovered errors, and fails where the batch parse fails.
The limit `n` holds for the recovery pass of the whole stream, not for each
element. A delivered element of the recovery pass fixes the insertions before its
end, which no backtracking reaches. A commit of that pass keeps the count of
attempted insertions and the records of the insertions on the path at or after the
commit point, so a rule that begins at the commit point inserts there as in the
batch parse, and drops the records before it: the records by which a site inserts
at most once for an activation at a position, not the inserted values or the
recovered errors. Backtracking below a commit point never brings a dropped record
back. A
parse that exhausts the limit ends with the syntax error of its strict pass, and
the elements delivered before stay delivered.

## Validation and Errors

The following are compile-time errors for `#stream`. A grammar can report more
than one, and the order in which they are reported is not specified.

- `#stream is only allowed at the top level of a rule body`
- `a rule body can have only one #stream`
- `#stream cannot be used in rule NAME, which is on a left-recursion cycle; growing the recursion would re-evaluate elements already delivered`
- `#recover cannot wrap a #stream repetition; recover inside each element instead`
- `capture NAME holds a #stream repetition and cannot be read after it: a stream parse hands the elements to the caller instead of keeping them in its list`
- `text of capture NAME, made before a #stream repetition, cannot be taken after it: a stream parse does not hold the input before the end of the last element it delivered; bind a variable to the text before the repetition`
- `#stream must be attached to a repetition (*, +, or #repeat(...))`
- `#stream takes no arguments`. Source text cannot express this case, because
  `#stream(1)` is a syntax error; it arises only in a grammar AST or JSON.

A stream parse ends in one of the following ways.

| Cause | Result |
|:--|:--|
| The input does not match, with recovery not enabled or in both passes | The `*SyntaxError` of the strict pass, with the absolute position, line and column. Elements delivered earlier, by either pass, stay delivered. The repetition ends where an element stops matching; the parser then expects either another element or the rest of the start rule, so a trailing `$$` makes unparsable input an error and not a silent stop |
| `emit` returns an error | Parsing stops at once, no further element is delivered and `ParseStream` returns that error unchanged (`errors.Is` and `==` both work) |
| The reader fails | A non-EOF error from `Read` is returned as it is, when the parse [demands](parsing.md#checks-and-interruptions) the position after the input that the reader yielded before it; a parser that reads ahead holds the error until that demand, and a parse that ends first does not return it. Elements completed before the demand are delivered; an element cut by it is not |
| Errors were recovered | `ParseStream` returns the recorded errors as `SyntaxErrors` after every element was delivered |
| Cancellation or a compute limit | The interruption error is returned instead of a completed diagnostic result; elements already delivered remain delivered. A reader or callback blocked in caller code cannot be preempted |
| `emit` or the reader panics | The panic propagates with its original value on every backend, including values that implement `runtime.Error`. A parser that reads ahead and meets a panic of the reader holds it as it holds an error of the reader, and raises the same value at the [demand](parsing.md#checks-and-interruptions) of the position after the input that the reader yielded before it; a parse that ends first does not raise it. Delivered elements stay valid; the parser does not close the reader |

### Recovered Errors

With `#recover` inside an element, the [recovery pass](#recovery-in-a-stream)
turns a bad element into an error value that is delivered like any other element,
and parsing continues. At the end the parse
returns the recorded errors as `SyntaxErrors`, a result that means success with
diagnostics and is distinguished from a fatal `*SyntaxError` by `errors.As`. By
default all recovered errors are retained until the end of the input.

`WithDiagnosticCallback(func(*SyntaxError) error)` receives each committed
recovery immediately before the element it belongs to; `Next` invokes it while
advancing to that element. Recoveries that were backtracked are not reported.
The callback receives a copy that it may keep or modify. If it returns an error,
parsing stops with that error and the element is not delivered. Recoveries in a
successful suffix are reported before the terminal result. A recovery made
before the streaming repetition is made by a recovery pass that starts at the
beginning of the input, and is reported with those of the first element,
or with those of the suffix when no element is delivered. The callback receives
the [syntax error of the strict pass](#recovery-in-a-stream) before the first
recovery of the recovery pass that it receives.

`WithDiagnosticLimit(n)` retains at most `n` diagnostics, in order of
occurrence: the committed recoveries and, once the stream reports it, the
syntax error of the strict pass. That error counts in `Total` and is always
retained, first in the list, so a positive limit keeps it and the latest `n -
1` of the others. A positive limit bounds the retained tail, while the callback
still receives every committed recovery for as long as it returns nil. If
errors were dropped, the terminal error is `*TruncatedSyntaxErrors` with the
fields `Errors`, `Total`, `Dropped` and `CountsSaturated`; its `Unwrap` exposes
the retained errors as `SyntaxErrors`. `Errors` is the retained tail, `Total`
the number of diagnostics of the stream, and `Dropped` the number of them that
the tail does not hold. Counts saturate and do not wrap; when `CountsSaturated`
is true, `Total` and `Dropped` are lower bounds. If the total does not exceed
the limit, the terminal error is an ordinary `SyntaxErrors`. A limit of zero
keeps the unbounded behavior. Neither diagnostic option changes the compute
units of a stream. A negative limit is invalid. The two diagnostic options are
rejected by `Parse`, `ParsePrefix` and `Document`; any value, including zero,
is a stream-only option. A limit does not bound what the callback stores. With
tracing enabled and a positive limit, the successful start-rule exit event
exposes the retained tail through `TraceEvent.Recovered()`; only the terminal
`TruncatedSyntaxErrors` has the total and dropped counts.

## Memory

An element is matched in memory as a whole, so the memory held for the input and
the tree of an element depends on the size of that element. Once the callback has
returned, the parser keeps no reference to the element, and the input and memo
entries before it are released as parsing continues, so the memory held does not
grow with the number of elements delivered. Recovered errors are retained until the
end of the input unless a [diagnostic limit](#recovered-errors) is set. A stream
with recovery enabled keeps one [checkpoint](#recovery-in-a-stream). A stream
drops its memo entries, skip slots and run and scan records before the commit point
at the first commit at least 1,024 position units past the commit at which it last
dropped them, or past the start of the input, so after each commit it holds none at a
position 1,024 or more units before the commit point. A recovery pass that continues
from a checkpoint has dropped nothing yet and starts with no entries, slots or records
of its own, so it measures the distance to its first drop from the checkpoint instead
of the start of the input. An action
that returns `nil` delivers `nil` to the caller. Variable values, active rollback
points and memoization keys keep their own data alive.

The [memory limit](parsing.md#memory-limit) of a stream follows the same window.
The count returns what the stream lets go of once nothing it still holds can
reach it. The nodes, lists, copied text, concatenated strings and variable
environments built since the previous element are let go of when an element is
delivered, but a memo entry or skip record stored by then, such as one of a
lookahead past the element, can still reach them: the count returns them when
the stream prunes its memo past every such entry and record. A prune also
returns the memo entries, slots and skip records it discards, and recounts the
memo keys and the lists of recovered errors that the remaining entries hold.
What the start rule built before its `#stream` repetition stays counted for the
whole stream. The count keeps the input buffer, the memo entries and the working
stacks the stream holds. A finite `Memory` therefore bounds the largest window, not the length of
the stream, with one exception: recovered errors. Without a diagnostic limit
they are retained for the result, so the count grows with every recovered error
of the stream, whether or not a diagnostic callback receives them. With a
diagnostic limit of `n`, an element's recovered errors are returned when it is
delivered, and the count holds only the `n` errors of the retained tail.

## Compatibility and Support

Streaming is supported by the engine on all three backends. Generated Go parsers
provide `ParseStream` and `Iterate` when generated with streaming enabled, and
typed variants with typed values. Generated TypeScript parsers provide the push
stream `createStream`, which the caller feeds chunk by chunk and which delivers the
elements, the error and the compute units of the Go `ParseStream` of the same input
whatever the chunks, and, with observability, its trace events; see [Generated Parsers](generated-parsers.md#streaming). Their
other entry points treat `#stream` as an ordinary repetition. A `Document` is always
parsed as a whole and does not stream.

## Conformance

The behavior is established by the stream tests of the repository and by the backend equivalence tests, which
require identical elements and errors from every backend.
