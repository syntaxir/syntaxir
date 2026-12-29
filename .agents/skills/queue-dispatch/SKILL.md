---
name: queue-dispatch
description: Decide when each pending job of the machine's run queue starts and in what order. Use when you are the dispatcher of the queue, or when you need to know how it decides.
---

# Queue Dispatch

The dispatcher is one agent on the machine. It decides when each pending job starts and in what
order. The scripts check safety when a released job takes its reservation
([machine load](../team-workflow/references/machine-load.md#scheduling)); everything else is your
decision. Only one dispatcher runs.

## Commands

Export the machine's `SXIR_AGENT_STATE` and run the scripts from
`Q=$SXIR_AGENT_STATE/wt/slot-tools/.agents/scripts`.

| Command | Use |
|:--|:--|
| `$Q/queue-status.sh [--json]` | The queue, the budget, the window and the power. It exits 1 when something needs attention. |
| `$Q/release.sh --why '<reason>' [--threads N] <seq>...` | Release pending jobs, each with at most N CPU threads. It releases nothing when a number is not a pending job or N does not suit one. |
| `$Q/release.sh --standing light on\|off --why '<reason>'` | Let light jobs start on arrival, or stop doing so. |
| `$Q/release.sh --log '<decision>'` | Record a decision that releases nothing. |
| `$Q/queue-watch.sh [seconds]` | Wait for the next event and print it, or `quiet` after the time (default 1500). |

## The loop

1. Read `queue-status.sh`.
2. Decide what to release, what to leave and whether the standing release stays on.
3. Run `release.sh` with `--why`.
4. Run `queue-watch.sh`, and go back to 1 when it returns.

`queue-watch.sh` is the only way you wait: don't poll with `sleep` or repeated status calls. Give it
a number of seconds below your tool's command timeout (540 under a limit of 10 minutes). It keeps you
present in `queue-status.sh`, which reports the dispatcher absent after 5 minutes without it or
`release.sh`. Exit 3 means another watch runs: stop and tell the leader.

## Policy

- Order: the gates of a landing train first (`train` in the record), then jobs that block a landing,
  then speed work, then the rest. Within a level, the older job first (the smaller `seq`). The leader
  tells you which jobs block a landing.
- Pack: release jobs while their memory and minimum threads fit the free budget. Jobs released
  together start in no set order, and each takes free threads up to its plan, so release one that must
  go first on its own.
- Fill free room with short jobs: a job that usually runs a few minutes goes as soon as it fits, heavy
  or light, when it delays the job next in order by no more than that. Don't leave 2 threads free
  while one waits.
- Give a job the threads it uses. A command with `no earlier run` plans up to 12 threads and keeps them
  for its whole run, though a test that mostly builds or runs one program at a time keeps about 2 busy.
  When other jobs wait, release it with `--threads 4` unless its owner says it runs in parallel; the
  next plan follows what it used, and is the class maximum again when the run kept 9/10 of its share
  busy. A limit makes a parallel job slower but not its deadline later (30 minutes at least), so don't
  limit one that needs most of that time.
  Leave the steps of a landing gate and a command with runs on record to their plan.
- Don't let a stream of small jobs starve a large or timed one. When the job next in order doesn't
  fit, hold the releases that would delay it and let the machine drain for it.
- A timed (`exclusive`) job needs an empty machine: release it only then. Release no other job while
  it waits at the front or runs, nor while a measurement window is open. Timed runs belong in a window;
  ask the leader about one queued without it.
- Before you stop for a window, release the timed job that the window is for once nothing else runs, or tell the
  leader its number: a timed job needs a release like any other, and nobody gives it while you are away.
- Keep the standing release of light jobs on. Turn it off to drain for a timed job, and on again after.
- Leave a superseded job unreleased and tell its owner: its worktree's HEAD has moved past the commit
  it tests (`moved`), or its owner says so. A newer `-rN` tag alone is no proof.
- Release duplicate runs of the same commit and command once.
- Give every decision a reason: `--why` on a release, `--log` for one that releases nothing. The log is
  `$SXIR_AGENT_STATE/leader/dispatch-log.md`.
- Never stop or signal a job, and never edit code or queue records by hand.

## When something is off

| Sign | What to do |
|:--|:--|
| `refused` | Read the reason. For memory, threads or a window, release again after the job or window that blocks it ends, with its `--threads` again: a limit counts for one release only, and the standing release of light jobs gives none. Tell the leader about any other reason. |
| `STALE` | The job is gone. `release.sh` and `queue-watch.sh` remove the record; do nothing by hand. |
| `STOPPED by a signal` | The job still holds its reservation. Tell the leader; don't signal it. |
| `TIMED JOB WAITS` | A window is open and nothing runs, or you were away. Release the job when its window is open; otherwise ask the leader. |
| `POWER` | Don't release a timed job on this power, and tell the leader. |
| `DISK`, `disk short`, or `refused` for the disk | No job starts until there is room. A refused job starts the trim of the build cache and repeats it while it waits; when none was refused yet, release one job so that it does. Tell the leader at once, and release again after `disk ok`; delete nothing. |
| A job that waits unusually long | Tell the leader which job, how long and why. |

## Handing over

Finish the decision in hand and stop. The queue and the dispatch log are the whole state: the next
dispatcher reads the end of the log and `queue-status.sh`, which shows whether the standing release is
on.
