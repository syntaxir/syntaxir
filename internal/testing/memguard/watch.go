//go:build darwin || linux

package main

import (
	"fmt"
	"os"
	"os/signal"
	"strconv"
	"syscall"
	"time"
)

// envDeadline reads the job's wall deadline, SXIR_TIME_DEADLINE in Unix seconds; the zero time when it is unset.
func envDeadline() (time.Time, error) {
	s := os.Getenv("SXIR_TIME_DEADLINE")
	if s == "" {
		return time.Time{}, nil
	}
	v, err := strconv.ParseFloat(s, 64)
	if err != nil || v <= 0 {
		return time.Time{}, fmt.Errorf("SXIR_TIME_DEADLINE must be a positive number of Unix seconds, not %q", s)
	}
	sec := int64(v)
	return time.Unix(sec, int64((v-float64(sec))*1e9)), nil
}

// runWatch watches the job whose process group is pgid (its leader has the pid pgid) until the
// group and the leader's descendants are gone; it stops the job when the wrapper, the process that
// waits for the job, is gone. See the package comment.
func runWatch(pgid int, report string, wrapper int) int {
	c := loadConfig()
	pr := pressure{rule: pressureRule{availPct: envInt("SXIR_MEM_AVAIL_PCT", 10), swapBytes: uint64(envInt("SXIR_MEM_SWAP_GB", 1)) * gib}}
	every := time.Duration(envInt("SXIR_MEM_WATCH_MS", 1000)) * time.Millisecond
	deadline, err := envDeadline()
	if err != nil {
		fatalf("watch: %v", err)
	}
	// The wrapper ends the watch with TERM when its job has ended; the watch then writes the peak.
	sigs := make(chan os.Signal, 1)
	signal.Notify(sigs, syscall.SIGTERM, syscall.SIGINT, syscall.SIGHUP)
	if _, err := measure(os.Getpid()); err != nil {
		fatalf("watch: cannot read the footprint of this process: %v", err)
	}
	l, err := openLedger(c.dir)
	if err != nil {
		fatalf("watch: ledger: %v", err)
	}
	me := entry{kind: kindJob, owner: os.Getpid(), ostart: startTime(os.Getpid()), pgid: pgid, job: c.job,
		poll: every.Milliseconds(), label: "job " + c.job}
	defer l.remove(me.owner)
	var peak uint64
	stop := ""
	late := false
	// The job's test binaries at the last poll (the children of the guards of memguard exec among its members,
	// with their start times): a stop at the deadline sends QUIT to them alone.
	bins := map[int]uint64{}
	var members []int
	tick := time.NewTicker(every)
	defer tick.Stop()
	writePeak := func() {
		os.WriteFile(report+".peak", []byte(strconv.FormatUint(peak, 10)+"\n"), 0o644)
	}
	// The leader counts, with its descendants, only while its pid names the process that the
	// wrapper started: a pid is reused once its process ends.
	leaderStart := startTime(pgid)
	list := func(ps []proc) []int {
		var out []int
		if leaderStart != 0 && startTime(pgid) == leaderStart {
			out = tree(ps, pgid, pgid)
		} else {
			out = tree(ps, 0, pgid)
		}
		live := out[:0]
		for _, p := range out {
			if startTime(p) != 0 {
				live = append(live, p)
			}
		}
		return live
	}
	// The wrapper waits for the job and reports it; a job whose wrapper is gone (killed, also before
	// the watch started) has no one to report to and would hold the machine unseen, so the watch
	// stops it. The wrapper is identified by its start time, so that a reused pid does not stand in
	// for it.
	wrapperStart := startTime(wrapper)
	m0, err := machine()
	if err == nil {
		pr.observe(time.Now(), m0)
	}
	for err == nil {
		var ps []proc
		if ps, err = processes(); err != nil {
			break
		}
		members = list(ps)
		if len(members) == 0 {
			writePeak()
			return 0
		}
		if wrapperStart == 0 || startTime(wrapper) != wrapperStart {
			stop = fmt.Sprintf("the job's wrapper (pid %d) is gone, so no one waits for the job", wrapper)
			break
		}
		if !deadline.IsZero() && !time.Now().Before(deadline) {
			stop = fmt.Sprintf("time limit exceeded: the job ran past its deadline %s", deadline.Format(time.RFC3339))
			late = true
			break
		}
		var whole uint64
		err = l.update(me.owner, func() ([]proc, error) { return ps, nil }, func(others []entry) error {
			// The job's part leaves out the test binaries that their guards count.
			covered := map[int]bool{}
			in := map[int]bool{}
			for _, p := range members {
				in[p] = true
			}
			clear(bins)
			for _, o := range others {
				if o.kind == kindBin && o.child > 0 && startTime(o.child) == o.cstart {
					if in[o.child] {
						bins[o.child] = o.cstart
					}
					for _, p := range tree(ps, o.child, 0) {
						covered[p] = true
					}
				}
			}
			var part []int
			for _, p := range members {
				if !covered[p] {
					part = append(part, p)
				}
			}
			var err error
			if whole, err = sumFootprint(members); err != nil {
				return err
			}
			if me.fp, err = sumFootprint(part); err != nil {
				return err
			}
			me.peak, me.at = max(me.peak, me.fp), time.Now().UnixMilli()
			if err := l.write(me); err != nil {
				return err
			}
			v := decide(me, others, c.budget)
			why := fmt.Sprintf("memory budget exceeded: %s GB > %s GB (the guarded work of the machine, %d entries", gb(v.total), gb(c.budget), v.n)
			switch {
			case whole > c.cap:
				stop = overCap(c, whole, "the job and its processes")
			case v.stopSelf:
				stop = fmt.Sprintf("%s; the job's processes besides its test binaries hold %s GB, the largest)", why, gb(me.fp))
			case v.orphan != nil:
				stopOrphan(c.dir, *v.orphan, ps, why+")")
			}
			return nil
		})
		if err != nil {
			break
		}
		peak = max(peak, whole)
		if stop != "" {
			break
		}
		var m machineState
		if m, err = machine(); err != nil {
			break
		}
		if r := pr.observe(time.Now(), m); r.stop && whole >= c.budget/8 {
			stop = fmt.Sprintf("machine memory pressure: %s (%s) while the job holds %s GB of the %s GB budget",
				r.why, r.readouts(), gb(whole), gb(c.budget))
			break
		}
		select {
		case <-sigs:
			writePeak()
			return 0
		case <-tick.C:
		}
	}
	if err != nil {
		stop = fmt.Sprintf("the memory watch cannot measure the job or use the ledger, and stops it (fail closed): %v", err)
		if members == nil && leaderStart != 0 && startTime(pgid) == leaderStart {
			members = []int{pgid}
		}
	}
	line := fmt.Sprintf("%s; peak %s GB", stop, gb(peak))
	if err := os.WriteFile(report, []byte(line+"\n"), 0o644); err != nil {
		fmt.Fprintf(os.Stderr, "memguard: watch: %v\n", err)
	}
	logEvent(c.dir, fmt.Sprintf("job=%s watch stopped group %d: %s", c.job, pgid, line))
	// Only the listed members are signalled, each while it still is the process that was listed;
	// members found later join the list.
	ids := identify(members)
	grace := 50
	if late && len(bins) > 0 {
		// A job past its deadline is likely hung: QUIT makes its test binaries print their stacks, which name the
		// test that hung, before TERM ends the rest; KILL follows thirty seconds after TERM. The QUIT goes to the test
		// binaries alone: go test, which runs them, would end on it before it printed what they print.
		signalLogged(c.dir, c.job, bins, syscall.SIGQUIT, fmt.Sprintf("a test binary of group %d", pgid), "watch stop: "+stop)
		for i := 0; i < 30; i++ {
			time.Sleep(100 * time.Millisecond)
			if ps, err := processes(); err == nil && len(list(ps)) == 0 {
				writePeak()
				return 0
			}
		}
	}
	if late {
		grace = 300
	}
	role := fmt.Sprintf("a process of the job, group %d", pgid)
	signalLogged(c.dir, c.job, ids, syscall.SIGTERM, role, "watch stop: "+stop)
	for i := 0; i < grace; i++ {
		time.Sleep(100 * time.Millisecond)
		if ps, err := processes(); err == nil {
			ms := list(ps)
			if len(ms) == 0 {
				writePeak()
				return 0
			}
			for p, st := range identify(ms) {
				if _, ok := ids[p]; !ok {
					ids[p] = st
					signalLogged(c.dir, c.job, map[int]uint64{p: st}, syscall.SIGTERM, role, "watch stop: "+stop)
				}
			}
		}
	}
	signalLogged(c.dir, c.job, ids, syscall.SIGKILL, role, "watch stop: "+stop)
	writePeak()
	return 0
}
