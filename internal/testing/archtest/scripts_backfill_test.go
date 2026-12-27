package archtest

import (
	"fmt"
	"math/rand"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"
)

// Backfill past the barrier (hack/memguard-lib.sh mg_res_judge and mg_res_shadow): a job that fits passes the job
// that waits first in line when it cannot delay that job past its shadow time, the time by which the deadlines of
// the holders (reserve/times/<pid>) free what it needs.

// holdUntil writes a reservation of a live job, as hold does, with the times that its admission records: admitted
// now, its deadline in the given seconds from now. It returns the deadline.
func holdUntil(t *testing.T, mem, pid, start, bytes, threads, class string, in int64) int64 {
	t.Helper()
	holdAdmitted(t, mem, pid, start, bytes, threads, class, time.Now())
	now := time.Now().Unix()
	if err := os.MkdirAll(filepath.Join(mem, "reserve", "times"), 0o755); err != nil {
		t.Fatal(err)
	}
	write(t, filepath.Join(mem, "reserve", "times", pid), fmt.Sprintf("%d %d %s\n", now, now+in, start), 0o644)
	return now + in
}

// waitsFor records what the waiter pid needs: its memory (reserve/waitbytes) and threads (reserve/waitcpu).
func waitsFor(t *testing.T, mem, pid string, bytes int64, threads int) {
	t.Helper()
	for _, d := range []string{"waitbytes", "waitcpu"} {
		if err := os.MkdirAll(filepath.Join(mem, "reserve", d), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	write(t, filepath.Join(mem, "reserve", "waitbytes", pid), strconv.FormatInt(bytes, 10)+"\n", 0o644)
	write(t, filepath.Join(mem, "reserve", "waitcpu", pid), strconv.Itoa(threads)+"\n", 0o644)
}

// adopt hands the reservations of the jobs that admit ran (their shell has ended) to live processes, records and
// times alike, so that they hold as the jobs would. It returns the deadline of each new holder by its pid (0 for
// none).
func adopt(t *testing.T, mem string) map[string]int64 {
	t.Helper()
	d := filepath.Join(mem, "reserve")
	files, _ := filepath.Glob(filepath.Join(d, "holders", "*"))
	got := map[string]int64{}
	for _, f := range files {
		old := filepath.Base(f)
		if processLives(old) {
			continue
		}
		b, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		r := strings.SplitN(strings.TrimSpace(string(b)), " ", 6)
		if len(r) < 6 {
			t.Fatalf("holder record %s: %q", old, b)
		}
		pid, start := liveJob(t)
		write(t, filepath.Join(d, "holders", pid), strings.Join([]string{pid, r[1], r[2], r[3], r[4], start}, " ")+"\n", 0o644)
		var deadline int64
		if tb, err := os.ReadFile(filepath.Join(d, "times", old)); err == nil {
			tf := strings.SplitN(strings.TrimSpace(string(tb)), " ", 3)
			deadline, _ = strconv.ParseInt(tf[1], 10, 64)
			write(t, filepath.Join(d, "times", pid), tf[0]+" "+tf[1]+" "+start+"\n", 0o644)
		}
		_ = os.Remove(f)
		_ = os.Remove(filepath.Join(d, "times", old))
		got[pid] = deadline
	}
	return got
}

// end removes the reservation of a holder, as its job does when it ends.
func end(t *testing.T, mem, pid string) {
	t.Helper()
	for _, f := range []string{"holders", "times"} {
		if err := os.Remove(filepath.Join(mem, "reserve", f, pid)); err != nil && !os.IsNotExist(err) {
			t.Fatal(err)
		}
	}
}

// backfillLedger is the machine of the backfill tests: a 32 GiB budget and 14 threads, no reserves of the light
// jobs, a heavy holder of 20 GiB whose deadline is an hour away, and a heavy job first in line that needs 30 GiB and
// 2 threads, so that it can start only once the holder ends: its shadow time is the holder's deadline.
func backfillLedger(t *testing.T) (mem, holder, head string, shadow int64) {
	t.Helper()
	mem = t.TempDir()
	pid, start := liveJob(t)
	shadow = holdUntil(t, mem, pid, start, strconv.Itoa(20*gbytes), "2", "heavy", 3600)
	head, hstart := liveJob(t)
	barrierOf(t, mem, head, hstart, "heavy")
	waitsFor(t, mem, head, 30*gbytes, 2)
	return mem, pid, head, shadow
}

// job is a heavy job of the backfill tests: its memory in GiB and its time limit in seconds.
func job(gib, limit int) admitParams {
	return admitParams{class: "heavy", res: strconv.Itoa(gib * gbytes), budget: strconv.Itoa(32 * gbytes), max: "4", total: "14",
		env: []string{"P_TLIM=" + strconv.Itoa(limit)}}
}

// headTry is the job first in line trying again, once the holders it waited for have ended.
func headTry(t *testing.T, mem, head string) string {
	t.Helper()
	for _, d := range []string{"waiters", "waitbytes", "waitcpu"} {
		_ = os.Remove(filepath.Join(mem, "reserve", d, head))
	}
	// The job tries from a fresh shell, which takes the place of the waiter: the barrier named the waiter.
	_ = os.Remove(filepath.Join(mem, "reserve", "barrier"))
	first := admitParams{class: "heavy", res: strconv.Itoa(30 * gbytes), budget: strconv.Itoa(32 * gbytes), max: "2", total: "14", ownBarrier: true}
	return admit(t, mem, first)
}

// TestReserveBackfillsPastAHeadThatDoesNotFit checks the rule of the backfill: while the job first in line does
// not fit, a job that fits passes it when it ends before the shadow time, or when the job first in line still fits
// at the shadow time beside it; a job that would still hold what the first one needs then waits. The first job
// then starts at its shadow time, beside the jobs that passed it. The earlier copy of the library let at most 4 jobs
// pass and then held every job back, whatever room was free: the same job that the backfill admits is refused by it.
func TestReserveBackfillsPastAHeadThatDoesNotFit(t *testing.T) {
	mem, holder, head, _ := backfillLedger(t)
	// A job that ends long before the holder does overtakes the job first in line, however many passed it.
	if err := os.MkdirAll(filepath.Join(mem, "reserve"), 0o755); err != nil {
		t.Fatal(err)
	}
	write(t, filepath.Join(mem, "reserve", "barrier.state"), head+" heavy 999999\n", 0o644)
	write(t, filepath.Join(mem, "reserve", "barrier.passes"), head+" 4\n", 0o644)
	short := job(4, 600)
	if got := admit(t, mem, short); got != "admitted cpu=4" {
		t.Fatalf("a short job that fits beside a head that does not: got %q", got)
	}
	if got, want := barrierCount(mem), head+" heavy 5"; got != want {
		t.Errorf("the barrier after the pass is %q, want %q", got, want)
	}
	held := adopt(t, mem)
	// A job that would outlast the holder and leave no room for the job first in line waits.
	if got := admit(t, mem, job(4, 7200)); !strings.HasPrefix(got, "refused:") || !strings.Contains(got, "shadow time") {
		t.Errorf("a long job that would hold the head's room at its shadow time: got %q", got)
	}
	// A long job that leaves the job first in line room at its shadow time passes.
	if got := admit(t, mem, job(2, 7200)); got != "admitted cpu=4" {
		t.Errorf("a long job that fits beside the head at its shadow time: got %q", got)
	}
	for pid, d := range adopt(t, mem) {
		held[pid] = d
	}
	// The holder and the short job reach their deadlines and end; the long job that passed holds on. The job
	// first in line starts now, beside it.
	end(t, mem, holder)
	for pid, d := range held {
		if d < time.Now().Unix()+3000 {
			end(t, mem, pid)
		}
	}
	if got := headTry(t, mem, head); !strings.HasPrefix(got, "admitted") {
		t.Errorf("the job first in line at its shadow time, beside the job that passed it: got %q", got)
	}

	// The earlier copy, on the same machine with the same 4 passes counted, holds the short job back.
	old, _, ohead, _ := backfillLedger(t)
	write(t, filepath.Join(old, "reserve", "barrier.state"), ohead+" heavy 4\n", 0o644)
	earlier := short
	earlier.earlier = true
	if got := admit(t, old, earlier); !strings.HasPrefix(got, "refused:") || !strings.Contains(got, "passed it already") {
		t.Errorf("the earlier copy with the passes used up: got %q, want the refusal that left the room idle", got)
	}
}

// TestReserveBackfillsPastATrain checks the backfill past a landing train's job first in line (an arrival of a train,
// at most mg_train_last): a job passes it only by the backfill rule, so the room beside the train's large job is
// used while it waits for its holders, and it still starts at its shadow time. The cap on the passes
// (SXIR_MEM_BARRIER_BYPASS) does not apply, since no such pass can delay the train's job; with no shadow time known no
// job passes it (TestReserveLetsNoLanePassATrain). The earlier rule let no job pass a train's job at all, and left the
// rest of the machine idle for as long as each of its jobs waited.
func TestReserveBackfillsPastATrain(t *testing.T) {
	mem := t.TempDir()
	holder, start := liveJob(t)
	shadow := holdUntil(t, mem, holder, start, strconv.Itoa(20*gbytes), "2", "heavy", 3600)
	head, hstart := liveJob(t)
	waiterOf(t, mem, head, hstart, "heavy", 1)
	waitsFor(t, mem, head, 30*gbytes, 2)
	capped := func(p admitParams) admitParams {
		p.env = append(slices.Clone(p.env), "SXIR_MEM_BARRIER_BYPASS=0")
		return p
	}
	// A job that ends before the holder passes, however many passed already and whatever the cap.
	if got := admit(t, mem, capped(job(4, 600))); got != "admitted cpu=4" {
		t.Fatalf("a short job beside a train's job that does not fit: got %q", got)
	}
	if got, want := barrierCount(mem), head+" heavy 1"; got != want {
		t.Errorf("the barrier after the pass is %q, want %q", got, want)
	}
	held := adopt(t, mem)
	// A job that would still hold the train's room at its shadow time waits, with the shadow time in its reason.
	if got := admit(t, mem, job(4, 7200)); !strings.HasPrefix(got, "refused:") || !strings.Contains(got, "shadow time") {
		t.Errorf("a long job that would hold the train's room at its shadow time: got %q", got)
	}
	// A long job that leaves the train's job room at its shadow time passes.
	if got := admit(t, mem, capped(job(2, 7200))); got != "admitted cpu=4" {
		t.Errorf("a long job that fits beside the train's job at its shadow time: got %q", got)
	}
	for pid, d := range adopt(t, mem) {
		held[pid] = d
	}
	if got, want := barrierCount(mem), head+" heavy 2"; got != want {
		t.Errorf("the barrier after two passes is %q, want %q", got, want)
	}
	// The holder and the jobs that end by the shadow time end; the train's job starts beside the long one.
	end(t, mem, holder)
	for pid, d := range held {
		if d <= shadow {
			end(t, mem, pid)
		}
	}
	if got := headTry(t, mem, head); !strings.HasPrefix(got, "admitted") {
		t.Errorf("the train's job at its shadow time, beside the job that passed it: got %q", got)
	}
}

// TestReserveBackfillLeavesATrainItsPlan checks that a pass past a train's job first in line is judged against the
// threads of its plan (reserve/waittime), not the fewer it records as its need (reserve/waitcpu) as the first in
// line that may start with half its plan (SXIR_CPU_AT_PLAN=1): a job that would still hold threads at the train
// job's shadow time, so that it would start with fewer than its plan, waits; one that ends by then passes.
func TestReserveBackfillLeavesATrainItsPlan(t *testing.T) {
	mem := t.TempDir()
	holder, start := liveJob(t)
	holdUntil(t, mem, holder, start, strconv.Itoa(4*gbytes), "10", "heavy", 3600)
	head, hstart := liveJob(t)
	waiterOf(t, mem, head, hstart, "heavy", 1)
	waitsFor(t, mem, head, 4*gbytes, 6)
	write(t, filepath.Join(mem, "reserve", "waittime", head), "600 12 "+hstart+"\n", 0o644)
	if got := admit(t, mem, job(2, 28800)); !strings.HasPrefix(got, "refused:") || !strings.Contains(got, "threads of their plans") {
		t.Errorf("a long job that would take threads of the train job's plan at its shadow time: got %q", got)
	}
	if got := admit(t, mem, job(2, 600)); !strings.HasPrefix(got, "admitted") {
		t.Errorf("a short job that ends before the train job's shadow time: got %q", got)
	}
}

// TestReserveBackfillGuardsEveryTrainJob checks that a pass past a train's job first in line keeps every waiting job
// of a train from delay, not only the first: a job that outlives their shadow time passes only when it fits then
// beside all of them together. Before, a job that fitted beside the first one took the room of the second, which
// then waited for it.
func TestReserveBackfillGuardsEveryTrainJob(t *testing.T) {
	mem := t.TempDir()
	holder, start := liveJob(t)
	holdUntil(t, mem, holder, start, strconv.Itoa(24*gbytes), "2", "heavy", 600)
	first, fstart := liveJob(t)
	waiterOf(t, mem, first, fstart, "heavy", 1)
	waitsFor(t, mem, first, 16*gbytes, 2)
	second, sstart := liveJob(t)
	waiterOf(t, mem, second, sstart, "heavy", 2)
	waitsFor(t, mem, second, 10*gbytes, 2)
	if got := admit(t, mem, job(8, 28800)); !strings.HasPrefix(got, "refused:") || !strings.Contains(got, "need together") {
		t.Errorf("a long job that fits beside the first train job but not beside both: got %q", got)
	}
	if got := admit(t, mem, job(2, 28800)); !strings.HasPrefix(got, "admitted") {
		t.Errorf("a long job that fits beside both train jobs at their shadow time: got %q", got)
	}
	if got := admit(t, mem, job(8, 300)); !strings.HasPrefix(got, "admitted") {
		t.Errorf("a job that ends before the train jobs' shadow time: got %q", got)
	}
	// A job of a train that must run alone leaves no bound, and nothing passes.
	third, tstart := liveJob(t)
	waiterOf(t, mem, third, tstart, "alone", 3)
	if got := admit(t, mem, job(1, 60)); !strings.HasPrefix(got, "refused:") || !strings.Contains(got, "must run alone") {
		t.Errorf("a short job while a train's job that must run alone waits: got %q", got)
	}
}

// TestReserveRefusalBesideATrainsAloneJob checks the reason a job is refused when a train's job that must run alone
// (a rerun alone) is first in line: it must run alone, not a holder without a deadline, whose deadline is known here.
func TestReserveRefusalBesideATrainsAloneJob(t *testing.T) {
	mem := t.TempDir()
	holder, start := liveJob(t)
	holdUntil(t, mem, holder, start, strconv.Itoa(4*gbytes), "2", "heavy", 600)
	head, hstart := liveJob(t)
	waiterOf(t, mem, head, hstart, "alone", 1)
	waitsFor(t, mem, head, 32*gbytes, 14)
	if got := admit(t, mem, job(1, 60)); !strings.HasPrefix(got, "refused:") || !strings.Contains(got, "must run alone (alone)") {
		t.Errorf("a job behind a train's job that must run alone: got %q", got)
	}
}

// TestReserveBackfillKeepsTheShadowTime runs a stream of jobs of random sizes and limits past a job that waits first
// in line, admitting each that the rule lets pass, and checks that the stream fills the room the first job cannot use
// yet without delaying it: once the holders whose deadlines come by its first shadow time have ended, it starts,
// whatever passed it.
func TestReserveBackfillKeepsTheShadowTime(t *testing.T) {
	mem, holder, head, shadow := backfillLedger(t)
	rng := rand.New(rand.NewSource(1))
	held := map[string]int64{}
	admitted, refused := 0, 0
	for i := 0; i < 30; i++ {
		got := admit(t, mem, job(1+rng.Intn(6), 300+rng.Intn(10000)))
		switch {
		case strings.HasPrefix(got, "admitted"):
			admitted++
		case strings.HasPrefix(got, "refused:"):
			refused++
		default:
			t.Fatalf("job %d: %q", i, got)
		}
		for pid, d := range adopt(t, mem) {
			held[pid] = d
		}
		// Some of the jobs that passed end early, as most do, and leave room for more.
		if rng.Intn(3) == 0 {
			for pid := range held {
				end(t, mem, pid)
				delete(held, pid)
				break
			}
		}
	}
	if admitted < 5 || refused < 5 {
		t.Fatalf("the stream admitted %d and refused %d jobs; the test needs both", admitted, refused)
	}
	end(t, mem, holder)
	for pid, d := range held {
		if d <= shadow {
			end(t, mem, pid)
		}
	}
	if got := headTry(t, mem, head); !strings.HasPrefix(got, "admitted") {
		t.Errorf("the job first in line at its first shadow time, after %d jobs passed it: got %q", admitted, got)
	}
}

// TestReserveBackfillWithoutAShadowTime checks a job first in line that needs a holder without a deadline to end (a
// holder of an earlier copy, which records no times, or whose times are another process's, admitted longer ago than
// the longest limit of a plan, so that the deadline assumed for it has passed): no shadow time is known, and a job
// that fits passes, however long its limit; its own wait is then bounded by that holder.
func TestReserveBackfillWithoutAShadowTime(t *testing.T) {
	for _, times := range []string{"none", "another process's"} {
		mem := t.TempDir()
		pid, start := liveJob(t)
		hold(t, mem, pid, start, strconv.Itoa(20*gbytes), "2", "heavy")
		if times != "none" {
			if err := os.MkdirAll(filepath.Join(mem, "reserve", "times"), 0o755); err != nil {
				t.Fatal(err)
			}
			write(t, filepath.Join(mem, "reserve", "times", pid), fmt.Sprintf("1 %d Mon Jan  1 00:00:00 2001\n", time.Now().Unix()+60), 0o644)
		}
		head, hstart := liveJob(t)
		barrierOf(t, mem, head, hstart, "heavy")
		waitsFor(t, mem, head, 30*gbytes, 2)
		if got := admit(t, mem, job(4, 28800)); got != "admitted cpu=4" {
			t.Errorf("times %s: a long job beside a holder without a deadline: got %q", times, got)
		}
	}
}

// TestReserveBackfillAssumesTheDeadlineOfAnUndatedHolder checks a job first in line that needs a holder that records
// no deadline (one of an earlier copy, whose own watch keeps its limit) to end, admitted an hour ago: the holder counts
// as ending by its admission plus the longest limit of a plan (mg_res_assumed_end), which is the shadow time. A job
// that would still hold the room then is refused, one that ends by then passes, and a stream of jobs past it leaves
// the first job its start at that time, however many passed.
func TestReserveBackfillAssumesTheDeadlineOfAnUndatedHolder(t *testing.T) {
	mem := t.TempDir()
	holder, start := liveJob(t)
	admitted := time.Now().Add(-time.Hour)
	holdAdmitted(t, mem, holder, start, strconv.Itoa(20*gbytes), "2", "heavy", admitted)
	shadow := admitted.Unix() + 28800
	head, hstart := liveJob(t)
	barrierOf(t, mem, head, hstart, "heavy")
	waitsFor(t, mem, head, 30*gbytes, 2)
	got := admit(t, mem, job(4, 28800))
	if !strings.HasPrefix(got, "refused:") || !strings.Contains(got, "its shadow time") {
		t.Fatalf("a job that would hold the room past the assumed deadline: got %q", got)
	}
	m := regexp.MustCompile(`can start in (\d+)s`).FindStringSubmatch(got)
	if m == nil {
		t.Fatalf("a refusal without the shadow time: got %q", got)
	}
	if in, _ := strconv.ParseInt(m[1], 10, 64); in < shadow-time.Now().Unix()-5 || in > shadow-time.Now().Unix()+5 {
		t.Errorf("the shadow time is the holder's admission plus 8 hours, %ds from now: got %q", shadow-time.Now().Unix(), got)
	}
	if got := admit(t, mem, job(4, 600)); got != "admitted cpu=4" {
		t.Fatalf("a job that ends by the assumed deadline: got %q", got)
	}
	held := adopt(t, mem)
	rng := rand.New(rand.NewSource(1))
	passed, refused := 1, 1
	for i := 0; i < 30; i++ {
		got := admit(t, mem, job(1+rng.Intn(6), 300+rng.Intn(40000)))
		switch {
		case strings.HasPrefix(got, "admitted"):
			passed++
		case strings.HasPrefix(got, "refused:"):
			refused++
		default:
			t.Fatalf("job %d: %q", i, got)
		}
		for pid, d := range adopt(t, mem) {
			held[pid] = d
		}
		if rng.Intn(3) == 0 {
			for pid := range held {
				end(t, mem, pid)
				delete(held, pid)
				break
			}
		}
	}
	if passed < 5 || refused < 5 {
		t.Fatalf("the stream admitted %d and refused %d jobs; the test needs both", passed, refused)
	}
	end(t, mem, holder)
	for pid, d := range held {
		if d <= shadow {
			end(t, mem, pid)
		}
	}
	if got := headTry(t, mem, head); !strings.HasPrefix(got, "admitted") {
		t.Errorf("the job first in line at the assumed deadline, after %d jobs passed it: got %q", passed, got)
	}
}

// TestReserveBackfillAssumedDeadlineFreesItsSlot checks that the slot rule counts a holder that records no deadline
// as holding its queue slot until the deadline assumed for it, as the shadow time counts its memory: a job of the
// same lane that would hold a slot past the shadow time passes when the undated holder's slot is free by then.
func TestReserveBackfillAssumedDeadlineFreesItsSlot(t *testing.T) {
	mem := t.TempDir()
	hp, hs := slotHolder(t, mem, 1)
	holdAdmitted(t, mem, hp, hs, strconv.Itoa(20*gbytes), "2", "heavy", time.Now().Add(-time.Hour))
	head, hstart := liveJob(t)
	barrierOf(t, mem, head, hstart, "heavy")
	waitsFor(t, mem, head, 30*gbytes, 2)
	write(t, filepath.Join(mem, "reserve", "waitslot", head), "ts-heavy 2 "+hstart+"\n", 0o644)
	if got := admit(t, mem, withSlot(job(1, 36000), mem, "ts-heavy", "2")); got != "admitted cpu=4" {
		t.Errorf("a job of the head's lane beside an undated holder whose slot is free at the shadow time: got %q", got)
	}
}

// TestReserveBackfillKeepsAJobWithoutALimitUndated checks a holder of this copy whose times record no limit (the
// deadline 0): no deadline bounds it, and none is assumed for it, so the head that needs it to end has no shadow time.
func TestReserveBackfillKeepsAJobWithoutALimitUndated(t *testing.T) {
	mem := t.TempDir()
	pid, start := liveJob(t)
	holdAdmitted(t, mem, pid, start, strconv.Itoa(20*gbytes), "2", "heavy", time.Now())
	if err := os.MkdirAll(filepath.Join(mem, "reserve", "times"), 0o755); err != nil {
		t.Fatal(err)
	}
	write(t, filepath.Join(mem, "reserve", "times", pid), fmt.Sprintf("%d 0 %s\n", time.Now().Unix(), start), 0o644)
	head, hstart := liveJob(t)
	barrierOf(t, mem, head, hstart, "heavy")
	waitsFor(t, mem, head, 30*gbytes, 2)
	if got := admit(t, mem, job(4, 36000)); got != "admitted cpu=4" {
		t.Errorf("a long job beside a holder without a limit: got %q", got)
	}
}

// TestReserveBackfillGuardsAHeadThatFitsNow checks that a job first in line that fits now (it has not looked since
// the room freed) keeps its room: a later job passes only when both fit.
func TestReserveBackfillGuardsAHeadThatFitsNow(t *testing.T) {
	mem := t.TempDir()
	pid, start := liveJob(t)
	holdUntil(t, mem, pid, start, strconv.Itoa(4*gbytes), "2", "heavy", 3600)
	head, hstart := liveJob(t)
	barrierOf(t, mem, head, hstart, "heavy")
	waitsFor(t, mem, head, 24*gbytes, 2)
	if got := admit(t, mem, job(6, 60)); !strings.HasPrefix(got, "refused:") || !strings.Contains(got, "can start in 0s") {
		t.Errorf("a job that would take the room of a head that fits now: got %q", got)
	}
	if got := admit(t, mem, job(4, 60)); got != "admitted cpu=4" {
		t.Errorf("a job that fits beside a head that fits now: got %q", got)
	}
}

// TestReserveBackfillBesideTheEarlierCopy checks the current library beside the earlier one, which lanes on older
// commits run: the earlier copy lets no job pass a barrier that the current one keeps (its state holds more passes
// than any limit), however much room is free, so it never admits a job that the shadow time holds back; a reset of the
// state by the earlier copy, which sees a new barrier first, is undone at the next look of the current one; the
// earlier copy counts the holders of the current one, whose times it does not read, and removes none of them; and a
// holder of the earlier copy, which records no deadline, counts in the current one with the deadline assumed for it,
// its admission plus the longest limit of a plan, and with none once that has passed.
func TestReserveBackfillBesideTheEarlierCopy(t *testing.T) {
	mem, _, head, _ := backfillLedger(t)
	if got := admit(t, mem, job(4, 600)); got != "admitted cpu=4" {
		t.Fatalf("a short job past the head: got %q", got)
	}
	held := adopt(t, mem)
	earlier := job(1, 600)
	earlier.earlier = true
	if got := admit(t, mem, earlier); !strings.HasPrefix(got, "refused:") || !strings.Contains(got, "passed it already") {
		t.Errorf("the earlier copy's job past the current barrier: got %q", got)
	}
	for pid := range held {
		for _, f := range []string{"holders", "times"} {
			if _, err := os.Stat(filepath.Join(mem, "reserve", f, pid)); err != nil {
				t.Errorf("the earlier copy removed reserve/%s of a live holder of the current one: %v", f, err)
			}
		}
	}
	// The earlier copy counts that holder: 20 + 4 GiB are held, and 9 more do not fit in 32.
	big := job(9, 600)
	big.earlier = true
	if got := admit(t, mem, big); !strings.HasPrefix(got, "refused:") || !strings.Contains(got, "does not fit") {
		t.Errorf("the earlier copy's job past the held memory: got %q", got)
	}
	// The earlier copy resets the passes of a barrier it sees first; the current one restores them at its next look,
	// and the earlier copy then lets no job pass again.
	write(t, filepath.Join(mem, "reserve", "barrier.state"), head+" heavy 0\n", 0o644)
	if got := admit(t, mem, job(4, 7200)); !strings.HasPrefix(got, "refused:") {
		t.Errorf("a long job after the reset: got %q", got)
	}
	if got, want := barrierState(mem), head+" heavy 999999"; got != want {
		t.Errorf("the state after the current copy looked is %q, want %q", got, want)
	}
	if got := admit(t, mem, earlier); !strings.HasPrefix(got, "refused:") {
		t.Errorf("the earlier copy's job after the state was restored: got %q", got)
	}

	// A holder of the earlier copy records no deadline: the head that needs it to end has the assumed one as its
	// shadow time, and none once the holder outlives it.
	fresh := t.TempDir()
	first := job(20, 600)
	first.earlier = true
	if got := admit(t, fresh, first); got != "admitted cpu=4" {
		t.Fatalf("the earlier copy's job on an empty machine: got %q", got)
	}
	adopt(t, fresh)
	if m, _ := filepath.Glob(filepath.Join(fresh, "reserve", "times", "*")); len(m) != 0 {
		t.Fatalf("the earlier copy wrote times: %v", m)
	}
	h, hstart := liveJob(t)
	barrierOf(t, fresh, h, hstart, "heavy")
	waitsFor(t, fresh, h, 30*gbytes, 2)
	if got := admit(t, fresh, job(4, 36000)); !strings.HasPrefix(got, "refused:") || !strings.Contains(got, "its shadow time") {
		t.Errorf("a job past the assumed deadline of a holder of the earlier copy: got %q", got)
	}
	if got := admit(t, fresh, job(4, 600)); got != "admitted cpu=4" {
		t.Errorf("a job that ends by the assumed deadline of a holder of the earlier copy: got %q", got)
	}
	adopt(t, fresh)
	records, _ := filepath.Glob(filepath.Join(fresh, "reserve", "holders", "*"))
	at := time.Now().Add(-9 * time.Hour)
	for _, f := range records {
		if _, err := os.Stat(filepath.Join(fresh, "reserve", "times", filepath.Base(f))); err != nil {
			if err := os.Chtimes(f, at, at); err != nil {
				t.Fatal(err)
			}
		}
	}
	if got := admit(t, fresh, job(4, 28800)); got != "admitted cpu=4" {
		t.Errorf("a long job beside a holder of the earlier copy past its assumed deadline: got %q", got)
	}
}

// TestSlotCountsFollowTheCPUBudget checks the counts of the queues' slots: by default the most jobs of the class
// that the CPU admission of their reservations can let run at once, each with at least 2 threads (heavy jobs from
// the CPU budget less the light jobs' reserve of 2, light jobs from all of it), so that no slot holds back a job that
// its reservation would admit. testslot.sh writes its count to slots/count, and rewrites it when the budget changes;
// TESTSLOT_N, BENCHLOCK_SHARED and SXIR_LIGHT_SLOTS still set a count, and a TESTSLOT_N other than the shared count
// is refused before it queues.
func TestSlotCountsFollowTheCPUBudget(t *testing.T) {
	needTools(t)
	state := t.TempDir()
	base := slices.DeleteFunc(scriptEnv(t, state), func(kv string) bool { return strings.HasPrefix(kv, "SXIR_CPU_BUDGET=") })
	count := func() string {
		b, err := os.ReadFile(filepath.Join(state, "slots", "count"))
		if err != nil {
			t.Fatal(err)
		}
		return strings.TrimSpace(string(b))
	}
	run := func(env ...string) (string, error) {
		return runIn(t, state, append(slices.Clone(base), env...), "bash", scriptPath(t, "testslot.sh"), "true")
	}
	for _, c := range []struct{ budget, want string }{{"14", "6"}, {"6", "2"}, {"3", "1"}} {
		if out, err := run("SXIR_CPU_BUDGET=" + c.budget); err != nil {
			t.Fatalf("budget %s: %v\n%s", c.budget, err, out)
		}
		if got := count(); got != c.want {
			t.Errorf("budget %s: slots/count is %q, want %q", c.budget, got, c.want)
		}
	}
	// The count that callers of earlier copies read stays in count.earlier, from the first rewrite.
	if b, err := os.ReadFile(filepath.Join(state, "slots", "count.earlier")); err != nil || strings.TrimSpace(string(b)) != "6" {
		t.Errorf("slots/count.earlier: %q, %v; want the count before the first rewrite, 6", b, err)
	}
	// A job inside a reserved one has its own share as SXIR_CPU_BUDGET: it never rewrites the count.
	if out, err := run("SXIR_CPU_BUDGET=14", "SXIR_MEM_RESERVED=1"); err != nil {
		t.Fatalf("inside a reserved job: %v\n%s", err, out)
	}
	if got := count(); got != "1" {
		t.Errorf("inside a reserved job: slots/count is %q, want it kept at 1", got)
	}
	if out, err := run("SXIR_CPU_BUDGET=3", "TESTSLOT_N=4"); err == nil || !strings.Contains(out, "differs from the slot count 1") {
		t.Errorf("a TESTSLOT_N other than the shared count: %v\n%s", err, out)
	}
	// A count that cannot be computed fails the job and leaves the shared count as it was: an empty one would fail
	// every other caller.
	for _, env := range [][]string{{"SXIR_CPU_BUDGET=08"}, {"SXIR_CPU_COUNT=many"}} {
		if out, err := run(env...); err == nil {
			t.Errorf("%v: a count that cannot be computed: the job ran\n%s", env, out)
		}
		if got := count(); got != "1" {
			t.Errorf("%v: slots/count is %q, want it kept at 1", env, got)
		}
	}
	lib := scriptPath(t, "lib.sh")
	for _, c := range []struct {
		env  []string
		want string
	}{
		{[]string{"SXIR_CPU_BUDGET=14"}, "6 7"},
		{[]string{"SXIR_CPU_BUDGET=14", "SXIR_CPU_LIGHT_RESERVE=4"}, "5 7"},
		{[]string{"SXIR_CPU_BUDGET=14", "BENCHLOCK_SHARED=2", "SXIR_LIGHT_SLOTS=3"}, "2 3"},
		{[]string{"SXIR_CPU_BUDGET=1"}, "1 1"},
		// Inside a reserved job the budget is the job's share; the counts are the machine's (18 CPUs less 4).
		{[]string{"SXIR_CPU_BUDGET=4", "SXIR_MEM_RESERVED=1", "SXIR_CPU_COUNT=18"}, "6 7"},
	} {
		out, err := runIn(t, state, append(slices.Clone(base), c.env...), "bash", "-c",
			`. "$1"; echo "$(sxir_shared_slots) $(sxir_light_slots)"`, "bash", lib)
		if err != nil {
			t.Fatalf("%v: %v\n%s", c.env, err, out)
		}
		if got := strings.TrimSpace(out); got != c.want {
			t.Errorf("%v: the shared and light slots are %q, want %q", c.env, got, c.want)
		}
	}
}

// TestReserveBackfillPastAnOverrunDeadline checks a holder past its deadline that still runs (its watch stops it
// at its deadline): it counts as gone by the shadow time, which is now, so a job passes only when the job first in line
// fits beside it once that holder ends.
func TestReserveBackfillPastAnOverrunDeadline(t *testing.T) {
	mem := t.TempDir()
	pid, start := liveJob(t)
	holdUntil(t, mem, pid, start, strconv.Itoa(20*gbytes), "2", "heavy", -60)
	head, hstart := liveJob(t)
	barrierOf(t, mem, head, hstart, "heavy")
	waitsFor(t, mem, head, 30*gbytes, 2)
	if got := admit(t, mem, job(2, 7200)); got != "admitted cpu=4" {
		t.Errorf("a long job that leaves the head its room once the overrun holder ends: got %q", got)
	}
	adopt(t, mem)
	if got := admit(t, mem, job(1, 7200)); !strings.HasPrefix(got, "refused:") || !strings.Contains(got, "can start in 0s") {
		t.Errorf("a long job past the head's room: got %q", got)
	}
}

// TestReserveBackfillByThreads checks a shadow time set by threads: the job first in line needs 10 of the 12 threads
// of the heavy jobs, and a holder of 8 ends in an hour. A long job of 4 threads would leave it 8 then and waits; a short
// one passes, and so does a long one of 2.
func TestReserveBackfillByThreads(t *testing.T) {
	mem := t.TempDir()
	pid, start := liveJob(t)
	holdUntil(t, mem, pid, start, strconv.Itoa(gbytes), "8", "heavy", 3600)
	head, hstart := liveJob(t)
	barrierOf(t, mem, head, hstart, "heavy")
	waitsFor(t, mem, head, gbytes, 10)
	if got := admit(t, mem, job(1, 7200)); !strings.HasPrefix(got, "refused:") || !strings.Contains(got, "shadow time") {
		t.Errorf("a long job of 4 threads: got %q", got)
	}
	if got := admit(t, mem, job(1, 600)); got != "admitted cpu=4" {
		t.Errorf("a short job of 4 threads: got %q", got)
	}
	adopt(t, mem)
	narrow := job(1, 7200)
	narrow.max = "2"
	if got := admit(t, mem, narrow); !strings.HasPrefix(got, "refused:") {
		t.Errorf("a long job of 2 threads with no thread free: got %q", got)
	}
	fresh := t.TempDir()
	p2, s2 := liveJob(t)
	holdUntil(t, fresh, p2, s2, strconv.Itoa(gbytes), "8", "heavy", 3600)
	h2, hs2 := liveJob(t)
	barrierOf(t, fresh, h2, hs2, "heavy")
	waitsFor(t, fresh, h2, gbytes, 10)
	if got := admit(t, fresh, narrow); got != "admitted cpu=2" {
		t.Errorf("a long job of 2 threads that leaves the head its 10: got %q", got)
	}
}

// TestReserveBackfillPastALightHead checks a light job first in line (it fits in no reserve: it needs 20 GiB beside a
// heavy holder of 14 that ends in an hour): heavy jobs pass it when it still fits beside them at its shadow time, or
// when they end by then.
func TestReserveBackfillPastALightHead(t *testing.T) {
	mem := t.TempDir()
	pid, start := liveJob(t)
	holdUntil(t, mem, pid, start, strconv.Itoa(14*gbytes), "2", "heavy", 3600)
	head, hstart := liveJob(t)
	barrierOf(t, mem, head, hstart, "light")
	waitsFor(t, mem, head, 20*gbytes, 2)
	if got := admit(t, mem, job(10, 7200)); got != "admitted cpu=4" {
		t.Errorf("a long heavy job that leaves the light head its 20 GiB at its shadow time: got %q", got)
	}
	adopt(t, mem)
	if got := admit(t, mem, job(8, 7200)); !strings.HasPrefix(got, "refused:") || !strings.Contains(got, "shadow time") {
		t.Errorf("a long heavy job past the light head's room: got %q", got)
	}
	if got := admit(t, mem, job(8, 600)); got != "admitted cpu=4" {
		t.Errorf("a short heavy job: got %q", got)
	}
}

// TestReserveAtPlanHeadUnderBackfill checks a job first in line that waits for the threads of its plan
// (SXIR_CPU_AT_PLAN=1) with no cap on the passes: once no heavy waiter that waits would be admitted, because it fits
// in none of the free threads or the backfill rule refuses it, no job will take them, and it starts with them (at
// least half its plan) instead of leaving them idle. A waiter that the rule admits, or one of an earlier copy, which
// records no time, may take them, and the head waits for its plan.
func TestReserveAtPlanHeadUnderBackfill(t *testing.T) {
	const past = "Mon Jan  1 00:00:00 2024"
	for _, c := range []struct {
		name string
		// need is the threads the waiter needs; times is its record of reserve/waittime ("" for none), of another
		// process of its pid when stale; slot puts the waiter in the head's lane of 2 test slots, one of them held past
		// the head's shadow time, and otherLane puts it in the shared lane of benchlock.sh beside a head of that test
		// slot lane; noShadow makes the holder of the head's threads one without a deadline, so that the head has no
		// shadow time (the slot's holder then has a deadline, as only those count without one).
		need        int
		times       string
		slot, stale bool
		otherLane   bool
		noShadow    bool
		waived      bool
	}{
		{name: "a waiter that fits in none of the threads", need: 8, waived: true},
		{name: "a waiter that would hold the head's threads at its shadow time", need: 2, times: "7200 4", waived: true},
		{name: "a waiter without a limit", need: 2, times: "none 4", waived: true},
		{name: "a waiter that would take the head's last slot at its shadow time", need: 2, times: "7200 2", slot: true, waived: true},
		{name: "a waiter that would take the head's last slot without a shadow time", need: 2, times: "7200 2", slot: true, noShadow: true, waived: true},
		{name: "a waiter of another lane without a shadow time", need: 2, times: "7200 2", otherLane: true, noShadow: true},
		{name: "a waiter that ends by the head's shadow time", need: 2, times: "600 4"},
		{name: "a waiter that leaves the head its threads at its shadow time", need: 2, times: "7200 2"},
		{name: "a waiter of an earlier copy", need: 2},
		{name: "a waiter whose time record is another process's", need: 2, times: "7200 4", stale: true},
	} {
		t.Run(c.name, func(t *testing.T) {
			mem := t.TempDir()
			pid, start := liveJob(t)
			if c.noShadow {
				hold(t, mem, pid, start, strconv.Itoa(gbytes), "4", "heavy")
			} else {
				holdUntil(t, mem, pid, start, strconv.Itoa(gbytes), "6", "heavy", 3600)
			}
			w, ws := liveJob(t)
			waiterOf(t, mem, w, ws, "heavy", 1002)
			waitsFor(t, mem, w, gbytes, c.need)
			if c.times != "" {
				ts := ws
				if c.stale {
					ts = past
				}
				write(t, filepath.Join(mem, "reserve", "waittime", w), c.times+" "+ts+"\n", 0o644)
			}
			head := admitParams{class: "heavy", res: strconv.Itoa(gbytes), budget: strconv.Itoa(32 * gbytes), max: "10", total: "14",
				ownBarrier: true, env: []string{"P_AT_PLAN=1"}}
			if c.slot || c.noShadow {
				sp, ss := slotHolder(t, mem, 1)
				if c.noShadow {
					holdUntil(t, mem, sp, ss, strconv.Itoa(gbytes), "2", "heavy", 3600)
				}
			}
			if c.slot || c.otherLane {
				lane := "ts-heavy"
				if c.otherLane {
					lane = "bl-shared"
				}
				write(t, filepath.Join(mem, "reserve", "waitslot", w), lane+" 2 "+ws+"\n", 0o644)
				head = withSlot(head, mem, "ts-heavy", "2")
			}
			got := admit(t, mem, head)
			if c.waived && (!strings.HasSuffix(got, "\nadmitted cpu=6") || !strings.Contains(got, "starts with 6 of the 10 threads")) {
				t.Errorf("an at-plan head with 6 of its 10 threads free: got %q, want it to start with them", got)
			}
			if !c.waived && (!strings.HasPrefix(got, "refused:") || !strings.Contains(got, "the threads of its plan")) {
				t.Errorf("an at-plan head with 6 of its 10 threads free: got %q, want it to wait for its plan", got)
			}
		})
	}
}

// TestReserveBackfillKeepsTheSlotOfAnUnreadHead checks a head of an earlier copy whose command cannot be read (ps
// fails): it keeps the slot of the lane of the job that would pass it, and the answer is not kept, so that once ps
// reads its command (benchlock.sh, another lane) the job passes it.
func TestReserveBackfillKeepsTheSlotOfAnUnreadHead(t *testing.T) {
	needTools(t)
	mem := t.TempDir()
	pid, start := liveJob(t)
	holdUntil(t, mem, pid, start, strconv.Itoa(20*gbytes), "2", "heavy", 3600)
	head, hstart := namedJob(t, "bash /x/.agents/scripts/benchlock.sh t x")
	barrierOf(t, mem, head, hstart, "heavy")
	waitsFor(t, mem, head, 20*gbytes, 2)
	real, err := exec.LookPath("ps")
	if err != nil {
		t.Fatal(err)
	}
	bin := t.TempDir()
	fail := filepath.Join(bin, "fail")
	write(t, filepath.Join(bin, "ps"), fmt.Sprintf("#!/bin/sh\ncase \"$*\" in *command=*) [ ! -e '%s' ] || exit 1 ;; esac\nexec '%s' \"$@\"\n", fail, real), 0o755)
	env := []string{"PATH=" + bin + ":" + os.Getenv("PATH"), "FAILPS=" + fail, "P_RES=" + strconv.Itoa(gbytes)}
	got := libRun(t, mem, env, `mg_slot_lane=ts-heavy mg_slot_n=6 mg_time_limit=7200
: > "$FAILPS"
if mg_res_try; then echo admitted; else echo refused; fi
rm -f "$FAILPS"
if mg_res_try; then echo admitted; else echo refused; fi`)
	if want := "refused\nadmitted"; got != want {
		t.Errorf("a job past a head whose command ps cannot read, then can: got %q, want %q", got, want)
	}
}

// TestReserveHeldLookFollowsANewHead checks the look of a held waiter (mg_res_held) when the job first in line changes:
// it judges the new head with the slot that the head records (reserve/waitslot), which names the head's process by
// its start, and not with the defaults of an earlier copy. A light job of the light test slots, which would still hold
// its slot at the head's shadow time, is held behind a head that needs the one slot it counts, and passes the next
// head, which counts 2 slots of which none is held.
func TestReserveHeldLookFollowsANewHead(t *testing.T) {
	needTools(t)
	mem := t.TempDir()
	pid, start := liveJob(t)
	holdUntil(t, mem, pid, start, strconv.Itoa(14*gbytes), "2", "heavy", 3600)
	h1, s1 := liveJob(t)
	waiterOf(t, mem, h1, s1, "light", 1001)
	waitsFor(t, mem, h1, 20*gbytes, 2)
	write(t, filepath.Join(mem, "reserve", "waitslot", h1), "ts-light 1 "+s1+"\n", 0o644)
	// The new head is a waiter of testslot.sh, so that its script names the light lane of 1 slot when its record is
	// not taken as its own; its start differs from the first head's, as the look tells them by it.
	var h2, s2 string
	for {
		h2, s2 = namedJob(t, "bash /x/.agents/scripts/testslot.sh go test")
		if s2 != s1 {
			break
		}
		time.Sleep(200 * time.Millisecond)
	}
	got := libRun(t, mem, []string{"P_CLASS=light", "P_RES=" + strconv.Itoa(gbytes), "H1=" + h1, "H2=" + h2, "S2=" + s2}, `mg_slot_lane=ts-light mg_slot_n=2 mg_time_limit=7200
printf '%s %s %s %s\n' $$ 1010 light "$(mg_lstart $$)" > "$d/waiters/$$"
if mg_res_try; then echo admitted; else echo refused; fi
mg_res_refused=1 mg_look_try=$SECONDS
if mg_res_held; then echo held; else echo try; fi
rm -f "$d/waiters/$H1" "$d/waitbytes/$H1" "$d/waitcpu/$H1" "$d/waitslot/$H1"
printf '%s %s %s %s\n' "$H2" 1002 light "$S2" > "$d/waiters/$H2"
printf '%s\n' 21474836480 > "$d/waitbytes/$H2"
printf '%s\n' 2 > "$d/waitcpu/$H2"
printf 'ts-light 2 %s\n' "$S2" > "$d/waitslot/$H2"
printf '%s %s\n' "$H2" "$S2" > "$d/barrier"
printf '%s light 999999\n' "$H2" > "$d/barrier.state"
printf '%s 0\n' "$H2" > "$d/barrier.passes"
if mg_res_held; then echo held; else echo try; fi
if mg_res_try; then echo admitted; else echo "refused: $mg_res_why"; fi`)
	if want := "refused\nheld\ntry\nadmitted"; got != want {
		t.Errorf("a light job behind a head of one light slot, then behind a head of 2: got %q, want %q", got, want)
	}
}

// TestReserveHeldLookGuardsEveryTrainJob checks that the look of a held waiter (mg_res_held) reads the processes of
// every waiter, not of the job first in line alone, so that the guard of a train's jobs sees them all at every look:
// a job of 10 GiB that would pass the train's first job, but not its second, which runs now, stays held look after
// look rather than falling through to a try under the lock.
func TestReserveHeldLookGuardsEveryTrainJob(t *testing.T) {
	needTools(t)
	mem := t.TempDir()
	pid, start := liveJob(t)
	holdUntil(t, mem, pid, start, strconv.Itoa(16*gbytes), "2", "heavy", 3600)
	for i, w := range []int64{20, 8} {
		p, ps := liveJob(t)
		waiterOf(t, mem, p, ps, "heavy", i+1)
		waitsFor(t, mem, p, w*gbytes, 2)
		write(t, filepath.Join(mem, "reserve", "waittime", p), "7200 2 "+ps+"\n", 0o644)
	}
	got := libRun(t, mem, []string{"P_RES=" + strconv.Itoa(10*gbytes)}, `mg_time_limit=7200
printf '%s %s %s %s\n' $$ 1010 heavy "$(mg_lstart $$)" > "$d/waiters/$$"
if mg_res_try; then echo admitted; else echo refused; fi
mg_res_refused=1 mg_look_try=$SECONDS
for i in 1 2 3; do if mg_res_held; then echo held; else echo try; fi; done`)
	if want := "refused\nheld\nheld\nheld"; got != want {
		t.Errorf("a job held behind two train jobs, looked at three times: got %q, want %q", got, want)
	}
}

// slotHolder records a live job in the test slot i of the agent state of mem, as testslot.sh does.
func slotHolder(t *testing.T, mem string, i int) (string, string) {
	t.Helper()
	pid, start := liveJob(t)
	d := filepath.Join(mem, "agent", "slots", strconv.Itoa(i))
	if err := os.MkdirAll(d, 0o755); err != nil {
		t.Fatal(err)
	}
	write(t, filepath.Join(d, "pid"), pid+"\n", 0o644)
	write(t, d+".start", pid+" "+start+"\n", 0o644)
	return pid, start
}

// TestReserveBackfillKeepsATrainHeadsSlot checks the queue slot of a train's job first in line: a job that passes it
// is judged at the train job's start, so one that ends before then passes though the slots are short now, and one
// that would still hold a slot then, when another holder of the lane still holds one, waits.
func TestReserveBackfillKeepsATrainHeadsSlot(t *testing.T) {
	mem := t.TempDir()
	hp, hs := slotHolder(t, mem, 1)
	holdUntil(t, mem, hp, hs, strconv.Itoa(20*gbytes), "2", "heavy", 3600)
	op, ostart := slotHolder(t, mem, 2)
	holdUntil(t, mem, op, ostart, strconv.Itoa(gbytes), "2", "heavy", 7200)
	head, hstart := liveJob(t)
	waiterOf(t, mem, head, hstart, "heavy", 1)
	waitsFor(t, mem, head, 30*gbytes, 2)
	write(t, filepath.Join(mem, "reserve", "waittime", head), "3600 2 "+hstart+"\n", 0o644)
	write(t, filepath.Join(mem, "reserve", "waitslot", head), "ts-heavy 2 "+hstart+"\n", 0o644)
	if got := admit(t, mem, withSlot(job(1, 60), mem, "ts-heavy", "2")); !strings.HasPrefix(got, "admitted") {
		t.Errorf("a job of the lane that ends before the train job's start: got %q", got)
	}
	if got := admit(t, mem, withSlot(job(1, 28800), mem, "ts-heavy", "2")); !strings.HasPrefix(got, "refused:") || !strings.Contains(got, "or a slot") {
		t.Errorf("a long job that would hold the train job's slot at its start: got %q", got)
	}
}

// TestReserveBackfillPlansTrainJobsInTurn checks that the starts of the waiting jobs of a train are planned in arrival
// order: two jobs of 30 GiB beside a heavy budget of 40 GiB cannot run together, so the second starts when the first
// ends, and a long job of 2 GiB that fits beside each of them in turn passes; one of 12 GiB, which fits beside neither,
// waits.
func TestReserveBackfillPlansTrainJobsInTurn(t *testing.T) {
	mem := t.TempDir()
	holder, start := liveJob(t)
	holdUntil(t, mem, holder, start, strconv.Itoa(20*gbytes), "2", "heavy", 600)
	for i := 1; i <= 2; i++ {
		w, ws := liveJob(t)
		waiterOf(t, mem, w, ws, "heavy", i)
		waitsFor(t, mem, w, 30*gbytes, 2)
		write(t, filepath.Join(mem, "reserve", "waittime", w), "3600 2 "+ws+"\n", 0o644)
	}
	at := func(gib, limit int) admitParams {
		p := job(gib, limit)
		p.budget = strconv.Itoa(40 * gbytes)
		return p
	}
	if got := admit(t, mem, at(2, 28800)); !strings.HasPrefix(got, "admitted") {
		t.Errorf("a long job of 2 GiB beside two train jobs of 30 GiB in turn: got %q", got)
	}
	if got := admit(t, mem, at(12, 28800)); !strings.HasPrefix(got, "refused:") || !strings.Contains(got, "in arrival order") {
		t.Errorf("a long job of 12 GiB, which fits beside neither train job: got %q", got)
	}
}

// TestReserveBackfillKeepsALaterTrainJobsGap checks that a train's later job, which fits in a gap before an earlier
// one can start, is planned in that gap, as the queue lets it backfill there, and is guarded there: with 32 GiB,
// holders of 20 GiB (an hour) and 8 GiB (ten minutes), the first train job (30 GiB) starts in an hour,
// and the second (11 GiB for ten minutes) in ten minutes. A long job of 2 GiB would delay the second by its eight
// hours and is refused; a short one that ends before then passes.
func TestReserveBackfillKeepsALaterTrainJobsGap(t *testing.T) {
	mem := t.TempDir()
	h1, h1start := liveJob(t)
	holdUntil(t, mem, h1, h1start, strconv.Itoa(20*gbytes), "2", "heavy", 3600)
	h2, h2start := liveJob(t)
	holdUntil(t, mem, h2, h2start, strconv.Itoa(8*gbytes), "2", "heavy", 600)
	for i, w := range []struct{ gib, left int }{{30, 3600}, {11, 600}} {
		p, ps := liveJob(t)
		waiterOf(t, mem, p, ps, "heavy", i+1)
		waitsFor(t, mem, p, int64(w.gib)*gbytes, 2)
		write(t, filepath.Join(mem, "reserve", "waittime", p), fmt.Sprintf("%d 2 %s\n", w.left, ps), 0o644)
	}
	at := func(gib, limit int) admitParams {
		p := job(gib, limit)
		p.budget = strconv.Itoa(32 * gbytes)
		return p
	}
	if got := admit(t, mem, at(2, 28800)); !strings.HasPrefix(got, "refused:") {
		t.Errorf("a long job of 2 GiB, which would delay the second train job in its gap: got %q", got)
	}
	if got := admit(t, mem, at(2, 300)); !strings.HasPrefix(got, "admitted") {
		t.Errorf("a short job of 2 GiB, which ends before the second train job starts: got %q", got)
	}
}

// TestReserveBackfillGuardsATrainJobAcrossAnEarlierStart checks the two rules of the plan of a train's later job
// that runs across the start of an earlier one: with 32 GiB, a holder of 20 GiB for an hour, and a first train job of
// 24 GiB that starts when it ends, a second train job with two hours left is planned now only when it keeps fitting at
// the first one's start, and a job that passes is judged beside every planned job that runs at each start. A second
// job of 5 GiB is planned now and runs across the first one's start, so a long passer of 5 GiB, which would not fit
// beside both then (24 + 5 + 5 > 32), is refused. A second job of 10 GiB would delay the first (24 + 10 > 32), so it is
// planned after the first one ends, and the same passer, which fits beside the first, is admitted.
func TestReserveBackfillGuardsATrainJobAcrossAnEarlierStart(t *testing.T) {
	for _, c := range []struct {
		name   string
		second int // GiB
		want   string
	}{
		{name: "the second runs across the first one's start", second: 5, want: "refused:"},
		{name: "the second is planned after the first", second: 10, want: "admitted"},
	} {
		t.Run(c.name, func(t *testing.T) {
			mem := t.TempDir()
			h, hs := liveJob(t)
			holdUntil(t, mem, h, hs, strconv.Itoa(20*gbytes), "2", "heavy", 3600)
			for i, w := range []struct{ gib, left int }{{24, 3600}, {c.second, 7200}} {
				p, ps := liveJob(t)
				waiterOf(t, mem, p, ps, "heavy", i+1)
				waitsFor(t, mem, p, int64(w.gib)*gbytes, 2)
				write(t, filepath.Join(mem, "reserve", "waittime", p), fmt.Sprintf("%d 2 %s\n", w.left, ps), 0o644)
			}
			p := job(5, 28800)
			p.budget = strconv.Itoa(32 * gbytes)
			if got := admit(t, mem, p); !strings.HasPrefix(got, c.want) {
				t.Errorf("a long job of 5 GiB: got %q, want %s", got, c.want)
			}
		})
	}
}

// TestReserveTrainJobGuardsOnlyEarlierOnes checks that a train's job guards only the train jobs that came before it,
// in both directions: the second of three, which fits beside the first at its start, is not held back by the third;
// the third, which does not fit beside the first two then, waits for them.
func TestReserveTrainJobGuardsOnlyEarlierOnes(t *testing.T) {
	mem := t.TempDir()
	holder, start := liveJob(t)
	holdUntil(t, mem, holder, start, strconv.Itoa(20*gbytes), "2", "heavy", 600)
	first, fstart := liveJob(t)
	waiterOf(t, mem, first, fstart, "heavy", 1)
	waitsFor(t, mem, first, 20*gbytes, 2)
	third, tstart := liveJob(t)
	waiterOf(t, mem, third, tstart, "heavy", 3)
	waitsFor(t, mem, third, 10*gbytes, 2)
	second := job(8, 7200)
	second.env = append(second.env, "P_WAITER=2")
	if got := admit(t, mem, second); !strings.HasPrefix(got, "admitted") {
		t.Errorf("the second train job, behind the first only: got %q", got)
	}
	// The other direction: the second waits, and the third looks.
	mem = t.TempDir()
	holder, start = liveJob(t)
	holdUntil(t, mem, holder, start, strconv.Itoa(20*gbytes), "2", "heavy", 600)
	first, fstart = liveJob(t)
	waiterOf(t, mem, first, fstart, "heavy", 1)
	waitsFor(t, mem, first, 20*gbytes, 2)
	w2, w2start := liveJob(t)
	waiterOf(t, mem, w2, w2start, "heavy", 2)
	waitsFor(t, mem, w2, 8*gbytes, 2)
	look := job(10, 7200)
	look.env = append(look.env, "P_WAITER=3")
	if got := admit(t, mem, look); !strings.HasPrefix(got, "refused:") || !strings.Contains(got, "in arrival order") {
		t.Errorf("the third train job, behind the first two: got %q", got)
	}
}

// TestReserveTrainGuardSkipsAStoppedWaiter checks that a stopped waiter of a train is out of the guard while it stays
// stopped, as it is out of the order: a train's job that must run alone and is stopped holds no pass back.
func TestReserveTrainGuardSkipsAStoppedWaiter(t *testing.T) {
	mem := t.TempDir()
	holder, start := liveJob(t)
	holdUntil(t, mem, holder, start, strconv.Itoa(20*gbytes), "2", "heavy", 600)
	head, hstart := liveJob(t)
	waiterOf(t, mem, head, hstart, "heavy", 1)
	waitsFor(t, mem, head, 20*gbytes, 2)
	cmd := exec.Command("sleep", "600")
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = cmd.Process.Kill(); _ = cmd.Wait() })
	pid := strconv.Itoa(cmd.Process.Pid)
	out, err := exec.Command("ps", "-o", "lstart=", "-p", pid).Output()
	if err != nil {
		t.Fatal(err)
	}
	waiterOf(t, mem, pid, strings.TrimSpace(string(out)), "alone", 2)
	if got := admit(t, mem, job(2, 60)); !strings.HasPrefix(got, "refused:") || !strings.Contains(got, "must run alone") {
		t.Fatalf("a job while a train's job that must run alone waits: got %q", got)
	}
	if err := cmd.Process.Signal(syscall.SIGSTOP); err != nil {
		t.Fatal(err)
	}
	for begin := time.Now(); ; time.Sleep(20 * time.Millisecond) {
		st, _ := exec.Command("ps", "-o", "stat=", "-p", pid).Output()
		if strings.HasPrefix(strings.TrimSpace(string(st)), "T") {
			break
		}
		if time.Since(begin) > 10*time.Second {
			t.Fatalf("the waiter never stopped: %q", st)
		}
	}
	if got := admit(t, mem, job(2, 60)); !strings.HasPrefix(got, "admitted") {
		t.Errorf("a job while that train job is stopped: got %q", got)
	}
}

