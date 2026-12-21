//go:build sxir_long

package archtest

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	"syntaxir.dev/sxir/internal/testing/mutanttest"
)

// lightLaneEnv is scriptEnv with the light lanes on, one slot each, and no stall backstop.
func lightLaneEnv(t *testing.T, state string) []string {
	t.Helper()
	env := slices.DeleteFunc(scriptEnv(t, state), func(kv string) bool { return strings.HasPrefix(kv, "SXIR_LIGHT_LANE=") })
	return append(env, "SXIR_LIGHT_LANE=1", "SXIR_LIGHT_SLOTS=1", "TESTSLOT_STALL=100000", "BENCHLOCK_STALL=100000",
		"SXIR_MEM_BUDGET_GB=32")
}

// A light testslot.sh job waits and runs in the light lane: with the one test slot held and a heavy job queued
// before it (and the record of a waiter before both), it runs at once, while the heavy job keeps waiting; a
// second light job waits for the light slot, not for the heavy ones; and queue-status.sh shows the light lane.
func TestLightTestSlotJobsHaveALaneOfTheirOwn(t *testing.T) {
	mutanttest.SkipUnlessChanged(t, scriptsDeps...)
	needTools(t)
	state := t.TempDir()
	env := append(lightLaneEnv(t, state), "TESTSLOT_N=1")
	frontRecord(t, state)
	pid := os.Getpid()
	slot := filepath.Join(state, "slots", "1")
	write(t, filepath.Join(slot, "pid"), fmt.Sprintf("%d\n", pid), 0o644)
	write(t, slot+".start", fmt.Sprintf("%d %s\n", pid, procStart(t, pid)), 0o644)
	work, run := overlapWork(t)
	heavy := startScript(t, append(slices.Clone(env), "SXIR_MEM_CLASS=heavy"), scriptPath(t, "testslot.sh"), work, run, "h", "0.1")
	t.Cleanup(func() { _ = heavy.Process.Kill() })
	waitRecords(t, state, 2)
	hold := filepath.Join(run, "hold")
	first := startScript(t, append(slices.Clone(env), "WORK_HOLD="+hold), scriptPath(t, "testslot.sh"), work, run, "l1", "0.1")
	waitEvent(t, run, "start l1")
	second := startScript(t, env, scriptPath(t, "testslot.sh"), work, run, "l2", "0.1")
	for begin := time.Now(); time.Since(begin) < 20*time.Second; time.Sleep(20 * time.Millisecond) {
		if m, _ := filepath.Glob(filepath.Join(state, "slots", "light", "queue", "0*")); len(m) >= 1 {
			break
		}
	}
	time.Sleep(2 * time.Second)
	if ev := jobEvents(t, run); slices.Contains(ev, "start l2") || slices.Contains(ev, "start h") {
		t.Fatalf("a job started beside the light job in the one light slot, or a heavy job without a slot: %v", ev)
	}
	out, _ := runIn(t, ".", env, "bash", scriptPath(t, "queue-status.sh"))
	if !strings.Contains(out, "light lanes: test slots 1 held of 1") || !strings.Contains(out, "light slot waiter ") {
		t.Errorf("queue-status.sh does not show the light lane:\n%s", out)
	}
	write(t, hold, "", 0o644)
	waitWithin(t, "the first light job", first, 30*time.Second)
	waitWithin(t, "the second light job", second, 30*time.Second)
	if ev := jobEvents(t, run); slices.Contains(ev, "start h") {
		t.Errorf("the heavy job ran without a slot: %v", ev)
	}
	if err := os.RemoveAll(slot); err != nil {
		t.Fatal(err)
	}
	waitWithin(t, "the heavy job after the slot was freed", heavy, 30*time.Second)
	noStall(t, "light lane", state)
}

