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
`#recover`, grew from 674 KB to 1.26 MB with its strict tables.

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
| SyntaxIR grammar (`internal/frontend/parser/sxirparser`) | 1,262,141 | 918,231 | −27.2% |

`TestGeneratedRowSharing` checks on a grammar with left recursion, `#recover` and `#missing` that the
rows of the rules that no recovery or insertion reaches are shared, that the rows of the others are
not, and that the parses equal the engine's in every entry point; a printer that shares the strict
row of a rule whose body differs must be caught. The comparisons of the strict-first passes with the
engine run with the setting on, its default.
