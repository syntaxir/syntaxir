# 237. Shared Rows of Derived Tables

- **Status**: Adopted
- **Date**: 2026-12-27
- **Mechanisms**: [G610](../mechanisms/G610-shared-rows-of-derived-tables.md)
- **Flags**: `row-sharing`
- **Decides**: `row-sharing` adopted

## Problem and Mechanism

A generated Go parser of a grammar with a fallible `#recover` prints the tables of its strict program
beside its own, and one with `#missing` the tables of its insertion program: a Node table, a
recognizer table, a typed table and the traced copies of each. The strict program differs from the
grammar's only in the rules that reach a `#recover` and the rules whose flags its compilation changes,
yet every table printed the code of every rule again. The parser of the SyntaxIR grammar, which has
`#recover`, grew from 674 KB without strict tables to 1.27 MB with its typed strict tables (a
typed-only parser prints no Node strict table).

With `row-sharing`, the printer compares each row of a derived table with the program's row at its
position, after the parser is printed, and makes an equal row the program's row
([G610](../mechanisms/G610-shared-rows-of-derived-tables.md)). The functions and variables that only
the derived tables reach are replaced by equal ones of the program's tables, or of each other, so the
typed functions that call each other directly are printed once too.

## Applicability

| Execution profile | Status | Reason |
|:--|:--|:--|
| Generated Go Node, recognizer and typed parsers with strict or insertion tables | Applied | Rows whose code, data and traced copy equal the program's row |
| Generated Go parsers without derived tables | Not applicable | They have one table of each kind |
| Closure engine, VMs, TypeScript | Not applicable | They print or build no derived tables of this form |

A row that a parse can enter is shared only when the two grammars have the same seen count and run
keys, and a typed row only with the row it derives from.

## Reproduction

```sh
go run ./cmd/sxir gen -g sxir.sxir -module x/s -lib import -types -typed-only -expectations -o /tmp/on
go run ./cmd/sxir gen -g sxir.sxir -module x/s -lib import -types -typed-only -expectations -no-opt row-sharing -o /tmp/off
go test -run 'TestGeneratedRowSharing|TestGeneratedRecoveryPasses' ./internal/backend/codegen/golang/print
```

## Results

The size of the printed `parser.go`, in bytes, with `row-sharing` off and on, from the same printer.

| Parser | Off | On | Change |
|:--|--:|--:|--:|
| SyntaxIR grammar (`internal/frontend/parser/sxirparser`) | 1,268,810 | 921,779 | −27.4% |
| Recovery JSON (`testdata/recovery/json.sxir`) | 195,002 | 195,002 | 0 |
| Recovery CEL (`testdata/recovery/cel.sxir`) | 1,018,050 | 1,018,050 | 0 |
| Minilang (`examples/minilang`) | 231,466 | 231,466 | 0 |
| `bench/grammars/budget_recover.sxir` | 18,134 | 18,134 | 0 |
| The corpus grammars of `testdata/grammars` (10), with their `generate.txt` options | | | 0 each |

Of these parsers, only the parser of the SyntaxIR grammar has derived tables. The corpus grammars
have no `#recover` or `#missing`. The recovery grammars and minilang have no strict table, because
their strict passes have the rule flags of the program and run its tables with every `#recover`
inert. They have no insertion table either, because their options insert nothing. The
SyntaxIR parser was generated with `-lib import -types -typed-only -expectations`, the corpus
parsers with their `generate.txt` options, the recovery grammars with `-lib import -types
-recognize -document -observability -expectations`, minilang with `-lib import -types -recognize
-expectations`, and `budget_recover` with `-lib import -recognize`.

`TestGeneratedRowSharing` checks on a grammar with left recursion, `#recover` and `#missing` that the
rows of the rules that no recovery or insertion reaches are shared, that the rows of the others are
not, and that the parses equal the engine's in every entry point; a printer that shares the strict
row of a rule whose body differs must be caught. `TestGeneratedRowSharingPositions` checks the
Documents of a grammar whose strict program has a value-free twin at another position than the
program's, in node and typed parses, against parses from scratch; a printer that compares rows without
their positions, and so runs the strict twin with the program twin's ID, must be caught. The comparisons of the strict-first passes with the
engine run with the setting on, its default.
