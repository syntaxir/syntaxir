package archtest

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"
)

// The load that the waiters put on the locks of the queue: a try reads every process with one ps, and a waiter
// that the barrier holds back takes no lock at all (hack/memguard-lib.sh mg_ps and mg_res_held).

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

// calls returns the lines of a countingTool log that hold the word.
func calls(t *testing.T, log, word string) []string {
	t.Helper()
	b, err := os.ReadFile(log)
	if err != nil {
		t.Fatal(err)
	}
	var out []string
	for l := range strings.Lines(string(b)) {
		if strings.Contains(l, word) {
			out = append(out, strings.TrimSpace(l))
		}
	}
	return out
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
mg_tag=probe mg_plan_class=${P_CLASS:-heavy} mg_res_bytes=${P_RES:-4294967296} mg_res_budget=34359738368 mg_cpu_max=4 mg_cpu_total=14 mg_cpu_at_plan= mg_res_lrsv=${P_LRSV:-0}
mg_train=${P_TRAIN:-}
d=$SXIR_MEM_DIR/reserve
`
	env = append(append(scriptEnv(t, filepath.Join(mem, "agent")), "SXIR_MEM_DIR="+mem), env...)
	out, err := runIn(t, mem, env, "bash", "-c", plan+script, "bash", lib)
	if err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	return strings.TrimSpace(out)
}

// TestReserveTryReadsTheProcessesOnce checks that a try and a release of a reservation call ps once each, however many
// jobs wait, and that the one reading still drops the dead and keeps the order.
func TestReserveTryReadsTheProcessesOnce(t *testing.T) {
	needTools(t)
	mem := t.TempDir()
	holder, hstart := liveJob(t)
	hold(t, mem, holder, hstart, strconv.Itoa(30*gbytes), "4", "heavy")
	var first string
	for i := range 40 {
		pid, start := liveJob(t)
		waiterOf(t, mem, pid, start, "heavy", 1001+i)
		if i == 0 {
			first = pid
		}
	}
	dead, reused := deadJob(t), holder
	waiterOf(t, mem, dead, "Mon Jan  1 00:00:00 2024", "heavy", 1000)
	waiterOf(t, mem, reused, "Mon Jan  1 00:00:00 2024", "heavy", 1000)
	env, log := countingTool(t, nil, "ps")
	env = append(env, "PSLOG="+log)
	got := libRun(t, mem, env, `: > "$PSLOG"
mg_res_try && echo admitted || echo refused
wc -l < "$PSLOG"
mg_res_release
wc -l < "$PSLOG"`+"\n")

	if f := strings.Fields(got); len(f) != 3 || f[0] != "refused" || f[1] != "1" || f[2] != "2" {
		t.Errorf("a refused try and a release behind 40 waiters: %q, want refused with 1 ps call, and 2 after the release", got)
	}
	if got := barrierPid(mem); got != first {
		t.Errorf("the barrier is %q, want the oldest live waiter %s", got, first)
	}
	for _, pid := range []string{dead, reused} {
		if _, err := os.Stat(filepath.Join(mem, "reserve", "waiters", pid)); !os.IsNotExist(err) {
			t.Errorf("the record of the gone waiter %s stays: %v", pid, err)
		}
	}
}

// TestReserveKeepsTheRecordsWhenPsFails checks that a try whose ps fails drops no record and reserves nothing past the
// live ones.
func TestReserveKeepsTheRecordsWhenPsFails(t *testing.T) {
	needTools(t)
	mem := t.TempDir()
	holder, hstart := liveJob(t)
	hold(t, mem, holder, hstart, strconv.Itoa(30*gbytes), "4", "heavy")
	waiter, wstart := liveJob(t)
	waiterOf(t, mem, waiter, wstart, "heavy", 1001)
	bin := t.TempDir()
	write(t, filepath.Join(bin, "ps"), "#!/bin/sh\nexit 1\n", 0o755)
	got := libRun(t, mem, []string{"PATH=" + bin + ":" + os.Getenv("PATH")}, "mg_res_try && echo admitted || echo refused\n")
	if got != "refused" {
		t.Errorf("a try without ps: %q, want refused", got)
	}
	for _, f := range []string{"holders/" + holder, "waiters/" + waiter} {
		if _, err := os.Stat(filepath.Join(mem, "reserve", f)); err != nil {
			t.Errorf("a failed ps dropped a live record: %v", err)
		}
	}
	if got := barrierPid(mem); got != waiter {
		t.Errorf("the barrier is %q, want %s", got, waiter)
	}
}

// TestHeldWaiterLooksWithoutALock checks mg_res_held, the look of a refused job, with the reservation lock held
// by another process: it answers without the lock, "held" only where a try under the lock refuses, and "try" for each
// state of the barrier's job and of the queue that a try must settle. The passes of a barrier are capped at 4
// (SXIR_MEM_BARRIER_BYPASS) unless a case unsets the cap, under which the backfill of the barrier decides. No pass
// counts past a train's job, which a job passes only where it delays it (and the train's other waiting jobs) in no way:
// with room for both now it passes, and beside a holder without a deadline, whose end the train's job awaits, it waits.
func TestHeldWaiterLooksWithoutALock(t *testing.T) {
	needTools(t)
	const past = "Mon Jan  1 00:00:00 2024"
	for _, c := range []struct {
		name    string
		arrival int    // the barrier's, the job's being 1010 (a train's 10)
		class   string // the barrier's
		passes  string
		used    int    // GiB held
		state   string // the barrier's job: "", dead, zombie, stopped, reused or legacy
		pre     string // before the look
		env     []string
		want    string
		admits  bool // the try under the lock admits the job
	}{
		{name: "train", arrival: 1, class: "heavy", passes: "999999", want: "try", admits: true},
		{name: "train and no room", arrival: 1, class: "heavy", passes: "999999", used: 26, want: "held"},
		{name: "train whose passes an older copy reset", arrival: 1, class: "heavy", passes: "0", want: "try", admits: true},
		{name: "train whose passes an older copy reset and no room", arrival: 1, class: "heavy", passes: "0", used: 26, want: "held"},
		{name: "no pass left", arrival: 1001, class: "heavy", passes: "4", want: "held"},
		{name: "a pass left", arrival: 1001, class: "heavy", passes: "3", want: "try"},
		{name: "a pass left and no room", arrival: 1001, class: "heavy", passes: "0", used: 30, want: "held"},
		{name: "no cap, room beside the barrier's job", arrival: 1001, class: "heavy", passes: "4", env: []string{"SXIR_MEM_BARRIER_BYPASS="}, want: "try"},
		{name: "alone", arrival: 1001, class: "alone", passes: "0", want: "held"},
		{name: "dead", arrival: 1001, class: "heavy", passes: "4", state: "dead", want: "try"},
		{name: "zombie", arrival: 1001, class: "heavy", passes: "4", state: "zombie", want: "try"},
		{name: "stopped", arrival: 1001, class: "heavy", passes: "4", state: "stopped", want: "try"},
		{name: "reused pid", arrival: 1001, class: "heavy", passes: "4", state: "reused", want: "try"},
		{name: "barrier of an older copy", arrival: 1001, class: "heavy", passes: "4", state: "legacy", want: "try"},
		{name: "this job is older", arrival: 1020, class: "heavy", passes: "4", want: "try"},
		{name: "never refused", arrival: 1001, class: "heavy", passes: "4", pre: "mg_res_refused=", want: "try"},
		{name: "the look is old", arrival: 1001, class: "heavy", passes: "4", pre: "mg_look_try=$((SECONDS - 60))", want: "try"},
		{name: "exclusive", arrival: 1001, class: "heavy", passes: "4", env: []string{"P_CLASS=exclusive"}, want: "try"},
		{name: "light within the reserves", arrival: 1, class: "heavy", passes: "999999", env: []string{"P_CLASS=light", "P_LRSV=4294967296"}, want: "try"},
		{name: "light past the reserves", arrival: 1, class: "heavy", passes: "999999", env: []string{"P_CLASS=light", "P_LRSV=1073741824"}, want: "try", admits: true},
		{name: "light past the reserves and no room", arrival: 1, class: "heavy", passes: "999999", used: 26, env: []string{"P_CLASS=light", "P_LRSV=1073741824"}, want: "held"},
		{name: "train behind a lane", arrival: 1001, class: "heavy", passes: "4", env: []string{"P_TRAIN=1"}, want: "try"},
		{name: "train behind a train", arrival: 1, class: "heavy", passes: "999999", env: []string{"P_TRAIN=1"}, want: "try", admits: true},
		{name: "train behind a train and no room", arrival: 1, class: "heavy", passes: "999999", used: 26, env: []string{"P_TRAIN=1"}, want: "held"},
	} {
		t.Run(c.name, func(t *testing.T) {
			mem := t.TempDir()
			b := exec.Command("sleep", "600")
			if err := b.Start(); err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() { _ = b.Process.Kill(); _ = b.Wait() })
			pid := strconv.Itoa(b.Process.Pid)
			ps := func(field string) string {
				out, _ := exec.Command("ps", "-o", field+"=", "-p", pid).Output()
				return strings.TrimSpace(string(out))
			}
			start := ps("lstart")
			waitStat := func(prefix string) {
				for begin := time.Now(); !strings.HasPrefix(ps("stat"), prefix); time.Sleep(20 * time.Millisecond) {
					if time.Since(begin) > 10*time.Second {
						t.Fatalf("the barrier's job has the state %q, want %s", ps("stat"), prefix)
					}
				}
			}
			switch c.state {
			case "dead":
				_ = b.Process.Kill()
				_ = b.Wait()
			case "zombie":
				_ = b.Process.Kill()
				waitStat("Z")
			case "stopped":
				_ = b.Process.Signal(syscall.SIGSTOP)
				waitStat("T")
			case "reused":
				start = past
			}
			waiterOf(t, mem, pid, start, c.class, c.arrival)
			write(t, filepath.Join(mem, "reserve", "waitbytes", pid), strconv.Itoa(4*gbytes)+"\n", 0o644)
			// The barrier's job needs 4 GiB and 2 threads: room beside a pass, so that only the passes decide.
			write(t, filepath.Join(mem, "reserve", "waitcpu", pid), "2\n", 0o644)
			write(t, filepath.Join(mem, "reserve", "barrier"), pid+" "+start+"\n", 0o644)
			if c.state == "legacy" {
				other, ostart := liveJob(t)
				write(t, filepath.Join(mem, "reserve", "barrier"), other+" "+ostart+"\n", 0o644)
			}
			write(t, filepath.Join(mem, "reserve", "barrier.state"), pid+" "+c.class+" "+c.passes+"\n", 0o644)
			if c.passes != "999999" {
				write(t, filepath.Join(mem, "reserve", "barrier.passes"), pid+" "+c.passes+"\n", 0o644)
			}
			if c.used > 0 {
				holder, hstart := liveJob(t)
				hold(t, mem, holder, hstart, strconv.Itoa(c.used*gbytes), "2", "heavy")
			}
			lock, err := os.OpenFile(filepath.Join(mem, "reserve", ".lock"), os.O_CREATE|os.O_RDWR, 0o644)
			if err != nil {
				t.Fatal(err)
			}
			defer func() { _ = lock.Close() }()
			if err := syscall.Flock(int(lock.Fd()), syscall.LOCK_EX); err != nil {
				t.Fatal(err)
			}
			answered := filepath.Join(mem, "answered")
			// The lock goes once the look has answered; a look that needs the lock never answers.
			go func() {
				for begin := time.Now(); time.Since(begin) < 20*time.Second; time.Sleep(10 * time.Millisecond) {
					if _, err := os.Stat(answered); err == nil {
						_ = syscall.Flock(int(lock.Fd()), syscall.LOCK_UN)
						return
					}
				}
				write(t, filepath.Join(mem, "late"), "", 0o644)
				_ = syscall.Flock(int(lock.Fd()), syscall.LOCK_UN)
			}()
			got := libRun(t, mem, append([]string{"SXIR_MEM_BARRIER_BYPASS=4"}, c.env...), `a=1010; [ -z "$mg_train" ] || a=10
printf '%s %s %s %s\n' $$ $a "$mg_plan_class" "$(mg_lstart $$)" > "$d/waiters/$$"
mg_res_refused=1 mg_look_try=$SECONDS
`+c.pre+`
if mg_res_held; then echo held; else echo try; fi
: > "$SXIR_MEM_DIR/answered"
if mg_res_try; then echo admitted; else echo refused; fi`)
			look, tried, _ := strings.Cut(got, "\n")
			if look != c.want {
				t.Errorf("the look says %q, want %q (the try: %q)", look, c.want, tried)
			}
			if c.admits && tried != "admitted" {
				t.Errorf("the try of a job that the look lets try says %q, want admitted", tried)
			}
			if look == "held" && tried != "refused" {
				t.Errorf("the look holds back a job that the lock's decision makes %q", tried)
			}
			if _, err := os.Stat(filepath.Join(mem, "late")); err == nil {
				t.Error("the look waited for the reservation lock")
			}
		})
	}
}

// TestExclusiveFirstReadsTheProcessesOnce checks that the rank of the benchlock.sh records takes one ps, whatever
// their number, with the same answer: the first live queued record decides, and a dead one does not count.
func TestExclusiveFirstReadsTheProcessesOnce(t *testing.T) {
	needTools(t)
	state := t.TempDir()
	record := func(tag, class string, seq int, live bool) {
		pid := deadJob(t)
		if live {
			c := exec.Command("sh", "-c", "sleep 600; :", "benchlock.sh", tag, "x")
			c.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
			if err := c.Start(); err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() { _ = syscall.Kill(-c.Process.Pid, syscall.SIGKILL); _ = c.Wait() })
			pid = strconv.Itoa(c.Process.Pid)
		}
		write(t, filepath.Join(state, "runs", tag+"."+pid), fmt.Sprintf(
			"state=queued seq=%d class=%s tag=%s wrapper=%s cwd=/a b start=2026-01-01T00:00:00 cmd=x class=other seq=1\nclass=none\n", seq, class, tag, pid), 0o644)
	}
	env, log := countingTool(t, scriptEnv(t, state), "ps")
	lib := scriptPath(t, "lib.sh")
	ask := func() string {
		write(t, log, "", 0o644)
		out, err := runIn(t, state, env, "bash", "-c", `set -euo pipefail; . "$1"; if sxir_exclusive_first; then echo yes; else echo no; fi`, "bash", lib)
		if err != nil {
			t.Fatalf("%v\n%s", err, out)
		}
		return fmt.Sprintf("%s, %d ps", strings.TrimSpace(out), len(calls(t, log, "")))
	}
	for i := range 20 {
		record(fmt.Sprintf("s%d", i), "shared", 100+i, true)
	}
	record("dead", "exclusive", 8, false)
	if got := ask(); got != "no, 1 ps" {
		t.Errorf("behind a shared job and a dead exclusive one: %s, want no with 1 ps", got)
	}
	record("x", "exclusive", 9, true)
	if got := ask(); got != "yes, 1 ps" {
		t.Errorf("with an exclusive job first: %s, want yes with 1 ps", got)
	}
}
