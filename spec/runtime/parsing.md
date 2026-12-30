# Parsing

The preceding chapters define what a grammar means rule by rule. This chapter
defines a parse as a whole: how it starts, what the input and its positions are,
what a parse produces, how a syntax error is determined and reported, what
memoization can and cannot change, what a parse costs in time and memory, and
the limits and modes of a parse.

## Start Rule

A parse starts at a rule, the **start rule** of the parse. It MUST be one of the
start rules of the grammar, the rules marked `@start` (see
[Start Rules](../language/grammar-files.md#start-rules)). When no rule is named, the parse
uses the default start rule of the grammar. On every interface that takes the
name of a start rule, an empty name selects the default start rule of the
grammar; it does not select the start rule a parser was compiled or generated
for.

| Interface | How the start rule is selected |
|:--|:--|
| Go API | The `compiler.WithStart` option of `compiler.Compile` and `compiler.CompileGrammar`, where an empty name selects the default start rule; `Parser.WithStart` makes a parser with another start rule for whole-input parsing; `Parser.ParsePrefix` selects a start rule for one prefix parse without changing the configured start rule. Both take an empty name for the default start rule |
| Command line | `sxir parse -s <rule>`. It defaults to the start rule saved in a compiled grammar (`.sxirc`), and otherwise to the default start rule |
| Generated parsers | `Parse` uses the start rule selected when the parser was generated, the default start rule unless another was named; `ParseRule` and `ParseRuleValue` (`parseRule` and `parseRuleWithOptions` in TypeScript) take the name of a start rule, or an empty name for the default start rule |

Naming a rule that is not a start rule is an error that names the rule and says
it is not a start rule; naming an undefined rule is an error that says it is not
defined. The start rule is called at the beginning of the input
with no binding level, so an Operators Rule in it parses the operators of all
levels (see [Level-restricted calls](../language/operators-rule.md#level-restricted-calls)).

## Input and Positions

The input of a parse is a sequence of Unicode characters. The input is given as
text encoded in UTF-8; a byte that is not part of a valid UTF-8 sequence is read
as U+FFFD (REPLACEMENT CHARACTER) occupying one position.

### Positions

A **position** is a number that identifies a place between two characters of the
input: 0 is the beginning, and the length of the input is the end. The **range**
of a node is a pair of positions `[start, end)`.

Positions are measured in a **position unit**, which is selected for each parse.
The unit applies to node ranges, the `.Start` and `.End` members and the
`len` function in actions, and the line and column of syntax errors.

| Position unit | A position is the number of ... from the beginning of the input |
|:--|:--|
| Code points (default) | Unicode code points |
| Bytes | bytes of the UTF-8 encoding |

The unit affects only how positions are counted. Matching is always performed
one code point at a time: a character class or `.` matches exactly one code
point in either unit. In bytes, a code point that is encoded in several bytes
advances the position by that many, and each byte that is not part of a valid
UTF-8 sequence counts as one position (and one character U+FFFD) in either
unit.

This decoding also applies to literals. A U+FFFD in a literal matches either
its valid UTF-8 encoding or one invalid input byte, in either position unit.
For example, `rule main = "�"` accepts the single byte `0xff`; the
matched range ends at position 1. Two invalid bytes require two replacement
characters. Position units do not change which Unicode characters match.
The text of the string node is the matched input: byte mode keeps the invalid byte,
while code-point mode substitutes U+FFFD. The literal's spelling need not have
the same byte length as the matched input.

The unit is selected with `runtime.WithUnit(input.Bytes)` in the Go API and with
`sxir parse -unit bytes` on the command line. In the Go API, `parse` names the package
`syntaxir.dev/sxir/pkg/runtime` and its subpackages, which hold the types that the compiled parsers and generated
parsers share: limits, position units, syntax errors, edits and statistics.

### Lines and Columns

Lines and columns in syntax errors are 1-based. A new line starts after each
line feed (U+000A); a carriage return does not start a line. The column is
counted in the position unit. (This differs from grammar source files, where a
carriage return can end a line; see
[Line terminators](../language/lexical.md#line-terminators).)

## Whole Input

Whole-input entry points such as `Parser.Parse` succeed only if the start rule
succeeds **and** consumes the entire input. Parsing evaluates the start rule at
position 0. If the rule fails, the parse fails with a
[syntax error](#syntax-errors). If the rule succeeds without reaching the end of
the input, `end of input` is recorded as expected at the position where it
stopped, and the parse fails with a syntax error. The error is reported at the
farthest position that parsing reached, which can be beyond where the start
rule stopped.

```sxir
rule main = "a" ("b" "c")?
```

For the input `abd` a whole-input parse fails at `1:3` expecting `"c"`; for
the input `ad` it fails at `1:2` expecting `"b"` or the end of input.
`Parser.ParsePrefix(name, input, ...)` instead evaluates the named rule at
position 0 without an implicit end-of-input check. A successful prefix returns
both the rule value and the consumed cursor in the selected position unit and
original input bytes; an unconsumed suffix is allowed. An explicit
[anchor](../language/parser-expressions.md#anchors) `$$` inside that rule still requires the
actual end of the supplied input. The API does not change the parser's
configured start rule or shift positions to an enclosing document.

## Reader Input

A whole-input parse and a recognition may read their input from a reader
instead of a string. The reference Go API has `ParseReader(r io.Reader, ...)`
and `RecognizeReader`, which read `r` until it ends, and `ParseReaderAt(r
io.ReaderAt, size, ...)` and `RecognizeReaderAt`, which read the first `size`
bytes of `r`; generated Go has the same entry points, and `ParseValueReader` and
`ParseValueReaderAt` beside `ParseValue` ([Generated
Parsers](generated-parsers.md#reader-input)). The parse reads the input as its
evaluation demands it, and never more than the decision needs: a parse that
fails or succeeds before the end of the input need not read the rest.

A source with a size must yield the same bytes at an offset each time it is read
there, for the whole parse: the parse may read an offset more than once, and the
[recovery pass](#strict-first-recovery) reads the source again. Let `s` be the
input that the reader yields. Under that contract a reader parse returns what the
parse of `s` as a string returns: outcome, values, ranges, texts, syntax errors
with their lines, columns and expectations, compute units and limit decisions,
on every backend and in both position units, whatever the sizes of the reads
that the reader returns. Two limits depend on the length of `s`, which a reader
of chunks knows only at its end ([Default Limits](#default-limits)):

- A source with a size (`ParseReaderAt`) knows the length up front. It checks
  `Input` before any parsing work on its length, in `CodePoints` by counting
  its code points over the source when its size in bytes passes the limit, and
  takes the default `Compute` of its length, counted the same way. Both
  decide as for `s` as a string.
- A reader of chunks (`ParseReader`) takes the rules of a stream: `Input` fails
  the parse when it demands a unit beyond the limit and the reader has one, and
  the default `Compute` is that of the furthest position it has demanded, both
  by the demands of
  [Checks and Interruptions](#checks-and-interruptions). A
  parse that completes within these limits returns what the string parse
  returns; the two can differ only in which limit decides: a string that
  passes `Input` fails before it is parsed, where a reader parse that fails
  first, or succeeds by a prefix that the limit admits, is not interrupted by it,
  and an early part of the input that costs more than the default of its
  length fails the reader parse where the default of the whole string admits
  it.

A read error other than the end of the input ends the parse with that error when
the parse demands the position after the input that the reader yielded before
it, a demand as [Checks and Interruptions](#checks-and-interruptions) defines
it. A parser that reads ahead and meets the error before that demand holds it
and reports it only at the demand, so the error ends the parse at the same point
on every backend, and a parse that ends before the demand does not report it. A
panic of the reader is held and raised at that demand in the same way, with the
value that the reader raised. A check comes before that demand ([Checks and
Interruptions](#checks-and-interruptions), check 6). A source with a size that
ends before `size` bytes fails with an error that wraps `io.ErrUnexpectedEOF`,
and a negative size is an error. These rules hold for the reads of each pass: a
read error or a short read while the recovery pass reads the source again ends
the parse in the recovery pass with that error, not with the syntax error of the
strict pass.

A reader parse, with a size or of chunks, may drop the input that it has read
below a **commit point**: a position before which no evaluation of the parse
reads the input again, which the compiler finds in the grammar and marks in the
[bytecode](../bytecode/README.md#flow-bodies) under the [optimization
setting](optimization-settings.md) `reader-commits`. The parse then holds a
window of its input from the unit before its latest commit point, with what the
anchors of the evaluations that may still reset below it keep.

A **committed path** leads from the body of a rule to a commit site or to a call
that can reach one, and a **committed frame** is the frame of a call from which
the parse can still commit ([Commit Points](../flow-ir/lowering.md#commit-points)).
An **anchor** is recorded at the start of each expression on a committed path and
at the start of each committed frame. It is held until the expression matches,
until an expression around it that goes on after a failure (an optional, a
repetition or a choice) releases it, or until the call of its frame returns
([`flow.anchor`, `flow.unanchor`](../flow-ir/operations.md)). While an anchor is
held, it keeps its position with its line and column, and the memo entries and
first-call sets at that position, those stored there after the window passed it
included; the anchor of a choice also keeps the input that its later alternatives
read.

After a commit point, the parse may therefore drop the input before the unit
before it, and the memo entries, first-call sets, scan records and skip slots
below it, except what the anchors keep. A commit of a reader parse with
[`#missing` insertion](../language/pragmas.md#missing) keeps the count of
attempted insertions and the insertions on the path at or after the commit point,
and drops those before it, as a
[stream commit](streaming.md#missing-tokens) does. Backtracking below a commit
point never brings a dropped insertion back. Only the record by which a site
inserts at most once for an activation at a position is dropped: the inserted
values and the recovered errors stay in the result.

The parse keeps the position of the farthest failure, and of each one that an
open expectation record set aside, with its line and column when the window passes
it. A failure can become the farthest at a position that the window has passed, as
when a later alternative of a choice fails at the start of the choice; it then
takes the line and column of the anchor there, and keeps them when the anchor is
released. The parse converts an offset to a
position in the position unit, and to a line and a column, only while it holds
the input from the base of the window to that offset, or for a position that an
anchor or a farthest failure keeps with its conversion. So a value is converted
when it is built: its range and, for a string node, its text, which the parse
copies. A syntax error has its position, line and column converted when it is
made. Commit points
change only the memory that the parse holds: its outcome, values, ranges, texts,
errors, compute units and the decisions of the other limits are those of the
reader parse that keeps all the input it has read, and the [memory
limit](#memory-limit) counts the input that the parse holds, so that it may
admit a parse that the reader parse which keeps its input exceeds. Dropped input
is visible only to observation: a trace source
([Observability](observability.md)) answers the text of a range that starts
below the window as empty, and its lines and columns stay exact, since an
observed reader parse keeps the line starts of the input it drops. A module that
reads, resets to, memoizes at or takes the text of a position below the window,
other than what the anchors keep, which a module that the compiler wrote never
does, ends the parse with the error of invalid bytecode. A parse that drops
nothing keeps all the input that it has read until it ends.

The [recovery pass](#strict-first-recovery) reads the input again, from its
beginning or from the last commit point of a
[`#stream`](streaming.md#recovery-in-a-stream) start rule. A reader parse with
recovery enabled therefore keeps, until its strict pass ends, what the recovery
pass needs from that point: its commit sites are no points to resume from. It
keeps the strict memo entries of
[adoptable rules](#pass-independent-rules) there, and, when its source has
no size, the input. A source with a size (`ParseReaderAt`) keeps no input, since
the recovery pass reads it again from the source.

A finite `Memory` is a hard bound, and what is kept only for a possible recovery
pass counts against it. The kept entries are a cache: under `Memory` the parse
releases them before the retained input, and recovery stays on without them.
When the count is still above `Memory`, the parse releases the input, together with the
checkpoint of a `#stream` start rule, as the [Memory Limit](#memory-limit) states, and
goes on [strict-only](#strict-only-parses), dropping input and entries by the window
above. A success is not affected. A syntax failure then returns a `LimitError`
of kind `LimitMemory` whose `Pass` is recovery, since the recovery pass cannot
run, and not the syntax error of the strict pass. A source with a size keeps no
input, so only the release of the checkpoint of a
[`#stream`](streaming.md#recovery-in-a-stream) start rule brings it to this
stop. So the strict pass stops for memory only where the parse with recovery off
does. A reader parse without recovery enabled keeps the window above.

## Results

A parse has one of the following outcomes.

| Outcome | What the parse returns |
|:--|:--|
| Success | The value of the start rule, which is a [node](#nodes) or `nil` |
| Success with recovered errors | The value, together with the diagnostics of the [recovery pass](#recovery-pass): the [syntax error](#syntax-errors) of the strict pass and then those that the recovery pass recovered from |
| Syntax error | No value; the [syntax error](#syntax-errors) of the [strict pass](#strict-first-recovery) |
| Run-time error | No value; the error of an [action](../language/actions.md#types-and-errors) or a [limit](#limits) that was exceeded. It aborts the whole parse |

The value of the start rule is nil if the rule's value is an optional that did not
match. For example, `rule main = "a"?` on empty input succeeds with `nil`. A rule
whose expression has no valued element, such as `rule main = -"a"`, has the unit
`()` as its value.

### Nodes

The value of a rule without an action is a node. The properties of a node, the
Go type `value.Node`, traversal, and the text and JSON renderings are defined in
[Nodes and Values](nodes.md).

## Strict-First Recovery

**Recovery** is the insertion of [`#missing`](../language/pragmas.md#missing)
tokens and the [`#recover`](../language/pragmas.md#recover) of a failed
expression. It acts only on inputs that the [strict pass](#strict-pass)
rejects: an input that parses with both off parses with recovery on to the same
value, with no diagnostics, no insertions and the same [compute
units](#compute-units). An input that the strict pass rejects never gets a
result without a diagnostic.

A parse with recovery enabled runs the **strict pass**, the parse with recovery
off, and runs the **recovery pass**, the parse with recovery on, only when the
strict pass fails with a syntax error.

### Recovery Enabled

The **recovery analysis** is the
[analysis](../language/parser-expressions.md#left-recursion) of the grammar with
its skip expressions, the calls in them included. A `#recover` is **fallible**
unless the recovery analysis proves that the expression that it annotates, its
body, always succeeds. The recovery analysis is that of the parse's insertion
mode, so a `#recover` can be fallible with insertion and not without it. A `#recover` that is not fallible never evaluates its skip,
so both passes evaluate it alike, and neither analysis counts the calls of its
skip as left calls, nor takes its nullability from the skip.

A rule **reaches** what its body holds and what the rules that it calls hold,
transitively, the calls of skips included. A parse from a rule, the start rule or
the rule of a prefix parse, has **recovery enabled** when it is not
[strict-only](#strict-only-parses) and the rule reaches a fallible `#recover`,
or reaches a `#missing` literal and the options give a positive
`WithMissingTokens` limit. A parse without recovery enabled is its own strict
pass and has no recovery pass.

### Strict Pass

The strict pass evaluates the grammar with every `#recover` in place and inert,
with insertion off.

- Its nullability, left calls, cycles, leaders and value-free twins are those of
  the **strict analysis**: the analysis of the grammar without the skip expressions
  and without insertion
  ([Left Recursion](../language/parser-expressions.md#left-recursion)). A call in
  a skip is no left call in it.
- Its memoization is decided on the grammar with recovery, the call sites in
  skips counting ([Memoization](#memoization)), and it memoizes at least every
  rule that the recovery pass memoizes. So a rule that one body and one skip call
  is memoized in the strict pass too.
- A `#recover` is **inert**. It keeps its place, so the value of its expression is
  one element of the sequence around it, as with recovery. When the expression
  matches, the `#recover` has the outcome and counts the units of one that does
  not recover. When the expression fails, the `#recover` fails with its outcome:
  it evaluates no skip, records no error and builds no error value, and it counts
  the units of its expression and no unit of its own.
- No literal inserts and no insertion is attempted.

Every other option applies unchanged: the start rule, the position unit, the
recording of expectations, the nesting, memory and input limits, the context and
the compute limit. The end of the strict pass is a
[check](#checks-and-interruptions) of the compute limit, as the end of a parse is.

| Strict pass | Parse |
|:--|:--|
| Success | Its outcome: the value or `PrefixResult`, no `SyntaxErrors` and its compute units. No recovery pass runs |
| Syntax failure | It builds its syntax error and counts it, as a failed parse does. With recovery enabled the recovery pass runs; otherwise the parse fails with that error |
| Fatal stop: a compute, memory, input or nesting limit, a cancellation, an error of the reader, or a run-time error of an action or a predicate | The parse ends with that error. No recovery pass runs |

### Recovery Pass

The recovery pass evaluates the grammar with the analysis with recovery, with
insertion when the parse inserts, and every `#recover` active. It starts with a
memo of its own, fresh records of runs and skips, the whole missing-token limit,
no insertions and no recovered errors. The compute counter continues from the
strict pass. It starts at the beginning of the input, except where a
[`#stream`](streaming.md#recovery-in-a-stream) repetition of the start rule lets
it resume after elements that the strict pass matched.

The diagnostics of a successful recovery pass begin with the syntax error of the
strict pass, which is never left out. The errors that the recovery pass recovered
follow it in encounter order, without the first of them that equals the strict
error, if there is one; later errors that equal it are kept. Two errors are equal
here when they have the same position and the same
[`Messages`](#syntax-errors), and, when neither has a message, the same whole
list of expected items. When they have messages, nothing but the position and the
messages is compared. The error that is dropped so is no
diagnostic: it is not listed, a [diagnostic callback](streaming.md#recovered-errors)
never receives it and a diagnostic limit does not count it. So the list is never empty, also when every
recovery of the pass was made inside a lookahead or the `skip` of an Operators
Rule, which keeps no error.

| Recovery pass | Parse |
|:--|:--|
| Success | Its value, with those diagnostics as `SyntaxErrors` |
| Syntax failure | The syntax error of the strict pass. The recovery pass builds no final error of its own and counts none |
| The missing-token limit is exhausted | The syntax error of the strict pass |
| Another fatal stop: a compute, memory, input or nesting limit, a cancellation, an error of the reader, or a run-time error of an action or a predicate | That error |

Where this specification states something of a parse with missing-token
insertion, it holds of a recovery pass that inserts, and what it states of a
parse without insertion holds of the strict pass and of a recovery pass that does
not insert. What `#recover` does when its expression fails happens only in a
recovery pass.

Recognition, typed parses and prefix parses run both passes in their own mode,
with the same diagnostics. The typed values that a parse builds in a strict pass
that fails are dropped, except those of the elements that a
[`#stream`](streaming.md#recovery-in-a-stream) resume keeps.
[Observation](observability.md) names the pass of each event.

### Pass-Independent Rules

Pass independence is decided per insertion mode. A rule is **pass-independent**
in a parse when no [fallible](#recovery-enabled) `#recover` is reachable from it
through calls, the calls of skips included, and, when the parse inserts, no
`#missing` literal is. So a rule that reaches `#missing` is pass-independent in a
parse without insertion. Both passes evaluate a pass-independent rule alike.

A recovery pass takes results from the strict memo. It takes them as follows, and
only entries that are not kept for a context of open growths. The result of the
parse does not depend on what it takes, but its [compute units](#compute-units)
do, so what it takes is the same on every backend.

**Whole-input parses and streams.** In a whole-input parse, typed parses,
recognition, prefix parsing and reader input included, and in a stream, the
recovery pass **adopts** entries of adoptable rules. A rule is **adoptable** in a
recovery pass when:

- it is pass-independent, the strict analysis has the same rule (a value-free
  twin counts as a rule of its own), and the recovery pass memoizes it;
- it is **quiet** in the recovery pass: its body, and the bodies that it reaches
  through calls of rules that the pass does not memoize, contain no call of a
  rule that the pass memoizes and, when the pass does not insert, no repetition;
- when the analysis with recovery finds a left-recursion cycle anywhere in the
  grammar, also among rules that the start rule does not reach, it is also quiet in the
  strict pass, whose memoized rules count there, and contains no repetition in that
  sense.

Every expression of a body counts, those in lookaheads and in the skips of
`#recover`s included, also where the pass never evaluates the skip. A call of a
value-free twin counts as a call of its rule. A repetition is `*`, `+` or `#repeat`,
whatever its bounds; an option is none.

- **Adoption.** Let a call of an adoptable rule be one that the recovery pass
  would evaluate and store: the lookup of the recovery memo finds no entry of the
  call's key, not even one that does not answer the call, and the call is not
  deferred (below). When the strict memo has an entry of the key that answers the
  call, the pass does not evaluate the call. It stores in the recovery memo the
  entry that the evaluation would store, with the result of the strict entry and
  the lookahead state of the call, and returns that result.
- **Deferred calls.** In an ordinary parse the first evaluation of a rule at a
  position may leave no result ([Evaluations of Rules](#evaluations-of-rules)).
  The recovery pass counts its calls and decides which evaluations store as if it
  read no strict entry. When it would evaluate a call of an adoptable rule and
  store nothing, and the strict memo has an entry of the key that answers the
  call, it returns the result of that entry and stores nothing, provided that
  the analysis with recovery finds no left-recursion cycle anywhere in the grammar, or
  that the call returns no value: a call of a value-free twin, or, in a
  recognition, of a rule that builds no value there. Otherwise it evaluates the
  call.
- A call that is neither is evaluated or answered from the recovery memo as in a
  pass that reads no strict entry.

Such a call counts the units of a call that the memo answers. So, by the
[adoption theorem](../proofs/strict-first.md#theorem-11-adoption), a recovery pass
counts the units of the same pass that reads no strict entry, less those of the
evaluations that the strict memo replaces, and it leaves the same memo, the same
counts of calls and the same records of its repetitions, unless a limit, a
cancellation or an error of the reader ends one of the two, or entries are
released under `Memory`. A stream adopts only entries that start at or after its
last [commit point](streaming.md#recovery-in-a-stream). An adopted entry makes no
[demand](#checks-and-interruptions) of its own: the strict pass has demanded every
position that it examined.

**Documents.** In a [Document](documents.md#recovery) parse the recovery pass
answers the calls of every pass-independent rule from the strict memo, after its
own memo, and stores nothing for them. It is not compared with a pass that reads
no strict entry.

In every parse the recovery pass stores the results that it computes in its own
memo, those of pass-independent rules included, and none in the strict memo. Its
reads change no strict entry that a lookup finds: a read does not count as finding the
entry, and applies no edit to it in place. Outside a Document, a read finds the
entry of the key however many entries the position has. The bound on the entries
that a read compares is that of a [Document](documents.md#recovery) alone.

A whole-input parse releases the other storage of its strict pass before the
recovery pass starts, the entries of rules that are not adoptable included.

### Strict-Only Parses

A **strict-only** parse is the strict pass alone, with no recovery pass. It is
selected with `runtime.WithoutRecovery()` in the Go API,
`withoutRecovery: true` in the [parse options of a generated TypeScript
parser](generated-parsers.md#generated-typescript-api), `-no-recovery` on the
command line and `noRecovery` in the playground.

- It turns off `#recover` and insertion. It takes precedence over
  `WithMissingTokens`, in whichever order the options are given: an exception to
  the rule that the last value wins. A positive missing-token limit has no
  effect; a negative one is still a configuration error, since options are
  validated as they resolve.
- Its outcome is the strict pass's: the value and units on success, and the
  strict pass's syntax error and units, with no recovered errors, on a syntax
  failure.
- It applies to every parse mode. A [stream](streaming.md#recovery-in-a-stream)
  keeps no checkpoint, and a [Document](documents.md#recovery) keeps only its
  strict memo.
- Every parser accepts it, and every generated Go parser exports
  `WithoutRecovery`. On a grammar with neither `#recover` nor `#missing` it
  changes nothing.

## Prefix Parsing

`Parser.ParsePrefix(name, input, opts...)` selects the rule `name` for one call
and returns its successful endpoint without requiring the rule to consume the
whole input. It does not change the start rule that the parser was configured
with. The rule MUST be defined; an undefined name is an error. The input is
decoded as for a whole-input parse.

The result is a `PrefixResult`:

| Field | Meaning |
|:--|:--|
| `Node` | The value of the selected rule, as for a whole-input parse (a node, a value node or `nil`) |
| `Consumed` | The successful cursor in the parser's position unit (code points by default) |
| `ConsumedBytes` | The endpoint in bytes of the original UTF-8 input |

Each malformed UTF-8 byte counts as one replacement code point in `Consumed`,
while `ConsumedBytes` still refers to the original bytes. Positions inside `Node`
are local to `input`; a caller that passes a slice of a larger source adds the
slice's starting byte offset to `ConsumedBytes` to find the endpoint in the
source. Both consumption fields come from the parser's cursor and are
independent of the span of `Node`: a rule whose action returns a smaller node, or
`nil`, still reports everything it consumed. With the `Bytes` unit, node spans and
both consumption fields are in bytes. A node span in code points is converted to
bytes before a base offset is added. A zero-width success returns zero
consumption, and a nil `Node` does not imply failure. Only the runtime `Parser`
provides `ParsePrefix`; generated parsers do not.

Outcomes:

| Outcome | Result |
|:--|:--|
| The rule matches | The `PrefixResult` and a nil error |
| The strict pass fails and the recovery pass matches | The `PrefixResult` and `SyntaxErrors`, as a whole-input parse returns a node with recovered errors |
| Syntax failure of the strict pass without recovery enabled or of both passes, an exhausted missing-token limit, or another fatal error | The zero `PrefixResult` and the error, which for a syntax failure is the strict pass's. No speculative endpoint is exposed |

Both passes of a prefix parse are prefix parses, the evaluation without the
end-of-input check, so a fragment that matches without recovery is returned
unchanged.

A zero result alone cannot distinguish failure from a successful zero-width rule
that returns nil; the error does.

`ParsePrefix` accepts position units, backends, recognition, tracing, nesting
limits, context and compute limits, and missing-token insertion. Stream diagnostic
options are rejected, as for `Parse`. Options resolve in order.

With a positive `WithMissingTokens` limit, the recovery pass of a prefix parse
inserts missing tokens by the rules of a whole-input parse
([`#missing`](../language/pragmas.md#missing)): it is the evaluation of the rule
that a whole-input parse makes, without the implicit end-of-input check. The
limit is one budget for the call. An insertion consumes no input, so `Consumed`
is the cursor after the rule, insertions included or not; each insertion is a
recovered error of the `SyntaxErrors` the call returns, in encounter order. The
compute units are those of the same evaluation in a whole-input parse, which
counts nothing for its end-of-input check. A rule that ends in an insertable
literal therefore inserts it where the input does not continue with it and the
strict pass fails, also at the end of a fragment: `rule stmt = name ";" #missing`
parses `ab` as a prefix of two characters with an inserted `;`, where strict
prefix matching fails. A
zero or omitted limit keeps strict prefix matching for every grammar, including
one that contains `#missing`. An explicit `$$` sees the
actual end of the entire supplied string, so a fragment is confined by slicing
both its beginning and its end. Cuts and left recursion keep their ordinary
meaning. Prefix parsing shares no memo entries with a `Document`, does not
shift positions to absolute coordinates and does not map escaped or noncontiguous
fragments. It can run concurrently on one parser. A compiled grammar supports it
on the bytecode backends in the mode that serves the parse: a value parse in parse
mode, recognition in recognize mode and a traced parse in document mode (see
[Compiled Grammars](compiled-grammars.md#operations-of-a-loaded-parser)).

## Incremental Documents

A `Document` owns mutable text and the reuse state of earlier parses. A parse of
a document that completes returns what a parse of the current text from
scratch with no compute, memory or nesting limit returns. The
document API, versions, snapshots, interruption and change notifications are
defined in [Incremental Documents](documents.md).

## Syntax Errors

A parse that fails returns the syntax error of its
[strict pass](#strict-first-recovery), whether or not recovery is enabled: its
position, its expected items and its `@error` messages, in the recording mode of
the parse. A recovery pass that fails contributes nothing to it, so the expected
items of skip expressions are not part of it. A successful recovery pass returns
it with the errors that it [recovered](#recovery-pass). What follows defines
the syntax error of one pass.

When the input does not match the grammar, the parser reports the **farthest
position** that parsing reached. When the parse [records
expectations](#recording-expectations), the error also lists the items that were
expected at that position: literals, character classes, `any character` (for `.`)
and anchors (`beginning of input`, `end of input`, `beginning of line`,
`end of line`).

```text
1:5: syntax error: expected "(", "-", [0-9]
```

- The position is given as a 1-based line and column. The column is counted in
  the [position unit](#positions) (code points by default).
- The expected items are listed without duplicates: first the names (any item
  whose text starts with neither `"` nor `[`, such as `end of input` or a name
  given by [`@diagnostic`](../language/attributes.md#diagnostic)), then the
  literals (starting with `"`), then the character classes (starting with `[`).
  Within each group they are in the byte order of their text. `Expected` holds
  them all in this order.
- The text of a literal item is the literal as the grammar writes it, so it can be copied
  back into a grammar unchanged. It is enclosed in double quotes. The quote and the backslash
  are written `\"` and `\\`, and line feed, tab and carriage return `\n`, `\t` and `\r`. A
  character that is not a Unicode letter, mark, number, punctuation or symbol, and is not the space
  U+0020, is written `\u{h}`, with its code point in lowercase hexadecimal digits and no
  leading zeros; this covers the other control characters, `\0` as `\u{0}`, separators, format and
  unassigned characters. Every other character, ASCII or not, stands for itself. A
  case-insensitive literal keeps its suffix `i` directly after the closing quote
  (`"select"i`). For example, the literal `"\u{1F600}\0"i` is shown as `"😀\u{0}"i`.
- The message lists at most the first ten items. A longer list is cut after the
  tenth and ends with `, ... and N more`, where `N` is the number of items left
  out:

  ```text
  1:1: syntax error: expected end of input, "(", "-", "[", "false", "null", "true", "{", [ \t\r\n], [0-9], ... and 2 more
  ```
- Failures inside [lookahead](../language/parser-expressions.md#lookahead) and inside the
  [`skip` of an Operators Rule](../language/operators-rule.md#skip) are not included: an
  evaluation there records neither expected items nor a farthest failure, so it moves neither
  the farthest position nor the items expected there. A predicate and bottom (`_|_`) that fail
  contribute no expected items and record no farthest failure, whether or not the parse records
  expectations, so they do not move the farthest position, unless an `@error` label around them
  records its message ([Attributes](../language/attributes.md#error)): `"ab" { false }` on `abcd`
  fails at `1:1`, where nothing was expected, not at `1:3`, and `"ab" ({ false } @error("m"))`
  fails at `1:3`, with the message `m` when the parse records expectations.
- If the start rule matches but input remains, `end of input` is expected at the
  position where the start rule stopped (see [Whole input](#whole-input)).
- If nothing was expected at the farthest position, or the parse does not record
  expectations, the message is just `syntax error`.
- A [`@error`](../language/attributes.md#error) attribute replaces the expected items inside
  an expression with a message. If a message applies at the farthest position,
  the message is reported instead of the expected items. When several apply, they
  are listed in the order in which the parse first records them at the farthest
  position, without duplicates. Messages are reported only
  when expectations are recorded.

### Recording Expectations

Recording what each failed terminal expected costs time and code on every
alternative, and most parses never show the list. A parse therefore records
expectations only on request. Without it:

- A syntax error has the same position, line and column, and the parse succeeds
  or fails exactly when it does with recording. The farthest position is
  tracked either way.
- `Expected` is empty, `Messages` is empty and the message is `syntax error`.
  The messages of [`@error`](../language/attributes.md#error) and the names of
  [`@diagnostic`](../language/attributes.md#diagnostic) take part in recording,
  so a grammar that uses them reports them only when expectations are recorded.
- Errors that [`#recover`](../language/pragmas.md#recover) and `#missing` return
  as values have the same positions and spans, and the message `syntax error`.
- Trees, spans and values are identical.

Recording is requested as follows.

| Parse | Request |
|:--|:--|
| `Parser.Parse`, `ParseStream`, `ParsePrefix`, `Document` | The option `runtime.WithExpectations()`. A `Document` fixes the mode when it is created; a later parse that asks for the other mode is an error |
| Generated Go and TypeScript parsers | Generate with the option `Expectations` (`-expectations` in `sxir gen`), which gives the parser its table of expectations and a parse option `WithExpectations` (Go) or `expectations` (TypeScript). A parse records them only when it passes the option; a generated parser without the generation option has no table and no such option, and a parse of it that passes the runtime's `WithExpectations` or `expectations: true` returns an error |
| `sxir parse`, `sxir trace`, `sxir explain`, `sxir profile`, `sxir test`, `sxir editfuzz` and the playground | Always on |

### Errors in Go and on the Command Line

In the Go API, a failed parse returns a `*value.SyntaxError` with the fields `Pos`
(the position in the position unit), `Line`, `Col`, `Expected` (every expected
item, in the order above) and `Messages` (the messages of `@error` attributes, in the
order of [Syntax Errors](#syntax-errors)), both empty unless
expectations are recorded, and the methods
`Error()`, which returns the text above with its position, and `Message()`, which
returns it without the position. A parse that recovered errors returns the node and
an error of type `value.SyntaxErrors`, a list of `*SyntaxError`; `errors.As` tells it
apart from a fatal `*SyntaxError`, and the node is valid. The list holds only the
recoveries that the result keeps: one that backtracking undoes, or that is
inside a [lookahead](../language/parser-expressions.md#lookahead) or the
[`skip` of an Operators Rule](../language/operators-rule.md#skip), is not in it. The command `sxir parse`
prints the tree and then each error on its own line, and exits with status 1 in
both cases. Run-time errors of actions, nesting-limit errors and interruptions are
other error values, not `SyntaxError`.

## Memoization

An implementation memoizes the result of a rule at a position, so that the
rule's body is evaluated there a bounded number of times (packrat parsing): at
most three times for each binding level and combination of the values of the
variables that the rule reads, since a first evaluation at a position may leave
no result in the memo. [Evaluations of Rules](#evaluations-of-rules) lists the
exceptions. A rule that calls no rule, or that is called from at most one place
in the grammar, the call sites in `#recover` skips counting, is not memoized in
an ordinary parse, apart from the exceptions listed there. Both
[passes](#strict-first-recovery) count the places so.
Memoization has the following observable consequences, and no others.

- **It never changes the result of a parse.** The value, the recovered errors
  and the syntax error are the same with and without memoization. Memoization
  changes only the cost. Whether two calls of a rule at one position return one
  node is not observable, because `==` and `!=` do not compare nodes (see
  [Operators](../language/actions.md#operators-and-functions)).
- **Rules that read variables are memoized per combination of values.** The
  result of a rule that reads [variables](../language/predicates.md#variables) directly or
  through the rules it calls depends on their values when it is called, so a
  memoized result is reused only if the variables have the same values; see
  [Predicates and Variables](../language/predicates.md#interaction-with-memoization).
  Finding a memoized result costs in proportion to the size of the key (the
  number of variables and the length of their string values), not to the
  number of combinations of values that the position holds. In a parse of a
  [Document](documents.md#reuse), a lookup also counts the edits it applies to the
  entry it finds.
- **Actions run when a rule is evaluated.** An action is evaluated every time
  the body of its rule is evaluated and matches, even if the enclosing
  alternative later fails, and also inside a lookahead, under `#atomic` and under `-`.
  An action has no effect other than its value and its [run-time
  errors](../language/actions.md#types-and-errors), so how many times it runs is not
  observable, but whether it runs is: an error in an action aborts the parse
  even in a branch that is abandoned.
- **Left recursion** is evaluated by growing a seed, which relies on the memo
  (see [Left recursion](../language/parser-expressions.md#left-recursion)).
  While a rule grows at a position, every call of it there reads the growing
  result, whatever the values of the variables it reads.
- **The nesting limit can depend on it.** A call that is answered from the memo
  does not nest, so whether a parse that comes close to the [nesting
  limit](#limits) succeeds can depend on memoization.
- **Traces and evaluation counts can differ between backends.** Which calls a
  parse evaluates and which it answers from the memo is part of the cost. The
  rules above leave implementations a choice of the alternatives that they
  skip without evaluating them ([Evaluations of Rules](#evaluations-of-rules)),
  so the calls in a trace and the evaluations that a profile counts can differ
  between the engine and generated parsers. The value, the positions, the
  recovered errors, the syntax error and the [compute units](#compute-units)
  do not, and neither does what the memo holds, so the outcome of the
  [nesting limit](#limits) does not differ either.

## Time and Memory

The cost of a parse depends on the grammar as well as on the length n of the
input. Memoization bounds how often a rule body is evaluated at a position, but
some expressions have a cost that the memo does not share. This section defines how
that cost is measured, what holds for every grammar, and the classes of growth
that a grammar can have.

### Cost

The **cost** of a parse is the sum of the following:

- the calls of rules and the rule bodies that are evaluated, counting each
  step of a growing left-recursive rule, and for each call of a memoized rule
  the size of its memo key;
- the input that terminals, repetitions of character classes and lookaheads
  examine, counted again each time it is examined;
- the iterations of repetitions and the operators that an Operators Rule
  applies;
- the size of the values that actions and predicates build, the strings
  whose length `len` measures, the operands of comparisons of two strings, as
  far as the length of the shorter one, the elements that `map`, `filter`,
  `foldl` and `foldr` visit, and the elements that casts examine;
- the elements that a walk of a [run site](#run-sites) copies from the record
  it takes behind its own values (its suffix copies).

The cost of a parse that runs both passes of [strict-first
recovery](#strict-first-recovery) is the sum of their costs.

A **text value**, the result of `text` of a node, denotes a range of the
input. In a parse of a whole input, in bytes or in code points and whether or
not the input is valid UTF-8, and in a parse of a [Document](documents.md),
`text` costs a constant, whatever the length of the range: it is not a value
that the action builds in proportion to its size. Materializing a text value
as a string of the host language is not part of the cost of the parse, so a
backend can return a view of the input or a string that it builds when the
caller reads it. To make texts constant, a backend can do work in a parse
that adds up to at most a constant times the length of the input, such as
decoding an input that is not valid UTF-8 when the first text is taken, or
copying the texts that cross the pieces of an edited Document until it joins
the pieces; a parse that takes no such text does not do that work. A [stream](streaming.md) discards input, so in a
stream `text` costs the length of its result. Comparing two strings examines
no more than the shorter one, so it costs at most the length of the shorter
operand, plus a constant; its [compute units](#compute-units) are exactly the
length in bytes of the shorter operand.

Outside a [Document](documents.md), and apart from the exceptions below, time is
proportional to cost, including the time to list the recovered errors of a
result: a result reports at most a constant times the input that its parse
matched, and a parse outside a Document examines that input at a cost that is
counted ([linear cost proof](../proofs/linear-cost.md#lemma-16-errors-of-an-outcome)).
The memory that a parse allocates is at most proportional to its cost plus the
input, because each memo entry, node and value is built by cost that is counted,
and the list of recovered errors is at most a constant times the input. The
same holds of each evaluation: the memo entries, nodes and values that an
evaluation and the evaluations inside it build are at most proportional to the
cost of that evaluation, since each is built by a step of it that is counted.
A recovery pass with missing-token insertion is an exception to both, as below: the
specification gives no bound of the number of its errors by the input or the
cost.
The [compute limit](#cancellation-and-compute-limits) caps the [compute
units](#compute-units) of a parse, which count its logical events: a fixed
set of events that bound the cost.

### Compute Units

A parser with limit controls counts **compute units** at the **logical
events** below: the events that the language defines and that an input can
multiply. The **total** of a parse is the sum of its events when it runs to
its end with no limit. For one grammar, its options and one input, the total
is the same on every backend and at every optimization setting, and the
options that observe a parse ([tracing, profiles and trace
selection](observability.md)), the recording of expectations and the
conversion of the result to typed values do not change it. A parser generated
without limit controls counts no units.

The total of a parse with [recovery enabled](#strict-first-recovery) is the total
of its strict pass, and, when that fails, the total of the strict pass plus the
total of the recovery pass. Each pass counts the events that it performs, the
syntax error of a failed strict pass included; a recovery pass that fails builds
and counts no final error, and it counts a memo answer for each call whose result
it takes from the [strict memo](#pass-independent-rules). An input that the strict pass
accepts therefore counts what a [strict-only](#strict-only-parses) parse counts. An
explicit `Compute` limit covers the sum: the parse stops when the total of its passes
exceeds it, in either pass. The default limit covers each pass on its own
([Default Limits](#default-limits)).

| Event | Units |
|:--|:--|
| A call of a rule: every call, one that the memo or a growing seed answers included, a call of a value-free twin, the entry of the parse into its start rule and each step of a growing left-recursive rule that evaluates the rule's body | 1 |
| The key of a call of a rule that an ordinary parse memoizes ([Evaluations of Rules](#evaluations-of-rules)), whether or not the call looks it up, and the key of a walk of a [run site](#run-sites) keyed by variables | 1 for each variable of the key, and 1 for each byte of the UTF-8 encoding of each string value among them |
| The input that a terminal advances over: a literal, a character class or `.`, inside a lookahead and inside an alternative that later fails too | 1 for each position unit it advances over |
| A value that an action, a predicate or a binding builds | 1 for each element of a list or a tuple and each byte of a string that it builds |
| A comparison of two strings by an action, a predicate or a binding | The length in bytes of the shorter operand |
| `len` of a string, in either position unit | The length in bytes of the string |
| A built-in function that visits the elements of a list (`map`, `filter`, `foldl` and `foldr`) | 1 for each element it visits |
| A [cast](../language/actions.md#casts) that examines the elements of a list or a tuple | 1 for each element it examines, those of the lists and tuples inside the value included |
| A suffix copy of a [run site](#run-sites) | 1 for each element it copies |
| A syntax error built: by a recovery, by missing-token insertion, or as the error of a failed parse or pass | 1 |
| An entry of recovered errors taken where a result is stored (below) | 1 |
| An insertion of a missing token copied where a result is stored (a seed of left recursion or an attempt of an Operators Rule), and one recorded again where a result is reused, whether or not it is already on the path | 1 for each |
| The recovered errors of a reused result whose insertions include one already on the path (of the same site, [activation](../language/pragmas.md#missing) and position), which a parse with missing-token insertion therefore records one by one, leaving out the errors of those insertions (below) | 1 for each error of the result, those left out included |
| A text value in a [stream](streaming.md) (`text` of a node) | 1 for each position unit of its result: the text that a string node holds, or for another node the input of its range ([Positions and Text](streaming.md#positions-and-text)) |

A [stream](streaming.md) does not evaluate the action of its start rule at
the rule's top call, nor convert the value to the rule's node type
([Entry Points](streaming.md#entry-points)), so it counts none of the events
of that evaluation; the events of a call of the start rule inside the stream
count as in an ordinary parse.

A cast examines the elements of a list or a tuple in order, up to and including
the first that its Type does not admit, and the elements inside an element when
it examines that element. It examines none where every element is admitted, as
for `[]_`, and none of a tuple with another number of elements than the Type
has. It tries the alternatives of a join in the order written, up to the first
that admits the value, and each examination counts. A unit counts before the
element is examined, so the [compute
limit](#cancellation-and-compute-limits) can stop a cast between two elements.

A terminal that fails advances over nothing and counts nothing, and examining
input without advancing counts nothing. Input that the parse advances over
again after backtracking counts again, each time a terminal advances over it.
A walk of a [skip run](#skip-runs), a [run site](#run-sites) or a [scan
site](#scan-sites) that takes the rest of the walk from a record neither
performs nor counts the iterations and the input that it skips. Likewise, a
repetition of a [Document](documents.md) parse that resumes a recorded run
([Runs](documents.md#reuse-model)) neither performs nor counts the elements
that it reuses. A level of an Operators Rule that takes the settled outcome or
the failure of a right operand that the carry of its evaluation holds
([Expressions That Repeat Cost](#expressions-that-repeat-cost)) neither performs
nor counts the events of the `skip`, the operator parts or the right operand
that it takes. Taking it is not a reuse of a stored result: the insertions
copied into the carried attempt and its entries of recovered errors count once,
where the level that evaluated the operator parts stores the attempt, and
applying the attempt records them as the application of any attempt does. The key of a
walk of a run site is counted once, when the walk starts, if the element of the
site binds no variable of the key, so that the key keeps its values for the
whole walk; otherwise it is counted at each lookup of the walk.

Every other piece of work is at most a constant of the grammar for each event,
so it counts nothing:

- the evaluations of rule bodies, which follow calls and steps of growths;
- the iterations of repetitions: each iteration but the last advances the
  position, by a terminal or a call, or ends the walk by taking a record, and
  the last one happens once each time the repetition is entered;
- the operators of an Operators Rule, tried and applied at most a constant of
  the grammar times for each operand;
- the retries of alternatives, the tests of the next character by which a
  parser skips an alternative, the entries of lookaheads, cuts and `#atomic`
  frames;
- the lookups and records of skip runs, run sites and scan sites, other than
  the key of a walk;
- finding and keeping the results of left-recursion contexts and the steps of
  growths, with their dependencies, taking the steps that a context keeps,
  one at a time or as a run, instead of evaluating the body, and comparing
  growing results, outcomes and examined ranges;
- the values that the parse builds rather than an action: terminals,
  sequences, tuples and lists of the grammar's expressions, the nodes that wrap
  captured values and the values of recovered errors, with their messages;
  gathering the values of a repetition or a sequence, taking them off into
  their list, dropping them and attaching captures as fields;
- the conversion of the result of a parse into the typed values that the
  `ParseValue` or `parseValue` of a generated parser returns;
- growing the storage of a parse;
- recording, merging and keeping expectations;
- the scalar operations of actions (arithmetic, Boolean and member operations
  and literals) and `text` outside a stream, whose result denotes a range of
  the input;
- preparing the input (validating UTF-8, indexing code points, encoding it for
  a TypeScript host), which is linear in the input once and which the
  [`Input` limit](#default-limits) bounds;
- the lines and columns of errors, which the parse does not resolve: they are
  resolved when the caller reads an error, outside the parse;
- observing a parse, and the work of the caller's callbacks;
- reading the input of a stream, delivering its elements and listing the
  errors of the outcome.

Whether a call evaluates its rule or the memo answers it changes the total: an
evaluation counts the events of the body, and a call that the memo answers
counts only the call and its key. The total is therefore that of the
**plain evaluation** of the grammar: the evaluation that
[Evaluations of Rules](#evaluations-of-rules) states exactly, with the store
policy of the memo, the calls of value-free twins, and the records and carries
whose reuse this section states, which every backend follows. It skips no
alternative, and it examines the input only where its terminals, lookaheads,
tests of the end of the input and walks examine it; what a parser skips or
reads besides is not part of it. A parser that skips an alternative or a call
without evaluating it counts the events that the evaluation would have
counted, and leaves the memo as the evaluation would have left it (see the end of
[Evaluations of Rules](#evaluations-of-rules)).

In a parse that recovers errors, a memo entry, a result of a growth or an
attempt of an Operators Rule shares the list of the errors recovered in it, and
a call that reuses the result records that list as one entry. On every
backend, the recovered errors of a parse are a sequence of **entries**, each an
error or a list of entries, and a list never changes once made:

- a recovery records the error that it makes as one entry;
- where a memo entry, a result of a growth or an attempt of an Operators Rule
  is stored, the entries recorded since its evaluation began are taken as its
  list: none give an empty list, one is taken as it is, an error or a list, and
  two or more become a new list that takes their place in the sequence; taking
  them counts one unit for each entry taken;
- a call that reuses such a result records its list as one entry, and an
  empty list not at all, and a growth that ends puts the list of its result in
  place of the entries recorded since it began in the same way; neither
  counts a unit for the list;
- backtracking drops the entries recorded after the point that it returns to,
  a [stream](streaming.md) with a diagnostic limit forgets the entries whose
  errors it has delivered,
  and listing the errors of the outcome counts no unit.

The entries taken add up to at most a constant times the cost
([linear cost proof](../proofs/linear-cost.md#lemma-14-shared-recovered-errors)),
except in a parse with missing-token insertion, which records the errors of
every reused result one by one; the syntax errors that it builds are events,
which bound them.

The [strict pass](#strict-pass) of the first parse of a [Document](documents.md)
counts at most the total of the strict pass of an ordinary parse of its text from
scratch, and can count less: an ordinary parse
may leave the first evaluation of a memoized rule at a position without a result
([Evaluations of Rules](#evaluations-of-rules)) and evaluates the rule again at
the next call there, while a Document stores the result of every evaluation and
also memoizes the transient rules that carry a memo, so it answers such calls
from its memo. A Document parse without recovery enabled is its strict pass. The
[recovery pass](documents.md#recovery) of a Document has no such comparison, in
its first parse or a later one: it can count more than the recovery pass of a parse
from scratch, since an answer from the strict memo leaves neither the entries nor
the records that the evaluation would have left. A later parse counts the events it
performs: a result that it reuses from an earlier parse counts as a call, and its key if
the rule is memoized, and a result that it evaluates again counts its evaluation. What a
later parse reuses is therefore part of its total, and [Documents](documents.md) states
it. A later parse counts the same units on every backend, and so reaches the same
decision of a limit, under the conditions that [Checks and
Interruptions](#checks-and-interruptions) states for a Document: an interruption by a
context or by the memory limit, or a drop of retained caches by the memory limit, can
change what later parses reuse. The work of the Document itself, applying pending edits
to the memo entries a parse finds, moving or copying the values it reuses and working
through what the Document retains from earlier parses, is not an event; [Work of a
Document Parse](documents.md#work-of-a-document-parse) bounds it, and [Bound of a
Document Parse](documents.md#bound-of-a-document-parse) states the bound that the whole
of a Document parse is to meet: the linear bound of a parse from scratch, whatever the
Document retains. The [memory limit](#memory-limit) caps the storage a parse takes into
use in bytes.

### Termination

A parse of a finite input terminates, unless a reader or a callback that the
caller supplies does not return ([Termination proof](../proofs/termination.md)).

- A call of a left-recursive rule at a position where that rule is growing
  reads its current result instead of evaluating its body, whatever the values
  of variables (see [Left Recursion](../language/parser-expressions.md#left-recursion)).
  A growth is kept for each binding level and, for an inserting rule (one that
  holds a `#missing` literal or calls an inserting rule, anywhere in it, a
  lookahead included), at most apart inside and outside lookahead ([Growths of
  Left Recursion](#growths-of-left-recursion)), which is a fixed number of
  growths for a rule at a position. A rule therefore cannot call itself at the
  same position without end.
- A repetition stops at the first iteration that consumes no input, an infix
  operator applied without consuming input ends its Operators Rule expression,
  and a recovery applies only when its skip expression consumes input.
- Actions have no recursion: a lambda is only an argument of a built-in
  function, which visits a list once.

No bound that is a polynomial in n holds for every grammar.

### Evaluations of Rules

In the reference implementation and the generated parsers, a rule body is
evaluated at most three times at a position for each binding level and each
combination of the values of the variables that the rule reads, with the
exceptions below. A first evaluation may leave no result in the memo, except a
growth of a leader, which stores its result as a later one does. A result
computed inside a lookahead or the `skip` of an Operators Rule answers only the
calls inside them, and a result computed outside them answers every call,
whether or not it has recovered errors. Whether a call is inside a lookahead or a
`skip` is thus part of the key of a result computed there, and not of one
computed outside them. The memo answers a call from one entry of its key. A store under a
key whose entry the parse can use keeps one entry that answers every call
that the entry or the new result answered: the result computed outside a
lookahead if exactly one of the two was, and the new one otherwise, with the
leaders recorded for both, as the item on contexts below describes. An entry that the
parse cannot use, as one that lags behind too many edits of a
[Document](documents.md), is replaced. So a store never narrows the calls
that the entry of its key answers, and at most one evaluation in each of the
two states, outside every context of growths, stores a result. A rule can have a **value-free twin** when it has no action, is not an
Operators Rule, has no `#stream` in its body and is on no left-recursion cycle;
a parse with missing-token insertion takes the cycles from the analysis with
insertion. The twin matches as the rule does and builds
no value of its own: it builds a value only inside a capture, and every
capture in it builds the value of what it captures, as in the rule. It evaluates the
body of the rule as the rule does: the same expressions at the same positions,
with the same matches and ends, its predicates and bindings reading the same
values, and at each call the rule that the rule calls there or the twin of that
rule.

A call whose value is not used evaluates the twin of the rule it calls, if the
rule has one, and every other call evaluates the rule. Whether the value of a
call is used is decided by the innermost of the following constructs that
contain the call in its rule body:

- A capture uses the value of what it captures, so its calls' values are used,
  except the call of a text capture (below), whose value is not used.
- A discard, a negative lookahead, an `#atomic`, a value-free positive
  lookahead (below), the `skip` of a `#recover`, the `skip` line of an
  Operators Rule and the element of a projected repetition (below) use no
  value, so their calls' values are not.

A call that none of these contains is decided by the body that contains it.
Its value is not used in the body of a rule that has an action, because an
action reads only captures, unless the rule is an Operators Rule or its body
has a `#stream`; in an operand line of an Operators Rule that has an action, for
the same reason; and in the body of a twin. It is used in every other body,
including an operator line of an Operators Rule, whose value holds the operator.

A positive lookahead is **value-free** when it contains no capture outside its
nested repetitions: every capture in its expression, if there is one, stands in
a repetition in that expression, with or without an upper bound. An optional is
no repetition, and a lookahead in the expression is searched like the rest of
it. A capture in a repetition belongs to one iteration
([Capture](../language/parser-expressions.md#capture)), so nothing after the
lookahead can read it. `&((x:"z")* r)` is value-free, and `&(x:"z"? r)` is not:
what contains the second, by the rule above, decides whether its values are
used, and where they are, they are those of its whole expression, not only of
what the capture holds.

A **projected repetition** is a repetition `r` captured as `x:r` in the body
of a rule that has an action and is not an Operators Rule, when all of these
hold:

- The capture `x:r` is reached from the body through sequences, choices,
  optionals, positive lookaheads, captures of expressions other than
  repetitions whose elements contain a capture, expressions with `@`
  attributes or `#` pragmas other than `#stream`, and repetitions whose
  elements contain no capture.
- The element of `r` contains a capture.
- The action reads `$x` only as the first argument of calls
  `map($x, (e) => e.$f)`, with the same `f` in all of them: the second
  argument is a lambda of one parameter whose body is the field `$f` of the
  parameter, and no lambda around the call has a parameter named `x`.
- No predicate of the rule reads `$x`, and the body captures each of the names
  `x` and `f` once.
- The element of `r` is a capture of `f`, or a sequence that has a capture of
  `f` as one of its items, either possibly behind `@error` attributes only.
- The value of what `f` captures is never nil: it is a literal, a class, `.`,
  `_`, an `#atomic`, a sequence or a repetition; a capture, an attribute or a
  choice of such expressions, every alternative of the choice included; or a
  call of a rule whose value is never nil. The value of a rule is never nil
  when its action is a constructor, a list or a tuple, or a capture of the
  body that the body makes as the element above makes `f` and whose value is
  never nil, or when it has no action and the value of its body is never nil;
  an Operators Rule's value is never nil when its action is a constructor, a
  list, a tuple or `$value`, or it has no action, and every operand line and
  every operator line with an action has a value that is never nil in the same
  sense, `$lhs`, `$rhs` and `$op` included. A rule reached again through the
  calls being examined counts as never nil there.

The value of `x` is then the list of the values that `f` takes in the
elements, which is what the calls of `map` return, and the element builds no
value of its own.

A **text capture** is a capture `x:a` of a call of a rule `a`, without a level
restriction, in the body of a rule that has an action, is neither an Operators
Rule nor a left-recursion leader and has no `#recover`, in a grammar without
`#stream`, when all of these hold:

- The capture is reached from the body through sequences, choices, optionals,
  parentheses, positive lookaheads and expressions whose only attributes are
  `@error`, `@diagnostic` and `#ignorecase`.
- The action and the predicates of the rule outside its inline actions read
  `$x` only as the argument of calls `text($x)`, every capture named `x` in the
  rule is a text capture, and the expression around the capture does not use
  its value.
- The rule `a` has a twin, is not memoized in an ordinary parse (the first
  exception below), is not a leader, has no `#missing` in its body or in a rule
  that it reaches, has no declared type or a named type of `node[string]`, and
  its body is a literal, a class, `.`, an `#atomic` without a capture, a choice
  of such expressions, or such an expression with `#ignorecase`.

The value of `a` is then a string node of exactly its match, whose text is
the input of the match's range. The call of a text capture evaluates the twin
of `a` in every parse, and the value of the capture is the value of `a` built
from the match: the string node of the match, of the type of `a`. The twin
makes the same calls, compute units and expectations as `a` would, so only the
memo entries that the call uses differ, as for any call of a twin. Which of the
two a call evaluates depends only on the constructs around the call, on the
action of its rule or of its operand line, and on which of the two the body is
evaluated for, and no optimization setting changes it. A rule and
its value-free twin count as two rules, with memo entries of their own: an entry
of one answers no call of the other. The twin is memoized exactly when its rule
is, as the exceptions below decide for the rule, even where the twin is called
from fewer places. Of the evaluations of a memoized rule at a position outside
every context of growths, only the first may leave no result in the memo,
whatever its binding level, the values of its variables and its lookahead
state, and the same holds of the evaluations of its twin: every later one
stores its result, in the state, inside a lookahead or a `skip` or outside
them, in which it is made. Which first evaluations leave no result is exact
and the same on every backend, because the [compute units](#compute-units) of
a parse depend on which calls the memo answers. In an ordinary parse, neither a
stream nor a parse of a [Document](documents.md), each memoized rule, and its
twin separately,
counts its calls, and among them its repeated calls: those at a position where
it was called before in the parse. A call at a position where the rule was
not called before evaluates the body and leaves no result, until the repeated
calls exceed a sixteenth of the calls, rounded down, the current call
included; from then on every evaluation of the rule stores its result, the
first at a position included. A call that makes the count of calls
2<sup>31</sup> halves both counts, rounding down. A parse that is
[observed](observability.md) is ordinary in this sense when it is neither a
stream nor a parse of a Document, so observing a parse does not change which
results it stores. A stream stores the result of every evaluation. The
result stays in the memo for the rest of the parse, except that a
[stream](streaming.md) drops the results at positions before an element that
it has delivered, where the parse makes no later call.
[Conditions for Linear Cost](#conditions-for-linear-cost) takes this as a
condition of its bound; which results are stored never changes the result of
a parse. A recognition builds values only for the rules that a call
inside a capture that a predicate can read reaches, directly or through other
rules, and builds them there as a parse does, with their twins, even where no
predicate reads the value of such a rule. A predicate can read a capture of its
own [scope](../language/parser-expressions.md#capture) whose name it reads, other
than as the parameter of a lambda, and whose value that name can hold when the
predicate runs: not one in another
alternative of a choice, which backtracking undoes, nor one made after the
predicate, nor one that a later capture of the same name replaces on every way
to the predicate. Every other rule builds no value
there and has no twin, so its calls, whether their value is used or not,
evaluate the rule itself, with one memo entry. The
exceptions are these.

- A rule that calls no rule, itself included, or that is called from at most
  one place in the grammar, its own body included, is not memoized in an
  ordinary parse. It is evaluated as often as its calls are evaluated. A
  [start rule](#start-rule) that its own body calls, directly or through
  rules called from one place, is memoized all the same: a parse can enter
  it without a call, so the place in the grammar is not its only one. A
  leader (see [Conditions for Linear Cost](#conditions-for-linear-cost)) is
  memoized in every case. A call with a level restriction, `level(e, name)`,
  is a call of `e`; the parse of a right operand inside an Operators Rule is
  not a call.
- While rules grow at a position, a call there of a rule of their
  left-recursion cycle, a leader (see
  [Conditions for Linear Cost](#conditions-for-linear-cost)) or another rule,
  is in the context of those growths. Only the growths of the rule's own
  cycle form its context: a call reads no growing result of another cycle.
  A call there of a rule on none of their cycles is in no context of
  growths: the memo answers and stores it as any call outside a growth.
  Its result is the result of evaluating its body with the growing results
  that they have reached. A growth is of a leader at a binding level: a
  leader that grows at a position at two binding levels has two growths
  there, and a call of the leader there reads only the growth at its own
  level. A memo entry records the growths, each a leader and a binding
  level, that formed at its position the context of the call that stored it,
  none for a call outside every context, and a store that keeps one entry for
  two results records the growths of both. The memo stores a result only if
  it read no growing result and observed no lookahead that read one; such a
  result is the one that the call has outside every context, and its
  evaluation makes at its position no call of a leader at the binding level
  of a growth that it records, so it is the result in any context whose
  growths it records. A call in a context reuses a memoized result only if
  the entry records every growth in its context, its leader at its binding
  level. That the entry records the leader at another level does not
  suffice: the evaluation that stored the result may have started its own
  growth of the leader at the level that grows in the context now, where the
  call would read the growing result instead. A call outside every context
  does not look at the growths.
  Otherwise it reuses a result computed in a context of the same growths only
  if every growing result that it read is equal to the one there now and every
  such lookahead has the same outcome. In a parse of a
  [Document](documents.md), whose reuse after an edit depends on them, equal
  growing results and equal outcomes also need equal examined ranges, on
  every backend; every other parse, an observed one included, compares them
  without their ranges, so observing a parse changes neither what it reuses
  nor its compute units. A
  result that read a growing result is kept only until the first growth of
  its context ends, and never enters the memo of a later parse.
  A lookahead counts as observed by its outcome only if nothing else of it
  remains after it: a positive lookahead whose expression makes a capture or
  binds a variable outside the rules that it calls is not observed, and the
  growing results that it read count as read by the result around it. The
  errors recovered inside a lookahead do not remain after it.
- A growing rule evaluates its body once for each step of the growth, and the
  number of steps is at most two more than the length of the input it
  consumes. A leader that grows at a position where another growth of its
  cycle is in progress grows again in each context in which it is called
  there, unless the call reuses a memoized result or a result kept in a
  context of the same growths, as the item above describes. A step of such a growth reuses the step that an earlier growth of the
  leader took from the same growing result under the same condition, and a run
  of steps that read no other growing result is taken at once when every
  lookahead that those steps observed has the same outcome now and that
  outcome read no growing result of the leader itself.

  Until the first growth of a context at a position ends, a call there of a
  memoized rule in that context, and a step of a growth in it, is evaluated
  at most once in each of the two lookahead states for each variant, binding
  level, combination of the values of the variables that the rule reads,
  present set and combination of the growing results that it reads,
  directly or through the lookaheads that it observes and those that they
  observe in turn, and of the outcomes of those lookaheads, apart from the
  first call of the variant at the position, which leaves no result exactly
  where such a call outside every context would: the call marks the position
  as seen for the rule, and counts its calls, before it enters the context. Two growing results
  count as one there only where the parse finds them equal, by the
  comparison of the next paragraph, which is the same on every backend. A kept
  result records at most one growing result for each leader and binding level
  of the cycle and one outcome for each lookahead in the bodies of the rules
  of the cycle, so finding and keeping it costs a constant of the grammar
  besides comparing the values of its variables. A lookup of a call or step
  finds a kept result with the same key and present set when each growing
  result that the result recorded is equal to the one there now and each
  outcome that it recorded is equal to the outcome kept there now for that
  lookahead, which the lookup finds in the same way, by the growing results
  and outcomes that the outcome recorded, each lookahead at most once on the
  way, a repeated one matching nothing; a lookahead with no outcome kept
  there matches no result. A result kept inside a lookahead answers only
  lookups inside one. In a parse with
  missing-token insertion this holds only of rules and leaders that do not
  contain `#missing`, directly or through the rules they call.

  A step of a growth of a leader at a position and binding level that
  succeeds without recovering an error is compared with the result recorded
  there for the leader, the level and the end of the step, if there is one.
  If the two are equal, the result of the step is the recorded result, the
  same growing result; otherwise the result of the step becomes the result
  recorded for its end. A step that fails or recovers an error is equal to no
  other result. Two results with the same end are equal when their values
  are equal and, in a parse of a Document, they have the same examined range;
  the comparison of values decides by visiting pairs of values depth first:

  - two values that are one value, built once and held by both results, are
    equal, and the comparison does not look inside them. In a pass of a
    [Document](documents.md) parse, a stored value read at one distance
    ([Identity](nodes.md#identity)) is one value, whichever memo, entry, record
    or enclosing value it is read from, also on a backend that copies what it
    reads;
  - nil, ints, strings and bools are equal when `==` finds them equal, and a
    box that holds another value is equal only to itself;
  - a node, a list, a tuple or a struct is a composite, and two composites
    are equal when they have the same kind and type (the type and rule of a
    node, a list, a tuple, or the type of a struct), the same range, the same
    string if they are string nodes, the same answers to whether a terminal
    made them and whether their captures are output, the same number of
    elements and the same number of fields, and then their elements are equal in order and their
    fields, in order, have the same names and equal values.

  Each pair of composites that the comparison visits counts toward a cap of
  64 pairs: a comparison that would visit a 65th pair finds the results
  different. The cap is part of the rule, so every backend reuses the same
  results and counts the same [compute units](#compute-units); finding
  results equal counts none. A result that the cap takes as different only
  evaluates again what the parse could have reused. It does not change the
  value, the positions, the errors or termination, because a test that
  claims equality only of equal results is an instance of the memo of the
  [memoization proof](../proofs/memoization.md#setting), and a growth stops
  by its ends, not by the identities of its results. Nor does it change the
  form of the linear bound: the [linear cost
  proof](../proofs/linear-cost.md#lemma-5-growth) bounds the evaluations of
  growths in every parse, whatever it finds equal: a growth that the parse
  takes again in full, because it did not find the growing results equal, is
  bounded as the growths of the lemma's second and third kinds, so the cap
  changes only the constant of the bound.

Every other result of a rule of a left-recursion cycle is memoized like that of
any rule, except that of an inserting leader in a parse with missing-token
insertion, as said below. Calls at a later position finish their own growth,
outside the growth at the earlier position, and are memoized. A growth that
begins from a result that includes the growing result of another growth at its
position is new in each step of that growth, since each step reads another
growing result; when the steps drop its result and it goes on over the input
that later steps cover, it covers that input again in each step. Condition 5 of
[Conditions for Linear Cost](#conditions-for-linear-cost) excludes it.

Each pass of a parse has its own memo, and this section applies to each pass. An
ordinary parse without missing-token insertion therefore memoizes every rule
that it reaches, a rule of a left-recursion cycle outside the contexts of
growths, except the rules that the first exception of this section leaves out,
none of which is a leader: a rule that calls no rule, and a rule called from at
most one place. The one call of a rule of the second kind is in the body of a
memoized rule or of another rule of that kind, and following those calls ends at
a memoized rule or at the start rule where the parse begins: when every rule of
a cycle of calls is called from one place, that place is on the cycle, so a
parse reaches the cycle only by beginning at a start rule on it, and that start
rule is memoized. A parse with missing-token insertion takes its cycles and
leaders from the analysis with insertion
([Left Recursion](../language/parser-expressions.md#left-recursion)), and also
leaves unmemoized every inserting rule other than a leader. An inserting leader
keeps its growths, and the memo answers no call of it: it grows at every call
that its own growing result does not answer, since what an inserting rule
matches depends on the insertions already on the path. The result of such a
call outside every context of growths is stored in the memo as that of any
leader, and the entries of its recovered errors are taken; the result of a call
in a context of growths is stored nowhere, so no entries are taken for that
result. The steps of the growth in such a call take, and count, the entries of
their own results as the steps of any growth do. Such a recovery pass is
outside the classes of [Classification](#classification).

A parser may skip an alternative of a choice by the next character, without
evaluating it, only where the alternative must begin with a terminal, a
non-empty literal or a character class, reached through expressions that begin
by evaluating it and fail when it fails: the first item of a sequence, a
capture, a discard, an `#atomic` and a call of a rule other than a leader or an
Operators Rule. It skips the alternative only where that terminal cannot match
there, by the next character or, for a literal that may insert its text, by an
insertion, or where no character remains, and only where the calls on the way
stay within the nesting limit. The evaluation that it skips would fail at the
position, inside a lookahead or not: it would consume no input, enter no
repetition, make no call other than those on the way to the terminal, each of
which would fail there, and record only the expectation of the terminal. The
skip records that expectation too, though it need not where recording it
could not change the expectations that the parse reports, as inside a
lookahead or the `skip` of an Operators Rule, whose failures are not reported,
or before the farthest failure. In a parse that does not record expectations
the skip records no expected item, but outside a lookahead and the `skip` of
an Operators Rule it still moves the farthest position to the position when
the position is past it, as the evaluation would.
A skip leaves the memo as the evaluation that it skips would leave it, with
or without limit controls. With limit controls it also counts the
[compute units](#compute-units) of that evaluation, and in a
[stream](streaming.md) it makes the demands of that evaluation where the
evaluation would make them ([Checks and Interruptions](#checks-and-interruptions)):
the test of the next character demands nothing, and the skip demands the
position of the terminal after it counts the units of the calls on the way, if
the evaluation would examine that position. A parser that cannot leave
the memo so, or with limit controls count these units, evaluates the alternative.
The test of the next character is no event: it examines input without
advancing, so a guard counts nothing of its own. The skip passes each call on
the way, outermost first, and with limit controls counts its unit and the key
of each call of a rule that the parse memoizes; for such a call it marks the
position as seen and counts the call among the calls of the rule as the
evaluation would. The first call that the memo answers ends the skip, with the
expectations of its entry. So does, in a recovery pass, the first call that would
take the result of a strict entry ([Pass-Independent
Rules](#pass-independent-rules)), after the skip has counted it and marked its
position: a call that would adopt the entry stores it first; a deferred call, and
any such call in a Document, stores nothing. On the way back, the skip stores the
failure of each call that the evaluation would store, innermost first, with the
expectation of the terminal and whether the call is inside a lookahead or a `skip`. A
lookahead, an option, a repetition, a choice, a predicate or an expression with an `@`
attribute or the pragma `#recover` or `#stream` is not on the way: an alternative that
begins with `&([a-z]*) "q"` is evaluated where the next character is not `q`, and its
lookahead consumes input inside it. The pragmas `#ignorecase` and `#missing` annotate a
literal, which stays a terminal: a case-insensitive literal and a literal that may
insert its text. Parsers need not skip the same alternatives, so they can differ in the
calls that they make ([Observability](observability.md)) but not in the outcome of any
evaluation or the compute units of a parse. The memo is observable through the compute
units and the [memory count](#memory-limit) of a parse with limit controls, which counts
memo entries, through the [nesting limit](#limits), since a call that the memo answers
does not nest, and through a [Document](documents.md), which keeps it for later parses;
otherwise a memo entry answers a call as its evaluation would. So parsers do not differ
in what the memo holds either, with or without limit controls: a skip stores the
failures of the calls that it passes over exactly where the evaluation would store them.

A parser may likewise skip a line of an [Operators
Rule](../language/operators-rule.md) in the longest match of its operators, by the
character at the position, only where every way into the line begins with a
terminal, a non-empty literal other than one that may insert its text or a
character class, reached through the first items of sequences, captures,
discards, `#atomic` expressions and the alternatives of choices alone, with no
call and no `#cut` on the way, and only where the position is at the end of the
input or the character there is an ASCII character that none of these terminals
can match. At any other character, and at a byte that is no character, it
evaluates the line. The evaluation that it skips would fail at each of the
terminals in turn: it would consume no input, count no unit, make no call, pass
no cut and record only their expectations, in the order of the line. The skip
records them so, under the conditions of the skip of an alternative, and it
examines the one unit at the position, as the evaluation would. The skip
demands that unit where the evaluation of the line would, after the
evaluation of the lines before it and after the check before it
([Checks and Interruptions](#checks-and-interruptions)): a parser that reads the
character once for all the lines of a match reads it at the first line that
it may skip, not before a line that is always evaluated, which can count
units, make calls and reach a limit before it demands the position. Every parse
may skip so, a Document parse included: the skip changes no value, error,
unit, memo entry or examined input, and a parse that a limit ends, ends
where it ends without the skip.

A parser may also skip an alternative through leading trivia. The way to the
terminal is as above, except that its last call is of a scan rule, whose body
is a repetition of one character class with no minimum and no maximum and
whose evaluation makes no value, and the item after that call is the terminal:
a non-empty literal, a class or a choice of those. The scan rule is the one
rule on the way that the evaluation completes, so what it does after its body
belongs to the evaluation: an alternative whose last call evaluates a rule
with an action, which can count compute units or end the parse with an error,
is evaluated. The action of another rule on the way does not run, since the
rule fails with the terminal. Every rule called on the way is called at
binding level 0, reads no variable, and is not memoized outside a Document.
The skip reads the run of the class from the position and the character after
it, without advancing, and skips the alternative only where none of the
terminal's first characters can begin after the run, and only where the calls
on the way stay within the nesting limit. The evaluation that it skips would
enter the calls, consume the run, record the expectation of the class and fail
at the terminal where the run stops, recording there the expected item of the
terminal, or of each alternative of a choice, and fail with the position where
it began. The skip records those expectations at that position too, or, in a
parse that does not record expectations, no expected item, while outside a
lookahead and the `skip` of an Operators Rule it still moves the farthest
position there when that position is past it, as the evaluation would. It
counts the compute units that the evaluation would count, one for each call on
the way and the units of the walk of the run as [Scan Sites](#scan-sites)
counts it, keeps the records and the state of the scan site of the repetition
as that walk keeps them, and leaves the position unchanged. In a stream it
demands the characters of the run and the character after it as the evaluation
would: the units of the calls on the way first, then each character of the run
as the walk examines it, and reading the run for the test demands nothing. A
Document parse and a parse that inserts missing tokens evaluate the
alternative.

### Growths of Left Recursion

The growth of a left-recursive rule (see
[Left Recursion](../language/parser-expressions.md#left-recursion)) and the
rules above for the memo and the contexts of growths rest on the following,
which every backend keeps.

- **Calls before consuming input are found.** Every call that an evaluation
  makes at the position where the body of its rule started is one that the
  analysis of [Left Recursion](../language/parser-expressions.md#left-recursion)
  finds as a call that may run before consuming input. The analysis includes
  the calls in lookaheads, repetitions, options and `#recover(skip=...)`, and
  leaves out only the calls that it proves cannot run there. A call of a rule
  of the caller's left-recursion cycle found in this way is a left call (see
  [Conditions for Linear Cost](#conditions-for-linear-cost)).
- **Every cycle passes through a leader.** The leaders are chosen until every
  cycle of left calls passes through one, so no cycle of left calls is left
  without a leader.
- **Positions do not decrease.** A call is made at a position that is not
  before the start of the body that contains it. A choice, a lookahead, a
  repetition and a recovery go back only to a position where one of their
  subexpressions started, never to one before the body began.
- **A growth is kept for each binding level.** A growth is told apart by its
  leader, its position and its minimum binding level: 0 for a call without a
  level, and for a call with a level restriction `level(e, name)`, which is a
  call of `e`, the number of levels looser than the named one. A restriction to
  the loosest level applies every level, as a call without one does
  ([Level-Restricted Calls](../language/operators-rule.md#level-restricted-calls)),
  so the two are the same call and share a growth. A call reads the current
  result only of the growth of its own leader and level at its position; a left
  call of the same leader at another level starts a growth of its own there. The values of variables do not tell
  growths apart (see [Left Recursion](../language/parser-expressions.md#left-recursion)).
  In a parse that inserts missing tokens, no token is inserted inside a
  lookahead or the `skip` of an Operators Rule
  ([`#missing`](../language/pragmas.md#missing)). A call there of an inserting
  leader reads the growth of its leader and level at its position that began
  inside one, if one is open. Otherwise it reads the one that began outside, if
  one is open and its current result holds no inserted token, as such a call
  does in a parse without insertion; a growth whose first step has not ended
  holds none. A call outside reads only a growth that began outside. A result
  holds an inserted token when the match that made it, apart from what
  backtracking dropped, inserted one or took a result that holds one, also a
  token that was on the path already. While the result of the growth outside
  holds one, a call inside that finds no growth of its own kind grows the leader
  there on its own, without insertion. Each call decides by the current result
  at the time of the call: a step that puts the first insertion into the result
  changes what later calls do, not what earlier calls read. The rule is about
  which result a call reads; the analysis with insertion can make more rules
  leaders than the analysis without it ([Left
  Recursion](../language/parser-expressions.md#left-recursion)).
- **A leader grows at every call.** A leader is memoized in every case (see
  [Evaluations of Rules](#evaluations-of-rules)), whatever the number of
  places that call it, so a call of a leader whose result at the position is
  not yet in the memo grows it there.
- **Runs taken at once hold adopted steps.** A run of steps that a growth
  takes at once (see [Evaluations of Rules](#evaluations-of-rules)) consists
  only of steps whose result became the current result. The step that stops a
  growth is evaluated, or answered from an earlier step under the same
  condition, on its own.

### Expressions That Repeat Cost

The memo shares the result of a rule at a position. It does not share cost
inside a rule body, nor between results at different positions. The following
expressions have a cost that grows with the input they cover, and repeat it when
they are evaluated again over the same input.

| Expression | Cost of one evaluation | Repeated when |
|:--|:--|:--|
| A repetition | Its iterations, up to the input it matches | The body that contains it is evaluated again at an earlier position, so the repetition covers the same input again |
| A lookahead | The cost of its expression | It is evaluated at each of many positions and its expression examines the input after them |
| `#recover(skip=e)` | The cost of the base expression and of `e` | Its result is abandoned and parsing continues inside the skipped input, except for the walks of [skip runs](#skip-runs), which share their cost |
| A growing left-recursive rule | One evaluation of its body per growth step | It is called at many positions of one input, because its result at one position is not built from its result at the next |
| An Operators Rule | One step per operator it applies | As for left recursion |
| A rule that reads variables | As for any rule, once for each combination of values | Calls at one position bind its variables to many different values |
| An action or predicate | Proportional to the sizes of the values it reads and builds | A value grows from its own earlier value, as `s + s` does |

An Operators Rule that [nests](#conditions-for-linear-cost) through the right
operands of its operator parts can end an inner level and the levels that
enclose it at one position. Those levels share one evaluation there. Within one
evaluation of the rule's body (a call that the memo does not answer, or one step
of a growth), the parse keeps a **carry**: the position where a level last
evaluated the `skip` and tried the operator parts after an operand, the
**settled outcome** that it computed there (the result of the `skip`, the longest
match of the infix and postfix operator parts, or none, and whether a part
failed after passing a cut), the nesting at which it ran, the newest insertion
of a missing token on the path when it began, and the environment of the
variables when it began, by its identity. A level that goes on at that
position, at a nesting no deeper, with the same newest insertion on the path
(each insertion recorded on the path, also by applying an attempt, is a new
one) and in the same environment, where no assignment since gave a variable
another value other than one that backtracking undid (an assignment of a value
equal to the one the variable holds keeps the environment), takes the settled
outcome instead of evaluating the
`skip` and the operator parts again, and makes its own checks with it: its
binding level, the associativity of the operator that it applied last, and
whether an application would consume no input. When a level parses the right
operand of the selected infix part and that right operand fails, the carry
records the failure, keyed by the part and the minimum binding level of the
right operand, and a level around it that took the carry and would parse the
same right operand takes the failure instead. A level saves the carry before it
parses the right operand of the selected infix part and restores it, with the
failure, when the right operand fails; a level that evaluates the `skip` and
the operator parts replaces the carry, and a backtrack before its position
clears it. A call of a rule saves the carry and restores it when
the call returns, so a carry never passes into or out of a call. Taking the
carry or a recorded failure gives what the evaluation again would give ([Operator
Carries proof](../proofs/operator-carries.md)) and costs a constant; it
evaluates nothing, so it attempts no insertion and charges nothing to the
budget of missing tokens ([`#missing`](../language/pragmas.md#missing)). So the
levels that end at one position evaluate the `skip`, the operator parts and the
right operand of a refused part once there, however many they are. With
`level low { prefix "-" }`, `level mid { infix left "*" }` and
`level high { infix right "^" }`, the right operand of `*` in
`a^-a^-b*--;` scans the `-` and fails at `;` once, and each `^` level around
takes that failure.

### Skip Runs

The skip expression of a `#recover` runs at every position where the base
expression fails, and a repetition in it walks forward from there. When the
base fails at many positions one after another, as when a repetition retries
a failing recovery at each position, each walk covers the input that the walks
before it covered. The walk of an unbounded repetition from a position ends
where the walk from any later position it passes ends, so the implementations
record the rest of each walk and share it.

A **skip-run site** is a repetition written in a skip expression, not inside
another repetition of that expression that is a site, for which all of the
following hold:

- it has no upper bound;
- its expression contains no predicate that reads or binds a variable (a skip
  expression has no captures);
- its expression contains no `#cut` that applies to the repetition, that is,
  one outside every choice, option, repetition and lookahead of the
  expression;
- neither its expression nor a rule that the expression calls, directly or
  indirectly, reads a variable, contains a `#recover`, or is a rule of a
  left-recursion cycle.

A repetition in a rule that a skip expression calls is not a site, nor is a
repetition inside a site. Bindings made inside a called rule are undone when
the rule returns, so only the predicates of the expression itself count.

An evaluation of a site is a **walk** that visits the positions where its
iterations start. The parser keeps a **slot** for each position, per site and
separately inside and outside lookaheads; a slot is fresh, visited or recorded.
A recorded slot holds the **record** of what the rest of a walk from its
position did: where it ended, its farthest failure and the expectations there,
and the range of the input it examined.

A walk starts **plain**: it records nothing, and marks the position of each
iteration as visited when it moves past it, at the next iteration or when it
starts recording there. A walk that ends at its first iteration marks nothing.
At its first iteration at a position whose slot is not fresh,
which an earlier walk of the site visited, it starts **recording**, and stays
recording to its end. A recording walk that has matched the minimum number of
iterations looks up the slot of the position before each further iteration.
When the slot is recorded, the walk ends where the record ends, records its
expectations again, and extends the range that the enclosing results examined
by the recorded range, as a memoized result does. When a recording walk ends,
at an iteration that fails or consumes no input, or at a recorded position, it
records every position it visited while recording, from the last back to the
first: the record of a position combines its own iteration with the record of
the next position. A walk that does not end, because the parse stops, records
nothing.

Records never change the result of a parse, and a parse in which the base of
no `#recover` fails evaluates no skip expression, so it keeps no slots;
neither does a parse whose walks all end at their first iteration, as when the
base fails at the end of a list and the skip fails at once. The
slots of a parse last for that parse: an [incremental document](documents.md)
starts each parse without them, and its results examine what the walks behind
them examined. A [stream](streaming.md) drops the slots of the positions
before the input it commits, and a parse from a [reader](#reader-input) those
before the input it drops: a walk drops its marks and records there instead of
storing them. Dropping them changes neither the result nor the units, since no
walk looks one up there: a walk looks up the slot of the position it has
reached, and a walk of a hot [scan site](#scan-sites), whether or not it is
scanned as one operation, the record of its start once it has matched `T`
characters; a parse from a reader keeps that start until then. A parse with
missing-token insertion keeps no slots.

A walk counts the [compute units](#compute-units) of the events of its
iterations and nothing for the site: looking up a slot, marking it, recording
it with its expectations, keeping the expectations of an iteration and storing
or taking a record count no unit, and a walk that takes a record counts none
for the iterations and the input that it skips.

Per site and lookahead state, the element of a site is evaluated at each
position at most once while its slot is fresh and once more before it is
recorded, plus, per walk, at most the minimum number of iterations, the last
iteration of a walk that ends plain, and one lookup; the
[proof](../proofs/skip-runs.md) gives the bound. The slots of a site take a
bit for each position between the first and the last position its walks
visit, and a record for each position that recording walks visit.

A skip expression is a **reused skip** when every repetition without an upper
bound written in it, other than inside another such repetition, is a site
whose expression examines at most a constant amount of the input, and the skip
expression calls no rule and contains no predicate, `#recover` or Operators
Rule. The expression of such a site has no repetition without an upper bound
and none of those either; it may consume any constant number of characters in
an iteration, as `[^;\n]` and `("ab" / "a")` do. A reused skip costs a
constant in each of its evaluations outside its sites, and the walks of its
sites evaluate their expressions a number of times linear in the input plus a
constant per walk, whatever the number and order of the walks, so the
[classification](#classification) does not count it as a scanning source
([Lemma 9](../proofs/linear-cost.md#lemma-9-reused-skips)). A skip that calls
a rule stays a scanning source, because a called rule can examine any amount
of the input in one iteration, and so does a repetition in a rule that a skip
calls, which is not a site.

### Run Sites

A repetition outside a skip expression walks the same input again each time a
failed alternative leads back to its start. A **run site** is a repetition
whose walks keep the records of a skip-run site, with the walks, slots and
charges described in [Skip Runs](#skip-runs), extended as below. It is a
repetition for which all of the following hold:

- it has no upper bound and no `#cut` applies to it from its expression, as for
  a skip-run site, and it does not repeat a single character, which an
  implementation scans without records: its expression is no character class
  and not any character (`.`). A literal of one character is neither, so
  `" "*` can be a run site and `[ ]*` cannot;
- its expression contains no Operators Rule, no `#stream` or `#missing`, and
  no [`@error`](../language/attributes.md#error) or [`@diagnostic`](../language/attributes.md#diagnostic)
  attribute; it may contain captures (which live in one
  iteration), actions, predicates, variables, `#recover` and calls;
- every repetition without an upper bound in its expression, or in a rule its
  expression calls, directly or indirectly, is a run site, a skip-run site or
  repeats a single character; this includes the `skip` expressions of
  `#recover`, so a recovery whose skip repeats without records keeps the
  repetition from being a run site;
- every rule its expression calls, directly or indirectly, is called without a
  level, is not in a left-recursion cycle and contains no `#stream` or
  `#missing` and no [`@error`](../language/attributes.md#error) or [`@diagnostic`](../language/attributes.md#diagnostic) attribute; it may be an
  Operators Rule;
- it is restartable: it is in the expression of another repetition whose
  maximum is neither 0 nor 1, or in a rule that calls itself, directly or
  indirectly, or in a rule that such an expression or such a rule calls,
  directly or indirectly. Any other repetition is reached once by a derivation through
  sequences, alternatives and calls, so a walk of it begins at each position
  at most once per environment and no walk could reuse the record of another.

The call that a parse makes of its start rule, at call depth 1, walks the
`#stream` repetition of the rule outside the run site: the walk neither reads nor
makes records there, charges nothing for one, and does not count among the walks
that show whether the site restarts. This holds in every entry point and in both
passes of [strict-first recovery](#strict-first-recovery), with recovery enabled
or not, so that they count the same units. Any other call of the rule, such as a
nested call of a recursive start rule, walks the repetition as the run site that
it is. In an [incremental document](documents.md) the call of the start rule
resumes a [run that an earlier parse recorded](documents.md#reuse-model) instead,
where the document can resume it.

The result of the rest of a walk from a position is a function of the
position, the variables and the input: an iteration reads the variables that
its predicates, its actions and the rules it calls read, and the captures of
a repetition element are visible to the iteration alone. A run site is **free
of the environment** when its expression has no predicate that reads or binds
a variable, no [inline action](../language/actions.md#inline-value-actions) that reads one, and
calls no rule that reads one, directly or indirectly, in a predicate or an
action. A binding
made in a called rule is undone when the rule returns, so the rest of a walk
of such a site is a function of the position and the input, and it ends in
the environment it began in. Its records are kept by position alone, and a
walk that reuses one keeps its own environment. Skip-run sites are free of
the environment by their conditions.

The rest of a walk of any other run site from a position reads the variables
that the predicates of its expression read and those that the rules it calls
read, directly or indirectly, and changes only the variables that the
predicates of its expression bind. The **key** of the site is the set of the
variables that the predicates of its expression read or bind and those that
the rules it calls read, directly or indirectly. Its records are kept for a
position and the values that the variables of the key held at the start of the
walk from that position, and a walk reuses one only where those values are
equal, compared as the values of a memo key are: a record for the same
position and other values is neither used nor replaced. Environments that
hold equal values of the key share the records, whether or not they were
built apart and whatever the values of the other variables. So the walks of
such a site at one position evaluate its expression once for each
combination of the values of its key there, as a memoized rule that reads
variables is evaluated once for each combination of them. The key holds the
variables that the expression binds even where it does not read them: where
the rest of a walk leaves such a variable alone, its value at the end is the
one it had at the start, which the key fixes.

Besides what a record of a skip-run site holds, it holds
- for a site that is not free of the environment, the values that the
  variables its expression binds hold at the end of the rest of the walk: a
  walk that reuses the record binds those variables to them, and keeps the
  values of the others;
- the elements of the rest of the walk, for a run site whose iterations have
  values: a walk that reuses the record lists them after its own elements. The
  list a walk returns and the records of its positions share one sequence of
  elements, which later lists hold as a suffix; a list that is made from its
  own elements and a recorded suffix copies the suffix, except where the
  sequence has room before the suffix that no record uses. A walk that takes
  a record before its first iteration has no elements of its own, and its
  list is the recorded suffix, shared without a copy. The elements of a
  record are final: no later step of the parse changes them. A rule and its
  [value-free twin](#evaluations-of-rules) walk the same sites, and a walk
  whose iterations have values takes no record that a walk without values
  made, which holds no elements; it records the position again. A record
  without elements never replaces one with them, so a position holds a
  record without elements only until a walk with values records it, and
  never after;
- the errors that the rest of the walk recovered: a walk that reuses the
  record recovers them again, as a memoized result does.

An implementation may keep records only once the walks of a site have shown
that they restart. One way: the site keeps the furthest position that its
walks of a minimum length (a constant) reached, and keeps records from the
first walk that begins below that position and walks at least that constant
length of input below it. Until then the site is an ordinary repetition. Each
walk then costs its length, of which the part below the furthest position is
shorter than the constant, so the walks of the site cost in total at most the
input length plus the constant for each walk, however the walks alternate
between positions. A site whose walks never go back, as a list that a parse
reads once, keeps nothing.
Under [compute limits](#cancellation-and-compute-limits), testing whether a
site keeps records and noting the end of a walk at a site that does not yet
keep them are free, as marking a slot is.

A walk of a run site whose iterations have values and that ends without making
a list, as one that fails below its minimum, drops the elements it holds and
those of the record it took; as for a repetition that fails below its minimum,
dropping them charges nothing.

A walk that reuses a record does not enter the calls that the recorded walk
made, so their nesting does not count toward the [nesting limit](#limits), as
for a call answered from the memo: whether a parse that comes close to the
limit succeeds can depend on records.

The walks of run sites nest: the expression of a site can call rules that walk
sites of their own, and the walks in progress are a stack. Records never
change the result of a parse, and they last for one parse, as those of skip
runs do. The [Run Sites](../proofs/run-sites.md) proof shows that a reused
record gives what the rest of the walk would, and bounds the evaluations of a
site's element. In a parse of an [incremental document](documents.md) outside a
lookahead, a run site that the document can resume is resumed as before.

Parsers generated as Go or TypeScript source keep the records of run sites as
this section describes, with the same threshold for turning a site hot, the
same keys and the same compute units for looking up and storing records,
taking a record over and moving and copying the elements of lists. A generated
[Document](documents.md) resumes runs by the rules of the
[Reuse Model](documents.md#reuse-model), as the engine's does: a walk at which
it may resume a run is no walk of the run site, and every other walk of a run
site in its parse walks as in a parse of the text alone, with the input it
examines tracked as for a memoized call. A generated stream drops the records of the positions
before the input it commits, and a generated parse from a reader those before
the input it drops, as for skip-run sites.

### Scan Sites

A repetition of one character, as a run of blanks, is walked again by every
failed alternative that leads back to its start, and its walk keeps no record
because a run site does not repeat a single character. A **scan site** is a
repetition without an upper bound whose expression is a character class or any
character, and no literal, not even one of one character, in a rule that calls
no rule, unless it is a site of a [skip run](#skip-runs) or a `#stream`
repetition. The rule may be called from any number of places, and the repetition
may stand under a capture, a label, an action or an attribute: an iteration
tests one character and nothing else, so the walk from a start ends at a
position, matches a number of characters, builds elements and examines a range
of input that depend on the start and the input alone, whatever the rule does
with them. A capture or an action reads only the list that the walk gives, and a
predicate, lookahead or call around the repetition is evaluated as without
records.

A rule that matches input, calls no rule and is a **pure scan rule** has, in
addition, all of the following:

- it is called from two places in the grammar at least;
- it has no attribute but `@start`, no type and no action;
- its expression is made of literals, character classes, any character,
  sequences, alternatives, groups, optionals, repetitions and discards: no
  capture, predicate, lookahead, assertion, variable, `#recover` or other
  attribute.

Every repetition of a pure scan rule that is not a scan site is made
restartable, so that it is a run site wherever the conditions of
[Run Sites](#run-sites) otherwise hold. The result of a pure scan rule and the
input range it examines depend on the position and the input alone, so its
records need no environment.

A walk of a scan site charges and examines as an ordinary repetition for its
first 16 characters, the constant `T` (which is not the hot span of run sites:
a site turns hot after walks of `T` characters that overlap, as a run site does
after its own hot span). If the site is hot, the walk that has matched `T`
characters looks for the record of its start. A scan site keeps at most one
record for a walk, at the start of the walk, and none for the positions inside
it. A walk that builds a value and one that does not are recorded apart.

A record holds what a later walk from its start cannot obtain without walking
again:

- the position where the walk ended;
- the number of characters it matched;
- for a walk that builds a value and matched at least the repetition's minimum,
  the elements;
- the range of input the walk examined, which runs from the start to the
  character whose test ended the walk, or further when a test of an earlier
  character examined units after it, as the test of an invalid byte of a
  bytes-unit input can. A parser whose test of a character examines no unit
  after that character need not store it, since the walk that takes the record
  makes the last test again and that test reaches furthest.

A walk that finds a record moves to the recorded end, takes the number of
characters and the elements from the record, and examines the recorded range;
the test of the next character fails there as it did when the walk was
recorded, and gives the same expectation. Otherwise the walk goes on, and when
it ends it makes the record. A record holds no expectation and no failure: the
only ones a walk produces are those of that last test, which every walk makes.
The lookup, the record that it finds and the record that a walk makes count no
[compute units](#compute-units), nor do the characters that a walk skips by
taking a record, which it does not advance over. A site has one
table of records for the walks inside lookaheads and the walks outside them:
a lookahead silences only the expectations, which the walk does not put in the
record, so both make the same record. (Whether a site is hot is kept apart for
the two.) A walk records only if the input it examined is available: the parse
has all of its input, or the examined range lies in the part of a stream that
has been read. The input is filled up to the character that a walk examines, so
the range always lies in the part that has been read unless the input has ended,
and the test is a safeguard only. A stream drops the records of the starts
before the input it commits, and a parse from a reader those before the input
it drops, as for skip-run sites.

The elements of a record are shared with the lists of the walks that take them.
They are final, as those of run sites are. A walk whose number of characters
falls short of the repetition's minimum fails as it would without records. It
ends as any other walk does: it makes its record or takes one, a site that is
not hot notes it, and the input it examined counts for the rules around it. Its
record holds no elements, and no walk misses them: a walk takes only the record
of its own start, so it matches the same number of characters and fails too. A
walk that starts earlier in the run does not take the record, whether or not its
own characters and those of the record would reach the minimum together.

A scan site that a [document](documents.md) resumes is resumed as before: a
repetition that is resumed neither looks up nor makes records. That affects only
cost and reuse, since every record is exact (see the proof). The records of scan
sites last for one parse. A parse with missing-token insertion keeps no records
of scan sites.

A parse with scan sites gives the result of a parse without them, with the same
expectations and examined ranges. It counts at most the compute units of a
parse without scan sites, since the records count none and a walk that takes
one counts none for the characters it skips. A walk that starts at another
position than a recorded start inside the same run does not reuse the record,
and costs its own length.

Parsers generated as Go or TypeScript source keep the records of scan sites as
this section describes, with the same `T` and the same compute units, as they
keep those of run sites ([Run Sites](#run-sites)).

### Rules Covered by Records

A rule that calls no rule is **covered by records** when both of the following
hold, for the rule as the grammar writes it:

- it reads and binds no variable, it has no action, inline action or predicate,
  and its body contains no `#recover` and no `#stream` and is no Operators Rule;
- every repetition without an upper bound in its body, at any depth, is a
  [scan site](#scan-sites) or a [run site](#run-sites), and each of the run
  sites has a minimum of 0 or is a repetition whose walks build no list.

The walks of a repetition build no list when it stands in the expression of an
`#atomic`, a discard, a negative lookahead or a value-free positive lookahead,
and no capture stands between the two: none of these uses the values of its
expression ([Evaluations of Rules](#evaluations-of-rules)). A capture between
them counts wherever it stands, in a repetition too, since it uses the value of
what it captures: in `&((x:("a" / "-")+ ";")*)` the lookahead is value-free, and
the walks of the inner repetition build a list. This test reads the grammar
alone, so it is the same on every backend. Elsewhere the walks can build a list
in the rule itself, although outside a capture they build none in its value-free
twin, so the minimum must be 0.

`field = ([^,"\n]+ / "\"" [^"]* ("\"\"" [^"]*)* "\"") #atomic` is covered by
records where its repetition of `"\"\"" [^"]*`, which holds another repetition,
is a run site, and so is `text = (("a" / "-")+) #atomic` where its repetition is
one. The rule `text = ("a" / "-")+` is not covered: its minimum is 1 and its
walks build a list. Neither is `text = &(x:"q" ("a" / "-")+) "q"`, whose
lookahead contains a capture beside the repetition. A repetition that no
iteration and no recursion reaches is no run site, unless its rule is a pure
scan rule, so a rule with such a repetition is not covered unless the repetition
is a scan site.

Once the walks from a position are recorded, evaluating a rule that is covered
by records there again costs a constant
([Lemma 9](../proofs/run-sites.md#lemma-9-rules-covered-by-records) of the Run
Sites proof), however far the rule matches and however its repetitions nest. An
implementation needs nothing for this but the records of the sites.

### Classes of Growth

A grammar's cost as a function of n falls into one of these classes. A class
describes the worst input of each length.

| Class | Cost | Example grammar | Input |
|:--|:--|:--|:--|
| Linear | At most proportional to n | `main = (A / "a")* $$; A = "a" "c"` | `a` repeated n times |
| Linear given an environment bound | Proportional to n times the number of combinations of variable values that occur at one position and the size of the strings they hold | A rule that reads `indent`, bound from the length of a captured run of spaces | Lines of increasing indentation |
| Polynomial of degree k | Proportional to n^k on its worst inputs | `main = (A / "a")* $$; A = "a"* "c"` (k = 2) | `a` repeated n times |
| Exponential | Can double when n grows by a constant | `var v string`; `R = "(" {v := v + "0"} R ")" "y" / "(" {v := v + "1"} R ")" "z" / "n" {len(v) >= 0}` | `(` n times, `n`, then `)z` n times |

The following grammars have the class shown on the inputs shown.

| Grammar | Input | Class | Cause |
|:--|:--|:--|:--|
| `main = (E "q" / "x")* $$; E = "x" E / "x"` | `x` n times | Linear | The result of `E` at a position is built from its memoized result at the next |
| `main = (E "q" / "x")* $$; E = E "x" / "x"` | `x` n times | Degree 2 | `E` grows to the end of the input at every position, and `"q"` then fails |
| `main = (E "q" / "x")* $$` with `E` an Operators Rule with the operand `"x"` and the infix operator `""` at one left-associative level | `x` n times | Degree 2 | As above, for the operators that `E` applies |
| `main = ("a" !Rest)* "a"* $$; Rest = "a"* "c"` | `a` n times | Degree 2 | The lookahead scans to the end of the input at every position |
| `main = A* $$; A = "a" &(x:W) => text($x) + "!"; W = "a" W / ""` | `a` n times | Degree 2 | The lookahead is linear, since `W` is memoized, but each iteration copies the rest of the input, which the capture in the lookahead holds |
| `main = A* $$; A = "a" y:L => text($y) + "!"; L = &(x:W) => $x; W = "a" W / ""` | `a` n times | Degree 2 | As above: `L` consumes nothing, but its value is the capture in its lookahead |
| `main = (X / "a")* $$; X = (Y #recover(skip=[a]+)) "c"; Y = "b"` | `a` n times, then `x` | Linear | The strict pass fails at `x`, so the recovery pass runs. In it the skip consumes the rest of the input, `"c"` then fails, and the recovery is abandoned, but `[a]+` is a [skip run](#skip-runs): the walk from each later position takes the rest of the walk from its record |
| `main = (X / "a")* $$; X = (Y #recover(skip=S)) "c"; Y = "b"; S = [a]+` | `a` n times, then `x` | Degree 2 | As above, but the repetition is in a rule that the skip calls, so it is not a skip run, and each skip walks to the end of the input again |
| `main = (A / "a")* $$; A = (B / "a")* "c"; B = "a"* "d"` | `a` n times | Degree 3 | A repetition that can restart inside another one that can restart |
| `main = R* $$; R = (R [ab] S . . .)*; S = ([a]* "ab"+ " "*)?` | `a` n times | Degree 3 | Each step of the growth of `R` runs the repetition, and each iteration of it restarts the scan in `S` |
| `main = S $$; S = &R S "q" / "y"; R = R "q" / S` | `y`, then `q` n times | Degree 2 | In each step of the growth of `S`, the lookahead grows `R` from the growing result of `S` over the rest of the input, and drops it |
| `main = S $$; S = &R S "q" / "y"; R = R ("q" / "r") / S "t" / "y"` | `y`, then `q` n times | Linear | `R` grows from the growing result of `S` only after a `"t"`, where `S` cannot grow; its growth from `"y"` is the same in every step and is reused |
| `main = C $$; A = C "+" / "n"; C = "(" C ")" "y" / "(" C ")" "z" / A` | `(` n times, `n`, `)z` n times | Linear | `A` and `C` form a left-recursion cycle grown at `A`. The result of `C` at a position outside the growth of `A` there is memoized, so the two calls of `C` at the next position share it |
| `var v string`; `R = "(" {v := v + "0"} R ")" "y" / "(" {v := v + "1"} R ")" "z" / "n" {len(v) >= 0}` | As above | Exponential | The two calls of `R` at a position see different values of `v`, so neither reuses the other's result |
| `main = xs:"x"* => len(foldl("a", $xs, (acc, x) => acc + acc))` | `x` n times | Linear evaluations, exponential value size | The accumulator doubles for each element |

The variable grammar with the bindings `{v := "0"}` and `{v := "1"}` grows
linearly. The classification reports it as linear given an environment bound,
since it counts `len(v)` as copying all of `v`, whose size only the values of
the variables bound. The [classification](#classification) reports the
grammar with `A` and `C` as linear, as the table does, and the two grammars with
`S` and `R` as unknown, not linear or of degree 2: their cause is a growth
restarted inside a recursion of rule calls, which the classifier does not
bound.

### Conditions for Linear Cost

The conditions below use these action expressions.

- A **copying operation** is an operation of an action, predicate or binding
  whose cost the classifier counts in proportion to the size of the values it
  builds or examines: joining strings, converting a value to a string, building
  a list with `list`, `concat`, `map` or `filter`, visiting the elements of a
  list with `foldl` or `foldr`, examining the elements of a list with a cast,
  taking the length of a string value with `len`, and comparing two strings. The size of a string is its number of characters,
  and the size of a list its number of elements; the elements themselves are
  shared, not copied. So `list` copies one element for each argument, which the
  grammar bounds; `concat`, `map` and `filter` copy the elements of the lists
  they read, and the list of a repetition has one element for each iteration; a
  fold visits each element of its list once, whatever its lambda does, so it
  counts as copying the elements of that list, as `filter` does, but it builds
  nothing from them: its value holds only what its initial value and the value
  of its lambda hold; a cast counts as copying what it examines, though it
  builds nothing: a cast to a list type whose element Type has no list type in
  it counts as copying the elements of the list, and so does a cast to an
  optional Type of such a list type, to the Type of a node with such a value, or
  to a join in which each alternative is one of these or has no list type in it;
  a cast to any other Type with a list type in it, as a list of lists, a tuple
  with a list or a join with one of them, counts as copying the whole value,
  where a list that the value holds several times counts each time. A list type whose elements every value fits, as `[]_`, does not count as
  a list type here, nor do the fields of a struct type or the value of a named
  node type, which a cast does not examine, so a cast to a Type without another
  list type is not a copying operation: it examines at most a constant number
  of elements; `len` of a string value is counted as copying all of it,
  whatever the position unit, a conservative reading, since the engine can take
  some of these lengths in constant time, while `len` of a node or a list is
  not counted, since it takes constant time; the classifier tells a string
  value from a node by the types of the checker, and counts an operand whose
  type it does not know as a string value; and a comparison examines no more
  than the shorter string, so it is counted as copying only one of its
  operands, and comparing with a literal costs a constant. Taking the text of a
  node is not a copying operation, since it costs a constant (see
  [Cost](#cost)); its result has the size of the range, which counts where
  another operation copies it.
- The **size degree** of a value is the degree, in the size n of the input,
  of the bound on its size that the classifier knows, where the size of a
  list is one more than its number of elements plus the sizes of its
  elements, and a node has the size of its text or of the values of the
  captures, calls and repetitions in it, whichever is larger. A value is **own** when its size is at
  most a constant times one more than the input that its match consumes, so
  that the own values of distinct matches, such as the elements of a
  repetition, add up to at most a constant times n. The value of a match is
  own when no capture in a positive lookahead, which stays in effect over
  input that the match does not consume, is part of it, and every rule and
  action in it builds an own value. An action builds an own value from
  literals, ints, Booleans and own captures that are not in a positive
  lookahead, by `+`, `text`, `list`, `concat`, `filter`, constructors,
  members and elements, and by `map` and folds over own lists whose lambdas
  read nothing from outside them that is not bounded by a constant, when the
  action reads each call on a recursion with its rule at most once and the
  lambda of each fold reads its first parameter at most once. An action reads
  a call when it reads a name that holds its value: of all the captures around
  one call, which are nested captures, the elements of a repetition and the
  members of an element, it reads at most one, once, as a value or as text.
  So it does not read both `$x` and `$y` of `x:(y:r ";")`, but may read both
  `x.$a` and `x.$b` of elements `a:r b:r`. The read of such a call or of the
  first parameter of a fold is neither in the list of a `map` or a fold nor
  inside a further lambda, which would add to each element of the value on
  every level or step. The one exception is a `map` or a fold directly over a
  capture of a repetition, whose elements are distinct matches: the list and
  the read of its element in the lambda are one read. The value of a
  variable is not own. An own value has size degree 1. A capture
  or a call has the size degree of its value, the list of a repetition one
  more than its elements unless they are own, a variable the largest of the
  values that the bindings which can reach the read bind, and a value built by an
  action the degree that the forms of condition 4 give it from the size degrees
  of what it reads. A variable whose value can depend on its own earlier value
  has a known size degree only when each binding on the cycle of variables that
  leads back to it holds at most one value of these variables, once, read as a
  variable and passed on or joined with other values by `+`, `list` or
  `concat`, and no such binding is in a positive lookahead. Each match then
  binds a constant number of them, so the variable has one more than the
  largest degree of the values that these bindings join, or the largest degree
  of the values that the variables of the cycle start from, when that is higher
  or the bindings join none. The values of the rules of a recursion that are
  not own have
  one more than the degree of what one level of the recursion adds, when each
  of them holds the value of each call on the recursion at most once: by the
  one read that an action building an own value may make of it, not from a
  positive lookahead, or, in a rule without an action, as the value of its
  match or a member of it, where the call needs no capture, as that of `r` in
  `"(" r ")"`. Such a value is
  a tree whose nodes are distinct matches, at most a constant times n of
  them. Otherwise their size degree is not known.
- A value **holds** another when it is that value, passes it on, or builds a
  string or a list from it: by `+`, `text`, `list` or `concat` from their
  operands, by `filter` from its list, by `map` from the values of its lambda,
  and by `foldl` or `foldr` from the initial value and the values of the
  lambda, but not from the list that the fold visits. A member of a node
  holds what the capture that it names holds. Any other member, an index and
  the parameter of a lambda hold what the part of the value that they take
  holds: that element or field of a list, a tuple or a struct built in the
  action itself, and otherwise any part that the value can have, the value of
  each call in a captured sequence or repetition included. The first parameter
  of the lambda of a fold holds what the initial value and the values of the
  lambda hold. The value of a call holds also what the variables that its rule
  reads hold. A read of a variable holds what the values that the bindings
  which can reach it bind
  hold: the bindings of the variable in the body of the rule that reads it
  that can be evaluated before it, a later one in a repetition included, and
  those in the rules that can call that rule, directly or indirectly. A
  comparison, an arithmetic operation, `len`, a predicate and a binding hold
  none of what they read. The **value of a rule** is the value of its
  action, of the actions of an Operators Rule, or, in a rule without an
  action, of an inline action that is its expression or an alternative of
  it, through groups. A capture holds the value of what it captures, through choices,
  options and groups; the node of a sequence holds only the input that it
  matches, and so does its text, not the values of the calls in it. The value
  of a call on a recursion with a rule **feeds back** into the rule when it
  holds the value of the rule, directly or through the values of the rules
  that it holds; the value of a call of the rule itself does.
- The **reads of a call** in the body of a rule, by a value built in the
  rule, are counted by one rule. A read of a capture, or of a part of its
  value, is a read of every call whose value that part can hold. A part that
  is not known exactly, as `$z[len($z) - 1]`, can hold every call of the
  value that it is taken from. A read of a variable, in the rule or in a rule
  that it calls, is a read of what the bindings that can reach it bind, but
  outside a repetition the value of a match never holds itself. A read of the
  parameter of a lambda is a read of what the elements of its list hold, by
  whatever name, and one of the first parameter of a fold a read of what the
  initial value and the values of the lambda hold: where `q` is a call that
  returns a variable that holds the value of a call,
  `map(list($q), (s) => s + s)` reads that call twice. A read inside
  a lambda over a list that is not bounded, of a value from outside the
  lambda, is made once for each element and counts as two. All reads of one call add up, whatever names, indexes and members they go
  through: with `x:(y:r ";")`, `$x[0] + $y` reads the call of `r` twice. The
  only exceptions are reads that exclude each other, as those of calls in
  different alternatives of a choice, and parts of one value that are known to
  hold the values of different calls or matches: different constant indexes,
  members named by captures that are not nested in one another, different
  fields, and the elements that different steps of a fold take. Of those only
  the part read most counts. The parts of a value that a call returns are known
  to differ only when the rules of the recursion that build it hold the value
  of each call at most once, and through no variable. The count is never too low, and can be too high.
- A **left call** is a call of a rule of a left-recursion cycle, in the body
  of a rule of the same cycle, that can run before that body consumes input.
  The rules that grow are the **leaders**, fixed by the grammar: while some
  cycle of left calls passes through no leader, the rule declared first among
  all the rules on such cycles becomes a leader, so a cycle can have several.
  Given the graph of left calls, the leaders depend on declaration order only. A
  call of a leader grows it at the position of the call, and a left call of a
  leader at that position reads the seed that the growth has reached. A call
  of another rule of the cycle evaluates its body, unless it reuses a memoized
  result, which a call inside a growth at its position does only from an
  entry that records every leader whose growth is in its context, or a
  result kept in a context of the same growths (see
  [Evaluations of Rules](#evaluations-of-rules)), and its left calls reach a
  leader, which grows there. A call that is not a left call is outside every
  growth of its cycle at its position: such a growth would be evaluating the
  caller, and every rule that it evaluates on the way from the growing leader
  to the call, at that position, so all of them would be on the cycle and the
  call would be a left call. So a call of a rule of the cycle other than a
  leader that is not a left call is **memoized at the call** unless the rule
  is not memoized for another reason, as one called from one place is not.
  The growth that such a call starts at its position ends, after its last
  step, in the body of the rule that the call evaluates, after the left call
  of the leader that grew, and the parser continues from there and then after
  the call. Condition 3 covers what each
  step of the growth evaluates again, and the first step of a growing unit and
  condition 3 are checked with the leaders as the rules that grow.
- A **scanning source** is one of the following: a repetition without an upper
  bound, the skip expression of a `#recover` that is not a
  [reused skip](#skip-runs), the growth of a left-recursion
  cycle at every call of a rule of the cycle other than a left call and at
  every call of a leader in the body of another rule (a left call that can also
  run after its body consumed input, such as the first `E` in
  `E = "a"? E "b" / "c"`, is a scanning source too), the
  operators that an Operators Rule applies, and a copying operation with an
  operand, other than the value of a variable, that is not bounded in size by
  a constant of the grammar. A call of a rule of the cycle after input has
  been consumed in a body of the cycle, such as the second `E` in
  `E = E "+" (E "q" / "x") / "x"`, starts a growth of its own at a new
  position. In the same way, the right operand of an operator part is parsed
  at a new position and can apply operators itself (see
  [Parsing Rules](../language/operators-rule.md#parsing-rules)), so a unit of
  an Operators Rule contains a scanning source when its right operand can
  apply an operator. A call of a leader `R` in the body of another rule starts a growth of
  `R` wherever that body is evaluated while `R` does not grow at the
  position: where a rule that is not a leader is called and no growth of the
  cycle is in progress, and in a step of another leader. A unit around such a
  call can throw away what the growth consumed, as `R "z"` does in
  `S = R "z" / "a"` with `R = R [ab] / S "b"` on `abab...`, and a call of `S`
  at each later `a` grows `R` again over the rest of the input. Copying the
  value of a variable costs at most L, the bound of
  [Classification](#classification), in each evaluation, which condition 4
  counts instead. An expression **contains** a scanning source when the
  source is part of it, or of the body of a rule that it calls, directly or
  indirectly.
- A **bounded scan** is a repetition without an upper bound whose iterations at
  any one position number a constant, however the units around it fail. It
  costs a constant times the input in all, wherever it is evaluated, so the
  conditions do not check it: in the conditions and the action expressions below, and in the
  classes of [Classification](#classification), a scanning source is one that
  is not a bounded scan, and the cost of a bounded scan is left out of what a
  action expression says is bounded or repeated. A bounded scan needs two bounds, and neither
  implies the other.

  The **alphabet** of a repetition is the set of characters that an evaluation
  of its expression can consume, through its calls and outside its lookaheads.
  The first bound is the **run bound** or the **region bound**. The run bound is
  on its **run**: at most 32 characters of the alphabet stand
  directly before any position where the repetition is evaluated and the next
  character is in the alphabet. A repetition that reaches a position has consumed
  only characters of its alphabet since it started, so it can have started only
  in the first positions of the longest stretch of the alphabet that ends there.
  The classifier follows the length of the run forward through the grammar from
  0 at the start of the input. A character outside the alphabet ends the run,
  one in the alphabet extends it, and one that can be either extends it or ends
  it. The run is also empty where the next character is known to be outside the
  alphabet: after a greedy repetition of an expression that surely consumes every
  character of the alphabet, after a negative lookahead of such an expression,
  after a positive lookahead that cannot match nothing and whose first characters
  are outside the alphabet, and at the end of the input. It takes every path that
  an Operators Rule, a `#recover` or a `#missing` allows, and a repetition or an
  Operators Rule whose body extends the run has no bound.

  An expression **surely consumes** a character when every evaluation of it with
  that character next succeeds and consumes input, whatever else the input holds.
  The classifier knows this of a terminal of one character, of a repetition with
  a minimum of 1 of an expression that surely consumes it, and of a choice when
  an alternative surely consumes it and no alternative before that one can match
  nothing or has a [cut](../language/parser-expressions.md#cut) that commits the
  choice, a cut in the skip of a `#recover` included: an alternative that fails
  after such a cut fails the whole choice, so the alternatives after it are not
  tried. It knows it of a sequence when one part surely consumes it, the parts
  after that one always succeed, and the parts before it are options, repetitions
  with a minimum of 0 and negative lookaheads of expressions that cannot match
  nothing, whose first characters do not hold it and whose options and repetitions
  have no such cut. And it knows it of a call of a rule whose body surely consumes
  it, when the rule is not on a left-recursion cycle, reads no variable and takes
  no level: a call on a cycle can read the failing seed of a growth, however its
  body would match.

  The region bound is for the body `X*` of a trivia rule (defined below under
  units), whose alphabet often holds
  every character, as in `ws = [ ]* (c [ ]*)*` with `c = "/*" [^*]* "*/"`: its
  run has no bound, yet its evaluations that reach a position start at that
  position or at one other. The classifier chooses a set of **region rules**,
  and the body of a trivia rule among them has the region bound. The candidates
  are the trivia rules, other than the start rule, whose body has no run bound,
  and a rule that holds a crossing of one that is not guarded, such as a string
  whose body holds blanks, is tried once as a further region rule. A rule that
  breaks one of these conditions is dropped, and the others are checked again,
  since the terminals of a dropped rule are then outside the regions:

  - **Fixed ends.** Neither the rule nor a rule that it reaches reads or binds a
    variable, has a predicate, an action, a call of a level, an attributed
    expression, a `#recover`, a stream or an Operators Rule, or is on a
    left-recursion cycle. Whether one of them matches at a position, and where
    it ends, then depends on that position and the input alone.
  - **No nesting.** The body of a region rule reaches no region rule, and no rule
    that it reaches is reached from the start rule other than through a region
    rule. An expression is **outside the regions** when it is in a rule that the
    start rule reaches without passing a region rule.
  - **Disjoint openers.** The **openers** of a region rule are the characters
    that can begin a match of its body. Two region rules have no opener in
    common: of two that share one, a further region rule is dropped when the
    other is a trivia rule, and both are dropped otherwise.
  - **Guarded crossings.** A **crossing** of a region rule `R` is a terminal
    outside the regions and outside checks that can consume an opener of `R`. A
    **check** is a negative lookahead whose expression is made of literals,
    character classes, any character, sequences, alternatives, groups, optionals
    and repetitions, with no call. A crossing is **guarded** when it can consume
    an opener only as its first character, and `R` is a trivia rule that is
    settled where the crossing starts, or no character can follow the text of
    the crossing at the start of a match of the body of `R`, or the next check of
    the crossing surely consumes every character that can.

  The classifier finds what can follow a text in a match of a body by reading
  lookaheads as matching nothing, each alternative as possible and each
  repetition as any number of iterations, and a call of a rule as each match of
  its body. A trivia rule `R` is **settled** where every path through the rules
  outside the regions reaches the place only after a call of `R` with nothing
  since that consumes input: a terminal consumes input; a call of `R` settles
  `R` alone; a call of another rule outside the regions ends with what the end
  of its body has settled; a rule starts with what is settled at all its calls,
  and the start rule with nothing; a lookahead, a predicate, an anchor and a
  cut keep what is settled; an alternative, an option or a repetition ends with
  what every way through it settles; and a `#recover`, an attributed
  expression, a stream and an Operators Rule settle nothing. The **next check**
  of a terminal is the check that is evaluated as soon as the terminal ends: the
  element after it in a sequence when that element is a check, and, when the
  terminal is the last element of a sequence or the expression of a group,
  capture, discard, atomic group, inline action, alternative or option, the
  next check of that sequence or expression. A repetition, a lookahead and the
  body of a rule pass on no next check.

  The second bound is on its **evaluations**: the repetition stands at a
  **counted place**. An expression stands at a counted place when it is in the
  body of a **counted** rule, outside the skip, the operands and the operator
  parts of Operators Rules, only **rigid** expressions come before it in that
  body, and every repetition that encloses it there is rigid. A rule is counted
  when it is memoized and not on a left-recursion cycle, or when it is not
  memoized, not recursive and not on a left-recursion cycle, and every call of it
  stands at a counted place. An expression is
  rigid when a constant bounds the positions from which an evaluation of it can
  end at a given position: a terminal, a lookahead, a sequence, choice or option
  of rigid expressions, a repetition of a rigid expression with an upper bound, a
  repetition without an upper bound that has the run bound or the region bound,
  and a call of a rule
  that is not recursive and whose body is rigid. A `#recover`, an attributed
  expression, an Operators Rule and a stream are not rigid.

  For example, in `main = (n ws)* $$`, `n = double / int`,
  `double = [0-9]+ "." [0-9]+`, `int = [0-9]+`, `ws = [ ]*`, each `[0-9]+` is a
  bounded scan, so `int` reading again what `double` read costs one more pass.
  Memoization alone gives no such bound: it counts the evaluations at one
  position, and a run has many positions. `[0-9]+` in `(t "y" / t "z" / .)*` with
  `t = d "x"`, `d = [0-9]+` is memoized and quadratic, since `.` extends the run
  and starts it at every digit. Nor does a bound on the run suffice:
  `sp = (" " / "\t")+` in `e = "a" e (sp "!")? / "b"` is evaluated once for each
  level of the recursion at the end of the same nest, which is quadratic on `a`
  n times, `b` and n spaces when the parse builds the value of `sp`: its
  minimum is 1, so it is no scan-only rule, and each of those walks evaluates
  its first iteration and then takes the record of its run, copying the
  recorded rest of the list behind its first element. A parse that builds no
  value for it, such as Recognize, copies nothing and is linear. With
  `sp = [ ]*` instead, `sp` is a scan-only rule below, and the records of its
  scan site answer all but a constant number of those evaluations, so the
  grammar is linear.

  The classifier decides both bounds, as it does the conditions, on the
  [cost view](#cost-view) of the rule bodies, a rewriting that keeps
  what they match and keeps their cost within a constant factor, apart from the
  values that actions build from a value that the view reshapes
  ([Cost View](../proofs/cost-view.md); Lemma 18 of the
  [linear cost proof](../proofs/linear-cost.md) covers those values and the
  run-time errors of the actions that build them),
  with the memoized rules and the left-recursion cycles of the grammar as
  written.
- A **unit** is an expression after whose failure the parser continues at the
  position where the unit started: an alternative of a choice other than the
  last, one iteration of a repetition, the expression of an option, the
  expression of a lookahead, which is abandoned whether it matches or not, the
  base of a `#recover`, and, in an Operators Rule, each operator part together
  with its right operand and each `operand` item other than the last. A unit
  fails when something inside it fails, including a later part of its own
  sequence and a rule that it calls.
- A **growing unit** is a unit that can evaluate a left call, directly or
  through calls of rules of the cycle, before it examines the input, such as
  the alternative `E "+" T` in `E = E "+" T / T`. What comes before the left
  call on such a path examines no input there: a predicate, as in the
  alternative `{ok} E "!"`, or a call of a rule off the cycle that can match
  without examining the input, as `Z` in `Z E "!"` with `Z = ""`. A unit that
  examines the input before its left call on every path, such as
  `("y")? E S "q"` or `Z E "!"` with `Z = "z"?`, is not a growing unit. A unit
  that can examine the input before its left call on some paths and not on
  others, such as `({ok} "z")? E "!"`, is checked as both, as a growing unit
  and as an alternative that is not growing. A unit that follows something
  that can match nothing can be reached in both ways, such as
  the alternative `E` in `E = "y"? (E / "z") "q" / "x"`: without the `"y"` it
  is a growing unit, and after the `"y"` its call is at a new position, where
  it reads no seed. The same holds when the part that can match nothing
  is before a call of the unit's rule, in the body of the rule
  that calls it, as for `f` in `r = "y"? f "q" / "x"; f = r / "z"`, or before a
  call of a rule that reaches it through left calls. Such a unit is checked as
  both, as a growing unit and as an alternative that is not growing. In each step of a growth after
  the first, the left call reads the seed, and the unit examines the input
  from the end of the seed. In the first step, the left call fails before the
  unit examines any input, and the unit fails with it when it reaches the
  leader only through expressions that fail when it fails and through choices
  whose later alternatives cannot succeed without their own left call, in its
  body and in the rules of the cycle on the way, and not through an option, a
  repetition, a negative lookahead or the base of a `#recover`, which go on
  after the call fails,
  as `add` in `expr = add / term; add = expr "+" term`. Otherwise, as through
  `F` in `E = F "+" X / Y; F = E / M` or through the group in
  `E = (E "z" / M) "+" X / Y`, the unit can go on at its start after a path
  through its left call fails, in the first step and in every later one, and
  match `M` and continue after it. Such a unit is also checked as an
  alternative that is not growing, on the paths that go on at its start in
  this way, from there, against the later alternatives of its choice. A body of a leader is evaluated only in the
  steps of its growth, and in the first step its own left calls read the
  failed seed, so for a unit of a leader this check follows only the paths
  that examine the input before a left call of that leader, from there.
  A left call of another leader of the cycle counts here as examining the
  input, and the check follows the path from that call: the call starts a
  growth of that leader or reads the result of one, and can match in the
  first step, where only the left calls of the leader itself read the failed
  seed.
  For a unit of a leader that contains a scanning source, those paths must
  also be committing against the later alternatives at their own start: no
  later alternative can begin with a character with which one of the paths
  can begin, unless the words of the paths exclude it. Here no shared call or
  literal is removed first, and a path counts whether or not it contains a
  scanning source. A path that can match without consuming input matches at
  any character, so it begins with every character, whatever its lookaheads
  examine: in `E = ((E [x]* / "") !";" / "x" F) "x"; F = E ","` the path
  `"" !";"` matches at an `x`, which `"x" F` can then consume, though the
  lookahead examines only `;`. In a later step, the unit can fail after it read the seed,
  and the step goes on to the later alternatives at the position where the
  rule grows; when one of the paths matched there in the first step, the
  first step did not evaluate them. A later alternative that consumed the
  character there would evaluate, at the positions after it, what no step
  evaluated before, as `"x" F` does in
  `E = (E [x]* / "") "x" / "x" F; F = E ";"`: on `x` n+1 times and `;` n
  times, each such step starts a growth of `E` at the next position, whose
  own later step scans the rest of the `x` again, so the cost grows as n^2,
  although the path `"x"` that goes on at the start contains no scanning
  source and shares its literal with the later alternative.
  A unit of another rule of the cycle whose paths can go on at its start in
  this way is checked as an alternative that is not growing on all its
  paths, those through its left calls included, and not only on the paths
  that go on at its start: in a later step of the growth its left call
  reads the seed, the unit can fail after it, and the later alternatives of
  its choice then run at the position where the rule grows. Moving the unit
  of the example above into such a rule keeps the cost n^2, as in
  `E = F; F = (E [x]* / "") "x" / "x" H; H = E ";"`. A unit of another rule of the cycle is checked as an alternative that
  is not growing also when a call that is not a left call, or one after
  something that can match nothing, evaluates its rule,
  directly or through left calls of rules of the cycle other than leaders:
  that call evaluates the unit once more, outside the steps, where the leader
  that its left call reaches grows and gives its final result. In a cycle with
  more than one leader, a path of a unit of another rule of the cycle through
  a left call of a leader also goes on at its start, since the growth that
  evaluates the unit can be one of another leader, where that call starts a
  growth of its own instead of reading the seed, so the unit is then checked
  as an alternative that is not growing on all its paths.
- The **continuations** of a unit are the expressions that the parser can
  evaluate next at the position where the unit started:
  - for a growing unit, each later alternative that the same step can evaluate
    after it and that can make a left call before it consumes input, from that
    call, which also starts at the end of the seed, and what follows the
    calls that start the growth, at the end of the seed. A later alternative
    counts whatever it examines before the left call, at the position where
    the rule grows: it need not be a growing unit. In
    `E = E R "!" / &"x" (E "a" / "x"); R = R "a" / "a"`, on `x` and `a` n
    times, every step evaluates `R` to the end of the input, fails at the
    `"!"`, passes the lookahead and extends the seed by one `a`, so the cost
    grows as n^2. Its left call can also follow an option or a call that
    matched nothing, the choice itself in the same body, when the later
    alternative can match nothing, as in `E = (E R "!" / "") (E "a" / "x")`, or
    the end of the body of a rule of the cycle other than a leader, after the
    calls of that rule. When a left call of the cycle is in a lookahead or a
    repetition there, a repetition with a fixed count as in
    `(E "b") #repeat(2)` included, or in another expression that the
    classifier does not follow, the grammar is not classified. A call that
    starts the growth is a call of a leader of
    the cycle that is not a left call, followed by what follows it, and a call
    of another rule of the cycle that is not a left call, followed by what
    follows the left calls of leaders that its body reaches through left calls
    of rules of the cycle and then by what follows the call. Such a left call
    of a leader starts the growth when that call evaluates it, and reads the
    seed only in the steps of a growth, so at the end of the body of a leader
    what follows the growth continues after it too. In a cycle with more than
    one leader, a left call of a leader in the body of another rule of the
    cycle, followed by what follows it, is also a call that starts the growth:
    in a step of another leader it starts one, and the step goes on where that
    growth ended. In `S = Q "a" / "z"` with `Q = Q R "!" / S "b" / "x"` and
    `R = "a" [ab]*`, on `z` and `ab` n times, each step of `S` grows `Q`,
    whose first alternative scans the rest of the input and fails, and `S`
    then goes on with the `"a"`. What follows a call
    that starts the growth continues at the end of a rule body through every
    call of the rule, the reads of the seed included: when that call lies in
    the body of a leader of the cycle, as `"(" e` in
    `e = e R "x" / "(" e / "."`, the end of that body is followed by the
    next step of the leader's own growth, which reads its seed there. A
    later alternative that succeeds after its left call ends the step with a
    longer result, which the next step reads as the seed, so at the end of a
    rule body it continues through every call of the rule, the reads of the seed
    included: as in `A = A S [^!]* "!" / A S / "n"`, the next step can scan
    again, from the end of the new seed, the input that the unit examined. What
    the step evaluates after the unit fails runs at the position where the rule
    grows, and condition 3 covers its cost. When the left call fails in the
    first step, that evaluation is the one of the first step after the same
    failure, except that the left calls of later alternatives read the seed, so
    unless an alternative succeeds after such a call, the step ends where the
    first step ended, at the end of the seed. Otherwise the check as an
    alternative that is not growing, at the start of the paths that go on there
    for a unit of a leader, keeps the later alternatives from consuming the
    character at the position where the rule grows, so the step again ends no
    farther than the seed. Either way the growth ends with the seed and the
    parser continues at its end;
  - for any other alternative, the later alternatives of the choice, unless
    every way in which the alternative can fail lies after a `#cut` in it;
  - for an iteration, an option or a lookahead, what follows the repetition,
    option or lookahead, through the ends of the enclosing expressions and, at
    the end of a rule body, through every call of the rule;
  - for the base of a `#recover`, its skip expression, followed by what follows
    the `#recover`;
  - for a unit of an Operators Rule, the other operator parts and `operand`
    items that the rule can try at the same position, each followed by what
    the rule tries after it (the right operand of an infix or prefix operator
    part, then the operator parts that the rule tries after an operand, then
    what follows the Operators Rule expression), and what follows the
    Operators Rule expression. For a unit that cannot fail (condition 2 below),
    what follows the Operators Rule expression and, when its operator part
    overruns (condition 2), the other operator parts of its round, each
    followed by what the rule tries after it. A later `operand` item that succeeds through
    the memo answer of a call that the failed one made ends where that call
    ended, so what follows it there is part of the continuation, as for the
    later alternatives of a choice. The Operators Rule **nests** when it has a prefix
    operator part or a right-associative infix one, whose right operand applies
    operators of its own level, or a call from the rule that nests at one end
    (below), such as the call of `x` in an operand `"(" x?` of `x`, which parses
    the rule again at the end of an operand or an operator part. An inner level
    can then end where every enclosing operator part or operand ends. The
    enclosing levels take the settled outcome of the inner level there, and the
    failure of a right operand that it parsed, and examine nothing again
    ([Expressions That Repeat Cost](#expressions-that-repeat-cost)), so the
    operator parts that they would try after an operand are no continuation. An
    Operators Rule without an infix or a postfix operator part tries nothing
    after an operand or after the application of a prefix operator and
    evaluates no `skip` there, so a chain of its prefix operators does not
    evaluate the `skip` again at each level.

  Unless a condition says otherwise, as condition 5 does for the reads of the
  seed in the body of R, at the end of the body of a leader every continuation,
  and every path that a condition below follows, goes on after every call of
  that leader, the left calls that read the seed included, whether or not it
  entered the body through one of them: the end of the body ends one step of the growth, and the next
  step goes on after its read of the seed.
- The **first characters** of an expression are the characters with which an
  evaluation of it can examine the input beyond its start position: those it
  can consume first, and those that every lookahead it can evaluate before it
  consumes input can consume first, through rule calls. The first characters
  of the continuations include, where a continuation can match without
  consuming input, the first characters of what follows it. The first
  characters of a growing unit, compared with its own continuations, and of an
  alternative that is a continuation of a growing unit, are those of the part
  after its left call. As a continuation of a unit that is not
  growing, a growing unit examines the input from that unit's start, through
  the seed.
- An expression **can match nothing** when its form allows it, whether or not
  an evaluation of it ever succeeds without consuming input. This holds of
  `""`, `_`, a lookahead, a predicate, an option, a cut, an anchor, a literal
  marked `#missing`, a repetition with a minimum of 0, or of 1 and an
  expression that can match nothing, a sequence whose parts all can, a choice
  with an alternative that can, an Operators Rule with an `operand` item that
  can, a call of a rule whose body can, and a group, a capture, a `#recover`
  or any other wrapper whose expression can. A character class, `.`, a literal
  that is not empty and not marked `#missing`, a repetition with a minimum of
  2 or more, and a `_|_` of the normal view cannot: the first iteration that
  consumes no input ends a repetition and counts once
  ([Repetition](../language/parser-expressions.md#repetition)), so
  `("q" / "") #repeat(2,)` needs input. The rules whose calls can match
  nothing are the least set closed under these clauses, so a call of
  `Q = Q "q" / "q"` cannot. So `{ false }`, `!""` and `("a" / "") &"a"` can
  match nothing, although no evaluation of any of them succeeds without
  consuming input.
- A unit and a continuation **share** a call when, at the position where the
  unit starts examining the input, both evaluate the same call before
  anything else that examines the input, directly or as the first thing that
  the bodies of the calls they start with evaluate: a call of the same rule with the
  same level restriction, or with none in both, of a rule that reads no
  variable and that is memoized at each of the two calls or calls no rule,
  itself included, as the grammar writes it ([Cost View](#cost-view)). Only the
  shared call must read no variable: the calls whose bodies the unit and the continuation evaluate on the way to it may be
  calls of rules that read variables, since what those bodies evaluate before
  it examines no input and the result of the shared call does not depend on
  the values of the variables. In `main = A "!" / B ws "y"`, with
  `A = Y { v == 1 } ws "x"`, `B = Y { v == 2 } ws "x"` and `Y = "a"+`, the two
  alternatives share the call of `Y`, and after it the calls of `ws` and the
  literal `"x"`, although `A` and `B` read `v`. A continuation that goes on through the end of a rule
  body goes on through every call of the rule, so it shares a call only
  when, through each of them, it evaluates the call before anything else
  that examines the input or examines nothing more there, as at the end of
  the expression of a lookahead or of the parse and at a check for the end of
  the input; a lookahead or a dead symbol (below) there examines the input,
  and a predicate (`{ ... }`) there examines nothing and is passed over. In `main = Y "b" / B`, with
  `B = Y ws "x"` and `Y = "a"+ (ws ";")?`, the option in `Y` shares no call with
  what follows it, which is `"b"` through one call of `Y` and `ws "x"`
  through the other. A unit that decides every one of its continuations
  (below) is compared with each of those ways on its own, and can be
  committing without a shared call. A rule memoized in every parse is memoized at each of its
  calls, and a rule of a left-recursion cycle other than a leader at a call
  that is not a left call. A call of a rule of a left-recursion cycle is
  shared only when the two calls lie in the same growths of that cycle:
  neither is reached through a call of a rule of the cycle that the unit or
  the continuation starts with, nor after leaving the body of a rule of the
  cycle. Inside the expression of a lookahead, a left call of a leader that
  reads the seed of its growth at the position is not shared with what
  follows the lookahead: it is compared as a call that is not shared. The
  call has the same result in both: the memo answers it the second
  time, or, for a leader in a context of growths, it grows again or reuses
  a memoized result or one kept in its context, or the rule
  repeats only its own scan, so the continuation pays for it at most what the
  unit paid. In the same way the two share a literal
  that is not empty when every path of both that examines the input begins
  with it, and the literal has the same case sensitivity in both: both consume
  it or both fail where they begin, so the calls after it are made at the same
  position in both. Below, a shared literal counts among the shared calls. A
  path that comes back, before it examines the input, to a call of a rule whose
  body it has entered there, as through the left calls of a left-recursion cycle,
  begins with no call and no literal, so a unit or a continuation with such a
  path shares none that the path has not passed before.
  Calls of one rule with different level restrictions, such as `e` and
  `level(e, hi)`, are different calls with different results. An
  Operators Rule evaluates its `skip` before anything else at its start,
  before an operand or a prefix operator part, and continues at the same
  position when the `skip` does not match, so the call that its `skip`
  evaluates first is a call that a rule whose body is the Operators Rule
  evaluates first. This holds for a body that is the Operators Rule alone or
  under attributes other than `#recover` and `#missing`, which change what
  the parser does when the body fails. Because the parser continues when the
  `skip` does not match, a `skip` that cannot match nothing is
  optional wherever it is tried, before an operand or an operator part, and
  the first characters there include those of what follows it. A call
  of any other rule is not shared, because evaluating its body again also
  evaluates again the units inside it, at every level of a recursion.
  A call of a rule that is not memoized at the call and contains a scanning
  source is not shared either when the continuation reaches it after the end
  of a rule body, in what follows a call that **nests at one end**, or after
  an operand of an Operators Rule that nests, unless the rule is a **scan-only
  rule**: it reads no variable, calls no rule, contains no `#recover`, Operators Rule or
  `#stream`, and each of its scanning sources is a
  [scan site](#scan-sites) or a [run site](#run-sites) free of the
  environment with a minimum of 0 whose expression has no repetition without
  an upper bound. Evaluating such a call again at a position costs at most a
  constant once the walks of its sites from there are recorded. For a scan
  site that takes at most three walks from each position in each mode,
  inside or outside lookaheads and with or without a value: two that turn the
  site hot and one that records. For a run site it takes at most five walks
  from each position inside lookaheads and five outside: two that turn the
  site hot, one that marks the position visited, and one that records for
  each kind of walk, with or without values. A later walk from the position
  then takes the record of the position before its first iteration, and so
  copies no recorded elements behind its own; with a higher minimum, a walk
  that builds values would take a record after its first iterations and copy
  the rest of the list. A call nests at one end when
  the evaluations of its caller can nest through it without a bound, each in
  the call of the one around it, with all of those calls ending where the
  innermost one ends. A call `t` of a rule `Y` from a rule `Z` of its
  recursion does so when `Y` is in the smallest set of rules of the
  recursion that contains `Z` when what follows `t` can match nothing, each rule that calls
  a rule of the set at a call that what can match nothing follows, and each rule with a unit
  that condition 2 below checks and a continuation that share calls, as below or as the comparison of a
  decided unit passes them alike, one of which, in the unit, is `t` itself
  or a call in the body that `t` evaluates, which the unit reaches by
  looking through `t`, after which the continuation can reach the end of the rule body without
  consuming input. When the continuation has left that body before the
  shared calls, through its end and a call of the rule, the rule in the set
  is the one in whose body the continuation is at the shared calls, whose
  evaluation contains that of the unit, if the continuation can reach the end
  of that body. A step of a growth after the first that condition 2 checks is
  such a unit, with the first characters and the continuations that condition
  2 gives it; its continuations follow the calls that start the growth, so
  they have always left the body of the leader, and the rule in the set is the
  one in whose body the continuation is at the shared calls. The last case is a **restart**: in
  `e = "(" (e R "x" / e) / "."` with `R = [ ]*`, the alternative `e R "x"`
  fails after its call of `e` ended at a position, and the alternative `e`
  ends `e` at the same position through the memo answer of the same call,
  so every level of the nesting ends there and scans the spaces in `R`
  again. In `e = "(" f e / "."` with `f = (e R "x")?`, the option fails in
  the same way, `f` ends, and the call of `e` after `f` ends `e` at that
  position: `e` is in the set. The other units add nothing: a unit that can fail only before its
  scanning sources have examined input has evaluated none when it fails, so
  neither `t` nor a call that it looked through contains one, and since each
  rule of the recursion of `t` calls the rule of `t`, no rule of the
  recursion contains one either, and a nesting through `t` repeats no scan.
  A left call from a rule of a left-recursion cycle to a rule of the same
  cycle nests at one end too when a call of a rule of that cycle does: each evaluation of a leader
  of the cycle that ends at a position grows there, and the next step of its
  growth evaluates what follows the left calls there again, after its seed,
  as `R` in `e = e R "x" / "(" e / "."`. Each of the nested evaluations that
  ends at the position then evaluates the call there again: in `e = "(" e? (ws ")")?` with `ws = [ ]*`, the
  option at each level fails after `ws` and the option of the level around it
  evaluates `ws` again over the same spaces, so the continuations together pay
  for the call once for each level. The same holds when the continuation
  reaches the call there after other calls or literals that the two share, as
  `ws` in `e = "(" e? ("x" ws ")")?`, where each level matches `x` again before
  it scans the same spaces, and in `e = "(" m e? (m ws ")")?` with `m = mx`,
  which calls a rule and is therefore memoized, where each level matches `m`
  again, from the memo once its entry is stored, and `ws` scans the spaces
  again. Each of these is what the walks cost without records. `ws = [ ]*` is a
  scan-only rule, so the call is shared all the same, and with the records that
  [Classification](#classification) requires, all but a constant number of the
  evaluations of `ws` at the position take the record of its scan site; with
  `ws = (" " / "\t")+`, which is not scan-only since its minimum is 1, a
  walk that builds a value copies the recorded rest of the list behind its
  first element, so the cost is quadratic when the parse builds values; a
  parse that builds no value for it is linear.
- A unit is **committing** when, for each of its continuations, the first
  characters of the unit and of the continuation are disjoint after the calls
  that the two share are removed from their starts, one after another, each
  at the end of the one before. At most sixteen are removed: when the two
  share more, what remains after sixteen is compared, and it begins with a
  call that both evaluate. The removal also stops at a shared call that the
  continuation evaluates again with a cost that nothing bounds, which then
  begins what remains of both. After
  a committing unit is abandoned, nothing that the parser evaluates next
  consumes the character at which the unit and the continuation part, so
  nothing starts again inside the input that the unit examined after its
  shared calls, and the shared calls are not repeated beyond their own cost.
  A unit is also committing for a continuation when no scanning source
  remains in it after those calls are removed: its scanning sources lie
  entirely inside the shared calls. The input that the unit examines beyond
  the shared calls, apart from what bounded scans examine, is then bounded by
  the other conditions, as for a unit without a scanning source, and the
  continuation pays for the shared calls no more than the unit paid, so a
  restart repeats no scan but a bounded one, whose iterations at each position
  are a constant however often it restarts.
  A copying operation costs the size of what it copies, which the captures it
  reads can hold from before the character at which the two part. So a unit is
  committing for a continuation in none of these ways, nor by its words
  (below), when both **repeat a copy**: a copying operation that is a scanning
  source stands in both after a shared call, in both it can read a capture
  that holds input of a shared call, and in one of them it can be evaluated
  before input is consumed after the last shared call, as one between two
  shared calls is. In `r = "a" r? (x:w &{text($x) + "y" == "q"})?` with
  `w = [b]+`, followed by `w`, the levels of `r` end at one position, and each
  copies there the text that the memo gives to all of them, so the cost grows
  as n^2, although no level examines input after `w`. The operation stands in
  the unit or in the continuation where a rule between them, an option or a
  lookahead holds it, and the action of a rule stands after the body of the
  rule and an inline action after its expression. A shared literal is a shared
  call here too. A capture holds the input of a shared call when the call is
  evaluated inside it, also where the operation reaches that input only through
  results that the capture holds: a capture in a rule that the captured
  expression calls, as `$z.$x` with `z:n` and `n = x:w`, or the result of a
  growth, which holds the seeds of its steps. An operation that both can
  evaluate only after they consumed input there is evaluated by at most one of
  them, since the characters at which they part differ. In
  `main = (x:w &{text($x) + "y" == "q"} "a" / w "b") $$` the later alternative
  evaluates no copy, and the first is committing. This holds for each path that
  the comparison follows, also for the paths that take the place of one that
  enters the growth again (below), up to where such a path ends.
  A unit is also committing for a continuation that its **words exclude**. The
  word of a path of a unit is the text with which the path begins after the
  shared calls, through groups, captures, discarded expressions `-e`,
  `#atomic`, actions, choices and calls of rules that read no variable and
  have no level restriction: a case-sensitive literal `w` that is not empty,
  optionally followed by a negative lookahead `!Y`, where `Y` is a character
  class or a call of a rule whose body is one, as in `"let" !idchar`. Every
  path of the unit must have a word. A unit that fails within a word examines
  no more of the input than the word and the character after it. After a unit
  matches a word, the input at its start begins with `w`, followed, when the
  word has `!Y`, by a character outside `Y` or by the end of the input.
  A word excludes a continuation when every path of the continuation,
  evaluated at the same position on that input, fails, examines nothing more,
  or evaluates a negative lookahead `!K` where `K` is known to match, before
  it reaches the end of `w`. Such a `!K` does not end a path that has
  entered, through a call at the same position, the body of a rule of a
  left-recursion cycle: the lookahead then guards calls of the cycle that the
  parse does not evaluate there, and the continuation is not excluded. Along
  a path, an expression that cannot examine
  the next character of `w` and can match nothing is passed
  over, and one that cannot match nothing fails there; a
  literal, a character class or `.` consumes the characters of `w` that it
  matches, and a literal fails where it differs from `w`; `!K` where `K` is
  known to fail is passed over. A call of a rule that reads no variable and
  has no level restriction stands for the paths of the body of its rule, or,
  when that rule is an Operators Rule, for the paths with which it begins.
  Any other call, a positive lookahead, a `#recover` or a `#missing` that
  can examine the next character of `w` leaves the continuation not
  excluded. So does a continuation whose paths these steps do not end within
  a bound on their number that depends on the grammar alone, as when a path
  comes back to a call of the same rule through the left calls of a
  left-recursion cycle; the bound may leave a long path not excluded. Nor is
  a continuation excluded when, before the end of `w`, it can evaluate a
  copying operation that the unit can evaluate too: the word does not bound
  what that copy costs. In `main = (k n "!" / n "?") $$` with `k = "aa"` and
  `n = x:(k "a"? "c"*) &{text($x) + "y" != "q"}`, the word of the first
  alternative after the shared `k` is `aa`, and the second evaluates the
  predicate before the end of that word, on a capture that begins with `k`.
  `K` is evaluated only when it is a choice of
  case-sensitive literals that are not empty, or one such literal, optionally
  followed by a negative lookahead of a character class, reached through
  groups, captures, `#atomic` and calls of rules that read no variable and
  have no level restriction, with no predicate, other lookahead, cut,
  `#recover`, action or level restriction in it. Such a `K` does not depend on
  how the parser reaches it. Its literals are tried in order against the rest
  of `w`: a literal that differs from it fails, the first that matches
  decides, and one that `w` ends inside of leaves `K` unknown. The lookahead
  of `K` is evaluated on the next character of `w`, or, at the end of `w`, it
  is known to succeed only when it has the same characters as `Y`. So
  `ident = !keyword [a-z]+`, with `keyword = ("if" / "let") !idchar`, is
  excluded at the start of a unit that begins with `"let" !idchar`, and a
  continuation `"=" !"="` at the start of an operator part `"=="` with its
  right operand.
  A unit that is not a lookahead is also committing when it **decides**
  every one of its continuations; one that decides some of them and commits
  against the others in the ways above is not. A **path** of an expression is a sequence of symbols, each a
  call, a literal, a character class, `.` or a lookahead, and the paths of
  the expression are such that every evaluation of it, whether it succeeds
  or fails, passes the symbols of one path in order, each starting where
  the one before it ended, until it fails or has passed them all. So the
  paths cover the evaluations that fail as well as those that succeed:
  `"a" W &"b" [a-z]* "c"` never succeeds, since `[a-z]*` consumes the `c`,
  but its path is still those symbols, and an evaluation that fails at
  `"c"` has examined the input that `W` and `[a-z]*` consumed. An expression
  that is not looked into, such as `#recover` or an Operators Rule, ends the
  path without deciding anything. A `_|_` of the normal view, such as the one
  to which it reduces `!"b" "b"`, is a **dead** symbol and ends the path too.
  A predicate (`{ ... }`) examines nothing and is passed over, even one that
  no evaluation passes, such as `{ false }`; it is not a dead symbol. Under
  the strict conditions (below), one with a copying operation that is a
  scanning source ends the path instead. The
  evaluations that fail at a dead symbol follow the paths that end there, so
  a unit that never succeeds has the paths of what it evaluates before it
  fails, and these must part like any other. The unit decides the continuation when
  every path of the unit, compared with every path of the continuation from
  their common start, passes symbols that both evaluate alike and then
  **parts** at a decisive symbol that at most one of them can pass, within
  three symbols: the symbols passed alike and the decisive one together, or,
  under the strict conditions (below), when the path of the unit has no
  symbol left after those that it passes alike or passes over. A path that
  ends at an expression that is not looked into, or at a symbol that the
  strict conditions make end it, decides nothing unless it parted before. Two
  symbols are alike when they are calls of one rule that is not on a
  left-recursion cycle and reads no variable, or reads variables and is called
  with the same variables on both sides, equal literals, equal character
  classes or `.`, calls of one trivia rule (below), or two repetitions
  written alike whose expressions call only rules that are on no
  left-recursion cycle and read no variable, or read variables and are
  called with the same variables on both sides, and contain no predicate,
  binding, cut, `#recover`, `#missing`, `@error`, `@diagnostic` or Operators
  Rule, so that each has one result at a position. A literal that is a
  prefix of the other, literals that are equal up to case, overlapping
  character classes, and a literal and a class that contains its first
  character are passed by the characters that they have in common, each step
  counting as one symbol; a call that is not alike stands for the paths of the
  body of its rule, each of which must part. A call of a rule of a
  left-recursion cycle stands for no paths, here and in the form of `!K` below:
  unless it is the decisive symbol, the unit decides nothing on a path that
  reaches it. Every decision expands calls
  finitely: where the expansion of a call comes back to a call of the same
  rule, directly or through other calls, the comparison stops there and the
  unit decides nothing on that path.
  The decisive symbol is one on each side that cannot both match at the
  position: two symbols that are **disjoint**, which means that neither can
  match nothing and that no character is a first character of
  both, two literals of which neither
  is a prefix of the other, or two character classes with no character in
  common; a negative lookahead `!K` on one side that the rest of the other side
  must match, in the form below, or a positive lookahead `&K` on one side
  whose expression and the
  next symbol of the other side are disjoint, so that a lookahead `&K` whose
  `K` can match nothing, such as `&{ true }`, `&{ false }`, `&""`, `&(!"")` or
  `&(("a" / "") &"a")`, decides nothing (a nested lookahead such as
  `&(&"q")` is first reduced to `&"q"` by the normal view); a dead symbol on one side; or, in
  the continuation, the end of the parse, which costs a constant. A symbol at
  which neither side can go on is not decisive: the two do not part where each,
  before it consumes more input, reaches a dead symbol, a symbol that no
  input matches, a negative lookahead `!K` that the rest of its own path must
  match, or a positive lookahead `&K` whose expression and its own next symbol
  are disjoint. So a path of the unit never parts from its own copy, which the
  continuation reaches through a left call of the rule of the unit: in a
  growth that call reads the growing result instead of evaluating the copy,
  while each step of the growth evaluates the unit again.
  The rest of a side must match `K` only in this form. Through groups and
  through calls of rules that are not on a left-recursion cycle and make up
  the whole expression, `K` is a choice, or a single alternative, and one of
  its alternatives, `A`, is a sequence of calls, literals, character classes
  and `.`, through groups, captures, discarded expressions and `#atomic`. No
  alternative of `K` before `A` has a
  [cut](../language/parser-expressions.md#cut) that commits the choice, a cut
  in the skip of a `#recover` included: an alternative that fails after such
  a cut fails `K` without trying `A`.
  Every path of the rest of the other side passes the symbols of `A` in
  order: a literal of `A` by literals of the same case sensitivity that it
  begins with or that begin with it, a class of `A` by a class that it
  contains or by a literal whose first character it contains, `.` by `.` or
  by a literal, and a call of `A` by an alike call that is cheap (below). A
  call or a repetition of that side that does not pass the symbol of `A` at
  hand stands for its paths, each of which must pass the rest of `A`: a call
  for the paths of the body of its rule, and a repetition for no iteration
  when its minimum is 0 and for one iteration, after which the path of a
  repetition that can repeat ends, so that the iteration must pass the rest
  of `A`. So `[x]? [x] [x]` passes `[x] [x]`, while `[x]* [x] [x]` and
  `[x]+ [x]` do not. A lookahead of that side is passed over when it contains
  no scanning source.
  The check expands calls finitely, as every decision does: where the expansion comes
  back to a call of the same rule, `!K` decides nothing on that path. The rest of
  the other side then matches only where `A` matches. When `!K` is on the side
  of the unit, which alone evaluates it, `K` contains no scanning source, and
  neither does a negative lookahead that a path of the unit passes before it
  parts; when `!K` is on the side of the continuation, the alternatives of `K`
  before `A` contain no scanning source, as a lookahead that only the
  continuation evaluates contains none, and no call of `A` that the unit passes
  alike contains a scanning source: where the continuation reaches a copy of the unit through
  a left call, each step of the growth evaluates the unit again, and the
  scan of such a call would repeat in every step.
  So `!("c" L "y")`, with `L` a recursion of its own, decides nothing against
  `"c" W "y"` with another rule `W`: no symbol of that side passes the call of
  `L`.
  The strict
  conditions make what the continuation evaluates again bounded:
  - every symbol passed alike is **cheap**: evaluating it again where the unit
    evaluated it costs the continuation at most a constant or what the unit
    paid for it there. An expression without a scanning source is cheap, as is
    a call that the memo answers, a call of a rule that calls no rule as
    the grammar writes it, which repeats only its own scan, and a call of a rule
    whose body is cheap in all its parts, where the rule is not on a left-recursion cycle, the call has
    no level restriction, and a call of the same rule met again while that
    body is checked is not cheap. Nothing else is cheap. A call of a rule
    that reads variables is cheap only where both
    sides have the same variables, which holds until either side passes a
    predicate that binds a variable or the end of a rule body that binds. A
    call that the memo does not answer and that contains a scanning source is
    not cheap when the continuation reaches it after the end of a rule body,
    in what follows a call that nests at one end, or after an operand of an
    Operators Rule that nests, unless it calls a scan-only rule (which reads no variable);
  - an option, choice or repetition that a path passes is looked into only
    when it has no scanning source of its own and all its parts are cheap;
    otherwise it ends the path, as an expression that is not looked into
    does. One whose parts are cheap only with the same
    variables is looked into only where both sides still have them. A
    lookahead is not looked into: one that the unit passes before it parts
    contains no scanning source, and one that only the continuation evaluates
    contains none either (below);
  - a lookahead that only the continuation evaluates, or an alternative of it
    before the one that the unit's match implies, contains no scanning source:
    it has none of its own, and no call in it reaches one, directly or through
    the rules that it calls. That the parse memoizes the rule of such a call is
    not enough: the memo answers the call at one position, and units that nest
    through a recursion each evaluate the lookahead at their own start, over the
    same input. In `E = "(" E "c" / &M "[" / "b"` with `M = "(" [(b]* X`,
    `X = "d"` and a second call of `M` elsewhere, on `(` n times and `b`, each level
    fails in turn and its second alternative walks the repetition of `M` from
    its own position, so the cost grows as n^2;
  - a predicate or a binding whose copying operation is a scanning source
    ends the path, as an unbounded repetition does, instead of being passed
    over, and so does an inline action with such a copy, after its
    expression: the copy can examine as much input as the path consumed
    before it, which the cheap symbols do not bound. An action at the end of
    a rule body, or an action of an Operators Rule, with such a copy ends the
    path where it leaves that body or an operand of the rule, and where a
    call of the rule stands for the paths of its body. The end of the parse
    after the start rule is the exception: the action of the start rule runs
    there once.

  A **trivia rule** is a rule whose body is a greedy repetition `X*`, atomic or
  not, where `X` cannot match nothing, and that neither it nor
  a rule that it calls runs an action or contains `#recover`, an attributed
  expression, a stream, an Operators Rule or a call of a left-recursion cycle,
  whose body binds no variable that it reads and has no `#cut` of its own. A
  call of it always succeeds, and the position where it ends depends only on
  the position where it starts and the variables that it reads, so two calls at
  one position with the same variables end alike, and they are passed without
  counting toward the three symbols. A call that follows a call of the same
  rule across symbols that consume nothing, with no predicate that binds a
  variable between them when the rule reads variables, starts where the first
  one ended, where `X` fails again, so it matches nothing and is dropped from
  the path. The dropped call costs a constant only when `X` has no scanning
  source, so it is not dropped otherwise.

  After a unit that its continuation decides is abandoned, the continuation
  evaluates again only cheap symbols before it parts. At the decisive symbol it
  does not consume the character at which the two part, fails within a cheap
  lookahead, or ends the parse, and a unit that ends after cheap symbols
  examined no more than the continuation evaluates again at their costs.
  Nothing then starts a scanning source again inside the input that the unit
  examined beyond the cheap symbols that both evaluate alike.
- A path of a later alternative of an alternative of a rule of a
  left-recursion cycle **enters the growth again** when it reaches a left call
  of a leader of the cycle before it examines the input, directly or through
  left calls of other rules of the cycle, as the last alternative `a` does in
  `c = "(" c ")" "y" / "(" c ")" "z" / a` with `a = c "+" / "n"`. The call of
  the leader examines nothing that the alternative examined: while a growth of
  the cycle is in progress at the position, it reads the growing result, and
  otherwise the memo answers it after the growth there has ended, or it starts
  that growth, once for each position. Each step of that growth evaluates the
  bodies of the cycle again at the position, the alternative included. The
  alternative is committing for such a path when all of the following hold:
  the alternative makes no left call of the cycle and evaluates its scanning
  sources only inside calls that are memoized at the call and read no
  variable; when what comes before the alternative in its rule can consume
  input, no predicate or binding in the alternative reads a capture that
  begins there; the bodies of the rules of the cycle evaluate in the same way
  every scanning source that they can evaluate before a left call of a leader
  that they always evaluate, at positions that are the same in each step; and
  what follows the call of the leader, through every call of a rule whose body
  it ends, up to the end of the parse, contains no scanning source. The steps
  after the first then find those calls in the memo, and what follows the
  call examines a bounded amount of the input. Without the condition on
  captures the alternative could make other calls in the growth than before
  it: in `X = c:"#"? (("c" &{$c != nil})? V ")" / R "+")` with
  `R = "n" / X "*"`, `V = "c" W / "b" X`, `W = S S` and `S = [-cb#]*`, the call
  of `X` at the `#` of `#c` calls `V` after the `c`, and the call at the `c`,
  which the growth of `R` there makes, calls `V` at the `c`. Otherwise the path is compared
  as any other.
  When the path is left out, its paths through the bodies of the rules of the
  cycle take its place. They follow each call of a rule of the cycle that they
  reach before they consume input into the body of its rule, the call of the
  leader included. A path that reaches the alternative again, or a leader
  whose body it is already in, before it examines input is left out; each
  other path is compared with the alternative as any other path. At the end of
  the body of a leader, such a path too goes on after every call of the leader,
  and not only with what follows the call that it entered. In
  `X = "ab" X "!" / L "z"` with `L = L [ab] / "a" / X "y"`, the
  path through `"a"` goes on with `[ab]` as well as with `"z"`. On `ab` n times
  and `z`, the first alternative of each `X` reads the rest of the input and
  fails at the `"!"`, and the growth of `L` then reads it again step by step,
  so the cost grows as n^2, although neither `"a" "z"` nor the first step of
  that growth matches the word `ab`. A path that has examined only what can
  match nothing ends where it reaches the alternative again or a leader whose
  body it is already in. When one reaches a call of a rule of the cycle in this
  way inside a repetition or a lookahead, the path that enters the growth again
  is not left out. The first step of that growth evaluates them at the
  position, and they can examine the input that the alternative examined, as
  `K X "*"` does in `X = "(" X ")" / R "+"` with `R = "n" / K X "*"`,
  `K = W W` and `W = [(]*`. A path that ends where it
  reaches the alternative again or such a leader is not committing when a call
  or literal that the comparison removes from it as shared with the
  alternative can begin with a character with which the rest of the
  alternative can begin: where that call consumes input, the path reaches the
  alternative at the next position, which runs again there, as in
  `X = T U ")" / R "+"` with `R = "n" / T X "*"`, `T = "-"?`, `U = V V` and
  `V = [-]*`. It is not committing either when such a call or literal can
  consume input and what the alternative does after it can depend on something
  that comes before the end of the last of them, since that can differ when
  the alternative runs again. This is the case when a predicate or a binding
  in the alternative reads a capture that begins before that point, whether
  before the alternative in its rule or inside it, when one in a rule that the
  alternative calls before that point reads such a capture of that rule, and
  when the alternative evaluates `^` or `^^` before that point. So
  `X = c:T ("c" &{text($c) == "-"})? V ")" / R "+"` with
  `R = "n" / T X "*"`, `T = "-"?`, `V = "c" W / "b" X`, `W = S S` and
  `S = [-cb]*` is not committing: on `-c` the alternative calls `V` after the
  `c`, and where it runs again after the `-` it calls `V` at the `c`. With
  `"c"?` in place of the option it is. When none of the removed calls and
  literals can consume input, they end at the position where the alternative
  began, so a run of the alternative after them is one at that position, where
  each of these reads, a position included, gives what it gave. `^^` counts
  like `^`, although it can tell the two runs apart only at the beginning of
  the input. A word with which the alternative begins does not exclude such a
  path once the path has consumed a character of the word: the path reaches
  the alternative at a later position, where the alternative runs again, as in
  `X = "aa" U ")" / R "+"` with `R = "n" / M X "*"`, `M = "a" / ""`, `U = V V`
  and `V = [-a]*`.

  In a cycle with more than one leader, only a left call of the leader whose
  alternative the alternative is enters the growth again. A left call of
  another leader reads no growing result: it starts a growth of that leader
  at the position, in each step of the growth around it, and is a scanning
  source. The alternatives of that leader that are not growing can match what
  the alternative examined and give a seed after the alternative failed, as
  `"x"` of `R` does in `S = "x" S "z" / S "x" / R` with `R = "x" / R "b" / S`,
  where the growth of `S` at each position then covers the rest of a run of
  `x` again. A path that reaches such a call is compared through the
  alternatives of that leader. One that reaches, before it examines input, a
  left call of the leader whose alternative the alternative is, or of that
  leader itself, reads a growing result, and what follows that call must
  examine a bounded amount of the input as above. Any other is a seed, which is
  compared with the alternative from its start up to the end of the body of its
  leader, where it goes on with any character that can follow a call of that
  leader. So `R = "y" / R "b" / S` in place of `R` above, whose seed `"y"`
  cannot begin as `"x" S "z"` does, does not count against the alternative.
  When an alternative of that leader reaches a left call of a third leader of
  the cycle first, the path is compared from the call on as any other. For an
  alternative of a rule that is not a leader, which the growth of any leader of
  the cycle can evaluate, a path is compared from the left call of every
  leader of the cycle on.

A grammar's cost from a start rule is at most proportional to n, times a
constant that depends only on the grammar, when every rule that the start rule
reaches satisfies all of the following. The conditions are sufficient, not
necessary. The bound also needs the memo to store results as
[Evaluations of Rules](#evaluations-of-rules) describes: of the evaluations of
a memoized rule, or of its twin, at a position outside every context of
growths, only the first may leave no result.
The reference implementation and the generated parsers store so in every
parse outside the contexts of growths, apart from the entries that a
Document keeps from earlier parses. The conformance tests `TestMemoStorePolicy`
(the engine's closure and bytecode backends, and streams),
`TestMemoStorePolicyDocument` (the engine's Documents),
`TestGeneratedStorePolicy` (generated Go, streams and Documents) and
`TestGeneratedTSStorePolicy` (generated TypeScript, Documents) hold the evaluations
of a rule to what a memo that stores every first call and one that defers each
leave, and each has a mutant of the memo that it must fail. A mode that leaves
other results out of the memo, such as one that evicts entries, gives no linear
bound by these conditions, and has to say so.

1. **Variables.** No binding of a variable reads, through any chain of
   bindings, captures and rule values, the variable's own earlier value, when
   the value it binds can reach a later evaluation of the same binding: when a
   sequence of the rule body has the binding in one element and a call that
   can reach its rule again in a later element. The binding can be at any
   depth of the expressions that keep the bindings made in them after they
   succeed, which are all expressions but a negative lookahead and a call,
   such as groups, options, choices, captures, discards, atomic expressions,
   attributed expressions and positive lookaheads, so that
   `&({v := v + v}) "y" r` passes the value of the binding to the call `r`.
   The call can be at any depth of its element, a negative lookahead
   included: a call sees the bindings made before it wherever it is
   evaluated, so in `r = {v := v + v} "(" !(r "]") ")" / "a"` each call of
   `r` in the lookahead doubles the value again. Or the value can reach a
   later evaluation when the binding is part of the element of a
   repetition or of an Operators Rule, which applies its parts again at each
   operator, with no negative lookahead between the binding and the
   repetition or the operator part. A negative lookahead undoes its bindings
   only when it ends, so the iterations of a repetition inside it see one
   another's bindings, as in `!(("x" {s := s + s})* {len(s) < 0})`. A binding and a call in
   different alternatives of one choice are not on one path of evaluation,
   because a failed alternative undoes its bindings before the next is tried.
   A binding after the recursive call binds a value that no later evaluation
   of it sees, because bindings in a called rule are not visible to its
   caller; the value can still reach the caller through the value of the
   rule, which condition 4 follows through the reads of the variable. The variables with **finite values** are exempt from this
   condition: the `bool` variables, the `int` variables whose values form a
   finite set, the least set that holds the initial value and, for each of the
   variable's bindings, the values that the binding leaves bound from the values
   that can reach it, and the variables whose initial value and bindings are all
   constants, such as a `string` bound only to literals, each with at most 65536
   values. The value set of a `bool` holds its initial value and the
   values that its bindings can bind: a constant binding adds its value, a
   binding that fails to evaluate adds none, and any other adds both, so a
   `bool` never bound, or bound only to its initial value, counts 1. A variable
   bound only to constants holds at most one value for each distinct constant.
   The value sets are taken from the smallest up while the product of their
   sizes is at most $2^{32}$; a variable whose set would bring the product past
   that has no finite values. Its bindings are then subject to the condition
   above: bindings that satisfy it, such as bindings to constants, make the
   cost linear given an environment bound, while a binding that reads the
   variable's own earlier value, as a counter `{u := u + 1}` before a
   recursive call, fails it. No value set depends on another variable, so a
   variable without finite values leaves the others as they are. A binding of
   an `int` variable whose values the classifier evaluates reads only the
   variable itself, `int` and `bool` literals, and operands `len($c)` of a
   capture `c` whose value has a length of at most 256 that the classifier
   can see: the text of an expression that matches a bounded number of characters, a list
   or tuple with a bounded number of elements, or the value of a rule whose
   action gives such a value. The tuple of a sequence has at most one element
   for each item, where a plain group of a sequence and a call of a splice rule
   whose body is a sequence splice their own elements into it, so
   `x:("#" ("a" "b"))` has 3, and so has `x:("#" _r)` with `_r = "a" "b"`,
   while a capture, an option, a choice, a repetition or a call of any other
   rule is at most one element. It combines them with `+`, `-`, `*`, `/`, `%`,
   comparisons, `&&`, `||`, unary `-` and `!` and parentheses. The binding is
   evaluated at every length of each operand up to its bound, at most 4096
   combinations, and a value whose evaluation is an error, as a division by
   zero, is not bound; a value beyond $2^{53}$ in magnitude is not one that the
   classifier evaluates. A binding that reads anything else, or whose value it
   does not evaluate, binds the values within the bounds of its **guard**, and
   leaves the variable without finite values when the guard does not bound
   them.

   The guard of a binding `v := e` is made of the tests that run next to it
   with only predicates between them, so that nothing between them reads the
   input or calls a rule. Its **tests after** are the predicates or block
   statements after the binding, up to the first element that is not a
   predicate or the next binding of `v`, that read only `v` and literals, as in
   `{v := e} {lo <= v && v <= hi}` or `{v := e; v <= hi}`. A failed test fails
   the sequence that holds the binding, and backtracking undoes the binding,
   so a value that a test rejects reaches no call and no later binding; the
   binding leaves bound only the values on which every test after it can
   succeed. Its **tests before** are the predicates or block statements
   before the binding, back to the first element that is not a predicate or
   to a binding of any variable, as in `{lo <= e && e <= hi} {v := e}`: they
   evaluate `e`, written alike, with the same variables and captures as the
   binding, and every action expression of the action language is a function of those, so
   the binding binds only values on which the tests succeed. A predicate with
   attributes counts as a predicate when all of them are `@` attributes, such
   as `@error`, which do not change matching; a predicate under a pragma, such
   as `#recover`, does not, since a recovery can succeed after the test fails.
   Each test that is a comparison with `<`, `<=`, `>`, `>=` or `==` of `v`, for
   a test after, or of `e`, for a test before, with a constant `int`
   expression on either side, or a conjunction with `&&` of such comparisons
   and other tests, bounds the value on one side or both. A side that no test
   bounds is bounded by the range of `e`: a literal is its value, `v` ranges
   over the values that reach the binding, `len` gives at least 0, and unary
   `-`, and binary `+`, `-` and `*`, combine the ranges of their operands. So
   `x:"#"+ {v := len($x)} {v < 10}` binds the values 0 to 9, while
   `{v := v + len($x)} r {v < 10}`, with the call `r` between the binding and
   the test, `({v := v + len($x)} / {v := 0}) {v < 10}`, where the test is not
   next to the binding, and `{v := v + len($x)} {v <= w}`, which compares with
   a variable, bound nothing.

   The values that **reach** a binding are those of the
   set after the earlier elements of the sequences around the binding, from
   the outermost sequence that it is in through groups, options, choices,
   captures, discards and atomic expressions only, and after the earlier
   statements of its predicate block. A binding of the variable applies to the
   values as above; a predicate that reads only the variable and literals keeps the
   values on which it can succeed; a choice or an option joins the values of
   its paths; `@` attributes change nothing; a negative lookahead keeps the values before it, since it undoes
   its bindings; a call keeps them, since bindings in a called rule are not
   visible to its caller; and any other element that binds the variable, as a
   repetition or a positive lookahead around a binding, can leave any value of
   the set. So in `("0" {v := 64} / {v := 0}) {v := v + 2}` the second binding
   reads only 64 and 0, and in `{v < 3} {v := v + 1} r` the binding reads only
   values below 3, while a test after the call `r` filters nothing that the
   binding reads. When every binding is a literal or binds a variable
   with finite values, a constant number of combinations of values occurs at a
   position, at most the product of the sizes of the value sets, which the
   class Linear reports as its bound on K (see [Classification](#classification)).
   When another binding reads a capture or a variable, the cost is
   linear given an environment bound.
2. **Repeated scans.** Every unit that contains a scanning source and can
   fail after one of its scanning sources has examined input is committing. A
   unit can fail after a source when something that can fail is evaluated
   after the source: a later element of a sequence that contains the source, a
   later required iteration of a repetition that contains it, a later
   iteration of a repetition that contains it, or that is it, whose element has
   a `#cut` that commits the repetition and can fail, since an iteration that
   fails after passing that `#cut` fails the repetition instead of ending it
   ([Cut](../language/parser-expressions.md#cut)), as in `("a" #cut "b")+`, an
   optional expression that contains it and whose expression has a `#cut` that
   commits the option and can fail, which then fails instead of matching
   nothing, as in `([ab]* #cut "c")?`, or a
   negative lookahead around it, in the unit or in the body of a rule that it
   calls. An Operators Rule expression that contains a scanning source counts
   as one that can fail after it: this condition checks the units of the rule
   on their own, below, and does not look into the rule from a unit around it.
   A call that is a scanning source, one that starts the growth of a
   left-recursion cycle, counts as one that can fail after it too.
   A source that is a copying operation in a predicate can make the predicate
   itself fail. A unit that
   fails only before its sources have examined input, such as an iteration of
   `([^"]+ / "\"\"")*`, gives back to its continuation no more input than its
   parts before the sources examined, which the other conditions bound as for
   a unit without a scanning source; a unit that succeeds is not restarted, and
   a failure after it is a failure of an enclosing unit, which this condition
   checks in turn. The expression of a lookahead is abandoned even when it
   matches, and a growing unit is checked whether or not it can fail after a
   source. So is a unit of an Operators Rule, except that one which **cannot
   fail**: its operator part cannot fail after a source in it, whatever the
   `skip` before it contains, and its right operand, if it has one, cannot fail because the
   Operators Rule **cannot fail**, which holds when an `operand` item always
   succeeds and no `operand` item before it has a `#cut` that commits the
   choice, and each operator part with a `#cut` has
   every `#cut` as an item of its own sequence, outside any choice, option,
   repetition or lookahead of it, only items that always succeed after the
   last `#cut` and, unless it is an infix part, cannot match nothing (a prefix or postfix part that matches
   nothing after a `#cut` is a cut failure). Such a unit ends without being
   applied in three ways, all before its right operand is parsed: its
   operator part does not match, before a source in the part has examined
   input; its level refuses the part by its binding level or by the
   associativity of the part applied last; or its part matches and loses the
   selection, to another operator part of the round that matches longer, or
   as long and is declared first, or because a prefix or postfix part that
   matches nothing is no candidate
   ([Operators Rule](../language/operators-rule.md)). The other operator parts
   of the round share its evaluation of the `skip`, and after a refusal the
   parser does not fall back to another operator part. After a loss the round
   goes on after the match of the part that wins, which is no shorter. When no
   part wins, after a prefix part that matches nothing the head goes on with
   the `operand` items at the same position, which follow the part's
   expression there as its right operand would, and after a postfix part that
   matches nothing the level ends, which is the continuation that follows a
   refusal.
   What the part examined after a loss again is
   only what its sources examined beyond its own match, a constant unless
   the part **overruns**: the part, directly or through the rules that it
   calls, transitively, has a positive lookahead that reaches a scanning
   source, in its expression or through a call (as `&r` does when `r` scans),
   or a repetition or option whose expression can fail after a scanning
   source. So `postfix "a" &("b" [a-z]*)`
   overruns, and its lookahead scans the rest of `abab…` again in each round
   that `postfix "ab"` wins, while `postfix "-"* "!"?` does not. Such a unit is
   checked against the continuation that follows a refusal, what follows the
   Operators Rule expression, which includes the rounds of an enclosing
   evaluation of the rule when the rule nests through a call; when its
   operator part overruns, also against each other operator part of the
   round, followed by what the rule tries after that part; and not at all
   when neither its `skip` nor its operator part contains a scanning source.
   A `skip` with a scanning source adds no other operator part: the round
   evaluates it once, before each of them. The `operand` items after a prefix
   part that matches nothing need no check of the part's unit: the units in
   the part through which it overruns, a lookahead, repetition or option, are
   checked against what follows them in the part and then the part's right
   operand, which parses the `operand` items at the same position.
   A unit that contains a scanning source and can evaluate a left call before
   it examines the input, and that is not an alternative of a choice, fails
   this condition,
   as the lookahead `&E` in `E = &E "A" [a-z]* "?" / E [a-z] / "A"` does.
   The checks of growing units are made for alternatives, and after such a
   lookahead succeeds, the unit around it goes on at its start, where it
   examines the input as an alternative that is not growing would, though no
   path through its left call failed.
   In a cycle with more than one leader, a unit in a body of a rule of the
   cycle that is not an alternative of a choice and can make a left call,
   directly or through left calls of rules of the cycle, whether or not it
   examines the input first and whether or not it can fail after one of its
   scanning sources, is committing against what follows it.
   In a cycle with more than one leader, a call of a rule of the cycle that
   can run after a left call of a leader that can match nothing, on a path
   that follows left calls of rules of the cycle and parts that can match
   nothing, so that no input is consumed before the call, in the same body or
   after the ends of the bodies of rules of the cycle on the way, fails this
   condition. A lookahead on the path does not stop it, nor does an
   attribute around a part of it (`@error`, `@diagnostic`, `#recover`,
   `#missing` or `#stream`), and a call in the skip of a `#recover` counts
   as one on the path. Where the leader matches nothing, the call runs at
   the position where the growth started, as in
   `R = R S "y" / "c" / &"q"` with `S = S "w" / R "q"`.
   A step of a growth after the first is checked as a unit too. A step that
   fails is dropped, the growth ends with the seed, and the parser goes on at
   the end of the seed with what follows the calls that start the growth, which
   can examine again the input that the step examined there though no unit
   failed: in `main = (S / [ac-z])* $$` with `S = (S "a" / "b") T` and
   `T = "c" / "d" [a-z]* "!"`, on `bcad` repeated, the step after the seed
   `bc` matches `a`, scans the rest of the input in the last alternative of
   `T` and fails at its end, and the next growth, two characters on, scans it
   again. The **step tails** of a leader are what its body evaluates after a
   left call of the leader that reads the seed, made in the body or through
   left calls of other rules of the cycle: from the end of such a left call
   to the end of the body, through the ends of the bodies of the rules of the
   cycle on the way, `"a" T` in `S` above. A step after the first is a unit
   that starts at the end of the seed, whose continuations are what follows
   the calls that start the growth, at the end of the seed, as for a growing
   unit. It is compared with them one step tail at a time, as each growing
   alternative is: after a read of the seed, the step examines the input
   from the end of the seed only in a step tail, from the end of that read, so the
   first characters and the shared calls are those of each step tail on its
   own. In `s = E R "?" $$` with `E = E R "!" / E "+" "x" / "x"`
   and `R = [ ]*`, the tail `R "!"` shares the call of `R` with the
   continuation `R "?"`, though the tail `"+" "x"` begins otherwise, and is
   committing, since `!` and `?` differ. It is checked when a step tail
   contains a scanning source and can fail after it, as a unit can, also
   where no unit holds both the source and what fails after it: in `S`, `T`
   follows the group that holds the growing unit `S "a"`, and a left call
   can as well be in the last alternative of a choice. So `S`
   above fails the condition, since `a` is a first character of both the
   step and `[ac-z]`, and so does `S = F T` with `F = S "a" / "b"`; with
   `T = "c" / "d" "!"` or with `"!"?` at the end of `T`, no step tail can
   fail after a scanning source, and with `S ";"` in `main`, the step is
   committing. A step that succeeds with a result no longer than the seed
   is dropped as well, but it gives back the input that it examined beyond
   its result only through the units in it that are abandoned, which this
   condition checks in turn. A unit whose only scanning
   sources are bounded scans contains no scanning source in this sense: a
   restart repeats them, and their bound counts the repetition.
3. **Growth.** No scanning source can be evaluated, outside the left calls of
   rules of the cycle, at the position where a left-recursive rule grows, in its body or in
   the body of another rule of its cycle, other than inside a call, memoized
   at the call, of a rule that is not on the cycle. Each step of the growth
   evaluates these bodies again at that position. The operators that an
   Operators Rule applies count as evaluated where its expression starts,
   even when its head consumes input before an operator is tried, and an
   Operators Rule that is the body of a rule of the cycle counts so even when
   it has no operator part: no rule of a left-recursion cycle has an
   Operators Rule as its body.
4. **Copies.** No copying operation copies a string or list whose size can
   include the size of the value of a call on a recursion with the rule that
   performs the operation, nor a fold accumulator: the first parameter of the
   lambda of `foldl` or `foldr` over a list that is not bounded. A list is
   **bounded** when its number of elements is bounded by a constant of the
   grammar that the classifier can see: the value of a capture of an
   expression whose matches are bounded in length, or of a repetition with an
   upper bound, such as `x:a #repeat(,2)`, through choices and options; a
   `list(...)` or a list literal; and a value built only from bounded lists
   and literals, by `concat`, `map`, `filter` or a fold, whose list operands
   are not a variable, a lambda parameter or the value of a call on a
   recursion with the rule; the lambda may read them, so `map($b, (y) => y)`
   is bounded when `$b` is. The
   size is the one that the operation copies: the
   characters of a string, or the elements of a list. A value includes the
   value of such a call when it is the value of the call, passes it on, as `$x`
   does and as `N{$x}`, its conversion to a named node type, does, is an
   element of it, as `$x[0]` is, or is built from it by `+`,
   `text`, `concat`, `map` or `filter`, or by a fold over a bounded list whose
   initial value or lambda includes it. So the text of a capture of the
   recursion includes the text of the calls nested in it, which counts where
   the text is joined or compared, while a list of nodes of the recursion, as
   built by `list($x)`, has one element per node whatever the node contains;
   `concat(list($x), $t)` with `t` the list of the rule's own recursion
   includes it. The parameter of a lambda is an element of its list and
   includes what that element includes, and the first parameter of the lambda
   of a fold includes what the initial value and the value of the lambda
   include. A read of a variable includes what the values that the
   bindings which can reach it bind include, as **holds** defines those
   bindings. A read sees a binding only while the evaluation of the rule that
   made the binding runs, so an operation that copies such a read is checked
   as an operation of the rule of each of those bindings as well: in
   `r = ("(" c:r ")" {x := $c} => x + x) / ("a" => "a")` the action copies
   the value of the call of `r` twice, as `$c + $c` would, and the value of
   `r` doubles at each level. A value of a rule on a cycle of such values, and the value of
   an Operators Rule, are taken to include it. In the action of an operator
   part, `$lhs` and `$rhs` are the values of an operand or of an earlier
   application of a part, which the rule applies again at each operator, so
   they count as values of a call on a recursion with the Operators Rule:
   `$lhs + $lhs` doubles the value at each operator, and `$lhs + $rhs`
   copies the left operand, which grows by an operand at each operator. In
   the whole-rule action, `$value` is the value of a part, so it counts as a
   value of a call on a recursion where the value of a part holds one other
   than `$lhs` and `$rhs`, as `$x` does in `operand "(" x:e ")" => $x`. A
   copy whose size does not include such a value does not add up over the
   levels of the recursion; when it is not bounded by a constant, it is a scanning source, which condition 2
   covers. No copying operation copies a value that is not bounded by a
   constant and whose size can come from a capture made in a positive
   lookahead, directly or as a member, or through the
   values of the rules and captures that it reads, measured as above, so that
   `list($x)` has one element whatever `$x` holds, and whatever input those
   rules consume. Such a capture holds input that the match does not consume,
   so it can be as large at every position: in
   `A = "a" &(x:W) => text($x) + "!"` each iteration of `A*` copies the rest of
   the input, and so it does in `A = "a" y:L => text($y) + "!"` with
   `L = &(x:W) => $x`, a rule that consumes nothing; the classification
   reports the class unknown for such a copy.
   A cast that counts as copying the whole value examines a list as often as
   the value holds it, which can be more than the input though no operation
   copied the list: in `map($l, (e) => $l).([][]node[string])` the lambda
   copies nothing, and the cast examines about k² elements for a list `l` of k
   elements. So the value that such a cast takes needs a size degree of at most
   1, outside the lambdas and inside one, as in
   `(e) => map(e.$l, (z) => e.$l).([][]node[string])`: a greater one fails this
   condition, and so does one that is not known.
   A copying operation in the lambda of `map`, `filter`, `foldl` or
   `foldr` over a list that is not bounded runs once for each element, as in a
   repetition: it copies nothing from outside the lambda that is not bounded in
   size by a constant of the grammar, and the elements that it copies add up,
   over all the evaluations of the lambda, to at most a constant times n. In
   each evaluation of the call they add up to the size of its list, and the
   call is evaluated once for each element of the lists of the lambdas around
   it that are not bounded, except that the elements of the innermost of them
   add up to at most the input when they are own and the list of the call
   reads only them; so the degree of the sum is the size degree of the list
   plus the size degrees of the numbers of elements of those lists, and it is
   not known when one of them is not. The lambda over a bounded list runs at
   most a constant number of times, so its copying operations are checked as
   copies outside it, in the lambdas around it, and the first parameter of a
   fold over it holds what the initial value and the value of the lambda hold,
   at most a constant multiple of their sizes, unless the fold can double it.
   The classifier bounds one step of a fold by its **step matrix**: it bounds
   the size, the size of the largest element and the number of elements of
   the value of the lambda each by a sum of action expressions, each a constant times one
   of the same three quantities of the first parameter, or times none, and
   times powers of n and of the size of the element of the step, where a value
   read from outside the fold counts as n to its size degree. The size of a
   list is one more than its number of elements plus the sizes of its
   elements. A list, a tuple or a
   struct adds the quantities of its items, and `+` and `concat` add those of
   their operands; an element taken by `[]` is at most the largest element,
   whatever its index, where an element of the node that a match builds is
   one of its members, a whole value of a capture, call or repetition in it,
   and an element of a value that the [cost view](#cost-view) can reshape, as
   when it drops the cut of `x:(R #cut / S #cut)` and leaves `x` the value
   of `R` or `S` instead of a node of one member, is at most the whole value,
   since the view does not keep its members; a member is at most the value it is taken from; a
   `filter` counts as its whole list, since it can keep every element; a
   `map` holds, for each element of its list, the value of its lambda for that
   element, so a part of the lambda that does not depend on the element counts
   once for each element; a fold inside the lambda that does not read its own
   first parameter holds its initial value or the value of its lambda, and one
   that joins its own first parameter once by `concat` or `+` with values that
   do not read it holds its initial value and those values summed over the
   elements of its list. A part that multiplies two quantities of the first
   parameter, as the first parameter read inside a lambda over a list that
   grows with it, and an action expression whose value the classifier does not follow, such
   as a block or a fold of another form, count as many copies of what they
   read. The fold can double its first parameter when, in the graph of the
   three quantities with an edge for each action expression that reads one, a cycle has a
   coefficient above 1 or a factor of a size, or two cycles share a quantity,
   as `acc + acc`, `list(acc[0] + acc[0])`, `map(acc, (e) => e + e)`,
   `map($c, (z) => acc)` and
   `foldl(list(), map(acc, (e) => list(e, e)), (s, l) => concat(s, l))` do.
   Such a fold is checked as a fold over a list that is not bounded. Otherwise
   each quantity is bounded over all the steps by a polynomial in the size of
   the input: keeping one element twice, as
   `foldl(list(), acc, (s, l) => list(l, l))` does, does not grow the first
   parameter; adding to every element, as `map(acc, (e) => e + "x")` does,
   grows the size by the number of elements on each step; and adding a value
   read from outside, as `acc + text($c)` does, grows it by up to the size of
   that value on each step. The quantities start from those of the initial
   value, by their size degrees; the steps are the elements of the list, and
   the sizes of their elements add up to the size of the list, by the size
   degrees of the three quantities of the list. The classifier counts the
   steps of a fold over a list that is not bounded at a degree of at least 1,
   as if the list had as many elements as the input has characters, except a list
   built only from the first parameters of the folds around it and the
   parameters of lambdas inside it, as `acc` and `map(acc, (e) => e)` are,
   whose number of elements those folds bound over all their steps as above:
   a fold over an accumulator that keeps a constant number of elements takes
   a constant number of steps, and one over an accumulator that keeps the
   elements of a capture as many as that capture has, so that
   `foldl(map($x, (z) => 0), $l, (acc, q) => map(acc, (f) => foldl(0, acc, (a, g) => a + 1)))`
   costs about n^3. The classifier bounds the
   cost of one step by such action expressions as well, where an action expression may multiply
   quantities: a step costs at least a constant, whatever the type of the
   first parameter, a comparison of values
   that are not ints and `len` of a string examine their operands, a cast
   examines the elements that it counts as copying, and a fold
   inside the lambda copies its own first parameter on each of its steps. A
   fold inside the lambda of a call over a list that is not bounded runs once
   for each element of that list, so the degree of its cost and of each copy
   of its first parameter gains the size degree of the number of elements of
   each such list around it, but not that of the innermost of them when its
   list reads only elements of that list and those are own captures of a
   repetition, distinct parts of the input whose sizes add up to at most the
   input. A fold over a list that is not bounded that reads a value whose
   size degree is not known fails this condition. A copying
   operation that copies the value of a variable, when that value includes
   no value of a call that this condition checks, is linear given an
   environment bound.
5. **Carried growth.** No leader R grows, at the position where another leader
   S of its cycle grows, from a result that includes the growing result of S,
   where the step of S that calls R can drop the result of R and still grow,
   and the growth of R can go on over input with which the growth of S goes on.
   Each step of S reads another growing result, so no two steps share the
   growth of R, which covers again the input that later steps cover. The step
   can drop the result when the call is in a lookahead, an option, a
   repetition or the base of a `#recover`, in an alternative followed by an
   alternative, the last one included, that can evaluate a left call before
   it consumes input, itself or, when it can match nothing, in what follows
   the choice, whether or not it examines the input first, as
   `S "q"` in `S = R "z" / S "q"` and `"w"? S "q"` in
   `S = R "z" / "w"? S "q" / "y"` can, or in a rule of the cycle that is
   not a leader. The growth of R can go on with the growth of S when what
   follows the left calls of S in the body of R, followed by what follows R,
   and what follows the reads of the growing results of the cycle outside the
   body of R can begin with the same character. The left calls of S count
   after anything that can match nothing, and in the bodies of the rules that
   R reaches by left calls, other leaders included; when one is in an
   expression that the classifier does not follow, the grammar is not
   classified. Otherwise R grows past the result of S only where the growth
   of S stops. In a cycle with more than one
   leader, moreover, no `#cut` in a body of a rule of the cycle can be passed
   after a left call in the alternative, iteration or option that it commits,
   and no lookahead in such a body, nor the `skip` of an Operators Rule of the
   cycle, can make a left call. A leader can grow again
   in each step of another leader at its position, and the first step of that
   growth reads its own failed seed: a cut passed after a left call, or a
   lookahead that reads the growing result, can make a later step take an
   alternative that the first step did not reach. A `skip` counts as a
   lookahead here, since the results computed in it are kept apart from those
   computed outside it as the results computed in a lookahead are (see
   [Evaluations of Rules](#evaluations-of-rules)). In
   `S = S "w" / R "z"` with `R = (R #cut "b" / S "y" / "c") / S "x"`, the
   cut keeps a later step of `R` from ending with `"c"`, so that it reaches
   `S "x"`, and on `cb...bz xz...xz` each step of `S` grows `R` over the `b`
   characters again before `R` reads the growing result of `S`.

The bound also needs the parse to keep records of the walks of its
repetitions, the **records condition** of the
[Linear Cost](../proofs/linear-cost.md#setting) proof. A **recorded site** is
a repetition without an upper bound, outside the skips whose walks are
[reused](#skip-runs), that is a [run site](#run-sites) or repeats a single
character, and is no `#stream` repetition; its walks are recorded unless a
Document resumes a run at them. For a constant c_R ≥ 1:

- (R1) a walk that takes a record leaves what the walk that evaluated its
  remaining iterations would leave: the same end, outcome, examined range,
  values, recovered errors and environment, so that the parse gives what it
  gives without records;
- (R2) the recorded walks of a site evaluate its element, in the whole parse
  and in both variants of its rule, at most c_R · (K_σ · n + W_σ)
  times, where W_σ is the number of its recorded walks, K_σ = 1
  when the site is free of the environment, and otherwise K_σ is the
  largest number of distinct combinations of the values of the variables of
  its [key](#run-sites), the variables that its element reads or binds and
  those that the rules it calls read, directly or indirectly, among the visits
  that its recorded walks make to one position;
- (R3) outside the iterations that it evaluates, a recorded walk makes at most
  c_R steps, and at most c_R more for each iteration that it evaluates,
  counting the hash and each comparison of a value of the key of a site that
  is not free of the environment at most L + 1, as in a memo lookup, and
  apart from its suffix copies, the elements of a record that a walk whose
  iterations build values copies behind its own when it takes the record, and
  apart from the recovered errors that it takes over with a record.

The bound is then the one of [Classification](#classification) with K the
greater of its K and the largest K_σ of the recorded sites, apart
from the suffix copies. The condition is shown for a parse that inserts no
missing token, of the reference implementation or of a parser generated as Go
or TypeScript source, in which every recorded site that the parse walks is a
run site. It is not shown for a parse that walks a repetition of a single
character outside the reused skips, whose record answers only a walk from the
same start; the proof says nothing of such a parse.

### Cost View

The classifier decides the [Conditions for Linear Cost](#conditions-for-linear-cost)
on the **cost view** of the grammar, not on its rule bodies as written. A
parser never runs the view.

**Grammar.** The view starts from the grammar with each
[inline value action](../language/actions.md#inline-value-actions) replaced by
a call of its [hidden rule](../language/actions.md#hidden-rules) and each
built-in attribute replaced by the construct that it denotes (a recovery for
`#recover`, a stream for `#stream`, and so on). The view has the rules of that
grammar, with other bodies. Which rules are memoized, which rules call no rule,
the left-recursion cycles and their leaders, the variables and the run sites are
those of the grammar, not of the view. So `ws = " "+ / _|_ X` is a rule that
calls a rule, although the view drops the call of `X`, which no parse makes: a
parser reads the rule as written, keeps no record of its [scan](#scan-sites) and
does not memoize it when it is called from one place, so nothing bounds how
often it scans the same input. A call of it is therefore not shared as a call of
a rule that calls no rule, nor cheap as one, and the rule is no scan-only rule.

**Rewrites.** Each body is rewritten from the inside out until no rewrite
applies. A rewrite replaces one expression by another; it removes or regroups
parts of the expression and adds none: no call, predicate, action, recovery,
stream, Operators Rule or `#missing`, and a call is inside a discard, a
lookahead or an `#atomic` after a rewrite exactly when it was before. Every
rewrite shortens the expression or lowers its number of alternatives,
repetitions or attributes, so rewriting ends. The skip expression of a recovery
stays as written, since a parser decides on the written skip which of its
repetitions are [skip-run sites](#skip-runs): in `([a]+)*` the repetition
`[a]+` is none, and a skip that the view made `[a]*` would count as a reused
skip. The rewrites are these, each only under the conditions given here and
below.

| Rewrite | Replaces | Conditions |
|:--|:--|:--|
| N1 | a group by its expression; a sequence in a sequence by its items; a choice that is an alternative of a choice by its alternatives; a sequence of one item by the item | a choice that is not the last alternative only when none of its alternatives has a loose cut; a sequence of one item only when the item is `_|_` or the sequence is free (below) |
| N2 | the alternatives after one that always succeeds, or after one that begins with a cut, by nothing | the choice is free of value conditions |
| N3 | an alternative by nothing when an earlier alternative is the same expression, has items that are a proper prefix of its items, or is a case-sensitive literal that is a proper prefix of it, a case-sensitive literal | the earlier alternative is evaluated again cheaply; the choice is free of value conditions |
| N4 | a `_|_` alternative without attributes by nothing; the items after a `_|_` item of a sequence by nothing; a choice left with no alternative by `_|_` | none |
| N5 | `&&X` and `!&X` by `&X` and `!X`, `&!X` by `!X`, `!!X` by `&X` | `!!X` only when `X` makes no binding outside the rules it calls |
| N6 | a cut that ends an alternative of a choice, every loose cut of the last alternative of a choice outside the skips of recoveries, and a recovery of an expression that always succeeds, by nothing | a sequence left with one item or none becomes the item, or `_` for none, only when the alternative is free; otherwise it stays a sequence of the item, or of `_`. A recovery is dropped only when its expression is free |
| N8 | a run of two or more alternatives that each match one character (a class without negation, or a case-sensitive literal of one code point, neither of which matches U+FFFD) by one class of their characters | none |
| N9 | `X* X*` and `X+ X*` by the first repetition, `X X*` by `X+`, and `X? X*`, for an `X` that cannot match nothing, by `X*` | `X` repeats safely; both items are free |
| N10 | `(X*)*`, `(X+)*` and `(X*)+` by `X*`, and `(X?)*`, for an `X` that cannot match nothing, by `X*` | `X` repeats safely; the outer repetition is free |
| N11 | `X* (Y X*)*` by `(X / Y)*`, and `X* (X / Y ...)*` by `(X / Y ...)*` | `X` cannot match nothing, has no loose cut and repeats safely; `Y` has no loose cut and makes no binding outside the rules it calls; both items are free |
| N12 | `!X X` by `_|_`; a run of two or more adjacent alternatives of at least two items each that begin with the same item by their longest shared prefix followed by the choice of what follows it in each | `!X X` only when `X` is a bounded terminal and the sequence is free of value conditions; a run only when the prefix as a whole is evaluated again cheaply, no alternative of the run has a loose cut, and the choice is free of value conditions and no alternative of the run is observed |
| (choice of one) | a choice left with one alternative by that alternative | the choice is free and the alternative is not observed, or the alternative has the same value alone; never when the alternative has a loose cut, in which case the choice stays as written, with none of the rewrites of its parts |

In these conditions:

- In N9, N10 and N11, whether `X` can match nothing is decided without token
  insertion: a literal marked `#missing` counts there as one that cannot.
- A **loose cut** of an expression is a cut in it that would commit a
  choice, option or repetition around the expression ([Cut](../language/parser-expressions.md#cut)).
- An expression **always succeeds** when the classifier shows that it matches
  wherever it is evaluated in a parse without token insertion; the classifier
  may fail to show it, and then the rewrite does not apply.
- A **bounded terminal** is built only of literals, classes, `.`, sequences,
  choices, groups and repetitions with an upper bound: it calls no rule,
  makes no capture and examines a bounded amount of input.
- An expression is **evaluated again cheaply** when every rule that it calls
  is cheap and called without a binding level, and it contains no predicate,
  inline action, recovery, stream, Operators Rule or `#missing`. The **cheap**
  rules are the least set that holds every memoized rule on no left-recursion
  cycle and every rule on no such cycle, without an action, whose body is
  evaluated again cheaply.
- `X` **repeats safely** when it has no loose cut, either cannot match without
  consuming input or makes no binding outside the rules it calls, and is
  evaluated again cheaply.

**Value conditions.** Some rewrites change the value of the expression that they
replace ([Values](../language/parser-expressions.md#values-and-the-concrete-syntax-tree)):
a sequence of one item has a tuple of one element where the item has its own
value, N9 to N11 and the left factoring of N12 regroup lists and tuples, N2 and
N3 can drop every alternative with a value and keep one without, and `_|_` has
the type `_|_` where `!X X` has the type of `X`. The view applies them only
where no predicate can read the value:

- A **read capture** of a rule is a capture of the rule whose name a predicate
  of the rule names, as `$x` or `$x.$y`; a lambda parameter is not one.
- A call is in a **value position** unless it is inside a discard, a negative
  lookahead, or a positive lookahead and outside every capture in that
  lookahead.
- A rule is **value-read** when it is called in a value position inside a read
  capture, or in a value position in the body of a value-read rule.
- An expression is **free of value conditions** when it is neither inside a
  read capture of its rule nor in the body of a value-read rule.
- An expression is **observed** when it contains a read capture of its rule,
  or calls a value-read rule in a value position.
- An expression is **free** when it is free of value conditions and is not
  observed.
- An expression has the **same value alone** as the only alternative of a
  choice when it is a literal, a class, `.`, a repetition, an option, an
  `#atomic`, `_|_`, or a call that is not spliced. A **splice rule** is a
  [hidden rule](../language/actions.md#hidden-rules) without an action, not
  even `=> ...`, whose body is not an Operators Rule. An expression is
  **sequence-shaped** when it is a sequence, a group of a sequence-shaped
  expression, an expression with attributes of which none is a recovery
  around a sequence-shaped expression, or a spliced call; a call is
  **spliced** when it calls a splice rule whose body as written is
  sequence-shaped, read without following a call of a splice rule that the
  same reading already followed.

N4, N5 and N8 do not change a value, and N1 changes one only in a sequence of
one item; the rewrites that change a value have the conditions above.

### Classification

`sxir lint -classify` (`lint.Config.Classify` in Go) classifies the cost of
the start rule that it checks and shows the class. The classes are ordered
from best to worst, as in the table: each is a weaker claim than the classes
before it. A grammar has the worst class of its causes and reasons. A
polynomial grammar has causes and no reason, so every condition for linear cost
that fails has a witnessed cause, and its degree is the largest degree of
those causes. A reason for the class unknown outranks polynomial causes,
because the reason leaves the cost open where the degree of the causes cannot
bound it. An exponential cause outranks a reason, because it is evidence of
growth that no polynomial bounds. A grammar of the class unknown that has
polynomial causes reports the largest of their degrees as its **witnessed
degree**: a lower estimate from the witnesses, not a bound. Each polynomial or
exponential cause produces a [`super-linear`](lint.md#super-linear) hint, with
its witness, whatever the class; the reasons for the class unknown are shown
with the classification and produce no finding. Without the request, there is
no classification and no `super-linear` finding. A grammar can also require the
class Linear with [`@linear`](../language/grammar-files.md#declared-linear-cost),
which makes every cause and reason an error.

A grammar of the class Linear also has a **budget**: a bound `c * n + k` on the
compute units of a parse of an input of `n` position units, for constants `c`
and `k` that the classification derives from the structure of the grammar, in the
units of [Cost](#cost). `n` is the length of the input in the position unit of
the parse, as for the [default](#default-limits) of `Compute`; the bound holds
for both position units. It holds where the promise of the class holds, which is stated
below. The bound is on the units of Cost as that section
defines them; a backend that charges other units for the same parse can report
`Used` above it. The budget is reported with the classification and is
not applied: it never changes the default of `Compute` or any limit. No other class has a
budget, because no constant of the grammar bounds its cost.

For a start rule with [recovery](#strict-first-recovery), where a left call in a
`#recover` skip lies on a cycle of rules reachable from that start rule, the
classification also classifies the strict program on its own, beside the grammar
with recovery. The class of the start rule is then the worse of the two classes,
so it is Linear only when both are. Its causes and reasons are those of both
programs, and those that only the strict program has are marked as such. Each of
`c` and `k` of its budget is the larger of the two, and it has no budget if either
of the two has none.

| Class | Promise |
|:--|:--|
| Linear | Every parse from the start rule has a cost of at most c · (n + 1) |
| Linear given an environment bound | Every parse has a cost of at most c · K · (L + 1) · (n + 1) |
| Polynomial of degree k | None; an estimate of a bound |
| Unknown | None; the classifier cannot bound the cost |
| Exponential | None; an estimate |

In a [stream](streaming.md), where `text` costs the length of its result (see
[Cost](#cost)), the promises of the first two classes add the total length of
the results of `text`.

The promises of the first two classes hold for an implementation that keeps
the records of [scan sites](#scan-sites) and [run sites](#run-sites) as those
sections describe them, and an implementation that reports these classes MUST
keep them. The conditions share a call of a
[scan-only rule](#conditions-for-linear-cost) where nested evaluations reach
it again at one position, which costs a constant only once the walks of its
sites from there are recorded: without records, `e = "(" e? (ws ")")?` with
`ws = [ ]*`, which is Linear, walks the spaces of `(` n times followed by n
spaces once for each level of the nest.

For some rules these records are not shown to be enough. A **threshold rule** is
a rule that calls no rule, as the grammar writes it, is not [covered by
records](#rules-covered-by-records), and either has a repetition without an
upper bound or a [`#recover`](../language/pragmas.md#recover) in its body or is
an Operators Rule. A `#stream` repetition streams only at the top call of a
[stream](streaming.md) and is an ordinary repetition in every other call, so a
rule that calls no rule and has one is a threshold rule. A scan-only rule can be
a threshold rule too, as `ws string = [ ]* => "s"`, whose action keeps it from
being covered: which rules are threshold rules does not depend on the
conditions. For a scan-only rule the records above are enough. The [linear cost
proof](../proofs/linear-cost.md#theorem-linear-cost) shows the two promises for a
parse that keeps the records above and in which, besides, all but a constant
number of the evaluations of a threshold rule from one position, with one level
restriction and one combination of the values of the variables that it reads,
cost at most a constant each, and each of the others at most a constant factor
of what the first would cost without records and entries. The iterations that a
[Document](documents.md) reuses are left out of the cost of an evaluation, and a
call that is answered without an evaluation costs at most a constant beyond the
lookup of its key. The proof derives this from entries that answer the later
calls of a threshold rule from a position where an evaluation charged many units
([Setting](../proofs/linear-cost.md#setting)). This specification does not
define such entries, and no implementation keeps them. For an implementation
that keeps the records and not the entries, the proof shows this:

- When the start rule calls no threshold rule but scan-only ones, directly or
  through other rules, the promises hold as the table states them. This includes
  a start rule that calls no rule: the parse evaluates its body once.
- When it calls another, the bounds of the table hold for the cost of the parse
  apart from the evaluations of the bodies of the threshold rules that are not
  scan-only. No bound of the cost of those evaluations together is promised.

The classification does not tell the two cases apart.

The constant c depends only on the grammar and on the backend. K is the greatest
of three numbers, each the largest number of distinct combinations of the values
of some variables:

- of the variables that memoized rules read, among the calls at one position of a
  parse of the same text from scratch that memoizes nothing, which evaluates
  every call that the language chapters define;
- of the variables that one rule that calls no rule reads, among the calls at one
  position of that parse from scratch;
- of the variables in the [key](#run-sites) of one repetition that keeps records,
  among the visits of its walks to one position, in the parse itself.

Every call of a parse is a call of the parse from scratch, so each of the first
two is at least the same number among the calls of the parse itself, and it is a
property of the grammar and the text, not of what a parse kept from earlier
parses: a parse of a [Document](documents.md), which can answer calls from what
its earlier parses kept and so make fewer combinations itself, has the first two
numbers of a parse of its text from scratch. The third is counted in the parse.
For a parse that is not a Document parse, the first is equal to the number among
the calls of the parse wherever each call of the evaluation from scratch repeats,
at its position and with its values, a call of the parse; the [linear cost
proof](../proofs/linear-cost.md#setting) shows where it does, and lists the
places where that is not shown. In the class Linear all three are at most the
bound below. L is the largest size
of a variable's value that a copying operation copies or that a memo lookup
or the lookup of a run-site record compares; it is zero when no variable holds a string. Under the conditions, a
variable's value is built from literals, captures and other variables through a
number of joins and other copies that the grammar bounds, though it can pass
through one binding many times without being copied, so L is at most
proportional to n, and the cost of
the second class is at most proportional to K · n². A caller that needs a cost
proportional to n needs the class Linear.

In the class Linear, c includes K, and the classification reports a bound on
it: the product of the sizes of the value sets of the variables with
[finite values](#conditions-for-linear-cost), 1 when there are none. The bound
is a constant of the grammar, but a large one shows that the memo can keep that
many results for one rule at one position: until the input is long enough for
the parse to reach them all, the cost can grow faster than n.

The first two classes are guarantees under the memoization that
[Evaluations of Rules](#evaluations-of-rules) describes, the skip runs that
[Skip Runs](#skip-runs) describes and the scan sites that
[Scan Sites](#scan-sites) describes; an implementation or a parse that keeps
fewer of any of them, as one can for testing and as a parse with missing-token
insertion does, is outside them. The
classifier reports them only when the
conditions of [Conditions for Linear Cost](#conditions-for-linear-cost) hold,
and it over-approximates where it cannot be exact. It assumes that every
predicate can both succeed and fail, that every continuation is reachable, and
that first characters do not depend on the path that reaches an expression.

The other classes carry no promise. Deciding the cost of a grammar exactly is
impossible, because it would decide whether a grammar's language is empty, so
a class worse than linear can be pessimistic: no slow input need exist. Each
polynomial or exponential cause comes with a **witness**, a path of rule calls
and expressions that shows the cause, and the class unknown comes with a
reason:

- **Polynomial.** A scanning source in a unit that is not committing, the
  continuation that can start again inside it, and the enclosing repetition or
  recursion. The estimated degree is one more than the number of such sources
  nested in one another through rule calls, so that a repetition restarted
  inside a restarted repetition gives 3. A copying operation whose size
  includes the value of a call on its own recursion, or a fold accumulator,
  gives 2, however many times it copies the value of the call, unless it
  doubles the value of its rule (see Exponential below): each copy costs the
  size of a value that grows by what one level adds, so the copies add up to
  n² over the levels, as for `{len($x + $x) >= 0}` in a predicate or
  `text($s) + text($s)` of a node `s`. It gives more when one level can add
  more than its own part of the input to the value of the rule. A level that
  reads one call twice, once as the text of a node around it, adds all the
  input inside it: with `x:(y:r ";")`, the value of `text($x) + $y` grows to
  size n², and its copies give 3. An operand that holds no call on the
  recursion adds its size degree d when that is 2 or more, or when it is a
  value bound outside the level that a variable holds, which is no part of
  the input of the level even when d is 1. Then the copy gives d + 2 when the
  value of the rule holds it with the value of the level inside, and d + 1
  otherwise, so that `$y + v` gives 3 where `v` holds a text bound before the
  recursion. A level can also give such a value on without a copy: with
  `q = ("[" z:r "]" => $z) / ("" => v)`, the copy `$y + $p` of `y:r p:q` gives 3
  too, and with `q = z:r => list($z, v)` so does `$p[0] + $p[1]` of `p:q`. That
  counts unless no value of a rule of the recursion reads more than one call on
  it, and none reads `v`, itself or through other variables or rules, together
  with such a call: `v` is then read only in alternatives that read no call on
  the recursion. When that degree is not known, the class is unknown. A copy
  that holds both the value of such a call and a fold accumulator takes the larger
  of their degrees. A scanning
  source evaluated in each step of a growth gives 2. A fold over a list that
  is not bounded gives the degree in the size of the input of the cost of all its steps, which the step matrix of
  condition 4 bounds, when that is 3 or more: a term of the cost adds the
  degrees of the quantities that it multiplies, the size degrees of the values
  read from outside, and the degree of the number of steps, or of the sum of
  the powers of the element, for the sum over the steps. Each step costs at
  least a constant, so the cost is at least the number of steps. A fold inside
  lambdas over lists that are not bounded adds to either degree the size
  degrees of the numbers of elements of those lists, as condition 4
  describes, and gives the sum when it is 2 or more, so that
  `map($b, (y) => foldl("", $b, (s, l) => s + text(l)))` gives 3 and
  `map($b, (y) => foldl(0, $b, (s, l) => s + 1))`, whose steps each cost a
  constant, gives 2. A copying operation in such a lambda whose copies of elements add
  up to more than linear size gives the degree of their sum, as condition 4
  describes, so that `map(map($b, (q) => text($b)), (y) => y + "x")` gives
  2, and a cast that condition 4 refuses for the size of its operand gives at
  least the size degree of the operand, when that is known.
- **Exponential.** A binding that makes a variable depend on its own earlier
  value; a copying operation that copies a fold accumulator more than once,
  as `s + s` does; a copying operation whose result the value of its rule
  holds and that copies, more than once, the value of a call on a recursion
  with the rule that feeds back into the rule; or a fold whose step
  matrix of condition 4 can double its first parameter, though no single
  copying operation copies it twice, as by duplicating its elements and
  joining them. The step matrix bounds the growth from above, so a fold that
  it classes exponential can grow more slowly. A copy into the value of the
  rule makes the value of each level of the recursion at least twice the
  value of the level inside it: with
  `E = l:A rest:(o:"+" r:A)* => foldl($l, $rest, (acc, i) => acc + text(i.$o) + i.$r + i.$r)`
  and `A = ("x" => "x") / ("(" v:E ")" => $v)`, the value of `E` holds the
  value of the `E` nested in it twice, and each level of `x+(` doubles it. The
  copies are counted as the reads of a call, defined above. The
  same copies made outside the value of the rule, or of a value that does not
  feed back into the rule, as when `A` returns a literal, give 2 (see
  Polynomial above). Like the step matrix, this cause takes the values to be
  non-empty: copies of an empty value do not grow.
- **Unknown.** A condition for linear cost fails that no polynomial or
  exponential cause accounts for, as when sources that are not committing are
  nested in one another without bound through a recursion of rule calls. Memoized calls in
  the recursion can keep such a grammar linear, which the classifier does not
  decide. Its reason is the first unit that is not committing, or the
  condition that fails, with the expression where it fails.

### Memory

- **Memo table.** It holds at most one entry per memoized rule, position,
  binding level and combination of variable values, and a lookup finds one. The
  table of a [Document](documents.md) keeps the entries of earlier parses, and
  a deletion can bring entries of one key to a position, at most one more for
  each edit since the table was last dropped. While growths are in
  progress at a position, the results there that read their growing results
  are kept apart, one for each combination of the growing results and
  lookahead outcomes that they read, and dropped when the first of those
  growths ends; each records at most a constant of the grammar of them and
  is built by counted cost.
- **Values.** A parse keeps the value of its start rule. Values built by
  abandoned alternatives are not kept, but their construction is cost.
- **Call stack.** It holds at most as many entries of recursive rules and of
  Operators Rules as the [nesting limit](#limits) allows; the entries of the
  other rules add at most a depth that depends only on the grammar. On the
  iterative bytecode VM, where `Unlimited` disables the limit, the call stack
  is on the heap and grows with the nesting of the input, which the memory
  limit bounds.
- **Streams and Documents.** A [stream](streaming.md) parse discards memo entries
  and input before the elements that it has delivered. A
  [Document](documents.md) keeps memo entries and repetition records for its
  whole text between parses.

### Bounding Cost

[Compute limits](#cancellation-and-compute-limits) bound the cost of any parse,
whatever its class. `Compute` is one counter for all of it: it counts the input
that terminals, repetitions of character classes and lookaheads examine,
including input examined again, rule calls, repetition iterations, growth
steps, and the strings and lists that actions and predicates build, in
proportion to their size, except texts, which cost what [Cost](#cost) states. Each unit adds one to the counter, so a loop that
only scans input, a deep recursion and a value that grows without reading the
input are all bounded by it.

## Limits

An implementation MAY limit the nesting depth of recursion, so that input of
unbounded nesting cannot exhaust the memory of the host. A rule is
**recursive** if it is on a cycle of the call graph: it can reach itself through
rule references, directly or through other rules (a rule that references only
itself is on a cycle). The nesting depth is the number of entries of recursive
rules that are active at once, plus the entries of Operators Rules (below),
whether or not they are recursive; the entry of any other rule does not count.
A rule outside every cycle appears at most once on the call stack of a parse, so
the rules that do not count add a bounded depth that depends only on the
grammar. The value-free twin of a rule is as recursive as the rule.

The operand of a prefix operator and the right operand of an infix operator of
an Operators Rule nest like entries of recursive rules, and so does the entry of
an Operators Rule; chains of left-associative operators do not nest. When the
limit is exceeded, the parse fails with a run-time error and no value. In the
reference implementation the error is a `LimitError` of kind `LimitDepth`, whose
message is `nesting too deep: more than N nested recursive rule calls`; the default
limit is 100,000 on every backend, and the Go API changes it with `Limits.Depth`. `Unlimited` disables the limit on the iterative bytecode VM
only, whose call stack is on the heap; on a backend that nests rule calls on the
host stack, and on the generated TypeScript parser, whose heap stack grows with the nesting until
the memory limit it has not, it is an option error. Every backend reaches the limit at the same
nesting of the same input: whether a parse exceeds the limit, and at which call, is the same on
every backend and at every optimization setting, with or without limit controls, because every
parser evaluates the same calls and answers the same calls from the memo
([Evaluations of Rules](#evaluations-of-rules)).

The limit bounds the nesting of the calls that a parse evaluates. A call that is
answered from the memo, or by the growing result of a [left-recursive rule that
grows](#growths-of-left-recursion) at the position, evaluates no body and does
not nest. A call that a
[Document](documents.md#reuse) answers from a result that an earlier parse kept
does not nest, so a Document parse can complete where a parse of its text from
scratch exceeds the limit, and return a tree that nests deeper than the limit.
Code that recurses over a tree must not rely on the limit to bound its own depth.

## Cancellation and Compute Limits

The reference Go API accepts invocation-local cancellation and a compute limit
through `WithContext` and `WithLimits`; generated Go exposes corresponding
package-local options.
These controls are cooperative. A zero limit selects the
[default of that limit](#default-limits) and the value `Unlimited` disables
it, except the input limit, which no value disables. The compute limit caps the [compute units](#compute-units) of an
invocation, which start from zero at each call of an entry point. They do not
measure elapsed time, memory or buffered input; the
[memory limit](#memory-limit) counts bytes.

### Reporting the Units Spent

The option `runtime.WithComputeReport(out)`, whose `out` is a
`*runtime.ComputeReport`, stores in `*out` the compute units that the invocation
spent, when it ends: after a success, after a failure and
after an interruption by a limit or by the context. They are the units used
that [Checks and Interruptions](#checks-and-interruptions)
define, so an invocation that succeeded with a report of r `Units` is accepted by a
`Compute` limit of r, and one that stops at a `Compute` limit reports the
units used when it stopped. The report has three fields:

| Field | Units |
|:--|:--|
| `Units` | The total, which the `Compute` limit counts |
| `StrictUnits` | Those of the [strict pass](#strict-first-recovery) |
| `RecoveryUnits` | Those of the recovery pass; zero when none ran |

`StrictUnits + RecoveryUnits` is `Units`. A parse without recovery enabled and a
[strict-only](#strict-only-parses) parse report all their units as
`StrictUnits`. An invocation that ends before it starts, because
an option is invalid or the input is longer than the `Input` limit, stores
zero in each field. Every entry point that runs a parse reports, one that streams when its
stream ends. The work that only a Document parse does (on pending edits,
entries and moves) is no unit of the `Compute` limit and not of the report. The
option turns the count on for an invocation that sets no limit and no context,
and a nil `out` is the absence of the option. A generated Go parser takes it
only if it was generated with limit controls, as it does a context or a finite
`Compute` limit. The `computeReport` option of a generated TypeScript parser
is the same: an object whose `units`, `strictUnits` and `recoveryUnits` the parse
sets to zero when it starts and to the units spent when it ends, taken only by a parser generated with limit
controls, as it takes a `signal`.

### Checks and Interruptions

The engine and parsers generated with limit controls count the
[compute units](#compute-units) of an invocation (one call of an entry point)
from zero, and compare them with the limit at **checks**; a cancellation or an
exhausted limit is an **interruption**, which ends the invocation with its
error.

- **Counting.** A parse adds the units of its events to its counter. It may
  add them in any grouping, but never before the event happens: a block adds
  the units of its events at its exits, and a loop that scans input adds what
  it advanced over after the scan or after each chunk of it. A **sized event**,
  a value of n elements or bytes, a string comparison, a key, a suffix copy
  or a text of a stream, adds its n units once, when n is known and before
  its work; the event has begun when it adds them.
- **Checks.** A check first adds the units of the events performed so far that
  are not yet added, so that the counter it compares is exactly their sum on
  every backend, and then compares the counter with the limit. A parse checks:
  1. at the entry of each call of a rule on a cycle of the call graph, and at
     each step of a growth;
  2. at the back-edge of each loop: the repetitions, the loops of an Operators
     Rule and the skips of recovery; a loop that scans input checks after
     each chunk of at most B = 4096 units that it scans;
  3. after each sized event, before its work;
  4. before each delivery to the caller: a stream element, a commit, or a
     callback with recovered errors;
  5. in a [stream](streaming.md) under the default limit, before each demand
     ([Default Limits](#default-limits)). A **demand** is the first point at
     which the [plain evaluation](#compute-units) of the grammar examines a
     position of the input: a terminal that advances over it or fails at it,
     a lookahead, a test of the end of the input or the walk of a scan. Each
     demand raises `d` by one, except a demand of the position at the end of
     the input, where no unit remains: it is a demand, checked before it, but
     `d` counts units of the input and stays at the length of the input. What
     a parser reads otherwise demands nothing: the test of the next character
     or of a run of trivia by which it skips an alternative, reading ahead and
     buffering. A
     skip makes the demands of the evaluation that it skips, where that
     evaluation would make them, so the events before each demand and the
     demands themselves are the same on every backend. The demands inside
     one literal or one chunk of a scan may be checked together after it, by
     comparing the events before its first demand with the limit before that
     demand, and the events before its last demand where the limit is still
     2<sup>20</sup> with
     2<sup>20</sup>: inside the chunk the events grow by at most one unit for
     each demand, and the limit by 1024 once it is past 2<sup>20</sup>, so
     these two comparisons reject exactly when a check before each demand
     would. A chunk of a scan ends at every check, an extra check included,
     so no check falls among the demands that a later check compares. The
     check after the literal or the chunk also compares its own counter with
     the limit at that point, as every check does, so no check passes a
     counter above the limit that it holds. When a comparison for a demand
     and the check's comparison of its own counter both reject, the
     comparison for the demand stops the parse, and its limit is the one
     reported;
  6. at the end of the parse, however it ends, and at the end of a
     [strict pass](#strict-pass) that the recovery pass follows: before its outcome is
     returned, and before the demand at which an error or a panic of the
     reader or the `Input` limit ends it. Inside a literal or a chunk of a scan
     whose demands are checked together, this check makes the comparisons for
     the demands of the literal or the chunk up to that demand, and the
     check's comparison of its own counter, before the parse ends, as the
     check after the literal or the chunk would have made them. A parse that a
     callback of the caller ends needs no check of its own: the check before
     the callback (4) compares the same counter.

  A parse may check more often. Between two checks it follows a path with no
  cycle of the grammar's control flow, and a compiler inserts checks on long
  paths so that the units of a path between two checks stay within K =
  max(4096, A), where A is the length of the longest literal of the grammar,
  which no check after which the parse goes on splits.
- **The decision.** A parse ends with a `LimitError` of kind `LimitCompute` if
  and only if its total exceeds `Compute`, also when it would otherwise fail
  with a syntax error. Under the default limit, which applies to each pass on
  its own ([Default Limits](#default-limits)), the total and the counter in
  these rules are those of the pass, and each pass has a limit of its own. A
  stream under its default limit, which rises with
  each demand, ends with it if and only if the events before some demand
  exceed the limit before that demand, or its total exceeds its final limit.
  The decision depends only on the events, so it is the same on every backend
  and at every optimization setting, wherever a backend places its extra
  checks: the counter only grows, and every check compares a part of the sum
  that the decision compares. For a `Document` this holds under the conditions
  that *Units depend on logical state only* below states.
- **Overshoot.** A parse stops at the first check that finds the counter above
  the limit. The units counted after the counter first exceeded the limit are
  at most K + B, plus the units of a sized event that the stopping check
  follows, and the work that counts no unit is at most a constant of the
  grammar for each of them, apart from the work of a `Document` itself
  ([Work of a Document Parse](documents.md#work-of-a-document-parse)). The
  work that a sized event covers is not done when the check after it stops
  the parse, although its units are counted.
- **Observing the context.** A check observes the context, and then the
  memory count of a finite [memory limit](#memory-limit), when at least 256
  units have been counted since they were last observed, and the check at the
  end of the parse (6) observes both; the latency of a cancellation is therefore
  at most 256 + K + B units, plus the units of a sized event that the
  observing check follows, whose work is not done. At every check the context comes first, then the
  memory count, then the compute limit, so when a check finds an error of the
  context and an exceeded limit, the error of the context wins. An observation
  that finds no error starts the interval again.
- **Deliveries keep their place.** No check is moved or merged across the
  delivery of a stream element or of recovered errors to a callback, any
  other callback of the caller, or the commit of an element, and every
  backend checks before each of them. An interruption therefore exposes
  exactly the deliveries, callbacks and commits that precede the check that
  stopped the parse, in the order of evaluation, on every backend and whatever
  the optimizations. Trace events may run up to K + B units past the point
  where the counter exceeded the limit, so the trace of an interrupted parse
  may differ between backends in that span; the trace of a parse that
  completes does not. The profile statistics of calls that began but did not
  complete may differ, as
  [Generated Go Document Tracing and Profiling](observability.md#generated-go-document-tracing-and-profiling)
  allows.
- **Streams.** In a stream, an error other than the end of the input that a
  reader returns together with data ends the parse at the demand of the
  position after that data, and wins over a cancellation first observed after
  the check before that demand (6). A parser that reads ahead holds an error
  or a panic of the reader that it meets, or a unit beyond the resolved
  `Input`, and reports it only when the parse demands its position, raising a
  panic with the value that the reader raised, so the input limit and the
  errors and panics of the reader decide by the demands of the parse, the same
  on every backend, as the default limit does. The emission of an element
  observes the context before it calls the callback and again after the
  callback returns, and the commit of
  the element follows, demands no input and counts its events after that
  second observation, on every backend.
- **Nothing absorbs an interruption.** `#recover`, ordered choice, lookaheads
  and repetitions are evaluated by failing, not by catching an interruption;
  predicates and bindings of typed parsers catch only the run-time error of an
  action; tracing passes an interruption on. An interruption therefore
  reaches the boundary of the invocation unchanged.
- **Input caches are published complete.** A cache of a Document's input, such
  as a table built from its text, is published only after the work that builds
  it, and no check comes between the steps that publish it, so a cache is
  complete or absent.
- **Units depend on logical state only.** The events of a parse follow from
  the grammar, the input, the options and the values of the parse, never from
  the address, capacity or contents of reusable storage, the order of
  iteration over a map, or time. The reusable state of a Document is part of
  its input: for a given artifact, input and options, the units of a Document
  parse are a function of the operations on it since its creation, provided
  that no earlier operation was interrupted by a context, since the memory
  counts of an artifact repeat. They are the same on every backend and at
  every optimization setting, and so is the decision of a limit, under two
  conditions: no earlier operation was interrupted by a context, and on none
  of the artifacts compared was an operation since its creation, this parse
  included, interrupted by the memory limit or had its retained caches dropped
  by it ([Memory Limit](#memory-limit)). The memory count depends on the
  backend, so whether it stops a parse or drops the caches, and therefore what
  later parses reuse and count, can differ between backends.

### Default Limits

`Limits` has four fields, and a zero value selects the default of its field:

| Field | Bounds | Default |
| --- | --- | --- |
| `Compute` | the [compute units](#compute-units) of the parse | `max(2^20, 1024 * n)` |
| `Memory` | the storage the parse takes into use, in bytes ([Memory Limit](#memory-limit)) | `Unlimited` |
| `Input` | the length of the input | `2^31−1`, the longest input of any parse |
| `Depth` | the nesting of recursive rule calls ([Limits](#limits)) | 100,000; the generated default |

The limits are those of the whole parse. `Compute` covers both passes of
[strict-first recovery](#strict-first-recovery), and `Depth` applies to each pass.
An explicit `Compute` limit applies to the sum of the units of the two passes. The
default, which a zero `Compute` selects, applies to each pass on its own, in
batch parses, in [Documents](documents.md#recovery) and in streams: a pass stops
when its own units exceed the default budget of a parse of its mode. For the
strict pass that is the default of the parse with recovery off, also when the
parse inserts, so the strict pass stops where that parse does. The recovery
pass has the default of its own mode.

Here `n` is the length of the input in the position unit of the parse: bytes
for `Bytes`, code points for `CodePoints`. `Input` has no smaller default
because the default `Compute` already grows with `n`, and `Memory` has none
because, outside missing-token insertion, the memory a parse allocates is at
most proportional to its cost plus the input
([Time and Memory](#time-and-memory)). `Memory` does not count the list
of reported errors, which the parse hands to the caller.

`WithLimits` sets the fields field by field. A nonzero field overrides the
value an earlier `WithLimits` of the same invocation set, and a zero field
leaves it unchanged; a field that no option sets takes its default. The
options of a `Document` call apply in the same way over the limits the
`Document` was constructed with. No value resets a field to its default once
an option has set it.

Every parse has a budget. A
parse that has neither a limit nor a context therefore runs controlled. The
value `Unlimited` (the largest `uint64` in Go, `Number.MAX_SAFE_INTEGER` in
TypeScript) disables the budget; with no context and no finite `Memory`
either, the parse runs without a control. `LimitError.Limit` reports the resolved limit, and the
default is `Unlimited - 1` at most. One constant disables every field of
`Limits` but `Input`, for which it selects the longest input, and a field added
to `Limits` takes the same zero and `Unlimited` meaning.

`Input` bounds the length of the input in the position unit. A batch parse,
a recognition and the creation of a Document compare the length of the input
with it before any parsing work; a Document does so again at every `Parse`, for
the text it holds after its edits. An input of exactly `Input` units is
accepted. A longer input fails with a `LimitError` of kind `LimitInput`: `Limit`
is `Input`, `Used` is zero and `Requested` is the length of the input. The
check costs O(1), except that `CodePoints` counts the code points of an input
whose byte length passes the limit. It needs no budget and no context: a
finite `Input` alone does not make a parse controlled. It is checked before
a context is consulted, so an input over the limit fails with `LimitInput` even
if the context is already canceled. A generated parser checks it whether or
not it has limit controls.

The resolved `Input` is at most 2^31−1, the longest input of any parse: zero,
`Unlimited` and any larger value select it. No parse accepts a longer input,
on any backend and for every kind of parse: a batch parse, a recognition, a
typed parse, a Document and a stream. Every position, and so every offset in
a node, a memo entry or an error, fits a signed 32-bit integer. A longer input
fails as an input over a smaller `Input` does, with `Limit` 2^31−1.

The same bound holds for the length of the input in its encoding (UTF-8 in Go
and the engines), so that a parser may keep offsets into the encoded input as
it keeps positions. An input in `CodePoints` whose encoding is longer than 2^31−1
units fails before its code points are counted, with a `LimitError` of kind
`LimitInput` whose `Limit` is 2^31−1, `Used` zero, `Requested` the length of
the input in units of the encoding, and `Encoding` the name of the encoding
(`UTF-8`); its message is `parse input limit exceeded: limit 2147483647,
length N in UTF-8`. `Encoding` is empty for every other `LimitInput`. In
`Bytes` the encoding is the position unit, so the check is the one above.

A [reader parse](#reader-input) with a size checks `Input` on its size as a
batch parse checks the length of its string, and a reader of chunks takes the
rule of a stream below.

A stream does not know its length. It fails when the parse demands a unit beyond
the resolved `Input` ([Checks and Interruptions](#checks-and-interruptions)) and
the stream has one, and `Requested` is `Input` + 1, the number of units
through the unit demanded. A parser that reads
past `Input` before the parse demands it fails only at that demand, and not at
all if the parse ends first. A stream of exactly `Input` units completes. As
with the default budget, the outcome does not depend on how the reader splits
the input into reads.

The default is resolved once per entry point, from the input the entry point
receives. It is the budget of the exact `n` however a parser obtains it: a
parser may start with the default of a lower bound of `n`, such as ⌈L/4⌉ for
an input of L bytes of UTF-8 in `CodePoints`, which is at most the default of
`n` since the default does not decrease with `n`, and count `n` when the units
pass it, before it decides. The decision and `LimitError.Limit` are those of
the default of `n`. A [reader parse](#reader-input) with a size takes the
default of its length, and one from a reader of chunks the default of a stream.
A stream does not know `n` up front, so its default is
`max(2^20, 1024 * d)`, where `d` is the number of units up to the furthest
position that the parse has demanded so far, and it never shrinks. A demand is
a point of the plain evaluation ([Checks and Interruptions](#checks-and-interruptions)),
not a read: `d` depends on the input and the grammar, not on how the reader
splits the input into reads, on what a parser reads ahead or on which
alternatives it skips. A parser generated without limit controls spends no
budget and accepts only a zero `Compute` and `Unlimited`.

For a `Document`, `n` is the length of the text at each `Parse`. The strict pass
of the first parse of a `Document` counts at most the total of the strict pass of a
parse of its text from scratch, and every pass counts the events that it performs
([Compute Units](#compute-units)); an explicit `Compute` limit and the default
count the same events. A result that a later parse reuses counts as a call,
and its key if the rule is memoized, where the parse from scratch counts at
least that call, so the strict pass of a later parse counts no more than that of a
parse of the same text from scratch, and under the default limit it completes
whenever that pass does, and returns its result; the
[linear cost proof](../proofs/linear-cost.md#lemma-12-document-units) argues
this and does not prove it. This does not hold of the recovery pass, which can
count more than that of a parse from scratch and so can reach the default limit
where that pass does not. The work of the `Document` itself is not an
event, under an explicit limit as under the default: applying pending edits
to the memo entries that a parse finds, moving or copying the values it reuses, working through what it retains from earlier parses and
copying the diagnostics it returns. Pending edits add at most 128 steps to a
call, since a memo entry that lags behind by more edits is evaluated again
instead of brought up to date, and
[Work of a Document Parse](documents.md#work-of-a-document-parse) bounds the
rest: each entry that a lookup or a store passes was stored by a counted call,
and a `Document` drops an entry that more than 128 edits have passed since a
parse stored it or found it to answer a lookup.

Cancellation and exhausted limits are fatal interruptions, not ordinary
syntactic mismatches. Ordered choice, predicates, recovery, and other grammar
constructs cannot absorb them. An interrupted batch parse returns no partial
Node or typed value. In streaming mode, elements already delivered to the
caller remain delivered; the parser does not retract them. A blocked reader or
caller callback cannot be preempted by a synchronous parser; cancellation is
observed after the call returns.

For a `Document`, a cancellation or option error detected before execution has
touched reusable state preserves its valid caches and last statistics. Once
execution starts, an interruption clears execution memo/repetition state before
the next attempt, because entries can depend on unfinished left-recursion work.
Fully completed input tables may be retained, but incomplete tables are never
published and are discarded. A retry with fresh invocation controls must produce
the same result as parsing the current text from scratch.

In the Go API, `WithContext(ctx)` supplies the context and
`WithLimits(Limits{Compute})` the limit. Backtracking takes no units back:
input that the parse advances over again counts again, so a loop that only
scans input, such as a repeated character class, is bounded by `Compute`.
The units of a stream do not depend on how its reader splits the input into
reads, and neither does its default limit. A cancelled
context returns the error of the context (`errors.Is(err, context.Canceled)` or
`context.DeadlineExceeded`); an exhausted limit returns an error that matches
`runtime.ErrLimit`, and `errors.As` with `*runtime.LimitError` gives the
details. Stream parses and documents are specified in [Streaming](streaming.md)
and [Incremental Documents](documents.md).

A `LimitError` of kind `LimitCompute` reports the check that stopped the
parse: `Limit` is the resolved limit that the comparison which stopped the
parse used and `Used` the counter at that check, so
`Limit < Used <= Limit + K + B`, or up to the units of the sized event that
the check follows ([Checks and Interruptions](#checks-and-interruptions)).
When the check at the end of the parse stops it, `Used` is the total of the
parse. `Used` is counted as the limit is: under an explicit limit it is the
sum of the units of both passes, and under the default limit the units of the
pass that stopped, without those of a pass before it. `Limit` is then the
default budget of that pass, and when the check at the end of the pass stops
it, `Used` is the total of the pass. For a stream under its default limit,
`Limit` is the limit before the demand that the stopping comparison concerns: that of the check before the
demand, or of the comparison after a literal or a chunk of a scan that stands
for it, which can be below the limit at that check; when that comparison and
the comparison of the check's own counter with the limit at the check both
reject, the comparison for the demand decides `Limit`. `Requested` is zero: a
check covers many events, so no request failed. `Used` may differ between
backends within the overshoot; the decision does not.

Every `LimitError` also has `Pass`, the
[pass](#strict-first-recovery) in which the parse stopped, strict or recovery; a
parse without recovery enabled, and a parse that stops before it starts, stop in
the strict pass. A parse that [released what it kept](#memory-limit) for a
recovery pass and then fails with a syntax error stops for memory in the recovery
pass.
[`WithComputeReport`](#reporting-the-units-spent) reports the units of each pass
and their total.

A `LimitError` of kind `LimitCompute` also has `Hotspot`, the rule that the
[profile](observability.md) of the parse ranks first when the limit is exceeded:
the rule with the highest `MaxEvals`, the most evaluating calls at one position
and level, at least 2; a tie goes to the rule with more `Repeats`, then to the
first name in order. Every backend records the profile while the parse runs and
ranks it this way. `Hotspot` is empty when the parse has no profile and when no
rule evaluated twice at one position and level; a profile that earlier parses
also filled ranks all of them. The message of the error names it
(`, hotspot rule R`). It is not the rule that the parse was evaluating when the
check found the limit exceeded.

Every backend counts the same events, so the total of a parse and the
decision of a limit are the same on every backend and at every optimization
setting for the same grammar, input and options, and for a `Document` under
the conditions on interruptions by a context and by the memory limit that
[Checks and Interruptions](#checks-and-interruptions) states. A backend that
counts differently has a defect, not a permitted variation.

### Memory Limit

`Memory` bounds the storage a parse takes into use, in bytes. The count is
the element count of each buffer the parser takes into use times the size of
its element type, and for a map the size of its keys and values: node, list,
field and capture-frame storage, memo entries, slots, first-call sets and hash
indexes, typed values, the input a parser decodes or the index that converts
offsets in the input to positions, the line table, a stream's buffers and the
input that a reader parse holds, the working stacks at the most elements each
has held at once, whatever room its storage has (stacks that do the work of one
stack, one for each type of element, together at the most bytes that all of them
have held at one moment), the records of left recursion,
context memoization, skipped runs, missing-token insertion and Document
reuse, the variable environments and syntax errors the parse builds, and the
strings that actions concatenate and the text they copy out of the input. Not
counted are the caller's input string, which `Input` bounds; the compiled
grammar and other state shared by every parse of it; values handed to the
caller, such as the elements a stream delivers, after they are handed over;
trace and observation output, which goes to the caller's sink; storage that a
parser keeps for reuse after its last use, beyond the peak of its working
stack, if a constant that depends on neither the grammar nor the input bounds
it, as for the closed capture frames of a TypeScript parser; and what the
allocator adds beyond the logical size, such as size-class rounding and map
overhead, except in the chunks of the engine's memo table: the engine counts
each chunk of memo entries, of their records of edits and of their rare parts
at the bytes the Go allocator takes for it, the size class of the request with
the header of an object that holds pointers and is larger than 512 bytes, or
the whole pages of a request larger than 32 KiB. Storage abandoned by backtracking is not returned, and
storage in use stays counted, with the exception of what a parse releases when it
cannot keep it for a [recovery pass](#strict-first-recovery) (below). Capture frames
that a parser keeps on a stack, to which each call gives back the frames it
took when it ends, form a working stack, counted at its peak, so a reused
frame is counted once. A stream returns the storage of the elements it has
delivered, so the count of a stream bounds its window, not its length.
Recovered errors are the exception: a stream retains them for its result
unless a diagnostic limit bounds how many it keeps, so without one they grow
the count of a stream
([Streaming](streaming.md#memory)). Counts depend on the backend, the position
unit and the generated artifact, and for a given artifact, input and options
they are the same on every run, whatever an earlier parse left in a reused
parser.

A finite `Memory` makes a parse controlled, and its checks
([Checks and Interruptions](#checks-and-interruptions)) then observe even
without a context. A check observes the context and then the memory count
once at least 256 compute units have been counted since the previous
observation, and the check at the end of the parse observes both whatever
the units since; an observation that finds neither exceeded starts the
interval again. At every check the context comes first, then the memory
count, then the compute limit: a check that finds the context ended and the
memory exceeded reports the context, and one that finds the memory and the
compute limit exceeded reports the memory. A count above `Memory` fails the parse with a `LimitError` of kind
`LimitMemory`, message `parse memory limit exceeded: limit N, used M`, whose
`Limit` is `Memory`, `Used` the count, and `Requested` zero (except in the stop
of a parse that released what it kept for a recovery
pass, below): memory is checked
at observations, not reserved before an allocation, so the count can pass
`Memory` by what the parse allocates between two observations, which are at
most 256 + K + B compute units apart, plus the units of a sized event that
the later one follows. A parse whose final count is at
most `Memory` succeeds.

A whole-input parse that runs both [passes](#strict-first-recovery) releases the
storage of its strict pass before the recovery pass starts, except the entries of
[adoptable rules](#pass-independent-rules) with the values that they hold and, for a
`#stream` start rule, what a [resume](streaming.md#recovery-in-a-stream) keeps: the
checkpoint and the values of the elements before it. The values count once, whether the
checkpoint, an entry or both hold them. The storage of values is counted as a whole
where a value keeps the whole of it, and not at all when neither the checkpoint nor a
kept entry holds a value, as in a recognition. The memory of the parse is the
larger of the peak of the strict pass and the peak during the recovery pass,
which holds what was kept, until the parse ends, with the recovery memo and the working
state. In a parse of any kind, a stream and a Document included, the recovery pass
releases nothing to stay within `Memory`: a count above it
there fails the parse with a `LimitError` whose `Requested` is zero and whose `Pass` is
recovery.

The input, the memo entries and the checkpoint that a parse keeps only for a
possible recovery pass count against `Memory` while the strict pass runs, whether or
not the input turns out to be valid. The checkpoint counts from the commit that takes
it, at the size of its record and of the lists that it holds, and a new checkpoint takes
the place of the old one in the count. The values of the elements before it are values
of the strict pass, which counts them already, with recovery off too. The checkpoint
adds none.

A check that finds the count above `Memory` in the strict pass releases what is kept
only for the recovery pass, in this order, and counts again after each step:

1. The memo entries, with the values that only they hold where the parse with recovery
   off returns the storage of such values, as a stream does. Elsewhere the values stay
   counted, as with recovery off. The entries are a cache, so recovery stays on without
   them.
2. If the count is still above `Memory`, the input and the checkpoint together, since
   the recovery pass needs both. The parse goes on [strict-only](#strict-only-parses)
   and keeps no input, entry or checkpoint for a recovery pass from then on.

Only the count after the releases can stop the strict pass. A
success is not affected by a release. After the second step a syntax failure returns a
`LimitError` of kind `LimitMemory`. Its `Limit` is `Memory`. Its `Used` is the
count just before the second step, with the input and the checkpoint and without the
entries that the first step released. Its `Requested` is what the count that the check
found, before any release, is above the count that the previous check left, or above the
count at the start of the parse when there was none. Its `Pass` is recovery. A
reader parse that keeps input for a possible recovery pass, a parse of a source
without a size with recovery enabled, also checks the count at each commit,
where it keeps the input that its window drops, and releases there in the same order
when the count is above `Memory`. That check only releases: it
reports nothing and stops nothing, even when the count is still above `Memory`
after the release, and it leaves the interval between observations as it is. So
the strict pass meets every observation where the parse with recovery off meets
it, with the same count once all of this is released, and stops for memory exactly
where that parse stops. The check at a commit and each observation of the memory
count are the checks from which `Requested` measures the increase.

A parse that releases cached entries under `Memory`, the kept entries of a reader
parse or a Document's recovery memo, evaluates the released calls
again in its recovery pass, unless it can answer them from the strict memo. It can
then count more [compute units](#compute-units) than the same parse without the
release. These units count as any others, against an explicit `Compute` limit and
against the default budget of the recovery pass, so either can stop the parse with a
compute `LimitError` where a parse without memory pressure would not stop. Otherwise
the result is the same. The strict pass reads none of these caches, so the units of a valid input do not
change.

A `Document` parse counts the caches the Document retains from earlier parses
from its start. If they alone exceed `Memory`, the Document drops them before
the parse, as `ResetHistory` does, and parses from scratch. With recovery enabled it
drops the recovery memo first, and the strict memo only if that alone still exceeds
`Memory`, as a Document with recovery off does. Retained caches
within `Memory` are kept, so a parse that reuses them can fail where a parse
from scratch would fit; the interruption clears them, and the next parse starts
without them. The count depends on the backend, so a drop or such an
interruption can happen on one backend and not on another, and the units of
the parses after it then differ between them
([Checks and Interruptions](#checks-and-interruptions)).

The reference engine, generated Go and generated TypeScript have the memory
limit; generated TypeScript counts by a model of the sizes of its objects, as
[Generated Parsers](generated-parsers.md) states.

## Modes

The same grammar can be run in several modes. Except where stated, each mode
gives the results that an ordinary parse gives.

| Mode | Difference from an ordinary parse |
|:--|:--|
| Backends | The reference implementation has three backends (closure, recursive bytecode and iterative bytecode). They give identical values, errors and positions, and differ in speed and in the limit of nesting depth. Generated Go and TypeScript parsers implement the same matching semantics; the entry points, features and limits that differ are defined in [Generated Parsers](generated-parsers.md) |
| Recognition | The parse only tells whether the input matches. It gives the same success or failure and the same syntax errors, builds no tree, and skips actions whose values are not needed by predicates. Actions needed by predicates still run and can report run-time errors. The captures that [predicates](../language/predicates.md) read are still built |
| Stream | A parse that reads its input incrementally and hands each element of the [`#stream`](../language/pragmas.md#stream) repetition of the start rule to the caller as it matches. The elements are not part of the value. See [Streaming](streaming.md). Generated TypeScript parsers take the input in chunks that the caller pushes (see [Generated Parsers](generated-parsers.md#streaming)) |
| Incremental | A document that is edited and reparsed reuses results of the previous parse. The result of a parse is the same as that of a parse of the whole new text. See [Incremental Documents](documents.md). Generated Go and TypeScript parsers support a subset, which reuses memoized results |
| Prefix | A named rule is parsed at the beginning of the input without requiring the whole input to be consumed. See [Prefix Parsing](#prefix-parsing) |
