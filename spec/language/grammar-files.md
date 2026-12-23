# Grammar Files

A grammar file uses the tokens defined in [Lexical Structure](lexical.md). This
chapter defines its structure, the rules for names and definition order, and
the errors that make a grammar invalid.

## Structure

A grammar file, normally written as a `.sxir` file, consists of an optional
package clause followed by a list of Declaration Statements in any order: Type
Declaration Statements `type ...`, Variable Declaration Statements `var ...` and
Rule Declaration Statements `rule ...`.
Type Declaration Statements use Type Expressions; Rule Definitions combine a
Rule Expression with an optional Value Action containing an Action Expression.
An Operators Rule is a specialized Rule Definition.

```sxir
package example
type Number = node[string]
@start
rule main Number = ([0-9]+) #atomic
rule expr Expr = #operators { ... }
```

A hard newline separates top-level Declaration Statements; a semicolon may also
separate them. Definition position and indentation do not affect parsing. The 13
contextual grammar words are interpreted by position, so the same spellings can
be identifiers where a name or Rule Expression is expected.

A multiline Rule Expression must be parenthesized. A delimiter opened by the
expression, such as grouping parentheses or braces around a Predicate Action
or Value Action block, permits its contents to span lines. An outer
Operators Rule brace does not by itself make an operand or operator expression
multiline. Semicolons and statement newlines separate Declaration Statements,
Operators Rule items, struct fields and action-block statements. A newline ends a
statement, so a semicolon on a later line than the statement it follows, or a second
semicolon, is an empty statement, which is an error everywhere. The `{` of a type
definition stays on the line of its `=`, and an action or action block stays on the
line of its `=>`, unless a delimiter encloses both. In an action, a newline before a
binary operator, `.`, `=>`, a constructor `{` or an index `[` ends the expression
unless a delimiter encloses it, and the `[` of an index follows its operand directly,
without white space or a comment.

