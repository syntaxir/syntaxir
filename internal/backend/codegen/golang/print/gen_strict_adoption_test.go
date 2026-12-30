package print_test

import (
	"fmt"
	"strings"
	"testing"

	"syntaxir.dev/sxir/internal/testing/codegentest"
	sxirruntime "syntaxir.dev/sxir/pkg/runtime"
)

// The tests of what the recovery pass of a generated batch or stream parse takes from the strict memo
// (spec/runtime/parsing.md#pass-independent-rules), against the engine, whose tests compare these cases
// with a recovery pass that takes nothing. Every difference in what the pass takes shows in the units.

// adoptionLookahead has a rule a that calls the memoized rule k, so that an answer for a would hide the
// entry that its evaluation stores for k. end ends the last alternative of stmt.
func adoptionLookahead(end string) string {
	return `rule main = (pre / item)* $$
rule pre = "@" #recover(skip=&k k ";")
rule item = stmt #recover(skip="+" &k k [^;]* ";")
rule stmt = a "!" ";" / a "?" ";" / w ` + end + `
rule a = ("+" k / "-") => 1
rule k = w "_"?
rule w = [a-z]+`
}

// adoptionWalk has a rule lone that walks the letters of a name itself, so that an answer for name would
// hide a walk that turns the repetition of w hot. main is its start rule, and insert follows the closing
// parenthesis of a call.
func adoptionWalk(main, insert string) string {
	return "rule main = " + main + `
rule item = stmt #recover(skip=[^;]* ";")
rule stmt = call / assign / lone
rule call = name "(" expr ")"` + insert + ` ";"
rule assign = name "=" expr ";"
rule lone = w "?" ";"
rule name = w "_"?
rule w = [a-z]+
rule expr = term ("+" term)*
rule term = name / [0-9]+`
}

// adoptionKeyed calls the adoptable rule k at one position with 40 values of the variable that it
// reads, more entries than a lookup of a Document compares.
func adoptionKeyed(main string) string {
	var alts []string
	for i := range 40 {
		end := "!"
		if i == 39 {
			end = ";"
		}
		alts = append(alts, fmt.Sprintf("{v := \"%d\"} k \"%s\"", i, end))
	}
	return "var v string\nrule main = " + main + "\nrule item = (" + strings.Join(alts, " / ") + `) #recover(skip=[^;]* ";")
rule k = l [0-9] {v != "x"}
rule l = [a-z]`
}

// adoptionTwice calls the adoptable rule k twice at each position, and uses its value.
const adoptionTwice = `rule main = item* $$
rule item = (k "." / k ";") #recover(skip=[^;]* ";")
rule k = l [0-9]
rule l = [a-z]`

// adoptionModes insert missing tokens, or do not.
var adoptionModes = []passMode{recoveringMode, {"no insertion", "sxirruntime.WithExpectations()", []sxirruntime.ParseOption{sxirruntime.WithExpectations()}}}

func adoptionCases() []passCase {
	long := strings.Repeat("a", 24) + "=1;x=;" + strings.Repeat("b", 1000) + "?;"
	const items = "a1;b2;c3;1;"
	c := func(name, grammar string, inputs ...string) passCase {
		return passCase{name, grammar, "main", inputs, adoptionModes}
	}
	return []passCase{
		c("lookahead", adoptionLookahead(`";"`), "zz;-?;+abcdefgh%;"),
		c("lookahead, insertion", adoptionLookahead(`";" #missing`), "zz;-?;+abcdefgh%;"),
		c("walk", adoptionWalk(`(item "!" / item)* $$`, ""), long),
		c("walk, insertion", adoptionWalk(`(item "!" / item)* $$`, " #missing"), long, "a=1;a=1;x=;"+strings.Repeat(strings.Repeat("b(2);", 20)+"abcdefgh=1;", 60)),
		c("recovered result", `rule main = (item ";")* $$
rule item = "(" body ")"
rule body = k #recover(skip=[^)]*)
rule k = l [0-9]
rule l = [a-z]`, "(a1);(b2);(9);(c3);"),
		c("entry of a lookahead", `rule main = item* $$
rule item = (&(k "!") k / k "." / k ";") #recover(skip=[^;]* ";") => 1
rule k = l [0-9]
rule l = [a-z]`, items),
		// The strict pass calls k at an item in lookaheads alone, and the recovery pass first outside one, in
		// the skip of pre: the entry of the lookaheads does not answer that call.
		c("entry of a lookahead, first call outside", `rule main = item* $$
rule item = pre / &(k "!") [a-z] "x" / &(k "?") [a-z] "y" / &(k ",") [a-z] "z"
rule pre = "@" #recover(skip=k ";")
rule k = l [0-9]
rule l = [a-z]`, items),
		c("deferred", adoptionTwice, items),
		c("deferred, left recursion", adoptionTwice+"\nrule e = e \"+\" k / k", items),
		c("deferred, left recursion, no value", `rule main = item* $$
rule item = (k "." / k ";") #recover(skip=[^;]* ";") => 1
rule k = l [0-9]
rule l = [a-z]
rule e = e "+" k / k`, items),
		c("skipped alternatives", `rule main = item* $$
rule item = stmt #recover(skip=[^;]* ";")
rule stmt = kif w ";" / kif "(" ")" ";" / kfor w ";" / kfor "(" ")" ";" / w "=" ";"
rule kif = "if" !idc
rule kfor = "for" !idc
rule idc = [a-z]
rule w = " "? idc+`, "x=;if a;for();%;z=;if();x;x=;"),
		c("insertion only", `rule main = item* $$
rule item = k "." / k ";" #missing "!"
rule k = l [0-9]
rule l = [a-z]`, "a1;!b2;!c3!d4;!"),
		c("40 values of a variable", adoptionKeyed("item* $$"), "a1;b2;c3;1;d4;"),
	}
}

