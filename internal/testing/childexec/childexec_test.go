package childexec

import (
	"context"
	"errors"
	"os"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"
)

func TestMain(m *testing.M) {
	os.Setenv(SlotsEnv, "2")
	os.Exit(m.Run())
}

func TestPlan(t *testing.T) {
	env := func(kv map[string]string) func(string) string { return func(k string) string { return kv[k] } }
	for _, c := range []struct {
		env   map[string]string
		procs int
		want  int
	}{
		{map[string]string{SlotsEnv: "3"}, 8, 3},
		{map[string]string{SlotsEnv: "3", guardSoftEnv: "1", "GOMEMLIMIT": "68719476736"}, 8, 3},
		{map[string]string{SlotsEnv: "3"}, 1, 3},                                  // the variable is taken as set
		{map[string]string{guardSoftEnv: "1", "GOMEMLIMIT": "4294967296"}, 8, 1},  // a 4 GiB share
		{map[string]string{guardSoftEnv: "1", "GOMEMLIMIT": "1073741824"}, 8, 1},  // less than one child: still one
		{map[string]string{guardSoftEnv: "1", "GOMEMLIMIT": "13958643712"}, 8, 2}, // 13 GiB: half of it holds two children
		{map[string]string{guardSoftEnv: "1", "GOMEMLIMIT": "34359738368"}, 4, 4}, // 32 GiB, 4 threads: the threads bound it
		{map[string]string{guardSoftEnv: "1", "GOMEMLIMIT": "34359738368"}, 0, 1}, // never below one
		{map[string]string{guardSoftEnv: "1", "GOMEMLIMIT": "34359738368"}, 16, 5},
		{map[string]string{"GOMEMLIMIT": "1073741824"}, 6, 6}, // a GOMEMLIMIT that the guard did not set does not count
		{map[string]string{}, 6, 6},
	} {
		if got, why := plan(env(c.env), c.procs); got != c.want || why == "" {
			t.Errorf("plan(%v, %d) = %d (%s), want %d", c.env, c.procs, got, why, c.want)
		}
	}
	defer func() {
		if recover() == nil {
			t.Error("a bad SXIR_TEST_CHILD_BUILDS was accepted")
		}
	}()
	plan(env(map[string]string{SlotsEnv: "0"}), 4)
}

// The binary's limit gives up ChildBytes for each child that holds a slot, down to half the guard's limit, and the
// guard's limit is read only when the guard set it.
func TestHeapLimit(t *testing.T) {
	const gib = 1 << 30
	for _, c := range []struct {
		limit uint64
		n     int
		size  uint64
	}{
		{13 * gib, 2, 3 * gib},          // 2 slots of half of 13 GiB: ChildBytes
		{13 * gib, 3, 13 * gib / 2 / 3}, // 3 slots (SXIR_TEST_CHILD_BUILDS) share the half
		{4 * gib, 1, 2 * gib},           // one slot in a limit below two children: half the limit
		{0, 2, 0},                       // no guard: no size
	} {
		if got := slotBytes(c.limit, c.n); got != c.size {
			t.Errorf("slotBytes(%d GiB, %d) = %d, want %d", c.limit/gib, c.n, got, c.size)
		}
		// The heap and the children together stay within the limit, the heap at least half of it.
		for n := 0; n <= c.n && c.limit != 0; n++ {
			h := heapLimit(c.limit, c.size, n)
			if h+uint64(n)*c.size != c.limit || h < c.limit/2 {
				t.Errorf("heapLimit(%d GiB, %d, %d) = %d, which with the children is not the limit or is below half of it", c.limit/gib, c.size, n, h)
			}
		}
	}
	env := func(kv map[string]string) func(string) string { return func(k string) string { return kv[k] } }
	if got := guardLimit(env(map[string]string{"GOMEMLIMIT": "1073741824"})); got != 0 {
		t.Errorf("a GOMEMLIMIT that the guard did not set gave the limit %d", got)
	}
	if got := guardLimit(env(map[string]string{guardSoftEnv: "1", "GOMEMLIMIT": "1073741824"})); got != gib {
		t.Errorf("the guard's GOMEMLIMIT of 1 GiB gave the limit %d", got)
	}
}