// TestReserveBackfillKeepsTheHeadsSlot checks the slots of the queues in the backfill: a job that passes the job first
// in line may not take the slot of its lane that the job first in line needs at its shadow time. The job first in line
// records its lane and count (reserve/waitslot); a waiter of an earlier copy records none, and the lane of its script
// counts with the count that those copies read (slots/count.earlier).
func TestReserveBackfillKeepsTheHeadsSlot(t *testing.T) {
	// A head of this copy that needs one of the 2 test slots, one of them held for an hour.
	mem := t.TempDir()
	hp, hs := slotHolder(t, mem, 1)
	holdUntil(t, mem, hp, hs, strconv.Itoa(4*gbytes), "2", "heavy", 3600)
	head, hstart := liveJob(t)
	barrierOf(t, mem, head, hstart, "heavy")
	waitsFor(t, mem, head, 4*gbytes, 2)
	write(t, filepath.Join(mem, "reserve", "waitslot", head), "ts-heavy 2 "+hstart+"\n", 0o644)
	if got := admit(t, mem, withSlot(job(1, 7200), mem, "ts-heavy", "2")); !strings.HasPrefix(got, "refused:") || !strings.Contains(got, "slots of the ts-heavy lane") {
		t.Errorf("a job that would take the head's last test slot: got %q", got)
	}
	if got := admit(t, mem, withSlot(job(1, 7200), mem, "bl-shared", "6")); got != "admitted cpu=4" {
		t.Errorf("a job in another lane: got %q", got)
	}
	// The record of another process of the pid (an earlier copy leaves a dead waiter's behind) does not count: the
	// head is then of no queue script.
	write(t, filepath.Join(mem, "reserve", "waitslot", head), "ts-heavy 2 Mon Jan  1 00:00:00 2024\n", 0o644)
	if got := admit(t, mem, withSlot(job(1, 7200), mem, "ts-heavy", "2")); got != "admitted cpu=4" {
		t.Errorf("a waitslot record of another process of the head's pid: got %q", got)
	}

	// A head of an earlier copy of testslot.sh, which counted the 3 slots of slots/count before it was rewritten.
	for _, c := range []struct {
		held int
		want string
	}{{2, "refused:"}, {1, "admitted"}} {
		mem := t.TempDir()
		for i := 1; i <= c.held; i++ {
			slotHolder(t, mem, i)
		}
		write(t, filepath.Join(mem, "agent", "slots", "count.earlier"), "3\n", 0o644)
		write(t, filepath.Join(mem, "agent", "slots", "count"), "6\n", 0o644)
		opid, ostart := namedJob(t, "testslot.sh")
		pid, start := liveJob(t)
		holdUntil(t, mem, pid, start, strconv.Itoa(20*gbytes), "2", "heavy", 3600)
		barrierOf(t, mem, opid, ostart, "heavy")
		waitsFor(t, mem, opid, 4*gbytes, 2)
		if got := admit(t, mem, withSlot(job(1, 7200), mem, "ts-heavy", "6")); !strings.HasPrefix(got, c.want) {
			t.Errorf("%d of the 3 slots of an earlier head held: got %q, want %s", c.held, got, c.want)
		}
	}
}