// A light shared benchlock.sh job waits and runs in the light lane: with the one shared slot held and a heavy
// shared job queued before it, it runs while the holder still runs, and the heavy job waits for the slot.
func TestLightSharedJobsHaveALaneOfTheirOwn(t *testing.T) {
	mutanttest.SkipUnlessChanged(t, scriptsDeps...)
	needTools(t)
	state := t.TempDir()
	env := append(lightLaneEnv(t, state), "BENCHLOCK_CLASS=shared", "BENCHLOCK_SHARED=1")
	heavyEnv := append(slices.Clone(env), "SXIR_MEM_CLASS=heavy", "SXIR_MEM_RESERVE_GB=1")
	work, run := overlapWork(t)
	hold := filepath.Join(run, "hold")
	holder := startScript(t, append(slices.Clone(heavyEnv), "WORK_HOLD="+hold), scriptPath(t, "benchlock.sh"), "h1", work, run, "h1", "0.1")
	waitEvent(t, run, "start h1")
	waiting := startScript(t, heavyEnv, scriptPath(t, "benchlock.sh"), "h2", work, run, "h2", "0.1")
	waitRuns(t, state, 2)
	light := startScript(t, env, scriptPath(t, "benchlock.sh"), "l", work, run, "l", "0.1")
	waitWithin(t, "the light job beside the holder of the shared slot", light, 30*time.Second)
	if ev := jobEvents(t, run); slices.Contains(ev, "start h2") || slices.Contains(ev, "end h1") {
		t.Errorf("the light job did not run beside the holder ahead of the heavy waiter: %v", ev)
	}
	if m, _ := filepath.Glob(filepath.Join(state, "benchlock-light", "*", "*")); len(m) != 0 {
		t.Errorf("the light job left its marks: %v", m)
	}
	write(t, hold, "", 0o644)
	waitWithin(t, "the holder", holder, 30*time.Second)
	waitWithin(t, "the heavy waiter", waiting, 30*time.Second)
	noStall(t, "light lane", state)
}

// An exclusive (timed) job waits for the holders of both light lanes as for the test slots: it starts only
// after a light testslot.sh job and a light shared benchlock.sh job have ended. The light job runs inside a
// reserved job (SXIR_MEM_RESERVED), so it holds no memory and only the lanes hold the exclusive job back. While
// the light job runs, an exclusive job of a copy of the scripts from before the light lanes would wait too
// (olderExclusiveWaits): the light holder is a numbered test slot or holds benchlock/.
func TestExclusiveJobWaitsForTheLightLanes(t *testing.T) {
	mutanttest.SkipUnlessChanged(t, scriptsDeps...)
	needTools(t)
	for _, wrapper := range []string{"testslot.sh", "benchlock.sh"} {
		t.Run(wrapper, func(t *testing.T) {
			state := t.TempDir()
			env := append(lightLaneEnv(t, state), "TESTSLOT_N=1")
			work, run := overlapWork(t)
			hold := filepath.Join(run, "hold")
			args := []string{scriptPath(t, wrapper), work, run, "l", "0.1"}
			lenv := append(slices.Clone(env), "WORK_HOLD="+hold, fmt.Sprintf("SXIR_MEM_RESERVED=outer %d", os.Getpid()))
			if wrapper == "benchlock.sh" {
				args = []string{scriptPath(t, wrapper), "l", work, run, "l", "0.1"}
				lenv = append(lenv, "BENCHLOCK_CLASS=shared")
			}
			light := startScript(t, lenv, args...)
			waitEvent(t, run, "start l")
			if why := olderExclusiveWaits(t, state); why == "" {
				t.Errorf("an exclusive job of a copy from before the light lanes would start beside the light holder")
			}
			excl := startScript(t, append(slices.Clone(env), "BENCHLOCK_CLASS=exclusive"), scriptPath(t, "benchlock.sh"), "x", work, run, "x", "0.1")
			time.Sleep(3 * time.Second)
			if ev := jobEvents(t, run); slices.Contains(ev, "start x") {
				t.Fatalf("the exclusive job started beside a light holder: %v", ev)
			}
			write(t, hold, "", 0o644)
			waitWithin(t, "the light job", light, 30*time.Second)
			waitWithin(t, "the exclusive job after the light job", excl, 60*time.Second)
			if ev := jobEvents(t, run); slices.Index(ev, "end l") > slices.Index(ev, "start x") {
				t.Errorf("the exclusive job started before the light job ended: %v", ev)
			}
		})
	}
}

