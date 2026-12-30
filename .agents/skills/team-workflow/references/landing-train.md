# Landing Train

Full gates are expensive: the long-tier root suite, generation and the alpha-parsers check
together take hours. They run only on train tips, never once per lane.

## Queue file

`$SXIR_AGENT_STATE/landing-train.md` is append-only for lanes. It starts with this line:

```text
Format: READY <branch> <sha> base <sha> | <scope, Refs #N> | <checks run, each with its exit status> | <review verdict file> | basis: <gate levels and/or review>; the leader's go is a separate LEADER go line
```

- **READY**: a lane runs `.agents/scripts/ready.sh "<scope, Refs #N>" "<checks, each with its
  exit status>" ["<review verdict file>"]` after pushing (it appends the line with the SHA and
  base), then messages the integrator. A
  new READY line for the same work says which line it supersedes.
  `ready.sh` takes a tip on either of two grounds and records which in `basis:`; without one it refuses.
  A **gate**: a pass that `run-gate.sh` recorded for this exact tip, at `code`, or `docs` for a change of
  documentation paths only. A **review**: the verdict file of an independent review. Its last verdict line outside code
  blocks (plain, bold or a heading) must read `Verdict: LAND <sha of the tip>`; a verdict line in another form is
  refused, and so is a later line that names the verdict with another outcome. The checks are separated by `;`, and each ends in `exit 0`. For a change of golden paths or generated text,
  one of them is the command itself, `go test -run TestGeneratedOutputManifest ./internal/backend/codegen/common:
  exit 0` or `run-gate.sh code: exit 0` (or `engine`). A moved tip needs a new verdict or a gate. The script cannot
  tell whether the reviewer was independent; that is the submitter's and the leader's duty.
- **Withdraw**: `.agents/scripts/ready.sh --withdraw <branch> <sha> "<reason>"` appends the `WITHDRAWN` line that
  takes a READY line back. Don't edit a line by hand. The READY copies of one branch at one tip are numbered
  `copy 1`, `copy 2`, … in file order. One call withdraws every outstanding copy; `--copy <k>` withdraws only copy
  `<k>`, so a superseded copy can go while a newer copy with its review verdict stays READY. A WITHDRAWN line
  names its copy (`copy <k>`); a line without a number covers the earliest copy that no numbered line covers.
- **LEADER go**: the leader appends `LEADER go <branch> <sha> (<why: review verdict, perf
  result>)`, and names the train when ordering matters. A candidate enters a train only after
  its acceptance conditions are met: review, perf and the leader's go.
- **Other lines**: `WITHDRAWN`, `HOLD`, `NOTE` and `ANNOUNCE` (for example a rename that
  every lane must rebase onto). The integrator writes `TRAIN-<n>` and `LANDED train-<n>
  <date>: main <old>..<new> (<commits, issues>)`.
- The leader moves finished history (LANDED, WITHDRAWN and superseded lines) into
  `landing-train-archive.md`. Do it in one quick read-modify-write, and re-read the file
  right before writing so that no concurrent append is lost. Keep every current READY line,
  every LEADER line and every open note. The lines of one branch at one tip move together,
  and none of them while a copy is outstanding: copy numbers are positions in this file, so a
  WITHDRAWN line that stays while its READY copies move would cover a different copy.

## Lane checks before READY

- A branch is ready on a gate of its own tip or on a review of it (above). `train.sh land` asks for a passed Actions
  run of the train's exact tip for every train that needs more than `docs`, so the long tier runs there, once per
  train, and no lane has to run it.
- A gate of your own: `$Q/run-gate.sh docs` or `code` (the levels of `hack/gate.sh`; see
  [machine load](machine-load.md) for the run classes). Don't run `engine`, `full` or `all`, or any whole long tier,
  on the machine: `run-gate.sh` refuses those levels unless `train.sh` runs it (it sets `SXIR_TRAIN`).
- When the generator changed, diff the `sxir gen` output of the affected grammars against main.
- A branch on a review, as branches that land together usually are, meets these conditions first:
  - It is reviewed, with a verdict to land (`Verdict: LAND <sha>`).
  - The default tests of the packages it changed pass on its own tip.
  - Its instruction counts at default settings are level with main, or lower. If it is known to cost more under another
    setting, the READY line says so. A change that cannot reach the code of a parser or a VM (docs, scripts, tests)
    needs no count.

  The order of the steps:
  1. Each branch submits itself with `ready.sh`, naming its verdict file and checks, and the leader gives a go by
     its SHA.
  2. The integrator stacks the branches as separate revisions (`train.sh stack <name> <rev>...`) and gates the train.
     For a stack that needs more than `docs`, `train.sh gate` also starts the Actions run of the tip (the `full` suite
     when the stack does not need `engine`), and `train.sh land` refuses the train until that run passed on that exact
     tip.
  3. Land that same train. Don't stack a combined branch again: the clean-up after a landing would miss the lanes.
- A change under the golden paths (`hack/gate-paths.sh`: `testdata/grammars/`, the engine, state and document
  code, the generators, `internal/analysis/lint/`) is ready like any other, on a `code` gate of the exact tip
  (`engine` counts too) or on a review of it whose checks name the run that pins the goldens (above). `run-gate.sh`
  writes the gate record that `ready.sh` reads. The record is of the commit, so it holds for the same tip pushed under another branch name; the latest
  gate run on a commit decides it. Run it without `-b` (the base must be `origin/main`, or a commit at or before its merge base with the
  branch); a nearer base is refused. The READY line then names the golden paths (`golden: <paths>` after the
  checks), and `train.sh land` requires the train's `engine` level, whose Actions run pins the goldens.
