// Package childexec runs the child processes of tests, within a limit on how many run at once in a
// test binary.
//
// A test that builds a generated program runs a go command, and a test of the TypeScript backend runs
// node or tsc; each such child takes memory of its own, beside the test binary, and the parallel tests
// of a package would otherwise run as many of them as they run tests. Every go, node and tsc child of a
// test is made by Command, CommandContext or CommandWithin (internal/testing/archtest checks it), and
// holds one slot while it runs: at most Slots children run at once in the binary. Other children made
// here, such as git, hold a slot as well; they are few and brief. A go child also builds one package
// at a time (GOFLAGS -p=1), so that a slot is one compile and the children of a binary take at most
// Slots times the memory of one compile.
//
// The number of slots is SXIR_TEST_CHILD_BUILDS when it is set. Otherwise, in a binary that the memory
// guard runs (hack/memguard.sh), it is half the binary's memory limit (the GOMEMLIMIT that the guard set)
// over ChildBytes, at least 1 and at most GOMAXPROCS; and in a binary that no guard runs, GOMAXPROCS, as many
// as the parallel tests. A slot is one compile, about one thread, so slots past the binary's threads would
// add memory and no speed.
//
// The guard's limit is the binary's share of the job's planned peak, and the children count in that share
// too: the guard measures a binary with its children. So in a guarded binary each slot has a size, ChildBytes or
// less, such that the slots together take at most half the limit: a binary whose limit is below two children
// gets one slot of half its limit, and SXIR_TEST_CHILD_BUILDS slots share that half. A child gets its slot's size
// as its GOMEMLIMIT, and while children hold slots, the binary's own limit is lowered by the size of each
// (debug.SetMemoryLimit), going back up as they end. The limit of the binary and those of its children then add
// up to at most the binary's share, one limit per process: a go child's own children (the compiler, a test binary)
// inherit the slot's GOMEMLIMIT as theirs, so a slot bounds each process of a child's tree, not the tree. A go
// child builds one package at a time, so its tree is the go command and one compile, of which the go command is
// small. They are soft limits: a heap or a child whose live memory passes its limit grows past
// it, the guard stops the job at its reservation, and the job reruns with the peak it reached, as a binary
// without children does. A node or tsc child does not read GOMEMLIMIT; its memory counts in the binary's limit all
// the same.
package childexec

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"runtime/debug"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"
)

// SlotsEnv is the environment variable that sets the number of slots.
const SlotsEnv = "SXIR_TEST_CHILD_BUILDS"

// ChildBytes is the memory planned for one child: a go command that compiles one large generated
// package, or a node or tsc process.
const ChildBytes = 3 << 30

// guardSoftEnv marks a GOMEMLIMIT that the memory guard set (internal/testing/memguard).
const guardSoftEnv = "SXIR_MEM_GOMEMLIMIT_SET"

var (
	slotsOnce sync.Once
	slots     chan struct{}
	slotsN    int
	slotSize  uint64 // the memory of one slot in a guarded binary, or 0
	slotGuard uint64 // the GOMEMLIMIT that the guard set, read once, or 0
	slotsWhy  string
	shown     sync.Once
)

// Slots returns the number of children of go, node or tsc that may run at once in the binary, and how
// it was chosen.
func Slots() (int, string) {
	slotsOnce.Do(func() {
		slotsN, slotsWhy = plan(os.Getenv, runtime.GOMAXPROCS(0))
		slotGuard = guardLimit(os.Getenv)
		slotSize = slotBytes(slotGuard, slotsN)
		slots = make(chan struct{}, slotsN)
	})
	return slotsN, slotsWhy
}

// plan chooses the number of slots from the environment that getenv reads and the binary's GOMAXPROCS, procs.
func plan(getenv func(string) string, procs int) (int, string) {
	if v := getenv(SlotsEnv); v != "" {
		if n, err := strconv.Atoi(v); err == nil && n > 0 {
			return n, SlotsEnv + "=" + v
		}
		panic(fmt.Sprintf("childexec: %s must be a positive integer, not %q", SlotsEnv, v))
	}
	if getenv(guardSoftEnv) == "1" {
		if share, err := strconv.ParseUint(getenv("GOMEMLIMIT"), 10, 64); err == nil {
			byMem := max(1, int(share/(2*ChildBytes)))
			if procs < byMem {
				return max(1, procs), fmt.Sprintf("GOMAXPROCS, below the %d children of half the memory share of the binary, %d MiB, at %d MiB a child", byMem, share>>20, uint64(ChildBytes)>>20)
			}
			return byMem, fmt.Sprintf("half the memory share of the binary, %d MiB, at %d MiB a child", share>>20, uint64(ChildBytes)>>20)
		}
	}
	return max(1, procs), "GOMAXPROCS, with no memory guard"
}