// olderExclusiveWaits applies the admission of an exclusive job of the copies of benchlock.sh from before the light
// lanes to the state: it waits while a numbered test slot, slots/<n>, has a live holder (their sxir_slots_held), and
// while benchlock/ exists (their mkdir of the lock). It returns why it would wait, or "" when it would start.
func olderExclusiveWaits(t *testing.T, state string) string {
	t.Helper()
	slots, _ := filepath.Glob(filepath.Join(state, "slots", "*"))
	for _, s := range slots {
		if _, err := strconv.Atoi(filepath.Base(s)); err != nil {
			continue
		}
		b, err := os.ReadFile(filepath.Join(s, "pid"))
		if err != nil {
			continue
		}
		pid, err := strconv.Atoi(strings.TrimSpace(string(b)))
		if err == nil && syscall.Kill(pid, 0) == nil {
			return "the test slot " + s + " is held"
		}
	}
	if _, err := os.Stat(filepath.Join(state, "benchlock")); err == nil {
		return "benchlock/ is held"
	}
	return ""
}

// A light shared job never jumps an exclusive job queued before it, not even through the stall backstop: with the
// exclusive job held back by a test slot and the backstop at a few seconds, the light job waits for the exclusive
// job to run, and starts after it.
func TestLightJobsDoNotStallPastAnExclusiveJob(t *testing.T) {
	mutanttest.SkipUnlessChanged(t, scriptsDeps...)
	needTools(t)
	state := t.TempDir()
	// No passes: the light job waits for the exclusive job queued before it (the pass budget is checked elsewhere).
	env := append(lightLaneEnv(t, state), "TESTSLOT_N=1", "SXIR_BENCHLOCK_PASSES=0")
	env = slices.DeleteFunc(env, func(kv string) bool { return strings.HasPrefix(kv, "BENCHLOCK_STALL=") })
	env = append(env, "BENCHLOCK_STALL=2")
	pid := os.Getpid()
	slot := filepath.Join(state, "slots", "1")
	write(t, filepath.Join(slot, "pid"), fmt.Sprintf("%d\n", pid), 0o644)
	write(t, slot+".start", fmt.Sprintf("%d %s\n", pid, procStart(t, pid)), 0o644)
	work, run := overlapWork(t)
	excl := startScript(t, append(slices.Clone(env), "BENCHLOCK_CLASS=exclusive"), scriptPath(t, "benchlock.sh"), "x", work, run, "x", "0.1")
	t.Cleanup(func() { _ = excl.Process.Kill() })
	waitRuns(t, state, 1)
	light := startScript(t, append(slices.Clone(env), "BENCHLOCK_CLASS=shared"), scriptPath(t, "benchlock.sh"), "l", work, run, "l", "0.1")
	t.Cleanup(func() { _ = light.Process.Kill() })
	time.Sleep(8 * time.Second)
	if ev := jobEvents(t, run); slices.Contains(ev, "start l") {
		t.Fatalf("the light job started ahead of the exclusive job queued before it: %v", ev)
	}
	if err := os.RemoveAll(slot); err != nil {
		t.Fatal(err)
	}
	waitWithin(t, "the exclusive job", excl, 60*time.Second)
	waitWithin(t, "the light job", light, 60*time.Second)
	if ev := jobEvents(t, run); slices.Index(ev, "start l") < slices.Index(ev, "end x") {
		t.Errorf("the light job started before the exclusive job ended: %v", ev)
	}
}

