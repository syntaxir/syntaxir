//go:build darwin || linux

package main

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"time"
)

// activeEnv marks the environment of a guarded binary, so that a test binary started inside it is
// counted with it instead of being guarded a second time.
const activeEnv = "SXIR_MEMGUARD_ACTIVE"

// softEnv marks a GOMEMLIMIT that memguard set, so that a timed job nested inside a guarded binary
// can drop it (hack/memguard.sh env timed).
const softEnv = "SXIR_MEM_GOMEMLIMIT_SET"

func runExec(bin string, args []string) int {
	if os.Getenv(activeEnv) != "" {
		path, err := exec.LookPath(bin)
		if err != nil {
			fatalf("%v", err)
		}
		fatalf("exec %s: %v", bin, syscall.Exec(path, append([]string{bin}, args...), os.Environ()))
	}
	c := loadConfig()
	poll := time.Duration(envInt("SXIR_MEM_POLL_MS", 100)) * time.Millisecond
	report := os.Getenv("SXIR_MEM_REPORT") == "1"
	// The self-check: a guard that cannot measure does not run the binary.
	if _, err := measure(os.Getpid()); err != nil {
		fatalf("cannot read the footprint of this process: %v; the binary does not run unguarded", err)
	}
	l, err := openLedger(c.dir)
	if err != nil {
		fatalf("ledger: %v", err)
	}
	wd, _ := os.Getwd()
	me := entry{kind: kindBin, owner: os.Getpid(), ostart: startTime(os.Getpid()), job: c.job,
		poll: poll.Milliseconds(), label: filepath.Base(bin) + "@" + filepath.Base(wd)}
	if me.ostart == 0 {
		fatalf("cannot read the start time of this process")
	}
	sigs := make(chan os.Signal, 4)
	signal.Notify(sigs, syscall.SIGINT, syscall.SIGTERM, syscall.SIGQUIT, syscall.SIGHUP)
	defer l.remove(me.owner)

	// Admission: wait until the ledger leaves room for this binary's reserve, or no other test
	// binary runs (the rest of a job may be waiting for this binary).
	begin := time.Now()
	said := false
	for {
		admitted := false
		var v verdict
		if err := l.update(me.owner, lazyProcesses(), func(others []entry) error {
			bins := 0
			for _, o := range others {
				if o.kind == kindBin {
					bins++
				}
			}
			me.at = time.Now().UnixMilli()
			v = decide(me, others, c.budget)
			if bins == 0 || v.total <= c.budget {
				admitted = true
				return l.write(me)
			}
			return nil
		}); err != nil {
			fatalf("ledger: %v; the binary does not run unguarded", err)
		}
		if admitted {
			break
		}
		if !said {
			fmt.Fprintf(os.Stderr, "memguard: %s waits for memory: the machine's guarded work holds %s GB of the %s GB budget\n",
				me.label, gb(v.total-reserve(c.budget)), gb(c.budget))
			said = true
		}
		select {
		case s := <-sigs:
			fmt.Fprintf(os.Stderr, "memguard: %s: %v while it waited for memory\n", me.label, s)
			return 1
		case <-time.After(time.Second):
		}
	}
	if waited := time.Since(begin); waited >= time.Second {
		var err error
		if args, err = shortenTimeout(args, waited); err != nil {
			msg := fmt.Sprintf("%s waited %v for memory, %v", me.label, waited.Round(time.Second), err)
			fmt.Fprintf(os.Stderr, "memguard: %s\n", msg)
			logEvent(c.dir, fmt.Sprintf("job=%s %s", c.job, msg))
			return 1
		}
		fmt.Fprintf(os.Stderr, "memguard: %s waited %v for memory; its -test.timeout is shorter by that, so that it ends before go test's own timer\n",
			me.label, waited.Round(time.Second))
	}

	tmp, err := makeTmp(os.TempDir(), me)
	if err != nil {
		fmt.Fprintf(os.Stderr, "memguard: %s: cannot create the temporary directory of the binary: %v\n", me.label, err)
		return 1
	}
	// The binary's temporary directory goes when the binary has ended, however it ended.
	defer os.RemoveAll(tmp)

	cmd := exec.Command(bin, args...)
	cmd.Stdin, cmd.Stdout, cmd.Stderr = os.Stdin, os.Stdout, os.Stderr
	cmd.Env = append(childEnv(os.Environ()), activeEnv+"=1", "TMPDIR="+tmp)
	if c.soft && os.Getenv("GOMEMLIMIT") == "" {
		limit, err := binaryLimit(c, bin)
		if err != nil {
			// A share without room for the binary is a reservation too small for the job: below the budget it is
			// a reservation stop, which the wrapper answers by running the job again with more.
			var room roomError
			if errors.As(err, &room) && c.cap < c.budget {
				err = fmt.Errorf("memory reservation exceeded: %s GB reserved for the job: %w", gb(c.cap), err)
			}
			fmt.Fprintf(os.Stderr, "memguard: %s: %v; the binary does not run\n", me.label, err)
			logEvent(c.dir, fmt.Sprintf("job=%s %s: %v", c.job, me.label, err))
			return 1
		}
		cmd.Env = append(cmd.Env, "GOMEMLIMIT="+strconv.FormatUint(limit, 10), softEnv+"=1")
	}
	if err := cmd.Start(); err != nil {
		fmt.Fprintf(os.Stderr, "memguard: %v\n", err)
		return 1
	}
	me.child, me.cstart = cmd.Process.Pid, startTime(cmd.Process.Pid)
	done := make(chan exited, 1)
	go func(pid int) {
		// The kernel keeps the binary's lifetime peak footprint while the binary is a zombie and drops it when
		// the binary is reaped, so it is read in between. Its peak resident size (ru_maxrss), which outlives
		// the reaping, leaves out the pages that the system compressed or swapped out, so under memory pressure
		// it falls short of the footprint.
		var peak uint64
		if awaitExit(pid) == nil {
			peak, _ = peakFootprint(pid)
		}
		err := cmd.Wait()
		done <- exited{err, max(peak, residentPeak(cmd.ProcessState))}
	}(me.child)

	ids := map[int]uint64{me.child: me.cstart}
	desc := []int{me.child}
	// measureOnce polls once and returns why the binary must stop, or "".
	measureOnce := func() (stop string) {
		ps := lazyProcesses()
		// The descendants are listed at every poll: a child that lives less than a poll interval is counted
		// in the footprint of the poll it is alive in, and no stop check reads a stale list.
		list, err := ps()
		if err != nil {
			return "the memory guard cannot list the processes: " + err.Error()
		}
		desc = tree(list, me.child, 0)
		ids = identify(desc)
		fp, err := sumFootprint(desc)
		if err != nil {
			return "the memory guard cannot measure its test binary: " + err.Error()
		}
		own, err := peakFootprint(me.child)
		if err != nil && !gone(err) {
			return "the memory guard cannot measure its test binary: " + err.Error()
		}
		me.fp = fp
		me.peak = max(me.peak, fp, own)
		if trace := os.Getenv("SXIR_MEM_TRACE"); trace != "" {
			traceSample(trace, me.child, ps, fp, own)
		}
		if me.fp > c.cap {
			return overCap(c, me.fp, "this test binary and its children")
		}
		if err := l.update(me.owner, ps, func(others []entry) error {
			me.at = time.Now().UnixMilli()
			if err := l.write(me); err != nil {
				return err
			}
			v := decide(me, others, c.budget)
			why := fmt.Sprintf("memory budget exceeded: %s GB > %s GB (the guarded work of the machine, %d entries", gb(v.total), gb(c.budget), v.n)
			switch {
			case v.stopSelf:
				stop = fmt.Sprintf("%s; this test binary holds %s GB, the largest)", why, gb(me.fp))
			case v.orphan != nil:
				list, err := ps()
				if err != nil {
					return err
				}
				stopOrphan(c.dir, *v.orphan, list, why+")")
			}
			return nil
		}); err != nil {
			return "the memory ledger failed: " + err.Error()
		}
		return stop
	}

	tick := time.NewTicker(poll)
	defer tick.Stop()
	stop := measureOnce()
	for stop == "" {
		select {
		case e := <-done:
			if report {
				// A binary that ends between polls still reports its peak, read as it ended.
				me.peak = max(me.peak, e.peak)
				fmt.Fprintf(os.Stderr, "memguard: %s: peak %s GB (the binary's own peak, or the largest sum of it and its children seen)\n", me.label, gb(me.peak))
			}
			return exitCode(e.err)
		case s := <-sigs:
			cmd.Process.Signal(s)
			continue
		case <-tick.C:
		}
		stop = measureOnce()
	}

	// Stop: SIGQUIT for the goroutine stacks, which name the running test; SIGKILL to the binary
	// and its descendants when it has not ended within two seconds. Signals reach only the processes
	// that were listed, each while its start time still matches, so a reused pid is never signalled.
	msg := fmt.Sprintf("memguard: %s: %s; peak %s GB; stopping it (SIGQUIT for the stacks, then SIGKILL)", me.label, stop, gb(me.peak))
	fmt.Fprintln(os.Stderr, msg)
	logEvent(c.dir, fmt.Sprintf("job=%s %s", c.job, strings.TrimPrefix(msg, "memguard: ")))
	signalListed(map[int]uint64{me.child: me.cstart}, syscall.SIGQUIT)
	ended := false
	select {
	case <-done:
		ended = true
	case <-time.After(2 * time.Second):
	}
	if ps, err := processes(); err == nil {
		for p, st := range identify(tree(ps, me.child, 0)) {
			ids[p] = st
		}
	}
	signalListed(ids, syscall.SIGKILL)
	if !ended {
		select {
		case <-done:
		case <-time.After(5 * time.Second):
			fmt.Fprintf(os.Stderr, "memguard: %s: the binary did not end after SIGKILL\n", me.label)
		}
	}
	fmt.Fprintf(os.Stderr, "memguard: %s: stopped: %s\n", me.label, stop)
	return 1
}

