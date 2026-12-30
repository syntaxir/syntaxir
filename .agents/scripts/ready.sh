#!/usr/bin/env bash
# Usage: ready.sh [--base REV] "<scope, Refs #N>" "<checks run, each with its exit status>" ["<review verdict file>"]
#        ready.sh --withdraw <branch> <sha> "<reason>" [--copy N]
# Run in your worktree after pushing. Appends the READY line to $SXIR_AGENT_STATE/landing-train.md:
#   READY <branch> <sha> base <sha> | <scope> | <checks>[ golden: <paths>] | <review> | basis: <basis>
# A tip is ready on a gate, on a review, or on both, and <basis> says which: `gate <levels>`, `review`, or
# `gate <levels>, review`.
#   gate    run-gate.sh recorded a passing run on this exact tip, from a base that covers the branch's range since
#           main, at a level that covers the change: docs when it touches only the documentation paths
#           (GATE_DOCS_PATHS of hack/gate-paths.sh), else code (engine covers code).
#   review  <review verdict file> is the record of an independent review. Its last verdict line outside code blocks
#           decides: a line that starts with `Verdict` (plain, bold, a heading), which must read `Verdict: LAND <sha>`,
#           <sha> being at least 9 digits of this tip; so a later recheck appended to the file replaces an earlier
#           verdict, as does a later line that names the verdict with another outcome (FIX, changes, reject, hold, ...).
#           A file with no verdict line, one that cannot be read, or an unclosed code block is refused.
#           <checks>, separated by `;`, then give the result of the branch's own checks at this tip: each ends in
#           `exit 0` and names no other exit. A change of the golden paths (hack/gate-paths.sh), or one that can change
#           generated text (hack/affected-tests.sh reports `# generate`, or cannot tell), also needs one check to be the
#           command that pins them: `go test -run TestGeneratedOutputManifest <its package>: exit 0`, or
#           `run-gate.sh code: exit 0` (or engine).
# Without a passing gate or such a review the branch is refused.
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
# What the line stands on (see the header). A gate is the record that run-gate.sh writes (sxir_gate_record), keyed by
# the tip, with the base and the levels. The range is origin/main's merge base with the tip, whatever --base says, so a
# stacked branch cannot hide its parent's changes. --no-renames lists a file moved out of a path as changed too. The
# READY line names the golden paths that the range touches (`golden: <paths>` after the checks, the first three and "…"
# for more), so that the train knows: it runs their long tier, on GitHub Actions.
# shellcheck source=../../hack/gate-paths.sh
. "$here/../../hack/gate-paths.sh"
mb=$(git merge-base origin/main "$sha")
changed=$(git diff --no-renames --name-only "$mb" "$sha")
# The golden paths, one a line: the first three, and "…" when there are more.
touched=$(printf '%s\n' "$changed" | grep -E "$GATE_GOLDEN_PATHS" | awk 'NR <= 3 { print } END { if (NR > 3) print "…" }' || true)
golden=
[ -z "$touched" ] || golden=" golden: $(echo "$touched" | tr "\n" " " | sed 's/ $//')"
need=docs
# A here-string, not a pipe: under pipefail grep -q would break the pipe of a long list and read as "no match".
if [ -n "$changed" ] && grep -qvE "$GATE_DOCS_PATHS" <<< "$changed"; then need=code; fi

basis=
rec=$(sxir_gate_record "$sha")
rtip= rbase= rlev=
if [ -f "$rec" ]; then
  rtip=$(sed -n 's/^tip=\([0-9a-f]*\) .*/\1/p' "$rec")
  rbase=$(sed -n 's/^tip=[0-9a-f]* base=\([0-9a-f]*\) .*/\1/p' "$rec")
  rlev=$(sed -n 's/.* levels=//p' "$rec" | sed 's/ *$//')
fi
# shellcheck disable=SC2086  # the levels are words
if [ "$rtip" = "$sha" ] && [ -n "$rbase" ] && [ -n "$rlev" ] && bash "$here/../../hack/gate-levels.sh" --covers "$need" $rlev &&
  git merge-base --is-ancestor "$rbase" "$mb" 2>/dev/null; then
  basis="gate $rlev"
fi

