#!/usr/bin/env bash
# Usage: ready.sh [--base REV] "<scope, Refs #N>" "<checks run, each with its exit status>" ["<review verdict file>"]
#        ready.sh --withdraw <branch> <sha> "<reason>" [--copy N]
# Run in your worktree after pushing. Appends the READY line to $SXIR_AGENT_STATE/landing-train.md:
#   READY <branch> <sha> base <sha> | <scope> | <checks>[ golden: <paths>] | <review>
# The base is the merge base with origin/main. For a branch stacked on another, --base REV (the
# parent branch or commit, an ancestor of HEAD) makes the base the parent tip and records it as
#   base <sha> (parent <REV>)
# Refuses a dirty worktree, a branch that is not pushed at HEAD, a bad branch prefix, and a range
# that fails hack/check-commits.sh on base..HEAD.
# --withdraw takes back the READY lines of <branch> at <sha> (at least 7 digits of it) that no WITHDRAWN line
# covers yet, by appending one line per copy to the same file, which is append-only:
#   WITHDRAWN <branch> <sha> <date> copy <k> | <reason>
# <k> numbers the READY copies of the branch at that tip in file order. Without --copy every outstanding copy is
# withdrawn; with --copy N only copy N. A WITHDRAWN line written without `copy <k>` covers the earliest copy not
# covered by a numbered line. It needs no worktree of the branch, and refuses when the file has no READY line of it,
# or when the copies asked for are withdrawn already.
set -euo pipefail
here=$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd -P)
# shellcheck source=lib.sh
. "$here/lib.sh"
usage() { echo 'usage: ready.sh [--base REV] "<scope>" "<checks with exit status>" ["<review file>"] | ready.sh --withdraw <branch> <sha> "<reason>" [--copy N]' >&2; exit 2; }
if [ "${1:-}" = --withdraw ]; then
  case $# in 4) copy= ;; 6) [ "$5" = --copy ] || usage; copy=$6 ;; *) usage ;; esac
  branch=$2 sha=$3 reason=$4
  [[ $sha =~ ^[0-9a-f]{7,40}$ ]] || die "not a commit name of at least 7 digits: $sha"
  case $reason in '' | *$'\n'*) die "the reason must be one non-empty line" ;; esac
  [ -z "$copy" ] || [[ $copy =~ ^[1-9][0-9]*$ ]] || die "--copy needs a copy number from 1: $copy"
  train=$sxir_state/landing-train.md
  [ -f "$train" ] || die "no queue file $train"
  # The READY copies of the branch at the tip are numbered 1, 2, … in file order (the file is append-only, so the
  # numbers stay put). A WITHDRAWN line either names the copy it covers (`copy <k>`) or, written before that form,
  # covers the earliest copy that no `copy <k>` line covers. One call withdraws the outstanding copies, or with
  # --copy only that copy, one WITHDRAWN line each.
  out=$(B=$branch S=$sha awk '($1 == "READY" || $1 == "WITHDRAWN") && $2 == ENVIRON["B"] && (index($3, ENVIRON["S"]) == 1 || index(ENVIRON["S"], $3) == 1) && length($3) >= 7 {
      if ($1 == "READY") { n++; tip[n] = $3 } else if ($5 == "copy") { cov[$6] = 1 } else { legacy++ }
    }
    END {
      for (k = 1; k <= n && legacy > 0; k++) if (!cov[k]) { cov[k] = 1; legacy-- }
      print "COPIES " n + 0
      for (k = 1; k <= n; k++) if (!cov[k]) print "OUT " k " " tip[k]
    }' "$train")
  copies=$(printf '%s\n' "$out" | sed -n 's/^COPIES //p')
  [ "$copies" -gt 0 ] || die "$train has no READY line of $branch at $sha"
  outstanding=$(printf '%s\n' "$out" | sed -n 's/^OUT //p')
  [ -n "$outstanding" ] || die "$branch $sha is withdrawn already: every READY copy has a WITHDRAWN line"
  if [ -n "$copy" ]; then
    outstanding=$(printf '%s\n' "$outstanding" | awk -v k="$copy" '$1 == k')
    [ -n "$outstanding" ] || die "copy $copy of $branch $sha is not outstanding (it has $copies READY copies; withdrawn already, or no such copy)"
  fi
  day=$(date +%F)
  while IFS=' ' read -r k tip; do
    line="WITHDRAWN $branch $tip $day copy $k | $reason"
    printf '%s\n' "$line" >> "$train"
    echo "$line"
  done <<< "$outstanding"
  exit 0
fi
pbase=
if [ "${1:-}" = --base ]; then [ $# -ge 2 ] || die "--base needs a revision"; pbase=$2; shift 2; fi
[ $# -ge 2 ] && [ $# -le 3 ] || usage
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
# A change to the golden paths (hack/gate-paths.sh) needs a passing gate that covers code (hack/gate-levels.sh
# --covers) on this exact tip, whose base covers the branch's range since main: run-gate.sh writes that record
# (sxir_gate_record), keyed by the tip, with the base and the levels. A lane gates at code plus the long-tier tests of the
# packages it changed; the long tier that pins the goldens runs once per train, on GitHub Actions (train.sh actions),
# and train.sh land requires it for a stack that touches golden paths. The READY line names the golden paths it
# touches (`golden: <paths>` after the checks, the first three and "…" for more), so that the train knows. The range is origin/main's merge base with
# the tip, whatever --base says, so a stacked branch cannot hide its parent's golden changes. --no-renames lists a
# file moved out of a golden path as changed too.
# shellcheck source=../../hack/gate-paths.sh
. "$here/../../hack/gate-paths.sh"
mb=$(git merge-base origin/main "$sha")
# The golden paths, one a line: the first three, and "…" when there are more.
touched=$(git diff --no-renames --name-only "$mb" "$sha" | grep -E "$GATE_GOLDEN_PATHS" | awk 'NR <= 3 { print } END { if (NR > 3) print "…" }' || true)
golden=
if [ -n "$touched" ]; then
  rec=$(sxir_gate_record "$sha")
  rtip= rbase= rlev=
  if [ -f "$rec" ]; then
    rtip=$(sed -n 's/^tip=\([0-9a-f]*\) .*/\1/p' "$rec")
    rbase=$(sed -n 's/^tip=[0-9a-f]* base=\([0-9a-f]*\) .*/\1/p' "$rec")
    rlev=$(sed -n 's/.* levels=//p' "$rec")
  fi
  covered=
  # shellcheck disable=SC2086  # the levels are words
  [ -n "$rlev" ] && bash "$here/../../hack/gate-levels.sh" --covers code $rlev && covered=1
  if [ "$rtip" = "$sha" ] && [ -n "$rbase" ] && [ -n "$covered" ] &&
    git merge-base --is-ancestor "$rbase" "$mb" 2>/dev/null; then
    golden=" golden: $(echo "$touched" | tr "\n" " " | sed 's/ $//')"
  else
    die "the change touches golden paths ($(echo "$touched" | tr "\n" " ")) and no passing code gate on $(git rev-parse --short=9 "$sha") from a base at or before $(git rev-parse --short=9 "$mb") is recorded in $rec. Run: .agents/scripts/run-gate.sh -w $(git rev-parse --show-toplevel) code, plus the long-tier tests of the packages you changed (then ready.sh again)"
  fi
fi
mkdir -p "$sxir_state"
line="READY $branch $(git rev-parse --short=9 "$sha") base $baseinfo | $scope | $checks$golden | $review"
printf '%s\n' "$line" >> "$sxir_state/landing-train.md"
echo "$line"
