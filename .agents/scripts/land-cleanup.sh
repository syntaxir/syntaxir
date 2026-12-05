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
#   deleted, and the lane stays on record. Only the lane's own worktree ($SXIR_AGENT_STATE/wt/<lane>)
#   is removed: with the landed branch it has checked out, or when the whole lane was cleaned and its
#   HEAD is in origin/main or in a ref that stays. A worktree with uncommitted or untracked files, or
#   with a HEAD that no ref keeps, is never removed (no --force); it is listed instead. A branch that
#   another worktree has checked out stays, and the worktree is named.
#   The remote branch is deleted only if it still has the tip that was verified (a lease), and the
#   local one only if it still has the verified tip. A delete that fails keeps the branch and the
#   lane's record, is reported on stderr and makes the run exit 1; so does a branch whose integration
#   cannot be decided (any git error counts as not integrated). A failure of `git worktree list`
#   keeps the branch the same way: it could be checked out where the run cannot see.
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
fail=0

# integrated REF: every commit of REF is in origin/main by patch-id (git cherry shows no "+"). An error
# of git cherry means "not integrated".
integrated() {
  local out
  out=$(git cherry origin/main "$1" 2>/dev/null) || return 1
  ! printf '%s\n' "$out" | grep -q '^+'
}
# worktree_of BRANCH LIST prints the path of every worktree that has BRANCH checked out, from LIST, the
# output of `git worktree list --porcelain`, which the caller takes first and checks: an empty answer
# of a failed command would read as "checked out nowhere" and let the branch go.
worktree_of() {
  printf '%s\n' "$2" | awk -v r="refs/heads/$1" '/^worktree /{w=substr($0,10)} $1=="branch" && $2==r {print w}'
}
# head_kept W: the HEAD of worktree W is in origin/main or in a branch, remote branch or tag. Anything
# git cannot tell counts as not kept.
head_kept() {
  local h
  h=$(git -C "$1" rev-parse -q --verify HEAD 2>/dev/null) || return 1
  git merge-base --is-ancestor "$h" origin/main 2>/dev/null && return 0
  [ -n "$(git for-each-ref --contains "$h" refs/heads refs/remotes refs/tags 2>/dev/null)" ]
}
# remove_worktree PATH: remove a clean worktree; it returns 1 when the worktree stays.
remove_worktree() {
  local w=$1
  [ -d "$w" ] || return 0
  [ "$w" != "$here_top" ] || { echo "kept   worktree $w (it is this one)"; return 1; }
  if [ -n "$(git -C "$w" status --porcelain)" ]; then
    echo "kept   worktree $w (uncommitted or untracked files; remove it by hand)"
    printf '%s DIRTY-WORKTREE %s\n' "$(date +%FT%T)" "$w" >> "$pending"
    return 1
  fi
  if run git worktree remove "$w"; then echo "removed worktree $w"; else echo "FAILED to remove worktree $w" >&2; fail=1; return 1; fi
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
  own=$sxir_state/wt/$lane
  if [ -d "$own" ]; then own=$(cd "$own" && pwd -P); fi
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
    if [ -n "$rr" ] && ! integrated "refs/remotes/origin/$b"; then ok=0; why="origin/$b has commits main lacks, or cannot be compared"; fi
    if [ -n "$lr" ] && ! integrated "refs/heads/$b"; then ok=0; why="${why:+$why; }local $b has commits main lacks, or cannot be compared"; fi
    if [ "$ok" = 1 ]; then
      if [ -n "$lr" ]; then
        # Only this lane's own worktree goes with the branch; another worktree on it keeps the branch.
        if ! wl=$(git worktree list --porcelain); then
          echo "FAILED to list the worktrees; $b stays" >&2
          fail=1; echo "$b $sha" >> "$keep"; continue
        fi
        others=
        mine=0
        while read -r w; do
          [ -n "$w" ] || continue
          if [ "$w" = "$own" ]; then mine=1; else others="$others $w"; fi
        done <<< "$(worktree_of "$b" "$wl")"
        if [ -n "$others" ]; then
          echo "kept   $b (checked out in$others, which is not the worktree of lane $lane)"
          echo "$b $sha" >> "$keep"; continue
        fi
        if [ "$mine" = 1 ] && ! remove_worktree "$own"; then
          echo "kept   $b (its worktree $own stays)"
          echo "$b $sha" >> "$keep"; continue
        fi
      fi
      if [ -n "$rr" ]; then
        if run git push -q --force-with-lease="refs/heads/$b:$rr" origin --delete "$b"; then
          echo "deleted origin/$b"
        else
          echo "FAILED to delete origin/$b; it and the local branch stay" >&2
          fail=1; echo "$b $sha" >> "$keep"; continue
        fi
      fi
      if [ -n "$lr" ]; then
        if run git update-ref -d "refs/heads/$b" "$lr"; then echo "deleted $b"; else echo "FAILED to delete $b" >&2; fail=1; echo "$b $sha" >> "$keep"; fi
      fi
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
    if [ -d "$own" ]; then
      if head_kept "$own"; then
        remove_worktree "$own" || true
      else
        echo "kept   worktree $own (its HEAD is in no branch, tag or origin/main)"
        printf '%s UNREFERENCED-HEAD %s\n' "$(date +%FT%T)" "$own" >> "$pending"
        unverified=1
      fi
    fi
    [ "$dry" = 1 ] || rm -f "$rec"
  else
    echo "kept   lane $lane: its remaining branches stay on record"
    [ "$dry" = 1 ] || cp "$keep" "$rec"
  fi
  rm -f "$keep"
done
if [ "$unverified" = 1 ]; then echo "land-cleanup: unverified branches and worktrees are listed in $pending for the leader"; fi
if [ "$fail" = 1 ]; then echo "land-cleanup: some deletions failed (see FAILED above); run it again after fixing the cause" >&2; exit 1; fi
exit 0
