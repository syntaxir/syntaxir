# 089. A Public Performance Board

- **Status**: Accepted (2026-12-05: the owner decided to build it, with the board data on a branch of
  syntaxir/bench, Decisions 9 and 11; amended 2026-12-06 after the first full capture: the futility stop, the
  A/A sample and row-level rounds of Decision 5, the 10 ms floor of the hostile timing in Decision 7, and the board
  in place of the results page, Decision 12; amended 2026-12-08 after a capture that stopped: a capture that resumes
  across windows and goes on past failures, Decision 5, and the fixed rounds and the 50 ms floor of the hostile
  timing, Decisions 5 and 7; amended 2026-12-09: a cancellation latency judged alone, Decision 7, and a later
  harness that builds a board, Decision 9)
- **Author**: @ornew
- **Date**: 2026-12-04

## Summary

SyntaxIR's site shows one page of benchmark results today: the `RESULTS.md` of a pinned release of the
[syntaxir/bench](https://github.com/syntaxir/bench) repository, a set of tables by backend. It answers how the
backends of SyntaxIR compare with each other, not the questions that a reader choosing a parser asks: who is fastest
for the output I need, does it stay fast as my files grow, what does a hostile input do to it, and what do I ship.

This record specifies a **performance board**: two site pages, the board and the hostile-inputs page, whose sections
are those questions, in that order, each answered first by a chart in absolute units and then by a table. It states:

1. what the board shows and in what order: the pages, the sections as reader questions, the chart and the table of
   each section and the question each answers (Decisions 1 to 4);
2. what must hold before a view is shown or published: one capture, the timed method, safe defaults, ranking only
   within an output class, equivalent grammars, explicit markers where a tool has none, defined outcome classes for
   hostile inputs, the publication condition for other tools, and claims that say exactly what the specification
   says (Decisions 5 to 8);
3. how a benchmark run becomes the board: a run on the reference machine writes result files with their provenance
   in syntaxir/bench, the harness renders board data from them, each valid capture becomes one signed commit of the
   `board` branch of syntaxir/bench, which keeps every capture, and the site build downloads the commit that the main
   repository pins, checks every file against its manifest and draws it. The main repository holds no measurement
   data, only the pin and the code that draws the pages (Decisions 9 to 12).

Visual design is not part of this record: colours, decoration, spacing and the details of narrow layouts belong to
the site implementation, fitted to the site's style. The record fixes what each view shows and the rules that make
it honest, so that any visual implementation that follows them shows the same facts.

## Context

### What Exists

The measurement pipeline that the board builds on:

- **Harness.** `go run ./cmd/timed` of syntaxir/bench measures a SyntaxIR checkout through its public surface only:
  the `sxir` command, `go test` of the `bench` package and the public packages. Its parts are `go` (the Go
  benchmarks of `bench`), `gen` (generation and run-time compile time), `ts` (generated TypeScript under Node),
  `matrix` (the ten language grammars of `cmd/profilematrix`, with peak RSS, GC share and compile time), `wedge`
  (SyntaxIR against pigeon v1.3.0 and participle v2.1.4 on a calculator, a filter language and JSON, typed values,
  inputs up to 128 KB), `size` (generated parser sizes) and, on request, `settings` (each optimization flag against
  each profile).
- **Method.** Every timed part follows the [timed measurement method](../../performance.md#timed-measurement-method):
  head and a byte-identical control arm in interleaved, rotated rounds, the median with its 95% interval, rejection
  of a part whose A/A geomean is more than 1.5% from 1, noisy rows never cited, a declared measurement window under
  the exclusive lock, mains power checked through the run. Timing never runs on shared CI runners.
- **Results.** Each part writes a file in `results/` of syntaxir/bench whose header records the provenance: the
  commits of the checkout and of the harness, the toolchain, `GOMAXPROCS`, the GC settings, the operating system and
  CPU, power and thermal state, rounds, the hashes of the measured binaries, the lock and window, the load, and the
  A/A judgment. `render` writes `RESULTS.md`, `figures.json` and `SETTINGS.md` from those files; none is edited by
  hand.
- **Release and pin.** `release -tag results-vN` publishes `RESULTS.md` and `figures.json` of a commit of the bench
  repository's `main` as a GitHub release; it refuses a dirty tree, an invalid run, and generated files that do not
  match the results. `pin` writes SyntaxIR's `site/benchmarks.json` (the tag and the SHA-256 of both assets), copies
  `figures.json` to `site/figures.json` and updates the figures that SyntaxIR's documents quote, in one commit.
- **Site.** The site build downloads the pinned `RESULTS.md`, checks its digest and renders it as the benchmark
  results page; a site test checks every quoted figure against `site/figures.json`. The site is static files on a
  Cloudflare Worker, built from `main`.
- **Deterministic metrics.** `bench/metrics collect` of the main repository counts exact compute units on every
  route, allocations with the collector off, doubling ratios of units and allocations, retained heap, compiler
  scaling and sizes. Every run of a commit reproduces them on one toolchain and target; their reports are not
  committed. The complexity controls (`internal/testing/complexitytest`) run grammars of known growth class at three
  sizes each, `n`, `2n` and `4n`, in compute units.

### What It Does Not Answer

- The pinned release, `results-v2`, predates the timed method: its times are the median of three runs on another
  machine, with no A/A control, and its ordinary parsing benchmarks ran with compute limits inactive. Its sizes come
  from a different commit than its times.
- No result is measured at more than one input size for time or peak memory; the doubling ratios are exact but have
  three points.
- No hostile-input corpus runs across tools, no run records how a parse ends (completed, stopped by its own limit,
  killed, crashed), and nothing measures the cost to stop or the latency of a cancellation.
- The wedge's other tools have no rows on the site, and no tool beyond pigeon and participle is measured.
- The short-input, first-parse and Document edit-latency benchmarks exist in `bench` but have no timed results yet.

### Constraints Already Set

- Measurement code, cross-tool harnesses and measurement results live in syntaxir/bench; benchmarks that need
  internal packages and the deterministic gates stay in the main repository. Measurement data does not enter the main
  repository's history.
- Timing runs only on the reference machine, an Apple M5 Max, in a declared window; results from the earlier
  reference machine are not compared with its results.
- New cross-tool measurement and publication wait until SyntaxIR's rows against Go's hand-written standard-library
  parsers meet their targets. The first board uses the standard-library rows and the existing wedge benchmarks
  (pigeon, participle), which it measures again with the existing harness, since no wedge numbers are released yet.
- Performance claims rest on the guardrails of [Performance](../../performance.md): safe defaults (limits on, spans
  on), no row beyond the A/A noise, and a held-out set that shows the same trend.
- [Strategy](../../strategy.md) lists a linear-time promise for every grammar as a non-goal; the promise is that of
  the class Linear in [Classification](../../../spec/runtime/parsing.md#classification), with the proof status of
  [Linear Cost](../../../spec/proofs/linear-cost.md).

## Goals

- Answer the questions of a reader choosing or keeping a parser, with absolute values a reader can act on.
- Show losses as plainly as wins, and say where a comparison cannot be made instead of leaving it out.
- Make every number reproducible from one capture whose provenance the page states.
- Keep every claim within what the specification states and the run measured.

## Non-Goals

- Visual design: colours, decoration, typography, the exact narrow-screen layouts. Rules that change what a chart
  means (one unit per chart, shared axes, absolute values) are in scope; how it looks is not.
- Internal targets. The targets of [Strategy](../../strategy.md) stay there; the board shows current values and links
  to the targets from its method section.
- Ratios between entrants as charts or headlines. A ratio ("2.5× slower") does not say how fast anything is; ratios
  between entrants appear only as text in tables. The doubling wording of the scaling charts ("2× input → 2.0×
  time") describes one entrant's own growth, not a comparison between entrants, and is not such a ratio.
- A history of results across machines.

## Decisions

### 1. Readers and Questions

The board serves three readers: someone choosing a parser, a user deciding whether to keep SyntaxIR, and the project
itself. Each section's heading is the reader's question in plain words, not a technical term, and the section opens
with the chart that answers it. Tables are details under the chart.

- **Rejected:** sections by metric or by benchmark package (time, memory, units, doubling ratios), the shape of
  `RESULTS.md`. A table of growth slopes per case set and metric, for example, mixes three questions (normal growth,
  hostile inputs, SyntaxIR's own promise) and does not tell a reader what to learn from it.

### 2. One List of Entrants With Four Badges

Every page draws from one list of entrants. An entrant is one way of parsing: a framework, in one language and
runtime, in one variation, producing one output class. It carries four badges:

| Badge | Values |
|:--|:--|
| Framework | SyntaxIR, the Go standard library, pigeon, participle, and later ANTLR, tree-sitter and others |
| Language and runtime | Go, TypeScript on Node 24, a C core through cgo |
| Variation | For SyntaxIR: generated Go, the closure engine, the recursive and iterative bytecode VMs, the speed and size profiles, limits on or off, Bytes or CodePoints, default values, source information. For other tools: their mode |
| Output class | Matching only, syntax tree, typed values |

An output class is defined by what the result contains:

| Output class | What the result contains | Entrants, for example |
|:--|:--|:--|
| Matching only | Acceptance or rejection, and possibly a position (of the error or the end of the match); no tree or values | SyntaxIR `Recognize`, `json.Valid` |
| Syntax tree | A concrete syntax tree: a tree that follows the grammar's rules, with the source span and the kind of every node, for the whole input | SyntaxIR's default `Parse` with source information, tree-sitter, ANTLR parse trees |
| Typed values | Values shaped by user code or by the grammar's actions | SyntaxIR with actions and `ParseValue`, `encoding/json` `Unmarshal`, pigeon, participle |

SyntaxIR's syntax-tree entrant is compiled with source information (`compiler.WithSourceInfo()`, `-source-info`), so
that every node carries the rule that made it; its variation badge says so. A node's **kind** is that rule name for
SyntaxIR and the node type for tree-sitter and ANTLR. On a grammar that carries actions, the syntax-tree entrant is
the same grammar source compiled with default values as well (`compiler.WithDefaultValue()`, `-default-value`;
[Default Values](../../../spec/language/actions.md#default-values)), with the variation badge "default values", and
its typed-values entrant is that grammar compiled without either option. Default values drop the value actions and
declared rule types, so every rule returns the default node tree; predicates still run, and the rules whose values
predicates read keep their actions, so their nodes carry those values. One grammar source serves both entrants, and
no separate action-free grammar is written.

Page-wide controls filter and group the entrants by any badge and distinguish them in the charts by any badge; they
stay reachable from anywhere on the page and state what is ranked together. The page opens grouped by output class.
Filters hide rows; they never change ranks, ties or comparisons, which the board data computes over the headline
entrants of a class (Decision 5), whatever the filters show (Decision 9); labelled variants appear unranked beside them.

Variations are defined by the board's own table of configurations, not by a tool's self-description, and each
entrant's configuration and version are published with it.

- **Adopted** because the real reason two parsers are hard to compare is a different output, not a different
  language: SyntaxIR's Go and TypeScript, its generated code and its VMs, and the other tools then sit in one chart,
  and the output-class badge carries the difference that matters.
- **Rejected:** separate tables per language or runtime (a TypeScript table), which split the comparisons a reader
  wants into tables that cannot be read together.

### 3. The Board Page

The board page has these sections, in this order.

| Section | Question it answers | First view | Detail |
|:--|:--|:--|:--|
| Run | Which run are these numbers from? | The board version (its board commit), date, SyntaxIR commit, machine, toolchain, method (rounds, interval, A/A noise) and settings | Links to the board commit, its raw results and the method |
| Who is fastest? | Among parsers that produce the same output, who parses fastest, and with how much memory? | For one chosen grammar and input size: one card per output class, each with throughput bars (MB/s, higher is faster) on one shared linear axis from 0; a scatter of throughput against allocated bytes, both absolute, log–log | Per class: throughput, time per parse with its 95% interval, the comparison with the class's fastest as text, allocated bytes, allocations |
| Which other tools can we compare, and on what? | Where is a comparison possible today? | A grammar-by-tool matrix with these states: equivalent grammar; measured, equivalence not checked (the existing wedge grammars until they pass Decision 6); not yet measured (waiting for publication, Decision 10); grammar not written yet; no equivalent grammar. (Amended 2026-12-05: and reference, a standard-library parser of a related language or of another output, whose rows are reference rows; Decision 6.) | How a new grammar is made fair (Decision 6) |
| Does it stay fast as files get bigger? | On ordinary input, does throughput hold as the input grows? | One card per grammar, all entrants with an equivalent grammar overlaid: throughput against input size, log axes; a marker where an entrant was stopped or killed; under each chart, in words, what doubling the input costs ("2× input → 2.0× time") with a verdict, proportional or grows faster (noisy or undetermined where Decision 7 says so) | Fitted slopes per grammar and entrant for time, allocated bytes and peak memory; the input shape of each grammar and the source, licence and hash of real inputs |
| Can a hostile input blow it up, and does it stop safely? | Summary of the hostile-inputs page | Per tool, the hostile cases by growth class and by outcome (Decision 4) | A link to the hostile-inputs page |
| Does SyntaxIR keep its own promise? | Summary of the promise section | The number of controls that hold their predicted class | A link to the promise section of the hostile-inputs page |
| How quick is one small parse, and one edit? | What does a short input, the first parse of a process, and an edit cost? | Range plots per entrant: median and 99th percentile of a warm parse of a short input (µs); the first parse in a fresh process (ms); an edit and reparse in a large document (ms): SyntaxIR's Documents beside tools with an incremental reparse of their own, such as tree-sitter's, which is directly comparable on the terms of Decision 6, and tools without one shown as full reparses | The values per entrant |
| How much do you ship? | What does the parser cost in source, program size and download? | Per grammar and tool: generated source (KB), program size (MB), gzipped TypeScript (KB), with SyntaxIR's speed and size profiles side by side | The values; which tools generate nothing (participle's grammar is struct tags) |
| How these numbers are made | Can I trust and rerun them? | The method in a few sentences, with the continuation rule of the rounds (Decision 5) | The full method, the rerun command, and a link to the project's performance goals |

Every chart has one unit. Groups of bars in one unit that sit together share one axis (the same range and ticks), in
clearly separate cards; a chart that cannot share an axis with its neighbours (latencies in µs and ms; profiles that
differ by orders of magnitude per grammar) says why on its card. The leaderboard axis is linear from 0; the scaling,
scatter, latency and size charts are logarithmic with absolute values.

Throughput, not time per byte, is the scaling chart's measure: a flat line is proportional, a falling one slows down,
and the bound of Decision 7 is drawn as the slowest fall that still counts as proportional.

### 4. The Hostile-Inputs Page

One page holds everything about hostile inputs, with the comparison of tools first and SyntaxIR's own promise after
it, marked as SyntaxIR only.

| Section | Question it answers | View |
|:--|:--|:--|
| Per tool: how many cases blow up, and how they end | Which tool grows faster than its input on how many cases, and what happens then? | One chart for every framework and variation, SyntaxIR first: per tool, one bar of its cases by growth class in time (linear, polynomial with its degree, exponential) and one by outcome (completes, controlled stop, runaway, crash), on one axis of case counts. Below it, a matrix of case family against tool with the growth in time, the growth in memory and the outcome of each cell, and "–" where the tool has no equivalent grammar |
| Does it stop safely? | When a case goes wrong, what does stopping cost? | For a named case at a named size: time and peak memory at the end of the run per tool (at the stop for a controlled stop, at the external cap for a runaway); SyntaxIR's error message for the stop; the latency of a cancellation per tool |
| What does one hostile input do to each tool? | Where does each tool start to blow up? | Per chosen case, time and memory against input size for every tool with an equivalent grammar, log–log; a line ends where the tool stopped, was killed or ran out of budget, and the external cap is drawn |
| SyntaxIR's own blow-ups, plainly | Where does SyntaxIR lose? | The families where SyntaxIR stops by its limit, what the same cases do without limits (a labelled variant), what lies outside its conditions, and where its classifier is pessimistic |
| What does SyntaxIR promise, and is it kept? (SyntaxIR only) | What exactly is promised, and do the measurements agree? | The promise in the words of the specification and the proof status (Decision 8); the controls by predicted class against their measured growth in exact compute units, log–log, with a line of slope 1; a table of predicted and measured class per control set; the check of random grammars that the classifier calls Linear; the worst slopes of every case set |

Each case family names the parsing methods it targets (PEG and packrat; LL, LR, GLR; hand-written; SyntaxIR's own
mechanisms) and has a reproduction link to its grammar and input generator. The corpus includes families aimed at
SyntaxIR's own weaknesses (operator chains that restart their scan, missing-token insertion storms, long lines under
incremental edits) as well as at other tools', so that it does not select only cases that favour SyntaxIR.

SyntaxIR's limits-off build is published on this page as a variant labelled non-default, beside the default build,
and cancellation latency is published for every tool: the first shows what the limits prevent, and the second shows
losses as well as wins.

- **Adopted:** one page, because hostile inputs are one reader question (will this parser take my service down?),
  and the promise is SyntaxIR's answer to the same question.
- **Rejected:** a separate promise page, which splits one question in two; and exact compute units on the board page,
  which other tools do not have and which mean nothing there without the promise.

### 5. Preconditions of Every View

A view is shown only when all of these hold; otherwise it shows its frame with "not yet measured" or the specific
marker below, never a number from elsewhere.

1. **One capture.** Every number of a board version comes from one run: one SyntaxIR commit, one harness commit,
   one machine, one measurement window, all board parts in one capture. The exact measures (compute units, allocated
   bytes and allocations, sizes) come from the deterministic part of that same capture (Decision 9). (Amended
   2026-12-07: allocated bytes and allocations are counted, not exact; Decision 7, Memory.) Numbers from
   different runs are never mixed on a page, and a rerun of noisy rows never replaces rows of a board version.
   (Amended 2026-12-08: a capture resumes. It writes each finished process or run of a part to a journal, synced as it
   ends, under a manifest of what the part measures: the commits of SyntaxIR and the harness, the toolchain, the
   machine (its model, a host id, cores and memory) and the method's parameters. Each part carries its own manifest,
   in its journal and its results file, so a capture needs no manifest of its own. A capture that stops, by a crash, a kill, a lost window or lock or bad power, is run again
   and replays its journals, whose samples decide the rounds as they did, and measures only the rest, except the failures at the end of a journal, which may have stopped the part and are
   tried again, each retry replacing its failure, so that every value has one outcome; a journal of another manifest, another machine included, is refused. A timed part may resume in a later window only on the same machine with the same
   pins and parameters: its header lists every window that measured some of it, and its A/A control, interleaved
   with head in every round of every window, judges the part as a whole. A board version still comes from one
   capture.)
2. **A valid run.** The timed parts pass the timed method: not rejected by their A/A geomean, measured on mains power
   under the exclusive lock in a window, not with `-force`, on a clean checkout of a commit of SyntaxIR's `main`, in
   the rounds of the continuation rule for every timed value. A noisy row is shown as noisy and gets no rank. The
   single runs of the hostile part (Decision 7) are not timed values: they are labelled as single runs and never
   ranked or cited as timed medians.
   - **Continuation rule.** Every timed value takes at least 6 interleaved rounds with the A/A control arm. It takes
     more rounds, up to 20, while its interval is wider than 1% of its median, its A/A ratio exceeds the A/A limit,
     or, in a ranked contest, its interval overlaps a neighbour's where the A/A rule does not already make the two a
     tie. A value that reaches 20 rounds is shown as measured: noisy if its A/A ratio exceeds the limit, otherwise
     with its interval. The rule is fixed before the run, recorded in the provenance with the rounds each value
     took, and stated in the method view.

     (Amended 2026-12-06, from the first full capture.) A timed value is one row: a Go benchmark row, a
     TypeScript entry point on a workload, or a fresh-process rung of one entrant. A benchmark process runs, in each
     round, only its rows that still take one, so a settled row stops costing rounds while a slower row of the same
     benchmark continues.
     - *Futility stop.* A value whose interval is still wider than 3% of its median at round 6 stops there and is
       shown as measured with its interval. With 20 rounds the 95% interval of the median spans the 6th to the 15th
       order statistic, about 1.2 standard deviations of the sample, so a width of 1% is reachable within 20 rounds
       only when the run-to-run spread is below about 0.85% of the median. In the first capture, rows of the
       ranked Go benchmarks had a median robust spread of 0.44% (6% of them above 0.85%), while the hostile rungs
       under 1 ms had 9% to 21% and those between 1 and 10 ms had 3% to 7%: all of those took 20 rounds and stayed
       wider than 1%. An interval wider than 3% after 6 rounds marks such a value; the rounds after it only cost
       time.
     - *A/A sample.* Every ranked value runs in the control arm, so its A/A ratio and tie rule hold as stated. Of the
       unranked values, a quarter of each stratum runs in the control arm, chosen evenly over the stratum's sorted
       order: the rows of one top-level Go benchmark, the rows of the TypeScript part (all under `BenchmarkTS`, one
       stratum), or the rungs of one fresh-process entrant. The sample still
       estimates the stratum's noise for the part's A/A geomean, which is taken over the timed parse values with
       the control; a cancellation latency is judged alone (Decision 7). A
       value without the control has no A/A ratio of its own, takes no "noisy" marker, and supports no claim against
       another revision. (Amended 2026-12-06: head runs a Go benchmark's rows with the control in processes apart
       from its rows without it, the same processes as control runs, so that a row's process holds the same other
       rows in both arms; otherwise their heap, caches and code would bias head against control.)
     - *Hostile rounds.* (Amended 2026-12-08.) A timed hostile rung takes exactly 6 rounds, with the A/A sample of
       a quarter of each entrant's rungs as above. Hostile times are shown and never ranked, so further rounds would
       narrow no interval that a claim rests on, and in the first capture the hostile part took the largest share of
       the window, about 4000 s of 3 hours.
   - **Failures.** (Amended 2026-12-08.) A capture goes on past a failure. A process or run that fails, by a crash,
     a cap, an end other than its sweep run's or no results, is run once more; when the retry fails too, the value
     ends there without a time: a leaderboard row shows its time as failed, unranked, with why, and a timed rung is
     shown as its sweep's single run with the reason "timed-failed" and the failed run's outcome. A failed value
     supports no claim. Five failures in a row stop the capture, since they point at the machine or the build rather
     than one value, as do a lost window or lock, a power state that the window refuses (checked before every process
     or run), pins that drifted (the
     commit or state of either checkout), a journal that cannot be written and a runner that does not build; the
     stopped capture resumes.
3. **Safe defaults.** The headline value of each SyntaxIR entrant is the default configuration: compute limits on,
   spans on, the default position unit. Faster configurations (limits off, Bytes, other profiles) appear only as
   labelled variants.
4. **Ranking within an output class.** Ranks and the comparison with the fastest are computed only among the headline
   entrants of one output class on the same grammar and input: SyntaxIR's default configurations and the other tools'
   entrants. A labelled variant is shown beside them with its comparison with the fastest and no rank number, so a
   non-default build never takes a rank. A standard-library parser whose output differs from its class (no positions,
   tokens instead of a tree) is shown in that class as a reference row with no rank number, and its badge says what it
   leaves out.
5. **Ties within the noise.** A difference inside the A/A spread of either row is shown as a tie.
6. **Equivalent grammars.** Another tool appears on a grammar only with a grammar of its own that meets Decision 6,
   except the existing wedge rows, shown without a rank as "equivalence not checked" until they pass it (Decision 10).
   Where it has none, the view lists it with one of the explicit markers: "no equivalent grammar" or "grammar not
   written yet". A tool is never silently dropped.
7. **Absolute values, one unit per chart.** Ratios between entrants never form a bar or a headline.
8. **Losses shown.** Every row that meets these conditions is shown, whichever way it goes; there is no selection of
   workloads or sizes per entrant.
9. **Publication condition.** A view or column with a new result of another tool waits for the cross-tool
   publication condition (Decision 10).

### 6. Fair Grammars for Other Tools

A grammar for another tool counts as equivalent when:

1. it is written in that tool's own idiom, by hand, not translated mechanically from SyntaxIR, and its maintainers
   can propose changes to it;
2. a differential corpus of valid and invalid inputs shows that it accepts and rejects what SyntaxIR's grammar does;
3. its output is of the class it is ranked in (Decision 2), converted where needed, and for the syntax-tree class it
   meets the conditions below;
4. it runs on the same inputs, size ladders, caps and noise procedure as every other entrant.

The syntax trees of different tools are comparable without being identical. These may differ:

- which tokens appear: tree-sitter keeps anonymous tokens; its anonymous extras (whitespace, for example) make no
  nodes, while named extras such as comments appear as nodes anywhere in the tree. SyntaxIR leaves out discarded
  input (`-a`) and keeps every literal and character match as a string node;
- which rules fold into another node or make none: a SyntaxIR rule whose body is a single rule call returns that
  rule's node; a hidden rule without an action makes no node, its elements joining the caller's sequence, while a
  hidden rule or inline action that had an action still makes a node of its own under default values; `#atomic`
  collapses a subtree into one string node; a choice makes no node. tree-sitter inlines its hidden rules;
- the representation of nodes: handles into slabs, objects, or a compact tree read through cursors.

These must hold for every tool in the class: each rule match of the equivalent grammar that the tool's tree keeps is
reachable as a node with its source span, the folded rules are listed with the grammar, and the differential corpus
compares the named nodes and spans of the trees up to that list; the tree is built for the whole input; and the
measurement reads it back by one walk that visits every node and reads its kind and span.

The walk is inside the timed loop for every tool in the class. A tool may build its nodes lazily, materialising them
only when they are read; timing the parse without the walk would credit that tool with work that any user who reads
the tree pays, and the walk makes the measured work the same for every representation. The walk is the same minimal
visit for every tool, so its own cost is part of what each representation costs to use. Timing without a walk for
every tool was rejected because it compares different amounts of work; walking only lazy tools was rejected because
the line between lazy and eager representations is not sharp.

Edit latency compares tree-sitter's incremental reparse with a SyntaxIR Document built with default values and source
information, so that both keep a syntax tree of the same class. Both edit timings exclude the walk: a walk of the
whole tree after an edit costs in proportion to the document and would measure its size instead of the edit, and
both tools have built their trees by the time the reparse returns. The one-walk rule governs the parses that produce
a tree to be read in full; an edit's timing is of the update alone, for every tool alike.

For the typed-values class, the values are the result, and no walk is added.

Rejection is defined per tool for the differential corpus. A tool that returns an error rejects the input. A tool that
returns a tree for every input, such as tree-sitter, rejects it when the tree's root reports an error
(`has_error`). On the hostile page, *completes* for such a tool means that it returned a tree before the caps; the
cases whose trees contain errors are counted as such.

Other tools' grammars start with ANTLR, for which community grammars of Python and TypeScript exist and whose parse
trees are syntax trees. tree-sitter is ranked with SyntaxIR in the syntax-tree class. pigeon and participle carry "no
equivalent grammar" on the large grammars until writing one is worth it. All of this waits for the publication
condition (Decision 10).

(Amended 2026-12-05.) The Go standard library is the language's reference implementation rather than a grammar
written for the board, so its cells have their own evidence rule. On JSON and CSV, a public conformance corpus of
valid and invalid inputs (JSONTestSuite's parsing files; an RFC 4180 edge set of the harness) is run through each
standard-library parser of the grammar and SyntaxIR's generated Go parser, and their accept and reject are compared
per case. The cell is equivalent with that check as its evidence: the board publishes the corpus with its source,
revision and licence, the count of cases decided alike, and every case decided differently, which the cell and the
rows of those parsers show. A difference is shown, not hidden by dropping the cell. Differences on cases that the
language leaves to the implementation (JSONTestSuite's i_ files) keep the cell equivalent; a difference on a case
that the corpus decides, one that must be accepted or must be rejected, fails the check, and the parser is then
shown as a reference, unranked, with its differences. On Go, where no such corpus is
at hand, the evidence is that go/parser accepts every workload input. A standard-library parser of a related
language or of another output (encoding/xml's tokens; go/parser on arithmetic, which parses Go expressions) is in
the state "reference": its rows are reference rows without a rank (Decision 5.4), and it is not an equivalent
grammar.

Upstream grammars are used where they exist and meet these conditions; each tool's version, grammar source and
configuration are pinned and published. A case of the hostile corpus counts for a tool only with the same
differential check per case.

### 7. Measures and Verdicts

- **Throughput** is input bytes per second of the median time (MB/s, 10^6 bytes), on the input named in the chart's
  subtitle. Time per parse with its 95% interval stays in the table.
- **Size ladders.** Scaling is measured from 1 KB upward in doublings, at least five of them, per grammar, on one
  named input shape per grammar (generated from a fixed seed for the benchmark languages; real source files cut and
  joined at statement or definition boundaries for real grammars).
- **Real sources.** A source whose licence allows redistribution is stored in the bench repository with its hash and
  licence. A source whose licence does not may be used by reference only: the bench repository records its URL, its
  version (a tag or commit) and its SHA-256, the harness fetches it into a local cache and checks the hash before use,
  and the source is never stored in the bench repository or in published assets. The cutting and joining are done by
  the harness from the fetched files, so a rerun that fetches the same version builds the same inputs. When the
  source is no longer available or its hash differs, the harness refuses the grammar and its views show "not
  reproducible"; the page lists the URL, version and hash of every input used by reference.
- **Growth slope** is the least-squares slope of the logarithm of the increments of cost, c(2n) − c(n), against the
  logarithm of n, over the doublings of the ladder. An increment cancels any cost that does not depend on the input,
  as the doubling ratios of the deterministic metrics do, so no fixed part is estimated. 1.00 is proportional. An
  increment within the noise of its two points makes the slope of a timed measure noisy, and the view says so. A
  slope that uses a single run of the hostile part has no noise estimate for that point and says that it rests on
  single runs. The worst single doubling, the largest ratio of consecutive increments, is shown in the detail.
- **Verdict.** Under each scaling chart the board states the doubling in words and "proportional" or "grows faster"
  by a bound on the slope: 1.10 for time and peak memory, 1.05 for compute units and allocated bytes, and 0.10 for
  the cost of an edit against the document's size. The worst single doubling is shown in the detail against the
  ceilings of the complexity tests, and the method section states how the fitted slope differs from those tests'
  band on a doubling ratio (2^1.15 for a linear cost). (Amended 2026-12-05: a fit with fewer than two positive
  increments has no slope, and its verdict is "undetermined" instead; this happens when a series ends at a stop or a
  cap within its first rungs. Only a fit with a slope is called proportional, grows faster or noisy.)
- **Memory.** Allocated bytes (exact, with the collector off) are the main memory measure; peak RSS of a fresh process
  is shown beside it as a value of the named machine. (Amended 2026-12-05: on a scaling rung that the timed method
  measures, each run parses once and then repeats the parse for a fixed time, so its peak RSS is the warm process's
  peak over the first parse and its repeats; a single run's peak is that of one parse. The method section says so.)
  (Amended 2026-12-06: a warm run holds the previous parse's garbage while the next parse builds its own, and the
  collector lets the heap grow to about twice what it kept live, so a warm run can reach twice the sweep's peak; in the
  first capture a rung of 2.4 GB in the sweep reached the 4 GB cap warm. A scaling rung is timed only when its sweep
  peak is at most half the memory cap; a larger one is a single run.)
  (Amended 2026-12-07: allocated bytes and allocations are counted, not exact. With the collector off and no
  collection during the measurement, two processes of one build and input still count slightly differently: about
  one parse in a hundred deviates, typically by 1 to 3 allocations and tens to hundreds of bytes, as a library fills a
  cache in one process and not in another or a map grows differently under its per-process random seed; the largest
  difference observed was 6 allocations and 43 KB (0.6%), when a map took one more table. No setting of the toolchain
  fixes either. The board gives these values a kind of their own, counted, beside timed, single and exact, and the
  method section states the observed spread, which does not move a verdict at the bound of 1.05. Each row and rung is
  counted once, in a process of its own; a tenth of them, chosen by a hash, are counted twice, and the two counts
  agree when their allocations are within max(16, 1%) and their bytes within max(64 KiB, 1%), 1% of the larger
  count. Counts that do not agree fail the capture. Compute units and sizes stay exact. A rung's count comes from a count run beside the
  sweep's run, which keeps the collector on so that its time, peak and outcome are unchanged; a count during which
  the collector ran is not clean, and a scaling series' allocated bytes end before its first rung without a clean
  count.)
  (Amended 2026-12-08: counts that do not agree, or a count run that fails, are taken once more; after its retry,
  a failed outcome, and the capture goes on: a leaderboard row shows its allocations as failed, with why, and a
  scaling series' allocated bytes end with a failed point that says why. Near the memory cap one count of a rung can collect and the other not:
  that count is not clean, as any count during which the collector ran, and is not taken again.)
- **Machine independence.** Compute units, allocated bytes and allocation counts are the same on every machine with
  one toolchain and target; times and peak memory belong to the named machine. The page says which is which.
  (Amended 2026-12-07: allocated bytes and allocations do not depend on the machine but vary slightly between
  processes; see Memory.)
- **Outcomes of a hostile case**, recorded separately from growth; each run has exactly one:
  - *completes*: the tool returns a result (success or an ordinary syntax error) before either external cap;
  - *controlled stop*: the tool returns an error from its own limit (compute, depth, memory) before either cap, a
    clean error that names the position; time and peak memory at the stop are recorded;
  - *runaway*: the harness kills the process at an external cap, the wall-clock cap (a hang included) or the memory
    cap; time and memory at the cap are recorded;
  - *crash*: the process ends abnormally by itself before either cap: a panic, a stack overflow, an out-of-memory
    failure or kill by the system, or a signal.
- **Hostile measurement.** The hostile part first runs an outcome sweep, one run per rung of each case's ladder,
  which records every run's outcome and its time and peak memory at its end. It then measures by the timed method
  the rungs that completed within 1 s in the sweep, and no less than 50 ms (amended 2026-12-06, 2026-12-08). A rung
  above 1 s or below 50 ms, and a run that ended at a stop or a cap, is a single run: it is shown with no interval and no A/A ratio, labelled as a single run, and never ranked or cited as a
  timed median; a growth class or fit that rests on single runs says so.
  (Amended 2026-12-06.) A parse below 10 ms in a fresh process is dominated by the cold state of the process: in
  the first capture those rungs varied by 3% to 21% from run to run and none settled within 20 rounds. The hostile page
  compares outcomes and growth, which single runs show; the timed value of a sub-10 ms rung added no claim.
  (Amended 2026-12-08.) The floor is 50 ms: in the first capture, process start and exit took 44% of the hostile
  part's timed wall, most of it on the short rungs, whose times, like those under 10 ms, show nothing that their
  single runs do not. With the 6 fixed rounds this halves the hostile part, to about 2000 s.
  (Amended 2026-12-06.) Every single rung of the hostile and scaling pages says why it is one: it ended without
  completing, its sweep parse was slower than 1 s or, on the hostile corpus, faster than 50 ms (10 ms before
  2026-12-08), or, on a scaling ladder, its sweep peak was above half the memory cap, or its timed run failed on its
  try and its retry (amended 2026-12-08). The method section states these limits and the preparing
  parse below, and the board's validator checks each reason against the rung's values.
- **Parser preparation.** (Amended 2026-12-06.) A run of one parse first parses the empty input with the case's
  options, untimed, and records that time beside the run. A SyntaxIR parser builds the program of its backend on its
  first parse, about 90 ms for the Go grammar on the VMs, so the first capture's single runs timed the build with the
  parse, and its small Go-grammar rungs on the VMs measured the build. The time of a run is that of the parse; the
  first parse of a process, which includes the build, is the latency board's first-parse value. A single run's time is
  thus the second parse of its process, and the build's time is recorded as `prepareNs`.
- **External caps** apply to every entrant alike, enforced by the harness per process: 10 s of wall time, 4 GB of
  memory, and inputs up to 64 MB, which keeps every runaway within the machine's memory budget for one heavy job.
- **Cancellation latency** is measured in runs of its own: the time from cancelling the parse's context to the parse
  returning. A tool that takes no context, or does not return before the wall-clock cap, is shown as not honouring
  cancellation.
  (Amended 2026-12-09: a cancellation latency runs with the control arm and is judged by its own A/A ratio alone:
  further than 1.5% from 1 it is noisy, shown as such, and supports no claim, and it does not enter the part's A/A
  geomean, which is over the parse times. A latency is a sub-millisecond time of how a parse returns, not of how fast
  it parses, and can fall in more than one mode: in the first capture one entrant's latencies fell near 0.15 ms or
  near 2 ms, the medians of head and control landed in different modes, and that one value took the hostile part's
  geomean past the limit while its parse times agreed within 0.3%. A saved part may be judged again by a later
  harness without measuring anything: its runs and pins stay those of the harness that measured it, and its header
  names the harness that judged it.)
- **Growth classes** are linear (slope within the bound), polynomial (with the degree) and exponential (the doubling
  ratio itself grows), for time and memory separately. A case can grow quadratically and still stop cleanly.

### 8. Honest Claims

- The promise section quotes the table of classes of
  [Classification](../../../spec/runtime/parsing.md#classification) at the pinned commit, as it stands there:

  | Class | Promise |
  |:--|:--|
  | Linear | Every parse from the start rule has a cost of at most c · (n + 1) |
  | Linear given an environment bound | Every parse has a cost of at most c · K · (L + 1) · (n + 1) |
  | Polynomial of degree k | None; an estimate of a bound |
  | Unknown | None; the classifier cannot bound the cost |
  | Exponential | None; an estimate |

  Only the first two classes are promises; the others are estimates or no bound. The promise bounds
  [Cost](../../../spec/runtime/parsing.md#cost), counted in compute units, not time; the page states what the
  specification says of time and memory in terms of that cost, and the conditions of
  [Conditions for Linear Cost](../../../spec/runtime/parsing.md#conditions-for-linear-cost), which are sufficient, not
  necessary. The compute limit stops what no promise bounds. The page never states or implies linear time for every
  grammar.
- The proof status is taken from the introduction of [Linear Cost](../../../spec/proofs/linear-cost.md) at the pinned
  commit, including the lemmas that are outlines and the open steps. Until they close, the page says that the
  promise rests on the checks it shows.
- Real grammars that the classifier does not prove Linear are measured, not promised; the page says so where they
  appear.
- Headings speak of cost growth, not of linearity, outside the promise section.
- Exact compute units appear only in the promise section, as the machine-independent check of the promise; other
  tools have no units.
- No claim is made from a row that fails Decision 5.

### 9. Data Flow: From a Run to the Site

```mermaid
flowchart LR
  A["Reference machine<br/>window + exclusive lock"] -->|"cmd/timed, all board parts,<br/>one SyntaxIR commit"| B["results/ in syntaxir/bench<br/>raw files + provenance headers"]
  B -->|"board build"| C["board.json,<br/>figures.json, manifest"]
  C -->|"publish (checks validity)"| D["One signed commit<br/>of the board branch"]
  D -->|"pin: commit + manifest SHA-256,<br/>quoted figures"| E["site/benchmarks.json<br/>in SyntaxIR"]
  E -->|"site build: downloads the pinned commit,<br/>checks every file against the manifest"| F["Board pages,<br/>drawn at build time"]
```

- **Who runs it.** A maintainer with the owner's authorization for a measurement window, on the reference machine,
  with `go run ./cmd/timed` of syntaxir/bench against a clean commit of SyntaxIR's `main`, all board parts in one
  capture. Shared CI runners never produce board data.
- **Result files.** Each part writes its raw results with the provenance header that exists today, extended with the
  versions and configurations of other tools and the hashes and licences of the inputs. Rejected and invalid parts
  never become board data.
- **Deterministic part.** A new part of the harness measures the exact measures in the same capture, through the
  public surface: allocated bytes and allocations of each Go entrant with the collector off, and the exact compute
  units of each SyntaxIR entrant (`WithComputeReport`), at every point of the size ladders and of the hostile corpus.
  (Amended 2026-12-07: the allocation counts are counted, not exact, as Decision 7, Memory, says; the hostile corpus
  records them in its sweep's raw results without a board field.) It writes them to `results/` with the same
  provenance. It needs no window, but a board version takes it from the
  capture of its run, so its toolchain and commit are those of the times beside it. The main repository's
  `bench/metrics` stays the landing gate and is not a source of board data.
- **Board data.** `render` writes a versioned `board.json` from `results/` alongside `RESULTS.md` and `figures.json`
  (amended 2026-12-06: `board build` writes `board.json` from the capture and computes `figures.json` from
  `board.json`; there is no `RESULTS.md`, Decision 12):
  the run and its provenance; the entrants with their badges, versions, configurations and reproduction commands; the
  coverage of every grammar and tool with its marker; and every series a view draws, with the median, interval, A/A
  spread, noise flag, outcome and verdict of each point. All statistics, ranks, ties, verdicts and markers are computed
  there, by tested code in syntaxir/bench; the site computes none and only draws what the file states. The file carries
  a schema version.
- **Publication.** Publishing a capture checks that the capture meets Decision 5 (one SyntaxIR commit, no rejected or
  invalid part, the rounds of every timed value that did not fail (amended 2026-12-08; Decision 5, Failures), clean checkouts of SyntaxIR and the harness), that its power verdict
  is valid,
  that `board.json` and `figures.json` are generated from exactly the capture's raw files, that the
  measured SyntaxIR commit is on `main` of its remote, and that the harness commit is pushed. A valid capture then
  becomes one signed commit of the `board` branch of syntaxir/bench (Decision 11): those three files, the raw result
  files and a manifest. The manifest records the schema version of `board.json`, the SyntaxIR and harness commits,
  and the SHA-256 of every other file of the commit. Publication refuses a capture that fails any check and writes
  nothing for it; it never rewrites the branch.
- **Building harness** (amended 2026-12-09). A board is built by the harness that measured its capture or by a clean
  later commit of it. The building commands are apart from the measuring ones, and the measuring files are derived,
  not listed: every file of a package that a measuring command depends on, test files aside, and every file outside
  the harness's packages (its other modules, its scripts, its module files), so a file added later counts too. A
  later harness that changed a measuring file refuses to build unless the build names that file as accepted. A
  board built by a later harness records in its `results/results.txt`, after `harness-sha`, the building commit
  (`built-by`) and each accepted file with its diff stat (`built-by-accepted`), so that a reader can check that none
  changed what was measured.
- **Pin.** For the board, the main repository holds only the code that draws the pages and the pin. `pin` writes
  `site/benchmarks.json`, which names the repository, the board commit by its full 40-digit hexadecimal SHA-1 and the
  SHA-256 of that commit's manifest, copies the commit's `figures.json` to `site/figures.json`, the figures that the
  prose of the documents quotes, so that the site tests check every quote offline, and updates the quoted figures, in
  one commit. The copy is not a data source for the board. The main repository holds no measurement data.
  Publication can run `pin` against a SyntaxIR checkout in the same step, so that publishing a capture also prepares
  its pin commit, which is then reviewed and landed like any other commit of the main repository.
- **Site build.** A build downloads `manifest.json` of the pinned commit and checks it against the pinned digest. It
  refuses a manifest that lists an absolute path, a path with a `..` element or the same path twice, or that lacks
  `board.json` or `figures.json`. It then downloads from that commit exactly the paths the manifest
  lists, and nothing it omits, checks each file against the manifest's digest and `board.json` against the schema
  version, fails on any mismatch rather than drawing unchecked data, and draws the pages at build time; the Run
  section states the board commit, the manifest's digest and the measured commits. The pinned digest makes the check
  independent of how the files are downloaded. A build with `-benchmarks=false`, for builds without network
  access, draws the pages' frames with a link to the board. The site supports one schema version per commit.
- **Reproduction.** Every view states the SyntaxIR commit, the harness commit and the command that reruns it: the
  harness with `-main` set to SyntaxIR's repository and `-head` to that commit, and the parts and grammars of the view.
  The raw files are in the board commit. Exact measures reproduce on any machine with the stated toolchain and target;
  times reproduce only on a machine of the same kind. (Amended 2026-12-07: allocated bytes and allocations are
  counted, not exact: a rerun counts them again, and two counts of one parse agree within max(16, 1%) allocations
  and max(64 KiB, 1%) bytes, 1% of the larger count, as Decision 7, Memory, states.)
- **Qualifying runs.** Only a full capture of every board part at one SyntaxIR commit, with every part valid and
  every timed value measured in the rounds of Decision 5, becomes a board version. Rejected: exact measures or sizes
  from another commit; reruns of noisy rows replacing rows, which stay local evidence. (Amended 2026-12-07: the
  allocation counts, which are counted, not exact, also come only from the capture's own commit.)

- **Rejected:** board data committed to the main repository, which puts measurement churn in its history and in
  generated-file checks; fetching board data in the reader's browser at view time, which needs cross-origin access
  and draws charts that the site's link and page checks never see; a board site built from the bench repository,
  which would split the site's navigation, search and link checks; a statistics step in the site, which would put
  method code in two repositories; a site build that follows the branch's latest commit instead of a pin, which
  would let the published pages change without a reviewed commit of the main repository and make a build depend on
  when it runs.

### 10. Staged Publication

The board's views are published in stages; each stage needs its own preconditions, not the next stage's.

| Stage | Views | Needs |
|:--|:--|:--|
| 1 | The first board, for SyntaxIR and, where an equivalent exists, the standard library: Run; the coverage matrix; the leaderboard of SyntaxIR's entrants, the standard library's reference rows and the existing wedge benchmarks (pigeon, participle on calculator, filter and JSON, typed values), as the existing harness measures them; scaling; the hostile-inputs page with the outcome of every run; latency (short input, first parse, Document edit); SyntaxIR's sizes; the promise section; method | A valid timed capture on the reference machine with every part of these views at one commit: size ladders for time and peak memory, the hostile corpus with outcome recording under the external caps, the latency parts, the deterministic part and the random-grammar check |
| 2 | Comparison across board versions on the same reference machine | Two or more board versions of one machine class in a schema version that the site reads |
| 3 | Every new result of another tool, on every view: other tools' sizes, pigeon and participle on the size ladders, the hostile corpus and latency, and new tools and grammars, among them tree-sitter and ANTLR in the syntax-tree class and tree-sitter's incremental reparse beside SyntaxIR's Documents | The cross-tool publication condition, equivalent grammars by Decision 6 |

Until a stage is published, its frame shows the explicit marker of its state, so the page never implies that a missing
tool or view does not exist: on the first board, every view lists the results of stage 3 as "not yet measured". The
publication condition limits other tools' new results; it does not hold back SyntaxIR's own views, including those
that show where SyntaxIR loses. The standard library is the reference SyntaxIR is measured against, not a competitor,
so its rows go with SyntaxIR's.

The **cross-tool publication condition** is met when SyntaxIR's rows against the Go standard library meet their
targets in the Credibility column of [Strategy](../../strategy.md), and the owner then gives an explicit go-ahead.

The first board includes the existing wedge benchmarks, measured again with the existing harness since no wedge numbers
are released yet; that is the extent of other tools' results before the publication condition. Every new result of
another tool waits for it. The wedge rows carry their actual equivalence state: until a wedge grammar passes the checks
of Decision 6, its cell of the coverage matrix and its rows say "equivalence not checked", and the board does not
present them as equivalent grammars.

### 11. Versioning and Retention

- **Board versions.** Every valid capture is a new board version: one signed commit of the orphan branch `board` of
  syntaxir/bench, which shares no history with the repository's `main`. The commit's tree holds that capture only, at
  fixed paths: `board.json`, `figures.json`, the raw result files under `results/`, and `manifest.json` (amended
  2026-12-06: no `RESULTS.md`, Decision 12).
  Its parent is the previous board version, so the branch's history is the list of every published capture, in
  order, each retrievable by its commit.
- **Append only.** Publication adds a commit on top of the branch and pushes it as a fast-forward; the branch is never
  force-pushed, rewritten or pruned, so a pinned commit stays available and its digests never change. A capture that
  fails a check of Decision 9 never becomes a commit.
- **What the site shows.** The site shows the board version that `site/benchmarks.json` pins. A new capture appears on
  the site of `main` with the pin commit that names it, a reviewed commit of the main repository; the documents of a
  SyntaxIR release show the board version pinned at its release commit.
- **Release boards.** For each SyntaxIR release, a board version measured at the release's code is pinned: the
  measured commit is the parent of the pin commit, which differs from it only by what `pin` writes, and the SyntaxIR
  release is tagged on that pin commit. Until the SyntaxIR release is published, a later valid capture of the same
  commit may be pinned instead, and the pin is then redone. When the release is published, the board commit it pins
  gets a signed tag `board-<SyntaxIR version>` in syntaxir/bench (for example `board-v0.4.0`), so a release's board is
  found by name; the tag is never moved. The `board-` prefix keeps these tags apart from the `results-vN` tags of the
  earlier GitHub releases.
- **Quoted figures.** The prose of the main repository quotes the figures of the pinned board version, the one the
  pages draw, so the pages and the quotes always state one capture. Each figure is computed from the rows of
  `board.json`; a figure over rows that the board does not show has no source and is not quoted.
- `results-v1` and `results-v2`, the GitHub releases of `release`, predate the timed method and limits-on measurement
  and are not board versions; the first pinned board version replaces their pin, and the board branch replaces the
  release assets as the way results reach the site. The harness no longer makes such releases.
- The board's schema version changes only with a site change that draws it. Board versions of an older schema stay
  readable through their raw files; a comparison across board versions (stage 2 of Decision 10)
  reads only versions of a schema version the site supports.

- **Adopted** because a branch keeps every capture with its provenance, so later views can compare captures; the
  commit SHA names the data exactly, and signed commits record who published each capture.
- **Rejected:** one GitHub pre-release under a fixed tag whose assets each valid capture overwrites, which keeps no
  history and leaves mutable assets whose integrity rests only on a manifest stored beside them; a GitHub release
  per capture, which spreads the history over release assets that the repository's history does not order; committing
  captures to the bench repository's `main`, which mixes measurement data with the harness's history; a Cloudflare R2
  bucket, which adds a second account and credential to the pipeline and a store outside the repositories'
  visibility; a board version per milestone, which would leave the site behind the code between milestones.

### 12. Relation to the Benchmark Results Page

(Amended 2026-12-06; the decision as first accepted kept `RESULTS.md` as the full tables of every measured row.)

The board replaces the benchmark results page. A board version has no `RESULTS.md`, and the harness renders none
and commits no results to the bench repository's `main`. The timed parts measure only the rows that a board view
shows: of SyntaxIR's `bench` package, `BenchmarkParse`, `BenchmarkRecognize` and `BenchmarkDocumentEdit`. The
short-input and first-parse latencies come from the smallest rung of the scaling ladders, which every entrant runs,
and the cost of the compute limits is shown by the limits-off variants. The other benchmarks of the `bench` package
(streaming, the control modes, the logical units, the adoption paths and the rest) remain SyntaxIR's own development
measurements, run with `go test -bench` and `benchstat` as `docs/performance.md` describes; no board view and no
quoted figure rests on them.

Each part of the old results page has one replacement:

| Use | Replacement |
|:--|:--|
| The full tables of every measured row | The board pages, and the capture's raw files under `results/` of the pinned board commit |
| `figures.json` for the quoted figures | Computed from `board.json` by `board build`; the figures over rows the board does not show are retired, and the documents that quoted them state the comparison without a number |
| The site's results page `docs/benchmarks.md` | A page that links to the board and to the pinned board commit's raw files |
| `go run ./cmd/timed render`, `release` and the `results-vN` releases | `board build`, `board publish` and `pin` of a board commit |

- **Adopted** because a second rendering of the same capture duplicated the board's numbers in another layout, kept
  rows that no reader question asks about, and timed them in every capture: under the continuation rule the go part's
  other benchmarks took about two thirds of its time. Raw files keep every measured value for a reader who wants it.
- **Rejected:** keeping `RESULTS.md` beside `board.json` in each board version, which keeps the duplicate layout and
  the cost of timing rows no view shows; keeping the whole `bench` package in the capture at a fixed 6 rounds without
  the control, which still costs about 2,000 s a capture for numbers no view draws.

## What Is New and What Exists

| Part | Exists | New |
|:--|:--|:--|
| Harness parts `go`, `gen`, `ts`, `matrix`, `wedge`, `size`, `settings` | Yes | Peak memory and time on size ladders; equivalence and coverage records for other tools |
| Timed method, provenance headers, power and window checks | Yes | Tool versions, configurations, input hashes and licences in the headers |
| Exact compute units, allocated bytes and allocations (amended 2026-12-07: the board's allocations are counted, not exact; Decision 7, Memory) | In the main repository's `bench/metrics`, as a landing gate whose reports are not kept | A deterministic part of the harness in the board's capture, written to `results/` |
| Hostile-input corpus across tools with growth and outcome per case | No (the complexity controls cover SyntaxIR in exact units, three sizes each) | The corpus, its families and generators, external caps, outcome classification, cancellation latency |
| `render` of `RESULTS.md`, `figures.json` | Yes | `board.json` with its schema, and `figures.json` computed from it; `RESULTS.md` retired (Decision 12) |
| `release`, `pin`, `site/benchmarks.json` | Yes, for two assets of a GitHub release of the bench repository | Publication of each valid capture as a signed commit of the `board` branch with its raw files and manifest; the one-run check of Decision 5; a pin of a board commit and its manifest digest; tags of release boards |
| Site rendering of the results page from the pinned release | Yes | The board and hostile-inputs pages drawn from `board.json`, with the page-wide badge controls |
| Quoted figures in the documents | `<!-- fig:NAME -->` markers checked by a site test against `site/figures.json` of one pinned release | The same markers, checked against the `figures.json` of the pinned board version |
| Coverage of grammars by tools | No | The coverage matrix and its states, recorded with the equivalence evidence |
| Short-input, first-parse and Document edit-latency benchmarks | In `bench`, no timed results yet | Timed results; other tools' equivalents |
| Real-source inputs for Python, DuckDB SQL and TypeScript | Hand-written fragments repeated | Redistributable sources in the bench repository; others by reference, fetched and hash-checked by the harness |

## Consequences

- syntaxir/bench gains the ladder, hostile, latency and deterministic parts, the board renderer and schema, the
  `board` branch with publication to it, and the stricter check. Its README describes them.
- The site gains the two pages and their renderer, and its build reads the pinned board commit; a valid capture is
  shown on the site after its pin commit lands on `main`. [Website Maintenance](../../site.md) documents the pin and
  the offline build.
- The board branch grows by one capture per published board version and is never pruned.
- [Performance](../../performance.md) gains the measures and verdicts of Decision 7 and links the board.
- The first board version needs a full timed capture on the reference machine; until then the board shows its frames
  and no numbers.
- Every published loss stays visible across later versions as long as the row is measured.

## Alternatives Considered

- **Keep `RESULTS.md` as the only page and add charts to it.** It is generated per backend table and has no entrant
  list, output classes or coverage markers; charts on it would inherit its organisation by metric.
- **A board site served from the bench repository.** It would keep the whole pipeline in one repository, but split the
  site's navigation, search and link checks (Decision 9).
- **Publish cross-tool views now, with a caveat.** The publication condition is a rule of the project; a caveat does not
  change what a reader takes from a chart.
- **Ratio-based headlines and target lines.** A chart of ratios to a target mixes measures of different scales in one
  axis, which invites misreading, and targets are the project's, not the reader's.

## Open Questions

No open questions remain.

## Limitations

This record specifies views that the current pipeline cannot produce; each needs the work named in "What Is New":

- time and peak memory on size ladders of five or more doublings, and the fitted slopes and verdicts built on them
  (today: one size for time; three sizes for units and allocations);
- the hostile corpus of case families across tools, outcome classes, external caps, the cost to stop and cancellation
  latency (today: SyntaxIR's complexity controls in exact units only);
- the random-grammar check of the promise section as a published count;
- other tools beyond pigeon and participle, other output classes than typed values in the wedge, and wedge inputs
  beyond 128 KB;
- real-source ladders for Python, DuckDB SQL and TypeScript;
- timed results of the short-input, first-parse and edit-latency benchmarks, and their equivalents for other tools;
- allocations of TypeScript entrants, whose heap is not deterministic, shown as not measured;
- whether a limits-off SyntaxIR build honours cancellation, which the measurement must establish before the page
  states anything about it.
