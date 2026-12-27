# Sampling Inputs and Fuzzing

A grammar describes the inputs it accepts, so it can also produce them. Generated inputs are useful wherever you need
many realistic documents: to test code that consumes parse results (an evaluator, a converter, a type checker), to
compare a parser with another implementation of the same language, and to seed a fuzz test so that the fuzzer starts
from inputs that get past the first token. Near-miss invalid inputs, valid ones with one mutation, exercise error
reporting and recovery.

| | Command line | Go (`syntaxir.dev/sxir/pkg/sample`) |
|:--|:--|:--|
| Inputs the grammar accepts | `sxir sample -g g.sxir` | `sample.Generate`, `Generator.Next`, `Generator.Generate` |
| Prefer what was not exercised yet, and report it | `-coverage` | `sample.WithCoverage()`, `Generator.Coverage` |
| Near-miss inputs the grammar rejects | `-invalid` | `Generator.Invalid`, `Generator.GenerateInvalid` |
| Seed a fuzz test | | `sample.Seed(f, p, n)` |

Every input you get has been parsed with the parser and accepted without errors, also without errors recovered by
`#recover`. The same grammar, options and seed give the same inputs (see [below](#on-the-command-line) for how far
that holds).

The contract of the generator, its options and the `sample` package is defined in
[Input Generation](../../spec/runtime/sampling.md), and that of the edit fuzzer and the `editfuzz` package in
[Edit Fuzzing](../../spec/runtime/edit-fuzzing.md). The design is in
[design record 015](../design/records/015-input-generation.md).
How generated inputs fit into a test suite for a grammar is in [testing grammars](testing-grammars.md).

- [On the command line](#on-the-command-line)
- [Controlling size and shape](#controlling-size-and-shape)
- [Coverage](#coverage)
- [Near-miss invalid inputs](#near-miss-invalid-inputs)
- [From Go](#from-go)
- [Testing code that consumes parse results](#testing-code-that-consumes-parse-results)
- [Fuzzing](#fuzzing)
- [How it works, and what it cannot do](#how-it-works-and-what-it-cannot-do)

## On the Command Line

`sxir sample` prints distinct inputs that the grammar accepts, ten by default (`-n`), each as a Go-quoted string on its
own line, so that inputs containing line breaks stay on one line. With the JSON grammar of
[alpha-parsers/json](../../testdata/grammars/json/json.sxir):

```bash
sxir sample -g testdata/grammars/json/json.sxir -n 8
```

```text
" [  \n]"
"\tfalse"
"\"\\r\"\t "
" [\t]"
"{} \n"
" \n{\t\t\t}\t\r"
"null"
"{\n\r\"\\uEA57^1\"\t\t:1E+71,\"\"\n:null\n \r,\t\"*ଦ\":\t\t\t{\"\"\t:\n\n\nnull\t,\"\\r\":null,\"an<5\": true,\"\":\rnull}\t\t\t,\"ጴ,G\":\t\n true}"
```

The inputs are random, not pretty: the grammar allows whitespace between tokens, so the inputs contain it, and
characters are drawn mostly from printable ASCII with some multi-byte characters mixed in, and otherwise from any code
point the character class matches (never a surrogate). `strconv.Unquote` reads each line back.

`-seed` selects the random decisions; the default is 0. With the same version of SyntaxIR, the same grammar, options and
seed give the same inputs on every run and machine, whichever Go release built it, so a seed is enough to reproduce a
test case. Across versions of SyntaxIR they may differ, as the generator's algorithm changes as it improves. Keep the
inputs themselves (as test files, or in a fuzz corpus) where they must not change. `-f json` prints a JSON document instead:

```bash
sxir sample -g testdata/grammars/json/json.sxir -n 2 -seed 5 -f json
```

```text
{
  "start": "main",
  "seed": 5,
  "inputs": [
    "null",
    "{\"\":-0e941\t\t,\"\"\n\r : []\t \n}"
  ],
  "stats": {
    "candidates": 2,
    "rejected": 0,
    "failed": 0,
    "exhausted": 0,
    "duplicates": 0,
    "checkCuts": 2,
    "predicateCuts": 0,
    "ruleCuts": [
      {
        "rule": "ws",
        "checks": 2,
        "predicates": 0
      }
    ]
  }
}
```

`stats` counts the work, as `Stats` does in Go (see [From Go](#from-go)). `ruleCuts` splits the cuts by the rule
whose body holds the check or predicate, the rules with the most cuts first, as `Generator.Cuts` does.

`-s` selects the start rule (the grammar's default start rule if omitted). A compiled grammar (`.sxirc`) cannot be
sampled: generation needs the grammar source.

If the grammar accepts fewer distinct inputs than requested, or the generator cannot find more, `sxir sample` prints
what it found and says so on standard error (`sxir sample: found only 3 distinct inputs`). If it finds none at all, it
fails: the grammar may accept nothing (`rule main = "a"* "a"`: the repetition takes every `a`), or every input may fail
an action at run time. The error tells what became of the attempts:

```text
sxir: sample: no input found that the parser accepts in 100 attempts: 0 candidates rejected by the parser, 0 searches out of budget, 100 searches without a way to finish (2900 ways cut by checks, 0 by predicates; most cuts in main (2900 by checks, 0 by predicates))
```

Here no search found a way to finish, and checks cut thousands of ways: the generator saw that the parser would not
match what it was writing, all of them in `main`. The error names up to three rules with the most cuts; a check
belongs to the rule whose body holds the lookahead, ordered choice, optional, repetition or `$$` behind it, even when
the text that decides it comes from another rule. Candidates rejected by the parser point at what the generator cannot check, such as
actions; searches out of budget at inputs too long for `-budget`; many cuts by predicates at predicates that the
search rarely satisfies.

## Controlling Size and Shape

Three options shape the inputs. They are soft: past a bound, the generator prefers the shortest way to finish the
input, but it goes further when the input requires it (a predicate that counts the nesting, or a longer match).

| Flag | Option | Default | Bounds |
|:--|:--|:--|:--|
| `-max-depth` | `WithMaxDepth` | 5 | Recursion: calls of rules that are already active (an array directly in an array of the JSON example counts 3, since `value`, `array` and `elements` are each entered again) |
| `-max-repeat` | `WithMaxRepeat` | 3 | Iterations a repetition aims for beyond its minimum, and operators in a chain of an Operators Rule |
| `-max-len` | `WithMaxLen` | 512 | Length of the input in bytes |

The options and their limits are defined in [Options](../../spec/runtime/sampling.md#options). The defaults are the constants `sample.DefaultMaxDepth`, `sample.DefaultMaxRepeat` and `sample.DefaultMaxLen`.
`sample.DefaultAttempts` (100) is the number of candidates tried for one input, set by `WithAttempts`, and
`sample.DefaultBudget` (20000) is the number of steps one attempt may take, set by `WithBudget`.

A repetition takes each further iteration with probability 1/2, so short lists are the most common. For readable
calculator expressions:

```bash
sxir sample -g examples/calculator/calc.sxir -n 5 -seed 7 -max-len 30 -max-repeat 1
```

```text
"\n(12\r-38.3 ) +11.04 "
" 46.8"
"\n(\r(-\t(\r((2) --\t36.89) ) )+1 )"
"(\r2.06)\r^ ((86.1)\r^\n( ( 8.37) ))"
"\r(\r8\r+\t(\n(\t1\n^6.52\t)^(30\t)\t)\r)"
```

Smaller bounds give smaller, more numerous distinct inputs; larger ones exercise deep nesting and long lists. Very
large lengths make each attempt slower and can lower coverage on large grammars: the generator works within a budget of
steps per attempt, and the defaults are a good compromise for the grammars in [examples](../../examples/).

`New` first analyzes the grammar's minimum derivation depths, text lengths and coverage reach sets. It processes
acyclic callees before callers and propagates changed estimates through a bounded worklist for recursive grammars.
This avoids repeated whole-grammar sweeps caused by declaration order. `WithBudget` bounds generation attempts;
it does not bound constructor analysis, and it is unrelated to the parse budget of `WithLimits`. Dense coverage
sets still grow with the number of rules and targets.
Minimum-length estimates saturate at 2³⁰ bytes on both Go integer widths, so
recursive dependencies and large repetition bounds cannot wrap into negative estimates.

Three limits are hard, and each has a knob:

- An attempt gives up after a budget of steps (`-budget`, `WithBudget`, default 20,000; a step is roughly one
  expression generated or Operators Rule scope inspected). An input that needs more, such as `"a" #repeat(25000)`, is found only
  with a larger budget.
- A repetition never takes more than `8 × max-repeat + 4` iterations beyond its minimum (28 by default), even when a
  predicate wants more: `x:"a"* {len($x) == 29}` needs `-max-repeat 4`.
- Recursive rule calls never nest more than `max-depth + 8` deep (13 by default): an input that must nest 15 levels
  deep needs `-max-depth 7`.

## Coverage

With `-coverage`, the generator prefers rules and alternatives that no input has exercised yet, and `sxir sample`
reports on standard error what the inputs exercised and what they missed. Take a list whose items may be words,
numbers or booleans:

```sxir
// items.sxir
@start
rule main = item ("," item)*
rule item = word / number / "true" / "false"
rule word = [a-z]+ #atomic
rule number = [0-9]+ #atomic
```

```bash
sxir sample -g items.sxir -n 5 -coverage
```

```text
"3,rs,51,6"
"3,57"
"v,hc,a,0"
"05,e"
"12,ed"
rules 4/4 (100%), alternatives 2/4 (50%)
missed item: choice 2: "true" (tried in 5 attempts: 5 accepted without it; most cuts in item (50 by checks, 0 by predicates); shortest input 4 bytes)
missed item: choice 3: "false" (tried in 5 attempts: 5 accepted without it; most cuts in item (50 by checks, 0 by predicates); shortest input 5 bytes)
```

No input exercises `"true"` or `"false"`, however many you ask for: `word` comes first in the ordered choice and
matches `true` itself, so the parser never reaches the later alternatives. A missed alternative is often a bug of this
kind; here the fix is to try the keywords first: `rule item =  ("true" / "false") ![a-z] / word / number `.

Each missed line says why, in parentheses. The generator tried both alternatives in all five attempts, and each time
the check of `item` that an earlier alternative must not match there (`word` matches `t`) cut the way, so the attempt
found an input without them. The explanation counts the attempts that tried the target and gave no input that
exercises it: those that found an input without it, candidates that the parser rejected, and searches that ran out of
budget or found no way to finish; it names the rules whose checks and predicates cut the most ways in those attempts.
`not tried` means that no search took the target. The shortest input length comes from the structure of the grammar
alone (it leaves out lookaheads and predicates): when it is beyond `-max-len`, the length bound keeps the search away.

The report counts the rules that the start rule reaches, the alternatives of ordered choices, and the operands and
operator parts declared in Operators Rules. It lists separately, and does not count:

- `unreachable`: rules that generation cannot exercise, because the start rule does not call them or calls them only
  inside a negative lookahead (`!keyword`), the skip of `#recover`, or an expression that can never match;
- `never match`: rules that the start rule calls but that can never match, such as rules that end in `_|_` to report
  an error. Alternatives that can
  never match are not counted either.

An [inline action](actions.md) counts as a rule, because the parser runs it as one, and the report names it by
the rule that holds it: `the inline action in rule main`, or `inline action 2 in rule main` when the rule holds
several. The alternatives are printed as written, with the inline action in place.

For the XML grammar of [alpha-parsers/xml](../../testdata/grammars/xml/xml.sxir), 50 inputs cover all of it:

```bash
sxir sample -g testdata/grammars/xml/xml.sxir -n 50 -seed 1 -coverage > /dev/null
```

```text
rules 74/74 (100%), alternatives 89/89 (100%)
```

Not every grammar is like that. The Python grammar of [alpha-parsers/python](../../testdata/grammars/python/python.sxir) keeps the
indentation of the current block packed in a variable and compares it in predicates (`stmt_sep`, `indented_block`).
The generator evaluates these predicates on the indentation it generated, but few of the indentations it tries
match the block's, so it seldom gets past the first line of a block and misses the rules that need more:

```bash
sxir sample -g testdata/grammars/python/python.sxir -n 50 -seed 3 -coverage > /dev/null
```

```text
rules 121/336 (36%), alternatives 115/471 (24%)
missed rule: stmt_sep (tried in 4 attempts: 4 without a way to finish; most cuts in stmt_sep (0 by checks, 11984 by predicates), ws (24 by checks, 10 by predicates), idstart (28 by checks, 0 by predicates); shortest input 2 bytes)
missed rule: indented_block (tried in 1 attempt: 1 without a way to finish; most cuts in ws (876 by checks, 55 by predicates), kw_nonlocal (4 by checks, 0 by predicates), indented_block (0 by checks, 1 by predicates); shortest input 5 bytes)
...
unreachable: keyword
```

The predicates of `stmt_sep` cut thousands of ways: they are the indentation comparisons. How far the generator gets
depends on the seed, since it must happen to try the indentation of the block: the same command with the seeds 1 to 6
covers between 2% and 38% of the rules. More inputs reach more (200 inputs with seed 3 cover 49% of the rules), but
such a grammar is better tested with real inputs: the
tests of the ready-made parsers use the specifications and the reference implementations of their languages.

With `-f json`, the report is the `coverage` member of the document. Coverage is measured on the way the generator
derived each input, which is the parser's way unless the generator could not tell (see the
[limits](#how-it-works-and-what-it-cannot-do)).

## Near-Miss Invalid Inputs

`-invalid` generates inputs that the grammar rejects: each is an accepted input with one mutation (a deletion,
insertion, substitution, duplication, swap or truncation), kept only if the parser rejects the result. In the JSON
format, each comes with the input it was made from, the mutation (positions are byte offsets in the base) and the
error:

```bash
sxir sample -g testdata/grammars/json/json.sxir -n 3 -invalid -f json
```

```text
{
  "start": "main",
  "seed": 0,
  "invalid": [
    {
      "input": " [ { \n]",
      "base": " [  \n]",
      "mutation": "insert \"{\" at 3",
      "error": "2:1: syntax error: expected \"\\\"\", \"}\", [ \\t\\r\\n]"
    },
    {
      "input": "t\"✵5\\u58CD⭧g\"",
      "base": "\n\"✵5\\u58CD⭧g\"",
      "mutation": "replace \"\\n\" at 0 with \"t\"",
      "error": "1:1: syntax error: expected \"-\", \"0\", \"[\", \"\\\"\", \"false\", \"null\", \"true\", \"{\", [ \\t\\r\\n], [1-9]"
    },
    {
      "input": "\r\n {} r\n",
      "base": "\r\n {} \n",
      "mutation": "insert \"r\" at 6",
      "error": "2:5: syntax error: expected end of input, [ \\t\\r\\n]"
    }
  ],
  ...
}
```

Use them to check error messages and positions, and recovery with `#recover`: a recovered error counts as rejected, so
the inputs of a grammar with `#recover` include ones that produce both a tree and errors. A grammar that accepts every
input, such as `rule main = .*`, has no near misses: `sxir sample -invalid` then fails with "no mutation found that the
parser rejects" (`sample.ErrNoInvalid` in Go), not with the error for grammars that accept nothing.

## From Go

`sample.Generate` is the shortest way: it returns up to `n` distinct inputs that the parser accepts, starting at the
parser's start rule (use `Parser.WithStart` for another).

```go
p, err := compiler.Compile(grammar.FromString("grammar.sxir", `@start
rule main =  pair ("," " "? pair)*
rule pair =  key "=" value
rule key =  [a-z]+ #atomic
rule value =  [0-9]+ #atomic / "\"" [^"\n]* #atomic "\"" / "true" / "false" `), compiler.WithStart("main"))
if err != nil {
	log.Fatal(err)
}
inputs, err := sample.Generate(p, 5, sample.WithSeed(1))
if err != nil {
	log.Fatal(err) // wraps sample.ErrNoInput (test with errors.Is) if nothing was found
}
for _, in := range inputs {
	fmt.Printf("%q\n", in)
}
```

```text
"h=\"\""
"in=true, i=true"
"utc=false"
"i=false"
"fjmv=false"
```

A `Generator` keeps state across calls: the random sequence, and what the accepted inputs exercised.

```go
g, err := sample.New(p, sample.WithSeed(1))  // options: WithSeed, WithMaxDepth, WithMaxRepeat, WithMaxLen,
                                              // WithBudget, WithAttempts, WithCoverage
in, err := g.Next()                           // one input ("h=\"\""); may repeat earlier ones
inputs, err := g.Generate(1)                  // distinct inputs (["in=true, i=true"])
fmt.Print(g.Coverage().Report())              // what the two inputs exercised
```

```text
rules 4/4 (100%), alternatives 2/4 (50%)
missed value: choice 0: [0-9]+ #atomic (not tried; shortest input 3 bytes)
missed value: choice 3: "false" (not tried; shortest input 7 bytes)
```

`Coverage` returns the numbers and lists as a struct (`Rules`, `RulesCovered`, `MissedAlternatives`, ...), where
each missed rule and alternative carries its explanation as a `sample.Why` (`Bypassed`, `Rejected`, `Failed`,
`Exhausted`, `Cuts`, `MinLen`), and
`Stats` counts candidates, rejected candidates, failed searches and those of them that ran out of budget,
duplicates, and the ways the search abandoned because a check (a lookahead, the order of a choice, `$$`) or a predicate
showed that the parser would not match them. `Cuts` splits those cuts by rule as `[]sample.RuleCuts`, the rules
with the most cuts first. A `Generator` is not safe for concurrent use; create
one per goroutine, with different seeds.

`Invalid` and `GenerateInvalid` return near-miss invalid inputs as `sample.Invalid` values:

```go
g, err := sample.New(p, sample.WithSeed(1))
invalid, err := g.GenerateInvalid(3)
for _, inv := range invalid {
	fmt.Printf("%q (%s): %v\n", inv.Input, inv.Mutation, inv.Err)
}
```

```text
"h=\"\" " (insert " " at 4): 1:5: syntax error: expected end of input, ","
"n" (truncate at 1): 1:2: syntax error: expected "=", [a-z]
"u=truee" (duplicate "e" at 5): 1:7: syntax error: expected end of input, ","
```

## Testing Code That Consumes Parse Results

Generated inputs are good test data for whatever you do with a tree: they reach constructs that hand-written tests
forget, and a seed reproduces any failure. Two kinds of checks work without knowing the expected output:

- **Properties** of your code that hold for every valid input: an evaluator does not panic and returns a value or a
  well-formed error; pretty-printing and parsing again gives the same tree; a converter's output is valid in the target
  format.
- **Differential tests** against another implementation of the same language. This test checks that the JSON grammar of [alpha-parsers/json](https://github.com/syntaxir/alpha-parsers/tree/main/json/) and Go's
  `encoding/json` agree, on 200 generated documents and on 200 near-miss invalid ones:

```go
func TestJSONAgreesWithEncodingJSON(t *testing.T) {
	p := ... // the parser of testdata/grammars/json/json.sxir
	g, err := sample.New(p, sample.WithSeed(1), sample.WithCoverage())
	if err != nil {
		t.Fatal(err)
	}
	inputs, err := g.Generate(200)
	if err != nil {
		t.Fatal(err)
	}
	for _, in := range inputs {
		if !json.Valid([]byte(in)) {
			t.Errorf("encoding/json rejects %q", in)
		}
	}
	invalid, err := g.GenerateInvalid(200)
	if err != nil {
		t.Fatal(err)
	}
	for _, inv := range invalid {
		if json.Valid([]byte(inv.Input)) {
			t.Errorf("encoding/json accepts %q (%s of %q)", inv.Input, inv.Mutation, inv.Base)
		}
	}
}
```

Use `WithCoverage` in such tests, so that a few hundred inputs reach most of the grammar, and keep the seed fixed so
that the test is deterministic. To explore further, run the same test with other seeds now and then.

## Fuzzing

Go's fuzzer mutates the inputs of its seed corpus. Started from nothing, it rarely gets past the first token of a
grammar; started from generated inputs, it mutates real documents. `sample.Seed` adds up to `n` distinct generated
inputs to the corpus of a fuzz test, each as one `string` argument, checks again that each parses, fails the test if it
cannot generate any, and returns them:

```go
// FuzzCalculator checks that the calculator never panics, whatever the input, that all backends agree,
// and that the generated inputs it is seeded with parse.
func FuzzCalculator(f *testing.F) {
	src, err := os.ReadFile("../examples/calculator/calc.sxir")
	if err != nil {
		f.Fatal(err)
	}
	p, err := compiler.Compile(grammar.FromString("grammar.sxir", string(src)), compiler.WithStart("main"))
	if err != nil {
		f.Fatal(err)
	}
	// Valid inputs, and near-miss invalid ones for the error paths.
	valid := map[string]bool{}
	for _, in := range sample.Seed(f, p, 20, sample.WithMaxLen(64)) {
		valid[in] = true
	}
	g, err := sample.New(p, sample.WithSeed(1), sample.WithMaxLen(64))
	if err != nil {
		f.Fatal(err)
	}
	invalid, err := g.GenerateInvalid(10)
	if err != nil {
		f.Fatal(err)
	}
	for _, inv := range invalid {
		f.Add(inv.Input)
	}
	f.Fuzz(func(t *testing.T, in string) {
		n, err := p.Parse(in) // must not panic
		if valid[in] && err != nil {
			t.Fatalf("generated input %q does not parse: %v", in, err)
		}
		m, err2 := p.(*vm.Parser).Iterative().Parse(in)
		if fmt.Sprint(n, err) != fmt.Sprint(m, err2) {
			t.Fatalf("%q: the iterative VM returned %v, %v; the default VM %v, %v", in, m, err2, n, err)
		}
	})
}
```

`go test` runs this fuzz target on its seeds only,
which makes it an ordinary test of the generated inputs; `-fuzz` starts fuzzing:

<!-- example: skip: fuzzes a test of the repository's own package, not a program of the page -->
```bash
go test ./pkg/sample -run '^$' -fuzz=FuzzCalculator -fuzztime=3s -parallel=1
```

```text
fuzz: elapsed: 0s, gathering baseline coverage: 30/30 completed, now fuzzing with 1 workers
fuzz: elapsed: 3s, execs: 42159 (14049/sec), new interesting: 49 (total: 79)
PASS
```

Replace the body of the fuzz function with what you want to hold for every input: your code that consumes the tree
must not panic, must not loop, and must handle `SyntaxError` and `SyntaxErrors` (from `#recover`). Keep seeds short
with `WithMaxLen`: the fuzzer works best on short inputs.

To fuzz incremental parsing, use `sxir edit-fuzz`, which starts from generated inputs too and edits them; see
[Fuzzing Edits](#fuzzing-edits).

## Fuzzing Edits

A `Document` has one rule: its result equals a fresh parse of its text. The rule can be checked mechanically for any grammar
(see [Incremental Parsing](incremental.md)). `sxir edit-fuzz` applies random sequences of edits, undos
and redos to a `Document` and, at the initial text and at each checkpoint, compares its result with a fresh parse of
`doc.Text()`: values with their full spans, and errors with their positions, expectations and messages. It runs
every backend in both position units:

```bash
sxir edit-fuzz -g examples/calculator/calc.sxir -seed 1
```

```text
ok closure/codepoints: 100 sequences, 998 checks compared, 0 skipped at the compute limit
ok closure/bytes: 100 sequences, 998 checks compared, 0 skipped at the compute limit
ok bytecode/codepoints: 100 sequences, 998 checks compared, 0 skipped at the compute limit
ok bytecode/bytes: 100 sequences, 998 checks compared, 0 skipped at the compute limit
ok bytecode-iterative/codepoints: 100 sequences, 998 checks compared, 0 skipped at the compute limit
ok bytecode-iterative/bytes: 100 sequences, 998 checks compared, 0 skipped at the compute limit
```

Each line counts the sequences run and the checks made, one at the initial text of each sequence and one at each
checkpoint.

The initial texts are the empty text and inputs generated from the grammar (see
[sampling inputs](sampling-and-fuzzing.md)), or the files given with `-corpus` (a file, or a directory read in name
order). Replacements mix parts of those texts with partial and complete multibyte characters and random bytes, so
edits split, join and break UTF-8 sequences. `-backend` and `-unit` take comma-separated lists to narrow the run;
`-sequences` (default 100) and `-operations` (default 32) set its size; in Go they are `Options.Sequences` and
`Options.Operations`, and `editfuzz.DefaultSequences` and `editfuzz.DefaultOperations` are their defaults.

A seed is not a reproducer: generation may change between releases. With `-save-failures dir`, the first failing
sequence is saved as JSON, and `-minimize` then shrinks it, keeping the same kind of failure, and saves the result
next to it. `-max-attempts n` bounds the candidate replays that `-minimize` tries (default 2000; in Go,
`editfuzz.DefaultMaxAttempts`). Without `-save-failures`, the message includes the failing sequence as JSON. Here a deliberately broken
`Document` fails:

<!-- example: skip: the failure comes from a deliberately broken Document, which no build has -->
```bash
sxir edit-fuzz -g calc.sxir -save-failures failures -minimize
```

```text
sxir: calc.sxir (seed 0): closure/codepoints: document result differs from a fresh parse at operation 21 (text "…") in error.error.col:
document: 1
fresh:    2
saved to failures/editfuzz-0be4ccb60eadff90.json
minimized to 4 operations in failures/editfuzz-9d0bcab55578f1b5.json
```

`edit-fuzz` also takes `-max-compute`, `-max-memory`, `-max-input` and `-max-depth` (see [cancellation-and-limits.md](cancellation-and-limits.md)). A saved sequence does not record them, so pass them again to `-replay`. `-missing-tokens n` and `-no-recovery` choose how the Documents and the fresh parses [recover](recovery.md); a saved sequence records them, so `-replay` takes neither. A check at which the
`Document` parse or the fresh parse exhausts the compute limit compares nothing and counts as skipped in the `ok` line;
a run, or a replay, that skips every check fails with an error that names the compute limit.

Replaying the minimized sequence fails the same way:

<!-- example: skip: the failure comes from a deliberately broken Document, which no build has -->
```bash
sxir edit-fuzz -g calc.sxir -replay failures/editfuzz-9d0bcab55578f1b5.json
```

```text
sxir: failures/editfuzz-9d0bcab55578f1b5.json: closure/codepoints: document result differs from a fresh parse at operation 3 (text " �6\t") in error.error.col:
document: 1
fresh:    2
```

The message names the first difference, here the column of the syntax error, with the two values there; the
command exits with status 1. The minimized sequence starts from a tab, inserts `6` before it, checks, inserts a
space and an invalid byte, and checks again:

```json
{
  "version": 1,
  "grammar_sha256": "f4ab154a3405db596d8950b251e7da79836105408eb0fbc56ec0cf6d3e9b272e",
  "grammar_normalization": "none",
  "start": "main",
  "backend": "closure",
  "unit": "codepoints",
  "seed": 0,
  "text_encoding": "base64",
  "initial_base64": "CQ==",
  "operations": [
    { "kind": "edit", "start": 0, "end": 0, "text_base64": "Ng==" },
    { "kind": "checkpoint" },
    { "kind": "edit", "start": 0, "end": 0, "text_base64": "IKw=" },
    { "kind": "checkpoint" }
  ]
}
```

`-replay file` runs a saved sequence, which records its start rule, backend, unit and recovery options; with `-minimize`, it
minimizes the sequence into the file's directory unless `-save-failures` is given. The file records the exact text
and replacements in base64, so invalid UTF-8 survives, and the SHA-256 of the exact grammar source: replaying with
another grammar, even one differing only in whitespace, is refused. A saved file is never replaced.

Edit positions are in the sequence's unit and refer to the text just before the edit; in `bytes`, they must fall on
character boundaries, as for `Document.Edit`. `undo` restores the text before the latest edit not yet undone and
`redo` reapplies it; a new edit clears the redo history. Both edit the same `Document`: undo with the single edit
that restores the earlier text. After every edit, undo and redo, the Document's text must be the edited text (in
`codepoints`, with each invalid byte replaced by U+FFFD). A wrong text and a panic in an edit or a parse are
failures too, reported in `text` and in `panic.edit`, `panic.document`, `panic.fresh` or `panic.both`. Some sequences start from generated texts joined into a few
kilobytes, which `Document` stores differently from short texts; a `-corpus` of large files tests more of them.

The same is available from Go in package `editfuzz`, whose API the specification defines in
[Edit Fuzzing](../../spec/runtime/edit-fuzzing.md#generating-sequences), for example in a test that keeps saved failures as regression
cases:

```go
src, err := os.ReadFile("grammar.sxir")
if err != nil {
	t.Fatal(err)
}
_, err = editfuzz.Fuzz(src, editfuzz.Options{Start: "main", Backend: editfuzz.BytecodeIterative, Unit: input.Bytes,
	Seed: 1, SaveFailures: t.TempDir()})
if err != nil {
	t.Fatal(err) // a *editfuzz.Failure, with the saved path
}
paths, _ := filepath.Glob("testdata/editfuzz/*.json")
for _, path := range paths {
	seq, err := editfuzz.Load(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := editfuzz.Replay(src, seq); err != nil {
		t.Errorf("%s: %v", path, err)
	}
}
```

`Replay` returns a `*editfuzz.Mismatch` for a failure and an `*editfuzz.InvalidError` for a sequence that does not
apply; `Minimize` takes a failing sequence and an attempt limit. Callbacks of extensions may run a different
number of times in the two parses; only results and errors are compared.

## How It Works, and What It Cannot Do

The generator walks the grammar from the start rule, making a random decision at each ordered choice, repetition,
optional expression and Operators Rule, and searches for a way to finish the input that the parser will accept; it
then parses the candidate and retries if the parser rejects it. While it writes, it steers away from inputs that the
parser would read differently:

- after taking an alternative of an ordered choice, the earlier alternatives must not match there;
- after stopping a repetition or skipping an optional expression, the element must not match there (repetitions are
  greedy);
- `!e` must not match; for `&e`, a text for `e` is generated and the input must continue with it;
- predicates are evaluated as the parser evaluates them where the generator knows the values that the generated text gives: captures with
  their text and positions, the elements of repetitions and the captures of rule nodes and iterations, variables,
  built-in functions, operators and casts, so indentation (as in [examples/outline](../../examples/outline/outline.sxir)) and matching tags (as in
  [alpha-parsers/xml](../../testdata/grammars/xml/xml.sxir)) work. The node of a rule declared with a named node
  type has a type that the generator does not model, so a cast to that type stays undecided and the parser decides;
- Operators Rule expressions are generated as chains of operands and operators, avoiding chains of `infix none` operators,
  with the outer infix/postfix tail filtered by level-restricted calls. Prefixes remain available at every operand
  position, including prefixes below the entry level. Their right operands can use operators tighter than the
  prefix's own level; coverage includes these RHS paths and the rules they call. Operators and nested targets
  that no reachable entry or prefix RHS permits are excluded. See the
  [prefix exception](operators-rule.md#level-restricted-calls) for the parser's contract.

After an already-used nonassociative operator closes its level, the stop check allows a caller to continue with
that token: `e "<" e` with `infix none "<"` can generate `a<a<a`. Other applicable infix and postfix operators still
prevent an early stop.

Nonassociative restrictions belong to each Operators Rule invocation, including prefix and infix right operands. A repeated
nonassociative operator in a tighter RHS also closes the enclosing frames, because the enclosing infix binds more loosely:
with low `infix none "<"` and higher `infix none "="`, the generator does not produce `a<a=a=a` (the second `=` belongs
to neither frame), and it rejects `a=a=a`, which repeats `=` in the same frame. It can produce `a<a=a`. Explicit rule calls start their own state. Scope traversal consumes
the generation budget; the operator-count bound remains per chain.

For overlapping parts, stop checks compare all infix/postfix candidates by consumed length and declaration
order before checking the winning part's level or nonassociative restriction. A longer disabled part can therefore
belong to the caller even when it starts with a shorter enabled part. Skip, competing parts, scope traversal and
recursive RHS checks share one bounded matcher allowance; incomplete input keeps the check pending, while unsupported matching
leaves the decision to the parser.

An infix continuation must have a successful whole RHS. With prefix `"~"` and infix `"!"`, the generator can
produce `a!~` for `e "!~"`: the attempted RHS has no operand, so the ordinary infix rewinds for the caller.
Conversely, `a!~a` has a complete RHS and cannot be assigned to that caller suffix. The bounded check follows
nested prefix and infix/postfix paths for supported syntax, preserving declaration ties, binding, operand
fallback and nonassociative scopes. It does not equate a prefix token or successful primary with RHS success;
a later cut can still make that RHS fail. When led parts cannot commit, the check can prove success despite an
unfinished future tail; its endpoint is only a witness. Unsupported cuts, predicates, Operators Rule references, left
recursion, recovery and exhausted matching remain inconclusive. Every returned input is still parsed and accepted.

What the generator cannot evaluate, it leaves to the parser: predicates over values built by actions or over the
elements of sequences, and lookaheads into Operators Rules or left-recursive rules. Those constructs are handled only by generating
and checking, which costs attempts; a grammar where most choices depend on them yields fewer inputs per second and
lower coverage. In practice:

- **No input found** (`sample.ErrNoInput`, or `sxir sample` fails): the error counts what became of the attempts.
  Check that some input parses at all: the grammar may accept nothing, or every input may fail an action at run time
  (candidates rejected by the parser). If the inputs it needs are long (searches out of budget), raise the budget
  (`WithBudget`) or, for long repetitions, `WithMaxRepeat`; if they are merely rare, raise `WithAttempts`.
- **Few distinct inputs**: the language may be small (`"a" / "b"` has two inputs). `Generate` stops after
  `WithAttempts` (100) inputs in a row that it already returned.
- **Missed alternatives** that should be reachable: read the explanation of each. Cuts by the checks of the choice
  mean that an earlier alternative may match their text (as with `word` and `"true"` above); many cuts by predicates
  mean that reaching them needs many predicates to hold at once, where more inputs or other seeds help; `not tried`
  with a shortest input beyond `-max-len` asks for a larger `-max-len`.
- **Inputs are not uniform** over the language and not minimized: they are test data, not a statistical sample.
