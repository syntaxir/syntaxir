# 229. String Nodes Built at the Store

- **Status**: Adopted with [record 256](256-typed-value-registers-by-default.md)
- **Date**: 2026-12-21
- **Mechanisms**: [A360](../mechanisms/A360-typed-value-registers.md)
- **Flags**: `typed-lowering`
- **Decides**: `typed-lowering` adopted

## Problem and Mechanism

[Record 228](228-lists-on-scratch-stacks.md) left string nodes in their dynamic form. A rule of a string node type
made a match cell where its body matched, its callers held the cell as `any`, the conversion at a field read the cell
again, and the publication of the result copied it into a node of its named type. A rule that matched and then failed
in its caller had made the cell for nothing.

With `typed-lowering`, a rule of a string node type now returns the two offsets of its match, or of the capture that
its action gives on, and its callers hold them until a struct field, a list or the result stores the value. Only there
is the node made, directly in the storage of the published string nodes, so a way that fails after the match makes
none. The memo entry of such a rule holds the match cell of the offsets, as the runtime's entry does, and a hit hands
out the cell, so a memoized match has one node however often the parse stores it. A join of struct and string node
types holds its value in the join's own type wherever every value that its register takes is read on every way the
parse goes on from. Where a function may drop such a value, as where a label is tried as a field before an expression
at the same position, the join is held: its register keeps the offsets, and the node is made where the value is read.
This is the third stage of [design record 102](../../design/records/102-typed-lowering.md).

## Applicability

| Execution profile | Status | Reason |
|:--|:--|:--|
| Generated Go typed parses, observed or not | Partial | String nodes of the rules of the typed table that structs, lists and joins store, and the captures of terminals, classes and `#atomic` rules |
| Generated Go typed Documents, and parses that insert missing tokens | Not applied | As for structs |
| Closure engine, VMs, Go Node, Go recognizer, TypeScript | Not applicable | Their actions build values without typed constructors |

A capture that a predicate reads keeps the dynamic form, since the library's evaluator reads it as a value, for
example the name that XML's `element` compares with its end tag. So does a capture of a literal with U+FFFD, which the
runtime gives as the literal's text (`runtime.literalText`) and which this stage does not build at the store; no cost of
the offsets form was found to differ, see the checks below. So does a capture that a value of the runtime takes, whose
match cell is the fresh cell of the capture rather than the cell of a rule's value that offsets give. So do an optional
field of a string node type, a join of string node types whose values reach an action of the library, and the string
nodes of the rules that record 228 leaves in the dynamic form.

## Reproduction

```sh
go run ./bench/value-instructions -compare typed-lowering
go test -run 'TestTypedLowering' ./internal/backend/codegen/golang/print
go test -run 'TestHeldJoins' ./internal/backend/codegen/golang/typedlower
go test -run 'TestCheck|TestHeldTypes' ./internal/ir/code/tval
```

The counts are those of [record 227](227-typed-value-registers.md), with the same command on the same machine: Go
1.27.4, Apple M5 Max. The setting off is the form before all three stages.

`TestTypedLoweringValues` compares the values, errors and units of the parsers of the corpus with the setting on and
with the conversion of their Node results, with and without limit controls. The grammars written for this stage have
string nodes stored into structs and lists, joins of a struct and a string node type, one of them held, memoized string
nodes that a third call at a position takes from the memo entry, and rules that give on the value of a choice. In the
long tier, a string node whose range starts at its end, one made of no text, a memo hit that hands out no match cell,
and a held join that makes the node of other offsets must be caught. `TestHeldJoins` checks which joins each grammar
holds, and that every function that names no held join is the same, byte for byte, as with no join held: JSON and CSV
hold none and print the parser of the stage before held joins, and XML holds two joins of its document type
declarations. The verifier rejects offsets in a join that is not held. `TestTypedLoweringReader` compares the values,
errors and units of the grammars of this stage on reader input with those on string input, in both units, for four
shapes of the reads and a source with a size. `TestTypedLoweringCaptureCosts` checks costs of captures, with mutants
that must be caught. On reader input, read whole, byte by byte and from a source with a size, it requires that the least
Memory be at most that of the parser off, for items nested 100 and 1000 deep, items side by side, JSON objects, texts
longer than the snapshot, a captured literal, held joins, memo hits, lists of captures and an Operators Rule, in code
points and once in bytes. On string input, a capture in an alternative that fails after it leaves no match cell, since
items that take the second of two alternatives that capture alike need the least Memory of items that take the first;
and a rule of a named string node type that gives on a capture allocates no more than the parser off, where a cell made
of offsets would not be fresh and the rule would copy it. A third candidate, a capture of a literal with U+FFFD whose
mutant reads the text through `Input.Text`, was dropped: on an input with an invalid byte its least Memory equals that
of the parser off (12141 bytes both), and the mutant's text equals the literal's in code points. The reason for the
Memory result is not traced. The value check of such captures on invalid UTF-8, among the grammars of
`TestTypedLoweringValues`, stays.

