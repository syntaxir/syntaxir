#!/usr/bin/env bash
# Usage: land-cleanup.sh [--dry-run] <train-name>
# Run by `train.sh land` after main was pushed and checked; it can be run again by hand. Deletes what
# the landed train made redundant: for each lane that has a candidate in the train, every branch the
# lane pushed (push-branch.sh records them in $SXIR_AGENT_STATE/pushed/<lane>), on origin and locally,
# and then the lane's worktree $SXIR_AGENT_STATE/wt/<lane>.
#   A lane has a candidate in the train when a recorded branch has the tip that `train.sh stack`
#   recorded for a rev of the train ($SXIR_AGENT_STATE/gates/train-<name>.revs). A lane that only
#   stacks on a landed branch is left alone.
#   A branch is integrated when `git cherry origin/main <ref>` shows no commit that main lacks, for
#   its remote and for its local ref alike. Only integrated branches are deleted; main, a name
#   without the prefixes of AGENTS.md and the branch checked out here never are.
#   A branch that is not integrated is first written to a git bundle (origin/main..<ref>) in
#   $SXIR_AGENT_STATE/archive/branches-<date>/, verified, and listed in
#   $SXIR_AGENT_STATE/landing-cleanup-pending.md and on the output for the leader. Nothing of it is
#   deleted, and the lane stays on record. A clean worktree is removed with the landed branch it
#   has checked out, and the lane's own worktree only when the whole lane was cleaned. A worktree
#   with uncommitted or untracked files is never removed (no --force); it is listed instead.
#   --dry-run only prints what would happen.
set -euo pipefail
here=$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd -P)
# shellcheck source=lib.sh
. "$here/lib.sh"
dry=0
if [ "${1:-}" = --dry-run ]; then dry=1; shift; fi
[ $# -eq 1 ] || { echo "usage: land-cleanup.sh [--dry-run] <train-name>" >&2; exit 2; }
name=$1
revs=$sxir_state/gates/train-$name.revs
[ -f "$revs" ] || die "no $revs (train.sh stack writes it)"
git fetch -q --prune origin
here_top=$(git rev-parse --show-toplevel)
repo=$(basename "$(git remote get-url origin)" .git)
arch=$sxir_state/archive/branches-$(date +%F)
pending=$sxir_state/landing-cleanup-pending.md
run() { if [ "$dry" = 1 ]; then echo "would: $*"; else "$@"; fi; }
unverified=0

# integrated REF: every commit of REF is in origin/main by patch-id (git cherry shows no "+").
integrated() { [ -z "$(git cherry origin/main "$1" | grep '^+' || true)" ]; }
# worktree_of BRANCH prints the path of the worktree that has BRANCH checked out, if any.
worktree_of() {
  git worktree list --porcelain | awk -v r="refs/heads/$1" '/^worktree /{w=substr($0,10)} $1=="branch" && $2==r {print w}'
}
# remove_worktree PATH: remove a clean worktree; report anything else.
remove_worktree() {
  local w=$1
  [ -d "$w" ] || return 0
  [ "$w" != "$here_top" ] || { echo "kept   worktree $w (it is this one)"; return 0; }
  if [ -n "$(git -C "$w" status --porcelain)" ]; then
    echo "kept   worktree $w (uncommitted or untracked files; remove it by hand)"
    printf '%s DIRTY-WORKTREE %s\n' "$(date +%FT%T)" "$w" >> "$pending"
    return 0
  fi
  run git worktree remove "$w" && echo "removed worktree $w"
}
# bundle REF LABEL: archive REF's commits that main lacks.
bundle() {
  local f=$arch/$repo-$2.bundle
  [ "$dry" = 0 ] || { echo "would: bundle $1 to $f"; return 0; }
  mkdir -p "$arch"
  git bundle create "$f" "$1" --not origin/main >/dev/null 2>&1 && git bundle verify "$f" >/dev/null 2>&1 \
    || { echo "FAILED bundle of $1" >&2; return 1; }
  echo "bundle $f"
}

mkdir -p "$sxir_state/pushed"
for rec in "$sxir_state"/pushed/*; do
  [ -f "$rec" ] || continue
  lane=${rec##*/}
  case $lane in *.*) continue ;; *) ;; esac   # a half-written .<pid> file
  landed=0
  while read -r b sha; do
    [ -n "$b" ] || continue
    while read -r e; do
      [ -n "$e" ] || continue
      tip=$(git rev-parse -q --verify "refs/heads/$b" || git rev-parse -q --verify "refs/remotes/origin/$b" || true)
      if [ "$e" = "$sha" ] || [ "$e" = "$tip" ]; then landed=1; fi
    done < "$revs"
  done < "$rec"
  [ "$landed" = 1 ] || continue
  echo "lane $lane: in the train $name"
  keep=$(mktemp)
  while read -r b sha; do
    [ -n "$b" ] || continue
    case $b in main | master) echo "kept   $b (never)"; continue ;; *) ;; esac
    sxir_branch_ok "$b" || { echo "kept   $b (no work-branch prefix)"; continue; }
    rr=$(git rev-parse -q --verify "refs/remotes/origin/$b" || true)
    lr=$(git rev-parse -q --verify "refs/heads/$b" || true)
    [ -n "$rr$lr" ] || { echo "gone   $b"; continue; }
    ok=1; why=
    if [ -n "$rr" ] && ! integrated "refs/remotes/origin/$b"; then ok=0; why="origin/$b has commits main lacks"; fi
    if [ -n "$lr" ] && ! integrated "refs/heads/$b"; then ok=0; why="${why:+$why; }local $b has commits main lacks"; fi
    if [ "$ok" = 1 ]; then
      if [ -n "$lr" ]; then
        w=$(worktree_of "$b")
        if [ -n "$w" ]; then remove_worktree "$w" || true; fi
        if [ -n "$(worktree_of "$b")" ] && [ "$dry" = 0 ]; then
          echo "kept   $b (checked out in $(worktree_of "$b"))"; echo "$b $sha" >> "$keep"; continue
        fi
      fi
      if [ -n "$rr" ]; then run git push -q origin --delete "$b" && echo "deleted origin/$b"; fi
      if [ -n "$lr" ]; then run git branch -q -D "$b" && echo "deleted $b"; fi
    else
      unverified=1
      echo "UNVERIFIED $b: $why"
      label=${b//\//_}
      if [ -n "$rr" ]; then bundle "refs/remotes/origin/$b" "$label" || true; fi
      if [ -n "$lr" ]; then bundle "refs/heads/$b" "local-$label" || true; fi
      printf '%s UNVERIFIED lane=%s branch=%s (%s); bundle in %s\n' "$(date +%FT%T)" "$lane" "$b" "$why" "$arch" >> "$pending"
      echo "$b $sha" >> "$keep"
    fi
  done < "$rec"
  if [ ! -s "$keep" ]; then
    remove_worktree "$sxir_state/wt/$lane" || true
    [ "$dry" = 1 ] || rm -f "$rec"
  else
    echo "kept   lane $lane: its unverified branches stay (a worktree of a landed branch is removed with it)"
    [ "$dry" = 1 ] || cp "$keep" "$rec"
  fi
  rm -f "$keep"
done
if [ "$unverified" = 1 ]; then echo "land-cleanup: unverified branches are listed in $pending for the leader"; fi
exit 0
