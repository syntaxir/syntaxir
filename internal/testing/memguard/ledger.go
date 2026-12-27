//go:build darwin || linux

package main

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"syscall"
	"time"
)

// The kinds of ledger entries: a guarded test binary (exec) and the rest of a job (watch).
const (
	kindBin = "bin"
	kindJob = "job"
)

// reserve is what a binary counts for in the ledger before its footprint passes it: the room a
// starting binary needs, so that binaries that start together are not all admitted into the same
// free room.
func reserve(budget uint64) uint64 { return min(uint64(gib), budget/8) }

// entry is one owner's line in the ledger. The owner is the exec guard or the watch, identified by
// its pid and start time; child is the test binary of a bin entry, pgid the group of a job entry.
type entry struct {
	kind          string
	owner         int
	ostart        uint64
	child         int
	cstart        uint64
	pgid          int
	fp, peak      uint64
	at, poll      int64 // the last measurement (Unix ms) and the owner's poll interval (ms)
	job, label    string
	orphan, stale bool // read from the ledger: the owner is gone, or has not written for three polls
}

func (e entry) String() string {
	return fmt.Sprintf("kind=%s owner=%d ostart=%d child=%d cstart=%d pgid=%d fp=%d peak=%d at=%d poll=%d job=%s label=%s",
		e.kind, e.owner, e.ostart, e.child, e.cstart, e.pgid, e.fp, e.peak, e.at, e.poll, e.job, e.label)
}

func parseEntry(s string) (entry, error) {
	var e entry
	s = strings.TrimSuffix(s, "\n")
	// The label is the rest of the line: it may hold spaces.
	head, label, _ := strings.Cut(s, " label=")
	e.label = label
	for _, f := range strings.Fields(head) {
		k, v, _ := strings.Cut(f, "=")
		var err error
		switch k {
		case "kind":
			e.kind = v
		case "owner":
			e.owner, err = strconv.Atoi(v)
		case "ostart":
			e.ostart, err = strconv.ParseUint(v, 10, 64)
		case "child":
			e.child, err = strconv.Atoi(v)
		case "cstart":
			e.cstart, err = strconv.ParseUint(v, 10, 64)
		case "pgid":
			e.pgid, err = strconv.Atoi(v)
		case "fp":
			e.fp, err = strconv.ParseUint(v, 10, 64)
		case "peak":
			e.peak, err = strconv.ParseUint(v, 10, 64)
		case "at":
			e.at, err = strconv.ParseInt(v, 10, 64)
		case "poll":
			e.poll, err = strconv.ParseInt(v, 10, 64)
		case "job":
			e.job = v
		}
		if err != nil {
			return e, fmt.Errorf("field %s: %w", k, err)
		}
	}
	if (e.kind != kindBin && e.kind != kindJob) || e.owner <= 0 || e.ostart == 0 {
		return e, errors.New("not an entry")
	}
	return e, nil
}

// counted is what an entry counts for in the sum: a running binary counts at least the reserve.
func counted(e entry, budget uint64) uint64 {
	if e.kind == kindBin && !e.orphan {
		return max(e.fp, reserve(budget))
	}
	return e.fp
}

// ledger is the directory of the entries, one file per owner named by its pid, serialized by an
// flock on bins.lock. Every read and write goes through update, under the lock.
type ledger struct {
	root, dir string
	lock      *os.File
}

func openLedger(root string) (*ledger, error) {
	bins := filepath.Join(root, "bins")
	if err := os.MkdirAll(bins, 0o755); err != nil {
		return nil, err
	}
	f, err := os.OpenFile(filepath.Join(root, "bins.lock"), os.O_CREATE|os.O_RDWR, 0o644)
	if err != nil {
		return nil, err
	}
	return &ledger{root: root, dir: bins, lock: f}, nil
}

