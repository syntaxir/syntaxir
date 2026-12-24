#!/bin/sh
# Print the packages whose tests a change can affect.
#
#	hack/affected-tests.sh [base [head]]      packages, one import path per line (default base origin/main, head HEAD)
#	hack/affected-tests.sh -why [base [head]] each package with the changed file that selected it
#
# The set is the reverse closure, over imports, test imports and external test imports, of
#   - the packages that contain a changed file, or embed it;
#   - the packages whose Go files name the path of a changed non-Go file or one of its parent directories
#     (testdata/grammars, spec/language, docs, ...): tests read such files by path;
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
# catalog generator, internal/optcatalog, depends on, or of what it reads under docs/: a change that leaves all of it
# as it was cannot change what the generator writes. It reads
#   - of the records docs/optimizations/logs/NNN-*.md but the template 000: that they exist, their names, and the
#     title, list item and Status lines before the first "## " section;
#   - of the catalog, docs/optimizations/README.md, of docs/guide/code-generation.md and of the pages under
#     docs/optimizations/mechanisms/: that they exist, and the generated regions with their marker lines (it keeps
#     the rest as it is);
#   - of the pages docs/design/**/*.md: the former-mechanism markers and, on a page with one, its title.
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
base, head = sys.argv[4], sys.argv[5]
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
# What internal/optcatalog reads of a file under docs/ (see the header above), as a view of its content: equal views
# at both revisions mean that the change cannot reach the generator. Each view keeps at least the lines that the
# generator matches. None stands for an absent file, whose presence the generator sees.
def record_view(t):
    if t is None: return None
    out = []
    for l in t.split(b"\n"):
        if l.startswith(b"## "): break
        if l.startswith((b"# ", b"- **", b"**Status**")): out.append(l)
    return out
def region_view(t):
    if t is None: return None
    out = []; inside = False
    for l in t.split(b"\n"):
        o = l.rfind(b"<!-- generated:"); c = l.rfind(b"<!-- /generated:")
        if inside or o >= 0 or c >= 0: out.append(l)
        if o >= 0 or c >= 0: inside = o > c
    return out
def former_view(t):
    lines = [] if t is None else t.split(b"\n")
    if not any(b"former-mechanism" in l for l in lines): return []
    title = next((i for i, l in enumerate(lines) if re.match(rb"# .", l)), -1)
    return [l for i, l in enumerate(lines) if i == title or b"former-mechanism" in l]
def content(rev, f):
    entry = subprocess.run(["git", "ls-tree", rev, "--", f], check=True, capture_output=True).stdout.split()
    if not entry: return None
    return subprocess.run(["git", "cat-file", "blob", entry[2]], check=True, capture_output=True).stdout
def catalog_input_changed(f):
    if re.fullmatch(r"docs/optimizations/logs/(?!000-)\d{3}-[^/]+\.md", f): view = record_view
    elif f in ("docs/optimizations/README.md", "docs/guide/code-generation.md") or f.startswith("docs/optimizations/mechanisms/"): view = region_view
    elif f.startswith("docs/design/") and f.endswith(".md"): view = former_view
    else: return False
    return view(content(base, f)) != view(content(head, f))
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
    if own and not f.endswith(".go"): add(own, f)
    if not f.endswith(".go") or own is None:
        parts = f.split("/")
        for k in range(1, len(parts)):
            a = "/".join(parts[:k])
            if k == 1: continue
            for p, t in text.items():
                if a in t: add(p, f)
    if (own in gdeps and f.endswith((".go", ".s")) and not f.endswith("_test.go")) or any(p in gdeps for p in embed.get(f, ())):
        gen = True; alpha = True
    if (own in odeps and f.endswith(".go") and not f.endswith("_test.go")) or catalog_input_changed(f):
        gen = True
    if f.startswith("pkg/runtime/libgo/"):
        for c in COPIES: add(mod + "/" + c, f, True)
    if f.startswith(HEAVY_TRIG):
        for h in HEAVY: add(mod + ("/" + h if h else ""), f, True)
    if f.startswith(("pkg/compiler/", "pkg/runtime/", "bench/", "spec/language/", "internal/backend/", "internal/frontend/check/", "internal/runtime/engine/", "internal/frontend/parser/", "internal/ir/", "testdata/grammars/", "internal/bench/")):
        gen = True
    if f.startswith(("testdata/grammars/", "internal/backend/codegen/common/", "internal/frontend/check/", "internal/runtime/engine/", "internal/frontend/parser/", "pkg/compiler/", "pkg/runtime/", "internal/ir/")):
        alpha = True
work = list(prop); seen = {}
while work:
    p = work.pop()
    for r in rev.get(p, ()):
        if r not in sel: sel[r] = sel[p]; work.append(r)
# A package that the change deleted is no longer in pk: it has no tests to run (the HEAVY list and the rules
# above can still name it), and its reverse dependencies at the head were selected through pk.
for p in sorted(p for p in sel if p in pk):
    print((p + "\t" + sel[p]) if why else p)
if gen: print("# generate")
if alpha: print("# alpha")
' "$why" "$tmp.files" "$tmp.pkgs" "$base" "$head"