## Results

`ParseValue` with limit controls, in instructions per input byte, and the instructions per value built,
(`ParseValue` − `Recognize`) / values. Each row is the median of three runs; the counts of a row differ by at most
0.5%, except CSV with the setting on in bytes, which differed by 0.56% and 0.51% in two of its runs, and off in
code points, by 0.66% in one.

Every figure of this section is of the parsers of the parent of the commit "Keep the offsets of the matches of captures
in typed-lowering", where a capture of a terminal, a class or an `#atomic` expression still kept the dynamic form. JSON,
CSV and XML generate the same parsers with and without that commit, so their figures hold. The rows of the calculators
and Minilang, and the figures of the larger grammars below, have not been counted again since.

| Workload | Unit | Per byte, off | On | Change | Per value, off | On | Ratio |
|:--|:--|--:|--:|--:|--:|--:|--:|
| JSON | code points | 292.2 | 195.8 | −33.0% | 654.1 | 171.8 | 0.263 |
| JSON | bytes | 263.5 | 168.0 | −36.2% | 511.9 | 33.6 | 0.066 |
| CSV | code points | 219.1 | 140.7 | −35.8% | 922.8 | 450.3 | 0.488 |
| CSV | bytes | 176.2 | 101.9 | −42.2% | 663.7 | 215.0 | 0.324 |
| XML | code points | 319.3 | 210.8 | −34.0% | 708.4 | 55.2 | 0.078 |
| XML | bytes | 287.9 | 183.8 | −36.2% | 640.1 | 13.5 | 0.021 |
| Calculator, Operators Rule | code points | 687.9 | 668.3 | −2.8% | 600.9 | 560.8 | 0.933 |
| Calculator, Operators Rule | bytes | 683.1 | 663.5 | −2.9% | 591.1 | 550.5 | 0.931 |
| Calculator, left recursion | code points | 1415.6 | 1395.3 | −1.4% | 551.2 | 509.3 | 0.924 |
| Calculator, left recursion | bytes | 1410.6 | 1390.0 | −1.5% | 550.3 | 507.9 | 0.923 |
| Minilang | code points | 1240.4 | 1218.2 | −1.8% | 1661.8 | 1577.4 | 0.949 |
| Minilang | bytes | 1218.5 | 1194.4 | −2.0% | 1580.5 | 1488.5 | 0.942 |

Against record 228, the setting on, the instructions per value fall to 0.40 (code points) and 0.11 (bytes) on JSON,
0.62 and 0.44 on CSV, and 0.17 and 0.05 on XML; the calculators take 0.93, and Minilang 0.97 and 0.96. Time is not
measured here; the timed comparison below is of the held joins alone.

The deciding ratio of the design record compares the cost of the values alone, (`ParseValue` with the setting on −
skeleton) / values, with the cost beyond `Recognize` with it off. It is 0.455 (code points) and 0.310 (bytes) for
JSON, against 0.46 and 0.32 of the hand-lowered prototype that the record measured first and 0.86 and 0.85 of record
228, and 0.444 and 0.261 for CSV, against 0.75 and 0.68 of record 228.

The skeleton was made as in record 228, from the parser that this record generates with the setting on: a script
removed the struct and list constructors with the takes of their lists, the pushes on the scratch stacks, the nodes
made from offsets, the conversions of members to their joins, the offsets themselves and the match cells of memo
entries, and a memo hit hands out a zero value. It keeps the calls, the memo doors, the positions, the units, the marks
and cuts of the stacks, the loops and the depth. It takes 136.2 (code points) and 136.0 (bytes) instructions per input
byte for JSON, below `Recognize` as in record 228, and 72.8 in both units for CSV. The script and the edited parsers
are not in the repository, so the command under Reproduction does not give these counts.

