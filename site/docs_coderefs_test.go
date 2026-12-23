package main

import (
	"bufio"
	"fmt"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"testing"
)

// The specification is the source and the code depends on it, so pages that readers
// rely on never refer to code, and internal documents refer to it only at the level of
// packages. TestDocumentCodeReferences enforces the rule of the "Code References"
// section of docs/documentation-style.md. Violations that exist today are listed in
// testdata/coderefs_allowlist.tsv; the list only shrinks.

// Categories of a reference to code.
const (
	refCodeLink  = "codelink"  // a link to code
	refGoFile    = "gofile"    // the name or path of a Go file of the repository
	refInternal  = "internal"  // a path under internal/
	refLine      = "lineref"   // a line number of a file or "line N of" a file
	refUnexport  = "unexport"  // an identifier that only the code declares
	refQualified = "qualified" // an exported name qualified by an internal package
)

// codeRef is one reference to code found in a document.
type codeRef struct {
	file, kind, token string
	line              int
}

func (r codeRef) key() string { return r.file + "\t" + r.kind + "\t" + r.token }

// repoCode describes the code of the repository, which a document must not refer to.
type repoCode struct {
	root        string
	goFiles     map[string]bool // repository paths of the Go files
	goBases     map[string]bool // base names of the Go files
	goDirs      map[string]bool // directories that directly hold a Go file
	codeDirs    map[string]bool // goDirs and their ancestors
	declared    map[string]bool // every declared function, type, variable and constant name
	unexported  map[string]bool // declared identifiers that start in lower case and have an upper-case letter
	internalPkg map[string]bool // names of internal packages
	// publicExports holds, by package name, the exported top-level names of the public packages;
	// a qualified name that a public package of that name exports refers to the public package.
	publicExports map[string]map[string]bool
	// internalExports holds, by package name, the exported names that the internal packages
	// declare. A qualified name is a reference to code only when an internal package of that
	// name declares it: testing.F names the standard library, which no package of the repository
	// declares, so it is not a reference to code of this repository.
	internalExports map[string]map[string]bool
	// execOps holds the names of the operations of Exec IR, such as action.dropKids: the
	// specification and the design define them, so a page may name them, though a part of the
	// name may match a Go identifier.
	execOps map[string]bool
	// lspNames holds the protocol names of the language server: the JSON keys of its struct
	// types, the method names it dispatches (textDocument/codeAction and the like) and the
	// segments of those method names. A span of exactly such a name, or a dotted capability path
	// whose every part is one, names the protocol and not code. Other string literals, such as
	// messages, are not protocol names.
	lspNames map[string]bool
}

