package print

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"syntaxir.dev/sxir/internal/testing/tooltest"
)

// TestLibCheckpointRelease checks what a memory check of a strict pass releases and what the memory stop
// says that replaces a later syntax error (spec/runtime/parsing.md, the memory limit): the check releases
// the cached entries first and the checkpoint only when the count still passes the limit, once in a
// parse; the stop has the count just before the checkpoint went, without the entries that the same check
// released, and as the requested bytes what the count grew by since the check before, or since the start
// of the parse, before any release; and only the count after the releases stops the pass. Each of the
// mutants fails it.
func TestLibCheckpointRelease(t *testing.T) {
	node := tooltest.RequireNode(t)
	source, err := os.ReadFile(filepath.Join(libDir, "budget.ts"))
	if err != nil {
		t.Fatal(err)
	}
	lib, err := os.ReadFile(filepath.Join(libDir, tsLibFileName))
	if err != nil {
		t.Fatal(err)
	}
	run := func(budget string) (string, error) {
		path := filepath.Join(t.TempDir(), "checkpoint_release.ts")
		if err := os.WriteFile(path, []byte(budget+string(lib)+checkpointReleaseTypeScriptTest), 0o600); err != nil {
			t.Fatal(err)
		}
		out, err := tooltest.NodeCombinedOutput(t, node, filepath.Dir(path), filepath.Base(path))
		return string(out), err
	}
	if out, err := run(string(source)); err != nil {
		t.Fatalf("node: %v\n%s", err, out)
	}
	for _, m := range []struct{ name, from, to string }{
		{"used counts the released entries", "this.memory, used, found - this.left)", "this.memory, found, found - this.left)"},
		{"requested leaves the released entries out", "this.memory, used, found - this.left)", "this.memory, used, used - this.left)"},
		{"requested counts from the start", "      this.left = used;\n", ""},
		{"the retained bytes are requested", "    this.left += n;\n", ""},
		{"the checkpoint stays counted", "          this.mem -= n;\n", ""},
		{"the checkpoint is released without need", "if (used > this.memory && this.dropCheckpoint !== null) {", "if (found > this.memory && this.dropCheckpoint !== null) {"},
		{"an empty release loses the recovery", "        if (n !== 0) {\n", "        {\n"},
		{"the checkpoint is released twice", "          this.dropCheckpoint = null;\n", ""},
		{"each cache is compared alone", "if (this.mem + n > this.memory) return false;", "if (n > this.memory) return false;"},
	} {
		if n := strings.Count(string(source), m.from); n != 1 {
			t.Fatalf("%s: the library has %d of %q, want 1", m.name, n, m.from)
		}
		if out, err := run(strings.Replace(string(source), m.from, m.to, 1)); err == nil {
			t.Errorf("the library where %s passes:\n%s", m.name, out)
		}
	}
}

const checkpointReleaseTypeScriptTest = `

const cases: [string, unknown, unknown][] = [];
const make = (): BudgetControl => new BudgetControl({ signal: null, budget: 0, memory: 100, profiles: [] } as any);
const checked = (c: BudgetControl): string => {
  try {
    c.check();
    return "passes";
  } catch (x) {
    const e = (x as Fatal).err as ParseInterruptionError;
    return e.kind + " " + e.used + " " + e.requested;
  }
};
const lost = (c: BudgetControl): string => (c.lost === null ? "none" : c.lost.kind + " " + c.lost.limit + " " + c.lost.used + " " + c.lost.requested);
// arm lets c release entries bytes of entries and checkpoint bytes of the checkpoint, and returns the
// releases as they are made.
const arm = (c: BudgetControl, entries: number, checkpoint: number): string[] => {
  const log: string[] = [];
  if (entries !== 0) c.releasable = () => (log.push("entries"), entries);
  c.dropCheckpoint = () => (log.push("checkpoint"), checkpoint);
  return log;
};

{
  // One check releases the entries and the checkpoint, after a check that released nothing.
  const c = make();
  c.retain(() => 20);
  c.mem += 50;
  cases.push(["the check before", checked(c), "passes"]);
  const log = arm(c, 30, 25);
  c.mem += 80; // 150: 120 without the entries, 95 without the checkpoint
  cases.push(["a joint release", checked(c), "passes"]);
  cases.push(["the order of the releases", log.join(), "entries,checkpoint"]);
  cases.push(["the stop of the joint release", lost(c), "memory-limit 100 120 80"]);
  cases.push(["the count after it", c.mem, 95]);
  c.mem += 10;
  cases.push(["a later check", checked(c), "memory-limit 105 0"]);
  cases.push(["the releases of the later check", log.join(), "entries,checkpoint"]);
  cases.push(["the stop after the later check", lost(c), "memory-limit 100 120 80"]);
}
{
  // The first check of a parse counts from the retained bytes.
  const c = make();
  c.retain(() => 20);
  arm(c, 0, 40);
  c.mem += 100;
  cases.push(["a release at the first check", checked(c), "passes"]);
  cases.push(["the stop at the first check", lost(c), "memory-limit 100 120 100"]);
}
{
  // The entries are enough: the checkpoint stays for a later check, which counts from what this one left.
  const c = make();
  const log = arm(c, 30, 25);
  c.mem += 110;
  cases.push(["a release of the entries", checked(c), "passes"]);
  cases.push(["the checkpoint stays", log.join() + " " + lost(c), "entries none"]);
  c.mem += 21;
  cases.push(["a release of the checkpoint", checked(c), "passes"]);
  cases.push(["the stop of the second release", lost(c), "memory-limit 100 101 21"]);
}
{
  // Before the first commit point there is no checkpoint: the pass stops, and nothing is lost.
  const c = make();
  arm(c, 0, 0);
  c.mem += 101;
  cases.push(["no checkpoint", checked(c) + ", " + lost(c), "memory-limit 101 0, none"]);
}
{
  // The recovery memo of a Document is dropped when the count with the strict memo passes the limit.
  const c = make();
  cases.push(["the retained memos", [c.retain(() => 60), c.retain(() => 41), c.mem, c.retain(() => 40), c.mem].join(), "true,false,60,true,100"]);
}
for (const [name, got, want] of cases) {
  if (got !== want) throw new Error(name + ": got " + got + ", want " + want);
}
`
