//go:build sxir_long

package archtest

import (
	"crypto/sha1"
	"encoding/hex"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"

	"syntaxir.dev/sxir/internal/testing/mutanttest"
)

// TestRerunKeepsItsGate checks that a gate step's job keeps its gate across the rerun after a reservation stop (the
// wrapper starts itself anew): the first run of the command passes its reservation (the history says rerunSeedPeak)
// after it has opened a measurement window, so the rerun waits; once the gate is gone, the rerun gives up (gaveUp)
// without running the command again.
func TestRerunKeepsItsGate(t *testing.T) {
	mutanttest.SkipUnlessChanged(t, scriptsDeps...)
	needTools(t)
	for _, wrapper := range []string{"testslot.sh", "benchlock.sh"} {
		t.Run(wrapper, func(t *testing.T) {
			state := t.TempDir()
			mem := t.TempDir()
			first, ran := filepath.Join(state, "first"), filepath.Join(state, "ran")
			window := fmt.Sprintf("id=t owner=t start=1 until=%d reason=test", time.Now().Add(10*time.Minute).Unix())
			cmd := `if [ -f '` + first + `' ]; then touch '` + ran + `'; exit 0; fi; touch '` + first + `'; echo '` + window + `' > '` +
				filepath.Join(state, "window") + `'; perl -e '$x = "a" x 300_000_000; sleep 3'`
			key := "bash -c " + cmd
			sum := sha1.Sum([]byte(key))
			if err := os.MkdirAll(filepath.Join(reserveDir(mem), "history"), 0o755); err != nil {
				t.Fatal(err)
			}
			write(t, filepath.Join(reserveDir(mem), "history", hex.EncodeToString(sum[:])[:40]), fmt.Sprintf("%d %s\ncpu 100/14\n", rerunSeedPeak, key), 0o644)
			gate, pid, start := startGate(t)
			env := append(scriptEnv(t, state), "SXIR_MEM_BUDGET_GB=2", "SXIR_MEM_DIR="+mem, "TESTSLOT_N=1", "SXIR_GATE_PID="+pid, "SXIR_GATE_START="+start)
			job, out := startWaiter(t, wrapper, env, cmd)
			for deadline := time.Now().Add(60 * time.Second); ; time.Sleep(200 * time.Millisecond) {
				if _, err := os.Stat(first); err == nil {
					break
				}
				if time.Now().After(deadline) {
					t.Fatalf("%s did not run its command:\n%s", wrapper, out)
				}
			}
			// The stop and the rerun's start take a few seconds; the rerun then waits for the window.
			time.Sleep(10 * time.Second)
			if err := job.Process.Signal(syscall.Signal(0)); err != nil {
				t.Fatalf("%s exited before its gate was gone:\n%s", wrapper, out)
			}
			_ = gate.Process.Kill()
			_ = gate.Wait()
			err := waitWaiter(t, job, 30*time.Second, wrapper+"'s rerun without its gate", out)
			gaveUp(t, err, out.String(), state, ran, pid, wrapper+"'s rerun")
			for _, d := range []string{filepath.Join(mem, "reserve", "waiters"), filepath.Join(mem, "reserve", "holders")} {
				if left, _ := os.ReadDir(d); len(left) != 0 {
					t.Errorf("%s's rerun left %d records in %s", wrapper, len(left), d)
				}
			}
			if !strings.Contains(out.String(), "reruns") {
				t.Errorf("%s did not rerun after its reservation stop:\n%s", wrapper, out)
			}
		})
	}
}
