# Machine Load and the Run Queue

Many lanes share one machine, with CPU and memory as the bottlenecks. Unthrottled parallel test
runs once drove the load to 180 on 16 cores and slowed every gate. Two engine gates that ran
together once held 17 to 25 GB per long-tier test binary, filled 64 GB of memory and 29 of 30 GB
of swap, and made the machine unstable. Timed measurements also need a quiet machine. So runs fall
into four classes, and every queued job and every gate run within the memory budget (below).

| Run | How |
|:--|:--|
| Docs, spec, site and skill checks (`cd site && go test -count=1 ./...`, the site build and check), `go vet`, deterministic count or charge probes that measure no time | Directly, throttled: `nice -n 15 env GOMAXPROCS=4 ...`. Never queue them. |
| Targeted package tests while developing | Throttled, through the queue: `SXIR_MEM_CLASS=light .agents/scripts/testslot.sh go test -run '<tests>' -short <pkgs>`. The wrapper sets `-p` and `GOMAXPROCS` from the job's CPU share, so the command names neither: a go command that names `GOMAXPROCS` or `-p` is refused before it queues. A light or heavy run without a history of its command reserves what similar commands reached (see Memory reservations below), and runs beside the other jobs that fit |
| Whole packages of the large test suites (engine, codegen and complexity tests), the root suite, `-tags sxir_long`, `go generate ./internal/backend/... ./internal/runtime/state/sharedsrc ./bench ./internal/frontend/parser ./spec/language/... ./internal/optcatalog`, `hack/test-alpha-parsers.sh`, `hack/test-reference-tags.sh`, the engine and full gates, and any other heavy run that measures no time | Only through the queue, in its shared class: `BENCHLOCK_CLASS=shared .agents/scripts/benchlock.sh <tag> zsh -f -c 'cd <worktree> && ...'` (`run-gate.sh` and `alpha-check.sh` do this) |
| Benchmarks, A/B runs, profiles and any other timed run | Only in a measurement window that the leader declares with the owner, through the queue, exclusive (the default): `.agents/scripts/benchlock.sh <tag> zsh -f -c 'cd <worktree> && ...'` |

Heavy test runs, including the root `go test ./...`, go only through the queue. Docs and site
checks and count probes run directly, throttled.

## Scheduling

The scripts keep safety only. Which job starts, and when, is decided by one agent, the dispatcher,
by the rules of the [queue-dispatch skill](../../queue-dispatch/SKILL.md).

1. A job of `testslot.sh` or `benchlock.sh` (and so every step of `run-gate.sh`, and
   `alpha-check.sh`) plans its reservation, registers as pending
   (`mem/queue/pending/<seq>`) and waits, holding nothing.
2. The dispatcher releases it (`release.sh`), with a limit of its CPU threads when it needs fewer than its
   plan (`--threads`).
3. The job starts only when the safety rules allow it at that moment:
   - its memory fits the budget beside the live reservations;
   - the free CPU threads cover its minimum (2, 1 when the budget is 1, or every planned thread for a
     job with `SXIR_CPU_AT_PLAN=1`), and it takes the free threads up to its plan and
     the limit of its release;
   - a timed run, or a rerun alone, starts only when nothing holds a reservation, and nothing starts
     beside one;
   - while a measurement window is open, only a timed run starts;
   - the disks that the jobs write to have at least `SXIR_DISK_FLOOR_GB` free (GiB, default 60).

A refused release is spent: the job records why (`mem/queue/refused/<seq>`, shown by
`queue-status.sh`) and waits for another. The dispatcher may switch on a standing release of light
jobs, which then start on arrival without a release of their own.

With no dispatcher, pending jobs wait (a standing release left on still starts light jobs). `queue-status.sh` reports the dispatcher absent when none of
its scripts (`queue-watch.sh`, `release.sh`) has run for 5 minutes. Tell the leader, who starts one
(the `queue-dispatcher` agent). A job that waits without a dispatcher says `NOBODY RELEASES THIS` on stderr, at
once and every 10 minutes. There is no fallback for a lane: don't bypass the queue, release jobs yourself
or edit its records. The leader who stopped the dispatcher for a measurement window releases the timed job of that
window (`$Q/release.sh --why TEXT <seq>`), and only that job. A direct `hack/gate.sh` run queues like any job. On a machine without
`SXIR_AGENT_STATE` (a CI runner) there is no queue, and the run starts as soon as the safety rules
allow it.

