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
cd "$(dirname "$0")/.." || exit 1
# tagged [tag]: the tracked Go files whose build constraint names the tag, or any sxir_ tag.
tagged() {
	git ls-files -z '*.go' | xargs -0 grep -l -E "^//go:build .*\\b${1:-sxir_[a-z0-9_]+}\\b" 2>/dev/null
}
# A tag set (tags joined by commas) is vetted as one entry, for files that only the tags together select, on the
# packages of each of its tags. sxir_s4,sxir_vm_save_check builds the S4 engine with the checker of the states its
# frames restore. The set goes away with the sxir_s4 tag: once the engine is the default build,
# sxir_vm_save_check alone selects it.
# sxir_s4,sxir_reference_vm_unchecked_registers runs the engine's frames over checked register files, the oracle
# of the windows that the default build keeps as addresses; it goes away with the sxir_s4 tag as well.
tag_sets='sxir_s4,sxir_vm_save_check sxir_s4,sxir_reference_vm_unchecked_registers'
if [ $# -gt 0 ]; then
	tags="$*"
else
	tags=$(echo $(tagged | xargs grep -h '^//go:build' | grep -o -E 'sxir_[a-z0-9_]+' | sort -u))
	# A set joins only when the tree names each of its tags.
	for s in $tag_sets; do
		keep=1
		for m in ${s//,/ }; do case " $tags " in *" $m "*) ;; *) keep= ;; esac; done
		[ -z "$keep" ] || tags="$tags $s"
	done
fi
[ -n "$tags" ] || { echo "vet-tags: no build tags found" >&2; exit 1; }
status=0
for t in $tags; do
	pkgs=
	for m in ${t//,/ }; do
		case $m in *[!a-z0-9_]* | '') echo "vet-tags: $t: $m is not a build tag" >&2; exit 2 ;; esac
		mp=$(tagged "$m" | xargs -n1 dirname | sort -u | sed 's|^|./|')
		[ -n "$mp" ] || { echo "vet-tags: $t: no build constraint names $m" >&2; exit 2; }
		pkgs="$pkgs $mp"
	done
	pkgs=$(echo $pkgs | tr ' ' '\n' | sort -u)
	# shellcheck disable=SC2086
	if go vet -tags "$t" $pkgs; then
		echo "vet-tags: $t: ok ($(echo "$pkgs" | wc -l | tr -d ' ') packages)"
	else
		echo "vet-tags: $t: FAILED" >&2
		status=1
	fi
done
exit $status
