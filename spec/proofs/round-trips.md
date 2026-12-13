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

**Status.** The theorems on compiled grammars and on JSON are proved from the
rules of the specification that they cite. The round trip of
[formatting](../language/grammar-files.md#formatting) is open: the
specification does not yet define the text that formatting writes, and the
theorem on it needs that definition.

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

## What the Proof Does Not Show

- The round trip of [formatting](../language/grammar-files.md#formatting),
  which the status above leaves open.
- That every file a compiler writes passes the checks of loading, which (P3)
  assumes; the conformance tests check it for the grammars they compile.
- That the bytecode backends give the results of the closure backend.
- That a file of a mode holds the module that the parses of that mode run on
  the parser it was saved from, which (P1) takes from the specification.
- A byte-for-byte equality of JSON texts: Lemma 2 shows equality of JSON
  values, and the order of members and the white space of the text are not
  part of the JSON form.
