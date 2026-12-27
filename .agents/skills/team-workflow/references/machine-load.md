# Machine Load and the Run Queue

Many lanes share one machine, with CPU and memory as the bottlenecks. Unthrottled parallel test
runs once drove the load to 180 on 16 cores and slowed every gate. Two engine gates that ran
together once held 17 to 25 GB per long-tier test binary, filled 64 GB of memory and 29 of 30 GB
of swap, and made the machine unstable. Timed measurements also need a quiet machine. So runs fall
into four classes, and every queued job and every gate run within the memory budget (below).

| Run | How |
|:--|:--|
| Docs, spec, site and skill checks (`cd site && go test -count=1 ./...`, the site build and check), `go vet`, deterministic count or charge probes that measure no time | Directly, throttled: `nice -n 15 env GOMAXPROCS=4 ...`. Never queue them. |
| Targeted package tests while developing | Throttled through the test slots: `SXIR_MEM_CLASS=light .agents/scripts/testslot.sh go test -run '<tests>' -short <pkgs>`. The wrapper sets `-p` and `GOMAXPROCS` from the job's CPU share, so the command names neither: a go command that names `GOMAXPROCS` or `-p` is refused before it queues. A light or heavy run without a history of its command reserves the typical peak of its class and kind of command, a light one at least `SXIR_MEM_LIGHT_GB` (default 4 GiB) (see Memory reservations below), and runs beside the other jobs that fit |
| Whole packages of the large test suites (engine, codegen and complexity tests), the root suite, `-tags sxir_long`, `go generate ./internal/backend/... ./internal/runtime/state/sharedsrc ./bench ./internal/frontend/parser ./spec/language/... ./internal/optcatalog`, `hack/test-alpha-parsers.sh`, `hack/test-reference-tags.sh`, the engine and full gates, and any other heavy run that measures no time | Only through the queue, in its shared class: `BENCHLOCK_CLASS=shared .agents/scripts/benchlock.sh <tag> zsh -f -c 'cd <worktree> && ...'` (`run-gate.sh` and `alpha-check.sh` do this) |
| Benchmarks, A/B runs, profiles and any other timed run | Only in a measurement window that the leader declares with the owner, through the queue, exclusive (the default): `.agents/scripts/benchlock.sh <tag> zsh -f -c 'cd <worktree> && ...'` |

Heavy test runs, including the root `go test ./...`, go only through the queue. Docs and site
checks and count probes run directly, throttled.

The number of test slots is one value shared by every lane, kept in `slots/count` of the
state directory. It follows from the CPU budget: the most heavy jobs that the CPU admission of
their reservations can let run at once (each gets at least 2 threads of the heavy jobs' part of
`SXIR_CPU_BUDGET`; 6 with the default budget of 14), so that the slots never hold back a job that
its memory and CPU reservations would admit. The reservations bound the work on the machine; a
fixed count below them only left room idle while jobs queued. A `testslot.sh` call without
`TESTSLOT_N` writes that count to the file when it differs, except inside a reserved job, whose
`SXIR_CPU_BUDGET` is its own share: there the count, and the defaults of the light and shared counts,
come from the machine's default budget. `TESTSLOT_N` sets the count for a test
of the queue; a call with a value other than the file's exits 2 before it queues, since a caller
counting more slots than the others would claim slots they do not have. The slot waiters are served in arrival order, a landing train's first.
Copies of the scripts from before the counts followed the budget read their counts when they start
(the test slots of `slots/count`, whose value before a current copy first rewrote it stays in
`slots/count.earlier`; 1 light one; one shared `benchlock.sh` holder per six CPUs, from 1 to 3; 1 light
one) and count every holder of their lane. So that their waiters are not starved by the larger counts of the current copies, a
current waiter marks its record (`slots/newq/`, `benchlock-new/`), and while an unmarked waiter is
queued before a current one, the current one claims ahead of it only within those counts: the stall
backstop of `testslot.sh` claims while the holders and itself stay below them, or while no slot is held
at all (a slot left free that long is one the earlier waiter does not take), and `benchlock.sh` admits
shared and light jobs with those counts, its stall backstop counting the lock free only while no holder
that the earlier waiter counts holds it (a lock left free that long is one the earlier waiter does not
take: it is stopped or stuck). Only the default counts of
those copies are kept: a count set in their environment below the default (in practice
`BENCHLOCK_SHARED`) is not protected; one above it only lets them start sooner. A waiter touches its queue
record at every poll; a record not touched for `TESTSLOT_STALE` seconds (default 10) belongs to a
waiter that does not poll (one started by an older copy of the script, or a stopped one) and is
passed over without being removed, so that it does not hold every waiter behind it.