var (
	declFuncRe      = regexp.MustCompile(`^func (?:\([^)]*\) )?([a-z_]\w*)\s*[\[(]`)
	declTypeRe      = regexp.MustCompile(`^\s*type ([a-z_]\w*)\b`)
	declVarRe       = regexp.MustCompile(`^\s*(?:var|const) ([a-z_]\w*)\b`)
	goFileRe        = regexp.MustCompile(`[\w./-]*\w\.go\b`)
	goLineRe        = regexp.MustCompile(`([\w./-]*\w\.go):\d+`)
	lineOfRe        = regexp.MustCompile("(?i)\\blines? \\d+(?:\\s*(?:-|to|and)\\s*\\d+)? (?:of|in) `?([\\w./-]+\\.go|internal/[\\w./-]+)`?")
	internalRe      = regexp.MustCompile(`\binternal/[\w./-]*[\w-]`)
	nameLineRe      = regexp.MustCompile("`([a-z]\\w*)` (\\d{2,})\\b")
	jsonKeyRe       = regexp.MustCompile(`json:"([A-Za-z]\w*)`)
	protocolChainRe = regexp.MustCompile(`\b[A-Za-z_]\w*(?:\.[A-Za-z_]\w*)+\b`)
	lspMethodRe     = regexp.MustCompile(`"((?:textDocument|workspace|window|codeAction|completionItem)/[A-Za-z/]+|\$/[A-Za-z/]+)"`)
	spanRe          = regexp.MustCompile("`([^`\\n]+)`")
	identPartRe     = regexp.MustCompile(`[A-Za-z_]\w*`)
	qualifiedRe     = regexp.MustCompile(`\b([a-z]\w*)\.([A-Z]\w*)`)
	// exportRe matches a top-level exported declaration or method, and exportSpecRe a spec
	// in a parenthesized const, var or type block. Documents name a method of a public
	// package's type as package.Method.
	exportRe     = regexp.MustCompile(`^(?:func (?:\([^)]*\) )?|type |var |const )([A-Z]\w*)\b`)
	exportSpecRe = regexp.MustCompile(`^\t([A-Z]\w*)\b`)
	packageRe    = regexp.MustCompile(`^package (\w+)`)
	// execOpDeclRe matches the declaration of an Exec IR operation's name, as a field of the
	// operation or as a constant, and dottedRe a dotted name written in a document.
	execOpDeclRe = regexp.MustCompile(`(?:\bName:\s*|\bOp\w*\s*=\s*)"([a-z]\w*\.[a-z]\w*)"`)
	dottedRe     = regexp.MustCompile(`\b[a-z]\w*\.[a-z]\w*\b`)
	// publicNames are public names that coincide with identifiers of the code: a field of the
	// Playground messages, a table of generated parsers and the typed entry point of a generated
	// TypeScript parser, which the settings probe of the benchmarks also declares in Go.
	publicNames = map[string]bool{"maxDepth": true, "recRules": true, "parseValue": true}
	// readerFileNames are files that readers create in their own projects.
	readerFileNames = map[string]bool{"main.go": true, "main_test.go": true, "go.mod": true, "go.sum": true, "tools.go": true, "generate.go": true,
		// the files that sxir gen writes
		"api.go": true, "parser.go": true, "types.go": true}
)

func loadRepoCode(t *testing.T, root string) *repoCode {
	t.Helper()
	c := &repoCode{root: root, goFiles: map[string]bool{}, goBases: map[string]bool{}, goDirs: map[string]bool{},
		codeDirs: map[string]bool{}, declared: map[string]bool{}, unexported: map[string]bool{}, internalPkg: map[string]bool{},
		publicExports: map[string]map[string]bool{}, internalExports: map[string]map[string]bool{}, execOps: map[string]bool{}, lspNames: map[string]bool{}}
	err := filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, _ := filepath.Rel(root, p)
		rel = filepath.ToSlash(rel)
		if d.IsDir() {
			switch d.Name() {
			case ".git", "node_modules", ".scratch", "dist", "wt", ".claude":
				return filepath.SkipDir
			}
			return nil
		}
		if filepath.Ext(p) != ".go" {
			return nil
		}
		c.goFiles[rel] = true
		c.goBases[path.Base(rel)] = true
		for dir := path.Dir(rel); ; dir = path.Dir(dir) {
			if dir != "." {
				c.codeDirs[dir] = true
			}
			if dir == "." || dir == "/" {
				break
			}
		}
		c.goDirs[path.Dir(rel)] = true
		if strings.Contains(rel, "testdata/") {
			return nil
		}
		// Packages are known by the name of their package clause, which documents qualify names
		// with; it need not be the name of the directory (pkg/runtime/value/impl is package valueimpl).
		internal := under(rel, "internal") && !under(rel, "internal/bench") // generated parsers and inputs under internal/bench stand for the files of a reader's project
		public := !under(rel, "internal") && !strings.HasSuffix(rel, "_test.go")
		var exports map[string]bool
		f, err := os.Open(p)
		if err != nil {
			return err
		}
		defer f.Close()
		sc := bufio.NewScanner(f)
		sc.Buffer(make([]byte, 1<<20), 1<<24)
		inBlock := false
		execIR := under(rel, "internal/ir/code")
		lspPkg := under(rel, "internal/lsp") && !strings.HasSuffix(rel, "_test.go")
		for sc.Scan() {
			if execIR {
				for _, m := range execOpDeclRe.FindAllStringSubmatch(sc.Text(), -1) {
					c.execOps[m[1]] = true
				}
			}
			if lspPkg {
				for _, m := range jsonKeyRe.FindAllStringSubmatch(sc.Text(), -1) {
					c.lspNames[m[1]] = true
				}
				for _, m := range lspMethodRe.FindAllStringSubmatch(sc.Text(), -1) {
					c.lspNames[m[1]] = true
					for _, seg := range strings.Split(m[1], "/") {
						c.lspNames[seg] = true
					}
				}
			}
			if m := packageRe.FindStringSubmatch(sc.Text()); m != nil && (internal || public) && exports == nil {
				name := strings.TrimSuffix(m[1], "_test")
				if internal {
					c.internalPkg[name] = true
					if c.internalExports[name] == nil {
						c.internalExports[name] = map[string]bool{}
					}
					exports = c.internalExports[name]
				}
				if public {
					if c.publicExports[name] == nil {
						c.publicExports[name] = map[string]bool{}
					}
					exports = c.publicExports[name]
				}
				internal = false
				continue
			}
			if line := sc.Text(); exports != nil {
				switch {
				case line == "const (" || line == "var (" || line == "type (":
					inBlock = true
				case line == ")":
					inBlock = false
				case exportRe.MatchString(line):
					exports[exportRe.FindStringSubmatch(line)[1]] = true
				case inBlock && exportSpecRe.MatchString(line):
					exports[exportSpecRe.FindStringSubmatch(line)[1]] = true
				}
			}
			for _, r := range []*regexp.Regexp{declFuncRe, declTypeRe, declVarRe} {
				if m := r.FindStringSubmatch(sc.Text()); m != nil {
					c.declared[m[1]] = true
				}
				if m := r.FindStringSubmatch(sc.Text()); m != nil && strings.ContainsAny(m[1], "ABCDEFGHIJKLMNOPQRSTUVWXYZ") {
					c.unexported[m[1]] = true
				}
			}
		}
		return sc.Err()
	})
	if err != nil {
		t.Fatal(err)
	}
	// "value" and "types" are the usual names of variables and generated packages.
	delete(c.internalPkg, "value")
	delete(c.internalPkg, "types")
	return c
}

