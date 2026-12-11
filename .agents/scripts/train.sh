#!/usr/bin/env bash
# Usage: train.sh stack <name> <rev>...    build the train worktree
#        train.sh gate <name> [LEVEL...]   run the gate on its tip (default: the levels the stack needs)
#        train.sh land <name>              push the tip to main and record the landing
# The integrator's landing train: cherry-pick the candidates onto current origin/main in a detached
# worktree $SXIR_AGENT_STATE/wt/train-<name>, run one gate on the tip, fast-forward main.
#   <rev> is a commit, or a range A..B (cherry-picked in order). Merge commits are refused: main stays
#   linear. A conflict stops the stack with the worktree left as it is; resolve it there, run
#   `git cherry-pick --continue`, and pick the remaining revs by hand.
#   gate: see run-gate.sh; the log is $SXIR_AGENT_STATE/gates/train-<name>.log. Without levels it
#   runs the ones the stack needs, as hack/gate.sh auto chooses them: the classifier of the train
#   worktree, hack/gate-levels.sh (docs, code or engine from the changed paths and the affected
#   packages; docs and engine when it cannot tell). It uses the base recorded at stack time, and writes
#   the completion marker (tip and levels) only after the gate exited 0.
#   land: refuses unless a completed gate marker names this exact tip and covers every level the
#   stack needs (hack/gate-levels.sh --covers: a level covers itself, engine covers code and full),
#   origin/main has not moved since the stack, and the history is linear; pushes without force, then appends
#   `LANDED train-<name> <date>: main <old>..<new>` to landing-train.md. Pushing main is the
#   integrator's act: run it only with the owner's standing permission for main. It then checks
#   with `git ls-remote` that origin's main is the tip, and runs land-cleanup.sh: every lane that
#   has a candidate in the train loses its pushed branches (origin and local) and its worktree,
#   when each commit of them is in main; what it cannot verify is bundled and listed.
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
[ $# -ge 2 ] || usage
cmd=$1; name=$2; shift 2
wt=$sxir_state/wt/train-$name
case $cmd in
  stack)
    [ $# -ge 1 ] || usage
    [ ! -e "$wt" ] || die "$wt exists"
    git fetch -q origin
    base=$(git rev-parse origin/main)
    mkdir -p "$sxir_state/wt" "$sxir_state/gates"
    git worktree add -q --detach "$wt" "$base"
    echo "$base" > "$sxir_state/gates/train-$name.base"
    : > "$sxir_state/gates/train-$name.revs"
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
    echo "train-$name: $(git -C "$wt" rev-parse --short HEAD) on $(git rev-parse --short "$base")"
    ;;
  gate)
    [ -d "$wt" ] || die "no train worktree $wt"
    g=$sxir_state/gates
    base=$(cat "$g/train-$name.base")
    tip=$(git -C "$wt" rev-parse HEAD)
    if [ $# -eq 0 ]; then
      need=$(needed_levels "$base") || die "cannot compute the levels of the stack"
      read -r -a lv <<< "$need"
      set -- "${lv[@]}"
    fi
    rm -f "$g/train-$name.ok"
    "$here/run-gate.sh" -w "$wt" -t "train-$name" -b "$base" "$@"
    [ "$(git -C "$wt" rev-parse HEAD)" = "$tip" ] || die "the tip moved during the gate"
    # The marker is written only after the gate exited 0, with the tip and the levels it covered.
    echo "tip=$tip levels=$(printf '%s\n' "$@" | sort -u | tr '\n' ' ')" > "$g/train-$name.ok"
    echo "train-$name: gated $tip with $*"
    ;;
  land)
    [ -d "$wt" ] || die "no train worktree $wt"
    g=$sxir_state/gates
    tip=$(git -C "$wt" rev-parse HEAD)
    base=$(cat "$g/train-$name.base")
    ok=$(cat "$g/train-$name.ok" 2>/dev/null || true)
    [ -n "$ok" ] || die "no completed gate for train-$name (run: train.sh gate $name)"
    case $ok in "tip=$tip levels="*) ;; *) die "the completed gate did not run on this tip $tip" ;; esac
    have=${ok#*levels=}
    need=$(needed_levels "$base") || die "cannot compute the levels of the stack"
    for l in $need; do
      # shellcheck disable=SC2086 # the levels are words
      bash "$wt/hack/gate-levels.sh" --covers "$l" $have || die "this stack needs the gate level $l; the gate ran: ${have% }"
    done
    [ -z "$(git -C "$wt" status --porcelain)" ] || die "the train worktree is dirty"
    git fetch -q origin
    [ "$(git rev-parse origin/main)" = "$base" ] || die "origin/main moved since the stack; restack"
    [ -z "$(git -C "$wt" rev-list --merges "$base..$tip")" ] || die "merge commit in the train"
    "$here/../../hack/check-commits.sh" "$base" "$tip"
    git -C "$wt" push origin "$tip:refs/heads/main"
    line="LANDED train-$name $(date +%F): main $(git rev-parse --short "$base")..$(git rev-parse --short "$tip")"
    printf '%s\n' "$line" >> "$sxir_state/landing-train.md"
    echo "$line"
    # Check the push by asking origin, in a command of its own (never through a pipe).
    remote_main=$(git -C "$wt" ls-remote origin refs/heads/main)
    remote_main=${remote_main%%[[:space:]]*}
    [ "$remote_main" = "$tip" ] || die "origin's main is $remote_main, not the landed tip $tip: no branch is deleted"
    # Main is landed by now; a cleanup that failed ends the run non-zero, so that nobody reads it as done.
    "$here/land-cleanup.sh" "$name" || { echo "train: main is landed, but the branch cleanup failed; fix the cause and run land-cleanup.sh $name" >&2; exit 1; }
    ;;
  *) usage ;;
esac