// residentPeak reads an ended binary's peak resident size (maxRSS). The tests replace it to stand for a machine
// under memory pressure, where the resident size falls short of the footprint.
var residentPeak = maxRSS

// exited is how the binary ended: the status that Wait returned, and its peak as it ended (the larger of its
// lifetime peak footprint and its peak resident size).
type exited struct {
	err  error
	peak uint64
}

// shortenTimeout takes the admission wait off the binary's -test.timeout. go test's own timer for the
// binary (its -timeout plus a minute) runs from the start of this guard, while the binary's runs from
// the binary's start: without this, a long wait would let go test kill the guard before the binary's
// timeout names the test that hangs.
func shortenTimeout(args []string, waited time.Duration) ([]string, error) {
	out := append([]string(nil), args...)
	for i, a := range out {
		v, ok := strings.CutPrefix(a, "-test.timeout=")
		if !ok {
			continue
		}
		d, err := time.ParseDuration(v)
		if err != nil || d == 0 {
			return out, nil
		}
		if d-waited < time.Second {
			return nil, fmt.Errorf("longer than its -test.timeout of %v: the machine's memory stayed full", d)
		}
		out[i] = "-test.timeout=" + (d - waited).Round(time.Second).String()
	}
	return out, nil
}

// childEnv is the environment of the test binary. Its share of the CPU budget is its GOMAXPROCS, so the
// go commands that it runs (a test that builds or tests a generated parser) build and run one package at
// a time (-p=1 in GOFLAGS) within that share (SXIR_CPU_BUDGET), instead of the -p of the whole job.
func childEnv(env []string) []string {
	gmp := ""
	for _, kv := range env {
		if v, ok := strings.CutPrefix(kv, "GOMAXPROCS="); ok {
			gmp = v
		}
	}
	out := make([]string, 0, len(env))
	for _, kv := range env {
		switch {
		case strings.HasPrefix(kv, "GOFLAGS="):
			fs := strings.Fields(strings.TrimPrefix(kv, "GOFLAGS="))
			for i, f := range fs {
				if strings.HasPrefix(f, "-p=") {
					fs[i] = "-p=1"
				}
			}
			kv = "GOFLAGS=" + strings.Join(fs, " ")
		case strings.HasPrefix(kv, "SXIR_CPU_BUDGET=") && gmp != "":
			kv = "SXIR_CPU_BUDGET=" + gmp
		}
		out = append(out, kv)
	}
	return out
}

