package archtest

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// gateEnvStub is a hack/gate.sh that writes the environment it ran in to the file in GATE_TEST_SEEN and exits 0.
// With old set it is a gate from before the jobs per step, which does not name GATE_STEP_WRAP (it reads the variable
// for the report through a name it assembles); otherwise it names that variable, as a gate that runs each step
// through it does.
func gateEnvStub(old bool) string {
	reads := ": \"${GATE_STEP_WRAP:-}\"\n"
	if old {
		reads = ""
	}
	return "#!/usr/bin/env bash\n" + reads +
		`sum=
while [ $# -gt 0 ]; do case $1 in --summary) sum=$2; shift 2 ;; --base) shift 2 ;; *) shift ;; esac; done
[ -z "$sum" ] || printf 'stub\texit 0\t0s\n' > "$sum"
{
  wrap=GATE_STEP_W
  wrap=${wrap}RAP
  echo "wrap=${!wrap:-}"
  echo "testslot=${SXIR_IN_TESTSLOT:-}"
  echo "reserved=${SXIR_MEM_RESERVED:-}"
  # The reservations held while the gate runs, as "<tag>:<bytes>" (hack/memguard-lib.sh reserve/holders).
  held=$(cat "${SXIR_MEM_DIR:-$SXIR_AGENT_STATE/mem}"/reserve/holders/[0-9]* 2>/dev/null | awk '{ printf "%s:%s ", $4, $2 }')
  echo "held=${held% }"
} > "$GATE_TEST_SEEN"
`
}

// TestRunGateFallsBackForAnOldGate checks how run-gate.sh guards a gate whose hack/gate.sh predates the jobs per
// step. Such a gate ignores GATE_STEP_WRAP, so under the scheme per step it would run every step outside the queue;
// run-gate.sh runs it as one job instead (testslot.sh for code; benchlock.sh shared for a heavier level, with the
// reservation SXIR_GATE_RESERVE_GB declares) and notes that a rebase onto main gives each step its own reservation.
// A current gate gets GATE_STEP_WRAP, runs as no job itself and gets no note.
func TestRunGateFallsBackForAnOldGate(t *testing.T) {
	const note = "rebase onto main to give each step its own reservation"
	for _, c := range []struct {
		name  string
		old   bool
		level string
		// want: the values that the stub must have seen (a leading "*" makes the value a suffix, a trailing "*" a
		// prefix); note: whether run-gate.sh prints the note.
		want map[string]string
		note bool
	}{
		{"old code gate runs in a test slot", true, "code",
			map[string]string{"wrap": "", "testslot": "1", "reserved": "testslot.*", "held": "testslot:*"}, true},
		{"old engine gate runs under benchlock", true, "engine",
			map[string]string{"wrap": "", "testslot": "", "reserved": "t-fallback.*", "held": "t-fallback:1073741824"}, true},
		{"current code gate runs its steps as jobs", false, "code",
			map[string]string{"wrap": "*/testslot.sh", "testslot": "", "reserved": "", "held": ""}, false},
		{"current engine gate runs its steps as jobs", false, "engine",
			map[string]string{"wrap": "*/benchlock.sh", "testslot": "", "reserved": "", "held": ""}, false},
	} {
		t.Run(c.name, func(t *testing.T) {
			r := newGoldenRepo(t)
			r.writeFile(filepath.Join("hack", "gate.sh"), gateEnvStub(c.old))
			// The reservation comes from the real plan of hack/memguard.sh (the stub plans the whole budget for
			// every job), so the held bytes show whether the declared SXIR_GATE_RESERVE_GB reached it; the
			// stub still wires the jobs.
			real, err := os.ReadFile(filepath.Join(moduleRoot, "hack", "memguard.sh"))
			if err != nil {
				t.Fatal(err)
			}
			stub, err := os.ReadFile(filepath.Join(r.work, "hack", "memguard.sh"))
			if err != nil {
				t.Fatal(err)
			}
			r.writeFile(filepath.Join("hack", "memguard-real.sh"), string(real))
			r.writeFile(filepath.Join("hack", "memguard-stub.sh"), string(stub))
			r.writeFile(filepath.Join("hack", "memguard.sh"), "#!/bin/sh\nd=$(dirname \"$0\")\n"+
				"if [ \"$1\" = plan ]; then exec bash \"$d/memguard-real.sh\" \"$@\"; fi\nexec sh \"$d/memguard-stub.sh\" \"$@\"\n")
			for _, f := range []string{"gate.sh", "memguard.sh"} {
				if err := os.Chmod(filepath.Join(r.work, "hack", f), 0o755); err != nil {
					t.Fatal(err)
				}
			}
			r.commit("Replace the gate")
			seen := filepath.Join(t.TempDir(), "seen")
			// An engine gate runs only in a landing train, which names itself in SXIR_TRAIN.
			out, err := r.runGate([]string{"GATE_TEST_SEEN=" + seen, "SXIR_GATE_RESERVE_GB=1", "SXIR_TRAIN=t"}, "-t", "t-fallback", "-b", "HEAD", c.level)
			if err != nil {
				t.Fatalf("run-gate.sh %s: %v\n%s", c.level, err, out)
			}
			if lb, err := os.ReadFile(filepath.Join(r.state, "gates", "t-fallback.log")); err == nil {
				out += "\n--- log\n" + string(lb)
			}
			b, err := os.ReadFile(seen)
			if err != nil {
				t.Fatalf("the gate did not run: %v\n%s", err, out)
			}
			got := map[string]string{}
			for _, l := range strings.Split(strings.TrimSpace(string(b)), "\n") {
				k, v, _ := strings.Cut(l, "=")
				got[k] = v
			}
			for k, w := range c.want {
				v, ok := got[k]
				match := v == w
				switch {
				case strings.HasPrefix(w, "*"):
					match = strings.HasSuffix(v, w[1:])
				case strings.HasSuffix(w, "*"):
					match = strings.HasPrefix(v, w[:len(w)-1])
				}
				if !ok || !match {
					t.Errorf("the gate saw %s=%q, want %q\n%s", k, v, w, out)
				}
			}
			if strings.Contains(out, note) != c.note {
				t.Errorf("note printed = %v, want %v:\n%s", !c.note, c.note, out)
			}
		})
	}
}
