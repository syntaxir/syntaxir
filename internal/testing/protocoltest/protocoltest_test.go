package protocoltest

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// TestCheck checks both paths of a recording: a surface of a version that the base does not serve
// is recorded, changed or not, and a changed surface of a served version is refused with the
// caller's instruction to bump, as is a version below the served one.
func TestCheck(t *testing.T) {
	served := Golden{Version: 42, Surface: "func A()\n"}
	for _, c := range []struct {
		name string
		cur  Golden
		want string // a part of the error, or "" when the recording is allowed
	}{
		{"an unserved version, first recorded", Golden{43, "func A()\nfunc B()\n"}, ""},
		{"an unserved version, recorded again with a changed surface", Golden{43, "func A()\nfunc C()\n"}, ""},
		{"the served version with the served surface", Golden{42, "func A()\n"}, ""},
		{"the served version with a changed surface", Golden{42, "func B()\n"}, "origin/main serves protocol 42 with another surface, so it cannot be recorded again: bump it"},
		{"a version below the served one", Golden{41, "func A()\n"}, "rebase onto origin/main"},
	} {
		t.Run(c.name, func(t *testing.T) {
			err := Check(c.cur, served, "origin/main", "bump it")
			switch {
			case c.want == "" && err != nil:
				t.Errorf("refused: %v", err)
			case c.want != "" && err == nil:
				t.Errorf("allowed, want an error containing %q", c.want)
			case c.want != "" && !strings.Contains(err.Error(), c.want):
				t.Errorf("error %q, want it to contain %q", err, c.want)
			}
		})
	}
	if err := Check(Golden{1, "x\n"}, Golden{}, "origin/main", "bump it"); err != nil {
		t.Errorf("a base without the golden refused the first recording: %v", err)
	}
}

func TestParse(t *testing.T) {
	g, err := Parse("protocol 7\nfunc A()\n")
	if err != nil || g != (Golden{7, "func A()\n"}) {
		t.Errorf("Parse = %+v, %v", g, err)
	}
	if g, err := Parse(""); err != nil || g != (Golden{}) {
		t.Errorf("Parse of no data = %+v, %v", g, err)
	}
	if _, err := Parse("version 7\n"); err == nil {
		t.Error("Parse accepted a first line that is not \"protocol N\"")
	}
}

// TestServed reads the golden that a revision of a scratch repository records, from a
// subdirectory as the tests of a package do, and fails closed on a revision it cannot resolve.
func TestServed(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git is not available")
	}
	repo := t.TempDir()
	run := func(dir string, args ...string) {
		t.Helper()
		cmd := exec.Command("git", args...)
		cmd.Dir = dir
		cmd.Env = append(os.Environ(), "GIT_AUTHOR_NAME=t", "GIT_AUTHOR_EMAIL=t@example.com",
			"GIT_COMMITTER_NAME=t", "GIT_COMMITTER_EMAIL=t@example.com", "GIT_CONFIG_GLOBAL=/dev/null", "GIT_CONFIG_NOSYSTEM=1")
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
	}
	pkg := filepath.Join(repo, "pkg")
	if err := os.MkdirAll(pkg, 0o755); err != nil {
		t.Fatal(err)
	}
	run(repo, "init", "-q")
	if err := os.WriteFile(filepath.Join(pkg, "other"), []byte("x\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	run(repo, "add", ".")
	run(repo, "commit", "-q", "--no-gpg-sign", "-m", "first")
	run(repo, "tag", "before")
	if err := os.WriteFile(filepath.Join(pkg, "p.golden"), []byte("protocol 3\nfunc A()\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	run(repo, "add", ".")
	run(repo, "commit", "-q", "--no-gpg-sign", "-m", "second")

	t.Chdir(filepath.Join(repo, "pkg"))
	if g, err := Served("HEAD", "p.golden"); err != nil || g != (Golden{3, "func A()\n"}) {
		t.Errorf("Served(HEAD) = %+v, %v", g, err)
	}
	if g, err := Served("before", "p.golden"); err != nil || g != (Golden{}) {
		t.Errorf("Served of a revision without the golden = %+v, %v, want no recording", g, err)
	}
	if _, err := Served("no-such-revision", "p.golden"); err == nil {
		t.Error("Served of a revision that does not resolve gave no error")
	}
}