An empty file has no rules, and so no start rule, which makes it an invalid
grammar (see [Start Rules](#start-rules)).

### Package Clause

`package <name>` names the package of the grammar, with an identifier. If
present, it MUST be the first item of the file, after its
[declaration attributes](#declaration-attributes), if any. The package name does not
affect parsing. The reference implementation records it, writes it back when
it formats the grammar; the package name of generated Go code is given when the
code is generated.

### Grammar AST Source Metadata

Source-bearing public grammar nodes expose a `SourceInfo` with `Pos` and `End`
for one continuous half-open source interval, from the first token of the node
to its last: the span of the struct type of `type T = { ... }` is its braces, not
the `=` before them. The interval excludes leading and trailing comments owned
at its boundaries but includes comments inside it.
The metadata also includes normalized `LeadingComments`,
`TrailingComments` and `LeadingDetachedComments`, and an optional
`DiagnosticPos`. `End` is exclusive. `Diagnostic()` returns `DiagnosticPos`
when present and otherwise `Pos`, preserving token-specific error locations
when the span begins earlier. Each such node provides `Source() *SourceInfo`
and implements `SourceNode` for generic inspection. Programmatically built AST
nodes may leave source metadata zero-valued.

The package clause is `File.Pkg`: `File.Pkg.Name` is the package name, and
`File.Pkg.SourceInfo` carries the clause metadata. `OperatorsRule.SkipSource` carries metadata for the
whole skip clause, from the `skip` keyword through its expression.
`Grammar.Clone()` deep-copies source metadata, including
detached-comment storage; `SourceInfo` itself does not expose a clone method.

Normalized ownership is serialized in explicit `source` and `skipSource` objects. Exact comment tokens and formatter layout are not part of
those objects. JSON-decoded grammar ASTs therefore do not guarantee lossless
source formatting. Normalized comment strings preserve content whitespace and
line endings; each detached entry is one paragraph. Older JSON may omit these
metadata objects. Comment grouping and node ownership follow
[Comment Grouping and Ownership](#comment-grouping-and-ownership).

JSON carries the comments that a node owns, as the normalized strings of its
`source` object, and nothing else. `grammar.Format` writes them again for the
nodes that stand on lines of their own when the grammar has no layout, as after
`ast.UnmarshalJSON` or when built by hand: the package clause, type, variable and
rule declarations, the fields of a struct type, and the `skip`, `operand`,
`level` and operator lines of an operators rule. Detached paragraphs come first,
each after a blank line, then the leading comments directly before the node; a
trailing comments go at the end of the node's last line, one comment for each string of
`TrailingComments`, in order, separated by a space. A statement that ends in a `;`
owns the comments after the `;` on its line after those before it. The declaration
attributes of a rule own comments the same way: an attribute follows the one
before it on its line unless it owns leading or detached comments or follows a
trailing comment, and a lone block comment detached between two attributes of a
line stays between them. The rule declaration owns the comments on the lines
between its last attribute and `rule`, as `keywordComments` and
`keywordDetachedComments` (`RuleDef.KeywordComments` and
`RuleDef.KeywordDetachedComments`), and they are written there. The declaration
attributes of the package clause and the comments before `package` are owned
in the same way, by `Pkg`. The comments inside a declaration header belong to the
declaration as `headerComments`, one normalized string per comment in source
order, and no node inside the header owns them. The header runs from the keyword
to the `=` or `~` that ends it: the comments before the name, between the name
and the `=` or `~`, and around the tokens of a rule's result type (`rule /* c */
main /* d */ T /* e */ = ...`) or a variable's type (`var /* c */ x /* d */ int
/* e */ = 1`), and before the package name of a package clause. The header of a
variable declaration without a value ends after its name and type. The comments
after the `=` or `~` are not in the header: the body that follows, the type of a type declaration, the
expression of a rule or the value of a variable, owns them like any node owns the
comments before it. An Operators Rule level and an infix operator have headers too, from
`level` to the `{` that opens the level, around its name, and from `infix` to the
associativity, and own their comments as `headerComments` in the same way. A struct field owns the comments between its name and its
type the same way as `headerComments`. A header stands on one line, so these comments are
block comments without a line terminator (LF, CR or CRLF), and each string is the text between the
`/*` and the `*/` of its comment. They are written after the keyword, or after the field name, each as
`/*`, the string and `*/`, so each reads back as the same string, and the comments that a body owns before its first token
are written after the `=` or `~`. A string that ends in
a line terminator (LF, CR or CRLF) is written as `//` lines, one for each line of the
string, and any other string as a block comment,
which is also how a trailing comment over several lines is written. `grammar.Format`
writes every line terminator outside a block comment as LF, as the lexical
rules treat LF, CR and CRLF alike: the text of a line comment, set by hand or
parsed, reads back with LF in place of CR and CRLF. The inside of a block
comment is written as it is, so a block comment keeps the line terminators of
its string. Each string
of `TrailingComments` is one comment, so the boundaries between the comments of a
line (`/*a*//*b*/ // c`) come back, written with one space between them. A text that
was a block comment ending in a line terminator therefore comes back as line
comments, and the spacing inside a block comment is the normalized one. Block
comments nest, so the `/*` and `*/` of a string that pair up are written as they
are, which writes the nested comments of parsed source back. A string set by
hand may hold a `*/` that closes no `/*`, which would end the comment, or a `/*`
that no `*/` closes, which would leave it open: they are written `* /` and
`/ *`. Formatting
source keeps each owner when statements share a line separated by `;`: a lone
block comment between two of them is detached, so it is written on lines of its
own, set off by blank lines, before the next statement. The
owned comments of other nodes, such as the expressions of a rule body, are in
the JSON but have no place in the formatted output without layout. Comments
that no node owns are not in the JSON. They are the groups that the rules
below leave without an owner: those after a blank line before a closing
delimiter or the end of the file, those that lead or are detached at a comma,
and a group that trails a list element and is replaced by the group that trails
the comma after it; those inside delimiters that enclose nothing else, such as
`{ /* e */ }`; those at a token that no node starts or ends at, such as the
operator of a binary expression or the keyword of an operators line; and those
inside the lists whose layout is kept apart, such as attribute arguments.

The canonical `sxir.sxir` grammar and its source adapter assign the same spans
and owners as the hand-written frontend to every source-bearing node: the
package clause, type and rule declarations, struct fields, operators lines and
constructor field initializers, and the operands, member markers and closing
delimiters of rule expressions, value expressions and types. Each statement or
list element records its own trailing group and the lead (leading group,
detached groups and whether an owner follows) of the next element; a list's
first element takes its lead from the boundary after the opening delimiter. The
grammar keeps the groups of every comment-bearing gap between two tokens, and
the adapter gives them to the outermost node that starts (leading and detached
groups) or ends (trailing group) at that token. The adapter then replays the
tokens of the source to build `SourceInfo.Layout` and the other raw formatter
state, at the tokens where the hand-written frontend records them, so both
frontends build the same layout.

`SourceInfo.Layout` is optional raw formatter state. Its `Before` field retains
comment tokens at a syntax boundary, while `PreviousLine` and `NextLine` retain
the surrounding line relationship. Its `After` field retains the comments
between a list element and the comma that follows it, and its `Trail` field the
comments after that comma that end its line. A nil layout uses canonical formatting.
`grammar.Format` uses stored layout tokens when present, so changing normalized
comment strings alone does not change their formatted spelling or placement.
`Grammar.Clone()` copies the layout and its comment tokens. JSON omits layout;
layout alone does not create a `source` object. Layout is kept at Action
Expression operand boundaries, including unary operands and confirmed lambda
expressions, at constructor field names and at the elements of calls, constructors, list constructors, tuples, the tuple and type
application forms of types, and the arguments of attributes and the parameters of
lambdas, which keep theirs in a `ListLayout`. The delimiters of those forms keep
their comments in the node's `OpenBreak`, `BodyBreak` and `CloseBreak` fields.
The block comments that stand between the tokens of a rule expression are kept
in the `Before`, `After`, `Operator` and `Close` fields of the layout of the
expression they belong to. The comments around a binary operator, before the
`=>` of a lambda or of an inline action in a group, the `*`, `+` or `?` of a
repetition, after a `/`, a label or
a prefix operator, after the `=` of `skip=`, and inside the parentheses of
`#recover` may also stand on lines of their own; the `OpGap`, `Lead` and
`Close` fields keep them with the lines of the tokens around them. `Open`, `Eq` and `Sep` keep those after the `(` and after `skip` of `#recover` and before the `/` of an alternative in its choice, and `Last` of the break before the `)` of a group keeps the comment that trails the group's last token. The comments between the tokens of `#repeat(...)` stay in its `Spelling` field. The comments inside attribute arguments,
lambda parameters and `#repeat(...)` are layout only: unlike owned comments they
are not part of the JSON AST. In a type, the block comments that stand on one
line with the tokens around them are kept in the `Before` field of the layout of
the type they precede, after a `=`, `~`, `[]` or `*`. The comments around a `|`
or `&`, which may end a line or stand on lines of their own inside parentheses,
are kept in the `OpGap` field of the layout of the operand before it and in the
`Lead` field of the operand after it. The comments between the name of a bind
and its `:=` are kept in its `OpGap`, those before the `#` of a pragma or the `@`
of an attribute inside delimiters that do not form an inline gap in the `OpGap`
of the pragma's node or the `Lead` of the attribute's layout, those before an
item of a sequence there in the `Lead` of the item, and those inside
the parentheses of a level call in `Ref.LevelGaps`. The block comments between the `=` of a
rule and the `#operators` of its body are kept in the `Before` field of the
layout of the body, and those between an expression and the `=>` of its action,
in a rule body or on an operand or operator line, in the `After` field of the
layout of the expression. The comments of statements, struct fields, the
lines of an operators rule and the end of the file are kept in the `LineBreak`
values of those nodes, the comments of a declaration, level or infix header in
`File.HeaderComments`, those between the name and the type of a struct
field in `Field.HeaderTokens`, and those inside the `#operators {` that opens
an Operators Rule in `OperatorsRule.OpenComments`. Every comment of a parsed source is kept as
exactly one comment token in one of these places, and `Grammar.AllComments`
returns each of them once.

#### Comment Grouping and Ownership

A comment is a `//` line comment or a `/* */` block comment. The comments between
two tokens are grouped, and each group is assigned to at most one owner: it trails
the previous token, leads the next token, or is detached. The following rules
decide it.

| Event between two tokens | Effect |
|:--|:--|
| Start of the file | No previous token exists, so no group can trail |
| A comment on the line of the previous token | It forms a group at once. Every comment on that line trails the previous token when a line break, a closing delimiter, a `;` or the end of the file follows them; each is a group of its own, and at most the last is a line comment. When a token follows them on that line, only the first can trail that token. A comment-only run on the lines after them is a new group; it never extends them |
| A comment on the line of an opening delimiter `{`, `(` or `[` | The delimiter is not a node, so nothing can own a group that trails it. The comments lead the next token as if they stood on lines of their own: the last group leads it and the earlier groups are detached. Before the closing delimiter, as in `{ // c` and then `}`, they stay the group of the delimiter. The formatter writes them on the line of the delimiter when it formats source, and before the first item when it formats JSON |
| Consecutive `//` comments | One group |
| A block comment | It starts a distinct group and ends any pending group. Switching between block and line comments also ends the pending group. An empty block comment such as `/**/` is a group |
| A blank line | Ends the pending group, and no later group can trail the previous token |
| A group ends while trailing is possible | The first such group trails the previous token and later groups are detached |
| A group ends while trailing is not possible | It is detached; the last group that no blank line ended leads the next token |
| The next token is on the line of the previous token, or a block comment that could trail ends on the line of the next token | If exactly one group exists, it is detached and not guessed to trail or lead, unless the previous token is an opening delimiter (`(`, `[`, `{`) or a comma, when that group leads the next token. With several groups, the first trails the previous token, the groups in between are detached and the last leads the next token |
| A closing delimiter, a statement separator `;`, or the end of the file | The same rules apply, except that the comments on the line of the previous token trail it. A trailing group after a `;` follows those before it. Other groups are detached even when no next token exists; they have no owner, and the formatter keeps their original tokens |

Ownership then follows the construct:

- The leading and detached comments of a declaration belong to the declaration, not
  to its name or its body. A trailing comment after its last token belongs to the
  declaration.
- A comment before a list element belongs to the element, not to the separator that
  precedes it.
- A comma between the elements of a list (the arguments of a call, constructor
  or type application, the items of a list constructor, the elements of a tuple
  value or type) is a token of its own, like a statement separator. The group
  that trails the comma, a comment on the comma's line or one before the
  closing delimiter, trails the element before the comma, and replaces the
  group that trailed the element before the comma, which then belongs to
  nothing. A group that leads or is detached at the comma belongs to nothing.
- A comment at the boundary of a nested expression belongs to the expression that
  contains the boundary.
- A parenthesized group owns the comments adjacent to its delimiters.
- A capture, an atomic expression or an attributed expression does not duplicate
  the ownership of its inner expression only because their spans share a boundary.
- The grammar parser and the AST built by hand-written code have the same owners.

Every comment of a parsed source therefore has at most one owner: it is one
normalized string of one node, in its `LeadingComments`, one entry of its
`TrailingComments` or `LeadingDetachedComments`, or one entry of a
declaration's `headerComments`, `keywordComments` or `keywordDetachedComments`,
or of the `headerComments` of an Operators Rule level or infix operator,
and the owned comments of a node lie outside its span: leading and detached
comments before `Pos`, trailing comments at or after `End`. The one exception is
a postfix pragma (`#atomic`, `#stream`, `#recover`, `#repeat`), whose node is completed at
its `#` before its operand joins it: it keeps the comments before the `#` as its
leading and detached comments. `grammar.Format`
keeps every comment of a parsed grammar with the same owner.

Normalized comment text removes only the `//` marker of a line comment and keeps the
following white space and the line terminator that ends it, as written. For a block comment it removes the outer
delimiters and keeps the content of the first line; on later lines it removes the
indentation and the first `*`. Line terminators and nested comment delimiters stay in the
text. The text is not a copy of every white space detail of the source; exact
comment tokens and layout belong to `SourceInfo.Layout`.

#### Parenthesized Groups in the Public AST

The public AST preserves explicit parentheses in type expressions as
`TypeGroup{Type: ...}` and in action and predicate expressions as
`ActionGroup{Action: ...}`. Both nodes embed `SourceInfo`. A group is transparent
to type resolution, value construction and predicate evaluation; it preserves
the source form for inspection and formatting.

`ast.MarshalJSON` serializes these nodes as interface objects tagged with
`"@type": "TypeGroup"` or `"@type": "ActionGroup"`, including their `type` or
`action` child and `source` metadata. The formatter's `OpenBreak`, `BodyBreak`,
`CloseBreak` and `OneLine` fields retain comment and layout details in memory
but are excluded from JSON. Consequently, JSON preserves the explicit grouping
and normalized source metadata, while formatting after JSON decoding may
normalize layout and is not guaranteed to reproduce exact source text.

#### Comma-Separated Lists

`grammar.Format` writes these comma-separated lists in brackets in one of two
forms: the arguments of a call, the elements of a struct constructor, node
constructor, list constructor, tuple value and tuple type, the arguments of a
type application `T[A, B]`, the arguments of an attribute `@name(1, k=v)`, and
the parameters of a lambda `(a, b) => ...`.

- On one line, `f(1, 2)`, when the list has no trailing comma and no comment that
  needs its own line.
- One element per line, each followed by a comma, the last one included, when
  the list has a trailing comma after its last element, or a comment that needs
  its own line: a line comment, a comment on a line of its own, or a block
  comment over several lines. The elements are indented one level inside the
  delimiters.

```text
f(1, 2)
f(
    1,
    2,
)
```

The comma that a tuple of one element requires, as in `(x,)`, is not a trailing
comma: a tuple needs a trailing comma and two or more elements to be written on
lines. An element that is written over several lines, such as a nested list with
a trailing comma, puts the list around it on lines too. A block comment between
two tokens of one line, as in `f(/* a */ 1, 2)` or `f(1 /* a */, 2)`, stays there
and keeps the list on one line, because moving it would change which node owns
it. A block comment that ends its line, as in `f(1, 2 /* a */` followed by a line
break, is not between two tokens of one line: it puts the list on lines, where it
follows the comma of its element and still trails it.

On lines, comments keep the owner they have in the source:

- A comment that ends the line of an element goes after the element's comma on
  that line, `2, // c`.
- A comment before the comma and a comment after it cannot share a line, since
  a line comment ends its line and the second would belong to another node. They
  are written as they were, the comma on the line after the first:
  `1 // a` and `, // b`.
- A comment on a line of its own between an element and its comma has no owner
  and stays between them.

A block comment between two tokens of one line leads the element after an
opening delimiter or a comma and trails the last element before the closing
delimiter, as in `f(/* a */ 1, 2, /* b */)`, so writing the list on lines keeps
its owner: `/* a */` goes before `1` and `/* b */` after the comma of `2`. A
comment that is not on the line of the comma, such as one on a line of its own
between two elements, does not trail the element before the comma. A blank line
before a comment or an element is kept, and a line holds no trailing white
space.

A block comment that follows an opening delimiter on its line touches it, as in
`f(/* a */ 1)`, `(/* a */ x)` and `x[/* a */ 0]`, and an empty list holding one
is written `f(/* a */)`. A struct type keeps the spaces inside its braces:
`{ /* a */ F int }`.

`#repeat` bounds and `#recover` are not lists. The comma of `#repeat(n,)` and
`#repeat(,m)` is part of its syntax. Format writes the bounds in one canonical
spelling, whichever the source used: `*` for `(0,)`, `+` for `(1,)`, `#repeat(n)`
for `(n, n)` and for `(,0)` and `(0, 0)` (`#repeat(0)`), `#repeat(,m)` for
`(0, m)` and `(,m)`, `#repeat(n,)` for `(n,)` with `n` of 2 or more, and
`#repeat(n, m)` otherwise. They are the same AST. A comment between the tokens
is never dropped. It stays before the token it was before, or moves to the next
token the canonical spelling has, or else to the closing parenthesis. A
repetition with such a comment keeps its pragma form instead of `*` or `+`, so
that the comment keeps its place. A block comment stays on the line, and a
comment that ends its line puts the tokens on lines.

Block comments between the tokens of a rule expression stay between the same
tokens: after an attribute or a pragma, before or after a suffix, around `/` and
`=>`, after a label, a lookahead or a discard, and before the closing parenthesis
of `#recover`. The comments of an action expression do the same around a binary
operator, before the `]` of an index, and around the `;` that ends a statement
of a block, which keeps a statement that follows a `;` and a comment on the
line. A comment inside a rule expression that needs a line of its own stays on
its line, with the owner it has in the source, in the places a rule body records
line breaks: before a sequence item, an attribute, a pragma or `/`, after the
opening brace of a rule, and inside the delimiters of a group, a predicate
block, a list, an index and an action group. A comment on a line of its own
between an operator and an operand of an action expression, between `/` and the
alternative after it, after a label or a prefix operator, before a `*`, `+` or
`?`, before the `=>` of a lambda or of an inline action in a group, or inside the parentheses of `#recover` stays
on its line too, with the owner it has in the source.

An argument of an attribute that is left out is written `nil`; the comma
after the last argument is a trailing comma, as in every other list. Two commas
in a row are a syntax error in every list.

A trailing comma is not part of the normalized grammar: it is kept in the
`TrailingComma` field of `TupleType`, `TypeApp`, `TupleLit`, `Constructor`,
`ListConstructor`, `Call` and `Attribute`, which JSON omits, so a grammar decoded
from JSON formats every list on one line.

`grammar.Load` returns this source-preserving AST. Compilation removes
source-only type and action expression groups from the grammar it runs, without
changing the AST.

### Type Declaration Statements

A Type Declaration Statement `type ...` declares a type name. It is a Type
Definition `type T = S`, which defines a new type from a struct type `{...}` or a
node type `node[U]`, or a Type Alias `type T ~ U`, which gives another name to a type.
Both are defined in the [Type System](types.md#type-declaration-statements).

### Variable Declaration Statements

A Variable Declaration Statement `var ...` declares a parser variable: `var
<name> [<type>] [= <value>]`. At least one of the type and the value is
required.

```sxir
var depth int = 0
var mode string
var seen = false
```

- The type is `int`, `string` or `bool`; any other type is an error.
- The value is an int, string or bool literal (an int literal may be negated);
  `nil` is not allowed. `=` defines the initial value and is not a
  binding. Without a value the variable starts as the zero value of its
  type: `0`, `""` or `false`. Without a type, the type is the type of the
  value. A value of another type than the declared type is an error.
- Every parse, through every start rule and backend, starts with each declared
  variable bound to its initial value.

Actions bind and read declared variables; see
[Variables](predicates.md#variables). A name that is not declared cannot be
read or bound.

### Rule Declaration Statements

A Rule Declaration Statement `rule ...` declares a rule. Its form is a Rule
Definition `rule <name> [<Type Expression>] = <Rule Expression> [=> <Action
Expression>]`, which defines the name for a Rule Expression.
When the rule matches, it produces a single value. The 13 grammar words may be
used as names when the surrounding syntax expects a name.

- The optional Type Expression after the rule name declares the type of the
  value the rule produces. If it is omitted, the type is inferred (see
  [Type Inference](type-checking.md#type-inference)).
- The Rule Expression after `=` is defined in
  [Rule Expressions](parser-expressions.md). An optional Value Action (`=>`)
  uses its Action Expression to build the value from the whole match; it cannot
  be attached to an individual alternative of a choice.
- An Operators Rule is a specialized Rule Definition written
  `rule <name> [<Type>] = #operators { ... }`. It defines operands and operator
  entries rather than an ordinary Rule Expression; entries may have Value
  Actions as described in [Operators Rule](operators-rule.md). A Value Action
  after the closing brace may be omitted or use the explicit `=> ...`
  default form; any other such action is rejected at compile time.

Comments may occur at top-level Declaration Statement boundaries and at statement
or field boundaries inside braces. They are also permitted inside Rule
Expressions and Action Expressions, including predicates and function arguments.
The parser
records comment trivia and may accept it syntactically. Semantic analysis
rejects comments in Declaration Statement and Operators Rule statement headers with a
diagnostic at the keyword of the header; affected headers include package, type, variable, rule,
level, infix-kind and associativity headers. It reads the comments of a header from the
`headerComments` of the package clause, the declaration, the level or the infix operator,
which every representation of the grammar holds, so a grammar read from JSON or built
by a program is rejected as its source is. The comments between the delimiters of a
tuple type, a type application or a parenthesized type in such a header are
ordinary comments of the type, not comments of the header.

A rule is called by writing its name in a Rule Expression at the current
position (see [Rule Calls](parser-expressions.md#rule-calls)).

### Declaration Attributes

A Rule Declaration Statement or the package clause may begin with declaration
attributes, written `@name` or `@name(arguments)` on the lines before `rule` or
`package`. Several attributes may share a line, and further lines of attributes
may follow; a newline MUST separate the last attribute from `rule` or `package`.
Comments may occur between the attributes and before the keyword. The arguments
follow the attribute argument syntax of [Attributes](attributes.md).

```sxir
// The rule where parsing begins.
@start // a comment may follow an attribute
rule main = item*
rule item = "a"
```

Only Rule Declaration Statements and the package clause take declaration
attributes: attributes before `type` or `var` are a syntax error. Attributes
before the first rule of a file without a package clause belong to that rule.
The declaration attributes of a rule are `@start`, defined in
[Start Rules](#start-rules), and `@linear`, defined in
[Declared Linear Cost](#declared-linear-cost); the only declaration attribute of
the package clause is `@linear`. Any other is a grammar error.

## Names

Rule names, type names and variable names live in separate namespaces. Each
rule name MUST be defined at most once, each type name MUST be defined at most
once and each variable MUST be declared at most once. A rule
MAY refer to rules defined later in the file, and a type MAY refer to types
defined later: **the order of definitions has no effect on the meaning of the
grammar**. Every rule named by a Rule Expression MUST be defined.

The names that a definition can use are constrained as follows:

| Kind of Name | Constraint |
|:--|:--|
| Rule | An [identifier](lexical.md#identifiers). Contextual words are allowed when the grammar expects a name. Rule names commonly begin with a lowercase ASCII letter. |
| Type, field | An identifier that begins with an uppercase ASCII letter. Built-in and reserved type names MUST NOT be defined. See [Names](types.md#names). |
| Variable | An identifier, declared by a Variable Declaration Statement. See [Variables](predicates.md#variables). |
| Capture label, level, lambda parameter | An identifier. Captures have their own scope; see [Capture](parser-expressions.md#capture). Variables are the only names a binding `name := expr` may bind. Lambda parameters are variables of the lambda body; see [Built-In Functions](actions.md#built-in-functions). A level name MUST be unique within its Operators Rule declaration. |

## Start Rules

Parsing begins at a start rule. The **start rules** of a grammar are the rules
marked with the declaration attribute `@start`; parsing can begin only at one
of them, and the others are called only from Rule Expressions. One start rule
is the **default start rule**, used when parsing names no rule: the only start
rule, or the one marked `@start(default)`.

```sxir
@start(default)
rule file = stmt*
@start
rule stmt = expr ";"
rule expr = [0-9]+
```

Here `file` is the default start rule, `stmt` is another start rule, and `expr`
is not a start rule. Declaration order does not matter.

The argument of `@start`, if any, MUST be the bare identifier `default`. A
grammar MUST have a start rule and, if it has several, exactly one marked
`@start(default)`; no rule may be marked `@start` twice, and no
[hidden rule](actions.md#hidden-rules) may be marked `@start`. Each violation is a
grammar error. The reference implementation reports these errors only when the
grammar has no other error, so the errors of a grammar under construction come
first. How a parse selects its start rule is described in
[Start Rule](../runtime/parsing.md#start-rule).

## Declared Linear Cost

`@linear` declares that parsing costs at most proportional to the length of the
input: the [class Linear](../runtime/parsing.md#classification). It takes no
arguments and MUST appear at most once on a declaration.

- On the package clause, it declares the cost of parsing from every start rule.
- On a rule, it declares the cost of parsing that begins at the rule, as if the
  rule were the start rule, whether or not it is one.

A declaration covers every rule that parsing from its rule reaches, through rule
calls, the expressions of [attributes and pragmas](pragmas.md), including the
skip expressions of [`#recover`](pragmas.md#recover), and Operators Rules. Once
a grammar can import rules from another grammar, the rules it imports are
covered in the same way: a declaration covers every rule that parsing from its
rule reaches, wherever the rule is defined. The declaration is a check of the
grammar and changes neither matching nor values nor cost.

The promise is that of the class Linear, so it holds under the conditions of
[Classification](../runtime/parsing.md#classification): a parse with
missing-token insertion is outside it, and a grammar declared `@linear` can cost
more than linear time in such a parse.

The grammar is valid only if the [classification](../runtime/parsing.md#classification)
from each declared rule is Linear. Otherwise each cause of the classification,
each reason for the class unknown, and, for the class linear given an
environment bound, each reason for the bound, is an error at its position in the
grammar, or at its rule when it has none. A cause that two declarations share is
reported once. The error names the declaration, gives the witness or reason of
the classification and suggests a rewrite with a link to the recipe of linear
rewrites in the documentation. Each cause comes from one pattern of that recipe:
a repetition restarted after backtracking, a lookahead over a scan, a recovery
skip followed by failure, a left-recursive rule or an Operators Rule that grows
again, a binding that diverges, or a value that grows from itself. The error
gives the rewrite of the pattern of its cause and links to the recipe's section
for it; a reason, and a cause of no pattern in the recipe, gets general advice
and the link to the recipe. The check rests on
the classification, which can be pessimistic: a grammar whose parses do cost
linear time is rejected when the classifier cannot prove it.

```sxir
@linear
package scan

@start
rule main = (A / "a")* $$
rule A = "a" "c"
```

This grammar is valid. With `rule A = "a"* "c"`, a failed `A` gives back the
input that `"a"*` scanned, the cost from `main` grows as n², and the grammar is
invalid:

```text
scan.sxir:6:10: the grammar from start rule main is declared @linear, but the cost can grow as n^2: after the alternative at 5:14 in rule main fails, the later alternative "a" at 5:18 in rule main can start again inside the input that the repetition "a"* at 6:10 in rule A examined; this repeats in the repetition (A / "a")* at 5:13 in rule main; scan once: put the scan and what may follow it in one alternative (see https://syntaxir.dev/docs/cookbook/linear-rewrites/#a-repetition-restarted-after-backtracking)
```

`@linear` on `A` alone is valid in that grammar: parsing that begins at `A`
scans once. The restart is the doing of `main`, which the declaration on `A`
does not cover.

## Errors in a Grammar

A grammar with an error cannot be used to parse. Each error is reported with
the line and column of the construct it concerns in the grammar source (see
[Source Text](lexical.md#source-text)). The classes of error are:

| Class | Examples | Defined In |
|:--|:--|:--|
| Lexical and syntax errors | An unterminated string, an unknown escape, a character that starts no token, a missing `)`, a malformed declaration, a repetition whose maximum is less than its minimum | [Lexical Structure](lexical.md), [Grammar Syntax](syntax.md) |
| Definition and reference errors | A name defined twice, a variable that is read or bound but not declared, a variable declared with an unsupported type or an initial value of another type, a reserved or non-uppercase-ASCII type name, an undefined rule, a call with an unknown level, an unknown attribute or pragma, a header comment, a `#stream` outside its permitted position, a binding before a left-recursive call of a variable the [left recursion](parser-expressions.md#left-recursion) reads | The chapter of the construct |
| Start rule errors | No start rule, several start rules without a default, two defaults, `@start` on a hidden rule | [Start Rules](#start-rules) |
| Type errors | A field that the struct does not declare, a value that is not assignable to the declared type | [Type Checking](type-checking.md#checked-errors) |
| Declaration attribute errors | An unknown declaration attribute, `@linear` with arguments or twice on a declaration | [Declaration Attributes](#declaration-attributes) |
| Declared cost errors | A construct whose cost the classifier cannot prove linear inside the scope of `@linear` | [Declared Linear Cost](#declared-linear-cost) |

The reference implementation reports all lexical and syntax errors of a file
(at most 100), then, if there are none, all definition and reference errors,
then, if there are none, the type errors, then, if there are none, the
start rule and declaration attribute errors, and then, if there are none, the
declared cost errors. This file has three definition
and reference errors:

```sxir
rule main = item $$
rule item = k:"a" => $v
rule other = unknown
rule main = "b"
```

Parsing with it (`sxir parse -g bad.sxir -i a`) reports:

```text
sxir: bad.sxir:4:1: rule main is already defined
bad.sxir:2:22: undefined capture $v
bad.sxir:3:14: undefined rule unknown
```

## Grammar Representations

Besides `.sxir` source files, a grammar can be represented as JSON, which is
the abstract syntax tree of the grammar (the public package `ast` under `pkg/grammar`), and as
a compiled grammar file (`.sxirc`), which holds the bytecode of one mode and
no tree (see [Compiled Grammars](../runtime/compiled-grammars.md) and
[File Format](../bytecode/README.md#file-format)). Source and JSON describe the same
grammar, and a compiled grammar runs it. The `sxir convert` command converts
between source and JSON, and `sxir fmt` formats `.sxir` source files, keeping
comments.

Direct grammar JSON can preserve normalized source positions and comment
ownership.

JSON decoding requires one complete document and rejects trailing
non-whitespace data. JSON and hand-built ASTs must have nonnil required
children and collection entries, and valid
repetition bounds. Pointer cycles and typed nil interface nodes are rejected.
The public `grammar.Validate` function checks this structure before semantic
compilation. `ast.ValidateContext(ctx, g)` checks the same structure and
error order, but may return `ctx.Err()` without a partial diagnostic when its
context is canceled. Neither function changes the AST. `ast.UnmarshalJSON` ignores
unknown JSON fields, while `ast.DecodeJSON` and `grammar.Load` reject them.

### Grammar Sources

The Go package `grammar` (`syntaxir.dev/sxir/pkg/grammar`) reads a grammar from a **source**: one named input in
grammar syntax or in JSON. The package does not run a grammar; compiling and running one belong to the compiler
and the runtime.

| Element | Meaning |
|:--|:--|
| `grammar.Source` | A named input with an encoding. Its supplier is fixed by the constructor that made it. The zero `Source` is empty, unnamed and of encoding `EncodingAuto` |
| `grammar.FromBytes(name, data)` | The source with the content `data`, which the caller MUST NOT modify until the source is loaded |
| `grammar.FromString(name, text)` | The source with the content `text` |
| `grammar.FromReader(name, r)` | The source that `r` supplies. The first load reads `r` in full and the source keeps what it read, so a later load of the source or of a copy gives the same content, or the same read error |
| `grammar.FromFS(fsys, name)` | The source that is the file `name` of the file system `fsys`, read at each load; its name is `name` |
| `s.As(e)` | A copy of `s` with the encoding `e`. `As(EncodingAuto)` restores the decision from the name and the content |
| `s.Name()`, `s.Encoding()` | The name given to the constructor, and the encoding that `As` set, or `EncodingAuto` |
| `s.Decide()` | The encoding in which `Load` reads `s`, with the errors of reading `s` that `Load` has, including `ErrCompiled` |

An `Encoding` is `EncodingAuto`, `EncodingSXIR` (grammar syntax) or `EncodingJSON` (the [JSON form](#grammar-json) of the
AST); its `String` is `auto`, `sxir` or `json`. `EncodingAuto` decides from the name and then the content: the extension
`.sxir` is grammar syntax and `.json` is JSON; any other name is JSON if the first byte of the content other than a
space, tab, carriage return and line feed is `{`, and grammar syntax otherwise. An encoding that `As` set is used as
it is.

`grammar.Load(s)` returns the AST of `s`, which is the [source-preserving AST](#grammar-ast-source-metadata) for
grammar syntax. For JSON it is `ast.DecodeJSON`, so an unknown field, a duplicate key and trailing data are errors,
and the tree MUST pass structural validation. A source that holds a compiled grammar, which begins with the magic of
the [file format](../bytecode/README.md#file-format) whatever the encoding, is an error that wraps
`grammar.ErrCompiled`; test for it with `errors.Is`. Any other error is the error of reading the source or the
errors of the grammar with their positions: the errors of `ast.DecodeJSON` for JSON, and `grammar.SyntaxErrors` for
grammar syntax. They do not name the source: a program that reports them adds `s.Name()`.

A source in grammar syntax that `Load` rejects gives a `grammar.SyntaxErrors`, which `Load` returns as the error itself,
so `errors.As` with a `grammar.SyntaxErrors` target obtains it. It is a non-empty list of `*grammar.SyntaxError`, each an
error of the [lexical structure](lexical.md), of the syntax, or of a check that the parser makes on the source:

| Field | Meaning |
|:--|:--|
| `Pos` | Where the error is, an `ast.Pos`: the 1-based line and the 1-based character column of [Source Text](lexical.md#source-text) |
| `End` | The position just after the text that the error covers, such as an invalid escape sequence; the zero `ast.Pos` for an error at the point `Pos`, such as a missing token |
| `Msg` | The message, without the position |

The lexical errors come first, then the other errors in the order of the source. A source with more than 100 errors
gives 100 of them and one more with the message `too many errors`, at the position where the errors left out begin. The
`Error` text of a `SyntaxError` is `line:column: message`, and that of a `SyntaxErrors` is the text of its errors, one
per line. A `SyntaxErrors` does not unwrap to its elements: `errors.As` with a `*grammar.SyntaxError` target does not
match it.

`grammar.Convert(s, to)` loads `s` and returns the grammar in the encoding `to`, which MUST be `EncodingSXIR` or
`EncodingJSON`: for `EncodingSXIR` the text that `grammar.Format` writes, for `EncodingJSON` the result of
`ast.MarshalJSON`. `EncodingAuto` is an error, and so are the errors of `Load`. `sxir convert` is the command for it.

### Formatting

`grammar.Format(g)` writes the AST `g` as grammar syntax. The text parses back to
[the same grammar](#formatted-text), and keeps the
comments and line breaks that the AST records, so that formatting parsed source preserves its comments; a grammar
without layout, such as one decoded from JSON, is written with a blank line between definitions and one item per
line in blocks. A line comment of the layout ends its line, so a line break follows it wherever the layout places
it. Layout built by hand may also put a line break where the syntax ends a declaration, a struct field, a statement of
a block or a line of an Operators Rule: a line comment, a gap over several lines or a block comment over several lines
inside the expression, type or action that stands there, with more of the statement after it. The parser records no
such layout, as a line break there ends the statement. So may owned comments over several lines before the body of a declaration. `grammar.Format` then writes
that expression, type or action between parentheses, where it may span lines and which read back as a group, with
those comments inside them; for a binding of a block, the bound value takes them, and the body of a type definition,
which takes none, has the comments after the `{` or `[` that opens it. For the layout of parsed
source it writes no parentheses of its own. `FormatExpr`, `FormatActionExpr` and `FormatType` write a single parser expression, action
expression or type in the same way. Their `Context` variants, [below](#context-aware-formatting-and-collection),
add cancellation, and `FormatSyntax` writes the [projection](#syntax-projection). The functions do not modify the AST.

#### Formatted Text

Two ASTs are **the same grammar** when they are equal as trees after the following changes to
each, applied from the leaves up:

1. The source state is set to its zero value: the `source` and `skipSource` objects (source
   positions and owned comments) and the state that JSON omits (`SourceInfo.Layout`, the
   `LineBreak` fields, `OneLine`, `TrailingComma` and the other formatter state).
2. A list or map that is nil is taken as empty, and a subtree that appears at several places as a
   separate copy at each.
3. A `Group`, `TypeGroup` or `ActionGroup` is replaced by its child.
4. A `Seq` of one item gets `Top` as a second item, and a `Choice` of one alternative gets
   `Bottom` as a second alternative.
5. The action of a `Predicate` that is a `Block` of one statement is replaced by that statement.
6. A `Unary` `-` whose operand is an `IntLit` of value $v$ is replaced by an `IntLit` of value
   $-v$, computed exactly.

Each change leaves out a difference that grammar syntax does not write. A group is the
parentheses around an expression. A sequence of one item and a choice of one alternative have no
spelling of their own, so `grammar.Format` writes them with a placeholder (step 4), which matches
the empty input without a value, or never matches. The two forms of a predicate of one statement,
and a negative integer constant and the negation of its magnitude, have one spelling. Header
comments are compared as they are: each is written as `/*`, its text and `*/`, which reads back
as the same text. The owned comments and the source
positions are not compared: formatting moves the positions, and the comments it keeps are
described above.

`grammar.Format(g)` writes the following text for a valid AST `g`. Each node is written as the
tokens that the tables below give, in the order shown, with the tokens of its children in their
places. Tokens shown with a space between them are written with white space, a comment or both
between them; tokens shown together are written together, except where a comment of the layout
stands between them in the source as the [lexical rules](lexical.md#adjacency) allow. The
one exception is the `*` of an optional type: when a comment starts its element, the `*` and
the comment are written apart, so that the `*` does not meet the `/` that opens the comment.
Two `*` of optional types stay together, as `**`. The package clause comes first, then the declarations in their order, each starting a line of its
own. Read in the other direction, the tables also say which node the parser builds: reading the
written form of a row gives the node of that row, with the nodes read from the places of its
children, and parentheses that the tables add read back as a group. The exceptions are the forms
that steps 4 to 6 identify: `e _` reads back as a sequence of two items and `e / _|_` as a choice
of two alternatives, `{s}` as a predicate whose action is `s`, and a negative integer constant
other than the minimum `int` as the `Unary` `-` of its magnitude.

| Node | Written form |
|:--|:--|
| Package clause with a name `p` | its declaration attributes, then `package p` on a line of its own |
| `TypeDef` | `type N = T`, where a struct type is written as below |
| `TypeAlias` | `type N ~ T` |
| `VarDef` | `var x`, then ` T` if it has a type and ` = v` if it has a value |
| `RuleDef` | its declaration attributes, each written as an attribute, on the lines before; then `rule N`, then ` T` if it has a result type, then ` = e`, then ` => a` if it has an action, or ` => ...` for a default action |
| Header comments | each `/*`, its text and `*/`, after the keyword (`package`, `type`, `var`, `rule`, `level`, `infix`), or after the name of a struct field |

A rule body $e$ is written as the rule expression $e$ in the context of a choice, below. When
the layout records line breaks in it, the body is written between `(` and `)`, which read back as
a group (step 3). An Operators Rule body is written `#operators {`, then its lines, then `}`,
then the attributes of an `Attributed` around it, each after a space: a line `skip e`, each
operand line `operand e`, then each level `level`, its name if it has one, `{`, its operator
lines and `}`. An operator line is `prefix e`, `postfix e` or `infix A e`, with the
associativity `A`, each followed by ` => a` or ` => ...` when it has an action. The expressions
of these lines are written in the context of a choice. The lines of a block are separated by line
breaks, and the operators of a level are written on one line between `{ ` and ` }`, separated by
`; `, or one per line.

A rule expression is written in a context: a **choice**, a **sequence**, a **prefix operand** or
a **suffix operand**, from the loosest to the tightest. Its kind is one of the same four, as the
table gives; an expression whose kind is looser than its context is written between `(` and `)`,
which read back as a group, and every other expression is written as the table gives. The
contexts of the children are in the table.

| Node | Kind | Written form, with the context of each child |
|:--|:--|:--|
| `Choice` | choice | the alternatives, each in the context of a sequence, separated by ` / `; with one alternative, ` / _\|_` follows it |
| `Seq` | sequence | the items, each in the context of a prefix operand, separated by spaces; with one item, ` _` follows it |
| `Capture` | prefix operand | `name:e`, `e` in the context of a prefix operand |
| `And`, `Not`, `Discard` | prefix operand | `&e`, `!e`, `-e`, `e` in the context of a prefix operand; a space after the operator when `e` begins with the same character (`& &x`, `- -x`) |
| `Repeat` | suffix operand | `e*` for the bounds `(0, ∞)`, `e+` for `(1, ∞)`, and otherwise `e #repeat(…)` with the bounds as [Comma-Separated Lists](#comma-separated-lists) writes them; `e` in the context of a suffix operand |
| `Optional` | suffix operand | `e?`, `e` in the context of a suffix operand |
| `Atomic`, `Stream` | suffix operand | `e #atomic`, `e #stream`, `e` in the context of a suffix operand |
| `Recovery` | suffix operand | `e #recover(skip=s)`, `e` in the context of a suffix operand and `s` in the context of a choice |
| `Attributed` | suffix operand | `e`, then each attribute after a space; `e` in the context of a suffix operand, and between `(` and `)` when it is an `Attributed` itself |
| `InlineAction` | suffix operand | `(e => a)`, or `(e => ...)` for a default action; `e` in the context of a choice |
| `Group` | suffix operand | `(e)`, `e` in the context of a choice |
| `Predicate` | suffix operand | `{s₁; s₂; …}`, the statements of its `Block`, or `{s}` for a single action `s` |
| `Ref` | suffix operand | its name, or `level(name, level)` for a level call |
| `Literal` | suffix operand | the string literal of its value, followed by `i` when it ignores case |
| `CharClass` | suffix operand | `[`, `^` when negated, each range as `lo` or `lo-hi`, `]`; each of `-`, `[`, `]`, `^`, `\` escaped with `\`, LF, tab and CR as `\n`, `\t`, `\r`, and a character that is not printable as `\u{h…}` |
| `Any`, `Cut`, `Top`, `Bottom` | suffix operand | `.`, `#cut`, `_`, `_\|_` |
| `BeginInput`, `EndInput`, `BeginLine`, `EndLine` | suffix operand | `^^`, `$$`, `^`, `$` |

A string literal is written between quotes, with `\"` and `\\` for the quote and the backslash,
`\n`, `\t` and `\r` for LF, tab and CR, `\u{h…}` for every other character that is not printable
(a letter, mark, number, punctuation, symbol or the ASCII space), and every other character as it
is. An attribute is
`@name`, or `#name` for a pragma attribute, followed by its arguments between `(` and `)` when it
has any: the positional arguments in order, then each keyword argument as `key=v`, in the order
of `KeywordOrder` and then in sorted order, separated by `, `. An argument is `nil` for an empty
slot, an integer, the string literal of a string, `true` or `false`, or a rule expression in the
context of a choice, which is written between `(` and `)` when it is a case-sensitive `Literal`
or when its text begins with a rule reference named `true`, `false` or `nil`.

An action expression is written in a context of precedence 0 to 7, the levels of the
[operator table](actions.md#operator-precedence-and-types) with 0 for a whole expression, and is
written between `(` and `)` when it binds more loosely than its context:

| Node | Written form, with the context of each child |
|:--|:--|
| `Binary` of precedence $p$ | `l op r`, `l` in the context $p$ (or $p + 1$ for a comparison, which does not chain) and `r` in the context $p + 1$; in parentheses when the context is above $p$ |
| `Binary` `[]` (an index) | `x[i]`, `x` in the context 7 and `i` in the context 0; `x` in parentheses when it is a nonnegative `IntLit`, a `StringLit`, a `Constructor`, a `ListConstructor` or a `Lambda` |
| `Unary` | `-x` or `!x`, `x` in the context 6, with a space after `-` when `x` begins with `-`; in parentheses in the context 7 |
| `FieldAccess` | `x.name`, `x` in the context 7 |
| `Cast` | `x.(T)`, `x` in the context 7, and in parentheses when it is a nonnegative `IntLit` |
| `IntLit` | its decimal value, with `-` when negative; in parentheses in the context 7 when negative. The minimum `int` is one literal |
| `StringLit`, `BoolLit`, `NilLit` | its string literal, `true` or `false`, `nil` |
| `CaptureRef`, `VarRef` | `$name`, or `name` for a parameter of a lambda; `name` |
| `Call` | `f(a₁, a₂, …)`, each argument in the context 0 |
| `Constructor` | `T{f₁: v₁, …, a₁, …}`, the field initializers and then the positional arguments, each in the context 0 |
| `ListConstructor` | `[]E{x₁, …}`, `E` written as an operand of `[]` and each item in the context 0 |
| `TupleLit` | `(x₁, x₂, …)`, each in the context 0; `(x,)` for one element and `()` for none |
| `Lambda` | `(p₁, p₂, …) => b`, `b` in the context 0; in parentheses in every context above 0 |
| `ActionGroup` | `(x)`, `x` in the context 0 |
| `Block` | `{s₁; s₂; …}` on one line, or `{`, the statements one per line, and `}` |
| `Bind` | `name := v`, `v` in the context 0 |

A type is written as follows: a `TypeRef` as its name, a `TypeApp` as `name[A₁, …]`, a
`ListType` as `[]E` and an `OptionalType` as `*E`, a `JoinType` as its types separated by ` | `
and a `MeetType` as its types separated by ` & `, a `TupleType` as `(A₁, A₂, …)`, `(A,)` for one
type and `()` for none, a `StructType` as `{ F₁ T₁; F₂ T₂ }` on one line or as `{`, a field per
line and `}`, and `{}` without fields, and a `TypeGroup` as `(T)`. A join or a meet is written
between `(` and `)` where it is the element of `[]` or `*` and where it is an operand of a join or
of a meet, except a meet as an operand of a join.

The layout chooses among the forms above and adds to them, and does nothing else. It chooses a
comma after the last element of a list, which puts the elements on lines; a struct, a block or a
level written on lines; the parentheses around a rule body; the parentheses around an expression,
type or action that stands where a line break ends a statement and holds one outside its own
delimiters, as [Formatting](#formatting) describes; and the pragma form `e #repeat(…)` of a
repetition whose bounds have a `*` or `+` form, when a comment stands between its tokens. It
adds comments and line breaks between tokens. Every comment that `grammar.Format` writes is one
comment token, and it writes a line break only where the syntax allows one: between statements,
inside a delimiter that the expression opens, and after a line comment there. The comments that
it writes for the comment strings of the AST are those described in
[Grammar AST Source Metadata](#grammar-ast-source-metadata).

### Validation of a Grammar AST

`grammar.Validate(g)` checks the structure of a grammar AST before compilation or
formatting and returns the first `*ast.ValidationError` in a deterministic
traversal, without changing the AST. `ast.ValidateContext(ctx, g)` performs the
same checks in the same order and returns `ctx.Err()`, without a partial
diagnostic, if it observes cancellation. Cancellation is cooperative and is not a
bound on latency. Both functions walk iteratively, impose no size limit, and MUST
NOT run concurrently with a mutation of the AST.

A `ValidationError` has a `Path` that uses JSON field names and zero-based indexes
(`$.file.decls[0].expr.expr`), the closest known diagnostic position `Pos`, and a
message `Msg`.

Validation rejects every tree that grammar syntax cannot write: a node that has
no spelling where it stands, or whose spelling there reads back as another node,
and every tree whose text the reference parser does not read. So
`grammar.Format` of a valid AST always parses, and the AST of every grammar
that the parser reads is valid.

| Rejected | Allowed |
|:--|:--|
| A nil grammar; a missing required child; a nil entry in a node collection | Shared subtrees, each checked where it stands; genuinely nil optional children |
| An interface that holds a typed nil pointer; an unsupported embedded node type | |
| A pointer cycle | |
| A repetition whose minimum is negative, whose maximum is negative but not -1, or whose finite maximum is smaller than the minimum | The maximum -1, which means unbounded |
| A character range whose `Lo` or `Hi` is not a Unicode scalar value (0 through 0x10FFFF except 0xD800 to 0xDFFF), or with `Lo > Hi`; a character class without ranges | A range that spans the surrogate interval; overlapping ranges |
| A `Seq` without items, a `Choice` without alternatives, an `Attributed` without attributes; a `JoinType` or `MeetType` of fewer than two types; a `TypeApp` without type arguments | The other empty collections, which source writes empty: a struct, tuple, call, constructor or list without elements, an Operators Rule or level without lines, a lambda without parameters |
| A name that is not an identifier, a reserved name that begins with `_`, and a declaration, capture, lambda parameter, variable reference, call or constructor named `true`, `false` or `nil` | A rule named `_x`, which is hidden; a rule reference named `true` |
| A type named `node` without type arguments, or with one of the names of concrete syntax tree types (`terminal`, `Match`, `Seq`, `List`, `Operator`, `Error`, `Missing`) | |
| Declaration attributes, keyword comments, keyword detached comments or header comments of a package clause without a name, which `grammar.Format` does not write | |
| A pragma attribute (`Pragma` set) other than `#ignorecase` and `#missing` without arguments, or one on a declaration or the package clause | Any `@` attribute name and arguments |
| An `OperatorsRule` other than the whole body of a rule, alone or under one `Attributed` of `#ignorecase` pragmas; an operator whose kind is not `prefix`, `postfix` or `infix`, an infix operator whose associativity is not `left`, `right` or `none`, or a prefix or postfix operator with one or with `headerComments` | |
| A `Block` other than the whole action of a rule, an inline action, a predicate, an operand or an operator line; a `Bind` other than a statement of a block or the action of a predicate | A block without statements |
| A `CaptureRef` with `Param` set whose name is no parameter of an enclosing lambda; a `CaptureRef` without `Param`, or a `VarRef`, whose name is one | A call whose function is named like a parameter |
| A field access whose name begins with a lowercase letter, except `startPos`, `endPos`, `children`, `expected` and `message` | A field name that begins with an uppercase letter; `$name`, which reads the capture `name` |
| A declaration whose text, as `grammar.Format` writes it, nests deeper than `ast.MaxNestingLevels` (500) levels, counted as [Limits](lexical.md#limits) counts them, with the error `nesting too deep` | |
| A node deeper than `ast.MaxNestingDepth` (50,000), with the error `nesting too deep`. A declaration, and an attribute of the package clause, is 1 deep, and each node below it one deeper than its parent, except a `Group`, `ActionGroup` or `TypeGroup`, which adds nothing, and a negative `IntLit` other than the minimum `int`, which adds two, as its text reads back as a `Unary` of an `IntLit`. The parser applies the same bound, so the text of a valid AST reads back | Any number of siblings, such as the items of a sequence, which add no depth |
| A header comment, of `headerComments` of a declaration, the package clause, an Operators Rule level or infix operator, or a struct field, that holds a line terminator (LF, CR or CRLF), which its header, standing on one line, cannot hold | A header comment without a line terminator, the empty one included, which is written `/**/` |
| A header comment that is not the content of one block comment, which `grammar.Format` writes between `/*` and `*/` as it is: one that holds a `*/` that closes no `/*` of it or a `/*` that no `*/` of it closes, or that ends in `/`, which would open a comment with the `*` of the closing `*/`, with the error `header comment is not the content of one comment` | Nested comments, as in `a /* b */ c`, and a `/` or `*` elsewhere, as in `/a` and `*` |
| A comment string that `grammar.Format` writes as a block comment and that nests more than `ast.MaxNestingLevels` block comments, counting the comment and the pairs of `/*` and `*/` in the string, with the error `nesting too deep` | A comment string written as line comments, and the unpaired `/*` and `*/` that `grammar.Format` breaks apart |
| A string that is not valid UTF-8: the value of a `Literal` or `StringLit`, a string argument of an attribute, or a comment string (the leading, detached and trailing comments of `source`, those of the file included, and the keyword, keyword detached and header comments of a declaration, the package clause or a struct field, and the header comments of an Operators Rule level or infix operator), or the text or content of a comment token of the source layout, which JSON omits but `grammar.Format` writes. Neither JSON nor grammar text holds one: encoding it as JSON, or formatting it and parsing the text, would replace each invalid byte with U+FFFD | Any string of Unicode scalar values, U+FFFD and U+0000 included |
| A comment token of the source layout whose text the lexer does not read as that comment, which `grammar.Format` writes as it is: text that holds anything other than comments, a line comment that holds a line terminator, a block comment that does not close or closes before its end, or the text of a comment that stands for a run of comments that is not those comments separated by spaces and tabs, or a comment of the run whose text is not one comment, with the error `comment text is not one comment` | A line comment; a block comment, nested ones and one over several lines included |
| A `Binary` operator other than `\|\|`, `&&`, `==`, `!=`, `<`, `<=`, `>`, `>=`, `+`, `-`, `*`, `/`, `%` and `[]` (an index); a `Unary` operator other than `-` and `!` | |

Validation is structural. It does not resolve names, check the types of actions,
validate attribute arguments or enforce the semantics of an Operators Rule;
compilation does. It does not check source layout, except that every string in it
must be valid UTF-8 and the text of each comment token of it one comment, and checks
comments only for their nesting, their encoding, and for line terminators in headers and
their content. Compilation and the generators run structural
validation themselves. `grammar.Format` and
`ast.MarshalJSON` expect a structurally valid AST.

### Grammar JSON

`ast.MarshalJSON` serializes the AST using the `json` tags of its fields. Each
interface node has an `"@type"` member such as `"RuleDef"` or `"Literal"`. Parsed
metadata is written under `source` or `skipSource`; formatter layout
and exact comment tokens are omitted.

| Function | Behavior |
|:--|:--|
| `ast.UnmarshalJSON(data)` | Accepts exactly one complete JSON value, optionally followed by white space, and runs structural validation. It rejects `null`, trailing values or other data, and numbers that overflow their Go destination. Unknown fields are ignored; duplicate keys follow `encoding/json` |
| `ast.DecodeJSON(data)` | As `UnmarshalJSON`, and also rejects unknown fields and duplicate keys at every object. A `*ast.JSONDecodeError` reports the JSON path and the zero-based byte offset of such an error; malformed JSON wraps the standard syntax error |

A null field is reported by path (for example `$.file.decls[0].type.fields[0]`)
and does not cause a panic during compilation.


An attribute (`Attributed`, `Attribute`) holds `args`, an ordered list of integers,
strings, booleans, null slots and expression nodes, and `kwArgs`, which maps names to
the same forms. A string literal argument is a string; with the suffix `i`, as in
`@custom("q"i)`, it is the expression node of a literal that ignores case, which
`@error` and `@diagnostic` reject where they need a string. A case-sensitive
literal in parentheses, as in `@custom(("q"))`, is the expression node of a `Group`
around the literal, so `grammar.Format` writes an argument that is a case-sensitive
`Literal` node in parentheses. `@custom(2,)` and `@custom(2)` both yield `[2]`: a comma after the last
argument is a trailing comma, as in other lists. An empty argument is written
`nil`, as in `@custom(nil, 2)`, which yields `[null, 2]`. An argument that begins with
`true`, `false` or `nil` is that constant, so `grammar.Format` writes an expression
argument that begins with a rule reference of such a name in parentheses.
Keyword arguments follow positional arguments in source, and strict decoding rejects
a repeated keyword. Integer constants use the native `int` range; the minimum
integer is formatted as the single value that [Integer Literals](lexical.md#integer-literals)
accepts, such as `-9223372036854775808` for a 64-bit `int`, and a negative
constant is put in parentheses as the operand of a field access, an index or a
cast. Parsing the result preserves the value, and the minimum is read back as
one constant, so it stays a literal where one is required, as in the initial
value of a variable.

### Source-Only AST Nodes

Source-only syntax has dedicated nodes. An explicit Rule Expression group is
`Group{Expr}`; formatting and JSON preserve it and compilation removes it. Source
`#` pragmas use `Repeat` (`#repeat`), `Atomic` (`#atomic`), `Recovery` (`#recover`)
and `Stream` (`#stream`); compilation lowers recovery and streaming to their
executable representation without changing the source AST. A braced action sequence
is `Block{Statements}`: a single statement stays in `Predicate.Action`, and a nonempty
multi-statement block executes its statements in order like adjacent Predicate
Actions. Empty predicate blocks, braced Value Actions and `InlineAction` nodes can be
parsed, formatted and serialized, but semantic checking or compilation rejects them
as unsupported. Compilation does not change the caller's AST, and a compiled parser
keeps a copy of the grammar it was compiled from, so a later change to the caller's
AST does not change the parser. `Grammar.Clone()` returns an independent copy.
Compilation, the generators and the checks read an AST as the tree that it denotes. Two ASTs
that differ only in the formatter's layout (`SourceInfo.Layout` and the other source state
that JSON omits), in a list or map that is nil in one and empty in the other, or in a subtree
that one shares between several places and the other copies at each, give the same errors
and, when they compile, parsers and generated code that give the same results.

### Literal Matching Values

An `ast.Literal.Value` is valid UTF-8, as every string of a valid AST is, and
matches as its sequence of characters. A Go string such as `"\xc3"`, which holds a
byte that is not valid UTF-8, is rejected by validation, and so by compilation and
generation; the literal `"\uFFFD"` (`"�"`) matches each invalid byte of the input.
String constants in actions are separate from matching literals. Matched text
follows the input: with byte positions it keeps the consumed bytes, and with
code-point positions it is decoded; so in byte mode `text($capture)` distinguishes
a valid U+FFFD from an invalid input byte that the same literal matched.

### Context-Aware Formatting and Collection

`grammar.FormatContext`, `FormatExprContext`, `FormatActionExprContext` and
`FormatTypeContext` produce the same text as `Format`, `FormatExpr`, `FormatActionExpr` and
`FormatType`. On cancellation they return an empty string and the context error, never
partial text. `Grammar.RulesContext`, `Grammar.AllCommentsContext`,
`Grammar.TypesContext` and `Attribute.ExpressionArgsContext` return the contents of
their ordinary counterparts in the same order (declaration order for rules and types;
positional arguments followed by keyword arguments in sorted order; the traversal of
`AllComments`), or a nil slice and the context error on cancellation. Cancellation is
cooperative in every case, and the AST MUST NOT be mutated while these functions run.

### Syntax Projection

`grammar.FormatSyntax(g)` (command line: `sxir fmt -syntax`) prints the recognition
syntax of a grammar and leaves the AST unchanged. It omits Type Declaration
Statements, result types, Value Actions, metadata attributes, captures and `#recover`
wrappers; it removes groups whose parentheses are not required for precedence or
layout; and it keeps Predicate Actions and the pragmas that affect recognition,
including `#repeat`, `#atomic` and `#stream`. A predicate that refers to captures or to
values produced by omitted syntax MAY not work in the projection. Comments on retained
forms follow the layout rules of the formatter; comments attached only to omitted
forms MAY be omitted. `-syntax` cannot be combined with `-w`, `-l` or `-check`.
