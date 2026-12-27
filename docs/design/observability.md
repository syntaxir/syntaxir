# Observability

> [!WARNING]
> This page describes the target architecture. The code may still differ from it.

Tracing, profiling, explanations and compute limits are part of every backend: each one that runs a parse can report
what it did, through one model of events and profiles. This page explains that model, how it is shared across the
backends and what it costs. The user-facing contract is [Observability](../../spec/runtime/observability.md); the
architecture as a whole is in [Architecture](architecture.md).

## The Event and Profile Model

The model of events and profiles lives in the `instrument` package of the runtime. It holds the trace function with its
enter, exit and skipped events, the rule filter and the depth limit, and the per-rule profile (calls, time, exact
Examined and Wasted). The engine and the generated parsers implement it with the same types and the same meaning, and
the command-line tools `explain`, `trace` and `profile` are built on it.

## Passes

A parse with recovery enabled runs a strict pass and, when that fails with a syntax error, a recovery pass
([strict-first recovery](../../spec/runtime/parsing.md)). Observation names the pass of what it reports, with
`instrument.Pass` (`PassStrict`, `PassRecovery`; `"strict"` and `"recovery"` in JSON and in TypeScript):

- **Trace events.** `TraceEvent.Pass` is the pass of the call. The events of the strict pass come first, then those of
  the recovery pass, and each pass starts with its own call of the start rule. A parse without recovery enabled, or
  one whose strict pass succeeds, has strict events only.
- **Profiles.** A `Profile` keeps its totals and rows and, beside them, the same counts for each pass, which
  `ProfileSnapshot.Passes` returns in the order of the passes. The counts of the passes add up to the totals, except
  `Repeats` and `MaxEvals`: an evaluation in the recovery pass at a position where the strict pass evaluated the same
  rule is no repeat, as the recorder forgets the evaluations of a pass when the next one starts. `Parses` counts the
  parses once, by the start rule of their strict passes; the `Parses` of a pass counts the parses that ran it.
- **Limit stops.** `LimitError.Pass` is the pass that a limit stopped, for every kind of limit, and the message of a
  stop in the recovery pass ends with `, in the recovery pass`. A stop before the parse starts, such as an input over
  the `Input` limit, names the strict pass. The memory stop of a reader parse that gave up the input it kept for its
  recovery pass, which stops that pass before it starts, names the recovery pass. Its `Limit` is `Memory`, its `Used`
  the count when the parse released the input, and its `Requested` the increase in the count since the previous
  check, which found it within `Memory`.
- **The compute report.** `WithComputeReport` takes a `*runtime.ComputeReport` (`ParseOptions.ComputeReport` in the
  engine) with `Units`, the total that the compute limit counts, and its split, `StrictUnits` and `RecoveryUnits`.
  The units counted until the recovery pass starts are the strict pass's. A parse that runs no recovery pass reports
  all its units as `StrictUnits`, and a parse rejected before it starts reports zeros. The TypeScript `ComputeReport`
  has `units`, `strictUnits` and `recoveryUnits`.

The driver of the passes sets the labels. In the engine, which runs the passes for the closure and both bytecode
backends, in its batch parses, its streams and its Documents, the parser of each pass and the `state.BudgetControl` of the parse
carry the pass: the parser's for its events, the depth limit and the input limit, the control's for the compute and
memory limits and the split of the report, which the control takes when the recovery pass starts (`StartRecoveryPass`).
The libraries of the generated parsers keep the pass the same way: `Parser.startRecoveryPass` in the Go library and in
the TypeScript library, which the driver of the passes calls, labels the events and stops that follow and splits the
report at the count it holds. A parser whose driver calls neither reports a strict pass alone. The command-line tools
show the passes: `sxir trace` prints the calls of the recovery pass after a line `recovery pass:` and the pass of each
JSON event, `sxir profile` prints the calls of each pass when a recovery pass ran and the passes in JSON, and `sxir
explain` explains the error of the strict pass by the calls of the strict pass, marking those in which a `#recover` of
the recovery pass recovered from it, and the recovered errors that follow it by the calls of the recovery pass.

## Shared Across Backends

- **Two passes.** A parse that recovers runs a strict pass and, when that fails, a recovery pass
  ([Strict-First Recovery](../../spec/runtime/parsing.md#strict-first-recovery)). Both are observed, and a trace
  event, a profile row and every `LimitError` name their pass. The compute report gives the units of each.
- **The same meaning.** Observation never changes what the parser accepts or returns. A trace or a profile describes the
  parse that happened; it does not select another parse.
- **The cost when it is off.** A parser that is not observed pays a single predictable check per observation point.
- **Specialization, not a second code path.** Generated code gets the same features through specializations of the Exec
  stage for the features of a build, so the plain build stays free of them. The ordinary, budget-controlled, observed
  and Document variants of a mechanism are specializations of one composition.
- **Limits keep the order of what is observed.** No check of a limit moves or merges across a trace event, a stream
  delivery, a callback of the caller or a commit, so a parse that a limit interrupts has reported exactly the events,
  deliveries and commits that come before the check that stopped it.
- **Failures carry the same information.** A failure in a trace event carries the same syntax error that the parse
  returns, so a traced failure and a plain failure can be compared.
