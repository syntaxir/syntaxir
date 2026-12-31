package archtest

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

// TestReadyWithdrawCoversEveryCopy checks ready.sh --withdraw on the READY copies of one branch at one tip: one call
// takes back every outstanding copy, --copy takes back one copy alone, a copy already withdrawn is refused, and a
// WITHDRAWN line written without a copy number covers the earliest copy.
func TestReadyWithdrawCoversEveryCopy(t *testing.T) {
	r := newGoldenRepo(t)
	train := filepath.Join(r.state, "landing-train.md")
	if err := os.MkdirAll(r.state, 0o755); err != nil {
		t.Fatal(err)
	}
	const ready = "READY fix/x 7f66bb319a base 1111111aa | scope | checks | %s\n"
	reset := func(content string) { write(t, train, content, 0o644) }
	appendLine := func(line string) { write(t, train, mustRead(t, train)+line, 0o644) }
	count := func(out, want string) int { return strings.Count(out, want) }
	// Each new line carries the day of the call, so the test accepts any date in the form of date +%F.
	dated := regexp.MustCompile(`WITHDRAWN fix/x 7f66bb319a [0-9]{4}-[0-9]{2}-[0-9]{2} copy `)
	withdrawn := func(out string) int { return len(dated.FindAllString(out, -1)) }

	// Two copies, one call: both are withdrawn, numbered 1 and 2; a second call is refused.
	reset(sprintf(ready, "none") + sprintf(ready, "verdict"))
	out := r.readyOK("--withdraw", "fix/x", "7f66bb319", "superseded")
	if withdrawn(out) != 2 || count(out, " copy 1 | ") != 1 || count(out, " copy 2 | ") != 1 {
		t.Fatalf("one withdraw of two copies must write copy 1 and copy 2:\n%s", out)
	}
	r.readyRefused("--withdraw", "fix/x", "7f66bb319", "again")

	// The verdict copy stays: --copy 1 withdraws only the copy without it; that copy is then refused again.
	reset(sprintf(ready, "none") + sprintf(ready, "verdict"))
	out = r.readyOK("--withdraw", "fix/x", "7f66bb319", "superseded by the verdict copy", "--copy", "1")
	if withdrawn(out) != 1 || count(out, " copy 1 | ") != 1 {
		t.Fatalf("--copy 1 must write one line for copy 1:\n%s", out)
	}
	r.readyRefused("--withdraw", "fix/x", "7f66bb319", "again", "--copy", "1")
	// Copy 2 is still outstanding: withdrawing all takes back exactly that one.
	out = r.readyOK("--withdraw", "fix/x", "7f66bb319", "last")
	if withdrawn(out) != 1 || count(out, " copy 2 | ") != 1 {
		t.Fatalf("withdraw after --copy 1 must write copy 2 alone:\n%s", out)
	}

	// A WITHDRAWN line from before the copy numbers covers the earliest copy; the one call writes the other.
	reset(sprintf(ready, "none") + sprintf(ready, "verdict") +
		"WITHDRAWN fix/x 7f66bb319a 2026-12-27 | older form\n")
	out = r.readyOK("--withdraw", "fix/x", "7f66bb319", "superseded")
	if withdrawn(out) != 1 || count(out, " copy 2 | ") != 1 {
		t.Fatalf("an unnumbered WITHDRAWN covers copy 1; the call must write copy 2 alone:\n%s", out)
	}

	// A numbered line and an unnumbered one together cover both copies: the unnumbered line must not spend
	// itself on the copy that the numbered line already covers.
	reset(sprintf(ready, "none") + sprintf(ready, "verdict") +
		"WITHDRAWN fix/x 7f66bb319a 2026-12-27 copy 1 | numbered\n" +
		"WITHDRAWN fix/x 7f66bb319a 2026-12-27 | unnumbered\n")
	r.readyRefused("--withdraw", "fix/x", "7f66bb319", "nothing is outstanding")

	// A copy appended after a full withdrawal is outstanding again, and is numbered after the others.
	appendLine(sprintf(ready, "resubmitted"))
	out = r.readyOK("--withdraw", "fix/x", "7f66bb319", "resubmitted copy")
	if withdrawn(out) != 1 || count(out, " copy 3 | ") != 1 {
		t.Fatalf("a new copy must be withdrawn as copy 3:\n%s", out)
	}

	// No READY line of the branch at the tip: refused.
	r.readyRefused("--withdraw", "fix/x", "1234567", "no such copy")
}

func sprintf(format, review string) string { return strings.Replace(format, "%s", review, 1) }

func mustRead(t *testing.T, path string) string {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}