// update runs fn under the lock with the entries of the other owners. On the way it removes the
// entries whose owner and processes are gone, and measures the entries whose owner is gone while
// their processes run: the binary of a killed guard, or the group of a killed watch. ps lists the
// processes; it is called only when such an entry needs it. Every I/O error is returned.
func (l *ledger) update(self int, ps func() ([]proc, error), fn func(others []entry) error) error {
	if err := syscall.Flock(int(l.lock.Fd()), syscall.LOCK_EX); err != nil {
		return fmt.Errorf("lock the ledger: %w", err)
	}
	defer syscall.Flock(int(l.lock.Fd()), syscall.LOCK_UN)
	ents, err := os.ReadDir(l.dir)
	if err != nil {
		return fmt.Errorf("read the ledger: %w", err)
	}
	now := time.Now().UnixMilli()
	var others []entry
	for _, d := range ents {
		owner, err := strconv.Atoi(d.Name())
		if err != nil || owner == self {
			continue
		}
		p := filepath.Join(l.dir, d.Name())
		b, err := os.ReadFile(p)
		if err != nil {
			return fmt.Errorf("read the ledger: %w", err)
		}
		e, err := parseEntry(string(b))
		if err != nil || e.owner != owner {
			// Entries are replaced by rename, so a broken one was not written by memguard.
			logEvent(l.root, fmt.Sprintf("removed a broken ledger entry %s: %q", d.Name(), b))
			if err := os.Remove(p); err != nil {
				return fmt.Errorf("remove a broken ledger entry: %w", err)
			}
			continue
		}
		if startTime(owner) == e.ostart {
			e.stale = now-e.at > 3*max(e.poll, 1000)
			others = append(others, e)
			continue
		}
		// The owner is gone (or its pid names a later process): its processes count until they end.
		e.orphan = true
		var members []int
		if e.kind == kindBin && e.child > 0 && startTime(e.child) == e.cstart {
			list, err := ps()
			if err != nil {
				return err
			}
			members = tree(list, e.child, 0)
		} else if e.kind == kindJob && e.pgid > 1 {
			list, err := ps()
			if err != nil {
				return err
			}
			members = tree(list, 0, e.pgid)
		}
		if len(members) == 0 {
			if err := os.Remove(p); err != nil {
				return fmt.Errorf("remove an ended ledger entry: %w", err)
			}
			continue
		}
		if e.fp, err = sumFootprint(members); err != nil {
			return err
		}
		e.peak, e.at = max(e.peak, e.fp), now
		if err := l.write(e); err != nil {
			return err
		}
		others = append(others, e)
	}
	return fn(others)
}

// write replaces the owner's entry; it runs inside update.
func (l *ledger) write(e entry) error {
	p := filepath.Join(l.dir, strconv.Itoa(e.owner))
	tmp := p + ".tmp"
	if err := os.WriteFile(tmp, []byte(e.String()+"\n"), 0o644); err != nil {
		return fmt.Errorf("write the ledger: %w", err)
	}
	if err := os.Rename(tmp, p); err != nil {
		return fmt.Errorf("write the ledger: %w", err)
	}
	return nil
}

// remove drops the owner's entry when it ends.
func (l *ledger) remove(owner int) error {
	if err := syscall.Flock(int(l.lock.Fd()), syscall.LOCK_EX); err != nil {
		return err
	}
	defer syscall.Flock(int(l.lock.Fd()), syscall.LOCK_UN)
	if err := os.Remove(filepath.Join(l.dir, strconv.Itoa(owner))); err != nil && !os.IsNotExist(err) {
		return err
	}
	return nil
}

// verdict is the decision of one owner over the ledger.
type verdict struct {
	total    uint64
	n        int
	stopSelf bool   // this owner's work is the largest that can act: it stops it
	orphan   *entry // the largest is the binary of a gone guard: this owner stops it
}

// decide compares the sum of the ledger with the budget. Over the budget, the largest entry that can
// act is stopped: a fresh owner stops its own work, and the binary of a gone guard is stopped by
// whoever sees it first. A stale owner (hung) and the group of a gone watch cannot act and are only
// counted; the wrapper of a job whose watch is gone fails the job.
func decide(me entry, others []entry, budget uint64) verdict {
	v := verdict{total: counted(me, budget), n: len(others) + 1}
	for _, o := range others {
		v.total += counted(o, budget)
	}
	if v.total <= budget {
		return v
	}
	best := &me
	for i := range others {
		o := &others[i]
		if o.stale || (o.orphan && o.kind != kindBin) {
			continue
		}
		if o.fp > best.fp || (o.fp == best.fp && o.owner > best.owner) {
			best = o
		}
	}
	switch {
	case best == &me:
		v.stopSelf = true
	case best.orphan:
		v.orphan = best
	}
	return v
}

