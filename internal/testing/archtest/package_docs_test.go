package archtest

import (
	"go/parser"
	"go/token"
	"os/exec"
	"path"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// TestPackagesHaveDocComments checks that every package of the module states its responsibility in
// a package doc comment. A directory counts when it holds a Go file that is neither a test file
// nor under testdata; the doc comment of a generated file counts, and packages of test files only
// are not checked.
func TestPackagesHaveDocComments(t *testing.T) {
	ls := exec.Command("git", "-C", moduleRoot, "ls-files", "-z", "*.go")
	ls.Env = repoEnv()
	out, err := ls.Output()
	if err != nil {
		t.Fatalf("git ls-files: %v", err)
	}
	documented := map[string]bool{} // directory -> some file has a package doc comment
	for p := range strings.SplitSeq(string(out), "\x00") {
		if p == "" || strings.HasSuffix(p, "_test.go") || slices.Contains(strings.Split(p, "/"), "testdata") {
			continue
		}
		f, err := parser.ParseFile(token.NewFileSet(), filepath.Join(moduleRoot, p), nil, parser.ParseComments|parser.PackageClauseOnly)
		if err != nil {
			continue // listed but deleted in the working tree
		}
		dir := path.Dir(p)
		documented[dir] = documented[dir] || (f.Doc != nil && strings.TrimSpace(f.Doc.Text()) != "")
	}
	if len(documented) == 0 {
		t.Fatal("no packages found")
	}
	for dir, ok := range documented {
		if !ok {
			t.Errorf("package %s has no package doc comment; state its responsibility in one paragraph", dir)
		}
	}
}