// repoGoFile reports whether name, a path or a base name written in a document, names a
// Go file of the repository. A base name that readers create themselves does not.
func (c *repoCode) repoGoFile(name string, readerFiles map[string]bool) bool {
	for strings.HasPrefix(name, "./") || strings.HasPrefix(name, "../") {
		name = strings.TrimPrefix(strings.TrimPrefix(name, "./"), "../")
	}
	if strings.Contains(name, "/") {
		if c.goFiles[name] {
			return true
		}
		for f := range c.goFiles {
			if !readerFileNames[path.Base(name)] && strings.HasSuffix(f, "/"+name) {
				return true
			}
		}
		return false
	}
	return c.goBases[name] && !readerFileNames[name] && !readerFiles[name]
}

// underPackage reports whether a directory above the repository path rel, up to and including
// internal, holds a Go package. A directory with no Go package under no package is a target path.
func (c *repoCode) underPackage(rel string) bool {
	for dir := path.Dir(rel); dir != "." && dir != "/"; dir = path.Dir(dir) {
		if c.goDirs[dir] {
			return true
		}
	}
	return false
}

// exists reports whether the repository holds a Go file or a directory of Go files at rel.
func (c *repoCode) exists(rel string) bool { return c.goFiles[rel] || c.codeDirs[rel] }

// isCodeTarget reports whether the repository path rp is code: a source file or a
// directory that holds Go files. The programs of examples/ are written for readers.
func (c *repoCode) isCodeTarget(rp string) (code, file bool) {
	if under(rp, "examples") {
		return false, false // programs written for readers
	}
	switch path.Ext(rp) {
	case ".go", ".ts", ".js", ".mjs", ".sh":
		return true, true
	}
	return c.codeDirs[rp], false
}

