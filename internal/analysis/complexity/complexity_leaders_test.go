package complexity

import (
	"slices"
	"strings"
	"testing"

	"syntaxir.dev/sxir/internal/frontend/parser"
	"syntaxir.dev/sxir/internal/testing/starttest"
)

// TestSecondLeaderStarts checks that a unit of a leader Q which fails at the end of its growth is
// compared with what follows the left call of Q in a step of another leader: on z(ab)^n, each
// step of S grows Q, whose alternative Q R scans the rest of the input before S goes on with "a".
// The class is unknown without it too, by the check of the alternative of S that calls Q against
// the later alternative that starts the growth; the reasons show which check found it.
func TestSecondLeaderStarts(t *testing.T) {
	const src = `@start
rule main = S $$
rule S = Q "a" / "z"
rule Q = Q R "!" / S "b" / "x"
rule R = "a" [ab]*
`
	found := func() bool {
		c := classifySource(t, src)
		if c.Class != ClassUnknown {
			t.Fatalf("class %v, want %v", c.Class, ClassUnknown)
		}
		return slices.ContainsFunc(c.Reasons, func(r ComplexityCause) bool {
			return r.Rule == "Q" && strings.Contains(r.Message, "the alternative at") && strings.Contains(r.Message, "against what follows the call Q")
		})
	}
	if !found() {
		t.Error("no reason names what follows the growth of Q in S")
	}
	leaderStartsOn = false
	defer func() { leaderStartsOn = true }()
	if found() {
		t.Error("the reason does not depend on leaderStartsOn")
	}
}

// TestRestartThroughLeader checks the argument by which bodyEnds reports only the leader for a
// path that entered its body: a restart recorded for the leader L makes the call of X nest at one
// end exactly when what follows the call of L in X can match without consuming input, since the
// path then reaches the end of the body of X too.
func TestRestartThroughLeader(t *testing.T) {
	for _, tc := range []struct {
		after string
		nests bool
	}{{"", true}, {` "z"?`, true}, {` "z"`, false}} {
		g, err := parser.Parse("rule X = \"ab\" X \"!\" / L" + tc.after + "\nrule L = L [ab] / \"a\" / X \"y\"\n@start\nrule main = X $$\n")
		if err != nil {
			t.Fatal(err)
		}
		k, _, err := prepareBaseClassifier(starttest.MarkAll(g), "", nil)
		if err != nil {
			t.Fatal(err)
		}
		k.collect()
		i := slices.IndexFunc(k.sites, func(s *site) bool { return s.caller == "X" && s.callee == "X" })
		if i < 0 {
			t.Fatal("no call of X in X")
		}
		s := k.sites[i]
		if k.nestSet(nil)[s] {
			t.Errorf("L%s: the call of X nests without a restart", tc.after)
		}
		if got := k.nestSet([]restart{{"L", s.call, nil}})[s]; got != tc.nests {
			t.Errorf("L%s: the call of X nests at one end %v, want %v", tc.after, got, tc.nests)
		}
	}
}
