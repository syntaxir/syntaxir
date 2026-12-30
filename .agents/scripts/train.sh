#!/usr/bin/env bash
# Usage: train.sh stack <name> [--on TRAIN] <rev>...
#                                          build the train worktree
#        train.sh gate <name> [--no-actions] [--alpha-ref REF] [LEVEL...]
#                                          run the gate on its tip (default: the levels the stack needs, with code
#                                          for engine and the Actions run for the rest)
#        train.sh actions <name> [--alpha-ref REF] [SUITE]
#                                          run the long suites of the tip on GitHub Actions and wait
#        train.sh land <name>              push the tip to main and record the landing
# The integrator's landing train: cherry-pick the candidates onto current origin/main in a detached
# worktree $SXIR_AGENT_STATE/wt/train-<name>, run one gate on the tip, fast-forward main.
#   <rev> is a commit, or a range A..B (cherry-picked in order). Merge commits are refused: main stays
#   linear. A conflict stops the stack with the worktree left as it is; resolve it there, run
#   `git cherry-pick --continue`, and pick the remaining revs by hand.
#   --on TRAIN stacks on the tip of another train that has not landed yet, in place of origin/main, so that the gates
#   and Actions runs of both go on at the same time. The base is that exact tip, and the train has a gate and an
#   Actions run of its own, for its own commits. It lands only once main is that tip, that is, after the other train
#   landed as it was. When a train below it changes or main moves elsewhere, this one can no longer land: gate and
#   actions refuse to start, land refuses, and it is stacked anew under a new name.
#   gate: see run-gate.sh; the log is $SXIR_AGENT_STATE/gates/train-<name>.log. Without levels it
#   runs the ones the stack needs, as hack/gate.sh auto chooses them: the classifier of the train
#   worktree, hack/gate-levels.sh (docs, code or engine from the changed paths and the affected
#   packages; docs and engine when it cannot tell), except that it runs code in place of engine, and the rest of engine
#   runs on GitHub Actions: the gate starts that run first (as train.sh actions does, with --alpha-ref passed on), runs
#   the local gate beside it, and after the local gate passed waits for the run and records it as train.sh actions does.
#   A stack of two or more candidates that needs more than docs gets such a run too: of the full suite when it does not
#   need engine.
#   A gate that failed leaves the run going; a later gate or train.sh actions on the same tip, suite and alpha-parsers
#   (the commit of --alpha-ref, else the head of alpha-parsers' default branch at that time) takes that run while it is
#   going or after it succeeded, instead of starting another. --no-actions leaves the run to train.sh actions; name
#   engine to run it on the machine. It uses the base recorded at stack time, writes the completion marker (tip and
#   levels) only after the gate exited 0, and exits with the gate's status (76: memory stopped it). A step whose pass on an earlier
#   tip holds for this one is carried, not run again (hack/gate-carry.py has the rule): its line of the
#   summary names the run that executed it.
#   actions: runs on GitHub Actions what the engine level adds to code, so that a train's long tier does
#   not hold the machine's queue: it pushes the tip to the branch train/<name> (never moved once pushed),
#   starts the CI workflow on it (gh workflow run ci.yml, SUITE default engine: vet and generated files,
#   the default and long tiers, the alpha-parsers and the reference tags; full: the long suite), waits
#   for the run (the dispatched run of the tip named for its suite and branch, at most TRAIN_ACTIONS_MAX
#   seconds, default 4 hours), and appends `ACTIONS train-<name> <tip> suite=<suite> <conclusion>
#   <run URL>` to landing-train.md. Only a run that succeeded writes its marker. SXIR_GH names gh.
#   The run tests alpha-parsers at the head of its default branch. A train that needs other parsers (a new
#   protocol) names them with --alpha-ref: a branch, a tag or the full commit at the tip of one, pushed to
#   alpha-parsers' origin (SXIR_ALPHA_REMOTE, default the repository that ci.yml checks out). The run gets the
#   full commit, and the ACTIONS line and the marker record it as alpha=<commit>. The suite must be engine,
#   since full does not test alpha-parsers.
#   land: refuses unless a completed gate marker names this exact tip and covers every level the
#   stack needs (hack/gate-levels.sh --covers: a level covers itself, engine covers code and full; a
#   local gate at code with a succeeded Actions run of the engine suite on the tip covers engine, and an
#   Actions run of the engine or long suite covers full),
#   every step of the gate's plan ran and passed on this tip or has a pass that holds for it (the plan
#   and the rule are computed again from git and the recorded runs, hack/gate-carry.py check; a tip whose
#   gate.sh does not record its steps has only the marker),
#   a stack of two or more candidates that needs more than docs has a succeeded Actions run (the long tier) of this
#   exact tip, because its branches need not have run the long tier of their own; the candidates are the <rev>s given to
#   stack, or the branches of origin whose tips are among their commits when those are more,
#   origin/main has not moved since the stack, and the history is linear. When a landing needs alpha-parsers to move to
#   the commit of its --alpha-ref, an engine stack on it must have an Actions run that tested that commit or a
#   descendant of it. It pushes without force, then appends
#   `LANDED train-<name> <date>: main <old>..<new>` to landing-train.md, with the carried steps and the runs
#   that executed them. Pushing main is the
#   integrator's act: run it only with the owner's standing permission for main. It then checks
#   with `git ls-remote` that origin's main is the tip, prints the commit that alpha-parsers' main must
#   move to next when the Actions run tested one (it pushes no other repository), and runs land-cleanup.sh: every lane that
#   has a candidate in the train loses its pushed branches (origin and local) and its worktree,
#   when each commit of them is in main; what it cannot verify is bundled and listed. The branch
#   train/<name>, if any, is deleted from origin once main is its tip.
set -euo pipefail
here=$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd -P)
# shellcheck source=lib.sh
. "$here/lib.sh"
usage() { sed -n '2,/^set /p' "$0" | sed '$d;s/^# \{0,1\}//' >&2; exit 2; }
# needed_levels BASE prints the gate levels that the stack BASE..HEAD of the train worktree needs: those that
# hack/gate.sh auto would choose, from the classifier of that tree (hack/gate-levels.sh), so that the train and the
# gate agree. The classifier fails closed (docs and engine) when it cannot compute the change.
needed_levels() {
  [ -f "$wt/hack/gate-levels.sh" ] || die "no hack/gate-levels.sh in $wt"
  (cd "$wt" && bash hack/gate-levels.sh --base "$1")
}
# alpha_remote prints alpha-parsers' origin: SXIR_ALPHA_REMOTE, default the repository that ci.yml checks out.
alpha_remote() { echo "${SXIR_ALPHA_REMOTE:-ssh://git@github.com/syntaxir/alpha-parsers}"; }
# alpha_commit REF prints the full commit that REF, a branch, a tag or the full commit at the tip of one, names on
# alpha-parsers' origin. It asks origin, so a commit that was never pushed is refused: the run could not check it out.
alpha_commit() {
  local remote=$(alpha_remote) refs found
  git check-ref-format "refs/heads/$1" || die "--alpha-ref $1 is not a ref name or a commit"
  refs=$(git ls-remote "$remote" 'refs/heads/*' 'refs/tags/*') || die "cannot read the refs of $remote"
  # An annotated tag is listed twice: the line with ^{} has its commit.
  found=$(printf '%s\n' "$refs" | awk -v r="$1" '
    { name = $2; peeled = sub(/\^\{\}$/, "", name); if (!(name in sha) || peeled) sha[name] = $1 }
    END { for (n in sha) if (sha[n] == r || n == "refs/heads/" r || n == "refs/tags/" r) print sha[n] }' | sort -u)
  case $found in
    "") die "--alpha-ref $1 is no branch, tag or tip commit of $remote: push it first" ;;
    *[!0-9a-f]*) die "--alpha-ref $1 names more than one commit of $remote; give the full commit" ;;
  esac
  printf '%s\n' "$found"
}
# actions_args [--alpha-ref REF] [SUITE]: the suite (default engine) and alpha-parsers commit of an Actions run, in suite,
# alpha and ws (the workflow's suite: engine, or long for full). akey is the alpha-parsers that the run tests, the key
# under which actions_start takes an earlier run: the commit of --alpha-ref, else for engine the head of alpha-parsers'
# default branch now (so a run against an older head is not taken after that branch moved), and - for full, which
# tests none. alpha stays the --alpha-ref commit only: the run of the default branch names no commit.
actions_args() {
  alpha=
  if [ "${1:-}" = --alpha-ref ]; then
    [ -n "${2:-}" ] || die "--alpha-ref needs a branch, a tag or a commit of alpha-parsers"
    alpha=$2; shift 2
  fi
  [ $# -le 1 ] || usage
  suite=${1:-engine}
  case $suite in engine | full) ;; *) die "the suite must be engine or full, not $suite" ;; esac
  if [ -n "$alpha" ]; then
    [ "$suite" = engine ] || die "the suite $suite does not test alpha-parsers: --alpha-ref needs the suite engine"
    alpha=$(alpha_commit "$alpha") || exit 1
  fi
  akey=-
  if [ -n "$alpha" ]; then
    akey=$alpha
  elif [ "$suite" = engine ]; then
    akey=$(git ls-remote "$(alpha_remote)" HEAD) || die "cannot read the default branch of $(alpha_remote)"
    akey=${akey%%[[:space:]]*}
    [[ $akey =~ ^[0-9a-f]{40}$ ]] || die "cannot read the head of the default branch of $(alpha_remote): '$akey'"
  fi
  ws=$suite; [ "$suite" = engine ] || ws=long
}
# actions_start: push the tip to train/<name> and start the CI workflow on it, or take the run that an earlier start
# for this tip, suite and alpha-parsers left running or succeeded ($g/train-<name>.actions-run), so that a gate that
# was interrupted waits for its run instead of starting another. A run whose state cannot be read (the network) is
# read again a few times, then the start stops: starting another would cancel it, as the workflow keeps one run per
# branch. Sets tip, run and url.
actions_start() {
  g=$sxir_state/gates
  gh=${SXIR_GH:-gh}
  tip=$(git -C "$wt" rev-parse HEAD)
  local br=train/$name remote since title rec st i
  rm -f "$g/train-$name.actions"
  rec=$(cat "$g/train-$name.actions-run" 2>/dev/null || true)
  if [ -n "$rec" ]; then
    read -r rtip rsuite ralpha run url <<< "$rec"
    if [ "$rtip $rsuite $ralpha" = "$tip $suite $akey" ]; then
      for i in $(seq "${TRAIN_ACTIONS_READS:-5}"); do
        st=$("$gh" run view "$run" --json status,conclusion --jq '"\(.status) \(.conclusion)"' 2>/dev/null) && break
        st=
        [ "$i" -eq "${TRAIN_ACTIONS_READS:-5}" ] || sleep "${TRAIN_ACTIONS_POLL:-60}"
      done
      [ -n "$st" ] || die "cannot read the state of the CI run $url, which this tip started before: try again, or remove $g/train-$name.actions-run to start another"
      case $st in
        "completed success" | queued* | in_progress* | waiting* | pending* | requested*)
          echo "train-$name: CI run $url (suite $ws on $tip), started before"
          return 0 ;;
      esac
    fi
  fi
  rm -f "$g/train-$name.actions-run"
  # The branch names one tip for good: a restack under the same name must take a new name.
  remote=$(git -C "$wt" ls-remote origin "refs/heads/$br")
  remote=${remote%%[[:space:]]*}
  if [ -z "$remote" ]; then
    git -C "$wt" push -q origin "$tip:refs/heads/$br"
  elif [ "$remote" != "$tip" ]; then
    die "origin's $br is $remote, not the tip $tip: stack the train under a new name"
  fi
  # A minute of slack for the skew between this clock and GitHub's.
  since=$(perl -MPOSIX -e 'print strftime("%Y-%m-%dT%H:%M:%SZ", gmtime(time - 60))')
  "$gh" workflow run ci.yml --ref "$br" -f suite="$ws" ${alpha:+-f alpha_ref="$alpha"} >/dev/null || die "cannot start the CI workflow on $br"
  # The run of this dispatch: the newest dispatched run of the branch on the tip with the name of this suite (the
  # workflow's run-name, "CI <suite> on <branch>", with " with alpha-parsers <commit>" after it for --alpha-ref),
  # created since the dispatch.
  title="CI $ws on $br${alpha:+ with alpha-parsers $alpha}"
  run= url=
  for _ in $(seq 60); do
    read -r run url < <("$gh" run list --workflow ci.yml --branch "$br" --event workflow_dispatch -L 20 \
      --json databaseId,headSha,createdAt,displayTitle,url \
      --jq "[.[] | select(.headSha == \"$tip\" and .displayTitle == \"$title\" and .createdAt >= \"$since\")] | sort_by(.createdAt) | last | select(. != null) | \"\\(.databaseId) \\(.url)\"") || true
    [ -z "${run:-}" ] || break
    sleep 5
  done
  [ -n "${run:-}" ] || die "the dispatched CI run on $br did not appear"
  echo "$tip $suite $akey $run $url" > "$g/train-$name.actions-run"
  echo "train-$name: CI run $url (suite $ws on $tip)"
}
# actions_wait: wait for the run of actions_start to complete, at most TRAIN_ACTIONS_MAX seconds (default 4 hours, past
# the longest job's timeout; a failed read, the network, is retried at the next poll), append its ACTIONS line to
# landing-train.md, and write the marker only when it succeeded.
actions_wait() {
  local concl= t0 st line
  t0=$(date +%s)
  while :; do
    st=$("$gh" run view "$run" --json status,conclusion --jq '"\(.status) \(.conclusion)"' 2>/dev/null) || st=
    case $st in completed\ *) concl=${st#completed }; break ;; esac
    [ $(($(date +%s) - t0)) -lt "${TRAIN_ACTIONS_MAX:-14400}" ] || die "the CI run did not complete within ${TRAIN_ACTIONS_MAX:-14400} s: $url"
    sleep "${TRAIN_ACTIONS_POLL:-60}"
  done
  line="ACTIONS train-$name $tip suite=$suite ${alpha:+alpha=$alpha }${concl:-unknown} $url"
  printf '%s\n' "$line" >> "$sxir_state/landing-train.md"
  echo "$line"
  [ "$concl" = success ] || die "the CI run did not succeed: $url"
  echo "tip=$tip suite=$suite parsers=$akey ${alpha:+alpha=$alpha }run=$url" > "$g/train-$name.actions"
}
# candidates REV...: the number of candidates that the revs of a stack hold: the revs, or the commits among them that
# are the tip of a branch of origin (main and the train/ branches aside) when those are more, as with a range that
# covers branches stacked on each other.
candidates() {
  local r c revs tips=0
  for r in "$@"; do
    case $r in *..*) revs=$(git rev-list "$r") ;; *) revs=$(git rev-parse "$r^{commit}") ;; esac || die "unknown rev $r"
    for c in $revs; do
      [ -z "$(git for-each-ref --points-at "$c" --format='%(refname:lstrip=3)' refs/remotes/origin | grep -vE '^(HEAD|main|train/.*)$')" ] || tips=$((tips + 1))
    done
  done
  echo $((tips > $# ? tips : $#))
}
# several NAME: the train holds two or more candidates, or the stack did not record how many.
several() { [ "$(cat "$sxir_state/gates/train-$1.candidates" 2>/dev/null)" != 1 ]; }
# can_land NAME: stops unless the train can still land, now or after the trains below it: main is its base, or it is
# stacked on the tip of a train (stack --on) that can still land.
can_land() {
  local cur=$1 g=$sxir_state/gates main b on otip
  git fetch -q origin
  main=$(git rev-parse origin/main)
  for _ in $(seq 50); do
    b=$(cat "$g/train-$cur.base") || die "cannot read the base of train-$cur"
    [ "$main" != "$b" ] || return 0
    ! git merge-base --is-ancestor "$b" "$main" || die "origin/main moved past the base $b of train-$cur, so train-$1 cannot land: stack it anew under a new name"
    [ -f "$g/train-$cur.on" ] || die "origin/main moved since train-$cur was stacked, so train-$1 cannot land: stack it anew under a new name"
    on=$(cat "$g/train-$cur.on") || die "cannot read the train below train-$cur"
    otip=$(git -C "$sxir_state/wt/train-$on" rev-parse HEAD 2>/dev/null) || die "train-$on, on which train-$cur is stacked, has no worktree and has not landed, so train-$1 cannot land: stack it anew under a new name"
    [ "$otip" = "$b" ] || die "train-$on moved to $otip, and train-$cur is stacked on its former tip $b, so train-$1 cannot land: stack it anew under a new name"
    cur=$on
  done
  die "the trains below train-$1 do not end at main"
}
# parsers_descend OLD NEW: succeeds when the commit NEW of alpha-parsers is OLD or has it in its history, and exits 1 when
# not and 2 when it cannot tell. Both are fetched from its origin by name, without trees, into a repository of the state
# directory.
parsers_descend() {
  local r=$sxir_state/gates/alpha-commits.git
  [ "$1" != "$2" ] || return 0
  [ -d "$r" ] || git init -q --bare "$r" || return 2
  git -C "$r" fetch -q --no-tags --filter=tree:0 "$(alpha_remote)" "$1" "$2" || return 2
  git -C "$r" merge-base --is-ancestor "$1" "$2" || { [ $? -eq 1 ] && return 1 || return 2; }
}
[ $# -ge 2 ] || usage
cmd=$1; name=$2; shift 2
wt=$sxir_state/wt/train-$name
case $cmd in
  stack)
    on=
    if [ "${1:-}" = --on ]; then
      [ -n "${2:-}" ] || die "--on needs the name of a train"
      on=$2; shift 2
    fi
    [ $# -ge 1 ] || usage
    for r in "$@"; do case $r in -*) die "$r is no rev; the options come before the revs" ;; esac; done
    [ ! -e "$wt" ] || die "$wt exists"
    git fetch -q origin
    base=$(git rev-parse origin/main)
    if [ -n "$on" ]; then
      owt=$sxir_state/wt/train-$on
      [ -d "$owt" ] && [ -f "$sxir_state/gates/train-$on.base" ] || die "no train $on ($owt)"
      # A cherry-pick that stopped leaves the tip without the rest of its candidates.
      dirty=$(git -C "$owt" status --porcelain) || die "cannot read the state of $owt"
      [ -z "$dirty" ] && ! git -C "$owt" rev-parse -q --verify CHERRY_PICK_HEAD >/dev/null || die "train-$on is not finished: $owt has uncommitted changes or a stopped cherry-pick"
      otip=$(git -C "$owt" rev-parse HEAD)
      [ "$otip" != "$(cat "$sxir_state/gates/train-$on.base")" ] || die "train-$on has no commit"
      [ "$otip" = "$base" ] || can_land "$on"
      base=$otip
    fi
    mkdir -p "$sxir_state/wt" "$sxir_state/gates"
    git worktree add -q --detach "$wt" "$base"
    echo "$base" > "$sxir_state/gates/train-$name.base"
    rm -f "$sxir_state/gates/train-$name.on"
    [ -z "$on" ] || echo "$on" > "$sxir_state/gates/train-$name.on"
    : > "$sxir_state/gates/train-$name.revs"
    # Counted before the picks, so that a stack that a conflict stops keeps the count.
    rm -f "$sxir_state/gates/train-$name.candidates"
    n=$(candidates "$@") || exit 1
    echo "$n" > "$sxir_state/gates/train-$name.candidates"
    for r in "$@"; do
      case $r in *..*) revs=$(git rev-list --reverse "$r") ;; *) revs=$(git rev-parse "$r^{commit}") ;; esac
      for c in $revs; do
        [ "$(git rev-list --parents -n1 "$c" | wc -w)" -le 2 ] || die "$c is a merge commit"
        if ! git -C "$wt" cherry-pick "$c" >/dev/null 2>&1; then
          echo "train: conflict at $(git rev-parse --short "$c") $(git log -1 --format=%s "$c"); resolve in $wt" >&2
          exit 1
        fi
        echo "picked $(git rev-parse --short "$c") $(git log -1 --format=%s "$c")"
      done
      # The tip of the candidate: land-cleanup.sh finds the lane that pushed it.
      echo "${c:-}" >> "$sxir_state/gates/train-$name.revs"
    done
    echo "train-$name: $(git -C "$wt" rev-parse --short HEAD) on $(git rev-parse --short "$base")${on:+, the tip of train-$on, which must land first}"
    ;;
  gate)
    [ -d "$wt" ] || die "no train worktree $wt"
    g=$sxir_state/gates
    base=$(cat "$g/train-$name.base")
    [ ! -f "$g/train-$name.on" ] || can_land "$name"
    tip=$(git -C "$wt" rev-parse HEAD)
    act=1 aargs=()
    while [ $# -gt 0 ]; do
      case $1 in
        --no-actions) act=; shift ;;
        --alpha-ref) [ -n "${2:-}" ] || die "--alpha-ref needs a branch, a tag or a commit of alpha-parsers"; aargs=(--alpha-ref "$2"); shift 2 ;;
        *) break ;;
      esac
    done
    dispatch= dsuite=
    if [ $# -eq 0 ]; then
      need=$(needed_levels "$base") || die "cannot compute the levels of the stack"
      read -r -a lv <<< "$need"
      for i in "${!lv[@]}"; do
        [ "${lv[i]}" = engine ] || continue
        lv[i]=code
        if [ -n "$act" ]; then
          dispatch=1 dsuite=engine
          echo "train-$name: the stack needs engine: this gate runs code, and the Actions run that it starts first covers the rest"
        else
          echo "train-$name: the stack needs engine: this gate runs code, and the Actions run covers the rest (train.sh actions $name)"
        fi
      done
      if [ "$need" != docs ] && [[ " $need " != *" engine "* ]] && several "$name"; then
        if [ -n "$act" ]; then
          dispatch=1 dsuite=full
          echo "train-$name: a stack of two or more candidates needs the long tier: the Actions run of the full suite starts first"
        else
          echo "train-$name: a stack of two or more candidates needs the long tier: train.sh actions $name full"
        fi
      fi
      set -- "${lv[@]}"
    elif [ ${#aargs[@]} -gt 0 ]; then
      die "--alpha-ref is for the Actions run of the default levels; with levels named, use train.sh actions"
    fi
    [ "$dsuite" = engine ] || [ ${#aargs[@]} -eq 0 ] || die "--alpha-ref is for the Actions run of an engine stack, and this stack needs none"
    gate_g=$sxir_state/gates
    if [ -n "$dispatch" ]; then
      # The Actions run starts before the local gate and runs beside it; its result is awaited after the gate passed.
      actions_args ${aargs[@]+"${aargs[@]}"} "$dsuite"
      actions_start
    fi
    rm -f "$gate_g/train-$name.ok"
    # The gate's exit status is kept (76: memory stopped it), so a caller can tell a stop from a failure.
    rc=0
    SXIR_TRAIN=$name "$here/run-gate.sh" -w "$wt" -t "train-$name" -b "$base" "$@" || rc=$?
    if [ "$rc" -ne 0 ]; then
      [ -z "$dispatch" ] || echo "train-$name: the gate failed; the CI run $url goes on (train.sh actions $name waits for it)" >&2
      exit "$rc"
    fi
    [ "$(git -C "$wt" rev-parse HEAD)" = "$tip" ] || die "the tip moved during the gate"
    # The marker is written only after the gate exited 0, with the tip and the levels it covered.
    echo "tip=$tip levels=$(printf '%s\n' "$@" | sort -u | tr '\n' ' ')" > "$gate_g/train-$name.ok"
    echo "train-$name: gated $tip with $*"
    [ -z "$dispatch" ] || actions_wait
    ;;
  actions)
    [ -d "$wt" ] || die "no train worktree $wt"
    [ ! -f "$sxir_state/gates/train-$name.on" ] || can_land "$name"
    actions_args "$@"
    actions_start
    actions_wait
    ;;
  land)
    [ -d "$wt" ] || die "no train worktree $wt"
    g=$sxir_state/gates
    tip=$(git -C "$wt" rev-parse HEAD)
    base=$(cat "$g/train-$name.base")
    ok=$(cat "$g/train-$name.ok" 2>/dev/null || true)
    [ -n "$ok" ] || die "no completed gate for train-$name (run: train.sh gate $name)"
    case $ok in "tip=$tip levels="*) ;; *) die "the completed gate did not run on this tip $tip" ;; esac
    have=${ok#*levels=} gated=${ok#*levels=}
    # A succeeded Actions run on this tip (train.sh actions) adds what its suite ran: engine with a local code
    # gate, and full.
    act=$(cat "$g/train-$name.actions" 2>/dev/null || true)
    case $act in
      "tip=$tip suite=engine "*)
        # shellcheck disable=SC2086 # the levels are words
        if bash "$wt/hack/gate-levels.sh" --covers code $have; then have="$have engine "; fi ;;
      "tip=$tip suite=full "*) have="$have full " ;;
    esac
    need=$(needed_levels "$base") || die "cannot compute the levels of the stack"
    for l in $need; do
      # shellcheck disable=SC2086 # the levels are words
      bash "$wt/hack/gate-levels.sh" --covers "$l" $have || die "this stack needs the gate level $l; the gate ran: ${have% }"
    done
    # The branches of a train of several need not have run the long tier: its run on the tip does, unless the stack is
    # documentation only.
    if [ "$need" != docs ] && several "$name"; then
      case $act in
        "tip=$tip suite="*) ;;
        *) suite=full; [[ " $need " != *" engine "* ]] || suite=engine
          die "train-$name has two or more candidates (or does not record how many) and needs a passed Actions run of its tip $tip (run: train.sh actions $name $suite)" ;;
      esac
    fi
    [ -z "$(git -C "$wt" status --porcelain)" ] || die "the train worktree is dirty"
    carried=
    if grep -q -- '--passes)' "$wt/hack/gate.sh"; then
      carried=$(python3 -I "$here/../../hack/gate-carry.py" check --passes "$g/passes" --repo "$wt" --tip "$tip" --base "$base" --levels "$gated") \
        || die "the recorded runs do not cover the gate of $tip"
      carried=$(printf '%s' "$carried" | awk -F'\t' '{ printf "%s%s from %s", (NR > 1 ? ", " : ""), $1, $2 }')
    fi
    git fetch -q origin
    main=$(git rev-parse origin/main)
    if [ "$main" != "$base" ]; then
      if [ -f "$g/train-$name.on" ]; then
        # can_land says why the train can never land; when it returns, the trains below still can.
        can_land "$name"
        die "train-$(cat "$g/train-$name.on"), on which train-$name is stacked, has not landed: land it first"
      fi
      die "origin/main moved since the stack; restack"
    fi
    # The commit that alpha-parsers' main must have for the base, from the landing of the base ($g/parsers/<tip>, by
    # commit, since a train's name can be used again). The parsers that a local engine gate tested are not recorded.
    # A train that names parsers of its own, whatever its stack needs, must not lose that commit.
    below= tested=
    [ ! -f "$g/parsers/$base" ] || below=$(cat "$g/parsers/$base") || die "cannot read $g/parsers/$base"
    parsers=$below
    case $act in
      "tip=$tip "*" alpha="*) tested=${act#* alpha=}; tested=${tested%% *}; parsers=$tested ;;
      # The default parsers count only for a stack that needs the run: another one passes the commit below on.
      "tip=$tip suite=engine parsers="*)
        case " $need " in *" engine "*) tested=${act#* parsers=}; tested=${tested%% *} ;; esac ;;
    esac
    if [ -n "$below" ]; then
      again="run train.sh actions $name --alpha-ref <that commit or a later one>"
      if [ -n "$tested" ]; then
        rc=0
        parsers_descend "$below" "$tested" || rc=$?
        case $rc in
          0) ;;
          1) die "the landing of $base needs alpha-parsers at $below, and the Actions run of train-$name tested $tested, which does not have it: $again" ;;
          *) die "cannot read $below and $tested from $(alpha_remote), to check that the Actions run of train-$name tested the parsers that the landing of $base needs: try again" ;;
        esac
      else
        case " $need " in
          *" engine "*) die "the landing of $base needs alpha-parsers at $below, and no Actions run of train-$name says which it tested: $again" ;;
        esac
      fi
    fi
    [ -z "$(git -C "$wt" rev-list --merges "$base..$tip")" ] || die "merge commit in the train"
    "$here/../../hack/check-commits.sh" "$base" "$tip"
    if [ -n "$parsers" ]; then
      mkdir -p "$g/parsers"
      echo "$parsers" > "$g/parsers/$tip.new"
      mv "$g/parsers/$tip.new" "$g/parsers/$tip"
    else
      rm -f "$g/parsers/$tip"
    fi
    git -C "$wt" push origin "$tip:refs/heads/main"
    line="LANDED train-$name $(date +%F): main $(git rev-parse --short "$base")..$(git rev-parse --short "$tip")${carried:+ (carried: $carried)}"
    printf '%s\n' "$line" >> "$sxir_state/landing-train.md"
    echo "$line"
    # Check the push by asking origin, in a command of its own (never through a pipe).
    remote_main=$(git -C "$wt" ls-remote origin refs/heads/main)
    remote_main=${remote_main%%[[:space:]]*}
    [ "$remote_main" = "$tip" ] || die "origin's main is $remote_main, not the landed tip $tip: no branch is deleted"
    # The alpha-parsers that the Actions run on this tip tested, when it was not their default branch.
    case $act in
      "tip=$tip "*" alpha="*)
        alpha=${act#* alpha=}; alpha=${alpha%% *}
        echo "train: the Actions run tested alpha-parsers at $alpha; alpha-parsers' main must move to it next" ;;
    esac
    # The branch of the train's Actions run, now in main.
    tb=$(git -C "$wt" ls-remote origin "refs/heads/train/$name")
    tb=${tb%%[[:space:]]*}
    if [ -n "$tb" ]; then
      if git -C "$wt" merge-base --is-ancestor "$tb" "$tip"; then
        git -C "$wt" push -q origin --delete "train/$name" || echo "train: cannot delete origin's train/$name" >&2
      else
        echo "train: origin's train/$name ($tb) is not in main; it stays" >&2
      fi
    fi
    # Main is landed by now; a cleanup that failed ends the run non-zero, so that nobody reads it as done.
    "$here/land-cleanup.sh" "$name" || { echo "train: main is landed, but the branch cleanup failed; fix the cause and run land-cleanup.sh $name" >&2; exit 1; }
    ;;
  *) usage ;;
esac
