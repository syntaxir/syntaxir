#!/bin/sh
# Print the packages whose tests a change can affect.
#
#	hack/affected-tests.sh [base [head]]      packages, one import path per line (default base origin/main, head HEAD)
#	hack/affected-tests.sh -why [base [head]] each package with the changed file that selected it
#
# The set is the reverse closure, over imports, test imports and external test imports, of
#   - the packages that contain a changed Go or assembly file, or embed a changed file;
#   - the packages that a file outside every package, or a file of a package that is not one of its Go files, reaches by
#     path, because tests read such files: the package whose directory holds it, and those whose Go files name its path,
#     a directory above it (testdata/grammars, hack, ...) or the files of its kind beside it (site/*.sh). The literals
#     of a filepath.Join are read as the path that they form, a line that is only a comment is not read, and a name of
#     one level counts only as a whole literal: that of a file as it is, that of a directory, an ordinary word, only
#     from the root of the repository (../hack, or Join(root, "hack", name)). When there is none, and the docs level
#     does not cover the file (GATE_DOCS_PATHS in hack/gate-paths.sh), it is internal/testing/archtest, which checks
#     the tree.
#     They are selected without their importers, unless they also import, directly or not, a package of another item;
#   - the packages that build generated programs (HEAVY below), when a file of the Go or TypeScript library
#     of generated parsers, of core or of the generator test helpers changed, because those programs reach
#     it through a copy or a replace directive that the import graph does not show.
#   - the packages that hold or check a copy of the Go library (COPIES below), when a file of it changed: the
#     engine's shared copies (internal/runtime/state/sharedsrc) and the embedded copy (libsrc) read it by path.
# A change of go.mod, go.work, go.sum, the build flags (hack/goflags, or hack/build-flags.sh, which reads them) or this
# script selects every package and both of the following lines. The output ends with the lines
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
# A direct run builds with the tree's flags too, as the gate and the queue do (hack/build-flags.sh).
GOFLAGS=$("$(dirname "$0")/build-flags.sh" merge "$(dirname "$0")/..") || exit 2
export GOFLAGS
. "$(dirname "$0")/gate-paths.sh"
root=$(git rev-parse --show-toplevel)
cd "$root"
tmp=${TMPDIR:-/tmp}/affected.$$
trap 'rm -f "$tmp.files" "$tmp.pkgs"' EXIT
git diff --no-renames --name-only "$base" "$head" > "$tmp.files"
# The packages are those of the checked-out tree. go list runs to a file, not into the pipe: a failing go list
# must fail the script, not leave an empty package set that selects nothing.
go list -json ./... > "$tmp.pkgs"
python3 -I -c '
import functools, json, sys, os, re, subprocess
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
    t = re.sub(r"(?m)^\s*// .*$", "", t)
    # Join("..", "hack", "x.sh") names ../hack/x.sh, and Join(root, "hack", name) the directory ../hack.
    text[p] = re.sub(r"Join\((?:[^()]|\([^()]*\))*\)", lambda m: re.sub(r",\s*\"", ", \"../", re.sub(r"\"\s*,\s*\"", "/", m.group())), t)
@functools.lru_cache(maxsize=None)
def names(a, isfile):
    if "/" in a: return [p for p, t in text.items() if a in t]
    whole = re.compile(r"(?:\.\./|[\"`]" + ("/?" if isfile else "/") + ")" + re.escape(a) + r"/?[\"`]")
    return [p for p, t in text.items() if whole.search(t)]
embed = {}
for p, o in pk.items():
    for f in (o.get("EmbedFiles") or []) + (o.get("TestEmbedFiles") or []) + (o.get("XTestEmbedFiles") or []):
        embed.setdefault(os.path.relpath(os.path.join(o["Dir"], f), root), set()).add(p)
sel = {}      # the packages to test, each with a changed file that selects it
prop = set()  # those of them whose importers are affected too, not only their own tests: sel has a file that affects both
def add(p, f, up=False):
    if up and p not in prop: prop.add(p); sel[p] = f
    sel.setdefault(p, f)
allp = False; gen = False; alpha = False
sxir = pk.get(mod + "/cmd/sxir")
if sxir is None: sys.exit("affected-tests: no package cmd/sxir, the generator")
gdeps = set(sxir.get("Deps") or []) | {mod + "/cmd/sxir"}
oc = pk.get(mod + "/internal/optcatalog")
if oc is None: sys.exit("affected-tests: no package internal/optcatalog, the catalog generator")
odeps = set(oc.get("Deps") or []) | {mod + "/internal/optcatalog", mod + "/internal/optcatalog/gen"}
for f in files:
    if f in ("go.mod", "go.work", "go.sum", "hack/goflags", "hack/build-flags.sh", "hack/affected-tests.sh"):
        allp = True; gen = True; alpha = True; sel.update({p: f for p in pk}); continue
    d = os.path.dirname(f); own = None
    while d:
        if d in bydir: own = bydir[d]; break
        d = os.path.dirname(d)
    if own and f.endswith((".go", ".s")): add(own, f, True)
    for p in embed.get(f, ()): add(p, f, True)
    if own and not f.endswith(".go"): add(own, f)
    if not f.endswith(".go") or own is None or os.path.dirname(f) != rel[own]:
        parts = f.split("/"); found = own is not None
        for k in range(1, len(parts) + 1):
            for p in names("/".join(parts[:k]), k == len(parts)): add(p, f); found = True
        kind = os.path.splitext(f)[1]
        if len(parts) > 1 and kind:
            for p in names(os.path.dirname(f) + "/*" + kind, True): add(p, f); found = True
        if not found and not re.search(sys.argv[4], f): add(mod + "/internal/testing/archtest", f)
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
# Every importer of a package in prop is in prop too, also one that a rule above selected without its importers.
work = sorted(prop)
while work:
    p = work.pop()
    for r in sorted(rev.get(p, ())):
        if r not in prop: add(r, sel[p], True); work.append(r)
# A package that the change deleted is no longer in pk: it has no tests to run (the HEAVY list and the rules
# above can still name it), and its reverse dependencies at the head were selected through pk.
for p in sorted(p for p in sel if p in pk):
    print((p + "\t" + sel[p]) if why else p)
if gen: print("# generate")
if alpha: print("# alpha")
' "$why" "$tmp.files" "$tmp.pkgs" "$GATE_DOCS_PATHS"