func exitCode(err error) int {
	if err == nil {
		return 0
	}
	var ee *exec.ExitError
	if errors.As(err, &ee) {
		if ws, ok := ee.Sys().(syscall.WaitStatus); ok && ws.Signaled() {
			return 128 + int(ws.Signal())
		}
		return ee.ExitCode()
	}
	fmt.Fprintf(os.Stderr, "memguard: %v\n", err)
	return 1
}

// binaryLimit is the GOMEMLIMIT of a binary that exec starts: its share of the peak that the job's
// reservation was planned for (plannedPeak), less what the guard counts for the job and that GOMEMLIMIT
// does not bound.
//
// The limit is the planned peak, not the reservation, because a Go heap grows toward its limit: the
// collector's goal is the smaller of GOGC's (twice the live heap at the default) and the limit's. A
// binary whose live heap is more than half its limit keeps its footprint at the limit, however high it
// is. With the reservation as the limit, such a binary filled every reservation it got, its peak in the
// history was that reservation, and the next run reserved the margin on top: each run reserved more,
// until the history held twice the live heap. With the planned peak as the limit, the binary's peak is
// at most the planned one while its live heap fits, so the history does not grow; the margin above it
// is room for the heap past its limit while the collector catches up, and a binary whose live heap
// outgrows the planned peak shows the guard a peak past it, which is the history's next peak.
//
// The runtime's limit covers the Go heap, the stacks and the runtime's own structures. It does not cover
// the binary's image (text and data, resident from its file), nor the go command that runs the binary,
// which the watch counts as part of the job. Both are measured here, when the binary starts: the image
// as the file's size, an upper bound of what it can keep resident, and the go command as the footprint
// of exec's parent. The children that the binary's tests start (internal/testing/childexec) take their
// planned memory out of the limit while they run.
func binaryLimit(c config, bin string) (uint64, error) {
	path, err := exec.LookPath(bin)
	if err != nil {
		return 0, err
	}
	fi, err := os.Stat(path)
	if err != nil {
		return 0, fmt.Errorf("cannot read the size of the binary: %w", err)
	}
	goCmd, err := sumFootprint([]int{os.Getppid()})
	if err != nil {
		return 0, fmt.Errorf("cannot read the footprint of the go command: %w", err)
	}
	return softLimit(plannedPeak(c.cap)/uint64(c.procs), uint64(fi.Size()), goCmd)
}