// acquire takes a slot, waiting until one is free or ctx ends, and prints the number of slots once in a
// verbose run. It returns the error of ctx, and takes no slot, when ctx ends first.
func acquire(ctx context.Context) error {
	n, why := Slots()
	shown.Do(func() {
		if testing.Testing() && testing.Verbose() {
			fmt.Printf("childexec: at most %d children at once (%s)\n", n, why)
		}
	})
	select {
	case slots <- struct{}{}:
		held(1)
		return nil
	case <-ctx.Done():
		return context.Cause(ctx)
	}
}

func releaseSlot() {
	held(-1)
	<-slots
}

var (
	heldMu sync.Mutex
	heldN  int
	// setLimit sets the binary's memory limit; a test replaces it.
	setLimit = func(n int64) { debug.SetMemoryLimit(n) }
)

// held counts a slot taken (+1) or given back (-1) and sets the binary's memory limit for the children that
// hold slots: the guard's limit less the size of a slot for each (heapLimit). Without a limit set by the guard it
// changes nothing.
func held(d int) {
	Slots()
	heldMu.Lock()
	defer heldMu.Unlock()
	heldN += d
	if slotSize != 0 {
		setLimit(int64(heapLimit(slotGuard, slotSize, heldN)))
	}
}

// guardLimit returns the GOMEMLIMIT that the memory guard set, read through getenv, or 0.
func guardLimit(getenv func(string) string) uint64 {
	if getenv(guardSoftEnv) != "1" {
		return 0
	}
	n, err := strconv.ParseUint(getenv("GOMEMLIMIT"), 10, 64)
	if err != nil {
		return 0
	}
	return n
}

// slotBytes is the size of each of n slots in a binary whose guard set limit (0 for none, when it is 0 too):
// ChildBytes, or less, so that the n slots take at most half the limit.
func slotBytes(limit uint64, n int) uint64 {
	if limit == 0 {
		return 0
	}
	return min(ChildBytes, limit/2/uint64(max(n, 1)))
}

// heapLimit is the memory limit of a binary whose guard set limit, while n children hold slots of size each. The
// slots take at most half the limit, so it is at least half the limit.
func heapLimit(limit, size uint64, n int) uint64 {
	return limit - min(uint64(max(n, 0))*size, limit)
}

// Cmd is a child of a test: an exec.Cmd whose Run, Output, CombinedOutput and Start hold a slot while
// the child runs. Set its fields as those of an exec.Cmd; run it only through its own methods.
type Cmd struct {
	*exec.Cmd
	held   bool
	worker bool
	// The bound of CommandWithin: limit from the moment the child holds its slot, after which ctx ends
	// with cause.
	limit  time.Duration
	cause  error
	ctx    context.Context
	cancel context.CancelCauseFunc
	timer  *time.Timer
	// wait is the context of the wait for a slot: that of CommandContext or CommandWithin, or none.
	wait context.Context
	// began and ended are when the child took its slot and when it gave it back (Elapsed).
	began, ended time.Time
}

// Command returns the child that runs name with args, as exec.Command does.
func Command(name string, args ...string) *Cmd {
	return &Cmd{Cmd: exec.Command(name, args...), wait: context.Background()}
}

// CommandContext returns the child that runs name with args under ctx, as exec.CommandContext does.
func CommandContext(ctx context.Context, name string, args ...string) *Cmd {
	return &Cmd{Cmd: exec.CommandContext(ctx, name, args...), wait: ctx}
}

// CommandWithin returns the child that runs name with args under ctx, as CommandContext does, and that
// is also killed limit after it takes its slot, when Context ends with cause. The wait for the slot does
// not count against limit, so a bound measures the child's own run, as does Elapsed.
func CommandWithin(ctx context.Context, limit time.Duration, cause error, name string, args ...string) *Cmd {
	inner, cancel := context.WithCancelCause(ctx)
	return &Cmd{Cmd: exec.CommandContext(inner, name, args...), limit: limit, cause: cause, ctx: inner, cancel: cancel, wait: ctx}
}

// Context returns the context of a child of CommandWithin: it ends with the cause of CommandWithin when
// the child passed its bound, and when ctx ends.
func (c *Cmd) Context() context.Context { return c.ctx }

// Elapsed returns how long the child held its slot: from the slot taken to the child's end, without the
// wait for the slot.
func (c *Cmd) Elapsed() time.Duration { return c.ended.Sub(c.began) }

// begin takes a slot for the child and starts its bound. It fails, taking no slot, when the child's
// context ends during the wait.
func (c *Cmd) begin() error {
	if err := acquire(c.wait); err != nil {
		return err
	}
	c.began = time.Now()
	if c.limit > 0 {
		c.timer = time.AfterFunc(c.limit, func() { c.cancel(c.cause) })
	}
	return nil
}

// finish stops the child's bound, releases the context of CommandWithin (whose cause stays that of the
// bound if the bound ended it) and gives back its slot.
func (c *Cmd) finish() {
	c.ended = time.Now()
	if c.timer != nil {
		c.timer.Stop()
	}
	if c.cancel != nil {
		c.cancel(nil)
	}
	releaseSlot()
}

