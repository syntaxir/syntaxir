# Performance

This document defines benchmark workloads and methods and analyzes the latest
full-suite results. The [optimization catalog](optimizations/README.md)
describes mechanisms and their evidence; commits provide chronology. Its
mechanism pages and backend table describe current applicability; numbered
records preserve scoped historical evidence. Same-source reference controls
are added incrementally under
[design 024](design/records/024-optimization-mechanism-controls.md).
Update the catalog in the same commit as an optimization. Correctness-only fixes do not belong in the catalog; record measured performance impact in their commit messages.

Keep a summary with the baseline commit, candidate change, workload, environment, sample method,
results, tradeoffs and reproduction command. Focused raw output is local working data and is not
committed by default; source commits and benchmark code allow reruns. Keep raw output in Git only
when it has exceptional long-term value that a summary and rerun cannot preserve. The full-suite results are kept
with their raw files in the repository [syntaxir/bench](https://github.com/syntaxir/bench), which publishes them as
releases.

The measured results of the benchmarks are in [benchmarks.md](benchmarks.md), the results of the release that this
version pins; this document describes the benchmarks, analyzes the results, and records how they came about. The
benchmarks added since that run, of short inputs, of the first parse of a process, of Document edit latency at
100,000 lines and of a walk of a result, have no results there yet: the next timed run adds them.

- [Where SyntaxIR stands](#where-syntaxir-stands): an analysis of the latest results
- [How to measure](#how-to-measure): the benchmarks, their workloads and method, and tools for measuring a change
- [Deterministic metrics](#deterministic-metrics): the counts and sizes that every landing must not make worse
- [Optimization catalog](optimizations/README.md): mechanisms, applicability,
  numbered evidence records and experiments

## Where SyntaxIR Stands

This analysis describes the full-suite snapshot in [benchmarks.md](benchmarks.md), measured on <!-- fig:run-date -->2026-12-09<!-- /fig --> at commit `<!-- fig:run-commit -->e76eb420<!-- /fig -->` (Go 1.27.1, Apple M3 Max, darwin/arm64, 16 cores, `GOMAXPROCS=16`). It contains 253 benchmark cases, three samples per case, and the Go benchmarks took 892.334 seconds; the generated TypeScript timings were captured in the same run. The parser sizes come from commit `14d8dbee7`: they do not depend on the machine or the run, and were collected when the deterministic metrics first could. This is one revision's snapshot, not a before-and-after comparison; ratios below compare operations within this run and do not attribute changes to a particular mechanism.
Budget-control behavior and its generated-Go cost are described in
[design 033](design/records/033-cancellable-parses-and-budgets.md) and
[optimization record 096](optimizations/logs/096-specialize-generated-go-method-helpers.md).
The snapshot measures active controls on JSON and XML (`BudgetControlModes`, `ControlledParse`); its ordinary parsing
benchmarks ran with the controls inactive, because parses had no default compute limit until after that commit. Today
`BenchmarkParse` runs with the default finite compute limit, and the inactive control is the `plain` configuration of
`BenchmarkLogicalUnits`, whose parsers are generated with `-no-limits`. Relative to the inactive mode on the three interpreters in both position
units, a cancelable context takes 1.45–1.68× the time, finite compute limits 1.54–1.79× and both together 1.54–1.79×, with
the same allocation counts. Generated Go with finite compute limits takes 1.30–1.47× its ordinary `Parse` time and
1.47–1.61× its ordinary (CodePoints) `ParseValue` time. Neither this snapshot nor these records imply deployed behavior.

**Backends.** Across all eight parsing workloads, generated Go Node parsing takes 0.44–0.61× closure time in CodePoints and 0.50–0.66× in Bytes. Recursive VM parsing takes 1.14–1.32× closure time in CodePoints and 1.13–1.35× in Bytes. Iterative VM parsing takes 1.33–1.76× closure time in CodePoints and 1.35–1.76× in Bytes. The slowest relative case is iterative Operators Rule arithmetic at 1.76× closure in both units. Closure remains the default (see the [Choosing a Backend](guide/backends.md)); the VMs serve loaded compiled grammars (a `.sxirc` file holds one bytecode module of one mode and loads on the bytecode backends only) and, iteratively, deep nesting.

**Typed values.** `ParseValue` directly constructs values for JSON, CSV, XML, both calculator grammars and Outline. For those six direct workloads, it takes 0.69–0.98× generated CodePoints `Parse` time and allocates 0.27–0.41× its bytes. Minilang and Recovery use converted output: `ParseValue` takes 0.95× generated `Parse` time on both and allocates 0.28× and 0.30× its bytes, respectively. On JSON and XML, direct `ParseValue` takes 1.11× and 1.33× standard-library time, with 1.18× and 1.25× its allocated bytes. These operations return different structures and should not be treated as equivalent outputs. CSV constructs typed `File`, `Record` and `Field` values directly.

Generated typed-output liveness cleanup is not implemented. Its scope and measurement gates are in [design 034](design/records/034-typed-output-liveness.md); [record 094](optimizations/logs/094-generated-typed-output-liveness.md) holds the measured candidate.
A separate generated-Go typed-allocation bootstrap and its focused measurements are recorded in [optimization record 098](optimizations/logs/098-bootstrap-generated-typed-output-allocations.md); they are not part of this full-suite snapshot.

**Recognition.** Across all eight workloads in CodePoints, closure recognition takes 0.62–0.80× closure Node-parse time, while generated recognition takes 0.43–0.70× generated Node-parse time. Simple grammars can recognize with zero allocations; predicates that read values (XML tag names, Outline indentation), left-recursion growth and recovery still require values or state. Typed `ParseValue` takes 1.54× generated `Recognize` time on JSON and 1.56× on XML because it returns typed values.

**The standard library.** Where a comparable parser exists, standard-library parsing takes 1.62–6.76× less time than generated `Parse`: JSON, CSV, XML, and the two calculator workloads. The gap is widest for left-recursive arithmetic; the parsers produce different outputs. `json.Valid`, a hand-written state machine, takes 8.05× less time than generated `Recognize` in this snapshot.

**Generated TypeScript.** Under Node 24.13.0, generated `parse` takes 2.43–4.00× the time of generated Go `Parse` on the seven workloads that the TypeScript benchmark covers (Recovery is not measured). `parseValue` takes 1.12–1.43× `parse` time and `recognize` 0.31–0.72×. These are single-process means on the same inputs, not a comparison of equivalent outputs.

**Generated size.** A generated Go `parser.go` ranges from 25.3 KB (CSV) to 1.59 MB (DuckDB), and a binary that calls the parser's `ParseValue` from 2.15 to 6.45 MB, most of which is the SyntaxIR runtime and the standard library. The TypeScript `parser.ts` ranges from 32.0 KB to 3.32 MB, which is 6.57–257 KB gzipped with `gzip -9`, plus a runtime of 146 KB (36.9 KB gzipped) that every parser shares.

**Position unit.** On the ready-made DuckDB and Python grammars (generated Go, typed `ParseValue`), the Bytes unit takes 1.03–1.08× the CodePoints time and allocates the same bytes per warm parse, so it does not pay for the saved decoding. Decoding the input to code points happens once per parse into reused buffers, whereas Bytes decodes each character while matching. In a fresh process, a CodePoints parse allocates about 8 bytes per input character more than Bytes (a `[]rune` and a 4-byte offset table: 2.1 MB for the 263 KB DuckDB script, 1.8 MB for the 227 KB `_pydecimal.py`), which is 1.5–2.5 MB or 1.5–4% of the process's peak resident set size; allocation of the tree dominates (about 500 bytes per input byte). The generated source is identical for both units, so the sizes of `parser.go` and of binaries do not depend on the unit. On the closure engine (CSV, 50,000 records, 2.9 MB), Bytes parses 4% faster and streams 15% faster with 9% fewer bytes, and a one-character `Document` edit with its re-parse takes 6% longer (1.06×). Error positions and spans become byte offsets under Bytes. These figures support no change of the default: it stays CodePoints, which reports character positions and costs a few percent of memory. The measurement is below.

**Grammar style.** The calculator workload takes 2.30× as long with left recursion as with Operators Rule parsing on closure (1.98× generated, 1.62× typed). The generated Recovery workload takes about the same time as Minilang, but skips broken statements and therefore performs different matching work.

**VM Parse Timing Recheck (2026-10-14).** Five alternating 1-second samples on Go 1.27.1 (Apple M3 Max, darwin/arm64, `GOMAXPROCS=16`, `GOGC=100`, `GOMEMLIMIT=off`) compared the historical grammar revisions `8177b32` and `4d1dbff`. They are sibling commits with the same parent, so this ratio is not a chronological before/after. All eight VM medians were below parity, but paired ranges span 0.959–1.027; the earlier short-run slowdown was not reproduced. Allocation counts changed by at most one, with no broad memory change.

| Input | VM | Unit | `8177b32 / 296a2c1` median (paired range) |
|:--|:--|:--|--:|
| JSON | Bytecode | Bytes | 0.980 (0.975–1.014) |
| JSON | Bytecode | CodePoints | 0.976 (0.964–1.011) |
| JSON | Iterative | Bytes | 0.982 (0.959–1.027) |
| JSON | Iterative | CodePoints | 0.989 (0.981–0.991) |
| Operators Rule arithmetic | Bytecode | Bytes | 0.979 (0.973–0.989) |
| Operators Rule arithmetic | Bytecode | CodePoints | 0.982 (0.972–0.986) |
| Operators Rule arithmetic | Iterative | Bytes | 0.990 (0.987–1.005) |
| Operators Rule arithmetic | Iterative | CodePoints | 0.988 (0.961–0.992) |

The run covered four parser backends—closure, recursive VM, iterative VM and generated Go—two grammars and both position units (240 serialized rows). JSON inputs were 262,220 bytes / 255,295 runes (SHA-256 `1f66b46fe4b8009e7932f4f309d073835969cb34002c95a5ab29225254f00ddb`); Operators Rule arithmetic was 133,457 bytes/runes (SHA-256 `cb5fe1452f3f605804e5b32e9f20e9a266aafd9472c6c25053b52bcd8a62f0be`). Closure and generated-Go controls were included; historical runtime sources and the generated-Go controls matched across the sibling revisions. The JSON source differed by two redundant groups; source parsing and compilation were outside the timed loop, but the compiled grammar may still affect parsing, so the comparison does not isolate a runtime cause. On the eight VM profiles, current main `0317a06` medians versus `4d1dbff` ranged 0.998–1.027; this cumulative comparison does not isolate a later change. No runtime change or default-policy conclusion follows from this verification.

**Incremental parsing.** In this snapshot, a one-character edit and reparse of the 300-function Minilang document takes 116–133 µs across the three backends, compared with 15.6–24.5 ms for a fresh full parse. For the 50,000-record CSV document, edit and reparse take 1.76–1.80 ms and allocate 487–504 KB/op.

**Generated XML capture scratch.** An earlier focused comparison found slower
generated XML parsing and recognition despite lower allocated bytes. At main
commit `2ef247b`, five alternating 500 ms rounds against the original parent
measured 0.941–0.948× median time across Parse and Recognize, with lower
allocations and matching input and Node output. A same-source disabled control
also favored scratch in the medians. Intervening changes prevent attribution
of the parent comparison to scratch. [Record 092](optimizations/logs/092-reuse-generated-node-capture-scratch.md)
preserves the earlier result, the paired ranges, and the measurement limits.

**Streaming.** In this run, reading and discarding 50,000 CSV records plus the header takes 78.5–99.0 ms and 22–28 MB/s. Cumulative allocation is 94.8–106 MB/op, or about 44–49 bytes per input byte. The SyntaxIR streaming backends allocate about 0.16–0.21 objects per data record. Batch closure parsing of 5,000 records (211 KB) uses about 28 bytes per input byte and 0.06 allocations per record. These are cumulative allocation figures, not retained-heap measurements. The focused stream-storage measurements are described in [record 089](optimizations/logs/089-isolate-stream-prefixes-and-batch-scratch-cleanup.md). The full snapshot does not isolate the effect of any individual change.

**Preparation.** A compiled grammar holds the module of one mode. Loading a `.sxirc` file in this snapshot takes 0.15× (JSON) and 0.07× (Minilang) of source-compilation time in parse mode, 0.09× and 0.05× in recognize mode, and 0.16× and 0.08× in document mode. Loading runs on the bytecode backend and includes backend setup by one parse that the mode serves, with empty input. Focused allocation and timing measurements for attribute normalization are recorded in [optimization 095](optimizations/logs/095-attribute-copy-on-change.md); this full snapshot does not attribute preparation results to that mechanism.

## How to Measure

The benchmarks are in `bench/`; see [the benchmark workloads](#benchmark-workloads) for what they measure. Timed results
come from one command, `go run ./cmd/timed` of [syntaxir/bench](https://github.com/syntaxir/bench), which measures a
SyntaxIR checkout through its public surface (the `sxir` command, `go test` of `bench` and the public packages): it
runs the Go benchmarks (`go`), the generation and run-time compile benchmarks (`gen`), the generated TypeScript parsers
under Node (`ts`), the ten language grammars of its `cmd/profilematrix` with their peak RSS, GC share and compile time
(`matrix`) and the cross-tool wedge (`wedge`), records the sizes of the generated parsers (`size`), saves the raw
results of a capture in a directory of its own. The performance board is built from a capture and published as a
board version, with the figures that the guides quote computed from the board; `site/benchmarks.json` pins one
version, and `go run ./cmd/board pin` moves the pin, the copy of the figures in `site/figures.json` and the quoted
figures in one change, after it checks that the version gives every figure that a document quotes.

### Timed Measurement Method

Every timed result follows this method; `go run ./cmd/timed` of syntaxir/bench applies it. The timing figures of
the pinned results, and the figures quoted from them, predate it: they are the median of three runs of 2026-10-29, as
the run section of [the results](benchmarks.md) states, and stand until a timed run in a declared measurement window
on the reference machine replaces them.

- **Arms.** Each measurement runs in two arms, `head` (the checkout) and `control` (a byte-identical copy of head's
  binaries or generated parsers), and with `-base REV` in a third, `base`, built from that revision in a temporary
  worktree. The differences between head and control are the noise of the machine: the A/A spread.
- **Interleaved, rotated rounds.** A round runs every unit (a top-level benchmark, a TypeScript workload and entry
  point, a grammar) once in every arm, each run a fresh process, with the order of the arms rotated by round and unit, so
  that drift of the machine falls on every arm alike. `-rounds` sets the rounds: 10 by default, at least 20 for a
  landing claim.
- **Rounds of the board.** The board's parts (Go, generation, TypeScript and wedge) run with `-continuation`, which
  decides the rounds of every value instead of a fixed `-rounds`: at least 6 interleaved rounds, with the control arm
  kept, and more, up to 20, while the 95% interval of the value's median is wider than 1% of the median, its A/A ratio
  is more than 1.5% from 1, or its interval overlaps that of a ranked neighbour that the A/A rule does not already tie.
  Each value states the rounds it took, and the provenance records the rule.
- **Statistics.** A row reports the median of its runs and the distribution-free 95% confidence interval of the median
  (order statistics, as benchstat computes it). A/B rows report the ratio head/base, the 95% interval of the ratio
  (the shift of log times that inverts the Mann-Whitney test) and the Mann-Whitney p-value. The results are in the
  format of `go test -bench`, with `arm:` and `round:` configuration lines, so `benchstat -col arm` reads them as well.
- **Rejection.** A part whose geomean A/A ratio (control/head over its rows with the control; for the board's hostile
  part, over its parse times, each cancellation latency judged alone by its own ratio) is more than 1.5% from 1 is
  rejected: its results are saved as a `.rejected` file, the saved results and the documents stay as they are, and
  the command fails. A row whose own A/A ratio is more than 1.5% from 1 is noisy and is never cited.
- **Claims.** An A/B claim on a row needs the row not noisy, an interval of the ratio that does not hold 1, and an
  effect larger than the row's own A/A spread. `results-compare.txt` prints the verdict of every row: faster or slower
  by the effect, `no difference`, `within A/A spread`, `too few rounds`, `noisy: no claim` or
  `not in base: no claim` (a benchmark newer than base, measured in head and control only and judged by its A/A
  ratio). Rerun noisy rows in a quieter window with `-bench`, which selects the rows of the Go and TypeScript parts
  as `go test -bench` selects benchmarks (the TypeScript rows are named `TS/MODE/WORKLOAD`), and with `-grammars`,
  which selects the grammars of the matrix part. A narrowed part saves its results, with their own header and
  analysis, as `results-rerun.txt`, `results-ts-rerun.txt` or `results-matrix-rerun.txt` instead of the part's
  file, and leaves the document as it is.
- **Percentiles.** Benchmarks that report the distribution of their operations (`p50-ns/op`, `p99-ns/op`) get a table
  per percentile next to the mean's, with the same statistics and verdicts over the rounds. A percentile judges its
  rows only: the rejection of a part rests on the means, since a tail is noisier than a mean by nature.
- **Edit percentiles that are cited.** The `edit` part times the Document edits of the generated parsers edit by edit
  (`BenchmarkDocumentEditSamples`). Every process replays the same first 4,096 edits of the trace (2,048 for typed
  length-changing edits) after 256 edits of warm-up, and `-rounds` (10) sets the processes of each arm. Before the timed
  edits, a process of round r of n allocates and drops (r − ½)/n of the bytes between two collections, the same in head and
  control, so that the collections of the processes fall on different edits. A row's p50 and p99
  are over the samples of all processes, with 95% intervals from a bootstrap that resamples whole processes, and collections
  are in them. A target is judged by the share of edits that take longer than it (at most 1% meets it): **met** or
  **missed** only if the interval of the share lies on that side of 1% in head and in control, otherwise undecided. A p99 in
  time is cited only if control's is within 5% of head's and head's interval lies within 5% of it on each side. The part is
  rejected if the geomean of the rows' A/A ratios of the p50 is more than 1.5% from 1. Beside these it reports the share of
  edits during which a collection ended, the p99 of the others, and the p99 over edits of each edit's median across processes,
  which leaves only what the parser repeats. The claim is for that trace at the run's GC settings; it does not cover idle time
  between keystrokes.
- **GC settings.** The benchmarks run at the user defaults, `GOGC=100` without a memory limit, unless `GOGC` or
  `GOMEMLIMIT` is set in the environment. The tests of package `bench` raise the collection target to 400 with a 4 GiB
  soft limit, because the collector takes about half of their processor time; a run that selects benchmarks does not.
- **Provenance.** The header of every results file records the commit and whether it had uncommitted changes, the Go
  version, `GOMAXPROCS`, the effective `GOGC` and `GOMEMLIMIT`, `GOEXPERIMENT`, the operating system, the CPU, the power
  source and low power mode, the thermal state, the benchtime, the rounds, the arms, the SHA-256 of each arm's binaries
  and of the generated parsers, the lock and window held, the load before and after, the power readings before and
  after with the power check, and the A/A judgment.
- **CPU budget.** Timed runs, like every job of the scripts, stay within the machine's CPU budget, `SXIR_CPU_BUDGET`
  (default the number of CPUs less 4), so that they never take the machine to 100%: the exclusive lock runs them with
  `-p 1` and `GOMAXPROCS` at the budget, 14 on the 18-core M5 Max, so Go benchmark names end in `-14`, and at
  `nice -n 10`. Benchmarks and probes that set `GOMAXPROCS=1` themselves are unchanged. Results timed before the budget
  ran with every core, and compare only with each other.
- **Exclusive window.** Timed runs are made only on the reference machine (Apple M5 Max) in a declared measurement
  window with the run queue paused. `.agents/scripts/benchwindow.sh open <reason>` opens it: no job but a timed one
  starts, and the ones running finish. The capture then runs as an exclusive job of the queue, which starts once
  nothing else runs. The report refuses to measure time outside the lock and an open
  window; `-force` measures anyway for a local experiment, and its headers mark the results as unlocked, not to be
  cited. Close the window with `benchwindow.sh close`; a window past its end stops counting by itself.
- **Mains power.** A timed run is valid only on AC power with at least 50% charge for the whole run: on battery the
  system may lower performance, and charging a low battery adds heat. The exclusive lock refuses to start a job
  otherwise, holds the machine for five minutes in which the power must hold before the job starts, reads the power
  every 30 seconds while it runs and stops the job at the first reading on battery or under the floor; the harness
  checks it again before and after each part. A part with a failed reading, or measured with `-force`, is marked invalid in its header, and the bench
  repository does not release it.

```bash
# In a checkout of syntaxir/bench, with this repository at ../syntaxir:
# the full capture in a measurement window, into the capture directory capture/
../syntaxir/.agents/scripts/benchwindow.sh open -m 180 "full benchmark capture"
../syntaxir/.agents/scripts/benchlock.sh report go run ./cmd/timed -main ../syntaxir -dir capture -rounds 20
../syntaxir/.agents/scripts/benchwindow.sh close

# A change against its base, Go benchmarks only; the verdicts are in ab/results-compare.txt
../syntaxir/.agents/scripts/benchlock.sh ab go run ./cmd/timed -main ../syntaxir -dir ab -parts go -base origin/main -rounds 20

# Only the sizes and the allocation counts, which measure no time and need no window
go run ./cmd/timed -main ../syntaxir -dir capture -parts size,alloc

# In this repository: a single workload, with CPU and allocation profiles
go test ./bench -run '^$' -bench 'BenchmarkParse/JSON/closure/codepoints' -benchtime 20x \
    -cpuprofile cpu.out -memprofile mem.out -o bench.test
go tool pprof -top -nodecount 30 bench.test cpu.out
go tool pprof -sample_index=alloc_space -top -nodecount 30 bench.test mem.out
```

To compare optimization settings on the generated parsers of the ten language grammars and of two CSV use cases, `cmd/profilematrix` of syntaxir/bench generates each grammar once per
variant (`NAME=ARGS`, the options of `sxir gen` added to those of `testdata/grammars/generate.txt`), builds the parsers and measures them in fresh
processes in rotated order:

```bash
go run ./cmd/profilematrix -root ../syntaxir -variant speed= -variant noguards='-no-opt guards' -control -rounds 8 -ts
```

For each grammar and variant it prints the time of a pass over the inputs (the minimum over the rounds), bytes and allocations per pass, the live
heap that the results hold, the peak resident set size, the share of CPU time spent in garbage collection, the size of `parser.go`, of a stripped
program that calls `ParseValue` and (with `-ts`) of `parser.ts`, and the compile time, then the time of every round (the samples that `go run ./cmd/timed` analyzes by the
[timed measurement method](#timed-measurement-method)), then the ratios to the first variant. `-control` adds an
identical copy of the first variant, which shows the noise of the machine. Two more rows, `csv-incremental` (an edit in the middle of a
50000-record file followed by a reparse of a generated `Document`) and `csv-stream` (the whole file parsed as a stream of records), measure
the incremental and the stream use; the other rows parse the inputs of the grammar once. A variant whose generated Go parser is
byte-identical to the baseline's for a row is listed as having no effect and is neither built nor measured there. Run it under the benchmark
lock of the machine.

Saved benchmark rows used by the report must contain a positive iteration count and exactly one finite, positive
`ns/op` value plus finite, nonnegative `B/op` and `allocs/op` values. Zero allocation values are valid; a missing metric
is not treated as zero. Repeated rows for one benchmark must use the same metric set, and all benchmarks used by one
report must have the same number of samples. The sample count may be one for a complete single-run report. The
TypeScript results (`results-ts.txt` of a capture) carry only the time and throughput of each run; their samples are counted
separately from the Go results.

Notes:

- Wall-clock numbers vary by a few percent between runs on an idle machine, and by 10–20% on a busy one. Prefer `B/op`
  and `allocs/op`, which are nearly deterministic, and confirm time changes by the [timed measurement
  method](#timed-measurement-method) against the base of the change.
- Results must not change: every optimization is covered by the equivalence tests (`go test ./...`), which compare
  all backends, both position units, memoization on and off, and recognition against full parses.
- A change to shared runtime code (input, memo table, calls) should be measured on the incremental and stream
  benchmarks too (`BenchmarkIncremental`, `BenchmarkStream`), not only on batch parsing: they reach code paths the
  batch benchmarks do not (see the pitfall in change 30).
- The persistent chunked list that Documents keep long lists in is measured on its own, apart from any parse:
  `BenchmarkLargeList` of `pkg/runtime/value/impl` replaces one element of a list of 1,000, 100,000 and 1,000,000
  elements, cuts it at an element and joins the pieces, and reads by index, as a flat slice and as a chunked list. The
  allocations and bytes are exact. A flat list copies the whole list for each of the first two, and a chunked list the
  path to the element, whose length grows with the logarithm of the list's length; a read by index is what a chunked
  list pays for that, a descent of the tree where the slice takes one load. Run it with `-benchtime` set to a number
  of iterations (`-benchtime 200x`) for the exact counts, and in a measurement window for the times.
- `go test -bench` splits the pattern at `/` and matches each part against one level of the benchmark name, so an
  alternation that spans levels (`(Parse/JSON|Recognize/CSV)`) matches nothing; run such sets separately.
- The engine benchmarks read the grammars from `examples/` and `testdata/grammars/` when they run, so when comparing a change to a grammar, run
  the benchmark binary while the old grammar is checked out (for example between `git stash` and `git stash pop`), not
  just a binary built from the old code. Generated parsers embed their grammar.
- The numbers in the optimization catalog are for the closure backend with code-point positions unless stated otherwise.

### Per-Setting Timing

The time that each optimization flag costs or saves is measured in measurement windows, by the `settings` part of
`go run ./cmd/timed` of syntaxir/bench, which only `-parts settings` runs. For each profile it runs `cmd/profilematrix`
on every row of the matrix (the language grammars and the CSV incremental and stream uses) with the profile's own parsers
as the baseline, their control copy, and a variant per flag that reaches the generated Go parsers and keeps their
output, set against the profile as the `settings` part of `bench/metrics` sets it; the workload manifest of this
repository's `bench` package lists the variants. The rows on which a flag leaves the Go parser byte-identical are not
measured. The results of each profile are saved with their provenance, under the A/A rejection of the timed method, and
the repository's `SETTINGS.md` shows, for each profile and flag, the time and allocation ratios, the claims per row, and
the window and commit of the run that last covered it.

The timing runs:

- **At each performance milestone and before a release**, over every flag and profile, in a window of its own. No
  full run has been timed yet; an estimate from its size: each round runs every measured variant of every row, the
  profile's parser and the control once, each for at least `-benchtime` (1 s by default), and the deterministic part
  finds about 400 variants and rows whose Go parser differs, so 20 rounds take at least 20 × (400 + 72) s, about
  2.6 hours, before the builds and the processes' start-up; open the window for longer (below, 10 hours) and close it
  when the run ends.
- **For a proposed change of a flag's state** (adopting, dropping or removing it), over that flag, before the record
  that decides it. A decision that rests on time follows the claim rules of the timed method; where the timing does
  not separate from the control, the decision rests on the deterministic metrics.

At the milestone review, `stale` lists the adopted and opt-in flags whose last window is older than the start of the
milestone, or that no window has timed; the review times them, and reads the table against the flags' states: an
adopted flag that no longer moves any measure, or an opt-in whose users' measure no longer improves, gets a record that
keeps it with the new numbers or removes it.

```bash
# In a checkout of syntaxir/bench, with this repository at ../syntaxir:
../syntaxir/.agents/scripts/benchwindow.sh open -m 600 "per-setting timing"
../syntaxir/.agents/scripts/benchlock.sh settings go run ./cmd/timed -main ../syntaxir -parts settings -rounds 20
../syntaxir/.agents/scripts/benchwindow.sh close

# One flag, for a proposed state change
../syntaxir/.agents/scripts/benchlock.sh settings go run ./cmd/timed -main ../syntaxir -parts settings -settings guards -rounds 20

# The milestone review
go run ./cmd/timed stale -main ../syntaxir -since 2026-12-01
```

### The Reference Machine

The reference machine is an Apple M5 Max (darwin/arm64, 18 cores), the host of timing runs, which run with
`GOMAXPROCS` at the CPU budget, 14. The time budget of the default test tier in [Development](development.md#test-tiers)
is measured there, with a warm build cache. The snapshot above and the other results measured on an Apple M3 Max
come from an earlier reference machine; they are not compared with results of the M5 Max, which replace them as timed
runs are made.

### Deterministic Metrics

Times need a quiet machine and repeated rounds; the deterministic metrics need neither. Each is a count that every run
of a commit reproduces with one Go release and target, whatever the machine's load and processors, so a change of a
value is a change of the code. They guard every landing: a change may improve them, but it may not make them worse
unless the change is meant to and its commit says so.

```bash
go run ./bench/metrics collect -o head.txt       # this checkout (a few minutes)
go run ./bench/metrics compare base.txt head.txt # judge head.txt against a report of the base
```

`collect` needs Node.js 22.18 or later on the `PATH` for its `workloads` part, which measures the units of the
generated TypeScript parsers; without Node it refuses to start that part (`-parts` leaves it out). It writes one
metric per line, `<key> <value> <policy>`, sorted by key, after a header of `#` lines: the commit, whether the tree
was dirty, the parts collected, and the toolchain line `go <release> <os>/<arch> <level>=<v> CGO_ENABLED=<v>`, where
the level is the target's microarchitecture setting (`GOAMD64`, `GOARM64` and the like). `compare` refuses two
reports whose toolchain lines differ, since allocation counts and sizes depend on the Go release, the target and
these settings: reports of one commit on linux/amd64 and on darwin/arm64 agree in units, evaluations and ratios but
not in allocation and size figures. It ignores the other header lines. Ratios are in thousandths. `compare` lists
each changed metric with the base and head values and the delta, absolute and in percent, and exits with status 1
on a regression.

`compare` judges every metric by the base's policy, so a head cannot loosen the policy that judges it: an exact
metric that the head gives a 5% tolerance is still exact against its base. A change of a metric's policy is a
regression of its own (`POLICY`), listed with both policies, so that it is made and reviewed apart from the code
it would judge. The CI workflow's `perf` suite collects the report of a ref and of a base ref and compares them. Reports
are not committed: any commit regenerates its own.

| Metric | Key | What it counts | Policy |
| --- | --- | --- | --- |
| Compute units | `units <workload> <route>` | The units that a parse of the workload spends (`WithComputeReport`), on the closure, bytecode and iterative engine backends, the generated Go parser and the generated TypeScript parser under Node.js. Units are the same on every route by contract, so a route that differs from the others is a defect | exact |
| Units per byte | `units-per-byte-milli <workload> <route>` | The same, per byte of input | info |
| Allocations | `allocs`, `alloc-bytes <workload> <route>/<api>` | The objects and bytes that one parse allocates with the collector off and one P (as below): `parse` on each engine backend and on the generated Go parser, `parse-value` and `recognize` on the generated Go parser. Not measured for TypeScript, whose heap is not deterministic | exact |
| Rule calls, evaluations | `rule-calls`, `evaluations <workload>` | Completed rule calls and rule body evaluations of the parse on the engine (`WithProfile`): evaluations beyond the calls are backtracking and left-recursion growth | exact |
| Memo hits | `memo-hits`, `memo-hit-permille`, `evaluations-per-byte-milli <workload>` | Calls answered by the memo, their share of the calls, and evaluations per byte | info |
| Doubling ratio | `doubling-units`, `doubling-allocs <subject>` | The cost at the full input over the cost at half of it, scaled to an exact doubling of the length, for the units on the engine and the allocations of the generated parser; and, for each control of known growth in `internal/testing/complexitytest` (exponential ones left out), the cost ratio between the last two sizes of its series | exact, with a ceiling |
| Engine allocation increment | `engine-alloc-increment <workload> engine-<backend>` | The objects that a parse on an engine backend allocates for the second half of the input over those that the generated Go parser allocates for it, in thousandths, for the backends that a test of the default tier bounds on every landing with the same ratio on a quarter and an eighth of each input: the closure engine and the recursive and the iterative VM, which share the runtime of the generated parser and allocate about what it does. The test bounds the parses and the recognitions, each in byte and in code-point positions, against the same run of the generated parser, with a slack of 16 objects for every kind, which matters where the generated parser allocates almost nothing for more input, as in the recognitions. The bound is relative to the generated parser, whose own allocations the doubling ratios bound. A fixed cost of either cancels out | exact, with a ceiling for each backend: 1500 for each |
| Sizes | `size <parser> <kind>` | The generated Go `parser.go`, in the default speed profile and in the size profile (`-optimize size`, kind `go-source-size-profile`), a stripped binary that calls `ParseValue`, the library copy of `-lib embed` and its binary, the TypeScript `parser.ts` and `lib.ts`, raw and gzip -9, for the grammars of `testdata/grammars` (the figures of the size table of [the benchmark results](benchmarks.md)); and the playground's WebAssembly binary (`size playground wasm-raw`, `wasm-gzip`) | exact |
| Retained heap | `retained-bytes`, `retained-objects compiled-parsers <corpus> x128`, `document-versions snapshot\|clone x64`, `document-memory <subject> tree\|document 100000-lines`; `document-memory-permille <subject> 100000-lines` | The live heap after forced collections that 128 compiled parsers of a corpus keep (`bench/retained`), that 64 Document versions keep as snapshots or as parsed and cloned trees (`bench/snapshot-retained`), and that the tree of a `Parse` and a parsed `Document` with its tree keep for a text of 100,000 lines, with their ratio in thousandths (`bench/document-retained`: the engine on the grammar of [Incremental Parsing Performance](guide/incremental-performance.md), `settings`, and the generated Documents of the edit-latency benchmarks, `csv` and `minilang`), each in a process of its own with `GOGC=off` and `GOMAXPROCS=1` | exact for Document versions and the generated Documents; 0.1% for compiled parsers; for the engine's Document 0.01% of the bytes, 0.3% of the objects and 0.1% of the ratio |
| Typed allocation growth | `parse-value-allocs <workload> 1/4\|1/2`, `parse-value-doubling-allocs <workload>` | The objects that a typed `ParseValue` of the generated Go parser allocates on a quarter and a half of the input (the whole input is `allocs <workload> generated-go/parse-value`), and the ratio of the increments from a quarter to a half and from a half to all, (c(1) − c(1/2)) / (c(1/2) − c(1/4)), scaled to an exact doubling of the input: about 1000 when the count grows with the logarithm of the input, about 2000 when it grows linearly | exact; the ratio with a ceiling |
| Compiler scaling | `compile-allocs`, `compile-alloc-bytes`, `compile-steps synthetic-<series> n=<n>`; `compile-doubling-allocs`, `compile-doubling-steps synthetic-<series>` | The allocations and the steps of the generation of a Go parser, for seeded synthetic grammars (`internal/bench/synth`) at n, 2n and 4n of one dimension: rules, alternatives per rule, or the nesting depth of groups, with every fourth rule left-recursive; and the doubling ratio of the increments, (c(4n) − c(2n)) / (c(2n) − c(n)), which the compiler's fixed cost does not dilute, scaled to an exact doubling of the grammar's text as the doubling ratios of the workloads are. The steps are the compiler's unit of work: the elements that the check, the analyses, the lowerings and the printers visit, once per visit, fixed-point rounds included, counted by a meter in the context of the generation (design record 042, "Compiler Poll Stride"). The meter counts the work that the generation does, so a step whose result a later use reuses counts once; `-stats` instead gives each use the steps of the run it reuses. A quadratic stretch of code that polls once per element it visits shows in them whether it allocates or not; a loop that does not poll takes no steps, so its growth shows only in the allocations | 0.001% of the objects and 0.3% of the bytes; steps exact; ratios exact with a ceiling |
| Generation determinism | `nondeterministic-files <grammar> go\|ts` | The files that differ between two generations of the parser, in separate processes with `GOMAXPROCS=1` and with more, or that only one of them has | 0, a ceiling |
| Settings | `setting <profile> <flag>=<value> <metric> <grammar> [<api>]`; `setting-identical-grammars <profile> <flag>=<value> go\|ts`; `setting-inactive <profile> <flag>=<value>` | For each profile and each registered flag, what the flag set against the profile does to the generated parsers of the grammars of `testdata/grammars` and of a typed grammar that compares string fields, as the change from the profile's own parsers (the `settings` part, below): the steps of the generation (`compile-steps`), the size of the generated Go (`go-source`) and TypeScript (`ts-source`) parsers and, where the Go parser differs, of a stripped binary that calls it (`go-binary`), the objects and bytes that a call of each generated API allocates (`allocs`, `alloc-bytes`, with `parse`, `parse-value` and `recognize`), summed over the inputs of the grammar, and the live heap that the typed values of the inputs keep (`retained-bytes`, `retained-objects`); and the grammars whose Go or TypeScript parser the setting leaves byte-identical; or, for a setting that cannot act in the profile, that it is inactive | info |
| Input size | `input <workload> bytes` | The length of the workload's input; when it changes, every other metric of the workload changes with it | equal |

A ceiling (`,max=N`) fails the metric above N whatever the base, the ceiling of the base's policy or of the
head's: a nondeterministic generation fails against a base that was nondeterministic too. The ceiling of a doubling ratio is the band of the
growth order by which the complexity tests (`internal/testing/complexitytest`) classify a series: 2^1.15 (2219) for a
linear cost, 2^(k+0.2) for a polynomial of degree k. A linear workload doubles at about 2000.

The `settings` part measures each optimization flag where its effect is reproducible ([design record
080](design/records/080-optimization-management.md#re-measurement)); its time is measured in measurement windows instead
(see [Per-Setting Timing](#per-setting-timing)). For each profile it generates the grammars of `testdata/grammars`,
and a typed grammar whose actions and predicates compare string fields (`text-compare`), which none of them does,
with the profile alone and, for each registered flag, with the flag set against it: off where the profile turns it on,
otherwise on, at 1 or, for a flag with a count, at the largest count that its default or a profile gives it (the key
names the value, as `guards=0` or `class-tables=5`). The generation takes the options of
`testdata/grammars/generate.txt` with `-lib embed` (`text-compare` is generated typed, with `-lib embed`), so that a flag that changes what the generated parser needs of the
library shows in the sizes, and runs in the process, where a meter counts its steps as the compiler-scaling metrics do;
a test checks that it writes what `sxir gen` writes. The compiler's allocations are not recorded per setting: they vary
with the hash seeds of its maps. Where the Go parser differs from the profile's, one program built with the parser in
place of the profile's measures its APIs on the inputs of the language-grammar matrix (the `*.txt` files of the
grammar's directory, the ones that it rejects on purpose included, and the scaled input), with the method of the allocation counts below; a setting that changes the
APIs' errors on an input fails the collection, since no setting may change a parser's results. A flag that changes the
output (`ChangesOutput`) gets only the steps, sizes and identity counts. Units are not recorded per setting: their
equality on every route is a parity test. The values are `info`: a change of a setting's effect is not a regression of
the product, and `compare` lists it so that a landing that erases or reverses an optimization's effect shows it; such a
landing updates the flag's record. A flag whose `setting-identical-grammars` equals the number of grammars changes
none of them, and is a candidate for removal or for a grammar that reaches it. A flag that acts only with other flags
on (the registry's "acts with") cannot change a parser in a profile that turns all of them off: there the part
generates the variant, fails if a parser differs, and records `setting-inactive <profile> <flag>=<value>` in place of
the measurements, and the workload manifest leaves the variant out of the timing.

The part is not collected unless `-parts` names it (`go run ./bench/metrics collect -parts settings -o head.txt`): it
generates every grammar once per profile and once per flag and profile, about 750 generations, and builds and runs a
measuring program for each of the about 430 whose Go parser differs, which took 5.5 minutes of wall time (20 minutes of
CPU) on the reference machine. Collect it for the base and the head of a change to
a pass, a lowering, a printer or the registry, which may change what a setting does, and at each milestone review with
the per-setting timing.

The allocation count of a parse is the least of five measurements taken after twenty warm parses. Each measurement
runs the parse once more, collects the garbage, and counts one parse with the collector off and `GOMAXPROCS=1`. The
runtime adds allocations of its own to a run now and then, at random: a type assertion or type switch to an interface
type that misses the cache of its call site rebuilds that cache in about one of 1024 misses, chosen by the runtime's
random generator, more and more rarely as the cache comes to hold the types the site sees; the scavenger allocates a
timer now and then; and the scheduler allocates when it starts a thread. Each only adds to a count, so the least of
several measurements after the warm parses is the count of the parse alone. One P keeps the bytes independent of the
machine: the per-P arrays of a `sync.Pool`, which a parse allocates again once the collections have emptied its pools,
are as long as `GOMAXPROCS`.

Two kinds of count vary between processes for another reason, which taking the least does not remove: the compiler and
the parsers it builds fill maps large enough that the runtime splits their tables, at points that depend on the random
hash seed of each map, so a run allocates a few more or fewer tables than another. Those metrics, the compiler's
allocations and the heap that compiled parsers retain, carry a relative tolerance, written `lower~N%`, of the largest
spread of twelve A/A runs (each in its own process) rounded up. Every other metric was identical across the six A/A
runs of the measurement as it stands, and is exact. A metric that starts to vary is a regression of determinism: find
the cause before adding a tolerance.

### Generation and Compile Time

Two benchmarks of package `bench` measure what the pass pipeline costs before any parse. `BenchmarkGeneration` generates
the parsers of `testdata/grammars` from the parsed grammar, with the options of `testdata/grammars/generate.txt`: the Go
parser alone (`go`), the TypeScript parser alone (`ts`) and both from one compilation (`go+ts`), which checks the
grammar once and shares the steps whose inputs are equal. It is the generation-time gate of a change to the driver, the
pass manager or a pass. `BenchmarkRuntimeBackendCompile` measures what a program compiled at run time costs its backends
on first use: the bytecode module and the Core module of the closures, each built by the driver through the pipeline of
its target. Compare either with interleaved runs of the binaries before and after the change, with an identical copy of
the base for the A/A spread:

```bash
go test ./bench -run '^$' -bench '^BenchmarkGeneration$' -count 10
go test ./bench -run '^$' -bench '^BenchmarkRuntimeBackendCompile$' -count 10
```

### Generated Typed-Output Retention

The typed output retention test of `internal/backend/codegen/golang/print` exports a generated fixture
and checks escaped terminal, string-node, shared-structure and returned-list values
in both position units. It exports `slabs`, `legacy`, `objects`, `slices` and
`individual` subdirectories. `slabs` uses the first-three-object/first-nonempty-
list bootstrap followed by slabs; `legacy` disables that bootstrap while
retaining the 8-value and 64-element slab policy. The other controls disable
object slabs, list slabs or both at generation time. Clone reachable text
before dropping the parser and input so legitimate input-string retention
does not count as slab retention. See [record 098](optimizations/logs/098-bootstrap-generated-typed-output-allocations.md)
for the focused results and limits.

```bash
SXIR_TYPED_OUTPUT_RETENTION_DIR=/tmp/typed-output-retention \
  go test ./internal/backend/codegen/golang/print -run '^TestGeneratedTypedOutputRetentionFixture$' -count=1
cd /tmp/typed-output-retention/slabs
go test -c -o typed-retention.test .
./typed-retention.test -test.run '^$' -test.bench '^BenchmarkTypedOutputParse$' -test.benchmem -test.benchtime=500ms
./typed-retention.test -test.run '^$' -test.bench '^BenchmarkTypedOutputRetainedHeap$' -test.benchtime=1x
```

The throughput benchmark prebuilds each input and parses without cloning.
For retained-heap comparisons, alternate parser and manual-control
processes for each shape and unit across five fresh-process pairs. The heap
diagnostic clones text, warms both variants, drops the parser/input owners and
forces three GCs before reporting the last escaped result's live-heap delta.
This is retained heap, not peak or cumulative allocation.

The `structure` fixture discards a large scalar field in the same object
chunk as the returned structure. The `slice` fixture fills the first object
chunk before producing returned elements; its distinct large/small holder
types isolate retention through unused list backing cells. Compile the same
test binary in each exported subdirectory and alternate all four variants
to measure the mechanisms independently. Reference controls preserve values,
sharing, spans, non-nil empty lists and append isolation; they are internal
measurement tools rather than public parser options.

The `match` fixture discards a large public string node (`TNode[string]`)
before returning a small one from the same typed-runtime string-node block.
Object/list reference controls do not change that block: treat string-node
ownership as a separate domain when evaluating a cleanup strategy. Clone the
returned string-node text just like terminal text, and retain the manual
string-node control in both position units.

### Instructions per Value

`bench/value-instructions` measures how much work a generated typed parse spends on the values it builds, beyond
the matching that `Recognize` of the same parser does (design record 102, "Performance and Results"). For each
workload (JSON, CSV, XML, the two calculators and minilang, with the inputs of their benchmark workloads) it generates
the Go parser with `-types -recognize -lib import`, with the limit controls and without them, and builds a program
that calls it. It counts the instructions that the process retires for 0 and for N calls (20 by default) after a
first call, with `GOGC=off` and `GOMAXPROCS=1`, twice each, for `ParseValue` and for `Recognize`, in code points and in
bytes. The difference over N is the work of one call. A row whose two counts of a call differ by more than 0.5% is
marked `UNSTABLE` and fails the command.

The values V are the distinct objects of struct, node, error and missing types that the result of `ParseValue`
reaches (`internal/bench/valuecount`); lists and scalars belong to the object that holds them. The figure of the row is
(typed − recognize) / V. It also holds what the typed parse does beyond values that `Recognize` does not do, so read
it with the instructions per byte of both, which the row gives too.

```bash
go run ./bench/value-instructions                                  # every workload in the default profile
go run ./bench/value-instructions -workloads json,csv -compare NAME # each row with the flag NAME off and on
go run ./bench/value-instructions -prototype                       # the hand-lowered JSON prototype of record 102
```

With `-prototype` it measures the hand-lowered JSON prototype of design record 102 (`internal/bench/typedproto/json`)
in one program: `ParseValue` of the generated parser of the same commit, the lowered variant, the skeleton variant
(the same functions and memo doors with no value operation) and `Recognize`. Besides the rows it reports the skeleton
residue (skeleton − recognize per call), the instructions of the values alone ((lowered − skeleton) / V), and the ratio
of the lowered to the generated figure, which is the record's go/no-go at one half. The prototype covers the JSON grammar
only, and its memo doors go through today's `CallMemo`, so their cost is an upper bound.

The counter is `/usr/bin/time -l` on macOS and `perf stat -e instructions:u` on Linux. Instruction counts are
reproducible on one machine, Go release and target, but they are not times and do not need a measurement window; on
a shared machine run the command through the heavy-job queue. They are not a deterministic metric, since another
machine or Go release counts differently.

### Typed Lowering Censuses

`bench/typed-census` takes the two stage-0 censuses of design record 102 on the witnesses of typed lowering: the
benchmark workloads (JSON, CSV, XML, the two calculators, minilang) with their benchmark inputs, and the corpus
grammars of `testdata/grammars` with their sample inputs. It generates each parser with `-types` and observability and
runs the program `internal/bench/typedcensus` on the inputs.

- **Boundary crossings.** Each rule of the typed table is classed by the function that the generated parser prints
  for it: a memo door (its call goes through `CallMemo`), a framed body, an Operators Rule, or flat. The calls of each
  rule come from the rule profile of an observed `ParseValue` (`WithProfile`). A row gives the calls of each class over
  all rule calls, and the hits of the memo doors. A rule and its value-free twin share a name in the profile and count
  together.
- **Dead values.** The typed values that a `ParseValue` takes from its result storage (structs and nodes), less those
  that its result reaches (`internal/bench/valuecount`). The command reads the result storage through a hook that it
  adds to its copy of the generated parser.

```bash
go run ./bench/typed-census                     # every witness
go run ./bench/typed-census -workloads json -rules # with the calls of each rule
```

Inputs that `ParseValue` rejects count nothing and are reported. The counts are deterministic; run the command through
the heavy-job queue, since it generates and builds a parser per witness.

### Position Unit Measurement

Baseline `e2a6da0` (main), Go 1.27.1, Apple M3 Max (darwin/arm64, `GOMAXPROCS=16`), run under the benchmark lock. Ten
samples of 1 s per cell, compared with `benchstat -col /unit` (CodePoints is the base). The parsers are DuckDB and
Python generated from `testdata/grammars` with the options of `testdata/grammars/generate.txt`; the closure engine
runs the CSV grammar. Inputs: the 256 KB DuckDB script of the alpha-parsers benchmark (262,719 bytes, ASCII, and a
332,503-byte variant with a Japanese comment on every statement), `_pydecimal.py` (227,283 bytes) and `typing.py`
(118,744 bytes) of the CPython 3.12 library, `typing.py` with a Japanese comment after every blank line, and
`inputs.CSVInput(50000)`.

| Cell | CodePoints | Bytes | Bytes / CodePoints (p < 0.001) |
| --- | --- | --- | --- |
| DuckDB ASCII | 46.52 ms | 49.54 ms | 1.065 |
| DuckDB non-ASCII | 48.18 ms | 49.55 ms | 1.028 |
| Python `_pydecimal.py` | 20.67 ms | 22.39 ms | 1.083 |
| Python `typing.py` | 10.52 ms | 11.20 ms | 1.065 |
| Python `typing.py`, non-ASCII | 10.40 ms | 11.26 ms | 1.083 |
| Engine CSV parse | 72.5 ms | 69.4 ms | 0.958 |
| Engine CSV stream | 118.1 ms | 100.3 ms | 0.850 |
| Engine CSV `Document` edit and parse | 2.609 ms | 2.770 ms | 1.062 |

Allocated bytes and allocation counts per warm parse of the generated parsers differ by at most 2.4% and 0.01% (the
rune buffers are reused). A single parse in a fresh process (`/usr/bin/time -l`, three runs per cell) allocates
2.1 MB (DuckDB ASCII), 2.1 MB (non-ASCII), 1.8 MB (`_pydecimal.py`) and 0.95 MB (`typing.py`) more with CodePoints.
Its peak resident set size is 154.6–158.5 MB against 152.4–152.8 MB (DuckDB ASCII), 60.3–61.1 MB against
58.2–59.0 MB (`_pydecimal.py`) and 35.1–35.6 MB against 33.8–34.5 MB (`typing.py`); for the non-ASCII DuckDB input
the ranges overlap (154.6–155.6 MB against 152.6–155.8 MB).

The harness is not committed. To repeat: generate the two parsers into a scratch package inside the module with
`sxir gen -g testdata/grammars/<name>/<name>.sxir -module <path> <options> -o <dir>`, benchmark `ParseValue` with
`WithUnit(CodePoints)` and `WithUnit(Bytes)`, and measure memory with one parse per process.

### Benchmark Workloads

`TestWorkloads` in `bench/` checks, on reduced inputs, that every input can be parsed by every backend and that the
SyntaxIR backends return the same results.

- Inputs are generated by `internal/bench/inputs` from a fixed random seed, so they are identical across runs. They include
  multi-byte characters such as Japanese text.
- The grammars are taken unchanged from `testdata/grammars/` (JSON, CSV, XML) and `examples/` (the calculator in its Operators Rule and
  left-recursive forms, minilang, and outline). The generated parsers in `internal/bench/parsers/` are generated from them (`go generate ./bench`);
  the `Document` and stream parsers are separate packages, so the batch parsers keep their generated form.
- Each benchmark runs three times and the median is reported.
- Comparisons with the standard library measure different outputs. Every SyntaxIR backend builds a tree whose nodes carry
  positions (start and end) and rule names, and records the expectations at the farthest failure. The standard-library
  parsers produce:
  - `encoding/json`: decoding into `any` (no positions).
  - `encoding/csv`: `ReadAll` (a list of field strings with quotes removed).
  - `encoding/xml`: reading tokens with `Decoder.Token` (no tree).
  - `go/parser.ParseExpr`: a Go expression AST (with positions).

| Workload | Grammar | Input | Main focus |
|:--|:--|:--|:--|
| JSON | `alpha-parsers/json` | Array of objects, 262 KB | Lexical repetition, AST of join types |
| JSON_CJK | `alpha-parsers/json` | Array of objects whose string values are Japanese text, 262 KB (about 2.3 bytes per character) | Reading multi-byte input and converting offsets to positions |
| CSV | `alpha-parsers/csv` | 5,000 rows (211 KB); fields with quotes, commas and newlines | Simple repetition, many terminals |
| XML | `alpha-parsers/xml` | Nesting, attributes, character references, comments, CDATA; 262 KB | Nesting, a predicate comparing start-tag and end-tag names |
| Arith_OperatorsRule | `examples/calculator/calc.sxir` | Expression with 20,000 terms (133 KB), parentheses nested up to depth 40 | Operators Rule loop and longest match |
| Arith_LeftRec | `examples/calculator/calc_lr.sxir` | Same as above | Left-recursion seed growing |
| Minilang | `examples/minilang` | 300 functions (89 KB) | PEG statements nested with Operators Rule expressions, keyword exclusion |
| Recovery | `examples/minilang` | Same as above, with one line in seven broken | `#recover`, expectation recording |
| Outline | `examples/outline` | 5,000 lines (83 KB), depth up to 10 | Predicates and variables (non-memoized rules) |
| Walk | The parse workloads above | The workload's tree, parsed once by the closure engine and once by the parser generated in Go | A full walk that reads the start and end of every node, with `value.Walk` and (rows `-direct`) by a plain recursion over elements and fields, where the reads dominate: reading positions from a result apart from building it |
| Incremental | `examples/minilang` | Repeated one-character insertions and deletions in 300 functions | Memo reuse with `Document`, on every backend, a parser generated with `-document` and one generated with `-document -types` (compared with a full parse each time) |
| Incremental, long | `alpha-parsers/csv` | Repeated one-character insertions and deletions in the middle of 50,000 records | Resuming long repetitions with `Document`, on every backend and a parser generated with `-document` |
| Stream | `alpha-parsers/csv` | 50,000 rows (2.2 MB) | Reading and discarding with `ParseStream`, on every backend and a parser generated with `-stream` |
| Prepare | JSON, minilang | None | Compiling from source and loading `.sxirc` (in each mode) |
| Short | Every workload above except Recovery | The workload's generator at a smaller scale: the largest input of at most 64 B, 256 B and 1 KB, for each size the generator can reach with at least a quarter of it | Per-call latency of the generated `Parse`, `ParseValue` and `Recognize` and the standard-library parser, with warm pooled state |
| Cold | Same as Short | The 1 KB input | The first parse in a fresh process, one process per iteration: first-use work such as empty pools and the standard library's caches, without the start of the runtime and package initialization |
| Document edit latency | `alpha-parsers/csv`, `examples/minilang` | 100,000 lines; a seeded trace of 4,096 edits at random digits of numbers, either same-length (a digit replaced) or length-changing (a digit inserted, then removed) | One `Edit` and the `Parse` after it, on every backend and the parsers generated with `-document` (and `-document -types` for Minilang): the mean, and the median and 99th percentile over the edits (`p50-ns/op`, `p99-ns/op`) |

The 2026-10-09 run and the current analysis use the ready-made grammars in `alpha-parsers/csv` and `alpha-parsers/xml`.
Use the paired measurements in each tuning entry to isolate the effect of a runtime change.

The numbered records preserve evidence for individual changes; commits provide their chronology. Records before 13
were measured on a 4-vCPU Intel Xeon virtual machine and are several times slower in absolute terms.

The first benchmark run on that virtual machine took about 510 ms for JSON and allocated 206 MB in 2.6 million
allocations.

### Generated TypeScript

Generated TypeScript parsers are measured with Node (24 or later) by running a generated `parser.ts` under
`node --experimental-strip-types`: `scripts/ts-parse.mjs` of syntaxir/bench for parsing a file with `parse`, `parseValue` or
`recognize` (the entry points that [benchmarks.md](benchmarks.md) reports, captured by `go run ./cmd/timed`), `bench/ts-typed.mjs` for the typed
workloads that `TestGeneratedTSTypedWorkloads` and `TestGeneratedTSTypedSharedDAG` write when
`SXIR_TS_TYPED_DIR` is set, and `bench/ts-literal.mjs` for literal matching. Compare two generators by
alternating them in each round, run at least six rounds, and compare medians and ranges. The form without
The form with limit controls is the default and `-no-limits` generates the form without them, so compare the two
forms separately. Results are in
[record 122](optimizations/logs/122-typescript-from-flow-ir.md).

## Mechanism Catalog

See the [mechanism catalog](optimizations/README.md#mechanism-index) for
stable IDs, backend applicability, default status, controls and evidence links.

## Change Log

See the [optimization catalog](optimizations/README.md).

## Experiments That Did Not Pay Off

The historical experiment table is in the [optimization catalog](optimizations/README.md#experiments-that-did-not-pay-off).

## Grammar Authoring Guidelines for Performance

Practical grammar-level advice is in the [optimization catalog](optimizations/README.md#grammar-authoring-guidelines-for-performance).
