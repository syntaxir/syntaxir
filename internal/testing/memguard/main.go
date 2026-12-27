// Command memguard keeps the tests that the team scripts and hack/gate.sh run within a machine-wide
// memory budget. macOS gives an unprivileged user no kernel-enforced memory limit (setrlimit refuses
// RLIMIT_AS, RLIMIT_DATA and RLIMIT_RSS, memorystatus_control needs root, and launchd ignores the
// jetsam limits of a user agent), so memguard measures and enforces the budget itself.
//
// Usage:
//
//	memguard exec BINARY ARGS...   run one test binary within the budget; a link to memguard whose
//	                               name ends in -exec does the same, for go test -exec
//	memguard watch PGID REPORT WRAPPER
//	                               watch one job: the process group PGID and its descendants, for
//	                               the wrapper WRAPPER, which waits for the job
//	memguard footprint PID         print the footprint of PID and its descendants, in bytes
//	memguard quit JOB-PREFIX REASON
//	                               send SIGQUIT to the running test binaries of the jobs whose id
//	                               starts with JOB-PREFIX (the ledger's exec entries), so that each
//	                               prints its stacks while the job goes on (benchstop.sh -q)
//
// The figure is the physical footprint of each process (proc_pid_rusage ri_phys_footprint on
// macOS, compressed memory included; VmRSS plus VmSwap on Linux), summed over a process and its
// descendants. A descendant that runs a set-id program (ps, top) or is another user's process
// counts zero: macOS lets only root read it, and the process list leaves it out. The environment
// configures it; hack/memguard.sh sets it:
//
//	SXIR_MEM_DIR         the machine's memory directory (required): bins/ is the ledger, with one
//	                     entry per guard and per watch, events.log has one line per stop, signals.log
//	                     one per signal that memguard or benchstop.sh sends, with its target and reason.
//	SXIR_MEM_BUDGET_GB   the budget in GiB (required).
//	SXIR_MEM_CAP_GB      the job's reservation in GiB, at most the budget (default the budget). A stop past
//	                     a cap below the budget says "memory reservation exceeded", which the wrapper reruns.
//	SXIR_MEM_PROCS       how many test binaries the job runs at once; the GOMEMLIMIT of each is its share
//	                     of the peak that the reservation was planned for, less its image and go command
//	                     (binaryLimit; default 1).
//	SXIR_MEM_SOFT        0 leaves GOMEMLIMIT alone (timed runs measure the product's own GC).
//	SXIR_MEM_JOB         the job's id, for the messages and events.log.
//	SXIR_MEM_POLL_MS     the poll interval of exec (default 100).
//	SXIR_MEM_WATCH_MS    the poll interval of watch (default 1000).
//	SXIR_MEM_REPORT      1 makes exec print each binary's peak when it ends.
//	SXIR_MEM_TRACE      a file that exec appends one line to per poll: the time, the child, the footprint of the
//	                     binary's tree, its own peak, the go command's footprint and the job group's (a measurement aid).
//	SXIR_MEM_AVAIL_PCT   the available memory, in percent of the machine's, below which watch counts the
//	                     machine short of memory (default 10; pressureRule).
//	SXIR_MEM_SWAP_GB     the swap growth a minute at which watch counts a machine short of memory as
//	                     paging out (default 1; pressureRule).
//	SXIR_TIME_DEADLINE   the deadline of the job that watch guards, in Unix seconds (default none): its
//	                     admission plus the run time it has left;
//	                     the wrapper sets it for the watch alone (hack/memguard-lib.sh mg_watch_start).
//
// The ledger holds what the machine's jobs use, each byte counted once: an exec entry counts its test
// binary and the binary's descendants, at least a reserve while the binary is small; a watch entry
// counts the rest of its job (the go command, compilers, linkers, scripts, node), so that the sum is
// the memory of all guarded work on the machine. Every guard and watch writes its entry at each poll
// and, under the ledger's lock, compares the sum with the budget. Over the budget, the largest entry
// that can act is stopped: an exec stops its binary, a watch its job. An entry whose owner has not
// written it for three of its polls (a hung guard) cannot act, and the next largest acts instead. An
// entry whose guard is gone while its binary still runs (a guard that was killed) stays in the ledger,
// measured by the others, until its binary ends; the others stop that binary when it is the largest.
//
// exec is the go test -exec program. It admits the binary only when the ledger leaves room for the
// reserve of a starting binary, or when no other test binary runs (a job's own processes may wait for
// this binary), and waits before it starts the binary otherwise, shortening the binary's -test.timeout
// by the wait so that the binary's own timeout still fires before go test's. While the binary runs it
// polls the footprint of the binary and its descendants. It stops the binary when that alone exceeds
// the budget, or as the largest entry of a sum over the budget. The stop sends SIGQUIT, so that Go
// prints the stacks that name the running test, then SIGKILL, writes "memory budget exceeded" to
// standard error and events.log, and exits 1. A test binary started inside a guarded binary (a test
// that runs go test) is counted with its parent and runs unguarded. The binary gets a temporary
// directory of its own as TMPDIR ($TMPDIR/sxir-mg-<pid>), which exec removes when the binary has ended,
// also when it was killed, so that the build caches and work directories of the go commands that a
// test runs never outlive it; a starting exec removes those of guards that are gone.
//
// watch is the job's guard: at every poll it measures the job's process group and the descendants of
// its leader. It stops the job when the whole job exceeds the budget, when its part is the largest
// entry of a sum over the budget, or when the machine is under memory pressure (the kernel's critical
// level twice in a row, or available memory below SXIR_MEM_AVAIL_PCT twice in a row while swap grows at
// SXIR_MEM_SWAP_GB a minute; used swap alone is no pressure; pressureRule) while the job holds
// an eighth of the budget or more, and when its wrapper (WRAPPER, the process that waits for the job)
// is gone, killed or already gone when the watch starts, so that a job with no one to report to does
// not run on. The stop writes the reason to REPORT, sends TERM to the group and
// the descendants, and KILL five seconds later. It also stops the job at its wall deadline
// (SXIR_TIME_DEADLINE): the reason then starts with "time limit exceeded", which the wrapper reports
// with exit 77 and never reruns, and the stop sends QUIT first to the job's test binaries (the children of
// its exec guards) alone, so that each prints the stacks of the test that hung while go test, which
// prints its output, still runs, then TERM three seconds later, and KILL thirty seconds after that. It ends when the group is gone, and writes
// the job's peak to REPORT.peak.
//
// memguard fails closed: when it cannot read a footprint of a process it started or of itself (other
// than a descendant that runs a set-id program or is another user's process, or one that has
// ended), list the processes, or read or write the ledger, it stops the binary or the job with the
// reason.
package main

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

