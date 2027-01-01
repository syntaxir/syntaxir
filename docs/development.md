# Development

This document states the rules a contribution follows: how the repository is built, which checks a change needs and
what every test must do. [Architecture](design/architecture.md#the-package-layout) describes the packages and
[Package Layering](design/layering.md) the import rules; each package's documentation (`go doc`) describes its own
contents.

## Modules and Generated Files

The repository holds two modules: `syntaxir.dev/sxir` at the root, and the documentation site `syntaxir.dev/sxir/site`
in `site/` ([website maintenance](site.md)). The committed `go.work` joins them, but a pattern such as `./...` matches
the packages of the current directory's module only: the root suite is `go test ./...`, and the site's is
`cd site && go test ./...`. The root module requires no other module, so a generated Go parser adds only
`syntaxir.dev/sxir` to its module's requirements. Tests that build generated programs write temporary modules outside
the checkout, which `replace` `syntaxir.dev/sxir` with a directory.

Generated files come only from their generators. A generator program lives beside the files it renders and runs through
a `//go:generate` directive of that package; there is no shared tools directory. Regenerate committed files with
`go run ./cmd/sxir` or `go generate`, never with a built `sxir`: a built binary stamps its version in the header, while
committed files carry `(devel)`, which a test checks. Edit a template rather than the page rendered from it.

The library of generated Go parsers is `pkg/runtime/libgo`. Most of its files are written by hand. Those whose header
says that `libprint` generated them (`action_exec.go`, `call_exec.go`, `operators_exec.go` and `stream_exec.go`) are
printed from the compositions in `internal/ir/code/exec/compose`: change the compositions and run `go generate` in
`internal/backend/codegen/golang/libprint`.

The directory `internal/backend/codegen/golang/libsrc/_libgo` is a generated copy of the library's non-test files,
which the code generator embeds and copies into a generated module. Never edit the copy by hand: after a change of the
library, by hand or by `libprint`, run `go generate` in `internal/backend/codegen/golang/libsrc`. Its test fails while
the copy differs from the library.

The interface between generated Go parsers and their library is versioned by the
[library protocol](releasing.md#the-library-protocol). Its tests fail when the declarations change under the same
version, and their message says how to record the new one. A change of what the declarations mean, or of how generated
parsers encode their data, needs the same increase, which no test detects.

## Go Style

An import block has at most one blank line: between the standard library group and the group of all other imports,
the module's own included. Each group is sorted by import path, as `goimports` sorts it. A package whose path has no
dot in its first element counts as standard library. A test in `internal/testing/archtest` checks every tracked Go file
and every Go file the generators print, so a generator prints its imports in this form. `hack/fix-imports.sh [-n]
[path ...]` rewrites files to the rule; it also resolves an import-block merge conflict, by taking either side and
rerunning it.

## Testing

### Build Flags

`hack/goflags` declares the build flags of the tree's go commands, `-trimpath`: without it the build cache keys a package
by the directory of its worktree, so that every worktree builds and keeps its own copy. The flags apply to:

- `hack/gate.sh`, to its own steps and to the jobs it starts;
- the other scripts of `hack/`, `bench/` and `site/` that run go commands, when they are run directly;
- the go commands that tests run on the packages of this module (`childexec.ModuleGoFlags`);
- the jobs of the queue scripts (`testslot.sh`, `benchlock.sh`, `run-gate.sh`), which take the wiring from the copy of
  the scripts that runs them, so a shared copy older than `hack/build-flags.sh` adds none;
- every job of the GitHub Actions workflow.

No other go command takes them by itself. Give the flags to each go build, vet, list, run or test command that you run
outside the queue, on the command itself:

```bash
GOFLAGS=-trimpath go vet ./...
```

Do not set them in a shell profile or with `go env -w`, which would change every Go project of the machine.

A binary built with `-trimpath` holds no GOROOT: `runtime.GOROOT` is empty, and so is `go/build.Default.GOROOT`, so that
`importer.Default` and the source importer find no standard package. A test runs the `go` of `PATH`, where `go test` puts
its toolchain, and type-checks with `internal/testing/typecheck`; an architecture test rejects the other forms.

### Test Tiers

The tests come in two tiers:

- **The default tier**, `go test ./...`, runs on every change. It is meant to finish in about 3 minutes: the wall time of
  `go test ./...` with a warm build cache on [the reference machine](performance.md#the-reference-machine).
- **The long tier**, `go test -tags sxir_long ./...`, adds the files named `*_long_test.go` with `//go:build sxir_long`:
  negative controls and mutants that rebuild or rerun generated corpora, full corpora and full-size measurements. It
  includes every test of the default tier at the same or a larger size, so a run that needs it runs it instead of the
  default tier, not after it.

A new slow test goes to the long tier. A test whose run approaches the CI timeout moves there too, with a
representative subset kept in the default tier, together with the parity or invariant test that checks the unmutated
behavior. The default tier's subsets are fixed: they depend on test and case names only, so they do not change between
runs. `-timeout 45m` for the default tier and `-timeout 90m` for the long tier are safety bounds, not targets: Go stops
a package's tests after 10 minutes by default, which some packages still exceed on a loaded machine. CI's timeouts are
in [its workflow](../.github/workflows/ci.yml).

A runner of mutants, or of another negative control that rebuilds the code under test, runs only when something its
verdict depends on changed since the base revision that the gate exports. With no base, as in a plain
`go test -tags sxir_long`, every mutant runs; package `internal/testing/mutanttest` states the rule.

A test that fails on the code as it is fails with every mutant too and proves nothing about any. A runner that gives `go
test` an overlay with a mutant therefore runs the same tests without it first: through `mutanttest.Batch`, or through
`mutanttest.Tests` if it builds its mutants itself. The go command ignores the overlay in a package whose coverage it
counts, so a mutant whose run counts coverage goes into a copy of the module (`Tests.MutatedIn`).
`TestMutantsRunAfterABaseline` in `internal/testing/archtest` rejects other test code that passes `-overlay`, but for
two named functions. It does not cover controls that change sources another way, such as a changed copy of a library or
changed generated code: the test that such a control belongs to runs the same comparison on the unchanged code.

A mutant declares the source text it changes as a `mutanttest.Edit` literal, whose anchor `TestMutantAnchors` in
`internal/testing/archtest` checks in the default tier, without building the mutant: a change that removes the text a
mutant replaces fails there, before any mutant builds, instead of in the long-tier run of the mutants. The tables listed
in that test as not yet migrated get no such check, so a change of the files they mutate runs `go test -tags sxir_long
-run Mutants` on the packages that own them before it is ready, or leaves them to the long tier of its train.

Tests that compare wall-clock times compare ratios measured within one attempt and pass if any of a few attempts does,
so a loaded machine slows them but does not fail them; a ratio that fails every attempt is a real growth.

### Build Cache Size

The go command removes only cache entries that no build used for five days, which many worktrees overrun in disk space
long before. `testslot.sh` and the shared jobs of `benchlock.sh` therefore start `.agents/scripts/cache-trim.py` in the
background before they queue. It runs at most once an hour, one at a time, never during a timed run or a measurement
window, and keeps `go env GOCACHE` under `SXIR_CACHE_CAP_GB` GiB (default 150; 0 turns it off) by removing the entries
whose last use is the oldest. It never removes an entry that was used in the last 6 hours or since the oldest running
job started, so the cache stays over the cap when those alone exceed it. A removed entry is built again when a build
asks for it. It removes only cache entries, and nothing from a directory without the README that the go command writes
into its cache. `$SXIR_AGENT_STATE/cache-trim.log` records what each run removed.

No job of the queue starts while a disk that the jobs write to has less than `SXIR_DISK_FLOOR_GB` GiB free (default 60;
0 turns the rule off; set it lower on a machine whose disks, `TMPDIR` included, are small): a job released then stays
queued with the reason, and starts the trim until there is room. While less than twice that is free, the trim goes on
below the cap until that much is free, keeps only what the running jobs may use, and may run every 10 minutes.

### Verification Coverage

Bulk generation in the tests verifies the intermediate representation at the stage boundaries, as
production generation does: a required pass is trusted, and a verification follows only where the
optional passes before it ran ([record 074](design/records/074-one-pass-pipeline.md)). It does not
verify after every pass. The default tier covers the per-pass verification on the whole corpus in
`TestCorpusVerifiesEveryPass` of `internal/backend/codegen/golang/print` and
`internal/backend/codegen/typescript/print`, which generate every grammar with `Debug.VerifyEach` and
build nothing. The grammars are generated in the default-tier option sets of
`codegentest.VerifyVariants` (ordinary and `Optimize: "size"`, which sets `class-tables` to the value
the size profile uses), so the passes that the size profile runs are verified in the default tier.
The long tier (`-tags sxir_long`, `TestCorpusVerifiesEveryPassLong`) adds the `class-tables` opt-in
at threshold 2, Recognize, Document, Stream for the grammars with `#stream`, and, for Go,
`typed-lowering` stated on, with observability, and off.
A pass that breaks an invariant of the IR fails there at the pass that broke it. The bulk tests
report a break only at the stage boundary, and only when an optional pass ran after the broken pass;
a break that no later optional pass checks passes the bulk tests unreported. A test that needs the
pass named on failure sets `Debug.VerifyEach` itself, as the `core_verify` tests do.

### Choosing the Checks

Choose the checks by what a change touches. `hack/gate.sh [--base REV] LEVEL...` runs them in a fixed order, so that
every contributor validates the same way; its header describes its options. It checks the changes of `REV..HEAD`
(default `origin/main`), so commit first.

| Level | For | Runs |
|:--|:--|:--|
| `docs` | Documentation, specifications, the site | `go vet ./...`, the check that each test that [Proof Evidence](design/proof-evidence.md) names is declared, the check that the table of steps in [Lowering](../spec/proofs/lowering.md#the-pipeline) lists the steps of the compiler, and the site tests and a site build with its link check when `docs/`, `spec/`, `site/` or `README.md` changed |
| `code` | Go changes | Build, vet, vet under each `sxir_*` build tag of the packages whose files the tag selects or removes (`hack/vet-tags.sh`), and the default tier of the changed packages and every package that depends on them (`hack/affected-tests.sh`) |
| `engine` | The engine, a generator or the runtime | `code` with the long tier, the ready-made parsers, the reference tags when the engine packages are affected, and `go generate` with a check that the tree did not change |
| `full` | The long tier alone | The long tier of the affected packages |
| `all` | A release | The whole tree in the long tier |
| `auto` | Any change | The levels above that the change needs, as `hack/gate-levels.sh` chooses them (the landing train uses the same choice) |

`engine`, `full` and `all` run only in a landing train or on CI: `hack/gate.sh` and `run-gate.sh` refuse them unless
`SXIR_TRAIN` names the train (`train.sh` sets it; set it by hand for a release run of `all`), and `hack/gate.sh` also
accepts `CI`, which GitHub Actions sets.

**Ready branches and the long tier.** A branch is submitted to the landing train (`ready.sh`) on a recorded gate of its
exact tip (`code`, or `docs` for a change of documentation paths only) or on the verdict of an independent review of
that tip with the results of its own checks. The long tier runs once per train, on GitHub Actions (`train.sh actions`):
`train.sh land` refuses a train that needs more than `docs` without a passed run of its exact tip. If a combined run
fails, the branch at fault is taken out of the train.

**Golden paths.** A change under `testdata/grammars/`, `internal/runtime/{engine,state,document}/`,
`internal/backend/codegen/` or `internal/analysis/lint/` (the paths in `hack/gate-paths.sh`) changes golden files or
what generates them, and its long-tier tests are the ones that pin them. Such a change needs the `engine` level, whose
long tier pins the goldens, in the landing train: `train.sh land` refuses the train without it. `ready.sh` takes the
branch as it takes any other, and names the golden paths in the READY line. On a review without a gate, one of its checks
must be the command that pins the generated text: `go test -run TestGeneratedOutputManifest
./internal/backend/codegen/common`, or a `code` or `engine` gate. The same holds for a change that can change generated
text (`hack/affected-tests.sh` reports `# generate`).

A gate counts for `ready.sh` through the record that `run-gate.sh` writes (`sxir_gate_record` in `lib.sh`, keyed by the
tip, so that it holds under any branch name) with the tip, the base the gate ran from, the branch and the levels, after a
passing run on a clean worktree; the latest run on a commit decides its record. A change of more than documentation paths
needs `code` (`engine` counts too; `docs` and `full` do not, because they leave out steps of `code`). The base of the run
must be at or before the merge base with `origin/main`, so the run must use the default base, that merge base (a `-b`
nearer the tip covers less and is refused). The default stays an ancestor of the tip when `origin/main` moves past the
branch, so a gate that tested the exact tip is accepted without a rebase. The record names the levels as run-gate.sh was
given them, so a run with `docs code` covers a `code` change (it is not `auto`, which run-gate.sh does not take). Renames
count as the removal of the old path, so a file moved out of a golden path is still a golden change.

The gate keeps the machine's tests within a memory budget, `SXIR_MEM_BUDGET_GB` (GiB, default 44). `hack/memguard.sh`
sets `GOFLAGS` so that every test binary starts through `internal/testing/memguard`, and the gate runs as a job under a
watch that measures its other processes (the go command, compilers, linkers, scripts). Guards and watches write what
they measure to one ledger for the machine; a binary starts only when the sum leaves room for it, and when the sum
passes the budget the largest part is stopped: a test binary with its goroutine stacks and `memory budget exceeded`, or
the gate. Each step of a gate that `run-gate.sh` starts is a job of its own, except `fmt`
(and the `selftest` step of `GATE_SELFTEST_FAIL`), which compiles and tests nothing and runs at once, outside the queue.
A job has its own reservation: the peak of that step's
command in the history (with a margin), or, when it has none, the typical peak of steps of its kind, and the budget less
the memory reserve of the light jobs while the history holds too few of them (`SXIR_MEM_CLASS=light` plans a light reservation
for a small step: vet, build, the site steps, generate and the archtest steps). The reserves of the light jobs,
`SXIR_MEM_LIGHT_RESERVE_GB` (default 4 GiB) of memory and `SXIR_CPU_LIGHT_RESERVE` (default 2) threads, bound what
one heavy job plans: the budget less them.

A queued job waits, holding nothing, until the dispatcher releases it: one agent that decides when each job starts and
in what order (its rules are in `.agents/skills/queue-dispatch/SKILL.md`). The released job starts when its
memory fits the budget beside the running jobs and enough CPU threads are free; a timed (exclusive) job needs the
machine alone, and only timed jobs start in a measurement window. A job that doesn't fit needs a new release. Every
queued job has a time limit (at most 8 hours unless `SXIR_TIME_LIMIT` declares more), and a whole gate run through a
queue 4 hours at least, counted from its admission (`reserve/times/<pid>` of the memory directory), not from the
process start that the ledger records, which includes the time the job waited in the queue. A step also reserves the
threads that its runs kept busy (at most 12), and starts only when that many are free: a job keeps the share it was
admitted with for its whole run, so a long step started on the few threads that happened to be free would run far
longer than planned (`SXIR_CPU_AT_PLAN`).

`run-gate.sh` sets `GATE_STEP_WRAP`, which makes `hack/gate.sh` run these steps through `benchlock.sh` (the shared
class, for the engine, full and all levels) or `testslot.sh` (the code level) instead of holding the machine for the
whole gate. The gate itself reserves no memory, so a targeted test or a docs gate runs beside a gate's long step while
their reservations fit, and a timed job can run between two steps. A run outside `run-gate.sh` keeps the whole-gate job
(`hack/memguard-lib.sh` `mg_run`), and so does a worktree whose `hack/gate.sh` does not run its steps as jobs:
`run-gate.sh` then runs its gate as one job and notes that a rebase onto main gives each step its own reservation. The
tests of the affected packages
run in several steps (`test-long` and its parts; `test` in the default tier): each of the longest packages
(`GATE_HEAVY` in `hack/gate.sh`) is a step of its own, `test-long.<path with dots>`, the longest of them,
`internal/backend/codegen/golang/print`, one step per shard of its tests (`test-long-print.<k>`, `GATE_SHARDS`), and
`test-long` runs every other affected package, `GATE_REST_PROCS` (default 3) test binaries at once whatever its
reservation, so that a history measured one binary at a time does not keep it at one. A step of one package runs its one test binary with the whole
reservation and CPU share of its job, the queue admits each step with the memory and threads of its own history, and
no job holds the memory of another's packages.
The guard bounds the binaries that run at once by memory, and sets each one's
`GOMEMLIMIT` to its share of the peak that the reservation was planned for (the reservation less its margin) less
the binary's own image and its go command (what the guard counts that the limit does not bound; `hack/memguard.sh`
header). The limit is the planned peak, not the reservation, because a Go heap grows up to its limit when its live
heap is more than half of it: with the reservation as the limit, each run filled what it got and the next one reserved
more. A test's children (go builds, node) take slots of at most half the binary's limit together: each child gets its
slot as its `GOMEMLIMIT`, and the binary's limit gives the slot up while the child runs (`internal/testing/childexec`).
The limits of the binary and its children then add up to its share, one limit per process: the processes under a
child, such as the compiler under a go command, inherit the slot's limit as theirs. They are soft limits, so a live heap past them
passes the reservation, and the job reruns with the peak it reached. A share too small for the binary's image and go
command is a reservation stop as well. A gate that memory
stopped exits 76 with the reason as its last line. The gate exits with the status of the
first step that failed (the summary names it): 1 for a step that exited 1, 76 for a step that memory stopped,
and 2 for a usage error before any step ran. When the guard cannot measure or cannot be set up, the gate stops
instead of running unguarded. A process that runs a set-id program, such as `ps`, or is another user's process is not
measured: macOS lets only root read it.

A test that builds or runs a generated program starts its go, node or tsc child through `internal/testing/childexec`
(an architecture test refuses any other way), which bounds how many such children run at once in one test binary:
`SXIR_TEST_CHILD_BUILDS` when it is set, else the binary's memory share over 3 GiB (at least 1) but at most its
`GOMAXPROCS`, else, outside the guard, `GOMAXPROCS`. A child compiles on about one thread, so more children than the
binary's threads would add memory and no speed, and a job's memory follows the threads it was planned with rather than
a reservation planned from a past peak. A go child builds one package at a time, so a binary's children take at most that many compiles;
`go test -v` prints the number chosen. The gate runs each shard of the longest package with two such children
(`GATE_SHARD_CHILD_BUILDS`). A step that passes its reservation reruns beside the other jobs with the reservation
of the peak it reached, and alone only when that reservation would reach the most a shared job of its class may reserve (the budget less the
memory reserve of the light jobs for a heavy job).

The gate also stays within a CPU budget, `SXIR_CPU_BUDGET` (default the number of CPUs, which is
`SXIR_CPU_COUNT` when set, which the tests of the queue pin to size one machine on any host):
go runs at most the budget over `SXIR_CPU_PER_TEST` (default 4) test binaries at once, each binary's
`GOMAXPROCS` (and so its `-parallel`) is the budget over that number (a step of one package runs one binary with
the whole share), the steps that run at the same time in a gate outside the queue scripts (the long tier beside
alpha-parsers and the reference tags) split the budget among them, while a step under `run-gate.sh` has its own share, the go commands that a test runs build
one package at a time within its binary's share, and the gate's command runs at `nice -n 10` (`SXIR_CPU_NICE`).

The gate runs only what a change can affect, and every step it leaves out is recorded with its reason, never silently.
Its conditions fail closed: when the changed files or the affected packages cannot be computed, every conditional step
runs and the tests cover every package. A mechanical rewrite (a rename, a formatting pass) is checked by its
invariants instead of a full run: build and vet under every build tag, generation without drift, unchanged test-file
counts per tag, and the tests of the packages edited by hand.

Before the first step the gate checks what the planned steps need (`hack/gate-env.sh`): Go and Node.js in the required
versions, `GATE_SHARDS` and `GATE_REST_PROCS`, in a landing train a tree without uncommitted changes, and, when the ready-made parsers are planned, a clean checkout that fits
the tree. It reports every problem at once and runs nothing.

**Carried passes.** A landing train whose gate failed is fixed and gated again, and most of its steps would repeat a run
with the same inputs. `run-gate.sh` gives the gate of a train a directory of records (`--passes`), and `hack/gate-carry.py`
leaves a step out when the newest record of the step with the same inputs is a pass. The inputs are the same when all of
these hold, and the step runs when one does not or cannot be decided:

1. The base commit, the step, its command, its packages and its environment are the same.
2. So are the versions of Go, Node.js and `tsc`, the system and every variable that can change a result, and both trees are clean.
3. Every path that differs between the two commits is a test file or a file in the `testdata/` of a package, and
   neither tree holds a symbolic link.
4. No such path is an input of the step. `hack/gate-inputs.txt` lists, for a package, the directories whose tests and
   test data its tests read. A package without a row always runs, and so does every step that names no package.
5. The record is of a run that executed the step, never of one that carried it.

A failure voids every older pass, and so does a step that started and has no result, because its gate may have been
killed before it could record a failure. A failure is passed over only when its inputs are known to differ.

A run whose records cannot be read in full may hold a failure, so no step carries a pass past it, and `train.sh land`
refuses it as the gate of its tip. The message names the run: read it, then move its directory out of `gates/passes`.

The level `all` carries nothing. `train.sh land` decides every carried step again, from git and the records, and writes
each one with its run into the landing line. `TestGateInputs` of `internal/testing/archtest` scans the tests for what they
read and fails when a row lacks a directory. Where the source does not tell what a test reads, the place is listed in
`testdata/gate_inputs_reviewed.txt` beside the test with what it reads: read the test before you add or change a line.

`go test` does not run benchmarks, so a change of the language rules can leave a benchmark's grammar invalid without
failing the suite. After such a change, run every benchmark once:

```bash
go test -run '^$' -bench . -benchtime=1x ./...
```

**Deterministic metrics.** A change that can affect performance compares the
[deterministic metrics](performance.md#deterministic-metrics) of its commit with those of its base: a metric may get
worse only when the change is meant to make it so and its commit says why.

**Reference builds.** The build tags `sxir_budget_controls_reference`, `sxir_reference_*` and
`sxir_snapshot_*_reference` select the simpler or former form of an optimized mechanism, and
`sxir_snapshot_position_overlays` an opt-in representation that the default build has not adopted. Every build must
compile: test files that use helpers of untagged files keep each tagged build compiling, and a test whose feature a tag
removes skips under that tag. `hack/test-reference-tags.sh [tag...]` vets the engine packages and every package with a
tagged file, and tests them with `-short`, under every tag of the tree or the tags it is given. It sets the tag through
`GOFLAGS`, so that the generated parsers that the tests build take it too. The TypeScript library has no build
tags: a pair of tagged Go files in `internal/backend/codegen/typescript/lib` makes the tag replace a region of `lib.ts`
between the lines `// sxir:reference <name> begin` and `// sxir:reference <name> end` with `reference/<name>.region`,
and every build drops the marker lines; a test fails when a region's markers are missing, duplicated or out of order,
or when a body belongs to no region. For the tag of a registered reference
control it also compares the two builds: `TestReferenceTranscript` in `internal/testing/reftest` writes the transcript
of the default build, then, in the build with the tag, checks that the tag selected other files and that the parsers of
the control's backends give the same trees, typed values, errors and compute units on the control's witnesses, and
prints the first line that differs. The script takes tens of minutes, and a change of budget-control code, a reference
variant or the tests of the engine packages runs it.

**Ready-made parsers.** The ready-made parsers are in the separate
[alpha-parsers](https://github.com/syntaxir/alpha-parsers) repository, generated from `testdata/grammars/` with the
options of `testdata/grammars/generate.txt`. To check a change of the generator, the library or the grammars against
them, keep a checkout at `../alpha-parsers`, or name another directory with `SXIR_ALPHA_PARSERS`:

```bash
git clone https://github.com/syntaxir/alpha-parsers ../alpha-parsers
hack/sync-alpha-parsers.sh     # copy the grammars and inputs, and regenerate every parser
hack/test-alpha-parsers.sh     # check the checkout is in sync, then vet and test it
```

Both scripts use the working tree they are run from, not a pushed commit. `hack/test-alpha-parsers.sh` fails when there
is no checkout or when the checkout is out of sync; `SXIR_ALPHA_PARSERS=skip` skips it on purpose. The checkout's
`generate.go` is edited by hand. Commit the regenerated files in the alpha-parsers repository whenever a change alters
them.

### Test Data

Fixtures live beside the code that reads them. Shared fixtures are not all at the repository root; each one has one of
these homes, except `sxir.sxir` at the root, the grammar of the language itself, which tests read:

- `testdata/grammars/` and `testdata/recovery/` hold the ready-made grammars (the source of the
  [alpha-parsers](https://github.com/syntaxir/alpha-parsers) repository) and the recovery corpora.
- `spec/language/testdata/` holds fixtures for the language specification.
- `examples/` holds example grammars with their inputs.
- `bench/grammars/` holds the workload grammars of the benchmarks.
- `internal/testing/codegentest/testdata/typed/` holds the typed-generation corpus. Each case is a `.sxir` grammar
  with a sibling `.json` file of inputs that has the same base name.
- A package's own `testdata/` directory holds fixtures that only that package reads (for example
  `internal/analysis/complexity/testdata/classify313/`, read by the complexity package's reproducer test).
  `go build` ignores these directories. Some directories are shared although they sit in one package's tree: the
  `routes/` grammars of `internal/backend/codegen/golang/print/testdata` are in the shared fact corpus, so several
  packages read them.

Tests find shared fixtures in two ways. Some resolve the module root (`moduleRoot()` in
`internal/testing/codegentest`, and `factstest.Root`, which the fact corpus `Corpus` list is relative to), so they work
from any package directory. Others use a path relative to their own package directory, such as `cmd/sxir/lint_test.go`.
A package that moves can break the second kind, so a move must check the paths its tests read.

The `f` variants in the typed corpus (`mixf`, `operators_rule1f`) repeat the grammar of their base case with different
inputs. Their grammars are currently byte-identical to the base grammars, and their case names appear in golden
outputs.

### Writing Tests

- **Both forms of generated parsers.** A parser generated with limit controls and one generated without them are printed
  by different parts of the generator. Every test that builds generated fixtures declares which form it checks, through
  the helpers of package `internal/testing/codegentest`; a test that builds a fixture without declaring a form fails the
  run. `go test ./...` therefore covers both forms, and `SXIR_TEST_ORDINARY` (`0` or `1`) restricts a run to one form to
  reproduce a failure.
- **Engine tests** test package `engine` from outside it, through its exported API, and write grammars in SyntaxIR
  source. Their differential helper checks that the result is the same on every backend, with memoization off, in both
  position units, in recognition and with tracing.
- **Parallel tests.** A test calls `t.Parallel()` unless it measures heap or time in the test process, changes a
  process-wide setting, or shares mutable fixtures with other tests. A test that needs other tuning sets the test-only
  settings of its own parse, and a test that observes a generator passes hooks to its generation, rather than changing
  package state.
- **Goldens.** A change of what a golden file freezes is rewritten with `go test <package> -run <test> -update`, and
  its diff is reviewed.
- **Shards.** `internal/testing/codegentest` runs the cases of the TypeScript and claim checks in shards, one
  subtest each. The shards that run at a time follow the cores (`GOMAXPROCS`), at least 1 and at most 8, so a small
  runner is not oversubscribed. `SXIR_TEST_SHARDS=<n>` sets them to `n` instead. The override has no upper clamp, so
  `n` above the cores oversubscribes the machine on purpose; a value that is not a positive integer is ignored. The
  `tsc` runs that batch the generated files run at most 4 at a time, whatever the shard setting; that cap is not
  configurable, because each `tsc` run holds its whole program in memory.
- **Required tools.** The TypeScript and playground tests need Node.js 22.18 or later and `tsc`. A test that needs a
  missing tool fails and names it, so that a comparison cannot pass by not running; `SKIP_NODE=1` skips those tests on a
  machine without them.
  The queue scripts (`.agents/scripts`) put `$HOME/.nodenv/shims` first on `PATH` when it exists, and `run-gate.sh` (for
  the code, engine, full and all levels) and `testslot.sh` (for a run that names a TypeScript, tsconform, playground,
  schemaexport or tooltest package) stop before they queue when no node of 22.18 or later is found, instead of after
  the job has waited and started.
- **Test support.** Code that the tests of several packages share lives under `internal/testing/`, one package per
  concern, named `<subject>test` when it serves the tests of `<subject>` ([its rule](../internal/testing/doc.go)).
  Non-test code does not import it; the import-graph test fails when it does.

The site has its own tests, described in [website maintenance](site.md#tests).

One check is run by hand, because it needs the browsers: `cmd/playground/testdata/stackprobe.mjs` measures how deep the
playground's WebAssembly program can nest in each browser engine. Run it when the playground's nesting limits, the
encoding of its results or the way a backend calls rules changes, and record the results in
[design record 016](design/records/016-web-site-and-playground.md#nesting-and-the-browsers-stack); its first comment
gives the command.

### Continuous Integration

GitHub Actions run a light check on every push to main: `go vet ./...` and the `go generate` step of the gate. The test
suites run only on demand: start [the CI workflow](../.github/workflows/ci.yml) by hand
(`gh workflow run ci.yml --ref <branch> -f suite=<suite>`) and choose a suite, such as `root`, `long` or `all`. They
complement the local checks and replace none of them, except in a landing train, whose run there takes the place of the
long-tier tests of its branches. For a stack at `code` the integrator starts the long suite
(`train.sh actions <name> full`). A stack that needs `engine` runs there what that level
adds to `code`, as the suite `engine` (vet and generated files, the default and long tiers, the alpha-parsers and
the reference tags), and gates at `code` on the machine: `.agents/scripts/train.sh gate` starts the run first and waits
for it after the local gate, so that its long tier does not hold the machine's queue for hours. One runner holds neither
the long tier nor every reference tag within its memory (16 GB) and its job's time, so the run splits them into matrix
jobs: a plan job lists the shards and the tags, each reference tag runs in a job of its own, and each shard of the long
tier runs the units that `hack/test-shards.sh` assigns it, packages and parts of the heavy packages (every K-th of their
top-level tests), weighted by `hack/test-shards.txt` (the input `shards`, default 12, sets the number of shards); a shard runs at most two go or node children of its
tests at once (`SXIR_TEST_CHILD_BUILDS`). That run differs from a local `engine` gate in three ways: it runs on Linux, not darwin; it checks the alpha-parsers at their default branch head, not a pinned checkout, so a change there fails
the train closed until the two agree, unless the input `alpha_ref` names the commit to test (`train.sh gate <name>
--alpha-ref <ref>`), as a train that changes the protocol needs; and it does not run the vet of every build tag, which the local `code` gate
covers. Timing benchmarks never run there, because shared runners give no stable timings.

## Branches After a Landing

A landing leaves nothing behind. `.agents/scripts/push-branch.sh` records each branch it pushes in
`$SXIR_AGENT_STATE/pushed/<lane>`, and `.agents/scripts/train.sh land` ends by asking origin
(`git ls-remote`) whether `main` is the landed tip. Then `land-cleanup.sh` takes the lanes that have
a candidate in the train and deletes every branch they pushed, on origin and locally, and the lane's
worktree. A branch counts as integrated only when `git cherry origin/main <ref>` shows no commit that
`main` lacks, for its remote and its local ref alike, because landings are rebased and re-signed and
a merge test would miss them. A branch that fails the test is written to a verified git bundle in
`$SXIR_AGENT_STATE/archive/branches-<date>/`, listed in `landing-cleanup-pending.md` and left in
place for the leader. A squash landing is not recognised: the squashed commit has a patch-id of its
own, so the branches of a squash-landed lane are bundled, kept and listed, and the leader removes
them by hand. Only the lane's own worktree is removed, and only when it is clean and its HEAD is in
`main` or in a ref that stays; a branch that another worktree has checked out stays, with that worktree
named. The remote branch is deleted with a lease on the verified tip. A delete that fails keeps the
branch and the lane's record, and `land` ends non-zero after `main` is pushed, with the reason on
stderr; run `land-cleanup.sh <train>` again once it is fixed. Run `land-cleanup.sh --dry-run <train>`
to see what a train's cleanup would do.

## Adding an Optimization

An optimization is a flag of the [pass registry](design/pass-pipeline.md#the-registry). To add one:

1. Declare the pass, lowering or library control, and register its flag from the package that reads it.
2. Add its entry to the optimization flag tests of the Go generator, which compare a parser generated without it with
   the engine and fail for a flag that changes neither the code nor the Core IR.
3. Add a row to the optimizations table of the [code-generation guide](guide/code-generation.md#optimizations).

`sxir gen -print-after all` shows the Core IR after each pass, and `-no-opt name` isolates a miscompilation to one
optimization ([Bisecting Passes](design/pass-pipeline.md#bisecting-passes)). Commits follow
[the commit message rules](commit-messages.md), which `hack/check-commits.sh` checks before a push.
