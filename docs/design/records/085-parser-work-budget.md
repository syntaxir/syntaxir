# 085. A Budget for the Parser's Own Work

- **Status**: Proposed
- **Author**: @ornew
- **Date**: 2026-11-30

## Summary

The generated Go `Parse` takes 6.3–7.3 times as long as the handwritten baseline on left-recursive arithmetic,
3.1–3.5 times on the same language as an Operators Rule, and 3.7–4.0 times on CSV. The target is 2.0. The time
splits into two parts:

- **The tree.** Building the result: nodes, fields and their allocation and collection.
- **The parser's own work.** Calls, memo, growths, expectations and scans.

Record 084 takes up the first part. Record 083 removes part of the second. This record measures the split, sets a
budget for each part that reaches 2.0, and plans the work on the parser's own code that the budget still needs.
That work is: rule calls charged in bulk where their events are fixed, a call protocol printed for each rule, and
leaf rules inlined. Every mechanism keeps the [compute units](../../../spec/runtime/parsing.md#compute-units) of the
plain evaluation, by the equivalence of record 083.

## Measurements

### The Split Between the Tree and the Parser

A generated parser also prints `Recognize`. It makes the same calls with the same units, through value-free twins of
the rules, and builds no tree. The time of `Recognize` is therefore the parser's own work. The difference from `Parse`
is the cost of the tree.

The table gives the medians of three interleaved runs of 60 parses each. The machine was loaded (load average about
35), so the times are indicative. The bytes and allocations per parse are deterministic.

| Workload | `Parse` | `Recognize` | Tree | Baseline | `Recognize` ÷ baseline |
|:--|--:|--:|--:|--:|--:|
| Left recursion (20,000 terms) | 15.75 ms | 10.20 ms | 5.5 ms (35%) | `go/parser` 2.17 ms | 4.7 |
| Operators Rule (same input) | 7.60 ms | 5.00 ms | 2.6 ms (34%) | `go/parser` 2.17 ms | 2.3 |
| CSV (5,000 records) | 3.18 ms | 1.39 ms | 1.8 ms (56%) | `encoding/csv` 0.80 ms | 1.7 |

| Workload | `Parse` bytes, allocations | `Recognize` bytes, allocations | Baseline bytes, allocations |
|:--|--:|--:|--:|
| Left recursion | 10.06 MB, 584 | 0.25 MB, 14 | 2.41 MB, 68,886 |
| Operators Rule | 11.07 MB, 575 | 0.02 MB, 2 | 2.41 MB, 68,886 |
| CSV | 5.58 MB, 258 | 0.03 MB, 2 | 1.20 MB, 10,033 |

On left recursion, two thirds of the time is the parser's own work. Even if the tree cost nothing, `Recognize` alone
is 4.7 times `go/parser`. On CSV, the tree dominates.

### The Parser's Own Work on Left Recursion

The parse makes 496,400 rule calls (profile counts, the same on every backend). That is about 20 ns per call in
`Recognize`. A CPU profile of `Recognize` is flat:

- the generic `Call` and `invoke`, about 16% of the samples in their own code;
- growth, memo and context bookkeeping;
- expectations;
- the generated bodies.

No single function dominates. The cost is the protocol of each call times the number of calls.

The calls by rule are listed in record 083. The most called rules are `ws` with 130,347 calls, `term` with 62,679 and
`primary` with 53,284.

Two candidates that seemed likely turn out to be small:

- **`ws` is already a direct function.** The generated parser prints the call of `ws` as a call of its own function,
  with the unit counted inline, not through `Call`. It takes about 2% of the samples of `Parse`.
- **Growth steps keep what they build.** The tree holds 64,876 nodes, and the parse builds about as many. Each step's
  value becomes the left operand of the next, so steps discard no intermediate values.

## Budget

The target is 2.0 times the baseline of the same run. The table shows what each part may take.

| Workload | Target | Tree now → after record 084 | Parser now | Parser budget | Parser cut needed |
|:--|--:|--:|--:|--:|--:|
| Left recursion | 4.34 ms | 5.5 → 1.7–2.8 ms | 10.2 ms | 1.5–2.6 ms | 4–7 times |
| Operators Rule | 4.34 ms | 2.6 → 0.8–1.3 ms | 5.0 ms | 3.0–3.5 ms | 1.4–1.7 times |
| CSV | 1.60 ms | 1.8 → 0.5–0.9 ms | 1.39 ms | 0.7–1.1 ms | 1.3–2 times |

The tree after record 084 assumes its estimate of 50–70% fewer bytes, and that the time of the tree scales with its
bytes. The prototypes of record 084 measure the bytes. A timing window measures the time.

For the Operators Rule and CSV, a cut of the parser's work by a third to a half meets the target together with record
084. Left recursion needs the parser's own work cut 4–7 times. At 496,400 calls, that is 3–5 ns per call. No tuning
of a general call protocol reaches that, so most of the calls must stop running as calls.

## Design

Each mechanism keeps the units, the nesting, the memo state, the expectations and the errors of the plain
evaluation, by the common rule of record 083. Each is a setting of record 080.

### Bulk Charges for Fixed Event Sequences

A fragment of the evaluation whose events are fixed by a few facts known at run time can be run as direct code that
charges those events in one step. One example is a growth step of `expr` in which `add` fails at its operator. Another
is a skip of record 083. The facts are positions, the characters at them, and the outcomes of memo lookups.

The extreme form is a **precedence loop** for direct left recursion. The growth of `expr` and `term` over a run of
operands follows a fixed pattern of calls, answers and steps per operator, determined by the operator characters and
the memo state. A loop that parses operand, operator, operand can charge, for each operator, exactly the units that the
calls of the growth would count. It can also store exactly the memo entries and growing results that they would store,
in the same order. Mechanism C of record 083 is the first stage: it dispatches those calls directly. The bulk form
removes the calls themselves where the pattern is fixed, and falls back to them where it is not.

Conditions, beyond those of record 083's Mechanism C:

- the operand rule's result is in the memo, or its call is itself a direct one;
- the fragment's expectations are the fixed set that the pattern records at known positions;
- no lookahead of the fragment reads a growing result.

The proof obligation is the one of record 083. The bulk charge must equal the sum of the events in the same order
wherever a check of the counter can observe the difference. The [checks of the
counter](../../../spec/runtime/parsing.md#checks-and-interruptions) make the decision independent of where the checks
sit, so a sum checked once after the fragment is enough.

Expected effect on left recursion: 15–25 of the 25 calls per term stop running as calls. This is the only lever
in this record that reaches the 4–7 times cut. It needs a record of its own once Mechanism C is measured: the pattern
analysis, the memo emulation and the fallback are each large.

### A Call Protocol Printed for Each Rule

The generic `Call` tests, on every call, facts that are constants of the rule:

- whether the rule is memoized;
- whether it is a leader;
- whether it has a scope, recursion or a cycle;
- whether it may insert.

The generated parser prints the body of each rule but calls most rules through `Call`. Printing the call sequence for
each rule removes those tests and lets the Go compiler inline the leaf paths. That covers the unmemoized call, the memo
hit path and the growth entry. The tests that depend on the parse stay at run time: Document, observation and
insertion.

Expected effect: the own code of `Call` and `invoke` is about 16% of the samples of `Recognize`. Removing most of it,
and the indirect call of the rule's body, gives about 10–20% of the parser's work.

### Inlined Leaf Rules

A rule that is not memoized, calls no rule and has no captures can be printed into its callers, with its call charged
and its nesting counted as record 076 requires of inlining. `number` qualifies (26,642 calls). `ws` is already a
direct function, so inlining it saves only the function call. Expected effect: a few percent of the parser's work.

## Expected Results

These are estimates. Each mechanism is measured in a timing window when it lands.

| Workload | Parser now | Record 083 | Printed calls | Leaf inlining | Bulk charges | Parser after |
|:--|--:|--:|--:|--:|--:|--:|
| Left recursion | 10.2 ms | −10–15% | −10–20% | −2–5% | −50–70% | 2.0–4.0 ms |
| Operators Rule | 5.0 ms | — | −10–20% | −2–5% | — | 3.8–4.4 ms |
| CSV | 1.39 ms | — | −10–20% | — | — | 1.1–1.25 ms |

With record 084's estimate for the tree:

- **Left recursion:** about 3.7–6.8 ms, or 1.7–3.1 times `go/parser`. 2.0 is reached only near the favorable end of
  the bulk charges and of record 084.
- **Operators Rule:** about 4.6–5.7 ms, or 2.1–2.6 times. It also needs the operator terminals of the candidates that
  the longest match discards to stop being built: about 18,000 of its nodes are built and dropped. That is proposed to
  record 084 as lazy operator terminals.
- **CSV:** about 1.6–2.15 ms, or 2.0–2.7 times. It needs the favorable end of record 084, plus cheaper scans of the
  fields.

## Decisions for the Owner

1. **Approve the budget and its order of work:**
   1. record 083;
   2. calls printed for each rule;
   3. inlining of leaf rules;
   4. bulk charges, with a record of their own after Mechanism C is measured.
   - *Recommendation:* approve. The order runs from the smallest proof obligation to the largest.
2. **Left recursion's target.** Under exact units, left recursion reaches 2.0 only if bulk charges remove most of its
   calls. The alternatives:
   - **(a)** Keep 2.0 and do the bulk charges in this year's plan. *Recommended.* It is the only route to 2.0 that
     keeps units exact, and the gap is quantified.
   - **(b)** Keep 2.0 for the Operators Rule and CSV, and track left recursion against it without a date.

## Alternatives Considered

- **Tuning the generic call protocol alone.** It is bounded by the share of `Call` and `invoke`, about 16% of the
  parser's work on left recursion. That is far from the cut needed.
- **Compiling direct left recursion to a repetition.** It changes the evaluations, the memo entries and the units.
  Record 083 rejects it for that reason. Bulk charges keep its speed where the pattern is fixed, and keep the units.
- **Inlining `ws`.** It is already a direct function.
- **Avoiding intermediate values of growth steps.** The steps discard none on left recursion: the parse builds about
  the 64,876 nodes it keeps.

## Testing

The differential harness of record 083 covers every mechanism here. It checks:

- units, limit decisions at a range of limits, the nesting boundary, expectations, memo state and values against the
  plain evaluation;
- mutants of each charge.

Calls, units, bytes and allocations per parse are checked by the deterministic metrics. `Recognize` and `Parse` times
are taken in timing windows. Their difference is the cost of the tree.

## Limitations and Open Questions

- The split between the tree and the parser comes from one loaded machine. The ratios between `Parse` and `Recognize`
  of the same run are more stable than the absolute times, but a timing window must confirm them.
- `Recognize` runs value-free twins, which skip frames and captures as well as the tree. So the cost of the tree
  includes the frames and captures of the rules that build values.
- The tree's time after record 084 is an estimate from its byte estimates.
