# Pragmas

A `#` pragma changes the behavior or structure of the immediately preceding
expression, except `#cut` and `#operators`, which stand where an expression would. Pragmas apply from left to right in written order. Parenthesize a
sequence when a pragma should apply to the complete sequence rather than its
final item. Character classes in square brackets are primary Rule Expression forms, not pragmas.
Diagnostic and metadata `@` attributes are defined separately in
[Attributes](attributes.md).

Pragmas have pragma-specific argument syntax. For example, recovery retains
the named `skip` argument in `#recover(skip=expression)`; it does not use the
generic positional and named argument binding of attributes.
The name is adjacent to `#`, and an argument list is adjacent to its name:
`#repeat(2)` is valid; `# repeat(2)` and `#repeat (2)` are syntax errors.

| Pragma | Description |
|:--|:--|
| `#recover(skip=e)` | On failure, skips input matching `e` and continues parsing |
| `#missing` | With opt-in Closure parsing, inserts a nonempty literal at an empty range |
| `#repeat(n)` | Repeats exactly `n` times |
| `#repeat(n,)` | Repeats at least `n` times |
| `#repeat(,m)` | Repeats from zero through `m` times |
| `#repeat(n,m)` | Repeats from `n` through `m` times |
| `#stream` | Hands each element of a repetition to the caller as soon as it matches in a stream parse |
| `#atomic` | Returns one string node and suppresses construction of the values of the elements inside it |
| `#ignorecase` | Makes the string literals written in the annotated expression case-insensitive, for ASCII letters; see [`#ignorecase`](#ignorecase) |
| `#cut` | Stands in place of an expression and commits the enclosing choice; see [Cut](parser-expressions.md#cut). It takes no arguments: `#cut(` is an error |
| `#operators { ... }` | Declares an [Operators Rule](operators-rule.md). It MUST be the whole body of a rule, with its `{` on the same line; anywhere else it is a syntax error |

## `#ignorecase`

`e #ignorecase` makes every string literal written in `e` match the ASCII
letters of its characters in either case. A literal written with the suffix
`i`, such as `"select"i`, is case-insensitive without the pragma (see
[String Literals](lexical.md#string-literals)).

```sxir
rule keyword = ("select" / "from") #ignorecase
rule select = "select"i
```

The pragma is lexical. It reaches the literals of `e` at any depth: under a
sequence, a choice, a repetition, a lookahead (`!` and `&`) or a capture, and in
the expression arguments of other pragmas, and in the expression of an
[inline action](actions.md#inline-value-actions) written in `e`, though an inline
action is otherwise a call. It does not reach a rule that `e` calls, including
a rule that the expression of such an inline action calls, and it does not
change a character class, which is already a set of characters. Folding is ASCII only, as for the suffix:
`"é" #ignorecase` matches `é` and not `É`.

The pragma takes no arguments. Its expectations show each case-insensitive
literal with its suffix, so `("select") #ignorecase` expects `"select"i`. The
`#missing` pragma inserts the spelling written in the literal, without the suffix
and without any change of case. The pragma follows an expression, like the other
behavioral pragmas, and applies from left to right, so `"a" #ignorecase "b"`
folds only `"a"`.

An [Operators Rule](operators-rule.md) is the whole body of its rule, so the
pragma follows its closing brace on the same line:

```sxir
rule expr = #operators {
    skip " "*
    operand "one" / [0-9]
    level { infix left "plus" }
} #ignorecase
```

The pragma then covers the literals of the operands, the operators and the skip
expression of the rule. It is the only pragma that may follow an Operators
Rule; any other is a syntax error.

## `#recover`

On failure, `#recover(skip=e)` records the syntax error and starts matching
`e` from the annotated expression's initial position. If `e` matches and
consumes input, the expression produces an error value covering the skipped
input and parsing continues.

A parse recovers only on an input that the strict pass rejects
([Strict-First Recovery](../runtime/parsing.md#strict-first-recovery)). In the
strict pass, and in a [strict-only](../runtime/parsing.md#strict-only-parses)
parse, `#recover` is inert: it fails when its expression fails, records nothing
and does not evaluate `e`. What the rest of this section says of a failure
holds of the recovery pass.

```sxir
// If a statement fails, skip through its next semicolon.
rule stmt = s:(let / assign / call) #recover(skip=[^;]+ ";") => $s
```

A recovery is not a choice, so a [cut](parser-expressions.md#cut) passed in
the annotated expression or in `e` commits the innermost choice around the
recovery, whether or not the recovery succeeds.

The skip expression cannot contain captures and must consume input. Recovered
errors are returned with the resulting node. Backtracking that undoes a
recovery also removes its error, and so does the end of a
[lookahead](parser-expressions.md#lookahead) or of the
[`skip` of an Operators Rule](operators-rule.md#skip) that the recovery is in.
A capture inside a positive lookahead cannot hold a recovered value
([Lookahead](parser-expressions.md#lookahead)). A recovered expression's type is the join
of its original type and `error`, and an error value is assignable only to a type that admits `error`
(see [Type System](types.md#assignability)).
A capture inside the annotated expression is not made when the expression fails and is recovered, so
its type is `*T`, as inside an optional expression ([Types of Captures](type-checking.md#types-of-captures)):
in `(x:"a" "b") #recover(skip="z")`, `$x` is `*node[string]`, while `x:("a" "b") #recover(skip="z")`
captures the recovery itself, a tuple node or an error value.
A recovery of an expression with a value is one element of the sequence around it, the value of the
expression or the error value, also when the expression is a sequence or a call of a hidden rule whose
elements would otherwise be elements of that sequence: `"x" ("a" "b") #recover(skip="z")` has two
elements, the second a tuple or an error value.
`Parser.Parse` returns a recovered value together with a `SyntaxErrors` error
listing the diagnostics of the recovery pass: the syntax error of the strict pass,
which comes first, then the recovered errors, without the first one equal to it
([Recovery Pass](../runtime/parsing.md#recovery-pass)). If the recovery pass later fails, the parse returns
only the syntax error of the strict pass. A no-value expression, including lookahead or a predicate,
remains no-value after recovery, though its error is recorded. An expression whose type is [`_|_`](types.md#top-bottom-join-and-meet), which never matches, is the exception: its recovered type is the join of `_|_` and `error`, which is `error`, so a recovery of it produces an error value covering the skipped input. Besides `_|_` itself, a sequence with an element of type `_|_` has that type, whatever its other elements are, and so does a choice whose alternatives all have it, a repetition of at least one such element such as `(_|_)+`, such an expression grouped or with attributes other than recovery, a capture or an `#atomic` of it (a capture has the type `node[T]` of the type `T` of its operand, and `node[_|_]` is `_|_`; an `#atomic` matches only where its operand matches, so an `#atomic` of an expression that never matches never matches and has no value), and a call of a rule without an action or a declared type whose body has it, which is then the rule's type, also when the rule only calls itself, as `r = "a" r`: so `("a" _|_) #recover(skip="z")` is of type `error`. An expression without a value keeps no value also when its operand has type `_|_`, as `-_|_` or `!_|_` does, and `a?` and `a*` match the empty input, so they do not have type `_|_`: `(_|_)?` is `nil`, of type `*_|_`, and `(_|_)*` is the empty list, of type `[]_|_` ([Top, Bottom, Join and Meet](types.md#top-bottom-join-and-meet)), and a recovery of either keeps that value as it does for any expression with a value.

Recovery proceeds in these steps.

1. The annotated expression is tried. If it matches, nothing else happens.
2. If it fails, the syntax error of the annotated expression is recorded once step 4
   recovers. It is built as the [syntax error](../runtime/parsing.md#syntax-errors) of
   a parse is, but only from the failures inside this evaluation of the expression:
   its position is the farthest of them, with the items and messages recorded there. A
   failure outside the expression, such as one of an alternative tried before it that
   reached farther, does not count. If no failure was recorded inside, as when a
   predicate or `_|_` failed, the position is where the expression started, and
   nothing was expected.
3. The parser returns to the position where the annotated expression started and
   matches the skip expression there. The skip expression is matched from that
   starting position, not from the position of the failure, so the error position
   is usually inside the skipped range.
4. If the skip expression matches and consumes input, the value of the annotated
   expression is an error value and parsing continues after the skipped input. The
   failures inside the expression then count for no later error; those inside the
   skip expression do, as any others.
   If it fails or consumes nothing, there is no recovery and the annotated
   expression fails as usual. A `#recover` in a repetition therefore cannot loop on
   empty skips.

The error value has the skipped input as its range and the recorded error with its
position as its message (`1:5: expected a name`); `Node.Text()` returns the
message. In an action it is a node with that range and no value: `text(x)` is the
skipped input and `.Value` is `nil` (see [Field Access](actions.md#field-access)). Its `Kind` is `KindError`, and it encodes as `{"start", "end", "error"}`
(see [Nodes and Values](../runtime/nodes.md#json-encoding)).

Recovery applies to every failure inside the annotated expression, however deeply
nested; the nearest enclosing `#recover` handles it. Attributes and pragmas apply
from the innermost outward in the order written, so `@error(...) #recover(...)`
labels the expression before recovery and the recorded error carries the label,
whereas in `#recover(...) @error(...)` the label applies to the recovered
expression, which fails only when recovery is impossible, so the label is used only
in that case.

A recovery on a path that the parser then abandons is discarded with the path; a
memoized result carries its recovered errors, so a reused result still reports
them. If the recovery pass fails in the end, also because recovery is impossible,
the parse returns the syntax error of the strict pass, which does not list the
first items of the skip expression, and not the errors recovered earlier. The Go
and command-line results are defined in
[Parsing](../runtime/parsing.md#syntax-errors).

## `#stream`

`#stream` annotates a repetition at the top level of the start rule used by a
stream parse. Each matched element is handed to the caller as soon as it
matches. In a parse of such a start rule with
[recovery](../runtime/parsing.md#strict-first-recovery), of any entry point, the
recovery pass resumes after the elements that the strict pass matched
([Recovery in a Stream](../runtime/streaming.md#recovery-in-a-stream)).

```sxir
// Receive a log one record at a time.
@start
rule main = ^^ header records:record* #stream $$
```

Handed elements are not included in the repetition's returned list, so the
predicates after the repetition cannot read a capture that holds it, nor take
the text of a capture made before it, which a stream cuts unless the capture
holds a string node; bind a variable before the repetition to carry a text
across it. A stream parse builds no value of its start rule and does not
evaluate the rule's action, which may read them. Once
handed over, an element is final and the parser does not backtrack before it.
If a stream diagnostic callback is selected, committed recovery errors within
an element are reported immediately before that element is handed over. A
diagnostic callback error stops the parse without handing over that element;
errors from branches later backtracked are never reported.

Therefore a rule body contains at most one `#stream`, on the complete body or a
top-level sequence element, also an element of a sequence grouped in such an
element (`"h" ("a" item* #stream)`), or on the expression that such a body or
element captures, through any number of nested captures (`x:(y:item* #stream)`).
`#recover` cannot wrap the same repetition in either order, and a rule on a
left-recursion cycle cannot have `#stream`, because growing the cycle would
evaluate delivered elements again. In an ordinary
parse, `#stream` has no effect. A stream parse with no `#stream` on its start
rule is an error. The entry points, placement rules, errors and options of stream
parsing are defined in [Streaming](../runtime/streaming.md).

A stream parse reads only as much input as needed and may discard each handed
element with preceding input and memoization data. Decoding a complete
character needs no future bytes; an incomplete UTF-8 prefix needs more bytes
or actual EOF, while a non-EOF reader error terminates parsing. The first
zero-width successful repetition iteration is handed over once and stops the
repetition even below its minimum; a minimum failure then returns an error
without retracting the handed value. Ordinary repetitions use the same stop
and count rule.

## `#atomic`

Postfix `expr #atomic` matches `expr` but returns a single string node
and suppresses construction of the values of the expressions inside it. It does not
commit to the match: ordinary PEG backtracking and choice behavior remain in
effect.

## `#repeat`

`#repeat` takes positional nonnegative integer bounds only. Its comma
distinguishes an exact count from an unbounded maximum: `#repeat(n)` is exactly
`n`, `#repeat(n,)` is at least `n`, `#repeat(,m)` is at most `m`, and
`#repeat(n,m)` is bounded. The pragma applies to the immediately preceding
expression; parenthesize a sequence to repeat it as a unit. Named bounds are
not accepted.


## `#missing`

`#missing` takes no arguments and may annotate only a nonempty literal. In a
parse that supports insertion, a positive `WithMissingTokens(n)`
allows that literal to insert its entire expected string when the ordinary
match fails, in the [recovery pass](../runtime/parsing.md#strict-first-recovery),
which runs only on an input that the strict pass rejects. The strict pass and a
[strict-only](../runtime/parsing.md#strict-only-parses) parse insert nothing.
Omission or zero disables insertion. A negative effective limit
is a configuration error; parse options resolve once in order, last value wins,
except that [`WithoutRecovery`](../runtime/parsing.md#strict-only-parses) takes
precedence over `WithMissingTokens` wherever it stands.

```sxir
@start
rule main = name ";" #missing $$
rule name = [a-z]+ #atomic
```

Parsing `name` with insertion enabled produces an error value of type `missing`
at EOF and a recovered `SyntaxErrors` entry. The value's `Start` and `End` are
equal, and it has two `string` fields that an action reads as `$x.(missing).expected`
and `$x.(missing).message`.

- `expected` is the text that the literal inserts: the value of the literal, with its
  escapes decoded and without the `i` suffix of a case-insensitive literal, not its
  spelling in the grammar. It is `;` here, `Ab` for `"Ab"i #missing` and a tab character
  for `"\t" #missing`.
- `message` is the error that the insertion recorded, with its position, as `Node.Text()`
  returns it. When the parse [records expectations](../runtime/parsing.md#recording-expectations),
  it is the position followed by the message of the outermost applicable `@error` around the
  insertion, as in `1:5: a semicolon`, or, without one, by `syntax error: expected` and the
  literal as an expected item, as in `1:5: syntax error: expected ";"`. When the parse does
  not record expectations, it is `1:5: syntax error`, with or without an `@error`.

The value encodes with an `expected` member. Partial literal matches are restored completely before insertion;
no source text is invented. An `@error` labels the insertion diagnostic, as for
`message` above, when the insertion happens during the evaluation of its expression, in
that expression or in a rule that the expression calls, directly or through other rules;
of several such labels the outermost applies, the one whose evaluation began first.
Ordinary successful consuming recovery keeps its existing label behavior.

Insertion succeeds at most once per literal site, activation and position on
the current candidate path. The activation is the evaluation of the rule whose
body holds the literal, identified by the position where it began: each call
of the rule that the memo does not answer and each step of a growth of a
left-recursive rule; the lines of an Operators Rule insert for the activation
of the rule whose expression they parse. So nested activations of one rule each
insert at the same position: with `rule list = "[" (list / [0-9])* "]" #missing`,
the input `[[1` inserts both closing brackets at its end, one for each list.
Within one activation a site still inserts at most once at a position, so an
insertion cannot repeat forever where a repetition or a growth takes no input.
The identity holds the position where the activation began, not the call: two
activations of a rule that begin at the same position are one activation for it.
With `rule main = x x $$` and `rule x = "]" #missing`, the empty input fails: the
first `x` inserts `]` at 0, and the second `x`, which begins at 0 as well, cannot
insert there again. The input `]` parses with one insertion. This keeps the
identity a function of positions alone, so the current result of a growth
that a call takes records the insertions of the evaluation that it stands for,
and the identities at a position stay finite, so a nullable repetition or
growth that calls the rule again cannot insert forever. The memo answers no
call of an inserting rule
([Evaluations of Rules](../runtime/parsing.md#evaluations-of-rules)).
Backtracking removes inserted values and diagnostics, but does
not refund attempted insertions. Installing events from a growing LR seed also
costs attempts unless already installed on the path. Returning a selected seed
can exhaust the budget. A selected Operators Rule candidate restores its already
charged synthesis without charging again. A level of an Operators Rule that
takes the settled outcome or the failure of a right operand that the carry of
its evaluation holds ([Expressions That Repeat
Cost](../runtime/parsing.md#expressions-that-repeat-cost)) evaluates nothing
for it, so it attempts no insertion and charges nothing to the budget; it takes
the carry only on a path with the same newest insertion as where the carry was
computed. Exhaustion of the budget
stops the recovery pass, and the parse returns the syntax error of the strict
pass and no tree: the limit bounds recovery, not the parse. It bounds budget, not
the final missing-node count, so abandoned alternatives can exhaust it.

With insertion enabled, a literal that can be inserted consumes no input, so a
rule may be left-recursive only through an insertion; such a rule is grown only
in recovery passes that insert ([Left Recursion](parser-expressions.md#left-recursion)).
Each growth round attempts its insertions again, so its attempts count toward
the limit like any other. Every round starts on the insertions that were on
the path when the call of the growing rule began. The current result keeps
the insertions of its round: a call that takes it records them on the path
again, and the call that grew records those of its result when the growth
ends. The insertions of the round that stopped the growth are dropped, as its
recovered errors are.

Lookahead and the `skip` of an Operators Rule always disable insertion, in the
rules that they call too. Insertion consumes no
input and does not change repetition or LR progress: one zero-progress repetition
iteration counts once, then stops; later LR growth must advance input. Ordered
choice in the recovery pass still selects its first successful alternative,
including one that inserts. Use lookahead when insertion must be restricted to a
particular boundary. A lookahead or a `skip` on a rule that is growing reads its
current result while that holds no inserted token, and otherwise grows the rule
again without insertion ([Growths of Left
Recursion](../runtime/parsing.md#growths-of-left-recursion)).

An input that parses without insertion parses the same way with it, since its
strict pass gives the result. Where the strict pass fails, the recovery pass
evaluates the whole input with insertion, so it need not match the valid parts of
the input as the strict pass does, and it can fail on an input that one insertion
at the place of the error would complete. Among the ways in which it can differ:

- A choice, an option or a repetition takes an alternative that inserts. With
  `rule main = ("x" ";" #missing / "x" "y") "z" #missing $$`, the input `xy`
  lacks only the `z`. The recovery pass takes the first alternative, which inserts
  `;` and succeeds, so the second is not tried, and the pass fails before `y`. With
  `rule main = ("x" ";" #missing)? "x" "y" "z" #missing $$`, or with `*` in place
  of `?`, it fails on the same input too. The parse then returns the syntax error of
  the strict pass.
- The limit stops the recovery pass. With
  `rule main = ("x" ";" #missing "z" / "x")* "y" #missing $$`, twenty `x` lack only
  the `y`. With a limit of 16 the recovery pass stops before it, although every
  insertion that it made was abandoned, and the parse returns the syntax error of
  the strict pass.
- Insertion can add leaders. The analysis of
  [Left Recursion](parser-expressions.md#left-recursion) with insertion counts a
  literal that may be inserted as one that may consume no input, so it can make
  a rule a leader that the analysis without insertion does not, and a different
  set of leaders can change the result where nothing is inserted. With the
  following grammar, `s` matches all of `axw` in the strict pass and not in a
  recovery pass that inserts, although the input holds no `(` and so `s` never
  inserts a literal. So the input `axw`, which lacks only the `;`, gets no recovered
  result. `a`, declared first, leads the cycle of `a` and `s` without insertion; with
  it `s` is a leader as well:

  ```sxir
  rule a = s "x" / a "w" / "a"
  rule s = &"(" "(" #missing s / a
  @start
  rule main = s ";" #missing $$
  ```

A successful recovery pass with insertions returns its tree, and as diagnostics
the syntax error of the strict pass, then the committed diagnostics in encounter
order, without the first one equal to it ([Recovery Pass](../runtime/parsing.md#recovery-pass)); recognition returns
the same diagnostics with no tree. A failed whole-input parse returns only the syntax error of its strict
pass. Each invocation has fresh insertion state, including concurrent and
reentrant invocations.

Whole-input Node parsing, recognition, prefix parsing, Documents and stream parses insert
tokens on the Closure and on both bytecode VMs, with the same results,
diagnostics and compute units, and a compiled grammar keeps the insertions of
its mode; generated Go and TypeScript parsers insert in whole-input Node
parsing, recognition, Documents and stream parses with the same results,
diagnostics and compute units, in Node and typed parses alike. A Document fixes the limit at construction and gives each parse the
whole limit; its recovery memo keeps no result that contains an insertion, so each parse
that completes returns what a parse of its text from scratch with no compute,
memory or nesting limit returns
([Missing Tokens](../runtime/documents.md#missing-tokens)). A stream parse has
one limit for the recovery pass of the whole stream and inserts what the batch
parse of its input does ([Missing Tokens](../runtime/streaming.md#missing-tokens)). A prefix parse is
the evaluation of a whole-input parse without its end-of-input check, so a rule
that ends in an insertable literal inserts it at the end of a fragment
([Prefix Parsing](../runtime/parsing.md#prefix-parsing)). A generated Go parser
exports `WithMissingTokens` only for a grammar with `#missing`, and a generated
TypeScript parser returns a configuration error for a positive `missingTokens`
when its grammar has none. Grammar AST JSON and formatting
preserve the annotation. `missing` is a built-in type, a kind of `error`: the
annotated literal infers `node[string] | missing`, and `missing` is assignable to
`error`. Generated typed values keep the missing-token identity: a `missing` is a
`*Missing` in Go and a `Missing` in TypeScript, and in a grammar with `#missing`, or one that
names the type `missing` without inserting, the type of `error` is the Go interface implemented by `*Error` and `*Missing`, or the TypeScript union
`ErrorValue` of `RecoveredError` and `Missing`
([Generated Parsers](../runtime/generated-parsers.md)).
