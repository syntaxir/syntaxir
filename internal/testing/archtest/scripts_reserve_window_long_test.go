//go:build sxir_long

package archtest

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"syntaxir.dev/sxir/internal/testing/mutanttest"
)

// TestQueueScriptsNoteOnlyCleanRunsInTheWindow checks the wrappers' side of the window (hack/memguard-lib.sh
// mg_finish): a job that fails is noted as a stopped run, so a failure with a lower peak leaves the window as it was,
// and a job that exits 0 is a clean run, which evicts the oldest run.
func TestQueueScriptsNoteOnlyCleanRunsInTheWindow(t *testing.T) {
	mutanttest.SkipUnlessChanged(t, scriptsDeps...)
	needTools(t)
	const gib = 1 << 30
	for _, script := range []string{"benchlock.sh", "testslot.sh"} {
		state := t.TempDir()
		mem := t.TempDir()
		run := func(cmd string) (string, error) {
			t.Helper()
			env := append(scriptEnv(t, state), "SXIR_MEM_BUDGET_GB=32", "SXIR_MEM_DIR="+mem, "BENCHLOCK_CLASS=shared", "TESTSLOT_N=1")
			args := []string{scriptPath(t, script)}
			if script == "benchlock.sh" {
				args = append(args, "w")
			}
			return runIn(t, ".", env, "bash", append(args, "bash", "-c", cmd)...)
		}
		for _, c := range []struct{ name, cmd string }{{"fail", "sleep 2; exit 3"}, {"pass", "sleep 2"}} {
			hist := filepath.Join(mem, "reserve", "history", historyName("bash -c "+c.cmd))
			// The oldest of 8 runs peaked at 2 GiB, far above either job. Each job runs for 2 seconds, so that the watch
			// measures its peak.
			write(t, hist, fmt.Sprintf("%d bash -c %s\nclass light\npeaks %d/light%s\n", 2*gib, c.cmd, 2*gib, strings.Repeat(" 1/light", 7)), 0o644)
			before, _ := os.ReadFile(hist)
			out, err := run(c.cmd)
			if (err == nil) != (c.name == "pass") {
				t.Fatalf("%s %s: err=%v:\n%s", script, c.name, err, out)
			}
			after, _ := os.ReadFile(hist)
			peak, ok := historyPeak(after)
			// The window is the first and peaks lines; the wall line is the run time of every run.
			window := func(b []byte) string { return strings.Join(strings.SplitN(string(b), "\n", 4)[:3], "\n") }
			switch {
			case !ok:
				t.Errorf("%s %s: no peak in %q", script, c.name, after)
			case c.name == "fail" && window(after) != window(before):
				t.Errorf("%s: a failed run changed the window: %q, want %q", script, window(after), window(before))
			case c.name == "pass" && (peak >= 2*gib || !strings.Contains(string(after), "\npeaks"+strings.Repeat(" 1/light", 7)+" ")):
				t.Errorf("%s: a clean run did not evict the oldest run: %q", script, after)
			}
		}
	}
}
