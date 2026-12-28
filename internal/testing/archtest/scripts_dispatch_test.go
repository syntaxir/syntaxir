package archtest

import (
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"syntaxir.dev/sxir/internal/testing/childexec"
)

// The safety checks of the run queue (hack/memguard-lib.sh mg_res_admit): what refuses a released job, whatever the
// dispatcher decides. scripts_dispatch_long_test.go checks the scripts around them.

// TestAdmissionNamesWhyItRefuses checks each safety check with the reason it gives, which the dispatcher reads in
// queue-status.sh, and that a refused job leaves no reservation.
func TestAdmissionNamesWhyItRefuses(t *testing.T) {
	gb := func(n int) string { return strconv.Itoa(n * gbytes) }
	type holder struct{ bytes, threads, class string }
	cases := []struct {
		name           string
		holders        []holder
		window         bool
		class, res     string
		want, wantHead string // the whole answer, or its beginning
	}{
		{name: "an empty machine", class: "heavy", res: gb(8), want: "admitted cpu=4"},
		{name: "the memory is held", holders: []holder{{gb(30), "4", "heavy"}}, class: "heavy", res: gb(4),
			want: "refused: the reservations hold 30.00 GB of the 32.00 GB budget, and this job reserves 4.00 GB"},
		{name: "the memory fits exactly", holders: []holder{{gb(28), "4", "heavy"}}, class: "heavy", res: gb(4), want: "admitted cpu=4"},
		{name: "a light job has no room of its own", holders: []holder{{gb(32), "4", "heavy"}}, class: "light", res: gb(1),
			wantHead: "refused: the reservations hold 32.00 GB"},
		{name: "the threads are held", holders: []holder{{gb(1), "13", "heavy"}}, class: "light", res: gb(1),
			want: "refused: the reservations hold 13 of the 14 CPU threads, leaving 1, and this job needs at least 2"},
		{name: "an alone job beside a holder", holders: []holder{{gb(1), "1", "light"}}, class: "alone", res: gb(1),
			want: "refused: this job runs alone (alone), and 1 other jobs hold reservations"},
		{name: "an exclusive job beside a holder", holders: []holder{{gb(1), "1", "light"}}, class: "exclusive", res: gb(1),
			want: "refused: this job runs alone (exclusive), and 1 other jobs hold reservations"},
		{name: "a job beside an alone job", holders: []holder{{gb(1), "1", "alone"}}, class: "light", res: gb(1),
			wantHead: "refused: a job that runs alone holds the machine (pid "},
		{name: "a job beside an exclusive job", holders: []holder{{gb(1), "1", "exclusive"}}, class: "light", res: gb(1),
			wantHead: "refused: a job that runs alone holds the machine (pid "},
		{name: "a job in an open window", window: true, class: "light", res: gb(1),
			want: "refused: a measurement window is open (benchwindow.sh), and only a timed run starts in it"},
		{name: "an alone job in an open window", window: true, class: "alone", res: gb(1), wantHead: "refused: a measurement window is open"},
		{name: "a timed run in an open window", window: true, class: "exclusive", res: gb(1), want: "admitted cpu=4"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			mem, state := t.TempDir(), t.TempDir()
			for _, h := range c.holders {
				pid, start := liveJob(t)
				hold(t, mem, pid, start, h.bytes, h.threads, h.class)
			}
			if c.window {
				write(t, filepath.Join(state, "window"), "id=w owner=o start=1 until="+strconv.FormatInt(time.Now().Add(time.Hour).Unix(), 10)+" reason=test\n", 0o644)
			}
			got := admit(t, mem, admitParams{class: c.class, res: c.res, budget: gb(32), max: "4", total: "14", env: []string{"SXIR_AGENT_STATE=" + state}})
			if (c.want != "" && got != c.want) || !strings.HasPrefix(got, c.wantHead) {
				t.Errorf("got %q, want %q", got, c.want+c.wantHead)
			}
			held, _ := filepath.Glob(filepath.Join(mem, "reserve", "holders", "[0-9]*"))
			if strings.HasPrefix(got, "refused") && len(held) != len(c.holders) {
				t.Errorf("%d reservations after a refusal, want the %d there were: %v", len(held), len(c.holders), held)
			}
		})
	}
}

// TestJobsReleasedTogetherStayWithinTheBudget releases more jobs at once than fit, by memory, by threads and by a job
// that must run alone: each takes its reservation after the check of the others, so exactly those that fit start.
func TestJobsReleasedTogetherStayWithinTheBudget(t *testing.T) {
	needTools(t)
	const jobs = 8
	for _, c := range []struct {
		name, class, res, max, total string
		want                         int
	}{
		{"memory", "heavy", strconv.Itoa(16 * gbytes), "2", "100", 2},
		{"threads", "light", strconv.Itoa(gbytes), "4", "8", 2},
		{"alone", "exclusive", strconv.Itoa(gbytes), "2", "100", 1},
	} {
		t.Run(c.name, func(t *testing.T) {
			mem, state := t.TempDir(), t.TempDir()
			done, answers := filepath.Join(state, "done"), t.TempDir()
			lib, err := filepath.Abs(filepath.Join(moduleRoot, "hack", "memguard-lib.sh"))
			if err != nil {
				t.Fatal(err)
			}
			// One child starts every job: a child for each would wait for a slot of childexec.
			cmd := childexec.Command("bash", "-c", `for i in $(seq "$P_JOBS"); do bash -c "$P_SCRIPT" bash "$1" > "$P_OUT/$i" 2>&1 & done; wait`, "bash", lib)
			cmd.Env = admitEnv(mem, admitParams{class: c.class, res: c.res, budget: strconv.Itoa(32 * gbytes), max: c.max, total: c.total,
				env: []string{"SXIR_AGENT_STATE=" + state, "P_HOLD=" + done, "P_OUT=" + answers, "P_SCRIPT=" + admitScript, "P_JOBS=" + strconv.Itoa(jobs)}})
			if err := cmd.Start(); err != nil {
				t.Fatal(err)
			}
			// The admitted jobs hold their reservations until every job has answered.
			var out []string
			for begin := time.Now(); len(out) < jobs && time.Since(begin) < time.Minute; time.Sleep(20 * time.Millisecond) {
				out = nil
				for i := range jobs {
					if b, _ := os.ReadFile(filepath.Join(answers, strconv.Itoa(i+1))); strings.HasSuffix(string(b), "\n") {
						out = append(out, strings.TrimSpace(string(b)))
					}
				}
			}
			held, _ := filepath.Glob(filepath.Join(mem, "reserve", "holders", "[0-9]*"))
			if err := os.WriteFile(done, nil, 0o644); err != nil {
				t.Fatal(err)
			}
			if err := cmd.Wait(); err != nil {
				t.Error(err)
			}
			admitted := 0
			for _, o := range out {
				if strings.HasPrefix(o, "admitted ") {
					admitted++
				} else if !strings.HasPrefix(o, "refused: ") {
					t.Errorf("a job answered %q", o)
				}
			}
			if len(out) != jobs || admitted != c.want || len(held) != c.want {
				t.Errorf("%d of %d jobs answered, %d were admitted and %d hold reservations, want %d: %q", len(out), jobs, admitted, len(held), c.want, out)
			}
		})
	}
}
