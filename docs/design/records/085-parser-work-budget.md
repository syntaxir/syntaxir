# 085. A Budget for the Parser's Own Work

- **Status**: Accepted
- **Author**: @ornew
- **Date**: 2026-11-30

## Summary

The generated Go `Parse` takes 6.3–7.3 times as long as the handwritten baseline on left-recursive arithmetic,
3.1–3.5 times on the same language as an Operators Rule, and 3.7–4.0 times on CSV. The target is 2.0. The time
splits into two parts:

- **The tree.** Building the result: nodes, fields and their allocation and collection.
- **The parser's own work.** Calls, memo, growths, expectations and scans.

Record 084 takes up the first part. Record 083 removes part of the second. This record measures the split, sets a
budget for each part, and names the work on the parser's own code that each workload needs to fit it:

- **Left recursion:** rule calls charged in bulk where their events are fixed (record 086), and leaf rules inlined.
  A call protocol printed for each rule was prototyped and gained nothing measurable.
- **Operators Rule:** the operator selection of the longest match, and its expectations; and, beyond this record,
  the operator matches that the enclosing levels repeat and the terminals that they build again ([record
  087](087-operator-terminals-and-selection.md)).
- **CSV:** the preparation of the input, and the scans of the fields.

Every mechanism keeps the [compute units](../../../spec/runtime/parsing.md#compute-units) of the plain evaluation, by
the equivalence of record 083.

## Measurements

### The Split Between the Tree and the Parser

A generated parser also prints `Recognize`. It makes the same calls with the same units, through value-free twins of
the rules, and builds no tree. The time of `Recognize` is therefore the parser's own work. The difference from `Parse`
is the cost of the tree.

On left recursion, `Recognize` is not purely the parser's own work. The rules of left-recursion cycles have no
value-free twin, so it still builds some values: 0.25 MB per parse, against 10.06 MB for `Parse`. Its time therefore
slightly overstates the parser's own work, and the tree's share is at least what the table shows.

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

For the Operators Rule and CSV, the cuts needed are 1.4–1.7 and 1.3–2 times, that is 29–41% and 23–50% of the
parser's work. The levers below give about 22–38% and 30–45% (Expected Results), so they meet the target together
with record 084 only toward their favorable ends. Left recursion needs the parser's own work cut 4–7 times. At 496,400
calls, that is 3–5 ns per call. No tuning of a general call protocol reaches that, so most of the calls must stop
running as calls.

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

The proof obligation is the one of record 083. Bulk charging removes calls, not checks. The [checks of the
counter](../../../spec/runtime/parsing.md#checks-and-interruptions) stay where the plain evaluation of the fragment
makes them:

- at each step of a growth;
- at the entry of each call of a rule on a cycle that the fragment replaces;
- at each back-edge of a loop, and after each chunk of a scan.

Before each check, the fragment adds the units of the events up to that point. Between two checks, the units stay
within the bound K of the specification. The limit decision is therefore the plain evaluation's at every point
inside a run. The tests set limits that fall inside a run.

Expected effect on left recursion: 15–25 of the 25 calls per term stop running as calls. This is unsupported until
Mechanism C of record 083 is measured; record 086 states what has to be measured. This is the only lever
in this record that reaches the 4–7 times cut. Record 086 designs it, because the pattern analysis, the
memo emulation and the fallback are each large. Its design, the specification text and the proof obligations,
proceeds in parallel with record 083. Its sizing waits for the measurement of Mechanism C, and it is implemented
after that measurement.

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
and the indirect call of the rule's body, gives about 10–20% of the parser's work. On left recursion, record 083 has
already moved some calls off `Call`: about 64% of the calls still go through it, so the share left is about 10%, plus
the indirect call of the body.

**Prototype result.** A hand-edited prototype printed the call sequence of each rule of the generated left-recursive
calculator parser. It gave the same results as the plain evaluation. A timing window on 2026-12-01 measured it
against its base, 20 rounds with an A/A control within 1.2%: no row was faster beyond noise, generated `Recognize` on
left recursion was 2.6% slower, and generated `Parse` with a tree on CSV 2.4% slower. Its gate was a clear gain on
the closure engine or on untyped generated Go with no typed regression, and it failed, so printed calls are not
implemented. The code is kept as the tag
[`attempt/go-parse-printed-calls`](https://github.com/syntaxir/syntaxir/tree/attempt/go-parse-printed-calls).

The estimate for CSV did not hold for another reason: the untyped CSV `Parse` makes one generic call, of `record`,
5,000 times per parse, and its `Recognize` already prints its calls. The 16% share of `Call` and `invoke` was measured
on left recursion, and CSV has almost no generic calls to remove.

### Inlined Leaf Rules

A rule that is not memoized, calls no rule and has no captures can be printed into its callers, with its call charged
and its nesting counted as record 076 requires of inlining. `number` qualifies (26,642 calls). `ws` is already a
direct function, so inlining it saves only the function call. Expected effect: a few percent of the parser's work.

### Operator Selection of the Operators Rule

On the Operators Rule, `Recognize` spends 58% of its samples in the longest match of operators, including 23% in its
own code. It also spends about 9% recording expectations, and about 8% resetting the position after failed candidates.
The longest match tries each operator that can follow, and keeps the longest that matches. A table that decides the
operator candidates from the next characters selects the longest in one pass, without resetting between candidates.
It still counts the units of each candidate that the plain evaluation tries, and records their expectations.
Recording only where it can change the reported expectations, as the specification allows before the farthest
failure, also cuts the expectation work.

Expected effect: 20–35% of the parser's work on the Operators Rule.

### Input Preparation and Field Scans of CSV

On CSV, `Recognize` spends about 28% of its samples preparing the input: decoding code points and counting them, in two
passes. A single pass, or a fast path for input that is all ASCII, removes most of it. The scans of fields take most of
the rest, one character and one check at a time. A scan with a fast path for ASCII classes, which counts its units in
chunks as scans already may, cuts it further.

Expected effect: 30–45% of the parser's work on CSV.

## Expected Results

These are estimates. Each mechanism is measured in a timing window when it lands.

| Workload | Parser now | Record 083 | Printed calls | Leaf inlining | Workload lever | Parser after |
|:--|--:|--:|--:|--:|--:|--:|
| Left recursion | 10.2 ms | −5–9% (measured) | none (measured) | −2–5% | bulk charges −50–70% (unsupported) | 2.6–4.8 ms |
| Operators Rule | 5.0 ms | — | none (not implemented) | −2–5% | operator selection −20–35% | 3.1–3.9 ms |
| CSV | 1.39 ms | — | none (measured) | — | input and scans −30–45% | 0.8–1.0 ms |

Record 083 estimated 5–15% of the parse, all of it in the parser's own work. Its Mechanisms A and C, measured in the
timing window of 2026-12-01, make `Recognize` on left recursion 5–9% faster, and its Mechanism B gained nothing.
Printed calls gained nothing measurable on left recursion and CSV (A Call Protocol Printed for Each Rule), and the
Operators Rule, which the prototype did not cover, is counted without them. The bulk-charge figure is unsupported
until record 086 sizes it against the measured Mechanism C.

The tree shares measured here are 35% of `Parse` on left recursion, 34% on the Operators Rule and 56% on CSV. Record
084's projections are to use these shares. With record 084's estimate for the tree:

- **Left recursion:** about 4.3–7.6 ms, or 2.0–3.5 times `go/parser`. 2.0 is reached only at the favorable end of
  the bulk charges and of record 084. Record 086 sets the bulk charges' own budget to reach it.
- **Operators Rule:** about 3.9–5.2 ms, or 1.8–2.4 times. Reaching 2.0 also needs the parse to stop building
  operator terminals that it drops: 16,246 of its string nodes are built and dropped. They are not candidates that
  the longest match discards. Each is the operator after the end of a right operand, which the inner level matches
  and refuses by its binding level, and which the enclosing level matches again and applies. Record 084 keeps dropped
  nodes out of its scope, so [record 087](087-operator-terminals-and-selection.md) takes them up, with the repeated
  matches that cause them. It is in this year's plan.
- **CSV:** about 1.3–1.9 ms, or 1.6–2.3 times `encoding/csv`. It reaches 2.0 only if record 084 brings the tree
  under about 0.6–0.8 ms.

## Decisions

These decisions were made on 2026-11-30. This section records the options considered and the reasons for the
choices made.

### 1. The Budget and Its Order of Work

Every Credibility target is to be reached by the end of 2026 with no cut of scope. So the bulk charges are part of
this year's plan, and left recursion keeps the target of 2.0.

- **Adopted:** the budget, and this order of work:
  1. record 083;
  2. calls printed for each rule. Its prototype failed its gate on 2026-12-01 (A Call Protocol Printed for Each
     Rule), so this step is not implemented;
  3. inlining of leaf rules;
  4. bulk charges (record 086), implemented after Mechanism C of record 083 is measured. Its design proceeds in
     parallel from now, and its sizing waits for that measurement;
  5. alongside, the workload levers: operator selection, terminals built on application and the repeated matches
     carried to the enclosing levels (record 087) for the Operators Rule, and input preparation and field scans for CSV.

  The order runs from the smallest proof obligation to the largest, and each step is measured before the next.
- **Rejected:** implementing bulk charges before Mechanism C is measured. It would size the largest proof without
  the measurement that bounds it, and change the same code as record 083 at the same time.
- **Rejected:** going straight to bulk charges on left recursion, without printed calls and leaf inlining. The
  Operators Rule and CSV still need printed calls to fit their budgets, so it saves no work, and left recursion
  loses their share.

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
