# Round Trips

Arata Furukawa · Last revised 2026-12-13

A grammar has three representations besides its source text: its abstract
syntax tree, the [JSON form](../language/grammar-files.md#grammar-json) of that
tree, and a [compiled grammar](../runtime/compiled-grammars.md) that holds the
bytecode of one mode. Tools convert between them, and a conversion that changed
what a grammar parses would change the parser of every grammar that passes
through it. This proof shows that saving a parser as a compiled grammar and
loading it gives a parser that runs every operation of the file's mode as the
saved parser does, and that saving the loaded parser again gives back the bytes
it was loaded from. It also shows that encoding a grammar as JSON and decoding
the text gives back the grammar, up to the formatter's layout, which JSON does
not hold, so that the decoded grammar compiles to a parser that parses as the
first one does, and that decoding and encoding again gives the same JSON.
Finally it shows that the text that formatting writes for a grammar parses back
to the same grammar.

**Status.** The theorems are proved from the rules of the specification that
they cite.

## Setting

Fix a grammar $G$, the options it is compiled with (source information and
default values) and the parser $P$ compiled from it. A **mode** $m$ is one of
`parse`, `recognize` and `document`, and **serves** the operations that
[Scope and Terminology](../runtime/compiled-grammars.md#scope-and-terminology)
lists for it. The **bytecode backends** are the recursive and the iterative
bytecode VM. For a mode $m$, write $M_m$ for the module that the parses of $P$
that $m$ serves run, and $I_m$ for the module that those of them that insert
[missing tokens](../language/pragmas.md#missing) run, which exists exactly
when a rule of $G$ uses `#missing`. A **saved tuple** is
$x = (m, s, M, I)$: a mode, a start rule ($s$ is a start rule of $M$, or the
empty string for its default start rule), a module and an insertion module or
none.

The proof uses the following rules of the specification.

- **(P1) Saving.** Saving $P$ in mode $m$ with the start rule $s$ writes the
  [file](../bytecode/README.md#file-format) of the tuple
  $(m, s, M_m, I_m)$: the file of a mode holds "the module of the grammar for
  the parses of its mode", and the insertion part holds the module of that mode
  that the parses inserting missing tokens run
  ([Scope and Terminology](../runtime/compiled-grammars.md#scope-and-terminology),
  [File Format](../bytecode/README.md#file-format)). A parser loaded from a
  file is saved only in its own mode, and then writes the file of the tuple it
  holds ([Re-Saving](../runtime/compiled-grammars.md#re-saving)).
- **(P2) Execution.** A bytecode backend runs a parse as the
  [Bytecode Specification](../bytecode/README.md) defines it for the module it
  runs: the result of an operation (its value, its positions, its syntax error
  and recovered errors, its run-time error, its compute units and the counts
  it reports, and for a Document every later edit and parse) is a function of
  the module, the insertion module for a parse with a positive limit of missing
  tokens, the start rule, the operation, its options and its input. The module
  holds whether values carry source information and whether the grammar was
  compiled with default values (module items 2 and 3).
- **(P3) Loadable output.** Every file that a compiler writes passes the checks
  of [Load-Time Validation](../bytecode/README.md#load-time-validation): those
  checks hold of every module that a compiler makes, and loading trusts the
  rest to the compiler ([Loading](../runtime/compiled-grammars.md#loading)).
- **(P4) Mode check.** A loaded parser runs an operation only if its mode
  serves it, and otherwise returns the error that names the modes, without
  falling back to another mode
  ([Operations of a Loaded Parser](../runtime/compiled-grammars.md#operations-of-a-loaded-parser)).

## Lemma 1 (Canonical Encoding)

Write $\mathrm{enc}(x)$ for the file of a saved tuple $x$ and, for a file $f$
that loading accepts, $\mathrm{dec}(f)$ for the tuple it decodes to.

1. For every saved tuple $x$ whose file loading accepts,
   $\mathrm{dec}(\mathrm{enc}(x)) = x$.
2. For every file $f$ that loading accepts, $\mathrm{enc}(\mathrm{dec}(f)) = f$.

*Proof.* The [File Format](../bytecode/README.md#file-format) writes a file as
a sequence of parts, each a code of one component of the tuple. Every code is
one of the following, and each is a bijection between the values it encodes
and a set of byte strings in which no string is a proper prefix of another
(a *prefix-free* set):

- A fixed byte (the version, the mode, a boolean) or a fixed byte string (the
  magic): a boolean is the byte 0 or 1, so the code of a boolean is a bijection
  onto $\{0, 1\}$.
- An unsigned integer in its shortest LEB128 encoding: the bytes before the
  last have the high bit set and the last does not, so the encoding ends at the
  first byte without it, which makes the set prefix-free; and "shortest" (the
  last byte of an encoding longer than one byte is not zero) leaves one
  encoding of each integer. A signed integer is the zigzag map, a bijection from
  the integers to the natural numbers, followed by this code.
- A string: its length, then its bytes. A list: its count, then its elements.
  Both are prefix-free when their elements are, as the count fixes where they
  end.
- A sequence of codes, each prefix-free, is a prefix-free code of the tuple of
  their values, and reading the codes from the left decodes each component in
  turn.
- A map from rule indices to bodies (the Flow bodies and the stream bodies) is
  written as the list of its entries in strictly increasing index order, which
  is a bijection between finite maps and strictly increasing lists.
- The pools of an action expression and the operands of an instruction are
  written after a byte that marks the pools that are not empty and the operands
  that are not zero, and a marked pool is not empty and a marked operand is not
  zero. The mark is therefore a function of the values, and the code is a
  bijection.
- The start rule is written as an index into the file's string table, which is
  the module's string table followed by $s$ if that table does not hold $s$.
  The table holds no string twice, so the index of $s$ is determined by $s$ and
  the module, and $s$ is the string at the index.
- The checksum is a function of the bytes before it.

So $\mathrm{enc}$ is a function, and reading a file part by part inverts it,
which is claim 1.

For claim 2, loading accepts $f$ only if each part of $f$ is in the form above:
every integer in its shortest encoding, every boolean 0 or 1, no string table
holding a string twice, the file's string table equal to the module's followed
by the start rule only if the module's table does not hold it, the insertion
part's table equal to the insertion module's, the bodies in strictly increasing
rule order, the marks equal to the pools and operands that are not empty or
zero, no bytes after the insertion part, and the checksum of the bytes before
it ([Load-Time Validation](../bytecode/README.md#load-time-validation)). Each
part of $f$ is then the code of the component that it decodes to, since each
code above has one byte string per value, so $f$ is the concatenation of the
codes of the components of $\mathrm{dec}(f)$, which is
$\mathrm{enc}(\mathrm{dec}(f))$. $\square$

## Theorem 1 (Loading Keeps the Parser)

Let $f$ be the file that saving $P$ in mode $m$ with the start rule $s$ writes,
and $L$ the parser that loading $f$ returns. On either bytecode backend, every
operation that $m$ serves gives on $L$ the result that it gives on $P$, with
every option and on every input. Every other operation returns on $L$ the error
of its mode, and so does the closure backend.

*Proof.* By (P1), $f = \mathrm{enc}(m, s, M_m, I_m)$; by (P3), loading accepts
it; by Lemma 1 (claim 1), $L$ holds the tuple $(m, s, M_m, I_m)$. Take an
operation that $m$ serves. By (P4) $L$ runs it, on the module $M_m$, or on
$I_m$ for a parse with a positive limit of missing tokens, from the start rule
$s$. $P$ runs the same operation on the same modules from the same start rule,
by the definition of $M_m$ and $I_m$. By (P2) the two results are the same
function of the same arguments. The start rules that `WithStart` accepts are
those of the module (module item 10), which are the grammar's, so a parser
derived from $L$ with another start rule runs as the one derived from $P$ with
it. The other operations are refused by (P4); the closure backend needs the
grammar, which the file does not hold
([Validation and Errors](../runtime/compiled-grammars.md#validation-and-errors)). $\square$

The theorem compares $L$ with $P$ on the same bytecode backend. That the
bytecode backends give the results of the closure backend is their
conformance to the [Bytecode Specification](../bytecode/README.md), which
this proof does not cover.

## Theorem 2 (Re-Saving Reproduces the File)

For every file $f$ that loading accepts, saving the parser that loading returns
in the mode of $f$ gives $f$. In particular, saving $P$, loading the file and
saving the loaded parser gives the file that saving $P$ gave.

*Proof.* Let $L$ be the loaded parser. By (P1) saving $L$ in its mode writes
$\mathrm{enc}$ of the tuple that $L$ holds, which is $\mathrm{dec}(f)$, and by
Lemma 1 (claim 2) $\mathrm{enc}(\mathrm{dec}(f)) = f$. For the second claim,
take $f$ the file of $P$, which loading accepts by (P3). $\square$

A parser derived from $L$ with `WithStart` and another start rule saves the
tuple with that start rule, so its file differs from $f$ in that part only.

## Grammar JSON

The JSON form of a grammar is defined by the
[Grammar JSON](../language/grammar-files.md#grammar-json) section and by the
`json` names that the public package `ast` declares for the fields of its node
types. Read as a definition, it says the following. A node type is a record of
named fields, and each field holds a node, an optional node (none or one), a
list, a map from names to values (the keyword arguments of an attribute), a
string, a boolean, an integer or a character. A field whose type is an
interface holds a node of one of several node types, or none; the attribute
arguments also hold integers, strings, booleans and empty slots. Each field has
a JSON name, and may be **omitted when empty** or **not serialized**. The
encoding $J$ writes

- a node as a JSON object with one member per serialized field, named by the
  field's JSON name, leaving out a field omitted when empty that holds its zero
  value, and a record field omitted when empty whose own object has no member;
  at a field whose type is an interface, the object also has the member
  `"@type"`, the name of the node type;
- a list as an array of its elements, a map as an object, a string as a JSON
  string, a boolean as `true` or `false`, an integer or a character as a JSON
  number, an absent optional node or an empty slot as `null`.

The fields that are not serialized are the formatter's layout and the exact
comment tokens ([Grammar AST Source Metadata](../language/grammar-files.md#grammar-ast-source-metadata));
the owned comments and the source positions are serialized. Decoding ($D$)
reads the text back by the static types of the fields: a member names the
field it fills, `"@type"` selects the node type at a field whose type is an
interface, a missing member leaves the field at its zero value, `null` leaves
an optional node absent, a list or a map empty when it is `null`, and a number
in an attribute argument is an integer.

The proof uses three facts of this definition and of the AST.

- **(J1)** The node types have distinct names, the fields of one node type have
  distinct JSON names, and none of them is `@type`.
- **(J2)** Every string of a valid AST is valid UTF-8
  ([Literal Matching Values](../language/grammar-files.md#literal-matching-values),
  [Validation of a Grammar AST](../language/grammar-files.md#validation-of-a-grammar-ast)),
  every integer is in the range of the native `int`, every character is a
  Unicode scalar value, and a valid AST holds no pointer cycle.
- **(J3)** JSON writes a valid UTF-8 string, a boolean and an integer exactly,
  and decoding an exact JSON integer into an integer type that can hold it gives
  that integer.

Two ASTs are **JSON-equal**, $g \equiv h$, when they are equal as trees after
three changes to each: every field that is not serialized is set to its zero
value; a list or map that is absent (nil) is taken as empty; and a subtree that
appears at several places is taken as a separate copy at each. JSON-equality
compares what the grammar says, its declarations, expressions, types,
attributes, owned comments and source positions, and leaves out only the
formatter's layout, the identity of shared subtrees and the difference between
an absent and an empty collection.

## Lemma 2 (JSON Decodes to the Grammar It Encodes)

For every valid AST $g$:

1. $D(J(g)) \equiv g$;
2. strict decoding (`ast.DecodeJSON`) accepts $J(g)$;
3. $J(D(J(g))) = J(g)$, as JSON values.

*Proof.* $J$ terminates on $g$, which has no pointer cycle (J2). Show by
induction on the height of a value $v$ at a field of static type $T$ that
$D_T(J(v))$ is $v$ after the three changes of JSON-equality, and moreover keeps
whether $v$ is absent or empty at every field omitted when empty.

- A string, a boolean or an integer: by (J2) and (J3) the value comes back
  exactly; a character is an integer that the character type holds.
- An absent optional node or an empty slot: written `null`, read back as none.
- A node at a field of interface type: the object carries `"@type"`, the name
  of its node type; by (J1) that name selects the same node type, which has the
  field's interface type since $v$ had it.
- A node: each serialized field is written under its JSON name, which by (J1)
  decoding assigns back to that field, and by induction its value comes back. A
  field omitted when empty that held its zero value has no member and decodes
  to its zero value. A record field omitted when empty whose object has no
  member holds, by the definition of $J$, only fields that are omitted and zero
  or not serialized, so its decoded zero value is JSON-equal to it. A field
  that is not serialized decodes to its zero value, which the first change of
  JSON-equality sets it to.
- A list: written as the array of its elements in order and read back as a list
  of their decodings. An absent list is written `[]` unless its field is omitted
  when empty, where it has no member and decodes absent; so the only change is
  absent to empty, outside those fields.
- A map: its keys are names, valid UTF-8 by (J2), and come back as the same
  keys; the order of members is not part of a map.
- A subtree shared by several fields is written once at each of them and comes
  back as separate copies.

This gives claim 1. Claim 2: $J(g)$ is one JSON value followed by white space;
every member of an object of $J(g)$ is the JSON name of a field of its node
type or `"@type"` at a field of interface type, and no object has a member
twice, by (J1); and $D(J(g))$ is valid, since validation checks a shared
subtree at each place where it stands, takes an absent collection as an empty
one, and reads of the layout only its strings, which the decoded AST does not
hold ([Validation of a Grammar AST](../language/grammar-files.md#validation-of-a-grammar-ast)).
Claim 3: $D(J(g))$ agrees with $g$ on every serialized field up to the three
changes, and $J$ writes the same value for an absent and an empty collection
except at fields omitted when empty, where the induction keeps the difference.
$J$ writes a shared subtree at each place as it writes a copy. So $J$ writes the
same JSON value for both. $\square$

## Theorem 3 (JSON Round Trips Keep the Parser)

For every valid AST $g$, compiling $D(J(g))$ gives the result of compiling $g$:
the same errors, or a parser that gives the same result for every operation,
option and input on every backend.

*Proof.* By Lemma 2, $D(J(g)) \equiv g$. The two ASTs differ only in what
$\equiv$ erases: the formatter's layout and the other fields that JSON omits,
a list or map that is nil in one and empty in the other, and the sharing of
subtrees. [Source-Only AST Nodes](../language/grammar-files.md#source-only-ast-nodes)
requires that compilation give ASTs that differ only so the same errors and,
when they compile, parsers that give the same results. Among the fields that
JSON omits are the comment tokens of statement headers: the check that rejects
a comment in a header reads the header comments of the nodes, which JSON keeps
([Rule Declaration Statements](../language/grammar-files.md#rule-declaration-statements)). So compiling $D(J(g))$ gives
the result of compiling $g$. $\square$

## Formatting

The text that `grammar.Format` writes is defined by
[Formatted Text](../language/grammar-files.md#formatted-text), which also
defines when two ASTs are **the same grammar**, $g \approx h$. That relation is
JSON-equality with three more changes: it leaves out the source positions and
the owned comments, removes groups, and identifies the placeholder forms, a
predicate of one statement and a negated constant with the forms they stand
for. Header comments are compared as they are. Write $F(g)$ for the text of a
valid AST $g$ and $L(t)$ for the AST that `grammar.Load` returns for a text $t$.

The proof uses the following rules of the specification.

- **(F) Formatted text.** $F(g)$ is the written forms of the nodes of $g$, as
  the tables of [Formatted Text](../language/grammar-files.md#formatted-text)
  give them, with white space and comments between their tokens. Every comment
  it writes is one comment token, and it writes a line break only between
  statements, inside a delimiter that the expression opens, and after a line
  comment there. A header comment is written as `/*`, its text and `*/`.
- **(V) Validation.** In a valid AST every name is an identifier and not
  `true`, `false` or `nil` where it would be read as a constant; every string is
  valid UTF-8; a character class has at least one range, each of Unicode scalar
  values with `Lo` not above `Hi`; repetition bounds are nonnegative with the
  maximum not below the minimum, or unbounded; a `Seq`, a `Choice` and an
  `Attributed` are not empty; an Operators Rule, a `Block`, a `Bind` and a
  pragma attribute stand only where the syntax has a place for them; an infix
  operator has an associativity, and a prefix or postfix operator has none;
  a header comment holds no line terminator and is the content of one block
  comment: `/*`, its text and `*/` is one comment token; the text of each
  comment token of the layout is one comment, or the comments of its run
  separated by spaces and tabs; and the text $F(g)$ nests no deeper
  than the limits of the parser
  ([Validation of a Grammar AST](../language/grammar-files.md#validation-of-a-grammar-ast)).
- **(S1) Tokens.** The lexer forms the longest token at each position and skips
  white space and comments; a block comment ends at its matching `*/` and a line
  comment at the line terminator. The punctuation tokens of two or more
  characters are those of [Punctuation](../language/lexical.md#punctuation)
  ([Lexical Structure](../language/lexical.md)).
- **(S2) Statements.** A file is its package clause and declarations, each
  begun by its contextual word at the start of a statement; a line break or `;`
  ends a statement, and an expression crosses a line only inside a delimiter
  that it opens ([Structure](../language/grammar-files.md#structure)).
- **(S3) Rule expressions.** Postfix operators bind tightest and apply from left
  to right, then the prefix operators, which stack, then sequence, then choice
  ([Precedence](../language/parser-expressions.md#precedence)). An attribute
  name follows `@` or `#` directly, its argument list follows the name directly,
  and a group after an attribute or pragma without arguments, separated from it,
  is the next expression ([Adjacency](../language/lexical.md#adjacency)).
  `#cut` is not a postfix operator.
- **(S4) Attribute arguments.** An argument is `nil`, an integer, a string
  literal, `true` or `false`, or a rule expression; a case-sensitive string
  literal alone is a string, and an argument that begins with `true`, `false` or
  `nil` is that constant ([Grammar JSON](../language/grammar-files.md#grammar-json)).
- **(S5) Action expressions.** The binary operators bind as the
  [operator table](../language/actions.md#operator-precedence-and-types) gives,
  from the left, and comparisons do not chain; the unary operators bind tighter
  and the postfix forms tightest. `(x)` is a group, `(x,)` and `(x, y)` are
  tuples, and a parameter list followed by `=>` is a lambda, whose body extends
  as far as an expression can. A `[` is an index only directly after a name, a
  capture reference, `)` or `]` ([Operators](../language/syntax.md#operators)).
  An integer literal is decimal digits, and a negative value is the unary `-` of
  its magnitude, except the minimum `int`, which is one literal
  ([Integer Literals](../language/lexical.md#integer-literals)).
- **(S6) Types.** `&` binds tighter than `|`, `[]` and `*` are prefixes,
  `(T)` is a group and `(T,)` a tuple ([Type System](../language/types.md)).
- **(S7) Nodes.** Reading a written form of the tables builds the node of its
  row, with the exceptions that steps 4 to 6 of the definition identify
  ([Formatted Text](../language/grammar-files.md#formatted-text)).

## Lemma 3 (the Formatted Text Lexes to Its Tokens)

For every valid AST $g$, the lexer reads $F(g)$ as the sequence of tokens of the
written forms of $g$, skips every comment that $F(g)$ holds as one comment, and
finds a line break between two tokens only where (F) allows one.

*Proof.* Each token of a written form is a token by (V): a name is an
identifier; a string literal escapes the quote, the backslash, LF, CR, tab and
every character that is not printable, so it holds no raw LF and ends at its
closing quote, and each of its characters is a scalar value; a character class
has a range, escapes `-`, `[`, `]`, `^` and `\` and every character that would
end it or a line, so it reads back with its ranges; an integer is decimal
digits; and punctuation is written as itself. Comments are single comment
tokens by (F). A comment written together with the token before it, as in `[]/* c */`,
does not join it: the token ends in `]`, which joins no comment marker. The one token that
ends in `*` and can meet a comment is the `*` of an optional type, and the formatter writes
a space between it and a comment that starts the element, as the [Formatted
Text](../language/grammar-files.md#formatted-text) rule states. So neither a `/` nor a
`*` of a token joins a comment marker.

It remains that no two tokens written together form one longer token (S1).
Tokens are written together only in these places: a capture name and its `:`;
a prefix operator and its operand; an operand and a `*`, `+` or `?` after it;
`@` or `#` and a name, and a name and its `(`; a string literal and its `i`;
`$` and a name; an expression and `.` or `[` after it; and a delimiter or a
comma with its neighbors. A longer token across such a boundary would be one of
`--`, `&&`, `!=`, `==`, `<=`, `>=`, `:=`, `=>`, `||`, `*/`, `//`, `/*`, `[]`, `_|_`,
`^^`, `$$` or a capture reference `$name`. The written forms put a space between two
prefix operators that would form `--` or `&&` (the `And`, `Not`, `Discard` and
`Unary` rows); no operand begins with `=`, so `!` and `:` do not form `!=` or
`:=`; no operand begins with `/` or `|`, and a choice writes its `/` between
spaces, so `*/`, `//`, `/*` and `_|_` do not form; the binary operators of action
expressions, `==`, `!=`, `<=`, `>=` and `||`, and the arrow `=>` are written with
a space on each side, so none of them joins a neighbor; a character class has at
least one range and an index holds an expression, so their `[` does not meet
`]`; two anchors are written apart as items of a sequence; and the anchor `$`
is followed by a space or by a postfix operator, never by a name. An identifier is
followed by a character of an identifier only after a space, so names, integers
and the suffix `i` keep their ends: the `i` of a literal that ignores case is
followed by a space or by punctuation. So the tokens are those of the written
forms, in order. The line breaks are those that (F) writes. $\square$

## Lemma 4 (the Formatted Text Reads Back as the Grammar)

For every valid AST $g$, `grammar.Load` accepts $F(g)$, and $L(F(g)) \approx g$.

*Proof.* By Lemma 3 the parser reads the tokens of the written forms, with line
breaks only where (F) allows them, which by (S2) leaves the statements as the
written forms divide them, and by (V) within the nesting limits of the parser. It
remains to show that each written form reads as the node it was written for, up
to $\approx$. Show by induction on the height of a node $n$ that its written
form in its context, followed by any token that the written forms of its parent
put after it, reads as one phrase of that context whose node is $n$ up to
$\approx$.

*Rule expressions.* By (S3) a phrase of a context is read by the precedence of
the four kinds: a choice is sequences separated by `/`, a sequence is prefix
operands, a prefix operand is prefix operators before a suffix operand, and a
suffix operand is a primary form followed by postfix operators applied from the
left. Take $n$ of kind $k$ in a context $c$.

- If $k$ is looser than $c$, the form is $(\,w\,)$ with $w$ the form of $n$ in
  the context of a choice; it reads as a primary group whose body, by the
  induction on the same node in the loosest context, reads as $n$, and step 3
  removes the group.
- Otherwise the form is written bare. A choice in the context of a choice is
  its alternatives, each a sequence phrase by induction, and it ends at the
  token after it, which is `)`, `,`, `;`, `}`, `=>` or the end of the statement, none of
  which continues a choice. A sequence ends at `/` or at a token that ends a
  choice, as no item begins with them. A prefix form is its operator and an
  operand phrase, which ends where the next item begins. A suffix form is a
  primary followed by its postfix operators: a postfix node is written as its
  operand followed by its operator, and the operand, of the kind of a suffix
  operand or in parentheses, is read first, so a chain of postfix operators
  reads back as the chain of postfix nodes, innermost first. The one chain that
  would merge is an attribute list followed by another, which reads as one list;
  the `Attributed` row writes an attributed operand of an `Attributed` in
  parentheses. `#cut` does not continue a chain (S3), and an attribute or pragma
  without arguments followed by a separate group leaves the group to the next
  item (S3).
- The primary forms are distinct by their first token: a string literal, a
  character class, `.`, `_`, `_|_`, an anchor, `#cut`, a name (a reference, or
  `level(` written together for a level call, while a reference followed by a
  separate group is not one), `(` (a group, or an inline action when a `=>`
  follows the body at its top), and `{` (a predicate).

A sequence of one item is written with `_` after it and reads as the sequence of
the item and `Top`, and a choice of one alternative as the choice of it and
`Bottom`, which step 4 identifies. A repetition reads back with its bounds from
`*`, `+` or the canonical `#repeat` form ([Repetition](../language/parser-expressions.md#repetition)).

*Attribute arguments.* By (S4) an argument that is `nil`, an integer, a string
literal, `true` or `false` reads back as that value. A rule expression argument
reads as a rule expression by the case above. It is written in parentheses
exactly when it would otherwise read as a string (a case-sensitive literal alone)
or as a constant (a text that begins with a reference named `true`, `false` or
`nil`); the parentheses read back as a group, which step 3 removes. A literal
that ignores case carries its `i` and is a rule expression.

*Action expressions.* By (S5) a phrase in the context $p$ is read by the
operator table. A binary node of precedence $q$ is written bare only in a
context at or below $q$; its left operand is written in the context $q$, which
by induction is a phrase of precedence at least $q$ (at least $q + 1$ for a
comparison), and its right operand in the context $q + 1$. Read from the left,
the operator of $n$ is therefore the last operator at precedence $q$ outside
parentheses, which is how left association groups the phrase, and a comparison
does not meet another. A unary node is its operator before an operand of
precedence 6 or more. The postfix forms follow their operand of precedence 7: a
field access, a cast, a call or an index. An index follows its operand directly,
and the operand ends in a name, a capture reference, `)` or `]`, or is put in
parentheses by the `Binary` `[]` row: the forms that end otherwise are an
integer, a string, a constructor, a list constructor and a lambda, which that
row puts in parentheses, and a unary, binary or negative integer form, which is
looser than 7. A lambda is written bare only in the context 0, where its body
ends at the `,`, `)`, `]`, `}` or `;` after it, or at the end of the statement. A tuple of one element carries its
comma and is not a group. A negative integer constant is written as `-` and its
magnitude, which reads back as the negation of the magnitude, and step 6
identifies the two; the minimum `int` is one literal. A predicate of one action
reads back with that action, and a `Block` of one statement in a predicate is
identified with its statement by step 5.

*Types.* By (S6), a join or a meet is written in parentheses where its operator
would bind into another phrase: as the element of `[]` or `*`, and as the
operand of a join or a meet, except a meet in a join, where `&` binds tighter.
The parentheses read back as a group, and step 3 removes it. A tuple of one type
carries its comma.

*Declarations.* The declarations begin with their contextual words at the start
of a statement (S2). A header comment is written after its keyword or after a
field name as `/*`, its text and `*/` (F), which by (V) is one block comment
without a line terminator whose content is the text. The parser keeps the
content of each comment of a header, in order, as the header comments of its
declaration, level, operator or field, so they read back as they are. A type of a variable or rule
declaration ends at the `=` after it, and a rule body, an operator line and an
operand line end at their `=>` or at the end of the line. An infix operator
carries its associativity, and the other operators carry none, by (V), so the
word after `prefix` or `postfix` is the first token of the expression.

By (S7) each form read in this way builds the node of its row, with the nodes of
its children in their places. The other differences between $g$ and the AST read
back are the source positions, the owned comments and the layout, which
step 1 leaves out, and the collections and sharing of step 2. So
$L(F(g)) \approx g$. $\square$

## Theorem 4 (Formatting Keeps the Grammar)

For every valid AST $g$, `grammar.Load` accepts `grammar.Format(g)` and returns
the same grammar as $g$.

*Proof.* Lemma 4. $\square$

Formatting a grammar that was read from text therefore gives back that grammar,
and formatting the result again gives the same grammar, since $\approx$ is an
equivalence and the theorem applies to the AST read back, which is valid
([Validation of a Grammar AST](../language/grammar-files.md#validation-of-a-grammar-ast)).

## What the Proof Does Not Show

- That formatting keeps the owned comments of a grammar with their owners.
  Theorem 4 compares the trees without them.
- That compiling the grammar that the formatted text parses back to gives the
  parser of the first grammar. The two are the same grammar, which leaves out
  the source positions and the owned comments, and the specification states that
  compilation removes groups, but no rule of it says that compilation reads a
  placeholder or a negated constant as the form it stands for, or that its errors
  do not depend on positions.
- That `grammar.Format` writes the text of
  [Formatted Text](../language/grammar-files.md#formatted-text) and that the
  parser builds the nodes that its tables give, which (F) and (S7) take from the
  specification; the round-trip tests check both for random valid ASTs and for
  every grammar of the repository.
- That compilation reads an AST as the tree that it denotes, so that two ASTs that
  differ only in layout compile to the same grammar. Theorem 3 rests on the
  [Formatted Text](../language/grammar-files.md#formatted-text) clause that says so,
  and the layout claim is pinned for a few cases only, by
  `pkg/compiler/json_roundtrip_test.go`; the clause is stated for all layouts and
  checked for those cases.
- That every file a compiler writes passes the checks of loading, which (P3)
  assumes; the conformance tests check it for the grammars they compile.
- That the bytecode backends give the results of the closure backend.
- That a file of a mode holds the module that the parses of that mode run on
  the parser it was saved from, which (P1) takes from the specification.
- A byte-for-byte equality of JSON texts: Lemma 2 shows equality of JSON
  values, and the order of members and the white space of the text are not
  part of the JSON form.