// fenceMask separates the lines of a document into prose and the lines of fenced
// blocks. fenced[i] is the language of the block that holds line i, or "-" for none.
func fenceMask(lines []string) (fenced []string) {
	fenced = make([]string, len(lines))
	for i := range fenced {
		fenced[i] = "-"
	}
	var fence, lang string
	for i, text := range lines {
		if fence != "" {
			trimmed := strings.TrimSpace(text)
			if strings.TrimLeft(trimmed, fence[:1]) == "" && len(trimmed) >= len(fence) {
				fence = ""
				continue
			}
			fenced[i] = lang
			continue
		}
		if m := fenceOpenRe.FindStringSubmatch(text); m != nil {
			fence = m[1]
			lang = strings.TrimSpace(strings.TrimLeft(strings.TrimSpace(text), fence[:1]))
			if lang == "" {
				lang = "text"
			}
			fenced[i] = "fence"
		}
	}
	return fenced
}

// readerFileNamesOf returns the Go files that a document has the reader create: a
// block that starts with "// name.go", or "cat > name.go".
func readerFileNamesOf(lines []string, fenced []string) map[string]bool {
	files := map[string]bool{}
	nameRe := regexp.MustCompile(`^(?://\s*|cat\s*>\s*)([\w./-]+\.go)\b`)
	for i, text := range lines {
		if fenced[i] == "-" || fenced[i] == "fence" {
			continue
		}
		if m := nameRe.FindStringSubmatch(strings.TrimSpace(text)); m != nil {
			files[path.Base(m[1])] = true
		}
	}
	return files
}

// codeRefsIn returns the references to code in one document. internal selects the
// rules of internal documents, which may refer to packages.
func (c *repoCode) codeRefsIn(rel string, data []byte, internal bool) []codeRef {
	lines := strings.Split(string(data), "\n")
	fenced := fenceMask(lines)
	readerFiles := readerFileNamesOf(lines, fenced)
	// Identifiers that the examples of the page define belong to the reader.
	fencedIdents := map[string]bool{}
	for i, text := range lines {
		if fenced[i] != "-" && fenced[i] != "fence" {
			for _, id := range identPartRe.FindAllString(text, -1) {
				fencedIdents[id] = true
			}
		}
	}
	masked := maskCode(lines)
	var refs []codeRef
	add := func(i int, kind, token string) {
		refs = append(refs, codeRef{rel, kind, token, i + 1})
	}
	// Links, in prose.
	doc := strings.Join(masked, "\n")
	for _, d := range documentDestinations(doc) {
		rp, ok := linkTarget(rel, d.dest)
		if !ok {
			continue
		}
		code, file := c.isCodeTarget(rp)
		// TestDocumentLinkDirections checks the links of specification, guide, cookbook and
		// tutorial pages.
		if referenceKind(rel) == "reader" && rel != "README.md" {
			continue
		}
		if code && (file || !internal) {
			add(strings.Count(doc[:d.off], "\n"), refCodeLink, rp)
		}
	}
	for i, text := range lines {
		lang := fenced[i]
		if lang == "fence" {
			continue
		}
		if lang != "-" && lang != "bash" && lang != "text" {
			continue // the files and programs that readers write
		}
		for _, m := range goLineRe.FindAllStringSubmatch(text, -1) {
			if c.repoGoFile(m[1], readerFiles) {
				add(i, refLine, m[0])
			}
		}
		for _, m := range lineOfRe.FindAllStringSubmatch(text, -1) {
			if strings.HasSuffix(m[1], ".go") && !c.repoGoFile(m[1], readerFiles) {
				continue
			}
			add(i, refLine, m[0])
		}
		for _, m := range nameLineRe.FindAllStringSubmatch(text, -1) {
			if c.declared[m[1]] {
				add(i, refLine, m[0])
			}
		}
		for _, m := range goFileRe.FindAllString(text, -1) {
			for strings.HasPrefix(m, "./") || strings.HasPrefix(m, "../") {
				m = strings.TrimPrefix(strings.TrimPrefix(m, "./"), "../")
			}
			if lang != "-" && !strings.Contains(m, "/") {
				continue // a file list of a reader's project
			}
			if c.repoGoFile(m, readerFiles) {
				add(i, refGoFile, m)
			}
		}
		for _, m := range internalRe.FindAllString(text, -1) {
			m = strings.TrimRight(m, "./-")
			if strings.HasSuffix(m, ".go") || !c.exists(m) {
				continue // reported as a Go file, or a path that does not exist
			}
			if internal && (c.goDirs[m] || !c.underPackage(m)) {
				// An internal document may name a package. A directory with no Go package that
				// lies under no package is a target path, the same case as a missing path. A
				// directory below a package is code of that package, and is reported.
				continue
			}
			add(i, refInternal, m)
		}
		if lang != "-" {
			continue
		}
		for _, m := range spanRe.FindAllStringSubmatch(text, -1) {
			if len(strings.Fields(m[1])) >= 3 {
				continue // a quoted message
			}
			if c.lspNames[m[1]] {
				continue // a protocol name of the language server
			}
			seen := map[string]bool{}
			// A protocol name of the language server, or a dotted chain made only of them, is not code.
			span := protocolChainRe.ReplaceAllStringFunc(m[1], func(d string) string {
				if c.protocolPath(d) {
					return strings.Repeat(" ", len(d))
				}
				return d
			})
			// An Exec IR operation's name is not code, whatever its parts match.
			span = dottedRe.ReplaceAllStringFunc(span, func(d string) string {
				if c.execOps[d] {
					return strings.Repeat(" ", len(d))
				}
				return d
			})
			for _, id := range identPartRe.FindAllString(span, -1) {
				if c.unexported[id] && !seen[id] && !fencedIdents[id] && !publicNames[id] {
					seen[id] = true
					add(i, refUnexport, id)
				}
			}
			for _, loc := range qualifiedRe.FindAllStringSubmatchIndex(span, -1) {
				// A qualifier written after a slash is an import path, such as go/parser.ParseFile: the
				// standard library or a dependency names its package, not a package of this repository.
				if loc[0] > 0 && span[loc[0]-1] == '/' {
					continue
				}
				pkg, sym, name := span[loc[2]:loc[3]], span[loc[4]:loc[5]], span[loc[0]:loc[1]]
				if c.internalPkg[pkg] && c.internalExports[pkg][sym] && !c.publicExports[pkg][sym] && !seen[name] {
					seen[name] = true
					add(i, refQualified, name)
				}
			}
		}
	}
	return refs
}

