#!/usr/bin/env bash
# Vet the tree under each of its build tags, where the tag changes it.
#
#	hack/vet-tags.sh [tag...]
#
# go vet ./... sees the default build only, so a file that only a build tag selects, or one that a tag removes, can
# stop compiling unnoticed. For each sxir_ tag named in a build constraint of a tracked Go file (or each tag given),
# this runs go vet with the tag on the packages that hold such a file: those whose files the tag selects or
# removes. A package that only imports one of them is not vetted again under the tag: go vet ./... under every tag
# would take minutes per tag. It exits non-zero when vet fails under any tag; a run takes about a minute.
set -u
# A direct run builds with the tree's flags too, as the gate and the queue do (hack/build-flags.sh).
GOFLAGS=$("$(dirname "$0")/build-flags.sh" merge "$(dirname "$0")/..") || exit 2
export GOFLAGS
cd "$(dirname "$0")/.." || exit 1
# tagged [tag]: the tracked Go files whose build constraint names the tag, or any sxir_ tag.
tagged() {
	git ls-files -z '*.go' | xargs -0 grep -l -E "^//go:build .*\\b${1:-sxir_[a-z0-9_]+}\\b" 2>/dev/null
}
if [ $# -gt 0 ]; then
	tags="$*"
else
	tags=$(tagged | xargs grep -h '^//go:build' | grep -o -E 'sxir_[a-z0-9_]+' | sort -u)
fi
[ -n "$tags" ] || { echo "vet-tags: no build tags found" >&2; exit 1; }
status=0
for t in $tags; do
	case $t in *[!a-z0-9_]* | '') echo "vet-tags: $t: not a build tag" >&2; exit 2 ;; esac
	pkgs=$(tagged "$t" | xargs -n1 dirname | sort -u | sed 's|^|./|')
	[ -n "$pkgs" ] || { echo "vet-tags: $t: no build constraint names it" >&2; exit 2; }
	# shellcheck disable=SC2086
	if go vet -tags "$t" $pkgs; then
		echo "vet-tags: $t: ok ($(echo "$pkgs" | wc -l | tr -d ' ') packages)"
	else
		echo "vet-tags: $t: FAILED" >&2
		status=1
	fi
done
exit $status
