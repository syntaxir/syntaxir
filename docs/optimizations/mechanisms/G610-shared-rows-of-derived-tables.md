<!-- generated:facts -->
# G610: Shared Rows of Derived Tables

- **Classification**: optimization ([design record 080](../../design/records/080-optimization-management.md))
- **Path scope**: Rows of the insertion and strict tables of generated Go parsers that equal the program's rows
- **An eligible subset, named under Scope, of**: Go Node, Go recognizer, typed Go

| Control | Kind | Default | Profiles | State | Backends | Record |
|:--|:--|:--|:--|:--|:--|:--|
| `row-sharing` | setting (printer) | on | speed on, memory on, size on | adopted (speed, memory, size) | Go Node, Go recognizer, typed Go | [237](../logs/237-shared-rows-of-derived-tables.md) |
<!-- /generated:facts -->

A generated Go parser of a grammar with recovery or `#missing` has the tables of the strict program, which
the strict passes of the parses with recovery enabled run, and the tables of the insertion program, which
the parses that insert missing tokens run. Each of those tables has the rules of the program in the same
order, and it differs from the program's table only in the rules whose flags or code its compilation
changes and in the rules that reach those. This mechanism prints the code of every other rule once, for
all the tables.

## Mechanism and Invariants

After the parser is printed, the printer compares the code of each row of a table of the strict or the
insertion program with the program's row at its position. A row is the row's data (its spec, string and
extra entries), the statements of the init functions that set its fields, and, for a typed table or a
traced copy, the row that it derives from; a unit is a package-level function, variable or constant. The
position of a rule row is part of it, since it is the rule's ID, which keys the memo entries of the rule: a
twin that the derived program has at another position is a different row, and a unit that names it is not
a unit that names the program's twin. Two
items are equal when their texts are equal once each local identifier is renamed by its order of
appearance and each reference to a unit or a row is replaced by the class of what it names. The classes
are the greatest such equivalence: every item starts in one class, and the classes are split by the texts
until they are stable, so rules that call each other in a cycle can be equal. Equal items run the same code
on equal rows.

A row equal to the program's row becomes that row: an init statement makes the row of the derived table
the program's row before the tables are linked (`SetStrict`, `SetInsertion`, `SetTStrict`,
`SetTInsertion`), and the statements that set the fields of the row and of its traced copy are not
printed. A unit that only the derived tables reach and that equals a unit of the program's tables, or
another unit that only they reach, is replaced by that unit, as the functions of a typed rule call each
other directly. The units that nothing reaches then are not printed.

A shared row keeps what a parse does. Its grammar is the program's grammar, which only the entry of a parse
reads (its options, its seen-memo stride and its run sites), so a row that a parse can enter is shared only
when the two grammars have the same seen count and run keys. Its leader numbers are those of the
program's table: the leaders of its cycle are rows that it reaches, which are equal too. Its traced copy is
the program row's, since the library keeps one traced copy of a rule (`TraceRules`, `TraceTRules`), so a
row is shared only when its traced copy is equal too. A row of a typed table is shared only with the row it
derives from. A variable that a statement assigns, or whose method a statement calls, has state of its
own, and references to it are compared by name. A table that an init statement uses in a way that the
comparison does not know shares no row.

## Scope

The rows of the strict and insertion tables of generated Go Node, recognizer and typed parsers, and the
functions and variables that only those rows reach. TypeScript prints its tables through its own route.

## Controls and Measurements

With `row-sharing` off, every table prints its own rows. Each shared row and each replaced unit is one
site of the setting, which `-opt-bisect-limit` can skip.

## Evidence and Implementation

Record [237](../logs/237-shared-rows-of-derived-tables.md). Source owners: the Go printer
(`internal/backend/codegen/golang/print`, `shareRows`) and the traced copies of the Go library.

[Optimization Catalog](../README.md)
