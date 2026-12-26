package archtest

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

// TestTestShardsRunEveryTestOnce runs hack/test-shards.sh in a scratch module of four packages, one of which the
// weights split into three parts and one of which has tests only under a build tag: every shard runs its units, and
// together the shards run every top-level test of the tag's build exactly once. A weights line that names a package
// without tests is refused, so that the table cannot go stale silently.
func TestTestShardsRunEveryTestOnce(t *testing.T) {
	needTools(t)
	t.Parallel()
	w := t.TempDir()
	copyHackFile(t, w, "test-shards.sh")
	copyHackFile(t, w, "build-flags.sh")
	write(t, filepath.Join(w, "go.mod"), "module example.invalid/shards\n\ngo 1.27\n", 0o644)
	want := map[string]bool{}
	pkg := func(dir, tag string, tests ...string) {
		var b strings.Builder
		if tag != "" {
			fmt.Fprintf(&b, "//go:build %s\n\n", tag)
		}
		fmt.Fprintf(&b, "package %s\n\nimport \"testing\"\n", filepath.Base(dir))
		for _, name := range tests {
			fmt.Fprintf(&b, "\nfunc %s(t *testing.T) { t.Run(\"sub\", func(t *testing.T) {}) }\n", name)
			want[dir+" "+name] = true
		}
		write(t, filepath.Join(w, dir, filepath.Base(dir)+"_test.go"), b.String(), 0o644)
	}
	pkg("heavy", "", "TestA", "TestB", "TestC", "TestD", "TestE", "TestF", "TestG")
	pkg("one", "", "TestOne")
	pkg("two", "", "TestTwo", "TestTwoMore")
	pkg("tagged", "shardtag", "TestTagged")
	write(t, filepath.Join(w, "hack", "test-shards.txt"), "# weights\n./heavy 30 3\n./two 5 1\n", 0o644)
	env := os.Environ()

	out, err := runIn(t, w, env, "bash", "hack/test-shards.sh", "plan", "3", "shardtag")
	if err != nil {
		t.Fatalf("plan: %v\n%s", err, out)
	}
	for _, unit := range []string{"./heavy#1/3", "./heavy#2/3", "./heavy#3/3", "./one", "./two", "./tagged"} {
		if strings.Count(out, " "+unit+" ")+strings.Count(out, " "+unit+"\n") != 1 {
			t.Errorf("the plan does not hold %s once:\n%s", unit, out)
		}
	}
	ran := map[string]int{}
	line := regexp.MustCompile(`(?m)^--- PASS: (Test\w+) `)
	pkgLine := regexp.MustCompile(`(?m)^ok\s+example\.invalid/shards/(\w+)`)
	for i := 1; i <= 3; i++ {
		out, err := runIn(t, w, env, "bash", "hack/test-shards.sh", "run", fmt.Sprint(i), "3", "shardtag", "--", "-v", "-count=1", "-p=1")
		if err != nil {
			t.Fatalf("run %d: %v\n%s", i, err, out)
		}
		// With -p=1 and -v the output of each package ends with its ok line.
		start := 0
		for _, m := range pkgLine.FindAllStringSubmatchIndex(out, -1) {
			dir := out[m[2]:m[3]]
			for _, tm := range line.FindAllStringSubmatch(out[start:m[0]], -1) {
				ran[dir+" "+tm[1]]++
			}
			start = m[1]
		}
	}
	for k := range want {
		if ran[k] != 1 {
			t.Errorf("%s ran %d times, want once", k, ran[k])
		}
	}
	for k, n := range ran {
		if !want[k] {
			t.Errorf("%s ran %d times and is no test of the module", k, n)
		}
	}

	write(t, filepath.Join(w, "hack", "test-shards.txt"), "./gone 5 1\n", 0o644)
	if out, err := runIn(t, w, env, "bash", "hack/test-shards.sh", "plan", "2"); err == nil || !strings.Contains(out, "./gone, which has no tests") {
		t.Errorf("a weights line of a package without tests was accepted: %v\n%s", err, out)
	}
}
