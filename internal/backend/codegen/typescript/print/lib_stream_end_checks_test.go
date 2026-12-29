package print

import (
	"strings"
	"testing"

	"syntaxir.dev/sxir/internal/testing/tooltest"
)

// TestStreamInputLimitChecks checks the demand of a TypeScript stream past its Input limit: a parse
// whose signal is aborted, or whose count passes the memory limit or the compute limit, after the last
// observation ends with that. A count under the default limit is compared with the default of the
// input demanded before, not with that of the failing demand. A demand without either check fails.
func TestStreamInputLimitChecks(t *testing.T) {
	node := tooltest.RequireNode(t)
	if out, failed := runStreamTextLib(t, node, streamEndChecksLibTest, nil); failed {
		t.Fatalf("node:\n%s", out)
	}
	for _, m := range []struct{ name, old, new, broken string }{
		{"no check before the Input limit", "      this.endUnits(false);\n      throw", "      throw", "aborted"},
		{"the default limit rises first", "      if (this.units > this.unitsCheck) this.pollUnits();\n      if (c.raise(", "      if (c.raise(", "default, above the limit"},
	} {
		out, failed := runStreamTextLib(t, node, streamEndChecksLibTest, func(s string) string {
			if n := strings.Count(s, m.old); n != 1 {
				t.Fatalf("%s: the library has %d places, want 1", m.name, n)
			}
			return strings.Replace(s, m.old, m.new, 1)
		})
		if !failed || !strings.Contains(out, m.broken+": ") {
			t.Errorf("%s: the checks do not fail at %q:\n%s", m.name, m.broken, out)
		}
	}
}

const streamEndChecksLibTest = `
{
  const n = 1100; // the default limit of n units is above its floor
  const wrong: string[] = [];
  const g = { controlled: true, maxDepth: 1000 } as unknown as Grammar;
  for (const [name, limits, late, want] of [
    ["nothing", { compute: 10, memory: 1 << 20 }, { units: 10 }, "input-limit " + n],
    ["aborted", { compute: 10, memory: 1 << 20 }, { units: 11, mem: 2 << 20, aborted: true }, "canceled 0"],
    ["memory", { compute: 10, memory: 1 << 20 }, { units: 11, mem: 2 << 20 }, "memory-limit " + (1 << 20)],
    ["compute", { compute: 10 }, { units: 11 }, "compute-limit 10"],
    ["default, at the limit", {}, { units: 1024 * n }, "input-limit " + n],
    ["default, above the limit", {}, { units: 1024 * n + 1 }, "compute-limit " + 1024 * n],
    ["default, at the next limit", {}, { units: 1024 * (n + 1) }, "compute-limit " + 1024 * n],
  ] as [string, Limits, { units: number; mem?: number; aborted?: boolean }, string][]) {
    const signal = { aborted: false };
    const o = resolveOptions(g, { signal: name === "nothing" || late.aborted ? signal : null, limits: { ...limits, input: n }, computeReport: { units: 0 } }, "", true);
    if (o instanceof Error) throw o;
    const control = new BudgetControl(o);
    const p = Object.create(StreamParser.prototype) as any;
    Object.assign(p, { control, adaptive: limits.compute === undefined, maxInput: n, n: n + 1, units: 0, unitsCheck: control.unitsCheck() });
    p.demanded(n);
    p.units = late.units;
    control.mem = late.mem ?? 0;
    signal.aborted = late.aborted === true;
    let got = "nothing";
    try { p.demanded(n + 1); } catch (x) {
      if (!(x instanceof Fatal)) throw x;
      const e = x.err as ParseInterruptionError;
      got = e.kind + " " + e.limit;
    }
    if (got !== want) wrong.push(name + ": the demand ends with " + got + ", want " + want);
  }
  if (wrong.length > 0) throw new Error(wrong.join("\n"));
}
`