# pinned: the change touches golden paths or can change generated text, so that a review needs the run that pins them.
pinned() {
  [ -z "$touched" ] || return 0
  [ "$need" = code ] || return 1
  (
    cd "$(git rev-parse --show-toplevel)" || exit 0
    # shellcheck source=../../hack/gate-levels.sh
    . "$here/../../hack/gate-levels.sh"
    gate_levels_load "$mb"
    [ "$aff_state" != ok ] || has_line "$aff_raw" -x -e '# generate'
  )
}
# pin_run: one check is, from its start to its result, the output manifest test of a package that holds it, or a code
# or engine gate. Nothing but the command, an optional parenthesis (a log) and `exit 0` may stand in it, so that
# prose that mentions a run, or says it did not happen, is not one.
pin_run() {
  local seg flag result gate test pkg
  flag='-v|-count[ =][0-9]+|-timeout[ =][^ ]+|-tags[ =][^ ]+|-run[ =][^ ]+'
  result='( \([^()]*\))?:? exit 0[[:space:]]*$'
  gate='^[[:space:]]*([^ ]*/)?(run-gate|gate)\.sh( (-[wtb]|--base) [^ ]+)*( docs)?( (code|engine))+( docs)?'$result
  test="^[[:space:]]*([^ ]*testslot\\.sh )?go test( ($flag|\\./[^ :]*))+$result"
  pkg=' \./((internal/(backend/(codegen/)?)?)?\.\.\.|internal/backend/codegen/common/?)( |:|$)'
  while IFS= read -r seg; do
    [[ $seg =~ $gate ]] && return 0
    [[ $seg =~ $test && $seg =~ -run[\ =][^\ ]*TestGeneratedOutputManifest && $seg =~ $pkg ]] && return 0
  done <<< "$(tr ';' '\n' <<< "$checks")"
  return 1
}
# verdict_of FILE prints the last verdict line of the Markdown FILE without its emphasis and leading markers, empty when
# it has none, and UNCLOSED when a code fence stays open, which would hide what follows.
verdict_of() {
  awk '
    BEGIN { blank = 1 }
    { t = $0; sub(/\r$/, "", t); line = t; sub(/^ ? ? ?/, "", t) }
    fence != "" { if (index(t, fence) == 1) { rest = t; gsub(substr(fence, 1, 1), "", rest); if (rest ~ /^[ \t]*$/) fence = "" } next }
    t ~ /^(```|~~~)/ { match(t, t ~ /^`/ ? "^`+" : "^~+"); fence = substr(t, 1, RLENGTH); blank = 0; next }
    line ~ /^[ \t]*$/ { blank = 1; next }
    line ~ /^(    |\t)/ && (blank || code) { code = 1; blank = 0; next }
    {
      code = 0; blank = 0
      gsub(/[*_`]/, "", t); sub(/^[ \t#>|+-]*/, "", t); sub(/^[0-9]+\.[ \t]+/, "", t); sub(/[ \t]+$/, "", t)
      low = tolower(t)
      if (low ~ /^([a-z-]+ )?([a-z-]+ )?verdict[ \t]*(:|\||=|\(| -|—|$)/) last = t
      # Prose that gives another outcome after a verdict line, such as "The final verdict is FIX", takes it back.
      else if (last != "" && low ~ /(^|[^a-z])verdict([^a-z]|$)/ && low ~ /(^|[^a-z])(fix|changes|reject|rejected|block|blocked|hold|fail|not land)([^a-z]|$)/) last = t
    }
    END { print (fence != "") ? "UNCLOSED" : last }
  ' "$1"
}
# unpassed: the first check that does not end in exit 0 or names another exit, after "x", so that an empty one shows.
unpassed() {
  local seg end='(^|[^[:alnum:]_])exit 0[[:space:]]*$'
  while IFS= read -r seg; do
    if ! [[ $seg =~ $end ]] || [ "$(grep -oiw exit <<< "$seg" | wc -l)" -ne 1 ]; then echo "x$seg"; return 0; fi
  done <<< "$(tr ';' '\n' <<< "$checks")"
}
# why_no_review: why the verdict file and the checks do not stand for the tip, when they do not.
why_no_review=
if [ "$review" = none ]; then
  why_no_review="no review verdict file is given"
elif [ ! -f "$review" ]; then
  why_no_review="there is no review verdict file $review"
else
  verdict=$(verdict_of "$review") || die "cannot read $review"
  bad=$(unpassed)
  if [[ ! $verdict =~ ^Verdict:[[:space:]]+LAND[[:space:]]+([0-9a-f]{9,40})$ ]]; then
    why_no_review="the last verdict line of $review is not 'Verdict: LAND <sha>': '$verdict'"
  elif [[ $sha != "${BASH_REMATCH[1]}"* ]]; then
    why_no_review="$review approves ${BASH_REMATCH[1]}, not the tip $(git rev-parse --short=9 "$sha")"
  elif [ -n "$bad" ]; then
    why_no_review="each check ends in 'exit 0' and names no other exit, not: '${bad#x}'"
  elif pinned && ! pin_run; then
    why_no_review="the change touches golden paths or generated text, and no check is the command that pins them (go test -run TestGeneratedOutputManifest ./internal/backend/codegen/common: exit 0, or run-gate.sh code: exit 0)"
  else
    basis=${basis:+$basis, }review
    review=$(cd "$(dirname "$review")" && pwd -P)/${review##*/}
  fi
fi
[ -n "$basis" ] || die "nothing shows that $(git rev-parse --short=9 "$sha") is ready. No passing $need gate on it from a base at or before $(git rev-parse --short=9 "$mb") is recorded in $rec, and $why_no_review. Either run .agents/scripts/run-gate.sh -w $(git rev-parse --show-toplevel) $need, or give the verdict file of an independent review of this tip and the checks of the branch (then ready.sh again)"
mkdir -p "$sxir_state"
line="READY $branch $(git rev-parse --short=9 "$sha") base $baseinfo | $scope | $checks$golden | $review | basis: $basis"
printf '%s\n' "$line" >> "$sxir_state/landing-train.md"
echo "$line"