// withSlot gives a job of the backfill tests the slot lane LANE of N slots of its queue, with the agent state of mem.
func withSlot(p admitParams, mem, lane, n string) admitParams {
	p.env = append(slices.Clone(p.env), "P_SLOT_LANE="+lane, "P_SLOT_N="+n, "SXIR_AGENT_STATE="+filepath.Join(mem, "agent"))
	return p
}

// namedJob starts a process whose command (ps command) is the words of name, as an earlier copy's script shows, and
// returns its pid and start time.
func namedJob(t *testing.T, name string) (string, string) {
	t.Helper()
	cmd := exec.Command("bash", "-c", `exec -a "$0" sleep 600`, name)
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = cmd.Process.Kill(); _ = cmd.Wait() })
	pid := strconv.Itoa(cmd.Process.Pid)
	for begin := time.Now(); time.Since(begin) < 10*time.Second; time.Sleep(20 * time.Millisecond) {
		out, _ := exec.Command("ps", "-o", "command=", "-p", pid).Output()
		if strings.HasPrefix(strings.TrimSpace(string(out)), name) {
			st, err := exec.Command("ps", "-o", "lstart=", "-p", pid).Output()
			if err != nil {
				t.Fatal(err)
			}
			return pid, strings.TrimSpace(string(st))
		}
	}
	t.Fatalf("the stand-in %q did not start", name)
	return "", ""
}

