package archtest

import (
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
)

// docs/documentation-style.md gives one exception to the rule against naming code on design pages:
// docs/design/proof-evidence.md names the test functions that check the proofs. TestProofEvidenceNames
// checks each name that it writes against the tracked test files, so that a renamed or removed test
// fails the docs gate, which runs this test by name, and the code gate. It checks that the function is
// declared, not what it tests, and it evaluates no build tags: a function that only a tagged build has
// counts as declared.

// proofEvidencePage is the one design page that may name test functions.
const proofEvidencePage = "docs/design/proof-evidence.md"

// proofEvidenceName matches a test function in a code span, with the package before it where the page
// gives one: `TestX`, or `golang/print.TestX` with the last elements of the package's directory.
var proofEvidenceName = regexp.MustCompile("`(?:([A-Za-z0-9_/-]+)\\.)?(Test[A-Za-z0-9_]*)`")

// evidenceName is a test function that the page names, with the end of its package's directory or "".
type evidenceName struct{ pkg, name string }

func (n evidenceName) String() string {
	if n.pkg == "" {
		return n.name
	}
	return n.pkg + "." + n.name
}

// TestProofEvidenceNames checks that every test function that the evidence page names is declared in
// exactly one package: by a tracked _test.go file, in the package that the page gives if it gives one.
// A name that several packages declare needs its package, since removing one of them would go unseen.
func TestProofEvidenceNames(t *testing.T) {
	page, err := os.ReadFile(filepath.Join(moduleRoot, proofEvidencePage))
	if err != nil {
		t.Fatal(err)
	}
	names := evidenceNames(string(page))
	if len(names) == 0 {
		t.Fatal("the evidence page names no test function")
	}
	cmd := exec.Command("git", "ls-files", "-z", "--", "*_test.go")
	cmd.Dir = moduleRoot
	out, err := cmd.Output()
	if err != nil {
		t.Fatal(err)
	}
	files := strings.Split(strings.TrimSuffix(string(out), "\x00"), "\x00")
	read := func(f string) ([]byte, error) { return os.ReadFile(filepath.Join(moduleRoot, f)) }
	declared, err := declaringPackages(names, files, read)
	if err != nil {
		t.Fatal(err)
	}
	for _, p := range evidenceProblems(names, declared) {
		t.Errorf("%s: %s", proofEvidencePage, p)
	}
}

// TestProofEvidenceNamesCatchesMissing is the negative control of TestProofEvidenceNames. It runs the
// functions of the check on sources and a page that hold each case: a function that is only
// commented out, only text of a string, only a method or only in a file that is no test file is
// reported, and so are a name of two packages without its package and one with a wrong package.
func TestProofEvidenceNamesCatchesMissing(t *testing.T) {
	files := map[string]string{
		"a/print/a_test.go": "package x\n\n// func TestCommented(t *testing.T) {}\n\nconst src = `\nfunc TestInText(t *testing.T) {}\n`\n\n" +
			"func TestReal(t *testing.T) {}\nfunc TestTwice(t *testing.T) {}\nfunc (s) TestMethod(t *testing.T) {}\n",
		"b/print/b_test.go": "package x\n\nfunc TestTwice(t *testing.T) {}\n",
		"b/print/b.go":      "package x\n\nfunc TestNoTestFile() {}\n",
	}
	page := "| (P1) | `TestReal`, `TestCommented`, `TestInText`, `TestMethod`, `TestNoTestFile` and `TestReal` again | `not a name` |\n" +
		"| (P2) | `TestTwice`; `a/print.TestTwice`; `c/print.TestTwice`; `print.TestReal` |\n"
	names := evidenceNames(page)
	var paths []string
	for f := range files {
		paths = append(paths, f)
	}
	slices.Sort(paths)
	declared, err := declaringPackages(names, paths, func(f string) ([]byte, error) { return []byte(files[f]), nil })
	if err != nil {
		t.Fatal(err)
	}
	want := []string{
		"no test file declares TestCommented",
		"no test file declares TestInText",
		"no test file declares TestMethod",
		"no test file declares TestNoTestFile",
		"TestTwice is declared in a/print and b/print: write its package before the name",
		"no test file declares c/print.TestTwice",
	}
	if got := evidenceProblems(names, declared); !slices.Equal(got, want) {
		t.Errorf("the problems are\n%s\nwant\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
	if _, err := declaringPackages(names, []string{"d/d_test.go"}, func(string) ([]byte, error) { return []byte("func TestReal("), nil }); err == nil {
		t.Error("a test file that does not parse is accepted")
	}
}

// evidenceNames returns the distinct test functions that the page names in code spans, in its order.
func evidenceNames(page string) []evidenceName {
	var names []evidenceName
	for _, m := range proofEvidenceName.FindAllStringSubmatch(page, -1) {
		if n := (evidenceName{m[1], m[2]}); !slices.Contains(names, n) {
			names = append(names, n)
		}
	}
	return names
}

// declaringPackages returns, for each name, the directories of the packages whose _test.go files among
// files, read by read, declare it as a function.
func declaringPackages(names []evidenceName, files []string, read func(string) ([]byte, error)) (map[string][]string, error) {
	wanted := map[string]bool{}
	for _, n := range names {
		wanted[n.name] = true
	}
	declared := map[string][]string{}
	for _, f := range files {
		if !strings.HasSuffix(f, "_test.go") {
			continue
		}
		src, err := read(f)
		if err != nil {
			return nil, err
		}
		if !strings.Contains(string(src), "func Test") {
			continue
		}
		file, err := parser.ParseFile(token.NewFileSet(), f, src, parser.SkipObjectResolution)
		if err != nil {
			return nil, err
		}
		for _, d := range file.Decls {
			fn, ok := d.(*ast.FuncDecl)
			if !ok || fn.Recv != nil || !wanted[fn.Name.Name] {
				continue
			}
			if dir := path.Dir(f); !slices.Contains(declared[fn.Name.Name], dir) {
				declared[fn.Name.Name] = append(declared[fn.Name.Name], dir)
			}
		}
	}
	return declared, nil
}

// evidenceProblems returns what is wrong with each name, in the order of names: no package declares it,
// or several do.
func evidenceProblems(names []evidenceName, declared map[string][]string) []string {
	var problems []string
	for _, n := range names {
		var dirs []string
		for _, d := range declared[n.name] {
			if n.pkg == "" || d == n.pkg || strings.HasSuffix(d, "/"+n.pkg) {
				dirs = append(dirs, d)
			}
		}
		switch len(dirs) {
		case 0:
			problems = append(problems, fmt.Sprintf("no test file declares %s", n))
		case 1:
		default:
			problems = append(problems, fmt.Sprintf("%s is declared in %s: write its package before the name", n, strings.Join(dirs, " and ")))
		}
	}
	return problems
}
