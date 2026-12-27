package archtest

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

// How an admission reads the processes of the holders: every process with one ps, and no record is dropped when ps
// fails (hack/memguard-lib.sh mg_ps).

// countingTool puts a tool first on PATH that logs each call (the pid of its caller and its arguments on one line) and
// then runs the real one, and returns the environment and the log.
func countingTool(t *testing.T, env []string, tool string) ([]string, string) {
	t.Helper()
	real, err := exec.LookPath(tool)
	if err != nil {
		t.Fatal(err)
	}
	bin := t.TempDir()
	log := filepath.Join(bin, tool+".log")
	write(t, log, "", 0o644)
	write(t, filepath.Join(bin, tool), fmt.Sprintf("#!/bin/sh\nprintf '%%s %%s\\n' \"$PPID\" \"$(printf '%%s' \"$*\" | tr '\\n' ' ')\" >> '%s'\nexec '%s' \"$@\"\n", log, real), 0o755)
	path := os.Getenv("PATH")
	for _, kv := range env {
		if v, ok := strings.CutPrefix(kv, "PATH="); ok {
			path = v
		}
	}
	return append(env, "PATH="+bin+":"+path), log
}

// libRun runs a bash script with hack/memguard-lib.sh sourced, the plan of a job set (a heavy job of 4 GiB of 32
// and 4 of 14 threads unless the environment says otherwise) and the ledger mem.
func libRun(t *testing.T, mem string, env []string, script string) string {
	t.Helper()
	lib, err := filepath.Abs(filepath.Join(moduleRoot, "hack", "memguard-lib.sh"))
	if err != nil {
		t.Fatal(err)
	}
	const plan = `set -u
source "$1"
mg_tag=probe mg_plan_class=${P_CLASS:-heavy} mg_res_bytes=${P_RES:-4294967296} mg_res_budget=34359738368 mg_cpu_max=4 mg_cpu_total=14 mg_cpu_at_plan=
d=$SXIR_MEM_DIR/reserve
`
	env = append(append(scriptEnv(t, filepath.Join(mem, "agent")), "SXIR_MEM_DIR="+mem), env...)
	out, err := runIn(t, mem, env, "bash", "-c", plan+script, "bash", lib)
	if err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	return strings.TrimSpace(out)
}

// TestReserveTryReadsTheProcessesOnce checks that an admission calls ps once, however many jobs hold reservations, that a
// release calls none, and that the one reading still drops the dead.
func TestReserveTryReadsTheProcessesOnce(t *testing.T) {
	needTools(t)
	mem := t.TempDir()
	holder, hstart := liveJob(t)
	hold(t, mem, holder, hstart, strconv.Itoa(30*gbytes), "4", "heavy")
	for range 10 {
		pid, start := liveJob(t)
		hold(t, mem, pid, start, "0", "0", "light")
	}
	reused, _ := liveJob(t)
	gone := []string{deadJob(t), reused}
	for _, pid := range gone {
		hold(t, mem, pid, "Mon Jan  1 00:00:00 2024", strconv.Itoa(gbytes), "1", "heavy")
	}
	env, log := countingTool(t, nil, "ps")
	env = append(env, "PSLOG="+log)
	got := libRun(t, mem, env, `: > "$PSLOG"
mg_res_admit && echo admitted || echo refused
wc -l < "$PSLOG"
mg_res_release
wc -l < "$PSLOG"`)
	if f := strings.Fields(got); len(f) != 3 || f[0] != "refused" || f[1] != "1" || f[2] != "1" {
		t.Errorf("a refused admission and a release beside 11 holders: %q, want refused with 1 ps call, and no more for the release", got)
	}
	for _, pid := range gone {
		if _, err := os.Stat(filepath.Join(mem, "reserve", "holders", pid)); !os.IsNotExist(err) {
			t.Errorf("the record of the gone holder %s stays: %v", pid, err)
		}
	}
}

// TestReserveKeepsTheRecordsWhenPsFails checks that an admission whose ps fails drops no record and reserves nothing
// past the live ones.
func TestReserveKeepsTheRecordsWhenPsFails(t *testing.T) {
	needTools(t)
	mem := t.TempDir()
	holder, hstart := liveJob(t)
	hold(t, mem, holder, hstart, strconv.Itoa(30*gbytes), "4", "heavy")
	bin := t.TempDir()
	write(t, filepath.Join(bin, "ps"), "#!/bin/sh\nexit 1\n", 0o755)
	got := libRun(t, mem, []string{"PATH=" + bin + ":" + os.Getenv("PATH")}, "mg_res_admit && echo admitted || echo refused\n")
	if got != "refused" {
		t.Errorf("an admission without ps: %q, want refused", got)
	}
	if _, err := os.Stat(filepath.Join(mem, "reserve", "holders", holder)); err != nil {
		t.Errorf("a failed ps dropped a live record: %v", err)
	}
}
