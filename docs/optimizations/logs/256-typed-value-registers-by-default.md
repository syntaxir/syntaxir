# 256. Typed Value Registers by Default

- **Status**: Adopted
- **Date**: 2027-01-01
- **Mechanisms**: [A360](../mechanisms/A360-typed-value-registers.md)
- **Flags**: `typed-lowering`
- **Decides**: `typed-lowering` adopted
- **Design**: [Typed Lowering](../../design/records/102-typed-lowering.md)

## Problem and Mechanism

The typed table of a generated Go parser builds the values of `ParseValue` while it parses. Without the setting it
carries them as `any`, gathers each list on a stack of `any`, and makes a match cell for each string node.

With `typed-lowering`, the rules of that table hold structs in registers of their Go types
([record 227](227-typed-value-registers.md)), gather the lists of struct fields on stacks of the element types
([record 228](228-lists-on-scratch-stacks.md)), and keep a string node as the two offsets of its match until something
stores it ([record 229](229-string-nodes-built-at-the-store.md)). The operands of an Operators Rule are held in the
same way. This record has the timed runs and the costs by which the setting is on by default.

## Applicability

| Execution profile | Status | Reason |
|:--|:--|:--|
| Typed Go, `ParseValue` | Partial | The flat rules and the Operators Rules that [A360](../mechanisms/A360-typed-value-registers.md#scope) lists; the others keep the dynamic form |
| Typed Go, Documents | Not applied | A Document parses with the Node table, and its typed values are views of the nodes |
| Go Node, recognizer | Not applicable | They have no typed table |
| TypeScript, closure engine, VMs | Not applicable | The setting acts on typed Go alone |

## Reproduction

In a clean checkout of the benchmark repository, with `$MAIN` a clean checkout of the revision:

```sh
go run ./cmd/timed -main $MAIN -parts settings -settings typed-lowering -rounds 20
```

Each row parses with the parser of the profile, with the setting changed, and with a second copy of the parser of the
profile as the control, in rotated rounds of one second, one fresh process for each. The command times every profile;
`-profiles size` times the size profile alone. In the runs of the speed and memory profiles below, the profile had the
setting off. On a revision that has it on, as in the run of the size profile, the changed arm is the parser without it,
`typed-lowering=off`, and the ratio that the command prints is off to on: above 1, the setting makes the parser faster.
The off form is `-no-opt typed-lowering`.

## Results

Times are on an Apple M5 Max with Go 1.27.4, 20 rounds, `ParseValue`. JSON, CSV and XML are inputs scaled up from the
files of the corpus. In the speed and memory profiles, the ratio is on to off: the median of the ratios of the rounds,
with the 95% interval of that median. A row counts as faster only if the interval does not hold 1, the effect is larger
than the difference between the two copies without the setting, and those two differ by at most 1.5%.

| Profile | Grammar | On / off | 95% interval | Control / off |
|:--|:--|--:|:--|--:|
| speed | JSON | 0.640 | 0.628 to 0.659 | 0.999 |
| speed | CSV | 0.648 | 0.643 to 0.653 | 0.992 |
| speed | XML | 0.657 | 0.652 to 0.663 | 0.994 |
| memory | JSON | 0.687 | 0.682 to 0.694 | 1.000 |
| memory | XML | 0.665 | 0.657 to 0.675 | 0.996 |

- The speed profile was timed on 2026-12-30 on main at `4f6b990636`. The ratio of the control to the parser without the
  setting is 1.0009 over all rows, as a geometric mean.
- The memory profile was timed on 2026-12-29 on main at `d509a95f6d`, with 0.9921 for the same mean. CSV has no row
  there: its two copies without the setting differ by 1.9%.
- No claim is made in these two profiles for YAML, CEL, CUE, Go, Python, TypeScript, DuckDB and the streamed CSV. Their
  differences are small against the spread of the run, and none of them is slower beyond it.

The size profile was timed on 2027-01-02 at `a2c6abe8bc`, with the setting on in the profile, over 12 rows: the ten
grammars, and CSV parsed incrementally and as a stream. Without the setting the parsers take 1.110 times as long, as a
geometric mean, and the ratio of the control to the profile's parser is 0.9992. Six rows are faster with the setting,
and none is slower. The ratio here is that of the medians of the two parsers over the rounds, on to off, with its 95%
interval, and the control is compared with the parser that has the setting:

| Profile | Grammar | On / off | 95% interval | Control / on |
|:--|:--|--:|:--|--:|
| size | JSON | 0.706 | 0.702 to 0.712 | 1.002 |
| size | CSV | 0.647 | 0.644 to 0.652 | 0.998 |
| size | XML | 0.684 | 0.679 to 0.686 | 1.003 |
| size | YAML | 0.979 | 0.974 to 0.984 | 0.999 |
| size | CEL | 0.973 | 0.969 to 0.980 | 0.999 |
| size | TypeScript | 0.994 | 0.986 to 0.998 | 1.003 |

No claim is made there for CUE, Go, Python, DuckDB and the incremental and streamed CSV: the intervals of their ratios
hold 1. Without the setting, a pass allocates 1.008 times the bytes in 1.039 times the allocations, as geometric means
over the 12 rows.

### Costs

**Counted `Memory` can rise for deeply nested lists.** The elements of a list wait on their stack until the action of
the rule takes them, where the dynamic form may hold the first of them in a local that is not counted. The least
`Memory` that a parse of string input needs, counted on 2027-01-02 at `def1762226`:

| Input | Off | On | Change |
|:--|--:|--:|--:|
| JSON, `object.txt` | 61,682 | 2,266 | -59,416 |
| CSV, `basic.txt` | 61,126 | 1,702 | -59,424 |
| XML, `document.txt` | 71,948 | 71,964 | +16 |
| CUE, 1,000 fields that each hold a struct with a list | 9,331,214 | 9,069,070 | -262,144 |
| 5,000 nested rules that keep the first element of a `concat` and fail | 95,225 | 124,985 | +29,760 |
| 5,000 nested rules that keep 64 tuples of two strings and fail | 41,472,123 | 46,171,243 | +4,699,120 |

Of the 30 files of the corpus that parse, the XML document alone rises, also on reader input, by the same 16 bytes. Of
Python's list targets nested up to 199 levels, 63 depths rise, by at most 2,160 bytes (0.13%) at 138 levels, and the
others do not. XML elements with one attribute each, nested up to 300 levels, all fall. Nothing bounds the rise where
rules nest: it grows with the depth and with the size of the elements. A parse close to its `Memory` limit can therefore
reach it with the setting on and not with it off.

**The code is larger.** Sizes at `def1762226`, 2027-01-02, for darwin/arm64: each form is generated with the library
imported and a recognizer, and linked into a program that calls only `ParseValue`. The program is its machine code and
the other sections that take space in the file, without debug information. The parser's part is the symbols of the
parser's own packages: their machine code, and their data, which are tables and initialized variables. Type descriptors
and line tables name no package, so they count in the program alone. The bytes are those of the speed profile, and the
changes are the range over the three profiles:

| Grammar | Program, off | On - off | Change | Parser's code, off | On - off | Change | Code and data, change |
|:--|--:|--:|--:|--:|--:|--:|--:|
| JSON | 2,599,625 | -6,519 | -0.3% | 63,776 | +2,992 | +4.1% to +5.1% | +3.9% to +4.6% |
| XML | 3,190,962 | +34,845 | +1.0% to +1.1% | 348,800 | +8,464 | +2.1% to +2.5% | +1.9% to +2.3% |
| CSV | 2,555,226 | -19,616 | -0.8% | 33,680 | +96 | -0.7% to +0.7% | -0.7% to +0.3% |
| Calculator | 2,527,004 | +10,026 | +0.4% | 52,128 | +5,456 | +10.3% to +11.1% | +10.2% to +10.9% |
| DuckDB | 13,901,875 | +77,717 | +0.6% | 6,999,776 | +41,760 | +0.5% to +0.6% | +0.5% to +0.6% |
| TypeScript | 9,163,186 | +62,613 | +0.6% to +0.7% | 3,923,968 | +22,240 | +0.4% to +0.6% | +0.3% to +0.5% |

CEL, CUE, Go, Python, YAML, Minilang and the calculator with left recursion stay within these ranges: their programs
grow by 0.0% to 0.8% and the machine code of their parsers by 0.4% to 1.5%.

The source text grows by more than the program. In the manifest of generated output, `parser.go` of the plain typed form
is 0.3% (Outline) to 14.0% (the calculator) longer.

**Each parse holds more state, up to 384 bytes.** The object that holds the chunks of the values also holds the stacks.
Its largest step on the ten grammars is 2,304 to 2,688 bytes, of Go in the speed profile; in the memory profile it is 32
to 352 bytes, of TypeScript. `Memory` does not count it ([record
102](../../design/records/102-typed-lowering.md#limitations) has the table).

The same state is the 4.6% more bytes in the speed profile, 4.9% in the size profile and 6.0% in the memory profile,
about 1 KB, that CEL allocated per pass in the timed runs: 8 inputs of at most 112 bytes, each with its own state.
Measured again on 2027-01-01, a parse of a CEL input allocates about 128 bytes more in the speed and size profiles and
about 48 in the memory profile, where the chunks have since become empty. The amount is the same for 1 copy of the input
and for 256, so it is 8% for the smallest input and about 0.1% or less for 256 copies. One run with the setting and one
without it gave 34 to 38 KB more for the 256 copies of one input, which their repeats did not.

**The result holds no more heap.** With the setting on and off, the live heap that the result holds, measured as what
its release frees, is equal to the byte: for each input of CUE and CEL that parses, for 1, 4, 16, 64 and 256 copies of
it, in all three profiles. The timed run of the memory profile gave 7,944 bytes off and 13,216 on for CUE. That
difference is not the parser's. The measurement takes the growth of the whole heap during the parse, and the process at
times allocates 5,320 bytes of its own in that span, in the same objects with the setting on and off; 13,216 is 7,896, a
usual value of the parser without the setting, and those 5,320. Thirty fresh processes each, and twenty at the revision
of the timed run, gave 7,848 to 8,024 bytes with both forms. In the timed runs of the speed and memory profiles, the
other rows allocated at most 0.1% more and retained at most 0.4% more. In the size profile, a pass of Go allocated 2.5%
more (1,017 bytes), of TypeScript 1.6% (757 bytes) and of CUE 0.6% (144 bytes), the other rows but CEL at most 109 bytes
more, and none of the ten grammars retained more than 16 bytes more; the run has no retained figure for the incremental
and the streamed CSV.

## Correctness and Tradeoffs

Values, ranges, errors, compute units and the least compute limit of a parse do not change. The long tier compares them
with the engine and with the parser without the setting, on the corpus, on sampled inputs, on reader input and in every
form of the storage. [Typed Direct Route](../../../spec/proofs/typed-direct.md) proves that values held in these forms
are the values of the specification. [Typed Lowering](../../../spec/proofs/lowering.md#typed-lowering) proves that the
two steps hold them so and keep every event, given the contracts of their operations. Every build checks the calls and
the scratch stacks of the lowered table, and the proof shows that the check suffices.

## Decision and Limits

On in every profile. It takes 29% to 36% off the time of `ParseValue` on JSON and XML in every profile and on CSV in the
speed and size profiles, for the costs above. The rise of counted `Memory` is accepted, which replaces the condition of
record 102's stage 3 that the least `Memory` on reader input does not rise: the alternative, lists made as early as in
the dynamic form, brings back the copies that the setting removes.

`-no-opt typed-lowering` gives the parser without it, which is the form that the rules outside the setting's scope use
and the one that the parity tests compare with. It is the choice where the least count of `Memory` on deeply nested
lists matters more than time.
