#!/bin/sh
# Print the packages whose tests a change can affect.
#
#	hack/affected-tests.sh [base [head]]      packages, one import path per line (default base origin/main, head HEAD)
#	hack/affected-tests.sh -why [base [head]] each package with the changed file that selected it
#
# The set is the reverse closure, over imports, test imports and external test imports, of
#   - the packages that contain a changed file, or embed it (a non-Go file too: the code of the package can read it);
#   - the packages whose Go files name the path of a changed non-Go file or one of its parent directories
#     (testdata/grammars, spec/language, docs, ...): tests read such files by path. A path is named where it does
#     not go on into a longer name or into one of its entries: internal/testing/codegentest, in an import path or a
#     comment, names that directory, not internal/testing, so that a fixture under internal/testing/archtest/testdata
#     selects what names internal/testing/archtest (its package, and what imports it) and not every package that
#     mentions another directory of internal/testing. internal/testing/, a glob below it, or the file's own path
#     still name it;
#   - the packages that build generated programs (HEAVY below), when a file of the Go or TypeScript library
#     of generated parsers, of core or of the generator test helpers changed, because those programs reach
#     it through a copy or a replace directive that the import graph does not show.
#   - the packages that hold or check a copy of the Go library (COPIES below), when a file of it changed: the
#     engine's shared copies (internal/runtime/state/sharedsrc) and the embedded copy (libsrc) read it by path.
# A change of go.mod, go.work, go.sum or this script selects every package and both of the following lines. The output ends with the lines
# "# generate" and "# alpha" when `go generate ./internal/backend/... ./internal/runtime/state/sharedsrc ./bench ./internal/frontend/parser ./spec/language/... ./internal/optcatalog` or hack/test-alpha-parsers.sh is affected.
# Both run the generator, cmd/sxir: a change of a non-test Go file of cmd/sxir or of a package it depends on, or of a
# file such a package embeds, affects both, besides the paths that the rules below name (the grammars, the generate
# targets and their inputs). go generate is also affected by a change of a non-test Go file of a package that the
# catalog generator, internal/optcatalog, depends on, or of the catalog pages it reads and writes.
set -eu
why=0
[ "${1:-}" = -why ] && { why=1; shift; }
base=${1:-origin/main}
head=${2:-HEAD}
root=$(git rev-parse --show-toplevel)
cd "$root"
tmp=${TMPDIR:-/tmp}/affected.$$
trap 'rm -f "$tmp.files" "$tmp.pkgs"' EXIT
git diff --no-renames --name-only "$base" "$head" > "$tmp.files"
# The packages are those of the checked-out tree. go list runs to a file, not into the pipe: a failing go list
# must fail the script, not leave an empty package set that selects nothing.
go list -json ./... > "$tmp.pkgs"
python3 -I -c '
import json, sys, os, re, subprocess
why = int(sys.argv[1]); files = [l.strip() for l in open(sys.argv[2]) if l.strip()]
root = os.getcwd(); mod = "syntaxir.dev/sxir"
dec = json.JSONDecoder(); s = open(sys.argv[3]).read(); i = 0; pk = {}
while i < len(s):
    while i < len(s) and s[i].isspace(): i += 1
    if i >= len(s): break
    o, i = dec.raw_decode(s, i); pk[o["ImportPath"]] = o
rel = {p: os.path.relpath(o["Dir"], root) for p, o in pk.items()}
bydir = {r: p for p, r in rel.items()}
HEAVY = ["internal/backend/codegen/common", "internal/backend/codegen/golang/print", "internal/backend/codegen/typescript/print", "internal/runtime/engine", "pkg/runtime/libgo",
         "internal/testing/complexitytest", "spec/language", "codegen", "bench", "internal/frontend/check"]
HEAVY_TRIG = ("pkg/runtime/libgo/", "internal/backend/codegen/typescript/lib/", "pkg/runtime/", "internal/testing/codegentest/")
COPIES = ["internal/runtime/state/sharedsrc", "internal/runtime/state", "internal/backend/codegen/golang/libsrc"]
rev = {p: set() for p in pk}
for p, o in pk.items():
    for q in (o.get("Imports") or []) + (o.get("TestImports") or []) + (o.get("XTestImports") or []):
        if q in rev: rev[q].add(p)