A waiting job holds nothing, so no job waits for a resource that another waiting job holds. A job
inside a reserved job (`SXIR_MEM_RESERVED`) keeps the outer reservation and does not queue.

## Memory

Every job of `testslot.sh` and `benchlock.sh` (and so of `run-gate.sh` and `alpha-check.sh`),
and every `hack/gate.sh` run, stays within one machine-wide memory budget,
`SXIR_MEM_BUDGET_GB` (GiB, default 44). macOS gives an unprivileged user no kernel-enforced
memory limit: `setrlimit` refuses `RLIMIT_AS`, `RLIMIT_DATA` and `RLIMIT_RSS`,
`memorystatus_control` needs root, and launchd ignores the jetsam limits of a user agent. So the
scripts enforce the budget themselves with `hack/memguard.sh`, `hack/memguard-lib.sh` and the
`internal/testing/memguard` command. The figure is each process's physical footprint, which
includes compressed memory: plain RSS misses it, and it was what grew.

The settings that divide the machine are read by each job from its own environment:
`SXIR_MEM_BUDGET_GB`, `SXIR_CPU_BUDGET`, `SXIR_MEM_LIGHT_RESERVE_GB`,
`SXIR_CPU_LIGHT_RESERVE` and `SXIR_MEM_LIGHT_GB`. They are machine-wide: every lane must run with the same values, which
the defaults give, so leave them unset in a lane, and change one only for every lane at once (in the
environment that every agent starts with). A job with other values would admit itself by a different
division of the same holders.

- One ledger for the machine. Every guarded test binary and every job writes what it measures to
  one ledger under `SXIR_MEM_DIR` (default `$SXIR_AGENT_STATE/mem`; the reservations, the reports and
  `events.log` live there too), each byte counted once: a test binary's entry counts the binary
  and its children (node, tsc), at least a reserve of an eighth of the budget (at most 1 GiB)
  while it is small, and a job's entry counts the rest of the job: the go command, compilers,
  linkers, generators and scripts. The guarded work of the machine is the sum, light jobs and
  timed jobs included.
