package archtest

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// The window of a command's reservation history (hack/memguard-lib.sh mg_history_note): only clean runs advance it,
// each kept peak has the class of its run, and the copy of the plan before the window reads it.

// historyNotes returns a function that runs a bash script with hack/memguard-lib.sh sourced in a memory state dir of
// its own, and returns the history of key afterwards, and the environment of that state for hack/memguard.sh plan.
func historyNotes(t *testing.T, key string) (func(script string) string, []string) {
	t.Helper()
	needTools(t)
	mem := t.TempDir()
	base := slices.DeleteFunc(inheritedEnv(), func(kv string) bool {
		return strings.HasPrefix(kv, "SXIR_MEM") || strings.HasPrefix(kv, "SXIR_CPU") || strings.HasPrefix(kv, "SXIR_TIME_")
	})
	base = append(base, "SXIR_MEM_DIR="+mem, "SXIR_MEM_BUILD_DIR="+memDir(t), "SXIR_CPU_BUDGET=14", "SXIR_MEM_BUDGET_GB=32",
		"SXIR_MEM_LIGHT_RESERVE_GB=0")
	lib := filepath.Join(moduleRoot, "hack", "memguard-lib.sh")
	note := func(script string) string {
		t.Helper()
		if out, err := runIn(t, ".", base, "bash", "-c", `source "$1"; `+script, "bash", lib); err != nil {
			t.Fatalf("%s: %v: %s", script, err, out)
		}
		b, err := os.ReadFile(filepath.Join(mem, "reserve", "history", historyName(key)))
		if err != nil {
			t.Fatal(err)
		}
		return string(b)
	}
	return note, base
}

// planRes runs hack/memguard.sh plan in the environment base and returns the res it prints.
func planRes(t *testing.T, base []string, key, class string, env ...string) string {
	t.Helper()
	out, err := runIn(t, ".", append(slices.Clone(base), env...), filepath.Join(moduleRoot, "hack", "memguard.sh"), "plan", key, class)
	if err != nil {
		t.Fatalf("memguard.sh plan %s: %v: %s", key, err, out)
	}
	for _, kv := range strings.Fields(out) {
		if k, v, ok := strings.Cut(kv, "="); ok && k == "res" {
			return v
		}
	}
	t.Fatalf("memguard.sh plan printed no res: %s", out)
	return ""
}

// TestMemguardHistoryCountsOnlyCleanRuns checks that a stopped run (one that failed, or that memguard, its deadline or
// a signal stopped) never advances the window: below the window's largest peak it notes nothing, and above it it
// raises the newest run to its peak and class, evicting no run. A stopped first run is the command's one run. A
// clean run then evicts the oldest as before.
func TestMemguardHistoryCountsOnlyCleanRuns(t *testing.T) {
	note, _ := historyNotes(t, "key s")
	if got, want := note(`mg_history_note "key s" 900 heavy; for i in 1 2 3 4 5 6 7; do mg_history_note "key s" 100 heavy clean; done`),
		"900 key s\nclass heavy\npeaks 900/heavy"+strings.Repeat(" 100/heavy", 7)+"\n"; got != want {
		t.Fatalf("eight clean runs: %q, want %q", got, want)
	}
	full := note(`:`)
	if got := note(`mg_history_note "key s" 50 heavy stopped; mg_history_note "key s" 900 light stopped`); got != full {
		t.Errorf("stopped runs at most the largest peak: %q, want the history unchanged, %q", got, full)
	}
	if got, want := note(`mg_history_note "key s" 1000 light stopped`),
		"1000 key s\nclass light\npeaks 900/heavy"+strings.Repeat(" 100/heavy", 6)+" 1000/light\n"; got != want {
		t.Errorf("a stopped run above the largest peak: %q, want the newest run raised, %q", got, want)
	}
	if got, want := note(`mg_history_note "key s" 100 heavy`),
		"1000 key s\nclass light\npeaks"+strings.Repeat(" 100/heavy", 6)+" 1000/light 100/heavy\n"; got != want {
		t.Errorf("a clean run after it: %q, want the oldest evicted, %q", got, want)
	}

	note, _ = historyNotes(t, "key f")
	if got, want := note(`mg_history_note "key f" 70 light stopped`), "70 key f\nclass light\npeaks 70/light\n"; got != want {
		t.Errorf("a stopped first run: %q, want it as the one run, %q", got, want)
	}
	if out, err := runIn(t, ".", inheritedEnv(), "bash", "-c", `source "$1"; SXIR_MEM_DIR=$(mktemp -d); mg_history_note k 1 heavy failed`,
		"bash", filepath.Join(moduleRoot, "hack", "memguard-lib.sh")); err == nil || !strings.Contains(out, "clean or stopped") {
		t.Errorf("a run that is neither clean nor stopped: err=%v, want a refusal: %s", err, out)
	}
}

