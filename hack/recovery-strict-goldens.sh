#!/usr/bin/env bash
# Pins the goldens of the strict-valid and recovered differentials of recovery
# (internal/testing/recoverystrict/testdata): the results from the engine of EngineCommit in
# recoverystrict.go, the last commit before strict-first recovery, which runs the generator of this
# checkout in a temporary worktree, on the fixture files of this checkout, and then the units of this
# checkout's parse with recovery off. The header of each golden file records the commit, which the
# tests check. A run that fails before the end keeps the goldens as they were. It checks no result:
# run the tests of the package after it. A grammar added to recoverystrict.Grammars needs a new run.
set -euo pipefail

[[ $# -eq 0 ]] || { echo "usage: $0" >&2; exit 2; }
here=$(git rev-parse --show-toplevel)
pkg=internal/testing/recoverystrict
sha=$(sed -n 's/^const EngineCommit = "\([0-9a-f]\{40\}\)"$/\1/p' "$here/$pkg/recoverystrict.go")
[[ -n $sha ]] || { echo "no EngineCommit in $pkg/recoverystrict.go" >&2; exit 1; }
out=$here/$pkg/testdata
work=$here/.scratch/strict-goldens-$$
tmp=$work/engine
mkdir -p "$work/new/recovered" || exit 1
restore() {
  git -C "$here" worktree remove --force "$tmp" || true
  if [[ -d $work/old ]]; then rm -rf "$out" && mv "$work/old" "$out"; fi
  rm -rf "$work"
}
trap restore EXIT
git -C "$here" worktree add --detach "$tmp" "$sha" >/dev/null || { echo "no worktree of $sha" >&2; exit 1; }
mkdir -p "$tmp/$pkg/genstrict"
for f in "$here/$pkg"/*.go "$here/$pkg/genstrict/main.go"; do
  [[ $f == *_test.go ]] && continue
  cp "$f" "$tmp/${f#"$here/"}" || exit 1
done
(cd "$tmp" && go run "./$pkg/genstrict" -root "$here" -out "$work/new" -rev "$(git rev-parse HEAD)") || { echo "the generator failed on $sha" >&2; exit 1; }
mv "$out" "$work/old" && mv "$work/new" "$out" || exit 1
(cd "$here" && go test "./$pkg" -run '^TestStrictValid$' -count=1 -update-units) || { echo "pinning the units failed" >&2; exit 1; }
rm -rf "$work/old"
echo "results pinned from $sha, units from this checkout"