- Every test binary through a guard. The scripts set `GOFLAGS` to `-exec=<memguard> -p=<N>`, so
  every `go test` and `go run` starts its binaries through memguard. A binary starts only when
  the sum leaves room for its reserve, or when no other test binary runs (the rest of a job may
  be waiting for it). A wait counts against go test's own timer for the binary (its `-timeout`
  plus a minute), which runs from the guard's start: memguard says how long the binary waited and
  takes the wait off the binary's `-test.timeout`, so that the binary's own timeout, which names
  the test that hangs, still fires first, and refuses to start a binary that waited longer than
  that timeout. The guard reads the footprint every 100 ms. `N`, the binaries and builds that go
  runs at once, is the budget over `SXIR_MEM_PER_TEST_GB` (default 4), and at most
  `GOMAXPROCS`; each binary's `GOMEMLIMIT` is its share of the planned peak (the reservation less its
  margin) less the binary's image (its file's size) and the go command that runs it (the footprint of exec's
  parent, measured as the binary starts), so that the GC works before a stop is needed, the limit with the image
  and the go command adds up to the share, and a heap that would grow to any limit it gets does not fill the
  margin and raise the next run's reservation. The children of its tests take slots of at most 3 GiB, together at
  most half the limit (`internal/testing/childexec`); each child gets its slot as its `GOMEMLIMIT`, and the binary's
  limit gives the slot up while the child runs. A limit bounds one process (the compiler under a go child inherits
  the slot's), not the child's tree. The limits are soft: the reservation stops a live heap past them,
  and a share too small for the image and the go command is a reservation stop too, so the job reruns with more.
- Every job under a watch. A watch measures the job's process group and its leader's
  descendants every second and writes the job's entry.
- The stop. When a binary alone passes the budget, its guard stops it; when a whole job does, its
  watch stops it. When the sum passes the budget, the largest entry that can act is stopped: a
  guard stops its binary (SIGQUIT, so that the goroutine stacks name the running test, then
  SIGKILL, and `memory budget exceeded`), a watch its job (TERM, then KILL five seconds later).
  An owner that has not written its entry for three polls (hung) cannot act, so the next largest
  acts. The watch also stops a job that holds an eighth of the budget or more when the machine
  runs out of memory: the kernel reports critical memory pressure twice in a row, or the memory it
  counts available stays below `SXIR_MEM_AVAIL_PCT` (default 10) percent for two readouts in a row
  while swap grows at `SXIR_MEM_SWAP_GB` (default 1) a minute or faster, measured from the last
  readout at least a minute old. Used swap alone is no pressure: macOS keeps swap allocated long
  after the pressure that grew it has ended. Linux reports no pressure level, so there only the
  second condition applies, and on a host without swap, or with its swap full, the watch cannot
  see paging and stops no job for pressure. The stop's line in `mem/events.log` lists the readouts
  behind it: the level and how many readouts in a row were critical, the available memory and how
  many readouts in a row were low, the swap growth and its span, and the swap used of its total.
- A killed guard leaves no uncounted binary: go test kills only its `-exec` program at its
  timeout, so the binary can outlive its guard. Its entry stays in the ledger, measured by the
  other guards and watches, until the binary ends, and they stop it when it is the largest entry
  of a sum over the budget. A killed wrapper leaves no job running: the watch stops a job whose
  wrapper (the `testslot.sh` or `benchlock.sh` process, or a direct gate's) is gone, since no one
  would wait for it.
- Nothing left on disk. Each test binary gets a temporary directory of its own as `TMPDIR`
  (`$TMPDIR/sxir-mg-<pid>`): its `t.TempDir`, the private build caches of the generated-parser
  tests (`sxir-gocache-*`) and the work directories of the go commands it runs go there, and the
  guard removes it when the binary has ended, killed or not. A starting guard removes the
  directories of guards that are gone (checked by start time). Outside the guard, a test that
  makes a private build cache first removes those of processes that are gone.
- Fail closed. A guard or watch that cannot read its own footprint, the footprint of a process
  it started, the process list or the ledger stops its binary or job with the reason, and a
  failure to set the guard up stops the job before it runs: nothing runs unguarded. The one
  exception is a process that runs a set-id program (`ps`, `top`) or is another user's process:
  macOS lets only root read it, so it is not measured, and its memory can take the machine past
  the budget unseen. A process that has ended counts zero.
- Memory reservations: a job runs when its reservation fits. At its admission a job takes its memory and
  CPU share together, under the reservation lock (`reserve/.lock`). Jobs run together while their memory
  reservations sum within `SXIR_MEM_BUDGET_GB` and their CPU shares within `SXIR_CPU_BUDGET`.
  The memory reservation is the largest peak of the command's
  last 10 runs (its history under `reserve/history/`, keyed by `mg_key` in `hack/memguard-lib.sh`: the
  command as typed, with the worktree paths written as `WT` and the output options' values dropped), plus
  21/16 of it (a quarter, and 5% more) and 256 MiB, at most the budget. A command without history that names commits
  reserves the largest peak of the commands of its class that differ only in those commits, with the same margin, when the
  history holds at least 3 of them: a script that counts two commits plans from its runs on other commits. Any other heavy command without history reserves the typical peak
  of its kind with the same margin, at least `SXIR_MEM_DEFAULT_FLOOR_GB` (default 4): the
  `SXIR_MEM_DEFAULT_PCT` percentile (default 90) of the peaks of the heavy commands in the history (the
  history records each command's class; light and timed runs do not count), of the gates or of the other
  commands, and the whole budget (less the memory reserve below) while the history holds fewer than `SXIR_MEM_DEFAULT_SAMPLES` (default 5)
  of its kind. A light one reserves the same percentile of the light commands of its kind with the margin,
  at least `SXIR_MEM_LIGHT_GB` (default 4), and `SXIR_MEM_LIGHT_GB` while the history holds fewer than
  `SXIR_MEM_DEFAULT_SAMPLES` of them. A default that is too small costs a rerun, never the budget, and the job's peak becomes its history.
  The memory reserve of the light jobs is `SXIR_MEM_LIGHT_RESERVE_GB` (default `SXIR_MEM_LIGHT_GB`,
  so 4 GiB; none when that is more than half the budget). It bounds what one
  heavy job plans: at most the budget less the reserve (a heavy command without history reserves that, not the
  whole budget). Admission itself holds nothing back. A light job plans from the whole budget. The live reservations are
  `reserve/holders/<pid>`, one line each (pid, bytes, threads, tag, class, start); `queue-status.sh` lists them.
  Only a run that tells the peak enters that window: one that completed (exit 0, not stopped). A run that
  ended early (it failed, ran past its limit, or was stopped for its reservation or the machine's budget) gives a
  lower bound only, which stays out of the window: a stop for the reservation, noted as a peak, would raise the
  plan of every later run by the margin, again at each stop, while the rerun plans from what it passed anyway. Each peak keeps the class of its run, and the history's class is that of its largest peak. A queued `go test` never uses the test cache
  (its `-exec` makes results uncacheable), so a completed run ran every test. A peak of long ago (an old
  regression, a branch that has gone) ages out after 10 later runs. A change that makes a command's
  peak lower (a landing that makes a test package hold less memory) reaches its reservation at once only when its
  history is forgotten:
  `hack/memguard.sh reset-history <key>...` removes the history of each key under the reservation lock and
  prints the peak it forgot. The key is the command as `mg_key` keys it, or `gate:<step>` for a gate step
  (`gate:test-long.internal.runtime.engine`). The shards of the print package (`test-print.0` ...) run every
  N-th test of the tree's sorted test list, so their key is `gate:<step>@<digest>`, the digest of the names of
  the tests that the package's test files declare: a shard of one list plans only a shard of that list. The step of
  the affected packages without a step of their own (`test`, `test-long`) runs other packages in each gate, so
  its key is `gate:<step>@<digest>`, the digest of its sorted packages (`@all` when they could not be
  computed): the peak of one set of packages plans only a run of that set, and the window ages out peaks of
  the same work only. A set without runs of its own plans its threads from the latest run of the step over
  any set, not the class maximum. The next
  run of the command then plans as one without history (the default above), and its peak starts the
  history again; a peak above that default costs one rerun. The integrator runs it after landing such a
  change, for the keys of the steps whose peak it lowers.
  A job may declare its reservation instead (`SXIR_MEM_RESERVE_GB`, GiB); the history does not count then.
  A gate reserves no memory of its own: `run-gate.sh` runs each gate step but `fmt` (a file scan that the gate runs
  itself, outside the queue) as a job of its own (`hack/gate.sh`
  `GATE_STEP_WRAP`), with the step's history reservation, so a targeted test or a docs gate runs beside a gate's long step.
  A worktree whose `hack/gate.sh` does not run its steps as jobs runs its gate as one job, with a note to rebase onto main.
- The cap and the rerun. A job's reservation is its memory cap (`SXIR_MEM_CAP_GB`). A command
  that passes it is stopped by its guard or watch with `memory reservation exceeded`; the stop does
  not enter the history (a lower bound), and the wrapper reruns the job (`mg_rerun_how`, `SXIR_MEM_RERUN=<bytes passed>`): the
  rerun reserves its peak as a known command does (peak × 21/16 + 256 MiB, from the larger of the history's
  peak and the bytes it passed, in place of a declared reservation), so it reserves more than it passed.
  A rerun is a new pending job and needs its own release. While that is less than the most its class may reserve
  shared (the budget less the memory reserve for a heavy job, the whole budget for a light one), the rerun is
  shared and runs beside the other jobs; a shared
  rerun that is stopped again reruns the same way, each time with more. When it reaches that most,
  the job reruns alone (`SXIR_MEM_ALONE=1`), once. A reservation of the whole budget is never stopped as a
  reservation: passing it is a stop for the budget. The rerun starts from the caller's environment (`mg_env_restore`), so it
  plans the machine's CPU budget and wires its guard anew rather than keep the stopped run's share. This holds for `testslot.sh` and `benchlock.sh` (shared jobs), and for a direct
  `hack/gate.sh` run through `mg_run` (a gate run outside `run-gate.sh`). A command that passes the whole budget fails as before (exit 76),
  and a stop of a rerun alone is not rerun.
- Timed (exclusive) jobs are guarded and counted like the others, but get no `GOMEMLIMIT` (a timed
  run measures the product's own GC; a timed job nested inside a guarded binary drops the outer
  `GOMEMLIMIT`), and poll less: each binary every 250 ms with its descendants listed every 5 s,
  and the job every 2 s. A poll reads a few kernel counters and rewrites one ledger line.

Exit statuses: memguard exits 1 when it stops a test binary, so that go test reports the
package as failed, and 125 when it cannot start guarding one. A job of `testslot.sh`,
`benchlock.sh` or a direct `hack/gate.sh` run exits 76 when its watch stopped it, when its watch
failed, or when it failed and `events.log` records a stop of one of its test binaries; the
reason is the last line of its output (the gate log for `run-gate.sh`). A command that runs
memguard without these wrappers sees the 1. Each job's id (`<tag>.<pid>.<start second>.<random>`, with `.alone` for a rerun alone)
names it in `events.log`, so that a later job with the same pid, or the rerun of a job, is not mistaken for it.

Time limits: every job of `testslot.sh` and `benchlock.sh`, and every gate step, has a limit on the time it runs,
so that a job that hangs holds its reservation for a bounded time. The time it waits in the queue does not count:
each admission sets the job's deadline to the time it has left, and a rerun carries what is left. The limit is
`SXIR_TIME_LIMIT` when the caller sets it (seconds, or with the unit `s`, `m` or `h`; a timed run should set
it), else twice the longest of the command's last 10 runs (the history's `wall` line), at least the floor of its
kind and at most 8 hours. The longest run, not a percentile, since with the go test cache most runs are cached and
take seconds, and the uncached run is the one that must not be stopped. The floor covers a command whose recorded
runs were all cached: 30 minutes for a light or heavy job, 2 hours for a gate step, 4 hours for a long-tier job
(a `gate:test-long...` or `gate:test-all` step, or a command with `sxir_long`) and for a job that runs alone; `SXIR_TIME_FLOOR_S`
overrides it. A whole gate (a direct `hack/gate.sh` run through a queue) has the floor of 4 hours, so that it
cannot hold a reservation without bound; its steps have their own limits. The deadline counts from the job's admission, recorded with the deadline in
`reserve/times/<pid>`; the start time in a holder record and in `ledger` is the process start (`ps` lstart),
which includes the time the job waited in the queue, so it names the process and is not its run time.
`queue-status.sh` shows how long each holder has run and the time to its deadline. The gate summary gives each step's run
time net of its queue waits (`ran Rs`), the figure that the limit counts. At the deadline the watch sends QUIT to
the job's test binaries (so that each prints the stacks of the test that hung while `go test` still runs to print
them), then TERM three seconds later, and KILL thirty seconds after that. The job exits 77 and is never rerun, with
the last line `FAILED: time limit <limit> exceeded after <run time> of running (<attempts> attempts); <job>`,
which `events.log` gets too. A gate step that exits 77 fails the gate. The limit is fixed when the job is
admitted, so `SXIR_TIME_LIMIT` must be set when the job is queued.

Every job prints its memory peak at its end; `SXIR_MEM_REPORT=1` also prints each test binary's
own peak as the kernel kept it, for measuring a test. `queue-status.sh` shows the reservations and the last stops
from `events.log`. A stop is a
finding: report the test and its peak instead of raising the budget.

The sum can pass the budget by what the entries grow between two of their polls before the stop
takes effect. A binary is read every 100 ms: one that allocated 1 GB/s stopped 0.07 GB past a
2 GB budget, one at 4 GB/s 0.35 GB past it, and one that allocated as fast as a thread can (about
16 GB/s under the guard) 1.64 GB past it; with 250 ms polls the same binaries stopped 0.21, 0.95
and 2.82 GB past it. A job's other processes are read once a second. So the worst case is the
budget plus, for each entry, what it can allocate in one of its polls and the stop's latency:
with `N` binaries that all grow at once, up to `N` times a binary's overshoot, plus a second of
the jobs' compilers and linkers. Commands run directly, outside the scripts (the throttled
checks of the table above), are outside the ledger.

## CPU

Every job of the scripts and every `hack/gate.sh` run also stays within a CPU budget,
`SXIR_CPU_BUDGET` (default the number of CPUs, 18 on the M5 Max). The shares are planned from the threads that
the commands kept busy, and a job is rarely that busy for its whole run, so jobs that together hold every thread
keep fewer CPUs busy on average; they can reach all of them for a short time, and nice 10 leaves the CPUs to
the machine's other programs then. A job that runs alone, a timed run among them, takes at most the number of CPUs
less 4 (14). The CPU share of a job does
not depend on its memory. A job's class sets its maximum: a heavy job and a gate 12 threads (3
binaries of `GOMAXPROCS` 4), a light job 4 threads, and a timed (exclusive) job or a rerun alone the
number of CPUs less 4. Below the class maximum, the command's last runs plan it: each run's CPU time over
its wall time, the threads it kept busy on average, goes into the history's `cpu` line with the share it
had (the last 10 runs), and the plan takes the 90th percentile of them, x, and plans the least share that keeps x and a
tenth of a thread more below 9/10 busy, `int((x + 0.1) / 0.9) + 1`, at least 2: the percentile already keeps the runs that needed more, and the
share stays just above what counts as held by its share, so that a run like the last ones plans the same share again. The percentile, not the mean, keeps the share of a command whose runs differ. A
run that kept 9/10 of its share busy or more was held by its share, so it counts as the class maximum,
and a command that its share held gets its maximum back. A command without such runs (a run shorter
than a second records none, nor one without a measured peak, nor one that memguard stopped, which
ended early) plans its class maximum. The measure is the mean over the run's wall time, so a command
whose busy phase is short beside a long idle one (a build, then a single slow test) plans below its
peak of threads: its burst takes longer but stays within the share, and the next run notes the same
mean. At admission
the job gets its planned maximum, or the threads that are free when that is less, and it is admitted
only with at least 2 threads free (1 when the budget is 1), together with its memory.

`SXIR_CPU_LIGHT_RESERVE` (default 2, kept when that leaves at least 2) is the CPU reserve of the light
jobs: a job admitted as heavy plans at most the budget less it. Admission itself holds no thread back. A job
is light only explicitly: a gate step named light in `hack/gate.sh` `run_step` (build, vet, vet-tags, the
site steps, generate, and the archtest steps), a job queued with `SXIR_MEM_CLASS=light`, or a heavy command
whose recorded history shows it small (a peak under `SXIR_MEM_SMALL_GB`, default 2 GiB, and runs that plan
at most 2 threads; `hack/memguard.sh plan` prints the class it is admitted as). The standing release covers
light jobs.

A job queued with `SXIR_CPU_AT_PLAN=1`, as each step of a gate under `run-gate.sh` is, is admitted only with
its whole planned maximum: it keeps its share for its whole run, so a long step that started on the few
threads free at the moment would run far longer than planned. The share is the job's `SXIR_CPU_BUDGET`.
`hack/memguard.sh` keeps `-p` times each binary's `GOMAXPROCS` within the
share: `-p` is at most the share over `SXIR_CPU_PER_TEST` (default 4; 3 binaries at once on the M5 Max)
besides its memory bound, and `GOMAXPROCS` is the share over `-p`, or lower when the caller set it lower.
The scripts refuse a go command that names `GOMAXPROCS` or `GOFLAGS` (`env GOMAXPROCS=4 go test`,
`GOFLAGS=-x go test`) or a `-p` flag (`go test -p 2`) before the job queues, from the words alone, so the
same command gets the same answer on an idle machine and a busy one. Words after `-args` belong to the test
binary and are not read. Other programs are not read (`mkdir -p` passes), and `-parallel` is a test flag, not
a thread count, so it passes. A command that starts with a shell (`zsh -f -c '...'`) passes one string and
is not inspected: its go command, if it sets `GOMAXPROCS` or `-p`, is not refused. The documented forms
name neither, so the wrapper's `GOFLAGS` and `GOMAXPROCS` are the job's only settings. A command run
directly (the throttled checks of the table above) has no share and may set them. A test's
`-parallel` follows `GOMAXPROCS`, and the compilers that go starts run at most `-p` at a time.
Timed (exclusive) jobs are capped too: `-p 1`, so that one binary runs at a time, with `GOMAXPROCS`
at the number of CPUs less 4, so their benchmark names end in `-14` on the M5 Max; benchmarks that set
`GOMAXPROCS=1` themselves are unchanged.

Parts of a job that run at the same time split its budget (`hack/memguard.sh share N`): the steps of
a `hack/gate.sh` group (the long tier beside alpha-parsers and the reference tags) each get the
budget over the number of steps, and the tags of `hack/test-reference-tags.sh` that run at once split
their step's share again; within a part, `-p` and `GOMAXPROCS` follow the same rule, and the parts'
threads together stay within the whole's. Splitting keeps the overlap of the steps, whose busy phases
differ, where running them one after another would leave the budget idle while a step waits. A test
binary's share is its `GOMAXPROCS`: memguard starts it with `-p=1` in `GOFLAGS` and that share as its
`SXIR_CPU_BUDGET`, so a test that runs `go build`, `go test` or `go run` (generated parsers, whose
`GOFLAGS` internal/testing/codegentest builds from the binary's own, and the gate tests) builds one
package at a time within it. That holds per go command: a test binary whose parallel tests
each run a go command can keep up to `GOMAXPROCS` of them busy at once, each with `GOMAXPROCS`
threads, so up to its square. bench/metrics' settings part runs `GOMAXPROCS(0)`/2 workers, each
building its probe with `-p 1` and its share of the threads; the generation in the process runs
beside those builds, so the part can keep up to about twice `GOMAXPROCS` busy.

What stays outside the cap: `go test -cpu` above the budget; a command that sets its own
`GOMAXPROCS` above the budget for a child process (spec/language's scale test runs twice the CPU
count of goroutines, which GOMAXPROCS still bounds); node and tsc children, whose threads Go does not
schedule (internal/testing/tooltest's node pool runs up to `GOMAXPROCS`/2 node workers, at least 2
and at most 6, per test binary, each with libuv and V8 helper threads); threads blocked in cgo or a
system call, which the Go runtime replaces with new ones, so a binary can briefly run more threads
than its `GOMAXPROCS`.

The command of every job also runs at `nice -n 10` (`SXIR_CPU_NICE`), on top of a step's own nice,
so that interactive use keeps priority. `taskpolicy -b` is not used: the background policy confines
a process to the efficiency cores and throttles its I/O, which would cripple a gate. `taskpolicy -c
utility` was measured against nice and found no better: on an idle M5 Max, 14 and 4 spinning
threads did the same work within 0.3% plain, at nice 10 and at the utility clamp, so neither costs
throughput alone; under contention the utility clamp also throttles I/O and steers the work to the
efficiency cores, which slows the job rather than yielding the CPU it does not need. nice is
portable and yields exactly the CPU that interactive use asks for.

The cost, measured on the M5 Max (2 rounds each, `go test -count=1` over `./pkg/...` and the
frontend, middleend, lsp and driver packages): with `GOMAXPROCS=8` and the default `-p` (18), as
`run-gate.sh` ran it before, the step took 115 s with 10.1 busy CPUs on average and peaks of 17;
under the cap (`-p 3`, `GOMAXPROCS=4`) it took 159-170 s (about 43% longer) with 6.3-6.8 on average
and peaks of 13.8, within the budget. `SXIR_CPU_PER_TEST=2` (`-p 7`, `GOMAXPROCS=2`) took 289-293 s:
the step's wall time is set by a few long binaries that run their tests in parallel, so a binary's
own `GOMAXPROCS` matters more than how many run at once.

## The queue

- Every job on one queue runs the same version of the queue scripts. The shared copy
  `$SXIR_AGENT_STATE/wt/slot-tools` is a symbolic link to one detached worktree per version,
  `wt/slot-tools-<sha>`. A new version is a new worktree, and the link is switched by a rename
  (`ln -s slot-tools-<new> slot-tools.new && mv -h slot-tools.new slot-tools`), never by a checkout in
  place: the scripts resolve their own directory once when they start, so a job that waits or runs keeps
  the version it started with, its rerun included. A switch that changes how the queue's files are read or
  written waits until no job of the old version is queued or running. An old version's worktree is removed
  once no process runs from it. Lanes run the queue scripts from the shared copy
  (`$SXIR_AGENT_STATE/wt/slot-tools/.agents/scripts/run-gate.sh`, `testslot.sh`, `benchlock.sh`,
  `benchstop.sh`, `benchwindow.sh`, `queue-status.sh`, `alpha-check.sh`) with their own worktree as the
  current directory: `run-gate.sh` and `alpha-check.sh` check the worktree they run in, and `testslot.sh`
  and `benchlock.sh` run the command in the current directory, so a switch of the link reaches every lane at
  its next job without a rebase. The link moves the queue scripts and the `hack/memguard.sh` and
  `hack/memguard-lib.sh` beside them, not the lane's `hack/gate.sh`, so a gate's steps and levels stay the
  lane's own until it rebases.
- `.agents/scripts/benchlock.sh <tag> <command...>` waits for its release and then runs the command in its
  own process group. Its record is `runs/<tag>.<pid>`. An exclusive job (the default) is a timed run; a
  shared job (`BENCHLOCK_CLASS=shared`) is every heavy run that measures no time.
- `.agents/scripts/testslot.sh <command...>` does the same for a command that measures no time.
  `.agents/scripts/run-gate.sh LEVEL...` picks the run class of a `hack/gate.sh` level for you. A landing
  train's jobs name the train in their record, and the dispatcher releases them first.
- Never run an exclusive `benchlock.sh` inside a `testslot.sh` job or another reserved job: it cannot have
  the machine alone, and it refuses at once with exit 2.
- `.agents/scripts/benchwindow.sh open [-m MINUTES] <reason>` declares a measurement window
  (default 120 minutes); `close` ends it and `status` shows it. While it is open no job but a timed one
  starts, and the running ones finish. A window past its end stops counting by itself (logged in
  `window.log`).
- Timed runs need mains power. An exclusive job refuses to start, with exit 75 and the
  reason, when the machine is on battery or its charge is under `BENCHLOCK_MIN_CHARGE`
  (default 50, on AC too: charging a low battery under load heats the machine). It checks
  before it queues and again when admitted, then holds the machine for `BENCHLOCK_POWER_LEAD`
  seconds (default 300) in which the power must hold, and refuses the job at a bad reading
  there. While the command runs it reads the power every `BENCHLOCK_POWER_POLL` seconds (default 30)
  (`power/<tag>.<pid>.log`, passed to the command as `SXIR_POWER_LOG`), stops the command at
  the first bad reading, and exits 75 after the command when any reading failed: its timings
  are invalid, whatever the command returned. Refusals and invalid runs go to `benchlock-power.log`. Shared jobs are not
  checked. On a Mac, a failed `pmset` or a reading naming neither AC nor battery is refused
  like battery. A machine with no probe (not a Mac) runs unchecked: the log notes it and
  keeps the readings. Plug the machine in before a window; never lower the floor to get a
  run through. `SXIR_POWER_CMD` replaces the probe only together with `SXIR_POWER_TEST=1`;
  both are for the script tests, never for real runs.
- `.agents/scripts/queue-status.sh` (`--json` for a program) shows the dispatcher, the standing release, the
  window, the budget held and free, the running and pending jobs (a refusal with its reason, "moved" when the
  worktree's HEAD is no longer the queued one), the last stops and the power. It exits 1 when the dispatcher is
  absent while jobs wait, when a timed job waits without a release though the dispatcher is absent or a window is
  open with nothing running (`TIMED JOB WAITS`, with the command that releases it), when a record is stale, or when
  a timed job is queued or running on power that does not allow timing. Inspect at once when it does.
- Urgent work (a job that blocks a landing) is a message to the leader, who passes it to the dispatcher.
  Only the dispatcher releases jobs, except the timed job of a window that the leader stopped it for.
- Use `zsh -f` for queued commands. A login shell profile can reset PATH and drop `node`.
  The TypeScript parity tests then fail with "Node is required", which is the environment,
  not the change.
- Stop your own job with `.agents/scripts/benchstop.sh <tag>`. It signals only the recorded group. A
  `testslot.sh` job is `testslot.<pid>`, the pid that `queue-status.sh` shows for it: its wrapper is stopped,
  running or waiting, and gives back its reservation and records. It stops only jobs whose working directory is in
  the worktree you call it from, and refuses the rest (exit 3); `--any` stops another lane's job, for the
  integrator or a stuck job its owner cannot reach. A `benchlock.sh` tag may not start with `testslot.`. Never kill
  a process you did not start. Before any manual kill, confirm in the same command that the
  PID is still yours (`ps -o command= -p <pid>`), because PIDs are reused.
- Never idle while your job waits. Continue the next independent step of your lane in a
  separate worktree, never in the worktree a queued or running job tests. If your lane has no
  independent step, tell the leader in one line.

## Measurements

- Follow the [performance skill](../../performance/SKILL.md) for the A/A landing rule, the
  run records and the measurement method.
- Both sides of a comparison are built with the same build flags. `benchlock.sh` records the
  flags of a job (those of the tree it runs in) in its record and, for a timed run, in
  `benchlock-flags.log`. It does not see what the command builds: a harness that builds the
  two sides itself gives both the same flags and records them with its results.

## Caches and disk

Every go command of a tree uses the build flags of its `hack/goflags` (`-trimpath`), so that
worktrees share the cache entries of packages with the same sources. `hack/gate.sh`, the jobs
of GitHub Actions and the queue scripts add them to each job (the queue scripts once
`wt/slot-tools` holds `hack/build-flags.sh`); a go command outside the queue takes them on the command,
`GOFLAGS=-trimpath go vet ./...`, never from a shell profile or `go env -w`. Without them each
worktree keeps its own copy of every package of the module.

Tests that build generated programs make a unique program per test, so their build cache
entries are never reused. A shared Go build cache once grew past 1 TB and filled the disk.
Every test package that builds generated programs calls `codegentest.SetGoCache` in its
`TestMain`. The queue keeps the shared cache under `SXIR_CACHE_CAP_GB` and trims it
further when the disk is short (`docs/development.md`, Build Cache Size), and starts no job below
`SXIR_DISK_FLOOR_GB`. A full disk also makes memguard stop jobs for memory pressure that is not
theirs: rerun a job that exited 76 while the disk was full. If the disk still fills, find the
producer. Then clean the caches through the queue, with
`SXIR_DISK_FLOOR_GB=0` for that job alone, since the floor refuses it too: build and test caches may always be deleted.
