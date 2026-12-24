package main

import (
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"testing"
)

// docs/documentation-style.md gives one exception to the rule against naming code on design pages:
// docs/design/proof-evidence.md names the test functions that check the proofs. TestProofEvidenceNames
// checks that each of them is declared, so that a renamed or removed test fails the docs gate.

// proofEvidencePage is the one design page that may name test functions.
const proofEvidencePage = "../docs/design/proof-evidence.md"

var (
	proofEvidenceName = regexp.MustCompile("`(Test[A-Za-z0-9_]*)`")
	testDeclaration   = regexp.MustCompile(`\bfunc (Test[A-Za-z0-9_]*)\(`)
)

// TestProofEvidenceNames checks that every test function that the evidence page names is declared
// in the repository as func NAME(.
func TestProofEvidenceNames(t *testing.T) {
	page, err := os.ReadFile(proofEvidencePage)
	if err != nil {
		t.Fatal(err)
	}
	names := proofEvidenceTestNames(string(page))
	if len(names) == 0 {
		t.Fatal("the evidence page names no test function")
	}
	for _, name := range missingTestNames(names, declaredTests(t, "..")) {
		t.Errorf("%s names the test %s, which no file declares as func %s(", proofEvidencePage, name, name)
	}
}

// TestProofEvidenceNamesCatchesMissing is the negative control of TestProofEvidenceNames: a name that
// no declaration names is reported, and a declared one is not.
func TestProofEvidenceNamesCatchesMissing(t *testing.T) {
	names := proofEvidenceTestNames("| (P1) | `TestPresent`, `TestGone` and `TestPresent` again | `not a name` |")
	if strings.Join(names, " ") != "TestGone TestPresent" {
		t.Fatalf("the names of the page are %q", names)
	}
	missing := missingTestNames(names, map[string]bool{"TestPresent": true})
	if strings.Join(missing, " ") != "TestGone" {
		t.Errorf("the missing names are %q, want TestGone", missing)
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
	sort.Strings(names)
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

// declaredTests returns the names of the test functions declared in the Go files under repo.
func declaredTests(t *testing.T, repo string) map[string]bool {
	t.Helper()
	declared := map[string]bool{}
	err := filepath.WalkDir(repo, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			if d.Name() == ".git" || d.Name() == "node_modules" {
				return filepath.SkipDir
			}
			return nil
		}
		if !strings.HasSuffix(p, ".go") {
			return nil
		}
		src, err := os.ReadFile(p)
		if err != nil {
			return err
		}
		for _, m := range testDeclaration.FindAllStringSubmatch(string(src), -1) {
			declared[m[1]] = true
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	return declared
}