// The margin that hack/memguard.sh plan puts on a planned peak: the reservation is the peak times
// marginNum/marginDen plus marginAdd bytes.
const (
	marginNum = 21
	marginDen = 16
	marginAdd = 256 << 20
)

// plannedPeak is the peak that a reservation of res bytes was planned for: the reservation less the
// margin of hack/memguard.sh plan, and at least half the reservation, for a reservation so small that
// the margin's constant would take most of it. A reservation that was not planned from a peak (the
// default of a command without history, a declared one, the whole budget of a job alone) keeps the same
// room above its binaries' limits.
func plannedPeak(res uint64) uint64 {
	p := uint64(0)
	if res > marginAdd {
		p = (res - marginAdd) / marginNum * marginDen
	}
	return max(p, res/2)
}

// roomError is the failure of softLimit: the share leaves no room for the binary's heap.
type roomError struct{ share, image, goCmd uint64 }

func (e roomError) Error() string {
	return fmt.Sprintf("the share of %s GB does not leave room for the binary (%s GB) and its go command (%s GB)",
		gb(e.share), gb(e.image), gb(e.goCmd))
}

// softLimit is the share less the uncounted parts: the binary's image and the go command's footprint. It
// fails with a roomError when they do not fit in the share at all, since the binary could then not keep to its
// share.
func softLimit(share, image, goCmd uint64) (uint64, error) {
	if image >= share || goCmd >= share-image {
		return 0, roomError{share, image, goCmd}
	}
	return share - image - goCmd, nil
}

// traceSample appends one poll of the binary to the trace file (SXIR_MEM_TRACE, a measurement aid): the
// time, the footprint of the binary's tree, its own peak, the footprint of the go command that started it and of
// the whole process group of that command (the job's footprint, which the watch measures).
func traceSample(path string, child int, ps func() ([]proc, error), fp uint64, own uint64) {
	list, err := ps()
	if err != nil {
		return
	}
	ppid := os.Getppid()
	goCmd, _ := sumFootprint([]int{ppid})
	pgid, err := syscall.Getpgid(ppid)
	if err != nil {
		pgid = 0
	}
	job, _ := sumFootprint(tree(list, 0, pgid))
	f, err := os.OpenFile(path, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600)
	if err != nil {
		return
	}
	defer f.Close()
	fmt.Fprintf(f, "%d child=%d tree=%d own=%d gocmd=%d job=%d\n", time.Now().UnixMilli(), child, fp, own, goCmd, job)
}
