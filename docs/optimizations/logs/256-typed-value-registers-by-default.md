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
profile as the control, in rotated rounds of one second, one fresh process for each. In the runs below the profile had
the setting off. On a revision that has it on, the changed arm is the parser without it, `typed-lowering=off`, and the
ratio that the command prints is off to on: above 1, the setting makes the parser faster. The off form is
`-no-opt typed-lowering`.

## Results

Times are on an Apple M5 Max with Go 1.27.4, 20 rounds, `ParseValue`. JSON, CSV and XML are inputs scaled up from the
files of the corpus. The ratio is on to off: the median of the ratios of the rounds, with the 95% interval of that
median. A row counts as faster only if the interval does not hold 1, the effect is larger than the difference between
the two copies without the setting, and those two differ by at most 1.5%.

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
- No claim is made for YAML, CEL, CUE, Go, Python, TypeScript, DuckDB and the streamed CSV. Their differences are small
  against the spread of the run, and none of them is slower beyond it.
- **The time in the size profile has not been measured.** The setting is on there because the lowering is the same and
  the programs stay within 0.9% of their size, not because a time shows a gain.

### Costs

**Counted `Memory` can rise for deeply nested lists.** The elements of a list wait on their stack until the action of
the rule takes them, where the dynamic form may hold the first of them in a local that is not counted. The least
`Memory` that a parse needs, counted on 2026-12-29 at `5dd7626d08`, the change that made the stacks count together,
before it reached main, and not recounted since:

| Input | Off | On | Change |
|:--|--:|--:|--:|
| JSON, `object.txt` | 61,682 | 2,266 | -59,416 |
| CSV, `basic.txt` | 61,126 | 1,678 | -59,448 |
| XML, `document.txt` | 110,348 | 110,364 | +16 |
| Python, `strings.txt` | 145,848 | 145,864 | +16 |
| 5,000 nested rules that keep the first element of a `concat` and fail | 95,225 | 124,985 | +29,760 |
| 5,000 nested rules that keep 64 tuples of two strings and fail | 41,472,123 | 46,171,243 | +4,699,120 |

The two inputs with 16 bytes more are the only ones of the corpus that rise. Record 102, which counts another revision,
has the XML document alone. Of Python's list targets nested up to 199 levels, 63 depths rise, by at most 2,160 bytes
(0.14%) at 138 levels, and the others fall. Nothing bounds the rise where rules nest: it grows with the depth and with
the size of the elements. A parse close to its `Memory` limit can therefore reach it with the setting on and not with it
off.

**The code is larger.** The generated source grows by 1.3% to 6.6% on the ten grammars of the corpus. The machine code
of the parser's own packages grows by 0.2% to 3.4% on nine of them and shrinks by 0.7% to 1.8% on CSV; on the
calculator of the benchmarks it grows by 9%, about 5 KB. A linked program that calls only `ParseValue` changes by
-0.8% to +0.9%. These are the sizes of all three profiles on main at `3cfdb2c468`, 2026-12-30.

**Each parse holds more state, up to 384 bytes.** The object that holds the chunks of the values also holds the stacks.
Its largest step on the ten grammars is 2,304 to 2,688 bytes, of Go in the speed profile; in the memory profile it is 32
to 352 bytes, of TypeScript. `Memory` does not count it ([record
102](../../design/records/102-typed-lowering.md#limitations) has the table).

The same state is the 4.6% more bytes in the speed profile and 6.0% in the memory profile, about 1 KB, that CEL
allocated per pass in the timed runs: 8 inputs of at most 112 bytes, each with its own state. Measured again on
2027-01-01, a parse of a CEL input allocates about 128 bytes more in the speed and size profiles and about 48 in the
memory profile, where the chunks have since become empty. The amount is the same for 1 copy of the input and for 256,
so it is 8% for the smallest input and about 0.1% or less for 256 copies. One run with the setting and one without it
gave 34 to 38 KB more for the 256 copies of one input, which their repeats did not.

**The result holds no more heap.** With the setting on and off, the live heap that the result holds, measured as what
its release frees, is equal to the byte: for each input of CUE and CEL that parses, for 1, 4, 16, 64 and 256 copies of
it, in all three profiles. The timed run of the memory profile gave 7,944 bytes off and 13,216 on for CUE. That
difference is not the parser's. The measurement takes the growth of the whole heap during the parse, and the process at
times allocates 5,320 bytes of its own in that span, in the same objects with the setting on and off; 13,216 is 7,896,
a usual value of the parser without the setting, and those 5,320. Thirty fresh processes each, and twenty at the
revision of the timed run, gave 7,848 to 8,024 bytes with both forms. The other rows allocated at most 0.1% more and
retained at most 0.4% more in the timed runs.

## Correctness and Tradeoffs

Values, ranges, errors, compute units and the least compute limit of a parse do not change. The long tier compares them
with the engine and with the parser without the setting, on the corpus, on sampled inputs, on reader input and in every
form of the storage. [Typed Direct Route](../../../spec/proofs/typed-direct.md) proves that values held in these forms
are the values of the specification. [Typed Lowering](../../../spec/proofs/lowering.md#typed-lowering) proves that the two
steps hold them so and keep every event, given the contracts of their operations. Every build checks the calls and the
scratch stacks of the lowered table, and the proof shows that the check suffices.

## Decision and Limits

On in every profile. It takes about a third off the time of `ParseValue` on JSON and XML in the speed and memory
profiles and on CSV in the speed profile, for the costs above. The rise of counted `Memory` is accepted, which replaces
the condition of record 102's stage 3 that the least `Memory` on reader input does not rise: the alternative, lists
made as early as in the dynamic form, brings back the copies that the setting removes.

`-no-opt typed-lowering` gives the parser without it, which is the form that the rules outside the setting's scope use
and the one that the parity tests compare with. It is the choice where the least count of `Memory` on deeply nested
lists matters more than time.

Measure the time in the size profile before drawing a conclusion from it.