text = {}
for p, o in pk.items():
    t = ""
    for f in sorted(os.listdir(o["Dir"])):
        if f.endswith(".go"):
            try: t += open(os.path.join(o["Dir"], f), errors="replace").read()
            except OSError: pass
    text[p] = t
embed = {}
for p, o in pk.items():
    for f in (o.get("EmbedFiles") or []) + (o.get("TestEmbedFiles") or []) + (o.get("XTestEmbedFiles") or []):
        embed.setdefault(os.path.relpath(os.path.join(o["Dir"], f), root), set()).add(p)
sel = {}
prop = set()
def add(p, f, up=False):
    sel.setdefault(p, f)
    if up: prop.add(p)
allp = False; gen = False; alpha = False
sxir = pk.get(mod + "/cmd/sxir")
if sxir is None: sys.exit("affected-tests: no package cmd/sxir, the generator")
gdeps = set(sxir.get("Deps") or []) | {mod + "/cmd/sxir"}
oc = pk.get(mod + "/internal/optcatalog")
if oc is None: sys.exit("affected-tests: no package internal/optcatalog, the catalog generator")
odeps = set(oc.get("Deps") or []) | {mod + "/internal/optcatalog", mod + "/internal/optcatalog/gen"}
for f in files:
    if f in ("go.mod", "go.work", "go.sum", "hack/affected-tests.sh"):
        allp = True; gen = True; alpha = True; sel.update({p: f for p in pk}); continue
    d = os.path.dirname(f); own = None
    while d:
        if d in bydir: own = bydir[d]; break
        d = os.path.dirname(d)
    if own and f.endswith((".go", ".s")): add(own, f, True)
    for p in embed.get(f, ()): add(p, f, True)
    # A non-Go file of a package can be read by its code at run time (a script or a table that a test helper loads),
    # so it affects the importers of the package as its Go files do.
    if own and not f.endswith(".go"): add(own, f, True)
    if not f.endswith(".go") or own is None:
        parts = f.split("/")
        for k in range(2, len(parts) + 1):
            a = re.compile(re.escape("/".join(parts[:k])) + r"(?![A-Za-z0-9_-]|[./][A-Za-z0-9_-])")
            for p, t in text.items():
                if a.search(t): add(p, f)
    if (own in gdeps and f.endswith((".go", ".s")) and not f.endswith("_test.go")) or any(p in gdeps for p in embed.get(f, ())):
        gen = True; alpha = True
    if (own in odeps and f.endswith(".go") and not f.endswith("_test.go")) or f.startswith(("docs/optimizations/", "docs/guide/code-generation.md")):
        gen = True
    if f.startswith("pkg/runtime/libgo/"):
        for c in COPIES: add(mod + "/" + c, f, True)
    if f.startswith(HEAVY_TRIG):
        for h in HEAVY: add(mod + ("/" + h if h else ""), f, True)
    if f.startswith(("pkg/compiler/", "pkg/runtime/", "bench/", "spec/language/", "internal/backend/", "internal/frontend/check/", "internal/runtime/engine/", "internal/frontend/parser/", "internal/ir/", "testdata/grammars/", "internal/bench/")):
        gen = True
    if f.startswith(("testdata/grammars/", "internal/backend/codegen/common/", "internal/frontend/check/", "internal/runtime/engine/", "internal/frontend/parser/", "pkg/compiler/", "pkg/runtime/", "internal/ir/")):
        alpha = True
# The closure walks from every package whose change reaches its importers, also one that a path rule selected
# first: being selected does not stop the walk, being walked does.
work = list(prop); walked = set(prop)
while work:
    p = work.pop()
    for r in rev.get(p, ()):
        if r not in walked: walked.add(r); sel.setdefault(r, sel[p]); work.append(r)
# A package that the change deleted is no longer in pk: it has no tests to run (the HEAVY list and the rules
# above can still name it), and its reverse dependencies at the head were selected through pk.
for p in sorted(p for p in sel if p in pk):
    print((p + "\t" + sel[p]) if why else p)
if gen: print("# generate")
if alpha: print("# alpha")
' "$why" "$tmp.files" "$tmp.pkgs"
