package archtest

import (
	"path/filepath"
	"strings"
	"testing"
)

// The pass budget of lib.sh (sxir_pass_take, sxir_pass_undo): a job passes a queued exclusive job at most
// SXIR_BENCHLOCK_PASSES times, a refused take changes nothing, a take of several records is all or nothing, an undo gives
// back exactly what its take took, and a record whose runs/ file is gone is pruned. The state is read back from the file.
func TestExclusivePassBudgetTakesUndoesAndPrunes(t *testing.T) {
	needTools(t)
	state := t.TempDir()
	for _, rec := range []string{"e1.1", "e2.2"} {
		write(t, filepath.Join(state, "runs", rec), "state=queued seq=1 class=exclusive\n", 0o644)
	}
	script := `set -euo pipefail; . "$1"; sxir_state=$2
sxir_pass_take e1.1
echo "log: $(echo $sxir_pass_log)"
sxir_pass_take e1.1 && echo "second: ok"
if sxir_pass_take e1.1; then echo "third: taken"; else echo "third: refused"; fi
echo "after refusal: $(tr '\n' '|' < "$2/passes")"
sxir_pass_take e2.2 && sxir_pass_undo && echo "undone: $(tr '\n' '|' < "$2/passes")"
if sxir_pass_take e2.2 e1.1; then echo "pair: taken"; else echo "pair: refused"; fi
echo "pair refused leaves: $(tr '\n' '|' < "$2/passes")"
rm -f "$2/runs/e1.1"
sxir_pass_take e2.2 && echo "pruned: $(tr '\n' '|' < "$2/passes")"
`
	env := append(scriptEnv(t, state), "SXIR_BENCHLOCK_PASSES=2")
	out, err := runIn(t, state, env, "bash", "-c", script, "bash", scriptPath(t, "lib.sh"), state)
	if err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	want := []string{
		"log: count e1.1",
		"second: ok",
		"third: refused",
		"after refusal: count e1.1 2|",
		"undone: count e1.1 2|",
		"pair: refused",
		"pair refused leaves: count e1.1 2|",
		"pruned: count e2.2 1|",
	}
	for _, w := range want {
		if !strings.Contains(out, w+"\n") {
			t.Errorf("the output lacks %q:\n%s", w, out)
		}
	}
}
