#!/usr/bin/env bash
# Usage: ready.sh [--base REV] "<scope, Refs #N>" "<checks run, each with its exit status>" ["<review verdict file>"]
# Run in your worktree after pushing. Appends the READY line to $SXIR_AGENT_STATE/landing-train.md:
#   READY <branch> <sha> base <sha> | <scope> | <checks> | <review>
# The base is the merge base with origin/main. For a branch stacked on another, --base REV (the
# parent branch or commit, an ancestor of HEAD) makes the base the parent tip and records it as
#   base <sha> (parent <REV>)
# Refuses a dirty worktree, a branch that is not pushed at HEAD, a bad branch prefix, and a range
# that fails hack/check-commits.sh on base..HEAD.
set -euo pipefail
here=$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd -P)
# shellcheck source=lib.sh
. "$here/lib.sh"
pbase=
if [ "${1:-}" = --base ]; then [ $# -ge 2 ] || die "--base needs a revision"; pbase=$2; shift 2; fi
[ $# -ge 2 ] && [ $# -le 3 ] || { echo 'usage: ready.sh [--base REV] "<scope>" "<checks with exit status>" ["<review file>"]' >&2; exit 2; }
scope=$1; checks=$2; review=${3:-none}
branch=$(git symbolic-ref --short HEAD) || die "detached HEAD"
sxir_branch_ok "$branch" || die "branch $branch has no prefix feat/, fix/, perf/ or docs/"
[ -z "$(git status --porcelain --untracked-files=no)" ] || die "the worktree has uncommitted changes"
git fetch -q origin
sha=$(git rev-parse HEAD)
[ "$(git rev-parse -q --verify "refs/remotes/origin/$branch" || true)" = "$sha" ] || die "origin/$branch is not at HEAD $sha: push first (push-branch.sh)"
if [ -n "$pbase" ]; then
  base=$(git rev-parse -q --verify "$pbase^{commit}") || die "unknown --base $pbase"
  git merge-base --is-ancestor "$base" HEAD || die "--base $pbase is not an ancestor of HEAD"
  baseinfo="$(git rev-parse --short=9 "$base") (parent $pbase)"
  range=$base
else
  base=$(git merge-base origin/main HEAD)
  baseinfo=$(git rev-parse --short=9 "$base")
  range=origin/main
fi
"$here/../../hack/check-commits.sh" "$range" HEAD
# A change to the golden paths (hack/gate-paths.sh) needs a passing full gate on this exact tip: run-gate.sh records
# it as gates/<branch>.ok, with the levels it covered. The record is written only by run-gate.sh: do not write it by hand.
# shellcheck source=../../hack/gate-paths.sh
. "$here/../../hack/gate-paths.sh"
touched=$(git diff --name-only "$base" "$sha" | grep -E "$GATE_GOLDEN_PATHS" | head -3 || true)
if [ -n "$touched" ]; then
  rec=$sxir_state/gates/${branch//\//_}.ok
  rtip=$(sed -n 's/^tip=\([0-9a-f]*\) .*/\1/p' "$rec" 2>/dev/null || true)
  rlev=$(sed -n 's/^tip=[0-9a-f]* levels=//p' "$rec" 2>/dev/null || true)
  case " $rlev " in
  *" full "* | *" engine "* | *" all "*) covered=1 ;;
  *) covered= ;;
  esac
  if [ "$rtip" != "$sha" ] || [ -z "$covered" ]; then
    die "the change touches golden paths ($(echo "$touched" | tr "\n" " ")) and no passing full gate on $(git rev-parse --short=9 "$sha") is recorded in $rec. Run: .agents/scripts/run-gate.sh -w $(git rev-parse --show-toplevel) full  (then ready.sh again)"
  fi
fi
mkdir -p "$sxir_state"
line="READY $branch $(git rev-parse --short=9 "$sha") base $baseinfo | $scope | $checks | $review"
printf '%s\n' "$line" >> "$sxir_state/landing-train.md"
echo "$line"