// TestHeldSetsTheMemoryLimit checks that a slot taken lowers the binary's memory limit by its size and that a slot
// given back raises it again, and that a child of a guarded binary gets the slot's size as its GOMEMLIMIT.
func TestHeldSetsTheMemoryLimit(t *testing.T) {
	const gib = 1 << 30
	Slots()
	saved, savedGuard, savedSet := slotSize, slotGuard, setLimit
	t.Cleanup(func() { slotSize, slotGuard, setLimit = saved, savedGuard, savedSet })
	t.Setenv(guardSoftEnv, "1")
	t.Setenv("GOMEMLIMIT", strconv.Itoa(8*gib))
	slotSize, slotGuard = 1*gib, 8*gib
	var got []int64
	setLimit = func(n int64) { got = append(got, n) }
	held(1)
	held(1)
	held(-1)
	held(-1)
	if want := []int64{7 * gib, 6 * gib, 7 * gib, 8 * gib}; !slices.Equal(got, want) {
		t.Errorf("the memory limits set as two children came and went: %v, want %v", got, want)
	}
	// The limit is the one read once: a GOMEMLIMIT unset since then changes nothing.
	os.Unsetenv("GOMEMLIMIT")
	got = nil
	held(1)
	held(-1)
	if want := []int64{7 * gib, 8 * gib}; !slices.Equal(got, want) {
		t.Errorf("the memory limits after GOMEMLIMIT went from the environment: %v, want %v", got, want)
	}
	t.Setenv("GOMEMLIMIT", strconv.Itoa(8*gib))
	limitOf := func(env []string) string {
		v := "none"
		for _, kv := range env {
			if x, ok := strings.CutPrefix(kv, "GOMEMLIMIT="); ok {
				v = x
			}
		}
		return v
	}
	for _, c := range []struct {
		name string
		env  []string
		want string
	}{
		{"the inherited environment", nil, strconv.Itoa(gib)},
		{"an environment with the binary's limit", append(os.Environ(), "X=1"), strconv.Itoa(gib)},
		{"an explicit limit", []string{"GOMEMLIMIT=12345"}, "12345"},
		{"a limit left out", []string{"PATH=/bin"}, "none"},
	} {
		cmd := Command("node", "x.js")
		cmd.Env = c.env
		cmd.prepare()
		if got := limitOf(cmd.Env); got != c.want {
			t.Errorf("%s: the child's GOMEMLIMIT is %s, want %s", c.name, got, c.want)
		}
	}
}

func TestOneBuild(t *testing.T) {
	for in, want := range map[string]string{
		"":                       "-p=1",
		"-trimpath -p=8":         "-trimpath -p=1",
		"-mod=mod --p=2":         "-mod=mod -p=1",
		"-exec=/x/memguard -p=3": "-exec=/x/memguard -p=1",
	} {
		if got := OneBuild(in); got != want {
			t.Errorf("OneBuild(%q) = %q, want %q", in, got, want)
		}
	}
}

// TestSlotsBoundChildren checks that no more children run at once than there are slots, and that the
// children of a Worker hold none.
func TestSlotsBoundChildren(t *testing.T) {
	if n, _ := Slots(); n != 2 {
		t.Fatalf("Slots() = %d, want the 2 of TestMain", n)
	}
	var mu sync.Mutex
	most := 0
	stop := make(chan struct{})
	done := make(chan struct{})
	go func() {
		defer close(done)
		for {
			select {
			case <-stop:
				return
			default:
			}
			mu.Lock()
			most = max(most, len(slots))
			mu.Unlock()
			time.Sleep(time.Millisecond)
		}
	}()
	start := time.Now()
	var wg sync.WaitGroup
	for range 6 {
		wg.Go(func() {
			if err := Command("sleep", "0.2").Run(); err != nil {
				t.Error(err)
			}
		})
	}
	wg.Wait()
	close(stop)
	<-done
	if most != 2 {
		t.Errorf("at most %d slots were held at once, want 2", most)
	}
	if d := time.Since(start); d < 550*time.Millisecond {
		t.Errorf("six children of 0.2 s ran in %v with 2 slots, want three rounds", d)
	}
	w := Worker("sleep", "0.1")
	if err := w.Start(); err != nil {
		t.Fatal(err)
	}
	if len(slots) != 0 {
		t.Errorf("a worker holds %d slots", len(slots))
	}
	if err := w.Wait(); err != nil {
		t.Fatal(err)
	}
	release := Acquire()
	if len(slots) != 1 {
		t.Errorf("Acquire holds %d slots", len(slots))
	}
	release()
	release()
	if len(slots) != 0 {
		t.Errorf("a released job holds %d slots", len(slots))
	}
}

