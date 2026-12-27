#!/usr/bin/env bash
# Pins the goldens of the strict-valid and recovered differentials of recovery
# (internal/testing/recoverystrict/testdata): the results from the engine of REV, which runs the
# generator of this checkout in a temporary worktree of REV, on the fixture files of this
# checkout, and then the units of this checkout's parse with recovery off. REV must be a revision
# before strict-first recovery, whose engine parses G^k as the oracle needs; by default it is the
# last commit before it. The header of each golden file records the commit. A grammar added to
# recoverystrict.Grammars needs a new run.
set -euo pipefail

usage() { echo "usage: $0 [REV]" >&2; exit 2; }
[[ ${1:-} == -h ]] && usage
rev=${1:-5c8e9e172b6a74799a9f177f169bf9d267e9f919}
here=$(git rev-parse --show-toplevel)
sha=$(git -C "$here" rev-parse --verify "$rev^{commit}") || { echo "no commit $rev" >&2; exit 1; }
pkg=internal/testing/recoverystrict
out=$here/$pkg/testdata
tmp=$here/.scratch/strict-goldens-$$
git -C "$here" worktree add --detach "$tmp" "$sha" >/dev/null || { echo "no worktree of $rev" >&2; exit 1; }
trap 'git -C "$here" worktree remove --force "$tmp"' EXIT
mkdir -p "$tmp/$pkg/genstrict" "$out/recovered"
cp "$here/$pkg/recoverystrict.go" "$here/$pkg/recovered.go" "$tmp/$pkg/" || exit 1
cp "$here/$pkg/genstrict/main.go" "$tmp/$pkg/genstrict/" || exit 1
rm -f "$out"/*.jsonl "$out"/recovered/*.jsonl
(cd "$tmp" && go run "./$pkg/genstrict" -root "$here" -out "$out" -rev "$sha") || { echo "the generator failed on $rev" >&2; exit 1; }
(cd "$here" && go test "./$pkg" -run TestStrictValid -count=1 -update-units) || { echo "pinning the units failed" >&2; exit 1; }
echo "results pinned from $sha, units from this checkout"
