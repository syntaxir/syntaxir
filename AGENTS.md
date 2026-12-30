# SyntaxIR

A Go parser framework with an extended PEG grammar language (Go 1.27.1). Read on every task.
Start with the `onboarding` skill; use `documentation`, `performance`, `backlog`, `zerosite`
and `team-workflow` when they apply.

## Layout

A test (`internal/testing/archtest`) fails when a path in backticks here does not exist.

- `spec/` normative specs; `docs/` guides, `docs/design/` (as implemented),
  `docs/design/records/` (decisions), `docs/optimizations/`, `docs/development.md`.
- Public packages: `pkg/compiler/`, `pkg/runtime/` and its subpackages (VM, generated-parser
  library, input, values, instrumentation, schema, query), `pkg/bytecode/`, `pkg/grammar/`,
  `pkg/lint/`, `pkg/sample/`, `pkg/editfuzz/` (release layout:
  `internal/testing/archtest/layout_test.go`).
- `internal/` implementation; `cmd/sxir/` CLI; `testdata/grammars/` corpus; `bench/`; `site/`
  (own Go module); `hack/` and `.agents/scripts/` scripts. Ready-made parsers: the separate
  alpha-parsers repository.

## Work

- Work in a git worktree on a `feat/*`, `fix/*`, `perf/*` or `docs/*` branch, never in the
  root checkout. Scratch goes in untracked `.scratch/`.
- Generated files come only from their generators.
- Update affected specs and guides with the code (`spec/bytecode/README.md` for VM changes).
  Docs and comments are English; reader-facing docs carry no chat history, backlog labels or
  issue numbers.
- Unspecified language semantics: check `docs/design/records/` and the issues, then ask the
  owner with alternatives and a recommendation, and wait before dependent work.
- High-impact changes need review by a reviewer independent of the worker.

## Checks

`hack/gate.sh [--base REV] LEVEL` stops at the first failing step and checks `REV..HEAD`, so
commit first. `docs`: docs, spec, site, skills. `code`: Go changes. `engine`: `code` plus the
long tier, generation, alpha-parsers (needs a checkout:
`SXIR_ALPHA_PARSERS`) and, when the affected packages include the engine, the reference build. `full`: the long tier of the affected packages; `all`: the whole tree in the long tier, for a release.
`auto` picks `docs`, `code` or `engine` from the changed paths and the generator's dependencies, and
falls back to `docs engine` when it cannot tell.
The gate runs only what the change can affect and lists each step it leaves out. A lane gates at
`docs` for documentation only, and at `code` for Go changes, plus the long-tier tests of the
packages it changed. Two or more branches that land in one train need neither of their own: the
train's gate runs once on the combined tip, and its long tier once on GitHub Actions
(train.sh actions), where it must pass before the landing. Each branch must be reviewed, pass the
default tests of the packages it changed, and cost no more instructions than main. If a combined
run fails, find the branch at fault and take it out. `engine`, `full` and `all` run only in a
landing train (run-gate.sh refuses them elsewhere). A mechanical rewrite (a rename, a formatting
pass) is checked by its invariants instead of a full run: build and vet under every build tag,
generation without drift, unchanged test-file counts per tag, and the tests of the packages edited
by hand. `all` is for a release. New slow tests go to the long tier (`sxir_long`).

## Agent scripts

Export one absolute `SXIR_AGENT_STATE` for every lane on the machine (required), so that all
share one queue and one set of worktrees. `-h` prints usage. Heavy runs go through the queue only.
Every queued job and gate counts in one machine-wide memory budget (`SXIR_MEM_BUDGET_GB`,
default 44) and CPU budget (`SXIR_CPU_BUDGET`, default the CPUs; one heavy job plans at most
all but 4 GiB and 2 threads of them). A queued job starts when the dispatcher releases it (the
`queue-dispatcher` agent, `queue-dispatch` skill) and it fits. A gate's `fmt` step
only reads files and runs outside the queue. A command that
passes its reservation reruns beside the others with the reservation of its peak, and alone only
when that reaches the most its class may reserve; a timed run runs alone. A job that memory stopped exits 76.
Each job keeps `-p` times `GOMAXPROCS` within its CPU share, timed runs included, and runs at nice 10.
Run the queue scripts from their shared copy, `Q=$SXIR_AGENT_STATE/wt/slot-tools/.agents/scripts`, with
your lane worktree as the current directory, never the lane's own `.agents/scripts/` copy of them, so that
every job on the queue runs one version of them.

- Start a lane: `.agents/scripts/lane-new.sh <name> <branch>`
- Gate in the right run class: `$Q/run-gate.sh [-t tag] LEVEL...`
- Targeted `go test`: `$Q/testslot.sh <cmd...>`
- Timed run (alone on the machine): `$Q/benchlock.sh <tag> <cmd...>`;
  other heavy run: `BENCHLOCK_CLASS=shared $Q/benchlock.sh <tag> <cmd...>`
- Stop your own job: `$Q/benchstop.sh <tag>` (a testslot job: `testslot.<pid>`)
- Job not starting?: `$Q/queue-status.sh`; if the dispatcher is absent, tell the leader
- Alpha-parsers check: `$Q/alpha-check.sh [-c]`
- Before and for a push: `hack/check-commits.sh [base]`, `.agents/scripts/push-branch.sh [branch...]`
- Submit to the landing train: `.agents/scripts/ready.sh [--base REV] "<scope>" "<checks>" [<verdict file>]` (on a recorded gate of the tip, or a review verdict with checks)
- Integrator: `.agents/scripts/train.sh stack|gate|land <name>` (`land` also deletes the landed branches and worktrees: `.agents/scripts/land-cleanup.sh`)

## Git and backlog

- Stage files by name, never `git add -A` or `git add .`. Never force-push. Only the
  integrator pushes main, within the task's scope and authorization. Delete a remote branch only after verifying it is integrated.
- Commits, issues, PRs: the owner's voice, English, with a body (`docs/commit-messages.md`),
  `Refs #N` never `Closes`, no agent or work-history mentions, no AI attribution.
- [#1](https://github.com/syntaxir/syntaxir/issues/1) is the live backlog status page (use the
  `backlog` skill); close an issue by hand after verified integration.

GitHub Actions run only a light check on pushes to main; dispatch a test suite by hand only when it is
needed (`docs/development.md`), and never run timing benchmarks there. 32-bit and ready-made parser work are deferred.
