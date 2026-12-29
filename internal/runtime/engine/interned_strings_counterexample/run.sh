#!/bin/sh
# Counts the bytes that a Document hashes for its table of interned strings on the grammar of
# counterexample_test.go.txt, where the units are linear and the bindings read a quadratic number of
# bytes. It adds the counter and the test to the tree through an overlay and changes no tracked file.
#
# It needs a tree that has the table, such as 93e8c5d24, whose shared copies are stale:
#
#   mkdir -p .scratch/ce && cp internal/runtime/engine/interned_strings_counterexample/* .scratch/ce/
#   git checkout --detach 93e8c5d24
#   go generate ./internal/runtime/state/sharedsrc
#   sh .scratch/ce/run.sh
GOROOT="$(go env GOROOT)"; export GOROOT
C=$(cd "$(dirname "$0")" && pwd) || exit 1
W=$(git rev-parse --show-toplevel) || exit 1
cd "$W" || exit 1
O=$W/.scratch/ce; mkdir -p "$O" || exit 1
M=$W/internal/runtime/state/memo.go
git rev-parse HEAD; git status --short
python3 - "$M" "$O/memo.go.txt" <<'P' || exit 1
import sys
s=open(sys.argv[1]).read()
a='func (t *MemoTable) intern(s string) uint64 {\n'
assert s.count(a)==1, 'the tree has no table of interned strings'
s=s.replace(a,a+'\tZZInternBytes += uint64(len(s))\n')+'\n// ZZInternBytes counts the bytes that intern hashes.\nvar ZZInternBytes uint64\n'
open(sys.argv[2],'w').write(s)
P
printf '{"Replace":{"%s":"%s","%s":"%s"}}\n' "$M" "$O/memo.go.txt" "$W/internal/runtime/engine/zz_counterexample_test.go" "$C/counterexample_test.go.txt" > "$O/overlay.json"
go test -count=1 -v -overlay "$O/overlay.json" -run '^TestZZCounterexample$' ./internal/runtime/engine > "$O/out.log" 2>&1
code=$?
echo "exit $code"
grep -E '^ZZ|^(ok|FAIL|---|panic)|\.go:' "$O/out.log" | cut -c1-220
exit $code
