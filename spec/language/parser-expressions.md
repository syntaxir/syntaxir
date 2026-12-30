# Rule Expressions

A Rule Expression is the right-hand side of a Rule Declaration Statement. It
matches a prefix of the input at the current position and either succeeds,
possibly consuming input and producing a value, or fails.

## Evaluation

A Rule Expression is evaluated at a position of the input. If it succeeds,
the evaluation produces an end position, which is the position where the
next expression of a sequence continues, and a value (or no value). If it
fails, it has no effect: the position, the captures and the
[variables](predicates.md#variables) are as they were before it. The following
holds for every expression:

- **Determinism.** The result depends only on the grammar, the start rule, the
  input and the position unit; there is no ambiguity.
- **Order.** The elements of a sequence are evaluated from left to right, and
  the alternatives of a choice from left to right.
- **No backtracking into a success.** Once an expression has succeeded, it is
  not evaluated again with a different result to make a later expression
  succeed: a choice commits to the first alternative that succeeds, and a
  repetition takes as many iterations as it can. This is the behavior of PEG,
  as opposed to context-free grammars.
- **Recorded failures.** A failure records what was expected at its position.
  The farthest failure of a parse is reported as a
  [syntax error](../runtime/parsing.md#syntax-errors).

## Values and the Concrete Syntax Tree

SyntaxIR produces a predictable and consistent concrete syntax tree (CST). When a
Rule Expression succeeds it produces a value, normally a [node](../runtime/nodes.md): a
value together with the range of input that it covers. A rule without an action
produces the value of its body.

| Expression | Value |
|:--|:--|
| Literal, `[...]`, `.`, `a #atomic` | A string node: the matched text, with the range that it matched |
| `_` | No value |
| `a b` | A tuple node whose elements are the values of the elements of the sequence that have a value, in order |
| `a / b` | The value of the alternative that matched; the choice itself creates no node. If that alternative has no value, the value is `nil` when another alternative has one; when no alternative has a value, the choice has none |
| `a*`, `a+`, `a #repeat(n,m)` | A list node whose elements are the values of the iterations |
| `a?` | The value of `a`, or `nil` if `a` did not match |
| `label:a` | The value of `a` |
| Rule call | The value of the called rule |

The following rules determine the shape of the tree.

1. **One value per rule.** A rule produces a single value, whose kind is
   determined by the top-level expression of the rule body:
   - `rule a = "x" "y"` produces a tuple node of two string nodes.
   - `rule b = "x" / "y" "z"` produces the value of the alternative that matched
     (a string node or a tuple node).
   - `rule c = "x"` produces a string node.
   - `rule d = a` produces the value of rule `a` unchanged.
   - `rule e = _` and `rule f = -"x"` have no valued element and produce the **unit**
     `()`: a tuple of no elements, with the range that the rule matched. A rule call
     that returns it contributes it as an element.
2. **Sequences are tuples.** The expressions written in a row form a tuple of
   the values of the elements that have a value, even when there is only one:
   `-ws b $$` is a tuple of one element. A parenthesized sequence in a sequence adds its
   elements to the surrounding tuple, so `a (b c)` and `(a b) c` both have the elements
   of `a b c`; a group creates no value. A choice of which some alternative has a
   value, an optional expression of an expression with a value and a repetition are
   each one element, and a sequence inside one of them forms a tuple of its own:
   `("a" "b")? "c"` is a tuple of an optional tuple and `"c"`. A choice or an optional
   expression without a value adds no element (rule 5).
3. **Repetition iterations.** An iteration is the value of the repeated expression.
   An iteration that has no value is the unit with the range that it matched.
4. **Rule names.** With [source information](../runtime/nodes.md#source-information), a node
   that a rule without an action creates **in its own body** carries the name of that
   rule. Nodes received from other rules keep their own name: `rule d = a` produces
   the node of `a`, named `a`. The value of an action is final in the same way: if
   an action returns a node of its rule's body (`x:a => $x`), that node is not named
   by any rule.
5. **Expressions without a value.** The following expressions have no value and
   never appear as elements of a tuple:
   - anchors: `^^`, `$$`, `^`, `$`;
   - cut (`#cut`), discard (`-a`), bottom (`_|_`), top (`_`), lookahead (`&a`, `!a`) and
     [predicates](predicates.md).

   An optional expression `a?` that does not match does have a value, `nil`,
   which appears as an element when `a` has a value. When `a` has no value and is not of type `_|_`, `a?` has no value either and adds no element. A choice is alike: when some alternative has a value, the choice is one element, which is `nil` when the alternative that matched has no value; when no alternative has a value, the choice has no value and adds no element. So on the input `qa`, `x:("q" (-"a" / "b"))` gives `(("q" nil))`, while `x:("q" (-"a" / -"b"))` gives `(("q"))`. When `a` has the [type `_|_`](types.md#top-bottom-join-and-meet), such as `_|_` or `_|_ "b"`, it never matches, so `a?` matches only the empty input and is `nil`, of type `*_|_`, one element as for any `a` with a value; `a*` is the empty list, of type `[]_|_`, and `a+` never matches and has the type `_|_`. A choice joins the types of its alternatives, so an alternative of type `_|_` adds nothing to its value, and a capture in it is never made and reads as `nil`.
6. **Suppressed construction.** Atomic (`a #atomic`) and discard (`-a`) do not build
   the values of their operands, which saves work and keeps the tree small.
7. **Whole input.** A parse succeeds only if the [start rule](../runtime/parsing.md#start-rule)
   matches the entire input; see [Parsing](../runtime/parsing.md#whole-input).

## Operator Summary

| Syntax | Name | Consumes input |
|:--|:--|:--|
| `"..."` | literal | yes |
| `[...]`, `[^...]` | character matching | yes |
| `.` | any character | yes |
| `name`, `level(name, binding)` | [rule call](#rule-calls) | depends on the rule |
| `_` | top | no |
| `_\|_` | bottom | no |
| `^^` / `$$` | beginning / end of input | no |
| `^` / `$` | beginning / end of line | no |
| `a b` | sequence | yes |
| `a / b` | ordered choice | yes |
| `(a)` | grouping | yes |
| `a #repeat(n)`, `a #repeat(n,m)`, `a*`, `a+` | repetition | yes |
| `a?` | optional | yes |
| `&a` / `!a` | positive / negative lookahead | no |
| `a #atomic` | atomic | yes |
| `-a` | discard | yes |
| `#cut` | cut | no |
| `label:a` | capture | yes |
| `{ expr }` | [Predicate Action](predicates.md) | no |
| `@name(...)` | diagnostic/metadata [attribute](attributes.md) | depends on the attribute |
| `#atomic`, `#repeat(...)`, `#recover(...)`, `#missing`, `#stream`, `#ignorecase` | behavioral/structural pragma | depends on the pragma |

"Consumes input" states whether the expression can advance the input position.

### Precedence

Operators bind in the following order, from tightest to loosest. Parentheses
override the order.

| Precedence | Operators | Kind |
|:--|:--|:--|
| 1 (tightest) | `*`, `+`, `?`, `#repeat(...)`, `#atomic`, `#recover(...)`, `#missing`, `#stream`, `@name(...)` | postfix |
| 2 | `label:`, `&`, `!`, `-` | prefix |
| 3 | `a b` | sequence |
| 4 (loosest) | `a / b` | ordered choice |

For example, `[0-9]+ #atomic` applies atomic construction suppression to the repeated character class,
`x:a*` captures the repeated expression, and `"a" "b" / "c"` is `("a" "b") / "c"`.
Postfix operators are applied from left to right and can be stacked (`a*?`).
For example, `a* #atomic` creates one string node for the whole repetition, while
`(a #atomic)*` creates a list of string nodes. Prefix operators can also be stacked
(`!&a`). Parentheses group an expression when an attribute must apply to a
larger expression.

## Terminals

### Literals

A literal `"..."` matches the given decoded character sequence and produces a string node.
For public grammar ASTs, malformed UTF-8 bytes in `Literal.Value` each decode as U+FFFD;
comparison uses the same sequence in both position units. This does not rewrite the AST
or change string constants in actions. Matched text retains the input spelling according
to the selected position unit.

```sxir
rule a = "abc"
```

### Character Classes

A `[...]` character class matches a single code point that is one of the listed
characters or lies in one of the listed ranges, and produces a string node.

```sxir
rule a = [0-9] // a decimal digit
rule b = [0-9a-zA-Z] // a digit or an ASCII letter
rule c = [0-9abc] // a digit, 'a', 'b' or 'c'
rule d = [\-()?] // '-', '(', '?' or ')'
```

A negated character class `[^...]` matches a single code point that is **not**
one of the listed characters or ranges. It fails at the end of the input.

```sxir
rule string = "\"" [^"\\]* #atomic "\"" // characters other than " and \
```

Inside `[...]`:

- `a-z` denotes the inclusive range from `a` to `z`. The upper bound MUST NOT
  be less than the lower bound. Both endpoints MUST be Unicode scalar values;
  a range may span the surrogate interval when its endpoints are scalar values.
- A `-` that is not between two characters (the first item, or the last item
  before `]`) is a literal `-`. Elsewhere, write `\-`.
- `]` MUST be escaped as `\]`, and `\` as `\\`. Parentheses and `?` need no escape.
- `^` immediately after `[` negates the matcher; elsewhere it is literal.
- Whitespace is literal: `[ \t]` matches a space or a tab.
- The escape sequences of [string literals](lexical.md#escape-sequences) are
  available.
- A matcher MUST contain at least one item and MUST NOT contain a literal LF.
  A literal CR is allowed, as in string literals.

### Any Character

`.` matches any single code point, including a line feed, and produces a
string node. It fails at the end of the input.

```sxir
rule comment = "//" (!"\n" .)* #atomic
```

### Top

`_` always succeeds without consuming input and has no value, so a rule whose
whole body is `_` produces the unit `()`, and an alternative `_` of a choice
contributes `nil`. It is useful as a placeholder for a rule whose
body is not yet written, or to make an empty alternative explicit.

```sxir
rule stub = _
rule a_or_empty = "a" / _ // usually written "a"?
```

### Bottom

`_|_` always fails without consuming input. Combined with the
[`@error`](attributes.md#error) attribute, it reports a descriptive error.

```sxir
rule hello = "hello" / _|_ @error("expect 'hello'")
```

## Anchors

An anchor matches a position without consuming input and has no value.

| Syntax | Matches |
|:--|:--|
| `^^` | at the beginning of the input |
| `$$` | at the end of the input (used to ensure that all input is consumed) |
| `^` | at the beginning of the input or immediately after a line feed |
| `$` | at the end of the input or immediately before a line feed or a carriage return |

```sxir
rule a = "hello." $$
```

## Combinators

### Sequence

A sequence `a b` matches `a` and then `b` at the position where `a` ended. It fails
if any element fails.

```sxir
rule a = "a" "b"
```

### Ordered Choice

An ordered choice `a / b` tries the alternatives from left to right and commits to the
first one that succeeds. Later alternatives are tried only if the earlier ones
fail; a successful alternative is never revisited, even if the expressions after
the choice fail.

```sxir
rule a = "a" / "b"
```

### Grouping

Parentheses `(a)` group an expression to override [precedence](#precedence). A group
has the value of the enclosed expression.

```sxir
rule a = "a" ("b" "c")
```

### Repetition

A repetition matches `a` repeatedly.

| Syntax | Meaning |
|:--|:--|
| `a #repeat(n)` | exactly `n` times |
| `a #repeat(n,)` | at least `n` times |
| `a #repeat(,m)` | at most `m` times |
| `a #repeat(n,m)` | at least `n` and at most `m` times |
| `a*` | shorthand for `a #repeat(0,)` |
| `a+` | shorthand for `a #repeat(1,)` |

Repetition is greedy and does not backtrack: it matches `a` as many times as
possible (up to the maximum) and fails only if fewer than the minimum matched.
Explicit bounds MUST be nonnegative integers, and `m` MUST NOT be less than `n`.
Omitting the second bound, rather than writing a negative value, selects an
unbounded maximum.

The value is a list node whose elements are the values of the iterations.
Repetition stops at the first iteration that succeeds without consuming input.
That iteration counts and contributes its value, if any; the minimum is checked
after stopping. It MUST NOT run additional empty iterations to meet the minimum.
This rule applies to batch parsing, recognition, streaming, projected values,
incremental resumption and generated parsers.

For example, `_ #repeat(0)` succeeds with no iterations, `_ #repeat(0,1)` succeeds with one
empty value, and `_ #repeat(2)` and `_ #repeat(2,)` fail on empty input after one successful
iteration. A nullable body can still meet a larger minimum by consuming input:
`("a" / _) #repeat(2)` on `a` succeeds with one consuming iteration and one empty one.
The stopping rule keeps empty matches from looping forever, even with a large
minimum.

### Optional

`a?` matches `a` zero times or once. Its value is the value of `a`, or `nil` if
`a` did not match; it is not a list, and it is one element of the tuple that contains
it. In contrast, `a #repeat(0,1)` is a repetition and produces a list node.

### Lookahead

Lookahead tests the input that follows without consuming it, and has no value.

- `&a` (positive lookahead) succeeds if `a` matches at the current position.
- `!a` (negative lookahead) succeeds if `a` does not match at the current
  position.

```sxir
// An identifier that does not begin with "if".
rule ident = !"if" [a-z]+
```

Captures and variable definitions made inside a positive lookahead remain in
effect after it; the input position is restored. A negative lookahead MUST
NOT contain captures. Failures inside a lookahead are not included in the
expected items of a [syntax error](../runtime/parsing.md#syntax-errors).
Errors that [`#recover`](pragmas.md#recover) recovers inside a lookahead are
discarded when the lookahead ends, whether it succeeds or fails, so `&a` and
`!!a` have the same effect. A recovery inside a lookahead happens only in a
[recovery pass](../runtime/parsing.md#strict-first-recovery), whose result
carries the syntax error of the strict pass even when no recovered error is left.

A capture inside a positive lookahead MUST NOT capture a value that can hold an
error value of `#recover`: one of an expression with `#recover`, or a call of a
rule that has one, directly or through the rules it calls, outside lookaheads
and the `skip` of an Operators Rule. Inside a lookahead, failures are not
recorded, so an error value made there has another position and message than
the same expression gives outside one, while the recovered error itself is
discarded. Such a capture is a compile-time error. Variable definitions inside
a positive lookahead have no such restriction, because no action or predicate
can read an error value.

```sxir
rule main = &(x:item) [a-z]+ => $x  // error: x can hold an error value of #recover in rule item
rule item = "a" #recover(skip="b")
```

## Controlling Construction

### Atomic

`a #atomic` matches `a` and produces a single string node holding the matched text,
without building the internal structure of `a`.

```sxir
// [0-9]+ alone produces a list of single-digit string nodes; #atomic makes it one string node "123".
rule number = [0-9]+ #atomic
```

### Discard

`-a` matches `a` and discards the result: it builds no nodes,
and it has no value. Use it for input that the syntax requires but the tree does
not need, such as whitespace between words.

```sxir
rule s = " "+
rule sentence = word (-s word)+
```

Because `--` is a single reserved token, `--a` is an error rather than a
discard of a discard; write `- -a` for that. A [cut](#cut) is written `#cut`.

### Cut

A cut `#cut` commits to the current alternative: once parsing passes a cut, the
enclosing choice does not backtrack into its other alternatives. Use it to
avoid pointless backtracking where the grammar makes the choice unambiguous.

```sxir
// Matches "ab" but not "ac": after "a", the cut commits to the first
// alternative, so the second alternative is never tried.
rule a = "a" #cut "b" / "a" #cut "c"
```

A cut commits the innermost enclosing choice within the same rule. A repetition
or an optional expression counts as a choice between matching one more time and
stopping: if an iteration fails after passing a cut, the whole repetition (or
optional expression) fails instead of stopping. The effect of a cut never
extends beyond the rule that contains it: it does not affect choices in the
calling rule. Nor does it extend beyond a lookahead: a cut inside the
expression of `&a` or `!a` commits only choices inside that expression, so
when the expression fails after the cut, the lookahead succeeds or fails as for
any other failure of its expression, and the choices around the lookahead can
still try their other alternatives.

### Capture

A capture `label:a` records the value of `a` under the name `label` so that
[actions](actions.md) and [predicates](predicates.md) can refer to it as
`$label`. The label and the `:` MUST be adjacent.

```sxir
rule full_name = first:word " " last:word => Name{First: $first, Last: $last}
```

Captures belong to a **scope**. A scope is a rule body, a single
iteration of a repetition (`*`, `+`, `#repeat(...)`), or an `operand` item or an operator
part of an [Operators Rule](operators-rule.md).

- A capture inside a choice or an optional expression belongs to the enclosing
  scope. If it did not match, its value is `nil`.
- A capture inside the element of a repetition belongs to that iteration. The value
  of the iteration is then a tuple node, made as that of a rule body with captures is (see
  below), and the capture names the element of that tuple that holds the captured value.
- A capture inside a positive lookahead `&` has no element of its own, because the
  lookahead has no value. Its value is kept beside the tuple of its scope and
  stays readable by actions and predicates.

```sxir
// Each element of $rest is a tuple in which op and r name the two elements.
rule expr = l:term rest:(op:("+" / "-") r:term)*
```

A capture is a name for a location in the value of its scope and not a copy of the
captured value, so the tree holds a captured subtree once. Actions read a capture
through `$label`, and `x.$label` reads the capture of a node `x`, such as
an iteration. The captures of a node are part of a parse result only with
[source information](../runtime/nodes.md#source-information).

In a rule without an action, the captures of the rule body belong to the value of
the rule, a tuple node; those of the element of a repetition belong to the value of the iteration
in the same way, with the element as the body, also in a rule with an action, and those of an
[`operand` item](operators-rule.md#operand) without an action to the value of the operand, with
the expression of the item as the body. If the body has a
capture outside the elements of the repetitions in it, whether or not it matched, and its value is
not a tuple that the body creates itself, the value is first wrapped in a tuple of one element, the
value. A capture that did not match is `nil`.

The body creates a tuple itself where a sequence with a value makes the value of the body.
What the body matched decides, so the alternatives of one choice can differ:

| Body, or part of it | Value of the rule, the iteration or the operand |
|:--|:--|
| A sequence with a value, also one of a single element with a value, and a call of a [hidden rule](actions.md#hidden-rules) without an action whose body is such a sequence | The tuple of the sequence |
| A choice | That of the alternative that matched |
| `a?` | That of `a` if `a` matched; otherwise a tuple of one element, `nil` |
| `a #recover(...)`, where `a` has a value | That of `a` if `a` matched; otherwise a tuple of one element, the error |
| A group, or an expression with `#error` or `#diagnostic` | That of its expression |
| Any other expression with a value: a call of any other rule, a capture, a terminal, a repetition, `#atomic`, an inline action | A tuple of one element, the value, also if that value is a tuple |
| An alternative without a value, also a recovered one, where another alternative has one | A tuple of one element, `nil` |

A call of a hidden rule whose body is not a sequence is thus a call of any other rule here, also
where a sequence in it matched, although such a call otherwise contributes what its body does: with
`rule _s = "a" "b" / "c"`, the value of `rule r = _s / x:w "-"` on the input `ab` is `(("a" "b"))`.

```sxir
// 1-2 gives (("1") "-" ("2")), the tuple of the first alternative. 1 gives (("1")): the value
// of the called rule digit is a tuple that digit created, so it is wrapped.
rule range = l:digit "-" r:digit / digit
rule digit = d:[0-9]
```

A capture of an expression without a value, such as `x:&a`, `x:-a`, `x:#cut`
or `x:_`, holds the unit `()`, a node of the empty tuple of type `node[()]`,
with the range that its operand matched. The capture has that value, so it is
an element of its scope like any other capture: on the input `a`,
`x:_ "a"` gives `(() "a")`.

The following restrictions apply:

- A capture made in a match that was undone by backtracking does not survive.
- Captures MUST NOT appear inside `a #atomic`, `-a`, `!a`, the `skip` argument of
  [`#recover`](pragmas.md#recover), or the [`skip`](operators-rule.md#skip) item of a
  Operators Rule.

## Rule Calls

A rule name in a Rule Expression calls the rule at the current position:
the body of the rule is evaluated there. If the body succeeds, so does the
call, with the end position of the body and the value of the rule (the value of
its action, if it has one). The rule MUST be defined; see
[Names](grammar-files.md#names).

A call is evaluated in a scope of its own. The captures made in the body of the
rule are visible only in that body and in the rule's action, and the variables
that the rule defines end with the call; the variables of the calling rules are
visible to the called rule (see [Variables](predicates.md#variables)). Rules
MAY call themselves recursively.

A rule defined with an [Operators Rule](operators-rule.md) can be called with the name
of a binding level using `level(name, binding)`. The keyword and opening parenthesis
must be adjacent; `name(binding)` is not a level call. See
[Level-restricted calls](operators-rule.md#level-restricted-calls).

## Left Recursion

A rule MAY be directly or indirectly left-recursive: it may call itself at the
position where it started, before consuming any input.

```sxir
rule expr = expr "+" term / term
```

A call of a left-recursive rule `R` at a position `p` is evaluated by growing a
seed:

1. While `R` is being evaluated at `p`, a call of `R` at `p` fails. The body
   of `R` is evaluated under this condition. If it fails, the call fails.
2. If the body succeeded, its value is the current result (the seed). The body
   is evaluated again, with calls of `R` at `p` now succeeding with the current
   result. If the body succeeds and ends farther than the current result,
   the new value becomes the current result and step 2 is repeated. Otherwise
   the current result is the value of the call.

A call of `R` at `p` in these steps is any such call, whatever the values of
the variables that `R` reads: unlike memoized results (see [Interaction With
Memoization](predicates.md#interaction-with-memoization)), the current result
is not kept per combination of variable values. With token insertion, a call
inside a lookahead or the `skip` of an Operators Rule is the one exception,
described below.

In an indirect left recursion, one rule of the cycle is grown in this way, and
the others are evaluated again in each iteration. The grown rules are the
leaders, fixed by the grammar: while some cycle of left calls passes through no
leader, the rule declared first among all the rules on such cycles becomes a
leader (see [Rule Facts](../core-ir/attributes.md#rule-facts)). Given the graph
of left calls, the leaders depend on declaration order only. A rule that is not
left-recursive is evaluated once.

Static analysis considers calls that may run before consuming input, including
calls in `#recover(skip=...)` when the expression that it annotates can fail:
recovery returns to the base expression's starting position before trying the
skip. A skip after an expression that always succeeds is never evaluated, so its
calls are no left calls and it does not make the `#recover` nullable. It excludes zero-count repetition bodies and
ordered-choice suffixes when an earlier alternative is proven to succeed on every
input. Success proofs respect cut scopes; calls inside a left-recursion cycle
can read a failing seed and do not prove success. Removing unreachable calls and
refining the proofs continues until the call graph stabilizes. Unknown paths
remain in the graph, so removing an alternative whose unreachability is not
proven by this analysis can still change how an indirect cycle is entered.

In an [Operators Rule](operators-rule.md), the infix and postfix operator parts
are tried after an operand. When an `operand` item can match the empty string,
they may run before the rule has consumed input, so their calls count as calls
before consuming input. The analysis counts them whenever some operand is
nullable, even when a consuming `skip` line runs first and the parts then run
after it, so it is conservative in that case. If the Operators Rule of `e` has
the operand `""` and the postfix part `x`, and `rule x = e "+"`, then `e` and
`x` form a left-recursion cycle. Here `e` is declared first, so it is the
[leader](#left-recursion) of the cycle. On `++`, `e` applies `x` once: the `e`
that `x` calls at the start of the input grows over the first `+` as an
application of `x` of its own, and `x` then matches the second `+`. The
applications nest through `x` because `e` is the leader. If `x` is declared
before `e`, then `x` is the leader and the applications nest through `e`
instead.

A [`#missing`](pragmas.md#missing) literal consumes no input when it is
inserted, so with token insertion enabled the calls after it may also run
before consuming input. The analysis is made twice, without and with
insertion. A recovery pass that inserts uses the one with insertion, and a
recovery pass that does not uses the one without. The
[strict pass](../runtime/parsing.md#strict-first-recovery) of a parse with
recovery enabled uses the **strict analysis**: the analysis without insertion of
the grammar without the `skip` expression of any `#recover`, so that a call in a
skip is no left call in it. A rule that is left-recursive only through an
insertion, such as `a` in `rule a = "(" #missing a "x" / "y"`, is grown only in a
recovery pass that inserts, and every other pass evaluates it once. Its growth
rounds attempt insertions like any other evaluation, so they count toward the
limit of missing tokens. A lookahead never sees an insertion.
Inside a lookahead or the `skip` of an Operators Rule, a call of a growing
inserting rule (one that holds `#missing`, itself or in a rule that it calls, a
lookahead included) reads the current result of the growth that began outside
while that result holds no inserted token, as it does without insertion. While
the result holds one, the rule is grown there again without insertion.

A left-recursion cycle is a set of rules that call one another before
consuming input, as static analysis finds them, without or with insertion: a
grammar must be valid in both modes. A binding of a variable that
the rules of a cycle read, directly or through the rules they call, is a
compile-time error if it may run before a call into the cycle that may run
before consuming input, in the body of a rule of the cycle. Such a binding
would give the call a variable environment other than that of the call being
grown. Which bindings may run before such a call is decided like which calls may
run before consuming input: a binding counts if it is in the part of the body
that precedes the call and may match without consuming input, in any
alternative, repetition, optional or `#recover(skip=...)`, even when the input
consumed after it or backtracking keeps it from reaching the call. A positive
lookahead `&e` before the call returns to its start and keeps its bindings, so
every binding in `e` counts; a negative lookahead `!e` undoes its bindings, so
only those before a call inside `e` count. A binding in a called rule ends with
that call, so it never counts.

```sxir
var k int
rule main = r $$
rule r = {k := k + 1} r "x" / {k < 10} "x"
```

is rejected with `3:11: rule r binds variable k before its left-recursive call
of r; the left recursion reads k`. These are accepted: a binding after the
left call (`r {k := k + 1} "x"`), in an alternative without a left call
(`r "x" / {k := 1} "x"`), after consumed input (`"y" {k := 1} r`), in a
negative lookahead (`!({k := 1} "y") r "x"`), before the
cycle is entered (`main = {k := 5} r $$`), in a called rule (`b r "x"` with
`rule b = {k := 1}`), and of a variable that the cycle does not read.

Because growing tries the alternatives in order, **the recursive alternative
MUST come before the base case**: if the base case comes first, it matches again
with the same length, nothing grows, and the input after it is left over.

```sxir
@start
rule main = a $$
rule a = a "x" / "y"
```

For the input `yxx`, `sxir parse -f sexpr -source-info` prints the left-associative tree

```text
((("y"@a "x")@a "x")@a)@main
```

With `rule a = "y" / a "x"`, the same input fails with
`1:2: syntax error: expected end of input`.

For expressions with
operator precedence and associativity, an [Operators Rule](operators-rule.md) declares
the operators directly instead of requiring one left-recursive rule per
precedence level.