// stopOrphan stops the binary of a gone guard and its descendants: SIGQUIT for the stacks, SIGKILL
// two seconds later, each only while it still is the process that was listed.
func stopOrphan(root string, e entry, ps []proc, why string) {
	if startTime(e.child) != e.cstart {
		return
	}
	ids := identify(tree(ps, e.child, 0))
	logEvent(root, fmt.Sprintf("job=%s %s (of a guard that is gone): %s; stopping it (SIGQUIT, then SIGKILL)", e.job, e.label, why))
	reason := "stop of a binary whose guard is gone"
	signalLogged(root, e.job, map[int]uint64{e.child: e.cstart}, syscall.SIGQUIT, "test binary "+e.label, reason)
	go func() {
		time.Sleep(2 * time.Second)
		signalLogged(root, e.job, ids, syscall.SIGKILL, "test binary "+e.label+" or a process under it", reason)
	}()
}

// logEvent appends a line to events.log. It is best effort: a stop goes on when the log fails.
func logEvent(root, line string) { logTo(root, "events.log", line) }

// logTo appends a line, with the time, to the log name in root; best effort.
func logTo(root, name, line string) {
	f, err := os.OpenFile(filepath.Join(root, name), os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o644)
	if err != nil {
		fmt.Fprintf(os.Stderr, "memguard: %s: %v\n", name, err)
		return
	}
	fmt.Fprintf(f, "%s %s\n", time.Now().Format("2006-01-02T15:04:05"), line)
	f.Close()
}

// identify records the start times of pids, so that a later signal reaches only the processes that
// were listed: a pid is reused once its process ends and is reaped.
func identify(pids []int) map[int]uint64 {
	ids := map[int]uint64{}
	for _, p := range pids {
		if st := startTime(p); st != 0 {
			ids[p] = st
		}
	}
	return ids
}

// signalLogged sends sig to each process of ids that still is the process that was listed, in pid
// order, and appends one line per signal sent to signals.log: the job, the signal, the target pid, the
// target's role in the job and the reason. A process that has ended (or whose pid now names another
// process) gets no signal and no line. It returns the number of processes it signalled. Every signal
// that memguard sends goes through it, so that a signal that a job of the queue got from the queue
// can be found there; a signal that signals.log does not name came from outside the queue. The lines
// are kept apart from events.log, whose lines the wrapper reads as the stops of its job.
func signalLogged(root, job string, ids map[int]uint64, sig syscall.Signal, role, why string) int {
	pids := make([]int, 0, len(ids))
	for p := range ids {
		pids = append(pids, p)
	}
	sort.Ints(pids)
	sent := 0
	for _, p := range pids {
		if startTime(p) != ids[p] {
			continue
		}
		line := fmt.Sprintf("job=%s sent %s to pid %d (%s): %s", job, signalName(sig), p, role, why)
		if err := syscall.Kill(p, sig); err != nil {
			line += fmt.Sprintf(" (the signal failed: %v)", err)
		} else {
			sent++
		}
		logTo(root, "signals.log", line)
	}
	return sent
}

// signalName is the conventional name of sig, such as SIGQUIT.
func signalName(sig syscall.Signal) string {
	switch sig {
	case syscall.SIGHUP:
		return "SIGHUP"
	case syscall.SIGINT:
		return "SIGINT"
	case syscall.SIGQUIT:
		return "SIGQUIT"
	case syscall.SIGKILL:
		return "SIGKILL"
	case syscall.SIGTERM:
		return "SIGTERM"
	}
	return fmt.Sprintf("signal %d", int(sig))
}

// lazyProcesses lists the processes once per poll, on the first call.
func lazyProcesses() func() ([]proc, error) {
	var ps []proc
	var err error
	done := false
	return func() ([]proc, error) {
		if !done {
			ps, err = processes()
			done = true
		}
		return ps, err
	}
}