// TestReserveBackfillKeepsTheHeadsSlotWithoutAShadowTime checks the slots when the head has no shadow time (a holder it
// needs has no deadline, as one of an earlier copy): the job and the holders of the lane that have a deadline must
// leave the head a slot, since the head waits for the holders without one in any case.
func TestReserveBackfillKeepsTheHeadsSlotWithoutAShadowTime(t *testing.T) {
	for _, c := range []struct {
		name string
		// other is the deadline of a holder of slot 2 in seconds, or 0 for no holder there.
		other int64
		want  string
	}{{"the holder without a deadline alone", 0, "admitted"}, {"and a holder of slot 2 for 7000s", 7000, "refused:"}} {
		mem := t.TempDir()
		bp, bs := slotHolder(t, mem, 1)
		hold(t, mem, bp, bs, strconv.Itoa(20*gbytes), "2", "heavy")
		if c.other > 0 {
			op, ost := slotHolder(t, mem, 2)
			holdUntil(t, mem, op, ost, strconv.Itoa(gbytes), "2", "heavy", c.other)
		}
		head, hstart := liveJob(t)
		barrierOf(t, mem, head, hstart, "heavy")
		waitsFor(t, mem, head, 30*gbytes, 2)
		write(t, filepath.Join(mem, "reserve", "waitslot", head), "ts-heavy 2 "+hstart+"\n", 0o644)
		got := admit(t, mem, withSlot(job(1, 7200), mem, "ts-heavy", "3"))
		if !strings.HasPrefix(got, c.want) {
			t.Errorf("%s: got %q, want %s", c.name, got, c.want)
		}
		if c.want == "refused:" && !strings.Contains(got, "holders with a deadline") {
			t.Errorf("%s: the reason %q does not name the holders with a deadline", c.name, got)
		}
	}
}

