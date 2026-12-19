package complexity

import (
	"testing"

	"syntaxir.dev/sxir/internal/frontend/parser"
	"syntaxir.dev/sxir/internal/testing/starttest"
)

// reentryWitness has a continuation all of whose paths re-enter the cycle: the later alternative a
// of the units "(" c ")" "y" evaluates the left call of the leader c before it examines any input,
// and only "+" follows that call.
const reentryWitness = "@start\nrule main = c $$\nrule a = c \"+\"\nrule c = \"n\" / \"(\" c \")\" \"y\" / \"(\" c \")\" \"z\" / a\n"

// reentryKept has the same continuation followed by a scan after the call, which is not bounded,
// so the continuation is kept and compared.
const reentryKept = "@start\nrule main = c $$\nrule a = c \"+\" [x]* \"!\"\nrule c = \"n\" / \"(\" c \")\" \"y\" / \"(\" c \")\" \"z\" / a\n"

// TestReentryLeavesOutWholeContinuation checks that withoutReentry leaves out a continuation all
// of whose paths re-enter the cycle, and only then: in reentryWitness the unit "(" c ")" "y" loses
// the continuation a, and the grammar is linear (its cost is measured in
// TestReentryWitnessScale); with the re-entry rule off (the mutant) the continuation is compared,
// and the grammar is not classified linear. In reentryKept the continuation is kept, and the
// grammar is not classified linear either.
func TestReentryLeavesOutWholeContinuation(t *testing.T) {
	defer func() { reentryOn = true }()
	for _, c := range []struct {
		name, src string
		dropped   bool
		class     ComplexityClass
		without   ComplexityClass
	}{
		{"every path re-enters", reentryWitness, true, ClassLinear, ClassUnknown},
		{"a scan follows the call", reentryKept, false, ClassUnknown, ClassUnknown},
	} {
		reentryOn = true
		g, err := parser.Parse(c.src)
		if err != nil {
			t.Fatal(err)
		}
		k, _, err := prepareClassifier(starttest.MarkAll(g), "", nil)
		if err != nil {
			t.Fatal(err)
		}
		if got := k.classify(); got.Class != c.class {
			t.Errorf("%s: class %v, want %v\nreasons %v", c.name, got.Class, c.class, got.Reasons)
		}
		dropped := false
		for _, u := range k.units {
			if u.kind != unitAlt || u.rule != "c" || !u.hasSource {
				continue
			}
			if len(k.withoutReentry(u)) < len(u.conts) {
				dropped = true
			}
		}
		if dropped != c.dropped {
			t.Errorf("%s: a continuation left out %v, want %v", c.name, dropped, c.dropped)
		}
		reentryOn = false
		if got := classifySource(t, c.src).Class; got != c.without {
			t.Errorf("%s without the re-entry rule: class %v, want %v", c.name, got, c.without)
		}
	}
}

// TestReentryThroughAnotherLeader checks that a path that reaches a left call of another leader
// of the cycle does not count as one that re-enters the cycle: the call starts a growth of that
// leader at the position, and the unit is compared with the path from the call on. The grammar
// whose other leader has an alternative that begins as the unit does is refused (its cost is
// measured in TestReentryOtherLeaderScale), directly, through a rule that is not a leader and
// for a unit of a rule that is not a leader, as it is when the same alternative stands in a rule
// that is not a leader, in a rule outside the cycle or in the choice of the unit itself. So are
// the grammars whose other leader grows from its seed over what the unit examined, and the one
// whose other leader begins as the unit does only through its left call of the leader that
// grows, which the comparison does not tell apart.
func TestReentryThroughAnotherLeader(t *testing.T) {
	for _, c := range []struct {
		name, body string
		class      ComplexityClass
	}{
		{"another leader that can begin as the unit", "rule S = \"x\" S \"z\" / S \"x\" / R\nrule R = \"x\" / R \"b\" / S\n", ClassUnknown},
		{"through a rule that is not a leader", "rule S = \"x\" S \"z\" / S \"x\" / T\nrule T = R \"c\"?\nrule R = \"x\" / R \"b\" / S\n", ClassUnknown},
		{"the unit in a rule that is not a leader", "rule M = \"x\" S \"z\" / S \"q\"\nrule S = M / S \"x\" / R\nrule R = \"x\" / R \"b\" / S\n", ClassUnknown},
		{"the same alternative in a rule that is not a leader", "rule S = \"x\" S \"z\" / S \"x\" / R\nrule R = \"x\" / S\n", ClassUnknown},
		{"the same alternative in a rule outside the cycle", "rule S = \"x\" S \"z\" / S \"x\" / R\nrule R = \"x\" / R \"b\"\n", ClassUnknown},
		{"the same alternative in the choice of the unit", "rule S = \"x\" S \"z\" / S \"x\" / \"x\"\n", ClassUnknown},
		{"another leader whose growth covers what the unit examined", "rule S = S \"c\" / \"c\" S \"b\" / R \"b\"\nrule R = R \"c\" / \"c\" / S \"b\"\n", ClassUnknown},
		{"another leader that begins as the unit only through the leader that grows", "rule S = \"x\" S \"z\" / S \"x\" / R\nrule R = \"y\" / R \"b\" / S\n", ClassUnknown},
		{"a unit of a rule that is not a leader before another leader", "rule S = S \"x\" / M / \"y\"\nrule M = \"x\" S \"z\" / R\nrule R = R \"b\" / \"x\" / M\n", ClassUnknown},
	} {
		got := classifySource(t, "@start\nrule main = S $$\n"+c.body)
		if got.Class != c.class {
			t.Errorf("%s: class %v, want %v\nreasons %v", c.name, got.Class, c.class, got.Reasons)
		}
	}
}