## Memory

Every job of `testslot.sh` and `benchlock.sh` (and so of `run-gate.sh` and `alpha-check.sh`),
and every `hack/gate.sh` run, stays within one machine-wide memory budget,
`SXIR_MEM_BUDGET_GB` (GiB, default 44). macOS gives an unprivileged user no kernel-enforced
memory limit: `setrlimit` refuses `RLIMIT_AS`, `RLIMIT_DATA` and `RLIMIT_RSS`,
`memorystatus_control` needs root, and launchd ignores the jetsam limits of a user agent. So the
scripts enforce the budget themselves with `hack/memguard.sh`, `hack/memguard-lib.sh` and the
`internal/testing/memguard` command. The figure is each process's physical footprint, which
includes compressed memory: plain RSS misses it, and it was what grew.

The settings that divide the machine are read by each job from its own environment, and each job
admits itself by them: `SXIR_MEM_BUDGET_GB`, `SXIR_CPU_BUDGET`, `SXIR_MEM_LIGHT_RESERVE_GB`,
`SXIR_CPU_LIGHT_RESERVE`, `SXIR_MEM_LIGHT_GB`, `SXIR_LIGHT_SLOTS`, `SXIR_MEM_BARRIER_BYPASS` and
`BENCHLOCK_SHARED`. They
are machine-wide: every lane must run with the same values, which the defaults give, so leave them
unset in a lane, and change one only for every lane at once (in the environment that every agent
starts with). A job with other values would admit itself by a different division of the same
holders: a smaller reserve in one job lets heavy jobs into memory that the others keep for light
jobs, and a different light slot count changes which light slots a job may take.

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
- Memory reservations: a job runs when its reservation fits. Before its command runs, a job reserves
  memory together with its queue entry: a `testslot.sh` slot or the `benchlock.sh` class lock is taken
  with the reservation, atomically, under the reservation lock (`reserve/.lock`). Jobs run together while
  their memory reservations sum within `SXIR_MEM_BUDGET_GB` and their CPU shares within `SXIR_CPU_BUDGET`.
  A job waits, holding nothing, until both fit. The memory reservation is the largest peak of the command's
  last 10 runs (its history under `reserve/history/`, keyed by `mg_key` in `hack/memguard-lib.sh`: the
  command as typed, with the worktree paths written as `WT` and the output options' values dropped), plus
  21/16 of it (a quarter, and 5% more) and 256 MiB, at most the budget. A heavy command without history reserves the typical peak
  of its kind with the same margin, at least `SXIR_MEM_DEFAULT_FLOOR_GB` (default 4): the
  `SXIR_MEM_DEFAULT_PCT` percentile (default 90) of the peaks of the heavy commands in the history (the
  history records each command's class; light and timed runs do not count), of the gates or of the other
  commands, and the whole budget (less the memory reserve below) while the history holds fewer than `SXIR_MEM_DEFAULT_SAMPLES` (default 5)
  of its kind. A light one reserves the same percentile of the light commands of its kind with the margin,
  at least `SXIR_MEM_LIGHT_GB` (default 4), and `SXIR_MEM_LIGHT_GB` while the history holds fewer than
  `SXIR_MEM_DEFAULT_SAMPLES` of them. A default that is too small costs a rerun, never the budget, and the job's peak becomes its history.
  The last `SXIR_MEM_LIGHT_RESERVE_GB` of the budget (default `SXIR_MEM_LIGHT_GB` times `SXIR_LIGHT_SLOTS`, or `SXIR_MEM_LIGHT_GB` alone when that is unset, 4 GiB; none
  when that is more than half the budget) are the memory reserve of the light jobs: the heavy jobs together reserve at
  most the budget less it, even while it is idle, and a job admitted as heavy plans at most that (a heavy command
  without history reserves the budget less the reserve, not the whole budget). A light job reserves from the whole
  budget. Heavy holders of a copy of the scripts from before the reserve do not keep it. The live reservations are
  `reserve/holders/<pid>`, one line each (pid, bytes, threads, tag, class, start); `queue-status.sh` lists them.
  Only a run that tells the peak enters that window: one that completed (exit 0, not stopped) or that its
  reservation stopped, with the peak it reached, so its rerun reserves more. A run that ended early otherwise (it
  failed, ran past its limit, or was stopped for the machine's budget) gives a lower bound only, which enters
  the window only when it is above the window's largest peak (it then takes a place in the window as any run
  does). Each peak keeps the class of its run, and the history's class is that of its largest peak. A queued `go test` never uses the test cache
  (its `-exec` makes results uncacheable), so a completed run ran every test. A peak of long ago (an old
  regression, a branch that has gone) ages out after 10 later runs. A change that makes a command's
  peak lower (a landing that makes a test package hold less memory) reaches its reservation at once only when its
  history is forgotten:
  `hack/memguard.sh reset-history <key>...` removes the history of each key under the reservation lock and
  prints the peak it forgot. The key is the command as `mg_key` keys it, or `gate:<step>` for a gate step
  (`gate:test-print.0`; a package that runs in shards has one step, and so one key, per shard). The step of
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
  A worktree whose `hack/gate.sh` predates the steps as jobs still runs its gate as one job, with a note to rebase onto main.
- The cap and the rerun. A job's reservation is its memory cap (`SXIR_MEM_CAP_GB`). A command
  that passes it is stopped by its guard or watch with `memory reservation exceeded`; its peak goes
  into the history, and the wrapper reruns the job (`mg_rerun_how`, `SXIR_MEM_RERUN=<bytes passed>`): the
  rerun reserves its peak as a known command does (peak × 21/16 + 256 MiB, from the larger of the history's
  peak and the bytes it passed, in place of a declared reservation), so it reserves more than it passed.
  While that is less than the most its class may reserve shared (the budget less the memory reserve for a
  heavy job, the whole budget for a light one), the rerun is shared and runs beside the other jobs; a shared
  rerun that is stopped again reruns the same way, each time with more. When it reaches that most,
  the job reruns alone (`SXIR_MEM_ALONE=1`), once. A reservation of the whole budget is never stopped as a
  reservation: passing it is a stop for the budget. The rerun starts from the caller's environment (`mg_env_restore`), so it
  plans the machine's CPU budget and wires its guard anew rather than keep the stopped run's share. This holds for `testslot.sh` and `benchlock.sh` (shared jobs), and for a direct
  `hack/gate.sh` run through `mg_run` (a gate run outside `run-gate.sh`). A command that passes the whole budget fails as before (exit 76),
  and a stop of a rerun alone is not rerun.
- Waiting jobs leave the locks to the job whose turn it is. At each poll a waiter first looks without a lock
  (`must_wait` in `testslot.sh`, `mg_res_held` in `hack/memguard-lib.sh`): while the barrier holds it back, its lane
  is full or it is behind another waiter, it waits and takes no lock. The look only ever decides to wait; every
  admission is decided under the locks, where one `ps` reads all the processes, and a job that the barrier holds
  back still tries there once a minute. The job whose turn it is waits for the claim lock in the kernel.
- Waiting holds nothing, and a big job is not starved. A job that does not fit waits with nothing
  held. When a job that is first in line in its own queue (its turn is due) does not fit, in memory or in
  threads, it joins the memory waiters at that first refusal (`reserve/waiters/`, numbered in arrival
  order across every queue: test slots, `benchlock.sh` and direct gate runs alike). The oldest live waiter
  holds the barrier (`reserve/barrier`, its class in `reserve/barrier.state`, the jobs that passed it in
  `reserve/barrier.passes`), however seldom its queue polls, and no later waiter takes it. While a heavy
  or light job holds the barrier, a later job that fits beside the reservations passes it by backfill:
  only when it cannot delay the barrier's job past its shadow time. A holder of the current scripts has a
  deadline (its admission plus its time limit, recorded in `reserve/times/<pid>`), and the shadow time is the earliest
  of now and those deadlines at which the barrier's job fits, once the holders due by then have ended
  (the reserves of the light jobs count as held for a heavy one). A job passes when its own deadline
  comes by the shadow time, or when the barrier's job still fits at the shadow time beside it, in memory,
  in threads and in the slots of its queue: a job may not take the slot of its lane (test slots, light
  test slots, shared or light `benchlock.sh` holders) that the barrier's job needs then. A refused job
  records its lane and its count in `reserve/waitslot/<pid>`; for a waiter of an earlier copy, which
  records none, its script names the lane and the counts of those copies count (the test slots of
  `slots/count` before a current copy first rewrote it, kept in `slots/count.earlier`; 1 light one; one
  shared holder per six CPUs, from 1 to 3; 1 light one). Else it waits, with the shadow time in its reason. So any number of small or short jobs use the room that the
  big job cannot use yet, and none of them moves the time by which it starts. `SXIR_MEM_BARRIER_BYPASS`,
  when set, caps the passes per barrier (0 keeps the order strict); unset, there is no cap. No job passes the
  barrier of a job that must run alone: a rerun alone, whose peak needs more than a shared job of its class may reserve, or a timed (exclusive) run, which must start on
  time. The barrier's wait is bounded by its shadow time when it took the barrier, the latest deadline of
  the holders then, plus the moment a stopped job takes to end; timed runs and a landing train's jobs,
  which go first, aside. A deadline is the job's time limit (below: at most 8 hours unless
  `SXIR_TIME_LIMIT` declares more), grown for a job first in line that starts with fewer threads than its
  plan, or what a rerun has left. A holder that records no deadline (one of an older copy of the scripts,
  which records no times) counts as ending by its admission (when its holder record was written) plus the
  8 hours. Its own watch keeps that deadline, except for a job that declared a longer limit or raised the
  floor past it, a limit grown for a share below its plan, and a copy older than the time limits, which has
  none. Only one that outlives that
  leaves no shadow time while the barrier's job needs it to end: jobs that fit then pass when they leave it
  its slot, and the wait is bounded by that holder and the deadlines of those jobs. Earlier copies
  of `hack/memguard-lib.sh` count passes in `reserve/barrier.state` against a fixed limit; the state always
  holds more passes than any such limit, so they let no job pass a barrier by their count (the light reserves
  aside). One that is first to see a new barrier resets the state, and may then let up to its limit pass
  without the shadow time, until a job of the current copy tries under the lock and restores it: the
  barrier's job does five times a second in `testslot.sh` and a direct run, and once a poll
  (`BENCHLOCK_POLL`, default 20 seconds) in `benchlock.sh`, while its queue lets it try. Such copies run
  beside the current one only while a switch drains (rollout, below). A waiter that reserves, ends or dies (a zombie
  counts as dead) leaves the order, and the next one holds the barrier; a stopped waiter (`SIGSTOP`,
  job control) is out of the order while it stays stopped and keeps its record and its place for when
  it runs again; a job that its reservation
  stopped reruns and, if refused again, joins the order anew with a new arrival. A timed (exclusive) job needs the whole budget and ignores
  the barrier without counting as a pass; it waits only for the test slots to drain, as before.
  `queue-status.sh` lists the waiters in order.
- A landing train goes first. `train.sh` sets `SXIR_TRAIN` for its gate, and a job with it that
  starts in the train's worktree (`wt/train-<name>`; elsewhere the variable changes nothing) takes a
  place before every other waiter, in the test slots and in the memory order (arrivals 1 to 999; the
  other jobs count from 1000), so it holds the barrier as soon as it does not fit. While it does, a heavy
  job passes only when it takes nothing that a waiting job of a train would get by its start. The starts of
  the waiting train jobs that came before it (all of them for a job of no train; stopped ones left out) are
  planned in arrival order: each starts at the earliest time at which it delays none of the train jobs before
  it, that is, it fits beside the holders and those that run then and again at each of their later starts
  before it ends, with the threads of its plan (not the fewer that the first may start with). So a small
  later job may start in a gap before a large earlier one, as the queue lets it. At each of those
  starts before the job's own deadline, the job must fit beside the train jobs that run then, together, and
  leave them their slots. `SXIR_MEM_BARRIER_BYPASS` does not cap these passes. While the start of any of them
  is not known (it needs a holder past the deadline assumed for it, or a train job before it without a limit, to end) or
  one must run alone, nothing passes. So the room beside a train's large jobs stays in use while they wait,
  and no train job starts later than its planned start or gets less for a pass.
  Running jobs are not stopped, and the waiters it passes keep their order. `benchlock.sh` keeps its own order by
  start time; a train's job there goes first only in the memory order.
- Why this cannot deadlock. A waiting job holds nothing, its queue turn included: neither queue ranks
  a job that its reservation refused (a timed job aside, which ignores the barrier), so the jobs
  queued behind it in its own queue, the barrier's job among them, still try their reservation.
  Otherwise a refused job ahead in `benchlock.sh` order would wait for the barrier while the
  barrier's job, behind it in that order, waited for its turn. So a wait points only at running holders,
  which run to their end without waiting for memory, at the barrier job, which waits only for holders,
  or at queue order (windows, a first exclusive job, a slot holder that runs to its end). No job that
  waits holds anything that another waits for, so no cycle can form. The barrier makes the order
  fair: once a job is first in line, a later job passes it only when that keeps its shadow time, so a
  stream of small jobs cannot starve a big one. The cost: a long job that would fit now waits when it
  would still hold, at the shadow time, room that the big job needs. A job inside a reserved job (`SXIR_MEM_RESERVED`) keeps
  the outer reservation.
- Rollout and old jobs. Every job on one queue must use the same version of the queue scripts
  (`testslot.sh`, `benchlock.sh`, `hack/memguard-lib.sh`). A job of an older version takes its slot
  or class lock without a reservation, so its memory is not counted in the reservations: a newer
  job can then start beside it and the two can together exceed the reservation budget. The machine-wide
  guard (the ledger and its stops at `SXIR_MEM_BUDGET_GB`) still counts and stops the old job's memory,
  but not before the reservations have over-committed. The shared copy `wt/slot-tools` is a symbolic link to
  one detached worktree per version, `wt/slot-tools-<sha>`. A new version is a new worktree, and the link is
  switched by a rename (`ln -s slot-tools-<new> slot-tools.new && mv -h slot-tools.new slot-tools`), never by a
  checkout in place: the scripts resolve their own directory once when they start, so a job that waits or runs
  keeps the version it started with, its rerun included. A switch that changes how the queue's files are read
  or written still waits until `queue-status.sh` shows no job of the old version queued or running. The
  backfill is such a change: it rewrites `slots/count` and keeps the count before in `slots/count.earlier`,
  keeps the passes in `reserve/barrier.passes` (`reserve/barrier.state` always holds 999999), and adds
  `reserve/times`, `reserve/waitslot`, `reserve/waittime`, `slots/newq` and `benchlock-new`. What the current
  copy does for a job of an earlier copy (its slot by the defaults of its copy, its barrier state restored)
  bounds the harm of one that is still queued by mistake; it does not make a mixed queue fair. An old
  version's worktree is removed once no process runs from it. Lanes run the queue scripts from the shared copy
  (`$SXIR_AGENT_STATE/wt/slot-tools/.agents/scripts/run-gate.sh`, `testslot.sh`, `benchlock.sh`, `benchstop.sh`,
  `benchwindow.sh`, `queue-status.sh`, `alpha-check.sh`) with their own worktree as the current directory:
  `run-gate.sh` and `alpha-check.sh` check the worktree they run in, and `testslot.sh` and `benchlock.sh` run the
  command in the current directory, so a switch of the link reaches every lane at its next job without a rebase.
  The link moves the queue scripts and the `hack/memguard.sh` and `hack/memguard-lib.sh` beside them, not the
  lane's `hack/gate.sh`: a gate runs the gate script of the worktree it checks, so its steps and their levels stay
  the lane's own until it rebases. A lane that runs its own copy of the queue scripts instead
  (`.agents/scripts/...` of its worktree) queues with the version of its last rebase.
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
cannot hold a reservation without bound and has a deadline for the backfill of the barrier; its steps have their
own limits. The deadline counts from the job's admission, recorded with the deadline in
`reserve/times/<pid>`; the start time in a holder record and in `ledger` is the process start (`ps` lstart),
which includes the time the job waited in the queue, so it names the process and is not its run time.
`queue-status.sh` shows each holder's admission and deadline. The gate summary gives each step's run
time net of its queue waits (`ran Rs`), the figure that the limit counts. At the deadline the watch sends QUIT to
the job's test binaries (so that each prints the stacks of the test that hung while `go test` still runs to print
them), then TERM three seconds later, and KILL thirty seconds after that. The job exits 77 and is never rerun, with
the last line `FAILED: time limit <limit> exceeded after <run time> of running (<attempts> attempts); <job>`,
which `events.log` gets too. A gate step that exits 77 fails the gate. The limit is fixed when the job is
admitted, so `SXIR_TIME_LIMIT` must be set when the job is queued.