type proc struct {
	pid, ppid, pgid int
	start           uint64
}

func main() {
	// go test -exec takes one word: a link to memguard whose name ends in -exec runs as exec.
	if strings.HasSuffix(filepath.Base(os.Args[0]), "-exec") {
		if len(os.Args) < 2 {
			usage()
		}
		os.Exit(runExec(os.Args[1], os.Args[2:]))
	}
	if len(os.Args) < 2 {
		usage()
	}
	switch os.Args[1] {
	case "exec":
		if len(os.Args) < 3 {
			usage()
		}
		os.Exit(runExec(os.Args[2], os.Args[3:]))
	case "watch":
		if len(os.Args) != 5 {
			usage()
		}
		pgid, err := strconv.Atoi(os.Args[2])
		if err != nil || pgid <= 1 {
			fatalf("watch: PGID must be a process group id, not %q", os.Args[2])
		}
		wrapper, err := strconv.Atoi(os.Args[4])
		if err != nil || wrapper <= 1 {
			fatalf("watch: WRAPPER must be the pid of the job's wrapper, not %q", os.Args[4])
		}
		os.Exit(runWatch(pgid, os.Args[3], wrapper))
	case "footprint":
		if len(os.Args) != 3 {
			usage()
		}
		pid, err := strconv.Atoi(os.Args[2])
		if err != nil {
			fatalf("footprint: PID must be a number, not %q", os.Args[2])
		}
		ps, err := processes()
		if err != nil {
			fatalf("footprint: %v", err)
		}
		fp, err := sumFootprint(tree(ps, pid, 0))
		if err != nil {
			fatalf("footprint: %v", err)
		}
		fmt.Println(fp)
	case "quit":
		if len(os.Args) != 4 || os.Args[2] == "" {
			usage()
		}
		os.Exit(runQuit(os.Args[2], os.Args[3]))
	default:
		usage()
	}
}

func usage() {
	fmt.Fprintln(os.Stderr, "usage: memguard exec BINARY ARGS... | memguard watch PGID REPORT WRAPPER | memguard footprint PID | memguard quit JOB-PREFIX REASON")
	os.Exit(2)
}

// fatalf reports a configuration or system error. memguard fails closed: it never runs a binary
// that it cannot guard.
func fatalf(format string, args ...any) {
	fmt.Fprintf(os.Stderr, "memguard: "+format+"\n", args...)
	os.Exit(125)
}

const gib = 1 << 30

func gb(b uint64) string { return strconv.FormatFloat(float64(b)/gib, 'f', 2, 64) }

