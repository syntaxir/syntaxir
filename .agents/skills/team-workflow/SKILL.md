---
name: team-workflow
description: Run SyntaxIR development as a team of parallel lanes on one machine. Covers the per-machine state directory, worktrees, the landing train and its gates, the heavy-run queue, briefs, reviews, handovers and Issue #1 sync. Use when you lead or join a multi-lane session, integrate branches onto main, or run heavy tests or measurements next to other agents.
---

# Team Workflow

Several lanes develop in parallel. Each lane is one stream of work with its own worktree,
branch and issue. One leader plans, decides and talks to the owner. The members implement.
One integrator lands ready branches on main in trains. Independent reviewers judge
high-impact work. A light backlog writer handles only the backlog issues and Issue #1;
documentation is a member lane like any other. One dispatcher, the `queue-dispatcher` agent that
the leader starts, decides when each job of the run queue starts
([queue-dispatch skill](../queue-dispatch/SKILL.md)). A developer working alone does every role:
the landing train is then that developer's own gate run before pushing main.

Durable state lives in remote branches and GitHub issues. A fresh clone on a clean machine
can work the same way. It does not resume someone else's intermediate files. The per-machine
state directory below is disposable coordination scratch.

## Set up a machine

1. The state directory is `$SXIR_AGENT_STATE`, an absolute path that every lane on the machine
   exports, for example `${XDG_STATE_HOME:-$HOME/.local/state}/sxir-team`. It has no default: the
   scripts stop when it is unset, so no lane can fall into a private queue. The scripts in
   `.agents/scripts/` create it, its queue files and `wt/` on first use; `AGENTS.md` lists them
   with their usage. They need `bash`, `git`, `perl` and `python3`.
2. Create `$SXIR_AGENT_STATE/review/` for handovers, and `landing-train.md` with the format line
   from [landing train](references/landing-train.md).

Layout: `landing-train.md` (the live queue of candidates), `landing-train-archive.md` (history
moved out of it), `mem/` and `runs/` (queue records; only the scripts write them),
`leader/dispatch-log.md` (the dispatcher's decisions), `review/<lane>/` (handovers, review reports,
design notes), `wt/<name>/` (worktrees).

## References

Read the ones your role needs.

- [Lanes, worktrees and commits](references/lanes-and-worktrees.md): every member.
- [Machine load and the run queue](references/machine-load.md): before you run any test,
  generation or benchmark.
- [Queue dispatch](../queue-dispatch/SKILL.md): the dispatcher.
- [Landing train](references/landing-train.md): before you submit READY, and for the integrator.
- [Briefs, reviews and handovers](references/briefs-reviews-handovers.md): the leader, reviewers,
  and any member that hands over.
- [Decisions and recommendations](references/decisions.md): before you recommend an option or
  ask the owner anything.
- [Issue sync](references/issue-sync.md): the leader and the backlog writer. The
  [backlog skill](../backlog/SKILL.md) defines the issue lifecycle itself.