Every job prints its memory peak at its end; `SXIR_MEM_REPORT=1` also prints each test binary's
own peak as the kernel kept it, for measuring a test. `queue-status.sh` shows the reservations, the barrier and the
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
gates and timed runs never take the machine to 100% and it stays usable. The CPU share of a job does
not depend on its memory. A job's class sets its maximum: a heavy job and a gate 12 threads (3
binaries of `GOMAXPROCS` 4), a light job 4 threads, and a timed (exclusive) job or a rerun alone the
whole CPU budget. Below the class maximum, the command's last runs plan it: each run's CPU time over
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
only with at least 2 threads free (1 when the budget is 1), together with its memory; a job that gets
too few threads waits, and takes the barrier like one that does not fit in memory.

The last `SXIR_CPU_LIGHT_RESERVE` threads of the budget (default 2) are the reserve of the light jobs: the heavy
jobs together hold at most the budget less the reserve, even while the reserve is idle, so that a trivial step
never waits hours behind heavy ones. A job is light only explicitly: a gate step named light in `hack/gate.sh`
`run_step` (build, vet, vet-tags, the site steps, generate, and the archtest steps), a job queued with
`SXIR_MEM_CLASS=light`, or a heavy command whose recorded history shows it small (a peak under
`SXIR_MEM_SMALL_GB`, default 2 GiB, and runs that plan at most 2 threads; `hack/memguard.sh plan` prints the
class it is admitted as). A light job takes threads from the whole budget and is admitted with at least 2, even
when queued with `SXIR_CPU_AT_PLAN=1`. While a heavy job holds the barrier, whether it waits for memory or for
threads, a light job that fits in both reserves of the light jobs beside the light holders (its memory within
`SXIR_MEM_LIGHT_RESERVE_GB` and the budget, its threads within `SXIR_CPU_LIGHT_RESERVE`) passes it without counting a
pass: the heavy job can never take reserved memory or a reserved thread. The pass must not keep the heavy job from
ever starting, so it also needs the heavy job either to fit beside the memory reserve (its memory, which it records
in `reserve/waitbytes/<pid>`, at most the budget less the reserve) or to wait for threads now (the heavy jobs' free
threads fewer than it needs, which it records in `reserve/waitcpu/<pid>`; for an older copy that records none, fewer
than all of the heavy jobs' threads). A heavy job of an older copy, which plans a command without history at the
whole budget or records no memory, waits for a machine without reservations; once the heavy holders' threads are
free, the light jobs pass it only by the backfill rule, which counts such a job as fitting once no job holds,
so it starts when they end. A light barrier,
and the barrier of a job that runs alone, are passed as before. Light jobs
also wait in lanes of their own, so that they never wait in line behind heavy ones: `testslot.sh` keeps
`SXIR_LIGHT_SLOTS` slots (default the most light jobs that the CPU budget admits, 7 by default) for them, numbered from `slots/1001` beside the heavy slots, with their
records in `slots/light/queue/`, and `benchlock.sh` as many holders of its shared class
(`benchlock/shared/light.<tag>.<pid>`, which do not count toward the shared slots; the records are marked in
`benchlock-light/queue/`), each ranked only among the light jobs. A window, an exclusive job queued first and the
reservation still hold a light job back, and an exclusive job waits for the light holders as for the test slots.
So does an exclusive job of a copy of the scripts from before the light lanes, which counts every numbered test
slot and waits while `benchlock/` exists; the test claims of such a copy wait for a light holder as for a heavy
one. `SXIR_LIGHT_LANE=0` turns the lanes off (the script tests
of the slots do). The
reserve applies only when the heavy jobs keep at least 2 threads beside it. A job queued with
`SXIR_CPU_AT_PLAN=1`, as each step of a gate under `run-gate.sh` is, is admitted only with its whole planned
maximum: it keeps its share for its whole run, so a long step that started on the few threads free at the
moment would run far longer than planned. The one exception is the job first in line once no other job takes the threads
that free up (it is a train's, whose passes are judged against the threads of its plan, so none takes them; its passes are used up; or no heavy waiter that waits would be
admitted with the free threads, because it does not fit in them or the backfill keeps it from passing): it starts with the free threads, at least half its plan, and says so, with its time limit
grown by its plan over its share, since waiting for its whole plan would leave the threads idle while a long holder
runs. A job alone in line waits for its plan: it holds nobody back. A job that runs
alone always waits for its plan. The share is the job's `SXIR_CPU_BUDGET`. `hack/memguard.sh` keeps `-p` times each binary's `GOMAXPROCS` within the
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
at the whole budget, so their benchmark names end in `-14` on the M5 Max; benchmarks that set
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

- `.agents/scripts/benchlock.sh <tag> <command...>` waits for the class lock and then runs
  the command in its own process group. Its record is `runs/<tag>.<pid>`; waiters of both
  classes are served in (`start=`, `seq=`) order. An exclusive job (the default) runs alone. A
  shared job (`BENCHLOCK_CLASS=shared`) runs beside up to K-1 other shared jobs and never beside
  an exclusive one; K is `BENCHLOCK_SHARED`, default the most heavy jobs that the CPU budget admits (6
  by default). Every job
  also reserves memory (below), so shared jobs run together while their reservations fit. A queued
  exclusive job does not hold back every shared job behind it: a shared job may run before each queued
  exclusive job ahead of it, at most `SXIR_BENCHLOCK_PASSES` times per exclusive job (default 2), each job
  counting on its own. Once that count is spent, every later shared job waits behind the exclusive job, so
  the exclusive job starts after at most that many jobs ahead of it, whatever a gate's length: a gate's steps
  are separate jobs and count too, which is the reason a long gate cannot hold the exclusive job back
  (`sxir_pass_take` in `lib.sh`). The rule:
  every heavy run that measures no time is shared; only timed runs (benchmarks, A/B runs,
  profiles) are exclusive. A
  line in `benchlock-stalls.log` is a queue bug: report it. A job that memory or CPU threads
  refuse does not count the free lock toward a stall: the reservations hold it back, not the queue.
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
- `.agents/scripts/queue-status.sh` shows the window, the queue (one line per record), the
  reserved memory and CPU threads out of their budgets, the threads of the heavy jobs beside the
  reserve of the light jobs, the light lanes and their waiters, and the power, and exits 1
  when it is stuck (jobs queued, none running), a stall was logged, or an exclusive job is
  queued or running on power that does not allow timing. Inspect at once when it does.
- `.agents/scripts/run-gate.sh LEVEL...` picks the run class of a `hack/gate.sh` level for you.
- Use `zsh -f` for queued commands. A login shell profile can reset PATH and drop `node`.
  The TypeScript parity tests then fail with "Node is required", which is the environment,
  not the change.
- Stop your own job with `.agents/scripts/benchstop.sh <tag>`. It signals only the recorded group. A
  `testslot.sh` job is `testslot.<pid>`, the pid that `queue-status.sh` shows for it: its wrapper is stopped,
  running or waiting, and gives back its slot and reservation. It stops only jobs whose working directory is in
  the worktree you call it from, and refuses the rest (exit 3); `--any` stops another lane's job, for the
  integrator or a stuck job its owner cannot reach. A `benchlock.sh` tag may not start with `testslot.`. Never kill
  a process you did not start. Before any manual kill, confirm in the same command that the
  PID is still yours (`ps -o command= -p <pid>`), because PIDs are reused.
- Requeue your waiting jobs when a switch of the queue scripts waits for the old version to drain
  (rollout, above), so that it does not wait behind a long queue. Requeue only your own jobs, and only
  while they still wait. Restarting a running job would waste its work, so let those end.
  1. List your waiting jobs of the old version from your lane worktree. A `testslot.sh` record (in `slots/queue/`, or
     `slots/light/queue/` for a light job) of a version before the backfill has no mark in `slots/newq/`, and a queued `benchlock.sh` record has
     none in `benchlock-new/`:
     ```sh
     S=$SXIR_AGENT_STATE
     find "$S/slots/queue" "$S/slots/light/queue" -type f ! -name '.*' 2>/dev/null |
       while read -r f; do [ -e "$S/slots/newq/${f##*/}" ] || echo "testslot.$(cut -d' ' -f1 "$f")"; done
     find "$S/runs" -type f ! -name '.*' 2>/dev/null |
       while read -r f; do n=${f##*/}; grep -q '^state=queued' "$f" || continue; [ -e "$S/benchlock-new/$n" ] || echo "${n%.*}"; done
     ```
  2. For each job of yours on that list, stop it with `$Q/benchstop.sh <tag>`, or `testslot.<pid>` for a
     test slot job. It refuses another lane's job (exit 3); leave those to their lanes. The step of a
     gate (`<gate tag>.<step>`) is requeued with its gate: stop the gate's tag and run the gate again.
  3. Once the link points at the new version, start the same command again through `$Q`. It queues
     behind the waiters already there, so its place in line is lost.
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