// TestGoChildBuildsOnePackage checks that a go child runs with GOFLAGS -p=1, whatever GOFLAGS it was given.
func TestGoChildBuildsOnePackage(t *testing.T) {
	cmd := Command("go", "env", "GOFLAGS")
	cmd.Env = append(os.Environ(), "GOFLAGS=-trimpath -p=8")
	out, err := cmd.Output()
	if err != nil {
		t.Fatal(err)
	}
	if got := strings.TrimSpace(string(out)); got != "-trimpath -p=1" {
		t.Errorf("the go child has GOFLAGS %q, want -trimpath -p=1", got)
	}
}

// TestBoundStartsWithTheSlot checks that the bound of CommandWithin and Elapsed start once the child holds
// its slot: with every slot held for longer than the bound, a child that runs within its bound is not
// stopped and its Elapsed leaves out the wait; a child that passes its bound is stopped with the cause.
func TestBoundStartsWithTheSlot(t *testing.T) {
	errBound := errors.New("the bound")
	n, _ := Slots()
	var held []func()
	for range n {
		held = append(held, Acquire())
	}
	const wait = 600 * time.Millisecond
	time.AfterFunc(wait, func() {
		for _, release := range held {
			release()
		}
	})
	start := time.Now()
	cmd := CommandWithin(context.Background(), 400*time.Millisecond, errBound, "sleep", "0.1")
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("a child within its bound, after a wait for its slot longer than the bound: %v (%v) %s", err, context.Cause(cmd.Context()), out)
	}
	if total := time.Since(start); total < wait {
		t.Fatalf("the child ran after %v, before the slots were given back at %v", total, wait)
	}
	if e := cmd.Elapsed(); e < 100*time.Millisecond || e >= wait {
		t.Errorf("Elapsed = %v, want the child's run of 0.1 s without the wait of %v", e, wait)
	}
	over := CommandWithin(context.Background(), 100*time.Millisecond, errBound, "sleep", "5")
	if err := over.Run(); err == nil || !errors.Is(context.Cause(over.Context()), errBound) {
		t.Errorf("a child past its bound: %v, cause %v; want it stopped with the bound's cause", err, context.Cause(over.Context()))
	}
	if e := over.Elapsed(); e >= 5*time.Second {
		t.Errorf("a child stopped at its bound ran %v", e)
	}
}

// TestWaitEndsWithTheContext checks that a child whose context ends while it waits for a slot fails with
// the context's cause, without a slot and without running.
func TestWaitEndsWithTheContext(t *testing.T) {
	n, _ := Slots()
	var held []func()
	for range n {
		held = append(held, Acquire())
	}
	defer func() {
		for _, release := range held {
			release()
		}
	}()
	errGone := errors.New("the test gave up")
	ctx, cancel := context.WithTimeoutCause(context.Background(), 100*time.Millisecond, errGone)
	defer cancel()
	marker := t.TempDir() + "/ran"
	for name, run := range map[string]func() error{
		"Run": CommandContext(ctx, "touch", marker).Run,
		"Output": func() error {
			_, err := CommandWithin(ctx, time.Minute, errors.New("bound"), "touch", marker).Output()
			return err
		},
	} {
		if err := run(); !errors.Is(err, errGone) {
			t.Errorf("%s with every slot held past its context: %v, want the context's cause", name, err)
		}
	}
	if len(slots) != n {
		t.Errorf("%d slots held, want the test's %d", len(slots), n)
	}
	if _, err := os.Stat(marker); err == nil {
		t.Error("a child whose context ended during the wait ran")
	}
}
