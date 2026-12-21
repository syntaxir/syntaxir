//go:build sxir_long

package archtest

import (
	"fmt"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"testing"

	"syntaxir.dev/sxir/internal/testing/mutanttest"
)

// queue-status.sh says STUCK only when jobs are queued and nothing runs at all. A test slot job holds memory and CPU
// threads as a reservation holder, so with live holders that fill the CPU budget the queue is saturated, not stuck.
func TestQueueStatusSaturatedNotStuckWhenHoldersFillTheBudget(t *testing.T) {
	mutanttest.SkipUnlessChanged(t, scriptsDeps...)
	needTools(t)
	for _, c := range []struct {
		name          string
		threads       int
		gb            string
		wantSaturated bool
	}{
		{"cpu full", 7, "1073741824", true},
		{"memory full", 1, "47244640256", true},
		{"room left", 1, "1073741824", false},
	} {
		t.Run(c.name, func(t *testing.T) {
			state := t.TempDir()
			env := append(scriptEnv(t, state), "SXIR_CPU_BUDGET=8", "SXIR_MEM_BUDGET_GB=44")
			holder := exec.Command("sleep", "600")
			if err := holder.Start(); err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() { _ = holder.Process.Kill(); _ = holder.Wait() })
			hp := holder.Process.Pid
			mem := filepath.Join(state, "mem")
			write(t, filepath.Join(mem, "reserve", "holders", strconv.Itoa(hp)),
				fmt.Sprintf("%d %s %d tslot.1 heavy %s\n", hp, c.gb, c.threads, procStart(t, hp)), 0o644)
			// A queued job whose wrapper is a live benchlock.sh process.
			queued := exec.Command("sh", "-c", "sleep 600; :", "benchlock.sh", "q", "x")
			queued.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
			if err := queued.Start(); err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() { _ = syscall.Kill(-queued.Process.Pid, syscall.SIGKILL); _ = queued.Wait() })
			qp := queued.Process.Pid
			write(t, filepath.Join(state, "runs", "q."+strconv.Itoa(qp)), fmt.Sprintf(
				"state=queued seq=1 class=shared tag=q wrapper=%d cwd=/a b start=2026-01-01T00:00:00 cmd=x class=shared seq=1\nclass=none\n", qp), 0o644)
			out, _ := runIn(t, ".", env, "bash", scriptPath(t, "queue-status.sh"))
			if strings.Contains(out, "STUCK") {
				t.Errorf("queue-status.sh says STUCK while a holder runs:\n%s", out)
			}
			saturated := strings.Contains(out, "saturated:")
			if saturated != c.wantSaturated {
				t.Errorf("saturated = %v, want %v:\n%s", saturated, c.wantSaturated, out)
			}
			if !strings.Contains(out, "reserved: 1") {
				t.Errorf("the status lacks the live holder count:\n%s", out)
			}
		})
	}
}
