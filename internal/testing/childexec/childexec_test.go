package childexec

import (
	"os"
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
		env  map[string]string
		want int
	}{
		{map[string]string{SlotsEnv: "3"}, 3},
		{map[string]string{SlotsEnv: "3", guardSoftEnv: "1", "GOMEMLIMIT": "68719476736"}, 3},
		{map[string]string{guardSoftEnv: "1", "GOMEMLIMIT": "4294967296"}, 1},  // a 4 GiB share
		{map[string]string{guardSoftEnv: "1", "GOMEMLIMIT": "1073741824"}, 1},  // less than one child: still one
		{map[string]string{guardSoftEnv: "1", "GOMEMLIMIT": "13958643712"}, 4}, // 13 GiB
	} {
		if got, why := plan(env(c.env)); got != c.want || why == "" {
			t.Errorf("plan(%v) = %d (%s), want %d", c.env, got, why, c.want)
		}
	}
	// No guard: as many as GOMAXPROCS. A GOMEMLIMIT that the guard did not set does not count.
	if got, _ := plan(env(map[string]string{"GOMEMLIMIT": "1073741824"})); got < 1 {
		t.Errorf("plan without a guard = %d", got)
	}
	defer func() {
		if recover() == nil {
			t.Error("a bad SXIR_TEST_CHILD_BUILDS was accepted")
		}
	}()
	plan(env(map[string]string{SlotsEnv: "0"}))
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