// config is the environment of memguard.
type config struct {
	dir    string
	budget uint64 // the machine's budget: the ledger's sum stays within it
	cap    uint64 // the job's reservation (SXIR_MEM_CAP_GB, at most the budget): the job's own work stays within it
	procs  int
	soft   bool
	job    string
}

func loadConfig() config {
	c := config{dir: os.Getenv("SXIR_MEM_DIR"), procs: 1, soft: os.Getenv("SXIR_MEM_SOFT") != "0", job: os.Getenv("SXIR_MEM_JOB")}
	if c.dir == "" {
		fatalf("SXIR_MEM_DIR is not set: run through hack/memguard.sh env")
	}
	g, err := strconv.ParseFloat(os.Getenv("SXIR_MEM_BUDGET_GB"), 64)
	if err != nil || g <= 0 {
		fatalf("SXIR_MEM_BUDGET_GB must be a positive number of GiB, not %q", os.Getenv("SXIR_MEM_BUDGET_GB"))
	}
	c.budget = uint64(g * gib)
	c.cap = c.budget
	if s := os.Getenv("SXIR_MEM_CAP_GB"); s != "" {
		r, err := strconv.ParseFloat(s, 64)
		if err != nil || r <= 0 || r > g {
			fatalf("SXIR_MEM_CAP_GB must be a positive number of GiB, at most SXIR_MEM_BUDGET_GB (%s), not %q", os.Getenv("SXIR_MEM_BUDGET_GB"), s)
		}
		c.cap = uint64(r * gib)
	}
	if s := os.Getenv("SXIR_MEM_PROCS"); s != "" {
		if c.procs, err = strconv.Atoi(s); err != nil || c.procs < 1 {
			fatalf("SXIR_MEM_PROCS must be a positive integer, not %q", s)
		}
	}
	return c
}

// overCap is the reason of a guard whose work passed its share: the job's reservation when the job
// reserved less than the budget, else the machine budget. The reservation stop is the one a wrapper
// answers by running the job again (hack/memguard-lib.sh mg_rerun_how).
func overCap(c config, have uint64, who string) string {
	if c.cap < c.budget {
		return fmt.Sprintf("memory reservation exceeded: %s GB > %s GB reserved for the job (%s)", gb(have), gb(c.cap), who)
	}
	return fmt.Sprintf("memory budget exceeded: %s GB > %s GB (%s)", gb(have), gb(c.budget), who)
}

// envInt reads a positive integer setting with a default.
func envInt(name string, def int) int {
	s := os.Getenv(name)
	if s == "" {
		return def
	}
	n, err := strconv.Atoi(s)
	if err != nil || n < 1 {
		fatalf("%s must be a positive integer, not %q", name, s)
	}
	return n
}

// tree returns the process pid and its descendants when pid is positive, and the members of
// process group pgid and their descendants when pgid is positive.
func tree(ps []proc, pid, pgid int) []int {
	kids := map[int][]int{}
	for _, p := range ps {
		kids[p.ppid] = append(kids[p.ppid], p.pid)
	}
	seen := map[int]bool{}
	var out []int
	var add func(int)
	add = func(p int) {
		if seen[p] {
			return
		}
		seen[p] = true
		out = append(out, p)
		for _, k := range kids[p] {
			add(k)
		}
	}
	if pid > 0 {
		add(pid)
	}
	if pgid > 0 {
		for _, p := range ps {
			if p.pgid == pgid {
				add(p.pid)
			}
		}
	}
	return out
}

// sumFootprint sums the footprints of pids. A process that ended since it was listed counts zero,
// and so does one that has started a set-id program since (setID), which the process list leaves
// out as well; any other failure to read a footprint is an error.
func sumFootprint(pids []int) (uint64, error) {
	var t uint64
	for _, p := range pids {
		f, err := measure(p)
		if err != nil {
			if gone(err) || setID(p, err) {
				continue
			}
			return 0, fmt.Errorf("the footprint of process %d: %w", p, err)
		}
		t += f
	}
	return t, nil
}

// fault makes footprint reads fail on purpose, for the tests of the fail-closed paths:
// SXIR_MEMGUARD_FAULT=footprint:N fails every read after the first N.
var fault = func() func() error {
	f, n, ok := strings.Cut(os.Getenv("SXIR_MEMGUARD_FAULT"), ":")
	left, err := strconv.Atoi(n)
	if !ok || f != "footprint" || err != nil {
		return func() error { return nil }
	}
	return func() error {
		if left > 0 {
			left--
			return nil
		}
		return errors.New("injected footprint failure (SXIR_MEMGUARD_FAULT)")
	}
}()

// measure is footprint behind the fault injection of the tests.
func measure(pid int) (uint64, error) {
	if err := fault(); err != nil {
		return 0, err
	}
	return footprint(pid)
}
