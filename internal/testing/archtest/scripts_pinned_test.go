package archtest

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

// TestScriptsKeepTheVersionTheyStartedWith checks that the queue scripts resolve their own directory once, when they
// start: the shared copy of the scripts is a symbolic link that is switched to a new version while jobs of the old
// one wait or run, and a job that resolved its paths later would mix the two versions (sxir_repo_root, the
// memguard.sh of hack/memguard-lib.sh, the rerun of testslot.sh and benchlock.sh).
func TestScriptsKeepTheVersionTheyStartedWith(t *testing.T) {
	needTools(t)
	dir, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	for _, v := range []string{"v1", "v2"} {
		for _, f := range []string{".agents/scripts/lib.sh", "hack/memguard-lib.sh"} {
			b, err := os.ReadFile(filepath.Join(moduleRoot, f))
			if err != nil {
				t.Fatal(err)
			}
			write(t, filepath.Join(dir, v, f), string(b), 0o644)
		}
	}
	if err := os.Symlink("v1", filepath.Join(dir, "cur")); err != nil {
		t.Fatal(err)
	}
	env := append(scriptEnv(t, filepath.Join(dir, "state")), "D="+dir)
	// The script sources the library through the link, switches the link to v2 as the integrator does, and asks.
	out := mustRun(t, dir, env, "bash", "-c", `set -e
. "$D/cur/.agents/scripts/lib.sh"
rm "$D/cur"; ln -s v2 "$D/cur"
echo "root=$(sxir_repo_root)"
echo "hack=$(mg_hack_dir)"`)
	want := "root=" + filepath.Join(dir, "v1") + "\nhack=" + filepath.Join(dir, "v1", "hack") + "\n"
	if out != want {
		t.Errorf("after the switch the library resolves\n%s\nwant\n%s", out, want)
	}
	// hack/memguard-lib.sh sourced on its own through the link, as a caller that does not resolve the path does.
	if err := os.Remove(filepath.Join(dir, "cur")); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink("v1", filepath.Join(dir, "cur")); err != nil {
		t.Fatal(err)
	}
	out = mustRun(t, dir, env, "bash", "-c", `set -e
. "$D/cur/hack/memguard-lib.sh"
ln -s v2 "$D/cur.new"; mv -h "$D/cur.new" "$D/cur" 2>/dev/null || mv -T "$D/cur.new" "$D/cur"
echo "hack=$(mg_hack_dir)"`)
	if want := "hack=" + filepath.Join(dir, "v1", "hack") + "\n"; out != want {
		t.Errorf("after the switch hack/memguard-lib.sh resolves\n%s\nwant\n%s", out, want)
	}

	// testslot.sh and benchlock.sh source the library and rerun themselves from the directory they resolved at
	// the start; no other path of theirs is taken from BASH_SOURCE.
	pinned := regexp.MustCompile(`^self_dir=\$\(cd "\$\(dirname "\$\{BASH_SOURCE\[0\]\}"\)" && pwd -P\)$`)
	for _, f := range []string{"testslot.sh", "benchlock.sh"} {
		b, err := os.ReadFile(filepath.Join(moduleRoot, ".agents", "scripts", f))
		if err != nil {
			t.Fatal(err)
		}
		src := string(b)
		for _, line := range strings.Split(src, "\n") {
			if strings.Contains(line, "BASH_SOURCE") && !strings.HasPrefix(strings.TrimSpace(line), "#") && !pinned.MatchString(line) {
				t.Errorf("%s resolves a path from BASH_SOURCE after its start: %s", f, line)
			}
		}
		for _, want := range []string{`. "$self_dir/lib.sh"`, `exec "$self_dir/` + f + `"`} {
			if !strings.Contains(src, want) {
				t.Errorf("%s lacks %s", f, want)
			}
		}
	}
}
