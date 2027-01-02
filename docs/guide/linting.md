# Linting Grammars

A PEG grammar can compile, parse most inputs, and still contain an alternative that can never match: an ordered choice
commits to the first alternative that matches, so in `"=" / "=="` the second alternative is dead, and in
`word / "true"` the keyword never comes out as a keyword. Such mistakes show up much later, as a wrong tree for some
input. The linter finds them, and other likely mistakes, by reading the grammar alone.

| | Command line | Go |
|:--|:--|:--|
| Lint a grammar | `sxir lint -g g.sxir` | `lint.Config{}.Run(ctx, g, "main")` |
| Machine-readable output | `-f json` | `[]lint.Finding` |
| Turn checks off | `-disable check,...` | `lint.Config{Disable: []string{...}}` |
| Classify the parse cost | `-classify` | `lint.Classify(ctx, g, "main")`; `lint.Config{Classify: true}` for the hints |
| Report the commit sites of reader parses | `-commits` | Not in the Go API |
| Require linear cost | `@linear` in the grammar | `@linear` in the grammar |
| Fail on warnings too | `-strict` | check `Finding.Severity` |
| List the checks | `-list` | `lint.Checks()` |

Findings can also be suppressed with comments in the grammar ([Suppressing findings](#suppressing-findings)). The
design, and how the checks are kept free of false positives, is in
[design record 018](../design/records/018-grammar-linting.md).

- [On the command line](#on-the-command-line)
- [Classifying the parse cost](#classifying-the-parse-cost)
- [Reporting commit sites](#reporting-commit-sites)
- [Declaring linear cost](#declaring-linear-cost)
- [From Go](#from-go)
- [Severities](#severities)
- [The checks](#the-checks)
- [Suppressing findings](#suppressing-findings)
- [What the linter does not find](#what-the-linter-does-not-find)

## On the Command Line

Take a list whose items may be words, numbers or booleans:

```sxir
// items.sxir
@start
rule main = item ("," item)*
rule item = word / number / "true" / "false"
rule word = [a-z]+ #atomic
rule number = [0-9]+ #atomic
```

```bash
sxir lint -g items.sxir
```

```text
items.sxir:4:29: error: alternative 3 (`"true"`) can never match: alternative 1 (`word` at 4:13) matches first wherever it could [shadowed-alternative]
	fix: move it before alternative 1
items.sxir:4:38: error: alternative 4 (`"false"`) can never match: alternative 1 (`word` at 4:13) matches first wherever it could [shadowed-alternative]
	fix: move it before alternative 1
sxir: lint: 2 errors, 0 warnings, 0 hints
```

`word` matches `true` itself, so the parser never reaches the keywords. Each finding is one line,
`file:line:col: severity: message [check]`, followed by a suggested fix when there is one. Here the fix is to try the
keywords first, and to make sure that they are whole words: `rule item =  ("true" / "false") ![a-z] / word / number `.
(`sxir sample -coverage` finds the same mistake by generating inputs: see
[Sampling inputs and fuzzing](sampling-and-fuzzing.md#coverage).)

`sxir lint` exits with status 1 if it finds an error, and 0 otherwise; with `-strict`, warnings fail too. Hints never
fail. The grammar is SyntaxIR source or JSON (a compiled grammar holds no grammar to lint); the start rule is the one `-s`
names, otherwise the grammar's default start rule. A grammar that does not compile is reported with its compile errors,
like the other commands do.

With `-f json`, the findings are printed as one JSON document:

```bash
sxir lint -g items.sxir -f json
```

```text
{
  "grammar": "items.sxir",
  "start": "main",
  "findings": [
    {
      "line": 4,
      "col": 29,
      "severity": "error",
      "check": "shadowed-alternative",
      "rule": "item",
      "message": "alternative 3 (`\"true\"`) can never match: alternative 1 (`word` at 4:13) matches first wherever it could",
      "fix": "move it before alternative 1"
    },
    ...
  ]
}
```

`-disable` turns checks off (`-disable right-recursion,positions`, or the flag repeated), and `-list` prints every
check with its severity.

## Classifying the Parse Cost

`-classify` asks the linter how the cost of a parse can grow with the length of the input, from the start rule. In this
grammar a failed `A` gives its input back to the repetition in `main`, which tries `"a"` and then `A` again one
character further on:

```sxir
// scan.sxir
@start
rule main = (A / "a")* $$

rule A = "a"* "c"
```

```bash
sxir lint -g scan.sxir -classify
```

```text
scan.sxir:5:10: hint: the cost can grow as n^2: after the alternative at 3:14 in rule main fails, the later alternative "a" at 3:18 in rule main can start again inside the input that the repetition "a"* at 5:10 in rule A examined; this repeats in the repetition (A / "a")* at 3:13 in rule main [super-linear]
scan.sxir: the cost from start rule main is polynomial (n^2)
	witness: scan.sxir:5:10: the cost can grow as n^2: after the alternative at 3:14 in rule main fails, the later alternative "a" at 3:18 in rule main can start again inside the input that the repetition "a"* at 5:10 in rule A examined; this repeats in the repetition (A / "a")* at 3:13 in rule main
```

On `a` repeated n times, `"a"*` can scan to the end of the input from every position. Each cause is a
[`super-linear`](#super-linear) hint, and the last lines give the class with its first witnesses. `A = "a" "c"` makes
the grammar linear: a failed `A` then gives back one character, and the class line reads
`the cost from start rule main is linear`.

The class is an estimate here, and a pessimistic one: a parser keeps
[run records](../../spec/runtime/parsing.md#run-sites) for the repetition `"a"*`, so this parse costs linear steps. With
`[a]*` in its place, a repetition that has no run records, the class is the same and the cost is quadratic.

The classes are `linear`, `linear-env` (linear given a bound on the values of the variables), `polynomial`, `unknown`
and `exponential`. When variables take a bounded set of values, the class `linear` shows the bound on the number of
their combinations at a position, as in `linear (K <= 4)`: the memo can keep that many results of one rule at one
position. Only the first two are promises, which [What the Classes Promise](#what-the-classes-promise) explains; the
conditions behind them, and what each class means, are in
[Classification](../../spec/runtime/parsing.md#classification). A polynomial or exponential class is an estimate
with a witness, and can be pessimistic: the input that makes it slow may not exist. The degree of a polynomial class
covers every condition that fails. The class `unknown` means that the linter could not establish linear cost and has a
reason that no witness of growth accounts for; its first reasons are shown after its witnesses, if any. When it has
polynomial witnesses, the class line shows the largest of their degrees, as in `unknown (witnessed n^3)`. That
degree is an estimate from the witnesses alone, and the reasons leave the rest open.
With `-f json`, the document gets a `classification` member with the class, the degree of a polynomial class, the
witnessed degree of an unknown one, and every witness and reason.

Without `-classify` the linter does not classify the cost and reports no `super-linear` hint, so the default output
stays free of estimates. The [`growing-variable`](#growing-variable) warning needs no request.

### What the Classes Promise

For an input of length n, the promises bound the cost of every parse from the start rule, with a constant c that depends
on the grammar and the backend:

| Class | The cost is at most | In words |
|:--|:--|:--|
| `linear` | c · (n + 1) | At most in proportion to the input |
| `linear-env` | c · K · (L + 1) · (n + 1) | As `linear`, times a factor for the values that variables hold |

K is the largest number of different combinations of variable values with which a parse of the text from scratch reaches
one position; [Classification](../../spec/runtime/parsing.md#classification) has the exact definition. L is the length
of the longest string in a variable that the parse copies or compares, and 0 when no variable holds a string. L can be
as long as the input. So `linear-env` can be quadratic, as when a variable holds half of the input and a predicate
measures it at each later position, and it can be worse when K grows with the input too.

The class `linear` also shows a **budget**, a bound on the
[compute units](../../spec/runtime/parsing.md#compute-units) with constants that the linter derives from the grammar, as
in `at most 30 * n + 32 compute units`. The proof covers the form of the bound; the constants are checked by tests. They
leave out one cost, so a parse can pass the budget: when nested calls run the same leaf rule again at one position, as
`r` in `e = "(" e? (r ")")?`, each call may walk the first 64 position units of a repetition in it again. The
budget is usually far above what a parse spends, and it changes no limit.

**Steps, time and memory.** The promises count steps that the specification defines, and hold for compute units, which
are the same on every backend. Outside a `Document`, a backend is required to take expected time at most in proportion
to the steps times the [search factor](../../spec/runtime/parsing.md#searches-by-hash), which is below 13 for up to
2^20 keys at one place and keys of ordinary length, apart from the walks to [replaced
entries](../../spec/runtime/parsing.md#replaced-entries), and the memory that a parse allocates is at most in
proportion to the steps plus the input. No class promises a number of seconds or bytes.

**Kinds of parses.**

| Parse | What the promises cover |
|:--|:--|
| Whole input | The cost and the compute units |
| Stream | The cost, with the total length of the texts that `text` takes added to the bound |
| `Document`, after any edits | The compute units, with the exception below. The work that they do not count, such as looking through the results that earlier parses left, has no such bound |
| With missing-token insertion | Nothing |

**An exception for documents.** Some rules that call no other rule can be evaluated again and again from one position.
An example is a rule that repeats without an upper bound and has an action, as `rule word = x:[a-z]+ => text($x)`, or
an Operators Rule that calls no rule. [Classification](../../spec/runtime/parsing.md#classification) calls them
threshold rules and names the exceptions. A rule whose repetitions keep records, and so is no threshold rule, belongs
here too when it reads a variable, as `indent = s:" "* #atomic {len($s) == n}`. Only a `Document` can evaluate such a
rule again without a bound. A parse of a whole input or a stream stores the results of the long evaluations of
threshold rules, and the promises cover them. A `Document` can miss a stored result and evaluate the rule again. So
when the start rule reaches one of either kind that is no exception, the promise for a `Document` can leave out the
cost of evaluating these rules, and the linter does not say so. Keep the compute limit on, which stops a parse of any
class.

## Reporting Commit Sites

A parse can read its input from a reader ([Reader Input](../../spec/runtime/parsing.md#reader-input)). `-commits`
reports the repetitions at which such a parse could drop the input it has passed: the **commit sites**. At the end of
an iteration of a commit site, once the repetition has reached its minimum, no later step of the parse can read the
input before that point again. The report is a fact of the program that the default settings build, the same for
every start rule. The compiler can run one repetition of the grammar in several places, as in the rule and in the
form of the rule that builds no value, or as a scan: the repetition is reported as a commit site when every one of
them is, and otherwise with the reason of the first that is not. The conditions and the proof that they suffice are in
[Reader Input](../../spec/proofs/reader-input.md). In the CSV grammar of the
repository, the records are a commit site and the fields of a record are not:

```bash
sxir lint -g testdata/grammars/csv/csv.sxir -commits
```

```text
testdata/grammars/csv/csv.sxir: 1 of 8 repetitions are commit sites: a parse from a reader drops the input before their commit points
	site: testdata/grammars/csv/csv.sxir:16:34: rule main
	not a site: testdata/grammars/csv/csv.sxir:21:26: rule record: condition 2: an item after it can fail, under an optional or a repetition
	... and 6 repetitions in rules that never run in a committed frame
```

The fields are not a commit site because `record` runs inside the repetition of the records: if the line break after
the last field failed, the repetition of the records would end at the start of that record, before the fields.
Each other repetition of a rule that can run in a committed frame gets the condition that it fails; the repetitions
of the rules that never run in one are counted. A site that waits for a repetition with a minimum of 2 or more to
reach it says so. With `-f json`, the document gets a `commits` member with the start rules and every repetition,
each with its line, column, rule and, for one that is not a commit site, its reason.

A grammar with no commit site reads correctly from a reader, but keeps all of its input until the parse ends.

## Declaring Linear Cost

`-classify` reports the class; `@linear` requires the class `linear`. On the package clause it declares it for every
start rule, and compiling the grammar fails with an error at each cause or reason that the classifier cannot rule out,
so the grammar stays linear as it changes. The same grammar as above, declared linear:

<!-- example: error -->
```sxir
// linear.sxir
@linear
package scan

@start
rule main = (A / "a")* $$

rule A = "a"* "c"
```

```bash
sxir lint -g linear.sxir
```

```text
sxir: linear.sxir:8:10: the grammar from start rule main is declared @linear, but the cost can grow as n^2: after the alternative at 6:14 in rule main fails, the later alternative "a" at 6:18 in rule main can start again inside the input that the repetition "a"* at 8:10 in rule A examined; this repeats in the repetition (A / "a")* at 6:13 in rule main; scan once: put the scan and what may follow it in one alternative (see https://syntaxir.dev/docs/cookbook/linear-rewrites/#a-repetition-restarted-after-backtracking)
```

Every command that compiles the grammar, `sxir parse` and `sxir gen` among them, fails the same way, and so do `compiler.Compile`
and the editor. Each error ends with the rewrite for its kind of cause and a link to the section of the cookbook recipe
Rewrite a Grammar to Linear Cost that shows it; a reason for the class unknown links to
the recipe as a whole. Here the cause is a repetition restarted after backtracking, and `A = "a" "c"` makes the grammar
valid.

`@linear` on the line before a rule declares the cost of parsing that begins at that rule, as if it were the start
rule, together with every rule it calls and the skip expressions of its `#recover`. Declare the rules whose cost you
want to keep, such as a statement rule that an editor reparses, when the grammar as a whole is not linear yet. In the
grammar above, `@linear` on `A` is valid, since `A` alone scans once: the restart is caused by `main`, which the
declaration on `A` does not cover. The class linear given an environment bound does not satisfy `@linear`; its reasons
are the errors.

`@linear` promises what the class Linear promises, and a parse with missing-token insertion is outside that promise:
insertion keeps fewer memo results and records, so an editor parse that recovers by inserting tokens can cost more than
linear steps even in a grammar declared `@linear`. [What the Classes Promise](#what-the-classes-promise) lists the other
premises. The exact rules are in [Declared Linear Cost](../../spec/language/grammar-files.md#declared-linear-cost).

## From Go

Package `syntaxir.dev/sxir/pkg/lint` lints from Go. A `lint.Config` holds the settings of a run, and its `Run`
method takes a context, a grammar AST and the start rule. It returns an error, and no findings, if the grammar
does not compile or the context ends. The types, functions and errors of the package are defined in
[Go API](../../spec/runtime/lint.md#go-api):

```go
g, err := grammar.Load(grammar.FromString("grammar.sxir", src))
if err != nil {
	log.Fatal(err)
}
findings, err := lint.Config{Disable: []string{"right-recursion"}}.Run(context.Background(), g, "main")
if err != nil {
	log.Fatal(err) // compile errors
}
for _, f := range findings {
	fmt.Println(f) // 2:28: error: alternative 3 (`"true"`) can never match: ... [shadowed-alternative]
	if f.Severity == lint.Error {
		// f.Pos, f.Rule, f.Check, f.Message, f.Fix
	}
}
```

A test can keep a grammar free of mistakes:

```go
func TestGrammarLint(t *testing.T) {
	g, err := grammar.Load(grammar.FromString("grammar.sxir", grammarSource))
	if err != nil {
		t.Fatal(err)
	}
	findings, err := lint.Config{}.Run(t.Context(), g, "main")
	if err != nil {
		t.Fatal(err)
	}
	for _, f := range findings {
		if f.Severity >= lint.Warning {
			t.Error(f)
		}
	}
}
```

`lint.Config{Classify: true}` reports the [`super-linear`](#super-linear) hints, as `-classify` does.

`lint.Classify` takes the same arguments as `Run` and returns the classification itself: its `Class` (`lint.Linear`,
`lint.LinearEnv`, `lint.Polynomial`, `lint.Unknown` or `lint.Exponential`), the degree of a polynomial class, the
witnessed degree of an unknown one, and the witnesses and reasons as `lint.Cause` values with a kind, a rule, a
position and a message. It is the classification that `-classify` prints (see [Classification in Go](../../spec/runtime/lint.md#classification-in-go)), and like `Run` it returns an error if the
grammar does not compile, the start rule is not one, or the context ends:

```go
c, err := lint.Classify(context.Background(), g, "main")
if err != nil {
	log.Fatal(err)
}
if c.Class != lint.Linear {
	for _, cause := range c.Causes {
		fmt.Printf("%d:%d: %s\n", cause.Pos.Line, cause.Pos.Col, cause.Message) // 3:10: the cost can grow as n^2 ...
	}
}
```

A grammar decoded from JSON has no source positions; its findings have the zero
`Pos` and name the rule they are in.

`lint.Severity` is encoded as text (`"hint"`, `"warning"` or `"error"`), in the `-f json` output and by
`MarshalText` and `UnmarshalText`. `lint.Rewrites` takes the grammar, the start rule and the findings of `Config.Run`, returns an error if the grammar does not compile, and otherwise returns the automatic fix of each finding; `Rewrite.IsValid`
reports whether a finding has one, since the rewrite of a finding without a fix is the zero value. The three findings
that have a rewrite, and when, are listed under [Rewrites](../../spec/runtime/lint.md#rewrites).

## Severities

| Severity | Meaning |
|:--|:--|
| `error` | Certain: part of the grammar can never take effect. An alternative that can never match, an expression that can never match. |
| `warning` | Certain about the fact, though the grammar may still do what was meant: a capture that is never read, a repetition whose element can match nothing, a rule that is never used. |
| `hint` | A suggestion about performance, mostly for [incremental parsing](incremental-reuse.md#writing-grammars-that-reuse-well). The grammar is correct as written. |

Errors and warnings are proven from the grammar: when the linter cannot be sure, it says nothing. That means it misses
some mistakes (see [What the linter does not find](#what-the-linter-does-not-find)), but what it reports is worth
fixing. It assumes that rule calls do not nest deeper than the [nesting limit](running-parsers.md), which can make any call
fail.

## The Checks

| Check | Severity | Finds |
|:--|:--|:--|
| [`shadowed-alternative`](#shadowed-alternative) | error | Alternatives that can never match because an earlier one matches first |
| [`never-matches`](#never-matches) | error | Anchors that contradict their neighbors; recursion without a base case |
| [`useless-lookahead`](#useless-lookahead) | error, warning | `!x` that never succeeds, `&x` or `!x` that always does |
| [`nullable-repetition`](#nullable-repetition) | warning | A repetition whose element can match without consuming input |
| [`redundant-optional`](#redundant-optional) | warning | `x?` where `x` always succeeds |
| [`growing-variable`](#growing-variable) | warning | A binding that can double its variable on each recursion or iteration |
| [`unused-capture`](#unused-capture) | warning | Captures whose values are discarded |
| [`duplicate-capture`](#duplicate-capture) | warning | A name captured twice in one match |
| [`char-class`](#char-class) | warning | Overlapping ranges; `[A-z]` and similar ranges |
| [`unreachable-rule`](#unreachable-rule) | warning | Rules the start rule never calls |
| [`right-recursion`](#right-recursion) | hint | Lists written as right recursion |
| [`positions`](#positions) | hint | `.Start` and `.End` in rules used repeatedly |
| [`long-lookahead`](#long-lookahead) | hint | Lookaheads that scan any character |
| [`super-linear`](#super-linear) | hint | Causes of a parse cost that can grow faster than the input, with `-classify` |
| [`case-insensitive-literal`](#case-insensitive-literal) | hint | `[sS][eE]...` spelling a word |
| [`lint-directive`](#suppressing-findings) | warning | `lint:ignore` comments that name an unknown check or suppress nothing |

An inline action `(expr => action)` is checked as the rule it stands for, with its own captures and cuts, so every check looks inside it. Its findings are reported at their place in the source, in the rule that holds the inline action, and a `lint:ignore` before that rule covers them.

### `shadowed-alternative`

An alternative of an ordered choice can never match if an earlier alternative matches wherever it could: the choice
commits to the earlier one. The linter proves it in three ways.

An earlier alternative always succeeds, so the later ones are never even tried:

```sxir
rule sign = "+"? / "-" // "+"? matches nothing when there is no "+": "-" is never tried
```

Fix it by making the alternative fail where it matches nothing (`"+" / "-"`, then `sign?` where the sign is
optional).

An earlier alternative is a prefix of a later one:

```sxir
rule op = "=" / "==" // "=" matches the start of "=="
rule arrow = "-" / "->"
rule call = ident / ident "(" args ")" // the same first item, and nothing more
rule num = [0-9]+ / "0x" hex+ // [0-9]+ matches the "0" of "0x"
rule item = word / "true" // word matches "true"
```

Put the longer alternative first: `"==" / "="`, `ident "(" args ")" / ident` (or `ident ("(" args ")")?`), and
keywords before identifiers, with a check that the keyword is a whole word (`"true" ![a-z0-9_] / word`).

An alternative is the same as an earlier one (a duplicate). The same reasoning applies to the `operand` items of a
Operators Rule, which form an ordered choice, and to Operators Rule operators: the longest operator part wins, and among
operators that match the same text the one declared first, so a second `infix left "+"` in the same level is never
selected.

Two things to know when you remove or move a dead alternative:

- It no longer adds what it expected to syntax errors (`expected "=", "=="` becomes `expected "="`), which is usually
  better.
- In a left-recursive rule, the engine decides how to grow the recursion from the rules that each rule can call first,
  excluding zero-count repetition bodies and choice suffixes whose earlier alternative is proven to succeed on every
  input. Possible recovery skip calls also participate. The compiler does not prove every input-dependent dead branch;
  removing or moving such a branch can still change the parse if it calls a left-recursive rule before consuming input.
  The fix cautions about these calls; compare the results.

### `never-matches`

An anchor that contradicts its neighbors in a sequence makes the sequence impossible:

```sxir
rule file = items $$ "\n" // nothing can follow the end of the input
rule doc = header ^^ body // header consumed input, so this is not the beginning
rule line = text $ "x" // $ is followed by a line break or the end, not "x"
rule l2 = "a" ^ "b" // after "a", this is not the beginning of a line
```

Move `$$` to the end (`items "\n"? $$`), and `^^` to the beginning.

A rule that can only match by matching itself first has no base case and never matches:

```sxir
rule list = item "," list // every list needs a longer list
rule expr = expr "+" term // left recursion that never starts
```

Add an alternative that does not recurse: `rule list = item ("," list)?`, `rule expr = expr "+" term / term`. Rules
that fail only because they call such a rule are not reported.

An explicit `_|_` is never reported: it is written on purpose, as in `_|_ @error(message="...")`.

### `useless-lookahead`

```sxir
rule a = !"x"? y // error: "x"? always succeeds, so !"x"? never does
rule b = &ws* y // warning: ws* always succeeds, so &ws* has no effect
rule c = !_|_ y // warning: _|_ never matches, so !_|_ always succeeds
```

The usual cause is an operand that can match nothing (`?`, `*`): negate the expression itself (`!"x"`).

The language-server quick fix removes a lookahead that always succeeds when it is an item of a sequence of at least three items (not after a `-`, under a label or an operator) and holds only literals, classes, groups, sequences, choices, options and repetitions (`&"a"*` qualifies; `&ws*` does not, because it calls a rule), because such a lookahead consumes nothing and has no value. A lookahead with a call, capture or predicate is left to you.

### `nullable-repetition`

```sxir
rule list = item?* // item? can match nothing
rule text = word*+
rule lines = line* // line = [^\n]* "\n"? can match nothing too
```

The engine stops a repetition at the first iteration that consumes no input, so these do not loop forever, but that
iteration still adds an element to the list (a `nil`, or an empty match), and the grammar usually meant `item*`,
`word*`, or a line that consumes at least its line break. The linter knows that a line such as
`!$$ [^\n]* ("\n" / $$)` cannot match nothing (it is not at the end, so it needs the `"\n"`), so it does not report
`line*` for it.

### `redundant-optional`

```sxir
rule a = "x"*? y // "x"* always succeeds: the ? does nothing
```

Remove the `?`. An optional lookahead (`(&x)?`) is not reported: it adds a `nil` child that `&x` does not have.

### `growing-variable`

```sxir
var s string = "a"

@start
rule main = "x" {s := s + s} main / ""
```

```text
grow.sxir:4:18: warning: s := s + s can at least double the size of s on each recursion or iteration, so that it can grow exponentially with the input [growing-variable]
```

Each call of `main` sees the value that the call before it bound, so after n characters `s` holds 2^n characters. A
binding that adds a bounded piece, such as `indent := indent + "  "`, is not reported, nor is one whose value no later
evaluation of it sees: a binding after the recursive call, or one in another alternative of the choice. Only `string`
variables are checked; growth through `int` variables, and a fold accumulator that doubles on each element of a list without a constant bound on its length, are matters of cost, which
[`super-linear`](#super-linear) reports.

### `unused-capture`

A capture is reported when nothing can read its value:

```sxir
rule ret = "return" v:(ws x:expr)? => Return{Value: $x} // v: is never read
rule kv = k:key "=" v:value => $k // v: is never read
rule all = (x:item)* => nil // the list of the repetition is discarded
```

The first is the most common: the captures inside the optional group belong to the rule itself, so the outer `v:` is
not needed. A capture counts as read when the action or a predicate of its scope refers to it (a `map` or `foldl`
parameter, which is written without `$`, is not a capture), or, in a rule without an action, as a capture of the rule's node.

### `duplicate-capture`

```sxir
rule pair = a:key "=" a:value // the second a: overwrites the first
```

A capture stores its value after its expression matches. For nested captures, the inner capture is stored first and
the outer capture then overwrites it. The finding points to the outer capture and identifies the inner one:

```sxir
@start
rule main = a:a:"x"
```

Alternatives of a choice exclude each other (`a:x / a:y` is fine), and each iteration of a repetition is a scope of its
own.

### `char-class`

```sxir
rule id = [a-zA-Za-f_] // a-f overlaps a-z
rule word = [A-z]+ // A-z also matches [\]^_` between Z and a
```

The fix shows the class without the overlap, or without the punctuation: `[A-Za-z]`.
A language-server quick fix is offered only for overlapping or repeated ranges, where the merged class matches exactly the same characters. A class such as `[A-z]` gets none, because only you know whether the punctuation was meant.

### `unreachable-rule`

Rules that no start rule calls, directly or indirectly, also from inside an inline action. Every rule marked `@start` is where parsing may begin, so
the rules it reaches are used even when the start rule given to the linter does not reach them. A hidden rule
(a name that begins with `_`) is a rule like any other: a hidden rule that nothing calls is reported.

The language-server quick fix deletes the rule with its attributes and the comment lines above it. It is offered because nothing can call the rule and no parse can start at it; a start rule is never deleted.


### `right-recursion`

```sxir
rule lines = line lines?
rule args = expr ("," args)?
```

Each call spans the rest of the list, so a list of n items nests n calls deep, and after an edit a `Document`
evaluates again every call that begins before the edit (503 of 1,000 lines in the measurement in
[Writing grammars that reuse well](incremental-reuse.md#writing-grammars-that-reuse-well)). Write the list as a
repetition: `line*`, `expr ("," expr)*`. A prefix operator (`"-" unary`) is not reported, but a right-associative
binary operator written this way is; a hint, not a mistake.

### `positions`

A rule that reads `.Start` or `.End` in an action and is used repeatedly (in the element of a repetition, or on a recursion
cycle): a `Document` cannot shift its results past an edit, nor those of the rules that call it, so it evaluates them
again after every edit before them. Take positions from the tree instead (`Node.Start()` and `Node.End()` are shifted for
you).

### `long-lookahead`

```sxir
rule line = text "\n" &([^!]* ($$ / "!")) // looks ahead to the next "!", across lines
```

A lookahead that repeats `.` or a negated class that admits line breaks can examine any amount of input, and an edit
anywhere in what it examined invalidates the rule's results in a `Document`. Lookaheads through other rules
(`&(ws ":")`) are not reported: those are usually whitespace and tokens, which end soon.

### `super-linear`

Reported only with `-classify` (see [Classifying the parse cost](#classifying-the-parse-cost)): one hint for each
polynomial or exponential cause, whatever the class, at the scan, binding or operation that causes it. A scan that can start
again inside the input it examined is the most common cause: a repetition or a `#recover` skip in an alternative that
can fail after it, when a later alternative or what follows can consume the same characters. Make the alternatives
start differently, add a `#cut` after the part that decides, or move the scan out of the alternative. A scan needs none
of this when it is a [bounded scan](../../spec/runtime/parsing.md#conditions-for-linear-cost): what stands before it
cannot extend the characters it reads, as a quoted body after its opening quote, and its rule is memoized or reached
through a fixed prefix. Blanks with comments, such as `ws = [ ]* (c [ ]*)*`, read any character, yet they can be a bounded
scan too when nothing outside them consumes a blank or the opener of a comment except a token that a call of `ws`
just ended before, or one that a negative lookahead after it stops from reading on into a comment, such as `"/" !"*"`. A copy of a value that grows with a recursion, such as `text` of a capture of the rule's own recursive call, is another cause.
So is a `foldl` or `foldr` over a list that a recursion passes up, which visits the whole list again at each level,
and a cast of such a list to a type with a list type in it, such as `$v.(node[[]node[string]])`, which examines each
element. Cast the list once, where it is made, or cast to a named node type or to `node[[]_]`, which examines no element.
A copy costs n² however many times an action copies that value, unless the copies become part of the rule's own value
and so grow again at the next level: `("(" x:L ")" => $x + "," + $x)` in `L` doubles its value at each level, which
is exponential, while copying it twice in a predicate, as `{len($x + $x) >= 0}` does, or into a value that the next
level does not read, stays quadratic. Build each level's value from the one inside it at most once.

A copy can also repeat although nothing is scanned again: an alternative and what follows it call the same rule at the
same position, the parser answers the second call from its memo, and both copy the text that the rule matched. With
`w = [a-z]+`, the levels of `r = "a" r? (x:w {text($x) + ";" == "end;"})?` can all end at one position, and each copies
the whole word there. The hint then says that what follows can evaluate the copying operation again. Test the value
without a copy, as `text($x) == "end"` does.

### `case-insensitive-literal`

```sxir
rule SELECT = [sS][eE][lL][eE][cC][tT] !ident_char // write "select"i
```

Consecutive classes that each match the two cases of one ASCII letter spell a word case-insensitively. `"select"i`
(or `"select" #ignorecase`) says so directly. A literal or any other item between the classes ends the run, and a
partial run is reported with only its own letters.

## Suppressing Findings

A comment that starts with `lint:ignore` and the names of checks suppresses their findings, with an optional reason:

<!-- example: skip: a fragment that refers to rules shown elsewhere -->
```sxir
// lint:ignore unreachable-rule kept for the next version of the format
rule expr_entry = expr $$

rule stmt = s:simple k:keyword => $s // lint:ignore unused-capture k is kept for the tree view

@start
rule main = (
    // lint:ignore nullable-repetition,unused-capture an empty item marks the end
    items:item?* $$) => nil
```

- In the comments before a definition, the directive applies to the whole rule.
- Elsewhere, it applies to its own line (a comment at the end of a line) and to the next line.
- `// lint:file-ignore check reason` applies to the whole grammar.

A directive that names an unknown check, or that suppresses nothing, is reported as `lint-directive`, so that
suppressions do not outlive what they excused. Grammars without comments (JSON) use `-disable` or
`lint.Config.Disable` instead.

## What the Linter Does Not Find

- Mistakes it cannot prove: a choice between alternatives whose first characters overlap (`"ab" / "ac"`) is fine;
  shadowing through predicates, Operators Rule Declaration Statements, level-restricted calls and left-recursive rules is not analyzed.
- Mistakes the compiler already rejects: undefined rules and captures, captures inside `!`, `@` or `-`, type errors
  in actions, unknown escapes.
- Anchors across rules: `rule a = "x" $$` called as `a "y"` is not reported.
- Performance on real input: use [`sxir profile`](debugging.md) for that.