// adoptionMutants are the mutants of the library that the cases must catch: a recovery pass that takes
// the results of every pass-independent rule, that answers every deferred call, in Node and in typed
// parses, that takes the entry of a call in a lookahead for one outside, and whose lookup ends after as
// many entries as that of a Document.
var adoptionMutants = []struct{ name, file, old, new string }{
	{"every rule", "budget.go", "\treturn r.strictId >= 0 && (inserting && r.adoptableIns || !inserting && r.adoptable)\n", "\treturn r.strictId >= 0 && passIndependent(r, inserting)\n"},
	{"deferred calls always", "budget.go", "\t\treturn r.deferredAnswersIns\n\t}\n\treturn r.deferredAnswers\n", "\t}\n\treturn adopts(r, p.Inserting())\n"},
	{"entry of a lookahead", "budget.go", "p.memoGetIn(p.strictMemo, r.strictId, pos, min, key, false, true, false); s != nil && (!s.silent || p.Silent > 0) {", "p.memoGetIn(p.strictMemo, r.strictId, pos, min, key, false, true, false); s != nil {"},
	{"bounded lookup", "budget.go", "p.memoGetIn(p.strictMemo, r.strictId, pos, min, key, false, true, false)", "p.memoGetIn(p.strictMemo, r.strictId, pos, min, key, false, true, true)"},
	{"typed bounded lookup", "typed.go", "p.memoGetControlled(m, r.strictId, pos, min, key, false); s != nil && (", "p.memoGetControlled(m, r.strictId, pos, min, key, false); s != nil && func() bool {\n\t\tn := 0\n\t\tfor x := m.slots[pos]; x != s; x = x.next {\n\t\t\tn++\n\t\t}\n\t\treturn n < memoScan\n\t}() && ("},
}

// TestGeneratedStrictAdoption checks that the recovery pass of a generated batch parse takes from the
// strict memo what the engine's takes, in every entry point, and that the cases catch each mutant.
func TestGeneratedStrictAdoption(t *testing.T) {
	t.Parallel()
	codegentest.NeedsBudgetControls(t)
	if testing.Short() {
		t.Skip("builds generated code")
	}
	goBin := "go"
	cases := adoptionCases()
	for _, m := range generatedPassMismatches(t, goBin, codegentest.LibCopy(), cases) {
		t.Error(m)
	}
	for _, m := range adoptionMutants {
		if len(generatedPassMismatches(t, goBin, libWith(t, m.name, map[string][2]string{m.file: {m.old, m.new}}), cases)) == 0 {
			t.Errorf("mutant %q not caught", m.name)
		}
	}
}

// TestGeneratedStreamStrictAdoption is TestGeneratedStrictAdoption for generated stream parses, whose
// recovery pass starts inside an element: before any commit point, and after some.
func TestGeneratedStreamStrictAdoption(t *testing.T) {
	t.Parallel()
	codegentest.NeedsBudgetControls(t)
	if testing.Short() {
		t.Skip("builds generated code")
	}
	goBin := "go"
	const block = `"{" item* "}"`
	walk := "{" + strings.Repeat("a", 24) + "?;x=;" + strings.Repeat("b", 1000) + "?;}"
	cases := []codegentest.Case{
		{Name: "walk", Src: adoptionWalk(block, ""), Inputs: []string{walk, "{x=1;}" + walk + "{y(2);}"}},
		{Name: "walk, insertion", Src: adoptionWalk(block, " #missing"), Inputs: []string{walk}},
		{Name: "40 values of a variable", Src: adoptionKeyed(block), Inputs: []string{"{a1;b2;c3;1;d4;}", "{a1;}{b2;c3;1;d4;}"}},
	}
	for _, m := range generatedStreamInsertionMismatches(t, goBin, codegentest.LibCopy(), cases) {
		t.Error(m)
	}
	for _, m := range adoptionMutants {
		if m.name != "every rule" && m.name != "bounded lookup" {
			continue
		}
		if len(generatedStreamInsertionMismatches(t, goBin, libWith(t, m.name, map[string][2]string{m.file: {m.old, m.new}}), cases)) == 0 {
			t.Errorf("mutant %q not caught", m.name)
		}
	}
}