// referenceKind classifies a Markdown file for the code references rule: "reader" for
// the pages that readers and implementers rely on, "internal" for the documents that
// describe the implementation, and "" for the rest.
func referenceKind(rel string) string {
	switch {
	case under(rel, "spec"), under(rel, "docs/tutorial"), under(rel, "docs/guide"), under(rel, "docs/cookbook"), rel == "README.md":
		return "reader"
	case under(rel, "docs/design"), under(rel, "docs/optimizations"), rel == "docs/performance.md", rel == "docs/benchmarks.md", under(rel, "bench"):
		return "internal"
	}
	return ""
}

// allCodeRefs returns the references to code of every checked document.
func allCodeRefs(t *testing.T, repo string) []codeRef {
	t.Helper()
	c := loadRepoCode(t, repo)
	var refs []codeRef
	err := filepath.WalkDir(repo, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			switch d.Name() {
			case ".git", "node_modules", ".scratch", "dist", "wt", ".claude":
				return filepath.SkipDir
			}
			return nil
		}
		rel, _ := filepath.Rel(repo, p)
		rel = filepath.ToSlash(rel)
		kind := referenceKind(rel)
		if filepath.Ext(p) != ".md" || kind == "" {
			return nil
		}
		data, err := os.ReadFile(p)
		if err != nil {
			return err
		}
		refs = append(refs, c.codeRefsIn(rel, data, kind == "internal")...)
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	return refs
}

const coderefsAllowlist = "testdata/coderefs_allowlist.tsv"

// readAllowlist reads the allowlist: file, category, token and the number of references.
func readAllowlist(t *testing.T) map[string]int {
	t.Helper()
	data, err := os.ReadFile(coderefsAllowlist)
	if err != nil {
		t.Fatal(err)
	}
	list := map[string]int{}
	for n, line := range strings.Split(string(data), "\n") {
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		f := strings.Split(line, "\t")
		if len(f) != 4 {
			t.Fatalf("%s:%d: want file, category, token and count", coderefsAllowlist, n+1)
		}
		count, err := strconv.Atoi(f[3])
		if err != nil || count <= 0 {
			t.Fatalf("%s:%d: bad count %q", coderefsAllowlist, n+1, f[3])
		}
		list[strings.Join(f[:3], "\t")] = count
	}
	return list
}