- A change to evaluation charges, emitted code or generated output runs the golden and
  mutant tests that pin them, even if they sit in the long tier. Run them targeted:
  `-tags sxir_long -run 'ActionCharges|OutputManifest|Mutant|DetectsMutation|Charges'` in the
  affected packages; a branch on a review may leave them to the train's run.
  Updated goldens land in the commit that changed them, with the reason in its body.
- A new or changed test that asserts charges, budgets or limits runs under
  `hack/test-reference-tags.sh`. Budget controls compile out in the reference build, so skip
  only the charge assertion there and keep the behavior checks. Missing this once failed a
  train after a two-hour gate.
- A change that removes or renames an exported name that alpha-parsers imports runs
  `go vet ./...` in a private alpha-parsers clone pointed at the branch. It lists the
  hand-written alpha files to edit in its READY line. Hand-written alpha-parsers edits need
  the owner's OK for each landing.
- Lanes never use the integrator's alpha-parsers checkout: `.agents/scripts/alpha-check.sh -c`
  works on a private clone in `.scratch/alpha`.
- Profile structural and feature changes before READY (see the
  [performance skill](../../performance/SKILL.md)).

## The integrator

- Stacks ready candidates with a go on current main, in the order the leader set:
  `.agents/scripts/train.sh stack <name> <rev>...`. Runs one gate on the tip through the
  queue: `train.sh gate <name>` (the levels the stack needs, as `hack/gate.sh auto` chooses
  them with `hack/gate-levels.sh`, but `code` in place of `engine`; one summary line per step). The dispatcher releases
  the jobs of a train first. A stack that edits the classifier
  is judged by its own copy: `train.sh` runs the train worktree's `hack/gate-levels.sh`.
  `train.sh land` accepts a gate whose levels cover those (`engine` covers `code`).
- While one train is in its gate, the next can start: `train.sh stack <name> --on <train> <rev>...` stacks it on the exact
  tip of the other instead of main. Each train keeps its own gate and its own Actions run, for its own commits, and they
  land one after the other. The second lands only when main is the tip it was stacked on. When a train below it changes,
  or main takes any other commit, it cannot land: stack it anew under a new name and gate it again. Use it when the first
  is likely to land as it is.
- After a landing that moves alpha-parsers (`--alpha-ref`), `train.sh land` takes an engine stack on it only with an
  Actions run that tested that commit or a descendant: give the gate of a train stacked with `--on` the same
  `--alpha-ref`, or a branch that contains it. Each landing passes the commit on in
  `$SXIR_AGENT_STATE/gates/parsers/<tip of main>`; remove that file only when alpha-parsers drops the commit on purpose.
- After a fix that changes only tests or test data, stack the new tip under a new name (the branch `train/<name>` of a
  train's Actions run is never moved) and gate it again: steps whose inputs are the same carry their
  pass from the earlier run, and the summary names that run. `train.sh land` checks each of them itself and records them in
  the LANDED line. Never edit the records in `gates/passes`. The rule is in
  [docs/development.md](../../../../docs/development.md) under "Carried passes".
- A stack that needs `engine` gates at `code` on the machine and runs the rest on GitHub Actions,
  both from `train.sh gate <name>`: it starts the `engine` suite of the CI workflow on the branch
  `train/<name>` first, runs the local gate beside it, then waits for the run and records its URL
  in the ACTIONS line. The run splits the long tier and the reference tags into jobs of their own
  (`hack/test-shards.sh`). After a failed or interrupted gate, `train.sh actions <name>` (or the
  gate again) takes the run still going on that tip instead of starting another.
  `train.sh land` takes the two together as `engine`, and deletes `train/<name>` once it lands.
  A stack at `code` gets the `full` suite in the same way, and `train.sh actions <name> full` waits for it. When the stack changes the
  protocol, the parsers of alpha-parsers' main do not build against it: push the regenerated parsers
  to a branch of alpha-parsers and run `train.sh gate <name> --alpha-ref <branch>`, which tests
  and records that commit. Its main moves there only after the landing. The long tier of a train
  never runs on the machine; lanes run the checks listed under "Lane checks before READY".
- On a pass: `train.sh land <name>` pushes main without force and appends the LANDED line; then regenerate and push alpha-parsers when the
  protocol or generated output changed (generated files only, never force; after a run with
  `--alpha-ref`, fast-forward its main to the commit that `land` prints), run the backlog
  close step. `train.sh land` has already deleted the landed branches on origin and locally,
  with their worktrees, after checking each one is integrated (`land-cleanup.sh`; see
  [lanes and worktrees](lanes-and-worktrees.md)); read `landing-cleanup-pending.md` for
  the branches it kept (bundled in the archive) and decide each with the owner.
- On a failure: bisect with targeted checks. Send the failure to the owning lane, or fold
  a small fix into its owning commit with the lane's agreement. In a train whose branches had no `code` gate or
  long-tier tests of their own, take the branch at fault out, also when only the Actions run failed. The new stack needs
  a gate and an Actions run of its own tip. The branch comes back in a later train, once it meets the
  conditions again on its new tip.
- Trains run about twice a day and take every READY item with a go. After every train, list
  the READY items it left out, and give each one a rebase owner in the same step. Items left
  out of several trains fall far behind and rot.

## Fast lane

A candidate that changes only docs, spec, site or skills, or only moves or edits test files
(no non-test Go code), takes the `docs` level of `hack/gate.sh` (`code` when test files changed), through
`.agents/scripts/run-gate.sh`. The lane skips sxir_long, generation and alpha; a candidate that changes more than docs
still lands with an Actions run of its tip, like any train. The
integrator may land it between trains. A train then rebases onto it
without rerunning its gate when the intervening commits are fast-lane only. Before queuing a
full gate, check its scope against what the batch actually touches.
