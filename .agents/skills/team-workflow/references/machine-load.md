# Machine Load and the Run Queue

Many lanes share one machine, with CPU and memory as the bottlenecks. Unthrottled parallel test
runs once drove the load to 180 on 16 cores and slowed every gate. Two engine gates that ran
together once held 17 to 25 GB per long-tier test binary, filled 64 GB of memory and 29 of 30 GB
of swap, and made the machine unstable. Timed measurements also need a quiet machine. So runs fall
into four classes, and every queued job and every gate run within the memory budget (below).

| Run | How |
|:--|:--|
| Docs, spec, site and skill checks (`cd site && go test -count=1 ./...`, the site build and check), `go vet`, deterministic count or charge probes that measure no time | Directly, throttled: `nice -n 15 env GOMAXPROCS=4 ...`. Never queue them. |
| Targeted package tests while developing | Throttled through the test slots: `SXIR_MEM_CLASS=light .agents/scripts/testslot.sh nice -n 15 env GOMAXPROCS=4 go test -p 2 -run '<tests>' -short <pkgs>` (light skips the memory lease, so a long gate that holds it does not hold the run back; a run of whole packages stays heavy) |
| Whole packages of the large test suites (engine, codegen and complexity tests), the root suite, `-tags sxir_long`, `go generate ./internal/backend/... ./internal/runtime/state/sharedsrc ./bench ./internal/frontend/parser ./spec/language/... ./internal/optcatalog`, `hack/test-alpha-parsers.sh`, `hack/test-reference-tags.sh`, the engine and full gates, and any other heavy run that measures no time | Only through the queue, in its shared class: `BENCHLOCK_CLASS=shared .agents/scripts/benchlock.sh <tag> zsh -f -c 'cd <worktree> && ...'` (`run-gate.sh` and `alpha-check.sh` do this) |
| Benchmarks, A/B runs, profiles and any other timed run | Only in a measurement window that the leader declares with the owner, through the queue, exclusive (the default): `.agents/scripts/benchlock.sh <tag> zsh -f -c 'cd <worktree> && ...'` |

Heavy test runs, including the root `go test ./...`, go only through the queue. Docs and site
checks and count probes run directly, throttled.

The number of test slots is one value shared by every lane, kept in `slots/count` of the
state directory: the first `testslot.sh` call creates it from `TESTSLOT_N`, or 1 when that is
unset. Leave `TESTSLOT_N` unset or set it to that count; a call with another value exits 2
before it queues, since a caller counting more slots than the others would claim slots they do
not have, ahead of the queue and beside their holders. Change the count by editing the file
while no slot is held.

## Memory

Every job of `testslot.sh` and `benchlock.sh` (and so of `run-gate.sh` and `alpha-check.sh`),
and every `hack/gate.sh` run, stays within one machine-wide memory budget,
`SXIR_MEM_BUDGET_GB` (GiB, default 32). macOS gives an unprivileged user no kernel-enforced
memory limit: `setrlimit` refuses `RLIMIT_AS`, `RLIMIT_DATA` and `RLIMIT_RSS`,
`memorystatus_control` needs root, and launchd ignores the jetsam limits of a user agent. So the
scripts enforce the budget themselves with `hack/memguard.sh`, `hack/memguard-lib.sh` and the
`internal/testing/memguard` command. The figure is each process's physical footprint, which
includes compressed memory: plain RSS misses it, and it was what grew.