// coderefProblems compares the references with the allowlist: a reference beyond the
// listed count is new, and a listed count that is not reached is a stale entry.
func coderefProblems(refs []codeRef, list map[string]int) []string {
	got := map[string][]codeRef{}
	for _, r := range refs {
		got[r.key()] = append(got[r.key()], r)
	}
	var problems []string
	for k, rs := range got {
		if len(rs) > list[k] {
			for _, r := range rs[list[k]:] {
				problems = append(problems, fmt.Sprintf("%s:%d: %s reference to code %q; see Code References in docs/documentation-style.md", r.file, r.line, r.kind, r.token))
			}
		}
	}
	for k, n := range list {
		if len(got[k]) < n {
			problems = append(problems, fmt.Sprintf("allowlist entry %q lists %d, but %d remain; lower or remove it in %s", strings.ReplaceAll(k, "\t", " "), n, len(got[k]), coderefsAllowlist))
		}
	}
	sort.Strings(problems)
	return problems
}

// TestDocumentCodeReferences enforces the Code References rule of the documentation
// style.
func TestDocumentCodeReferences(t *testing.T) {
	refs := allCodeRefs(t, "..")
	if dump := os.Getenv("SXIR_CODEREFS_DUMP"); dump != "" {
		counts := map[string]int{}
		for _, r := range refs {
			counts[r.key()]++
		}
		var keys []string
		for k := range counts {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		var b strings.Builder
		b.WriteString("# Violations of the Code References rule that are still to be fixed. The list only shrinks.\n# file, category, token, count\n")
		for _, k := range keys {
			fmt.Fprintf(&b, "%s\t%d\n", k, counts[k])
		}
		if err := os.WriteFile(dump, []byte(b.String()), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	for _, p := range coderefProblems(refs, readAllowlist(t)) {
		t.Error(p)
	}
}

func TestCodeReferencesScanner(t *testing.T) {
	c := &repoCode{
		goFiles:     map[string]bool{"internal/runtime/state/scan.go": true, "cmd/sxir/main.go": true},
		goBases:     map[string]bool{"scan.go": true, "main.go": true},
		goDirs:      map[string]bool{"internal/runtime/state": true},
		codeDirs:    map[string]bool{"internal": true, "internal/runtime/engine": true, "internal/runtime/state": true, "internal/runtime/state/sub": true, "cmd": true, "cmd/sxir": true},
		declared:    map[string]bool{"scanSpan": true, "seq": true},
		unexported:  map[string]bool{"scanSpan": true},
		internalPkg: map[string]bool{"core": true},
		// a public package core, whose exports a qualified core name may refer to
		publicExports: map[string]map[string]bool{"core": {"Node": true}},
		// the internal package core declares ScanHotSpan, which a qualified core name refers to
		internalExports: map[string]map[string]bool{"core": {"ScanHotSpan": true}},
	}
	doc := "See [scan](internal/runtime/state/scan.go) and `scanSpan` and `core.ScanHotSpan`, beside `core.Node`.\n" +
		"The file scan.go:42 and line 7 of internal/runtime/state/scan.go, in internal/runtime/state and internal/runtime/state/sub.\n" +
		"A rule (`seq` 303) and a count `seq` 3.\n" +
		"Run it as `go run main.go` and read main.go:3: error.\n" +
		"```text\nmain.go:12:3: syntax error\n```\n" +
		"```go\n// main.go\npackage main\n```\n" +
		"The `sxir.Parse` function takes `text`.\n"
	var got []string
	for _, r := range c.codeRefsIn("README.md", []byte(doc), false) {
		got = append(got, r.kind+" "+r.token)
	}
	want := []string{"codelink internal/runtime/state/scan.go", "unexport scanSpan", "qualified core.ScanHotSpan",
		"lineref scan.go:42", "lineref line 7 of internal/runtime/state/scan.go", "gofile scan.go", "lineref `seq` 303", "gofile internal/runtime/state/scan.go", "gofile internal/runtime/state/scan.go",
		"internal internal/runtime/state", "internal internal/runtime/state/sub"}
	sort.Strings(got)
	sort.Strings(want)
	if strings.Join(got, "|") != strings.Join(want, "|") {
		t.Errorf("reader page:\n got %q\nwant %q", got, want)
	}
	got = nil
	for _, r := range c.codeRefsIn("docs/design/x.md", []byte(doc), true) {
		got = append(got, r.kind+" "+r.token)
	}
	for _, g := range got {
		if g == "internal internal/runtime/state" {
			t.Error("a package path is a violation in an internal document")
		}
	}
	if !strings.Contains(strings.Join(got, "|"), "internal internal/runtime/state/sub") {
		t.Error("a path below a package is not a violation in an internal document")
	}
}

// TestCodeReferencesTargetPaths checks that a directory without a Go package, under no package,
// is a target path, the same case as a path that does not exist: an internal document may name
// it, and a reader page may not name any path under internal/.
func TestCodeReferencesTargetPaths(t *testing.T) {
	c := &repoCode{
		goDirs:   map[string]bool{"internal/runtime/state": true},
		codeDirs: map[string]bool{"internal": true, "internal/runtime/engine": true, "internal/runtime/state": true, "internal/bench": true, "internal/bench/parsers": true},
	}
	doc := "The package `internal/runtime/state`, the directory `internal/bench` and the missing `internal/absent`.\n"
	kinds := func(file string, internal bool) []string {
		var got []string
		for _, r := range c.codeRefsIn(file, []byte(doc), internal) {
			if r.kind == refInternal {
				got = append(got, r.token)
			}
		}
		sort.Strings(got)
		return got
	}
	if got := kinds("docs/design/x.md", true); len(got) != 0 {
		t.Errorf("an internal document names no code directory as a violation: got %q", got)
	}
	want := []string{"internal/bench", "internal/runtime/state"}
	if got := kinds("README.md", false); strings.Join(got, "|") != strings.Join(want, "|") {
		t.Errorf("reader page:\n got %q\nwant %q", got, want)
	}
}

// TestCodeReferencesQualifiedNames checks that a qualified name is a reference to code only when an
// internal package of that name declares the name. The qualifier testing matches an internal package
// here, but the standard library's F is not declared by it, so testing.F is not reported.
func TestCodeReferencesQualifiedNames(t *testing.T) {
	c := &repoCode{
		internalPkg:     map[string]bool{"state": true, "testing": true, "parser": true},
		internalExports: map[string]map[string]bool{"state": {"Declared": true}, "testing": {"Helper": true}, "parser": {"ParseFile": true}},
	}
	// go/parser.ParseFile names the standard library's package by its import path, even though an
	// internal package named parser declares ParseFile.
	doc := "The `state.Declared` and `state.Missing` names, and `testing.F` and `testing.Helper`, and `go/parser.ParseFile`.\n"
	var got []string
	for _, r := range c.codeRefsIn("README.md", []byte(doc), false) {
		if r.kind == refQualified {
			got = append(got, r.token)
		}
	}
	want := []string{"state.Declared", "testing.Helper"}
	sort.Strings(got)
	sort.Strings(want)
	if strings.Join(got, "|") != strings.Join(want, "|") {
		t.Errorf("qualified names:\n got %q\nwant %q", got, want)
	}
}

// protocolPath reports whether every part of a dotted name is a protocol name of the language
// server, such as the capability path textDocument.codeAction.dataSupport.
func (c *repoCode) protocolPath(d string) bool {
	parts := strings.Split(d, ".")
	for _, part := range parts {
		if !c.lspNames[part] {
			return false
		}
	}
	return len(parts) > 1
}

// TestCodeReferencesExecOps checks that a page may name an operation of Exec IR, whose parts may
// match Go identifiers, and that the parts alone and a qualified Go name stay references to code.
func TestCodeReferencesExecOps(t *testing.T) {
	c := &repoCode{
		declared:    map[string]bool{"dropCreated": true},
		unexported:  map[string]bool{"dropCreated": true},
		internalPkg: map[string]bool{"state": true},
		execOps:     map[string]bool{"action.dropCreated": true},
	}
	doc := "The drop `action.dropCreated`, applied as `action.dropCreated(mark)`, is not code.\n" +
		"The function `dropCreated` is, and so is `state.dropCreated` and `other.dropCreated`.\n"
	var got []string
	for _, r := range c.codeRefsIn("docs/design/x.md", []byte(doc), true) {
		got = append(got, fmt.Sprintf("%d %s %s", r.line, r.kind, r.token))
	}
	want := []string{"2 unexport dropCreated", "2 unexport dropCreated", "2 unexport dropCreated"}
	if strings.Join(got, "|") != strings.Join(want, "|") {
		t.Errorf("references:\n got %q\nwant %q", got, want)
	}
	repo := loadRepoCode(t, "..")
	for _, op := range []string{"action.dropCreated", "action.dropKids", "action.elemsAbove", "memo.lookup", "budget.charge"} {
		if !repo.execOps[op] {
			t.Errorf("the operations of Exec IR lack %s", op)
		}
	}
	if !repo.unexported["dropCreated"] {
		t.Error("the unexported Go function dropCreated is not code")
	}
}

// TestCodeReferencesLSPNames checks which names the language server's package contributes as
// protocol names: its JSON keys and its method names, not its messages, not the keys of other
// packages or of its tests, and not a method-like literal without a protocol namespace.
func TestCodeReferencesLSPNames(t *testing.T) {
	root := t.TempDir()
	write := func(rel, src string) {
		p := filepath.Join(root, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(src), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write("internal/lsp/fixture/fixture.go", "package fixture\n\n"+
		"type params struct {\n\tCodeAction string `json:\"codeAction\"`\n}\n\n"+
		"var methods = map[string]func(){\n\t\"textDocument/semanticTokens/full\": nil,\n\t\"textDocument/prepareRename\": nil,\n\t\"x/y\": nil,\n}\n\n"+
		"func run() error { return errors.New(\"lintwords\") }\n")
	write("internal/lsp/fixture/fixture_test.go", "package fixture\n\n"+
		"type onlyInTests struct {\n\tKey string `json:\"testonlykey\"`\n}\n\n"+
		"var m = \"textDocument/testonlymethod\"\n")
	write("internal/other/other.go", "package other\n\n"+
		"type outside struct {\n\tKey string `json:\"outsidekey\"`\n}\n\n"+
		"var m = \"textDocument/outsidemethod\"\n")
	c := loadRepoCode(t, root)
	for _, name := range []string{"codeAction", "textDocument", "semanticTokens", "full", "prepareRename"} {
		if !c.lspNames[name] {
			t.Errorf("the protocol name %s is not collected", name)
		}
	}
	for _, name := range []string{"lintwords", "params", "testonlykey", "testonlymethod", "outsidekey", "outsidemethod", "x/y", "x", "y"} {
		if c.lspNames[name] {
			t.Errorf("%s is collected as a protocol name, but it is not a JSON key or method name of the language server", name)
		}
	}
	c.unexported = map[string]bool{"lintwords": true, "prepareRename": true, "outsidekey": true}
	doc := "The message `lintwords` is printed; the Go function `lintwords` is code.\n" +
		"The mixed chain `server.prepareRename` names a Go method part, so it is code.\n" +
		"The key `outsidekey` is declared outside the language server.\n"
	var got []string
	for _, r := range c.codeRefsIn("docs/design/x.md", []byte(doc), true) {
		got = append(got, fmt.Sprintf("%d %s %s", r.line, r.kind, r.token))
	}
	want := "1 unexport lintwords|1 unexport lintwords|2 unexport prepareRename|3 unexport outsidekey"
	if strings.Join(got, "|") != want {
		t.Errorf("references:\n got %q\nwant %q", got, want)
	}
}

// TestCodeReferencesRepoLSPNames checks the protocol names that the repository's language server
// declares, which the records keep verbatim.
func TestCodeReferencesRepoLSPNames(t *testing.T) {
	repo := loadRepoCode(t, "..")
	for _, name := range []string{"codeAction", "documentChanges", "prepareRename", "semanticTokens", "lintDiagnostics"} {
		if !repo.lspNames[name] {
			t.Errorf("the protocol names of the language server lack %s", name)
		}
	}
}
