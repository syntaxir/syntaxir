package archtest

import (
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
)

// docs/documentation-style.md gives one exception to the rule against naming code on design pages:
// docs/design/proof-evidence.md names the test functions that check the proofs. TestProofEvidenceNames
// checks that each name it writes is declared by a tracked test file, so that a renamed or removed
// test fails the code gate.

// proofEvidencePage is the one design page that may name test functions.
const proofEvidencePage = "docs/design/proof-evidence.md"

var (
	proofEvidenceName = regexp.MustCompile("`(Test[A-Za-z0-9_]*)`")
	// testDeclaration matches a top-level declaration of a test function at the start of a line, so
	// that a commented or indented mention does not count.
	testDeclaration = regexp.MustCompile(`(?m)^func (Test[A-Za-z0-9_]*)\(`)
)

// TestProofEvidenceNames checks that every test function that the evidence page names is declared as
// func NAME( in a tracked Go file of the module.
func TestProofEvidenceNames(t *testing.T) {
	page, err := os.ReadFile(filepath.Join(moduleRoot, proofEvidencePage))
	if err != nil {
		t.Fatal(err)
	}
	names := proofEvidenceTestNames(string(page))
	if len(names) == 0 {
		t.Fatal("the evidence page names no test function")
	}
	for _, name := range missingTestNames(names, trackedTestDeclarations(t)) {
		t.Errorf("%s names the test %s, which no tracked file declares as func %s(", proofEvidencePage, name, name)
	}
}

// TestProofEvidenceNamesCatchesMissing is the negative control of TestProofEvidenceNames. It runs the
// functions of the check on a source with a commented declaration, an indented one and a real one, and
// on a page that names a missing test: the commented and the missing names are reported, the real one is not.
func TestProofEvidenceNamesCatchesMissing(t *testing.T) {
	src := "package x\n\n// func TestCommented(t *testing.T) {}\nfunc TestReal(t *testing.T) {}\n\tfunc TestIndented(t *testing.T) {}\n"
	files := map[string]string{"x/x_test.go": src}
	declared := declaredIn([]string{"x/x_test.go"}, func(f string) ([]byte, error) { return []byte(files[f]), nil })
	if !slices.Equal(testDeclarationsIn(src), []string{"TestReal"}) || len(declared) != 1 || !declared["TestReal"] {
		t.Fatalf("the declarations are %q and %v, want TestReal only", testDeclarationsIn(src), declared)
	}
	names := proofEvidenceTestNames("| (P1) | `TestReal`, `TestCommented`, `TestIndented` and `TestReal` again | `not a name` |")
	if !slices.Equal(names, []string{"TestCommented", "TestIndented", "TestReal"}) {
		t.Fatalf("the names of the page are %q", names)
	}
	missing := missingTestNames(names, declared)
	if !slices.Equal(missing, []string{"TestCommented", "TestIndented"}) {
		t.Errorf("the missing names are %q, want TestCommented and TestIndented", missing)
	}
}

// proofEvidenceTestNames returns the distinct test function names that the page writes in code spans, sorted.
func proofEvidenceTestNames(page string) []string {
	seen := map[string]bool{}
	var names []string
	for _, m := range proofEvidenceName.FindAllStringSubmatch(page, -1) {
		if !seen[m[1]] {
			seen[m[1]] = true
			names = append(names, m[1])
		}
	}
	slices.Sort(names)
	return names
}

// missingTestNames returns the names that are not declared, in the order of names.
func missingTestNames(names []string, declared map[string]bool) []string {
	var missing []string
	for _, n := range names {
		if !declared[n] {
			missing = append(missing, n)
		}
	}
	return missing
}

// testDeclarationsIn returns the names of the test functions that a Go source declares at the start of a line.
func testDeclarationsIn(src string) []string {
	var names []string
	for _, m := range testDeclaration.FindAllStringSubmatch(src, -1) {
		names = append(names, m[1])
	}
	return names
}

// trackedTestDeclarations returns the test functions declared by the Go files that git tracks in the module.
func trackedTestDeclarations(t *testing.T) map[string]bool {
	t.Helper()
	cmd := exec.Command("git", "ls-files", "-z", "--", "*.go")
	cmd.Dir = moduleRoot
	out, err := cmd.Output()
	if err != nil {
		t.Fatal(err)
	}
	var files []string
	for _, f := range strings.Split(string(out), "\x00") {
		if f != "" {
			files = append(files, f)
		}
	}
	read := func(f string) ([]byte, error) { return os.ReadFile(filepath.Join(moduleRoot, f)) }
	declared := declaredIn(files, read)
	if len(declared) == 0 {
		t.Fatal("the tracked files declare no test function")
	}
	return declared
}

// declaredIn returns the test functions that the Go files, read by read, declare.
func declaredIn(files []string, read func(string) ([]byte, error)) map[string]bool {
	declared := map[string]bool{}
	for _, f := range files {
		src, err := read(f)
		if err != nil {
			panic(err)
		}
		for _, n := range testDeclarationsIn(string(src)) {
			declared[n] = true
		}
	}
	return declared
}
