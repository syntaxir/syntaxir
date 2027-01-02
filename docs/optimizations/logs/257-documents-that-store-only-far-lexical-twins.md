# 257. Documents That Store Only Far Lexical Twins

- **Status**: Rejected
- **Date**: 2027-01-02
- **Mechanisms**: none
- **Result**: A Document retains 3% to 31% less on 15 of 16 subjects, but an edit executes up to 16% more instructions in generated Go and 31% more on the closure engine on grammars with long chains of operators or lists, and no cost selects the length from which an evaluation is stored
- **Revisit when**: Evaluating a value-less twin again costs no more than taking its entry, or a rule without a chosen length tells which entries an edit will not need

## Problem and Mechanism

A Document stores the result of every call of a transient rule
([transient rule memo policy](../../design/implementation/transient-rule-memo-policy.md)). Many of these results
belong to the value-free twins of rules that only match characters, such as blanks and keywords.
[Record 151](151-documents-without-value-less-lexical-entries.md) stored none of them, and each edit matched a long
list of blanks again. This candidate stored those that went far and no others.

A **value-less lexical twin** is the value-free twin of a transient rule that reads no variable, builds no value and
depends on the text alone. A Document stored an evaluation of one only in two cases: it matched and ended 16 position
units or more past its start, or the twin was a [threshold
rule](../../design/records/097-threshold-entries-for-leaf-rules.md) and the evaluation was long. Every call still looked
its entry up.

The number 16 was taken from the threshold entries of ordinary parses. This record asks what the number rests on here.

## Applicability

| Execution profile | Status | Reason |
|:--|:--|:--|
| Ordinary parses and streams | Not applicable | They memoize no transient rule at every call |
| Documents of the closure engine, both VMs, generated Go and TypeScript | Applied in the candidate | One test in the call protocol of the Exec IR |

## Reproduction

Go 1.27.1 on an Apple M5 Max, `GOGC=off GOMAXPROCS=1`. Instructions are those that the operating system counts for the
process. The costs of one call come from synthetic grammars: a line of 64 calls of a twin, in a Document of 128 lines,
edited 20,000 times, with a build that stores every evaluation and one that stores none. The subjects are the grammars
of the corpus and of the examples with generated text, for Go, Python and TypeScript a source file; each Document takes
1,024 edits of one digit, spread over the text. The length from which an evaluation is stored was a variable of the
build. Node Documents of generated Go and of the closure engine were measured; the VMs and TypeScript were not.

## Results

**One call**, in generated Go. An entry costs about 300 instructions to store and about 44 bytes: a cell of 24, and 20
for the slot and the index. So entries that follow each other take at most 44 / T bytes for each unit of text when T is
the length from which they are stored.

| A call that | Instructions |
|:--|--:|
| takes an entry that one of the last 16 edits visited | 750 to 820 |
| takes an entry last visited 128 edits ago | 2,270 |
| evaluates a repetition of one class again, n units | 870 + 62 n |
| evaluates a repetition of alternatives or a comment again, n units | 1,550 + 375 n |
| evaluates a keyword again, any length | 910 |

Evaluating again costs more than taking a recent entry at every length, for every body, in generated Go and in the
engine. Only for a class, and only against an entry that lags 128 edits behind, do the two cost the same, at about 23
units. So the candidate saves memory and pays for it with time. The time that an entry saves grows with its length and
its bytes do not, so storing the longest first is the right order. Where to stop is a price of time against memory, and
no measurement sets it.

**The length.** Against the Document that stores every evaluation, generated Go; "none" stores no such evaluation:

| Subject | Measure | 8 | 16 | 32 | None |
|:--|:--|--:|--:|--:|--:|
| Minilang | Retained after the edits | -23.4% | -24.0% | -24.7% | -24.7% |
| Minilang | Instructions per edit | -6.9% | -6.6% | -6.3% | -6.3% |
| TypeScript | Retained after the edits | -6.9% | -6.9% | -6.9% | -5.1% |
| TypeScript | Instructions per edit | +2.7% | +8.1% | +8.8% | +100.1% |

On the other subjects the results at 8, 16 and 32 differ by at most 1.2 points in memory and 0.5 in instructions.

**All subjects** at 16:

| Subject | Retained, generated Go | Instructions per edit, generated Go | Instructions per edit, closure engine | Units per edit |
|:--|--:|--:|--:|--:|
| CEL | -8.4% | +15.6% | +30.8% | +62.2% |
| TypeScript | -6.9% | +8.1% | +12.5% | +13.8% |
| Outline | -6.8% | +7.5% | +17.9% | +0.4% |
| Calculator | -23.7% | +7.3% | +18.1% | +37.3% |
| XML | -20.8% | +2.3% | +2.9% | +0.2% |
| JSON | -31.4% | +2.0% | +1.9% | 0.0% |
| Calculator, left recursion | -11.5% | +0.8% | +5.2% | +15.2% |
| Settings | 0.0% | -0.1% | +0.9% | 0.0% |
| CSV | -3.4% | -0.4% | -2.9% | +0.2% |
| CUE | -7.3% | -1.0% | -0.4% | 0.0% |
| YAML | -4.9% | -1.3% | -1.2% | 0.0% |
| Go | -9.0% | -3.2% | -1.9% | +0.4% |
| Python | -4.4% | -3.7% | -2.9% | +0.5% |
| Minilang | -24.0% | -6.6% | -5.0% | +0.2% |
| Minilang, typed values | -24.0% | -7.0% | not measured | +0.2% |
| DuckDB | -15.7% | -22.0% | -16.9% | +1.4% |

The edits get slower where one evaluates a long chain again, of operators in CEL and the calculator or of a list: each
blank between two elements took an entry before and is matched now. That account follows from the units and was not
profiled by call. In the outline grammar the rise is there with a length of 0 too, so it comes from the failures, which
are no longer stored.

## Correctness and Tradeoffs

Results and errors equal those of a parse from scratch in the tests that were run, on the engine and in generated Go and
TypeScript; the full suites were not run. An entry that an edit drops and whose evaluation then is short stays until it
lags 128 edits.

## Decision and Limits

Rejected. An edit must not become slower, and it does on six of the sixteen subjects by 2% or more in generated Go. The
length is also a tuned number: 8 and 16 and 32 save the same memory, and 8 is better for TypeScript, but nothing but
these results speaks for it. A Document keeps storing every evaluation of a transient rule.

The memory of a Document is better reduced where no lookup is lost, by making each entry smaller, whatever its rule.

[Optimization Catalog](../README.md)