// TestReserveBackfillNamesTheHeadsScript checks the lane of a head of an earlier copy, which records none: the script
// is the first word of its command, or the second after a shell, whatever its arguments name. With 6 CPUs the earlier
// benchlock.sh admits 1 shared holder, and slots/count holds 1 test slot, so a job of the head's lane is refused and one
// of the other lane is not.
func TestReserveBackfillNamesTheHeadsScript(t *testing.T) {
	for _, c := range []struct{ cmd, lane string }{
		{"benchlock.sh tag ./testslot.sh", "bl-shared"},
		{"testslot.sh ./benchlock.sh", "ts-heavy"},
		{"bash /x/.agents/scripts/testslot.sh go test ./benchlock.sh", "ts-heavy"},
		{"/bin/bash /x/.agents/scripts/benchlock.sh t ./testslot.sh", "bl-shared"},
		{"sleep testslot.sh", ""},
	} {
		mem := t.TempDir()
		write(t, filepath.Join(mem, "agent", "slots", "count"), "1\n", 0o644)
		pid, start := liveJob(t)
		holdUntil(t, mem, pid, start, strconv.Itoa(20*gbytes), "2", "heavy", 3600)
		head, hstart := namedJob(t, c.cmd)
		barrierOf(t, mem, head, hstart, "heavy")
		waitsFor(t, mem, head, 30*gbytes, 2)
		for _, lane := range []string{"bl-shared", "ts-heavy"} {
			p := withSlot(job(1, 7200), mem, lane, "6")
			p.env = append(p.env, "SXIR_CPU_COUNT=6")
			got := admit(t, mem, p)
			want := "admitted"
			if lane == c.lane {
				want = "refused:"
			}
			if !strings.HasPrefix(got, want) {
				t.Errorf("head %q, a job of the %s lane: got %q, want %s", c.cmd, lane, got, want)
			}
		}
	}
}