// TestMemguardHistoryClassFollowsTheLargestPeak checks the class line: it is the class of the run that holds the
// window's largest peak, the newest of them when several runs hold it, also after the run that held the largest
// peak left the window, whatever the class of the run that evicted it, and whatever characters of a class name
// (letters, digits, _ and -) it has.
func TestMemguardHistoryClassFollowsTheLargestPeak(t *testing.T) {
	note, _ := historyNotes(t, "key c")
	if got, want := note(`mg_history_note "key c" 100 heavy; mg_history_note "key c" 100 light`),
		"100 key c\nclass light\npeaks 100/heavy 100/light\n"; got != want {
		t.Errorf("equal peaks of two classes: %q, want the newest's class, %q", got, want)
	}
	if got, want := note(`mg_history_note "key c" 100 heavy`),
		"100 key c\nclass heavy\npeaks 100/heavy 100/light 100/heavy\n"; got != want {
		t.Errorf("a third equal peak: %q, want its class, %q", got, want)
	}
	note, _ = historyNotes(t, "key e")
	note(`mg_history_note "key e" 500 light; mg_history_note "key e" 300 heavy; for i in 1 2 3 4 5 6; do mg_history_note "key e" 100 light; done`)
	if got, want := note(`mg_history_note "key e" 100 light`),
		"300 key e\nclass heavy\npeaks 300/heavy"+strings.Repeat(" 100/light", 7)+"\n"; got != want {
		t.Errorf("the largest peak evicted by a run of another class: %q, want the class of the run now holding it, %q", got, want)
	}
	// A class name may hold digits, underscores and hyphens; a kept peak keeps it when a later run reads the window.
	note, _ = historyNotes(t, "key n")
	if got, want := note(`mg_history_note "key n" 300 cls_2-x; mg_history_note "key n" 100 heavy`),
		"300 key n\nclass cls_2-x\npeaks 300/cls_2-x 100/heavy\n"; got != want {
		t.Errorf("a class of digits, underscores and hyphens: %q, want %q", got, want)
	}
}

// TestMemguardHistoryPeaksPastTwoGiB checks that peaks past 2^31 bytes are written whole, on the first line and in
// the window.
func TestMemguardHistoryPeaksPastTwoGiB(t *testing.T) {
	note, _ := historyNotes(t, "key g")
	if got, want := note(`mg_history_note "key g" 5000000000 heavy; mg_history_note "key g" 40000000000 heavy stopped`),
		"40000000000 key g\nclass heavy\npeaks 40000000000/heavy\n"; got != want {
		t.Errorf("large peaks: %q, want %q", got, want)
	}
}

// TestMemguardPlanRerunOverTheWindow checks the plan of a rerun after a reservation stop with a windowed history: the
// stopped run's peak is noted as a stopped run, and the rerun plans the larger of the window's largest peak and the
// reservation it passed (SXIR_MEM_RERUN), with the margin, and at least twice the reservation it passed.
func TestMemguardPlanRerunOverTheWindow(t *testing.T) {
	const gib = 1 << 30
	const key = "go test ./x"
	note, base := historyNotes(t, key)
	note(fmt.Sprintf(`mg_history_note %q %d heavy; mg_history_note %q %d heavy`, key, 6*gib, key, 1*gib))
	rerun := func(bytes int) string { return fmt.Sprintf("SXIR_MEM_RERUN=%d", bytes) }
	// A stopped run below the window's largest peak notes nothing: the rerun plans from that peak or from what it passed.
	note(fmt.Sprintf(`mg_history_note %q %d heavy stopped`, key, 3*gib))
	if got, want := planRes(t, base, key, "heavy", rerun(4*gib)), fmt.Sprint(planMargin(6*gib)); got != want {
		t.Errorf("a rerun below the window: res=%s, want the window's largest peak with the margin, %s", got, want)
	}
	if got, want := planRes(t, base, key, "heavy", rerun(7*gib)), fmt.Sprint(2*7*gib); got != want {
		t.Errorf("a rerun above the window: res=%s, want twice the bytes it passed, %s", got, want)
	}
	// A stopped run above it raises the window, and the rerun plans from the raised peak.
	note(fmt.Sprintf(`mg_history_note %q %d heavy stopped`, key, 8*gib))
	if got, want := planRes(t, base, key, "heavy", rerun(4*gib)), fmt.Sprint(planMargin(8*gib)); got != want {
		t.Errorf("a rerun after a stopped run raised the window: res=%s, want %s", got, want)
	}
}

// TestMemguardHistoryReadByThePlanBeforeTheWindow checks that a copy of the scripts from before the window reads a
// windowed history as it read its own: the readers below are copied from hack/memguard.sh plan as it was then
// (3c3f99e47): the peak and the cpu and wall runs of a known command, and the class filter of the typical-peak scan.
func TestMemguardHistoryReadByThePlanBeforeTheWindow(t *testing.T) {
	note, _ := historyNotes(t, "key o")
	note(`mg_history_note "key o" 300 light; mg_history_note "key o" 900 heavy; mg_history_note "key o" 100 light
mg_history_cpu "key o" 150 4; mg_history_wall "key o" 30`)
	hist := note(`:`)
	if !strings.Contains(hist, "\npeaks ") {
		t.Fatalf("the history has no window: %q", hist)
	}
	dir := t.TempDir()
	f := filepath.Join(dir, "h")
	write(t, f, hist, 0o644)
	const oldReaders = `hist=$1
			peak=$(awk 'NR == 1 { print $1; exit }' "$hist")
			runs=$(awk 'NR > 1 && $1 == "cpu" { $1 = ""; print; exit }' "$hist")
			walls=$(awk 'NR > 1 && $1 == "wall" { $1 = ""; print; exit }' "$hist")
		case $peak in '' | *[!0-9]*) peak= ;; esac
echo "peak=$peak"; echo "runs=$runs"; echo "walls=$walls"
for class in heavy light; do
echo "$class: $(awk -v C="$class" 'FNR == 1 { l = $0 } FNR == 2 && $1 == "class" && $2 == C { print l }' "$hist")"
done`
	out, err := runIn(t, ".", inheritedEnv(), "bash", "-c", oldReaders, "bash", f)
	if err != nil {
		t.Fatalf("the old readers: %v: %s", err, out)
	}
	if want := "peak=900\nruns= 150/4\nwalls= 30\nheavy: 900 key o\nlight: \n"; out != want {
		t.Errorf("the old readers read %q, want %q", out, want)
	}
}