// While a window is open, benchwindow.sh status and queue-status.sh name the holders of the light lanes that still
// run, which an exclusive job waits for: a light test slot (slots/1001) and a light benchlock.sh holder.
func TestWindowStatusShowsTheLightHolders(t *testing.T) {
	mutanttest.SkipUnlessChanged(t, scriptsDeps...)
	needTools(t)
	state := t.TempDir()
	env := lightLaneEnv(t, state)
	pid := os.Getpid()
	slot := filepath.Join(state, "slots", "1001")
	write(t, filepath.Join(slot, "pid"), fmt.Sprintf("%d\n", pid), 0o644)
	write(t, slot+".start", fmt.Sprintf("%d %s\n", pid, procStart(t, pid)), 0o644)
	// A live process whose command names benchlock.sh with the holder's tag, as sxir_bench_live reads it.
	fake := exec.Command("bash", "-c", "sleep 600; :", "benchlock.sh", "l", "x")
	if err := fake.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = fake.Process.Kill(); _ = fake.Wait() })
	write(t, filepath.Join(state, "benchlock", "shared", fmt.Sprintf("light.l.%d", fake.Process.Pid)),
		fmt.Sprintf("l %d %s\n", fake.Process.Pid, procStart(t, fake.Process.Pid)), 0o644)
	if out, err := runIn(t, ".", env, "bash", scriptPath(t, "benchwindow.sh"), "open", "-m", "5", "test"); err != nil {
		t.Fatalf("benchwindow.sh open: %v: %s", err, out)
	}
	out, err := runIn(t, ".", env, "bash", scriptPath(t, "benchwindow.sh"), "status")
	if err != nil || !strings.Contains(out, "test slots held: 0 heavy, 1 light") || !strings.Contains(out, "light benchlock holders: 1") {
		t.Errorf("benchwindow.sh status does not show the light holders (%v):\n%s", err, out)
	}
	out, _ = runIn(t, ".", env, "bash", scriptPath(t, "queue-status.sh"))
	if !strings.Contains(out, "still held: test slots 0 heavy and 1 light, light benchlock holders 1") {
		t.Errorf("queue-status.sh does not show the light holders in its window line:\n%s", out)
	}
}

// A landing train's testslot.sh job (SXIR_TRAIN) starts before the jobs that queued before it, and two of them start
// in their order: with the one slot held, two heavy jobs queue, then two of a train, and then the slot goes.
func TestTrainTestSlotJobsGoFirst(t *testing.T) {
	mutanttest.SkipUnlessChanged(t, scriptsDeps...)
	needTools(t)
	state := t.TempDir()
	env := append(scriptEnv(t, state), "SXIR_MEM_BUDGET_GB=32", "SXIR_MEM_CLASS=heavy", "TESTSLOT_N=1", "TESTSLOT_STALL=100000")
	pid := os.Getpid()
	slot := filepath.Join(state, "slots", "1")
	write(t, filepath.Join(slot, "pid"), fmt.Sprintf("%d\n", pid), 0o644)
	write(t, slot+".start", fmt.Sprintf("%d %s\n", pid, procStart(t, pid)), 0o644)
	work, run := overlapWork(t)
	var jobs []*exec.Cmd
	for i, j := range []struct{ name, train string }{{"h1", ""}, {"h2", ""}, {"t1", "a"}, {"t2", "b"}} {
		jenv := slices.Clone(env)
		var script []string
		if j.train != "" {
			wt := filepath.Join(state, "wt", "train-"+j.train)
			if err := os.MkdirAll(wt, 0o755); err != nil {
				t.Fatal(err)
			}
			jenv = append(jenv, "SXIR_TRAIN="+j.train)
			script = []string{"-c", `cd "$1" && shift && exec bash "$@"`, "_", wt}
		}
		c := startScript(t, jenv, append(script, scriptPath(t, "testslot.sh"), work, run, j.name, "0.1")...)
		t.Cleanup(func() { _ = c.Process.Kill() })
		jobs = append(jobs, c)
		waitRecords(t, state, i+1)
	}
	if err := os.RemoveAll(slot); err != nil {
		t.Fatal(err)
	}
	for _, c := range jobs {
		waitWithin(t, "a queued job", c, 60*time.Second)
	}
	var starts []string
	for _, e := range jobEvents(t, run) {
		if n, ok := strings.CutPrefix(e, "start "); ok {
			starts = append(starts, n)
		}
	}
	if want := []string{"t1", "t2", "h1", "h2"}; !slices.Equal(starts, want) {
		t.Errorf("the jobs started in the order %v, want %v", starts, want)
	}
	noStall(t, "train first", state)
}
