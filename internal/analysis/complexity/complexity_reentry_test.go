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

// TestReentryLeavesOutWholeContinuation checks that withoutReentry leaves out the paths of a
// continuation all of whose paths re-enter the cycle, and only then, with the paths of the bodies
// of the cycle that examine input first in their place (reentryPaths): in reentryWitness the unit
// "(" c ")" "y" loses the path of the continuation a, and the grammar is linear (its cost is
// measured in TestReentryWitnessScale); with the re-entry rule off (the mutant) the continuation
// is compared, and the grammar is not classified linear. In reentryKept the continuation is kept,
// and the grammar is not classified linear either.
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
			kept := map[*cont]bool{}
			for _, cs := range k.withoutReentry(u) {
				for _, p := range cs.paths {
					kept[p] = true
				}
			}
			for _, cs := range u.conts {
				for _, p := range cs.paths {
					dropped = dropped || !kept[p]
				}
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
// leader at the position, and the unit is compared with the seeds of that leader. The grammar
// whose other leader has an alternative that begins as the unit does is refused (its cost is
// measured in TestReentryOtherLeaderScale), directly, through a rule that is not a leader and
// for a unit of a rule that is not a leader, as it is when the same alternative stands in a rule
// that is not a leader, in a rule outside the cycle or in the choice of the unit itself. So is the
// grammar whose other leader grows from its seed over what the unit examined. The grammar whose
// other leader begins as the unit does only through its left call of the leader that grows is
// linear: that alternative reads the growing result (otherLeaderSeeds).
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
		{"another leader that begins as the unit only through the leader that grows", "rule S = \"x\" S \"z\" / S \"x\" / R\nrule R = \"y\" / R \"b\" / S\n", ClassLinear},
		{"a unit of a rule that is not a leader before another leader", "rule S = S \"x\" / M / \"y\"\nrule M = \"x\" S \"z\" / R\nrule R = R \"b\" / \"x\" / M\n", ClassUnknown},
	} {
		got := classifySource(t, "@start\nrule main = S $$\n"+c.body)
		if got.Class != c.class {
			t.Errorf("%s: class %v, want %v\nreasons %v", c.name, got.Class, c.class, got.Reasons)
		}
	}
}

// TestReentryOtherLeaderSeeds checks how withoutReentry looks through a left call of another
// leader of the cycle (otherLeaderSeeds). A seed of that leader is compared with the unit up to
// the end of the leader's body, whose FOLLOW set stands for the later steps of its growth and what
// follows the call, and its alternatives through a left call of the leader that grows or of itself
// re-enter a growth:
//   - the seed "c" cannot begin as the unit "(" S #cut ")", so the grammar is linear (the controls
//     of TestCutLeftCalls); with the hook off, or when the walk runs out of its budget, the call is
//     compared as a whole and the grammar is refused, as before;
//   - a left call of a third leader of the cycle in the other leader keeps the call compared as a
//     whole, and the grammar refused;
//   - a seed that begins with a lookahead is compared with what the lookahead examines: one that
//     begins as the unit does is refused, while one that the unit's word excludes after the
//     lookahead is not, and neither is one whose lookahead the word excludes although the
//     text after the lookahead begins as the unit does;
//   - a seed that can match without consuming input is compared with the FOLLOW set of its leader,
//     which holds the rest of the leader's left call "x", and is refused;
//   - an alternative that grows the other leader from the growing result of the leader that grows,
//     while a later alternative wins the step, is refused by the check of that alternative itself,
//     with its quadratic cost witnessed.
func TestReentryOtherLeaderSeeds(t *testing.T) {
	const controls = "rule S = S \"w\" / \"(\" S #cut \")\" / R \"z\"\nrule R = (R \"b\" / \"c\") / S \"y\"\n"
	for _, c := range []struct {
		name, body string
		class      ComplexityClass
		degree     int // the witnessed degree of a refused grammar, 0 when none is witnessed
		off        func() func()
	}{
		{"a seed that cannot begin as the unit", controls, ClassLinear, 0, nil},
		{"the same with the hook off", controls, ClassUnknown, 0, func() func() {
			otherLeaderSeedsOn = false
			return func() { otherLeaderSeedsOn = true }
		}},
		{"the same out of budget", controls, ClassUnknown, 0, func() func() {
			otherLeaderBudget = 1
			return func() { otherLeaderBudget = leadBudget }
		}},
		{"a left call of a third leader", "rule S = S \"w\" / \"(\" S #cut \")\" / R \"z\"\nrule R = (R \"b\" / \"c\") / S \"y\" / P \"v\"\nrule P = P \"u\" / \"c\" / R \"t\"\n", ClassUnknown, 0, nil},
		{"a seed whose lookahead begins as the unit", "rule S = \"x\" S \"z\" / S \"x\" / R\nrule R = &\"x\" \"x\" / R \"b\" / S\n", ClassUnknown, 0, nil},
		{"a seed after a lookahead that the word excludes", "rule S = \"x\" S \"z\" / S \"x\" / R\nrule R = &\"x\" \"y\" / R \"b\" / S\n", ClassLinear, 0, nil},
		{"a seed whose lookahead the word excludes", "rule S = \"x\" S \"z\" / S \"x\" / R\nrule R = &\"y\" \"x\" / R \"b\" / S\n", ClassLinear, 0, nil},
		{"a seed that can match without consuming input", "rule S = \"x\" S \"z\" / S \"x\" / R\nrule R = \"y\"? / R \"x\" / S\n", ClassUnknown, 0, nil},
		{"another leader grown from the growing result in each step", "rule S = \"(\" S #cut \")\" / Q \"z\" / S \"y\" / \"c\"\nrule Q = Q \"y\" / Q \"b\" / S \"y\"\n", ClassUnknown, 2, nil},
	} {
		restore := func() {}
		if c.off != nil {
			restore = c.off()
		}
		got := classifySource(t, "@start\nrule main = S $$\n"+c.body)
		restore()
		if got.Class != c.class || classDegree(got) != c.degree {
			t.Errorf("%s: class %v degree %d, want %v degree %d\ncauses %v\nreasons %v", c.name, got.Class, classDegree(got), c.class, c.degree, got.Causes, got.Reasons)
		}
	}
}