- One ledger for the machine. Every guarded test binary and every job writes what it measures to
  one ledger under `SXIR_MEM_DIR` (default `$SXIR_AGENT_STATE/mem`; the lease, the reports and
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
  `GOMAXPROCS`; each binary's `GOMEMLIMIT` is the budget over `N`, so that the GC works before a
  stop is needed.
- Every job under a watch. A watch measures the job's process group and its leader's
  descendants every second and writes the job's entry.
- The stop. When a binary alone passes the budget, its guard stops it; when a whole job does, its
  watch stops it. When the sum passes the budget, the largest entry that can act is stopped: a
  guard stops its binary (SIGQUIT, so that the goroutine stacks name the running test, then
  SIGKILL, and `memory budget exceeded`), a watch its job (TERM, then KILL five seconds later).
  An owner that has not written its entry for three polls (hung) cannot act, so the next largest
  acts. The watch also stops a job that holds an eighth of the budget or more when the machine
  runs out of memory: the kernel reports critical memory pressure twice in a row, or swap grew by
  `SXIR_MEM_SWAP_GB` (default 4) since the job started.
- A killed guard leaves no uncounted binary: go test kills only its `-exec` program at its
  timeout, so the binary can outlive its guard. Its entry stays in the ledger, measured by the
  other guards and watches, until the binary ends, and they stop it when it is the largest entry
  of a sum over the budget. A killed wrapper leaves no job running: the watch stops a job whose
  wrapper (the `testslot.sh` or `benchlock.sh` process, or a direct gate's) is gone, since no one
  would wait for it and its slot or lock is free for the next job.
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
- One heavy job at a time. A heavy job holds the memory lease while its command runs, whatever
  its run class, so that two gates do not each plan their parallelism (`N`) with the whole
  budget. The lease holder waits for nothing else, and a job that waits for the lease holds neither a
  slot nor a window claim, so no cycle can form (below); waiters are served in arrival order
  (`lease/` under `SXIR_MEM_DIR`). A
  `benchlock.sh` job that waits for it (after it took the class lock) shows `state=memwait`, and
  `benchstop.sh` stops it there too. A heavy `testslot.sh` job does not wait for the lease with a
  slot: it takes a deferred ticket in the lease queue and waits holding nothing (`queue-status.sh`
  lists it). When the lease is free and the job's record is the first, it is the job's turn: it
  claims a slot without waiting and takes the lease at once. A long gate that holds the lease
  therefore leaves the slot to light jobs, instead of idling behind a slot holder that waits for the
  lease. "Why this cannot deadlock and is fair" below gives the argument. A job inside a job uses the outer lease. Jobs are heavy by default, `testslot.sh` jobs
  included, since a slot job may be a whole package suite whose size the script cannot tell;
  targeted runs of a few tests may set `SXIR_MEM_CLASS=light` and skip the lease, and still
  count in the sum.
- Why this cannot deadlock and is fair. What a job can wait for: the class lock, a test slot (claims
  also wait for a window and for a first exclusive job), the memory lease, and a window. A job that
  waits holds only these: a `benchlock.sh` job holds the class lock while it waits for the lease, and a
  heavy `testslot.sh` job holds nothing while it waits; it holds a slot only for the one request for
  the lease at its turn, and gives it back at once when that fails. The lease holder and a running
  job wait for nothing, and a slot is released before the lease. So a job that waits for the lease
  waits for a holder that runs and ends or for waiters ahead of it, a job that waits for a slot waits
  for a holder that runs and ends (a slot holder has the lease or needs none), and the class lock is
  held by jobs that wait only for the lease or for the slots to drain. The tempting order for heavy
  slot jobs, lease before slot, does not hold up: a job that holds the lease while it waits for a
  slot is held back by a window or a first exclusive job, and that exclusive job (or the timed run
  in the window) needs the lease, so each would wait for the other until the window expires. Taking
  the slot first and the lease afterwards, as before the change, has no cycle but idles the slot
  behind a long gate.
  The deferred ticket keeps the order fair. The heavy job's record sits in the lease queue in
  arrival order, so later lease waiters do not pass it. At its turn it claims a slot without waiting
  (`slots/leasewait/<pid>.turn` makes the other claims leave the slot to it for that moment). If it
  finds none, it yields: a waiter behind it may take the lease then (the record says why the job
  yielded and when). A window or an exclusive job that held the claims back (reason gate) lets the
  waiters pass without limit, since the waiter ahead may be that exclusive job and a cycle would
  follow otherwise; a busy slot lets them pass at most three times, after which the lease waits
  for the heavy job, which waits only for the light job that holds the slot and ends. Further
  light jobs do not take the slot while the heavy job has its turn. So a stream of lease waiters
  cannot starve a heavy slot job: it is passed only while a window or an exclusive job holds the
  slots, or by three waiters while a light job holds the slot. The cost: a heavy slot job does not
  run while a gate holds the lease, and a gate queued before it runs first.
- Every job on one queue must use the same version of the queue scripts (`testslot.sh`,
  `hack/memguard-lib.sh`). An older `testslot.sh` takes the slot before its lease ticket and cannot
  pass a deferred record, so with a newer heavy job's ticket ahead of it the two deadlock: the older job
  holds the only slot and waits for the lease, and the newer job has the lease's turn but no slot to
  claim. Lanes that have not rebased start queued jobs from a shared copy of the current scripts
  (`wt/slot-tools`) until they do.
- Timed (exclusive) jobs are guarded and counted like the others, but get no `GOMEMLIMIT` (a timed
  run measures the product's own GC; a timed job nested inside a guarded binary drops the outer
  `GOMEMLIMIT`), and poll less: each binary every 250 ms with its descendants listed every 5 s,
  and the job every 2 s. A poll reads a few kernel counters and rewrites one ledger line.

Exit statuses: memguard exits 1 when it stops a test binary, so that go test reports the
package as failed, and 125 when it cannot start guarding one. A job of `testslot.sh`,
`benchlock.sh` or a direct `hack/gate.sh` run exits 76 when its watch stopped it, when its watch
failed, or when it failed and `events.log` records a stop of one of its test binaries; the
reason is the last line of its output (the gate log for `run-gate.sh`). A command that runs
memguard without these wrappers sees the 1. Each job's id (`<tag>.<pid>.<start second>`)
names it in `events.log`, so that a later job with the same pid is not mistaken for it.

Every job prints its memory peak at its end; `SXIR_MEM_REPORT=1` also prints each test binary's
own peak as the kernel kept it, for measuring a test. `queue-status.sh` shows the lease and the
ledger's entries with their footprints, and the last stops from `events.log`. A stop is a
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
`SXIR_CPU_BUDGET` (default the number of CPUs less 4: 14 of 18 on the M5 Max), so that queued tests,
gates and timed runs never take the machine to 100% and it stays usable. `hack/memguard.sh` keeps
`-p` times each binary's `GOMAXPROCS` within the budget: `-p` is at most the budget over
`SXIR_CPU_PER_TEST` (default 4; 3 binaries at once on the M5 Max) besides its memory bound, and
`GOMAXPROCS` is the budget over `-p` (4), or lower when the caller set it lower. A test's
`-parallel` follows `GOMAXPROCS`, and the compilers that go starts run at most `-p` at a time.
Timed (exclusive) jobs are capped too: `-p 1`, so that one binary runs at a time, with `GOMAXPROCS`
at the budget, so their benchmark names end in `-14` on the M5 Max; benchmarks that set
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

- `.agents/scripts/benchlock.sh <tag> <command...>` waits for the heavy-run lock and then runs
  the command in its own process group. Its record is `runs/<tag>.<pid>`; waiters of both
  classes are served in (`start=`, `seq=`) order. An exclusive job (the default) runs alone. A
  shared job (`BENCHLOCK_CLASS=shared`) runs beside up to K-1 other shared jobs and never beside
  an exclusive one; K is `BENCHLOCK_SHARED`, default one per six cores between 1 and 3. Heavy
  jobs also hold the memory lease, so of the shared jobs only light ones run together. A queued
  exclusive job holds back the shared jobs queued after it, so it is not starved. The rule:
  every heavy run that measures no time is shared; only timed runs (benchmarks, A/B runs,
  profiles) are exclusive. A
  line in `benchlock-stalls.log` is a queue bug: report it.
- `.agents/scripts/benchwindow.sh open [-m MINUTES] <reason>` declares a measurement window
  (default 120 minutes); `close` ends it and `status` shows it. While it is open, new test
  slot claims and shared jobs wait, and the running ones finish. An exclusive job starts only
  when no test slot is held, and while it holds the lock or is first in the queue, new test
  claims wait too. A window past its end stops counting by itself (logged in `window.log`).
  Never run `testslot.sh` inside a benchlock.sh job or the other way round: the job would
  wait for itself. While an exclusive job is first or holds the lock, the stall backstop
  cannot fire either, so an exclusive benchlock.sh run started from inside a test slot
  would deadlock for good: it refuses at once with exit 2 instead (testslot.sh marks its
  command with `SXIR_IN_TESTSLOT`). A `testslot.sh` copy older than the window ignores windows: claim
  slots only through the current script of main.
- Timed runs need mains power. An exclusive job refuses to start, with exit 75 and the
  reason, when the machine is on battery or its charge is under `BENCHLOCK_MIN_CHARGE`
  (default 50, on AC too: charging a low battery under load heats the machine). It checks
  when it queues and again when admitted, then holds the lock for `BENCHLOCK_POWER_LEAD`
  seconds (default 300) in which the power must hold, and refuses the job at a bad reading
  there. While the command runs it reads the power every 30 seconds
  (`power/<tag>.<pid>.log`, passed to the command as `SXIR_POWER_LOG`), stops the command at
  the first bad reading, and exits 75 after the command when any reading failed: its timings
  are invalid, whatever the command returned. Refusals and invalid runs go to `benchlock-power.log`. Shared jobs are not
  checked. On a Mac, a failed `pmset` or a reading naming neither AC nor battery is refused
  like battery. A machine with no probe (not a Mac) runs unchecked: the log notes it and
  keeps the readings. Plug the machine in before a window; never lower the floor to get a
  run through. `SXIR_POWER_CMD` replaces the probe only together with `SXIR_POWER_TEST=1`;
  both are for the script tests, never for real runs.
- `.agents/scripts/queue-status.sh` shows the window, the queue and the power, and exits 1
  when it is stuck (jobs queued, none running), a stall was logged, or an exclusive job is
  queued or running on power that does not allow timing. Inspect at once when it does.
- `.agents/scripts/run-gate.sh LEVEL...` picks the run class of a `hack/gate.sh` level for you.
- Use `zsh -f` for queued commands. A login shell profile can reset PATH and drop `node`.
  The TypeScript parity tests then fail with "Node is required", which is the environment,
  not the change.
- Stop your own job with `.agents/scripts/benchstop.sh <tag>`. It signals only the recorded group. Never kill
  a process you did not start. Before any manual kill, confirm in the same command that the
  PID is still yours (`ps -o command= -p <pid>`), because PIDs are reused.
- Priority: landing gates and checks that unblock another lane go before measurement
  probes and exploratory runs. The leader may move a probe's record later by editing its
  `start=`; do not move it back. The integrator sets the `start=` of a train record ahead of
  every non-train job; only train records are moved forward. Keep probe jobs few and
  batched.
- Never idle while your job waits. Continue the next independent step of your lane in a
  separate worktree, never in the worktree a queued or running job tests. If your lane has no
  independent step, tell the leader in one line.

## Measurements

- Follow the [performance skill](../../performance/SKILL.md) for the A/A landing rule, the
  run records and the measurement method.

## Caches and disk

Tests that build generated programs make a unique program per test, so their build cache
entries are never reused. A shared Go build cache once grew past 1 TB and filled the disk.
Every test package that builds generated programs calls `codegentest.SetGoCache` in its
`TestMain`. If the disk fills, find the producer. Then clean the caches through the queue:
build and test caches may always be deleted.