// Worker returns a long-lived child that serves the jobs of a pool or of a session, such as a node process
// that runs one script after another: its Start and Wait hold no slot, since it waits between jobs, and
// a caller that hands it a job that builds or runs a program holds a slot for the job with Acquire.
func Worker(name string, args ...string) *Cmd {
	return &Cmd{Cmd: exec.Command(name, args...), worker: true}
}

// Acquire takes a slot for a job of a Worker, and returns the function that gives it back.
func Acquire() (release func()) {
	acquire(context.Background())
	return sync.OnceFunc(releaseSlot)
}

// prepare gives a child of a guarded binary its slot's size as its GOMEMLIMIT in place of the binary's own, and a
// go child the GOFLAGS -p=1: one package built at a time. A child whose environment the test set keeps a GOMEMLIMIT
// of its own, or none when the test left it out; only the binary's limit, inherited, becomes the slot's.
func (c *Cmd) prepare() {
	Slots()
	env := c.Env
	if slotSize != 0 && !c.worker {
		if env == nil {
			env = os.Environ()
		}
		inherited := "GOMEMLIMIT=" + strconv.FormatUint(slotGuard, 10)
		last := ""
		for _, kv := range env {
			if strings.HasPrefix(kv, "GOMEMLIMIT=") {
				last = kv // the last one counts
			}
		}
		if last == inherited {
			env = append(env, "GOMEMLIMIT="+strconv.FormatUint(slotSize, 10))
		}
		c.Env = env
	}
	if filepath.Base(c.Path) != "go" && filepath.Base(c.Args[0]) != "go" {
		return
	}
	if env == nil {
		env = os.Environ()
	}
	flags := ""
	for _, kv := range env {
		if v, ok := strings.CutPrefix(kv, "GOFLAGS="); ok {
			flags = v // the last one counts
		}
	}
	c.Env = append(env, "GOFLAGS="+OneBuild(flags))
}

// OneBuild returns goflags, a GOFLAGS value, with its -p flags replaced by -p=1.
func OneBuild(goflags string) string {
	var out []string
	for _, f := range strings.Fields(goflags) {
		if f == "-p" || strings.HasPrefix(f, "-p=") || strings.HasPrefix(f, "--p=") {
			continue
		}
		out = append(out, f)
	}
	return strings.Join(append(out, "-p=1"), " ")
}

// ModuleGoFlags returns the GOFLAGS entry of the environment of a go command that builds or tests the
// packages of this module: the build flags that the tree declares in hack/goflags, so that the command
// shares the build cache with the other commands of the tree, and then flags. It leaves out the GOFLAGS of
// the test process, which may hold the flags for building generated programs (codegentest.SetGoFlags).
func ModuleGoFlags(flags ...string) string {
	return "GOFLAGS=" + strings.Join(append(treeFlags(), flags...), " ")
}

// treeFlags returns the flags of hack/goflags, read as hack/build-flags.sh reads them. The tree is the
// nearest directory above the working directory that has a go.mod; tests run in the directory of their
// package.
func treeFlags() []string {
	dir, err := os.Getwd()
	if err != nil {
		panic(err)
	}
	for {
		if _, err := os.Stat(filepath.Join(dir, "go.mod")); err == nil {
			break
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			panic("childexec: no go.mod above the working directory")
		}
		dir = parent
	}
	text, err := os.ReadFile(filepath.Join(dir, "hack", "goflags"))
	if err != nil {
		panic(err)
	}
	var flags []string
	for line := range strings.Lines(string(text)) {
		line, _, _ = strings.Cut(line, "#")
		flags = append(flags, strings.Fields(line)...)
	}
	return flags
}

// Run starts the child and waits for it, holding a slot (a Worker holds none).
func (c *Cmd) Run() error {
	if err := c.Start(); err != nil {
		return err
	}
	return c.Wait()
}

// Output runs the child and returns its standard output, holding a slot, as exec.Cmd.Output does.
func (c *Cmd) Output() ([]byte, error) {
	c.prepare()
	if err := c.begin(); err != nil {
		return nil, err
	}
	defer c.finish()
	return c.Cmd.Output()
}

// CombinedOutput runs the child and returns its standard output and error, holding a slot, as
// exec.Cmd.CombinedOutput does.
func (c *Cmd) CombinedOutput() ([]byte, error) {
	c.prepare()
	if err := c.begin(); err != nil {
		return nil, err
	}
	defer c.finish()
	return c.Cmd.CombinedOutput()
}

// Start takes a slot and starts the child; Wait gives the slot back. A child that fails to start gives it
// back at once. A Worker starts without a slot.
func (c *Cmd) Start() error {
	c.prepare()
	if c.worker {
		return c.Cmd.Start()
	}
	if err := c.begin(); err != nil {
		return err
	}
	if err := c.Cmd.Start(); err != nil {
		c.finish()
		return err
	}
	c.held = true
	return nil
}

// Wait waits for the child that Start started, as exec.Cmd.Wait does, and gives back its slot.
func (c *Cmd) Wait() error {
	err := c.Cmd.Wait()
	if c.held {
		c.held = false
		c.finish()
	}
	return err
}