Memory of one parse in code points, off and on, after twenty warm parses, the bytes and allocations the least of
five parses:

| Input | Least `Memory` limit | Bytes allocated | Allocations | Retained heap |
|:--|--:|--:|--:|--:|
| CSV, 5,000 records | 3,887,784 → 1,251,608 | 1,376,848 → 1,294,992 | 152 → 151 | 1,293,880 → 1,293,880 |
| JSON, 256 KiB | 4,845,790 → 1,846,462 | 1,894,304 → 1,808,320 | 216 → 213 | 1,807,176 → 1,807,176 |
| XML, 256 KiB | 9,733,405 → 5,662,349 | 2,158,032 → 2,101,072 | 193 → 191 | 2,098,552 → 2,098,552 |

These figures are of string input, and were taken before the test of the input that each match now makes
([Correctness and Tradeoffs](#correctness-and-tradeoffs)), whose cost on CSV is given there.

On reader input, off and on, in code points, the retained heap the least of three counts. The first three inputs are
the benchmark's, the others files of `testdata/grammars` repeated to 256 KiB:

| Input | Least `Memory` limit | Retained heap |
|:--|--:|--:|
| CSV, 5,000 records | 4,351,469 → 2,944,413 | 1,505,952 → 1,505,952 |
| JSON | 5,419,344 → 3,687,536 | 2,069,560 → 2,069,544 |
| XML | 10,307,087 → 7,097,231 | 2,361,048 → 2,361,032 |
| Python, `module.txt` | 100,560,703 → 100,323,151 | 3,896,392 → 3,896,392 |
| TypeScript, `declarations.txt` | 80,152,654 → 80,152,654 | 4,905,960 → 4,905,960 |
| DuckDB, `query.txt` | 139,696,156 → 139,418,852 | 4,400,744 → 4,548,104 |
| DuckDB, `statements.txt` | 118,256,737 → 117,457,073 | 4,883,840 → 5,022,936 |
| cue, `expressions.txt` | 140,991,265 → 140,516,193 | 6,700,400 → 6,700,400 |
| YAML, `flow.txt` | 173,145,017 → 169,974,745 | 12,828,792 → 12,828,776 |

These are figures of `ParseValueReader`; those of `ParseValueReaderAt` rise on the same inputs. Of the 35 inputs of
the eight grammars, the least `Memory` falls on 17, is equal on 6 and rises on 12, none longer than 602 bytes, by 16 to
152 bytes; the largest rise is 0.11%, on `doctype.txt` of XML. The retained heap rises on the two inputs of DuckDB, by
3.3% and 2.8%, and differs by at most 48 bytes on the others.
[Correctness and Tradeoffs](#correctness-and-tradeoffs) gives the causes.

Against record 228, the least `Memory` falls from 2,480,728 to 1,251,608 on CSV, the figure of the hand edit that set
the acceptance of the stage, from 3,113,982 to 1,846,462 on JSON and from 6,523,549 to 5,662,349 on XML, with the same
retained heap. The bytes and allocations were counted by another program than record 228's, which counts one more
allocation of 136 bytes in both forms.

The steps, as `sxir gen -stats` counts them with `-types -recognize -lib import`:

| Workload | Rules that return offsets | Held joins |
|:--|--:|--:|
| JSON | 5 | 0 |
| CSV | 1 | 0 |
| XML | 35 | 2 |

Of the larger grammars of the corpus, cue holds three joins, TypeScript seven, and DuckDB, Go, Python and YAML one
each. A held join costs instructions where it holds offsets: on the witnesses of design record 090 with 256 KiB inputs,
the collector off and the median of three counts, cue's string literals take 0.84% more than with every join in the
form of its values and cue's expressions 0.31% more, and the other witnesses of Python, TypeScript, DuckDB and YAML
differ by at most 0.5% either way. The commit named above changes the parsers of cue, DuckDB, Go, Python and TypeScript,
so these figures are not of the current parsers. A timed comparison of the held joins against every join in the form of
its values, twelve rounds on the same machine, found every ratio within the spread of the same parser timed against
itself.

## Correctness and Tradeoffs

The offsets stand for the cell of the text between them, with the name of the type and with their range, so the node
made at the store is the one that the dynamic form publishes
([Typed Direct Route](../../../spec/proofs/typed-direct.md)).
A reader parse drops its input below each commit point, so where a commit site lies between a match and a read of its
offsets, the parser makes the node at the match, as (T) of [Reader Inputs](../../../spec/proofs/reader-input.md)
requires; a Go parser has no commit sites, and holds offsets in every function. Each event of the
compute units keeps its own call, so the totals and the points where a limit stops a parse stay. With the setting off,
the generated parser is the same as before, byte for byte, except the line that names the library's protocol. The
library gains the constructor of a named string node in
the storage of the published nodes and the two halves of the memo door, and its protocol goes to 83.

A join held in the form of its values makes the node where its register takes the value, as before; held, it makes the
node where the value is read, and a way that fails in between makes none. Which joins are held is a static property of
the grammar, decided over the lowered module, so it does not depend on the input.

`Memory` counts the nodes made at the store in the typed result storage, as it counts structs.

Two costs do not depend on the kind of input. A push on a scratch stack is a store, so it builds the node of a string
node element, although the rule can still fail: DuckDB's `qn_dotted` pushes the first name and fails where no dot
follows, and `qn_string` then builds the node of the same name again. The parser off keeps the match cell on the kid
stack and publishes it when the action makes the list. On `query.txt` of DuckDB repeated to 256 KiB, the parser on
builds 33,903 string nodes, of which the result holds 28,006, and the parser off builds the 28,006; on `statements.txt`
the counts are 27,999 and 22,814. The 5,185 nodes left behind on `statements.txt` are those of `qn_dotted`. The 5,897
on `query.txt` are those of the two alternatives of `func_name`: 2,949 of `fn_single`, which pushes the name before its
lookahead for a parenthesis fails, and 2,948 of `fn_dotted`, which fails as `qn_dotted` does. The nodes left behind lie
in chunks with nodes of the result, which keep them alive, and are the whole rise of the retained heap. It is the same
on string input. And each list type has a scratch stack of its own, where the parser off has one kid stack. `Memory`
counts each by its capacity, so on a short input the sum of the stacks can pass the one: 280 bytes against 128 on
`doctype.txt` of XML, while every other part of the count is equal. Only that rise was broken down into its parts, not
the other 11.

The parser has changed in both. A scratch stack holds the offsets of a string node or its match cell, and the list makes
the nodes when it is taken, so a rule that fails after a push leaves none behind, and the retained heap does not rise.
The stack of a held join is the exception: it holds the values of the join, so the push still makes the node, and a rule
that fails after it leaves the node behind. No input measured has more heap for it. `Memory` counts the scratch stacks
and the kid stack together, at the most bytes that they have held at one moment. Record 102 has the
[figures](../../design/records/102-typed-lowering.md#memory).

On reader input (`ParseValueReader` and `ParseValueReaderAt`) the match makes the match cell, and the register holds it
in place of the offsets, as it holds the cell of a memo entry. The parser copies the texts of such an input, and short
texts share a snapshot of up to 1024 bytes while they lie in it. A text taken at the store, after the rest of its rule,
can begin before the snapshot, as the key of a JSON member does whose value was parsed since, and would copy up to 1024
bytes again, which its node keeps alive. Taken at the match, the texts are the copies of the parser off in the same
order, and the cell of a captured literal holds its constant. Reader input so keeps the match cells that string input
saves. Every match tests which input it has. A rule that does nothing between its value and its return returns the
cell from that test: where the cell and the offsets meet in one variable, the compiler moves the words of the register
on string input as well. A rule that leaves a nesting level or restores the variables there runs its exit on both
inputs. With the test, CSV on string input takes 136.5 instructions per byte in code points and 102.11 in bytes, the
median of seven runs; with one exit for both inputs in every rule it took 142.3 and 103.0.

## Decision and Limits

The setting is on in every profile ([record 256](256-typed-value-registers-by-default.md)). The third stage of the
design record first asked for no rise of `Memory` or of the retained heap of its witnesses on reader input. The heap
does not rise; `Memory` rises by 16 bytes on 1 of the 42 inputs that parse, which record 256 accepts as a cost. The
large grammars of the corpus keep many values in the dynamic form, for the reasons under Applicability and in record
228.
