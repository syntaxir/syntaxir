package codegentest

import (
	"fmt"
	"strings"
)

// DocumentEdit replaces the text from Start to End of a Document with Text.
type DocumentEdit struct {
	Start, End int
	Text       string
}

// SiteRecordCase is a Document whose parses take the records of run sites and scan sites, and edits
// after each of which it is parsed again. Takes are the takes from site records that its parses must
// make on the engine, over the first parse and the parses after the edits.
type SiteRecordCase struct {
	Name, Grammar, Text string
	Edits               []DocumentEdit
	Takes               SiteRecordTakes
}

// SiteRecordTakes names the kinds of takes from site records that a SiteRecordCase makes: walks of run
// sites that take the rest from a record (Walk), elements that Document runs take from the records of
// run sites (Run) and of scan sites (Scan). The engine counts each (state.HotStats).
//
// ValueFree names a take that the parses of the same texts without a Document must make, and that no
// parse of a Document makes: a walk without values takes the record of a walk with values. The rule of
// such a site is merged (spec/runtime/parsing.md, "Evaluations of Rules"), so that a Document walks it
// with values only.
type SiteRecordTakes struct {
	Walk, ValueFree, Run, Scan bool
}

// Missing returns the kinds of takes that t names for a Document and whose counts are zero, or "".
func (t SiteRecordTakes) Missing(walk, run, scan int64) string {
	var out []string
	for _, k := range []struct {
		want bool
		n    int64
		name string
	}{{t.Walk, walk, "walk"}, {t.Run, run, "run"}, {t.Scan, scan, "scan"}} {
		if k.want && k.n == 0 {
			out = append(out, k.name)
		}
	}
	return strings.Join(out, ", ")
}

// CheckEdits reports an edit of c that does not fit the text it applies to: an error of the case's
// data, which a test reports as such rather than as a failure of the parser.
func (c SiteRecordCase) CheckEdits() error {
	n := len(c.Text)
	for i, e := range c.Edits {
		if e.Start < 0 || e.Start > e.End || e.End > n {
			return fmt.Errorf("case %s: edit %d %v does not fit a text of length %d", c.Name, i+1, e, n)
		}
		n += len(e.Text) - (e.End - e.Start)
	}
	return nil
}

// siteRecordWarmText is the text of the walk grammars of SiteRecordCases: forty "ab" that warm the
// walks of L, then ";1" and k "ab" that R1 and M walk.
func siteRecordWarmText(k int) string {
	return strings.Repeat("ab", 40) + ";1" + strings.Repeat("ab", k) + ";"
}

// siteRecordWalkGrammar is a grammar of SiteRecordCases whose walks without values of L reach the
// positions of the walk of M, with body as the alternatives of Body (R2 and the rules it calls).
func siteRecordWalkGrammar(body string) string {
	return `@start
rule main = Warm ";" Body ";" !.
rule Warm = (&(L "x") "q" / "ab")*
rule L = ("ab" "")*
rule Body = "1" R1 / "2" R2
rule R1 = &(l:L "x") / "ab" &(l:L "x") / M
` + body + `
rule M = ("ab" "c"?)*`
}

// SiteRecordCases are Documents whose parses take site records, on which every parse after an edit
// must give the result of a parse of its text from scratch, counting at most its units, and record
// the runs that a Document without site records records (spec/runtime/parsing.md, "Run Sites"). Their
// edits change the length of the text before, inside and across the recorded segments of the walks, so
// that a later parse takes old spans under a shift and walks that take records made of those spans:
//   - runs nests a repetition of a literal in the run site of L, which walks it at every position;
//   - walks v1 and c1 are the witnesses of the first walks of a Document (TestDocumentSiteRecordWitnesses);
//   - twins walks the run site of S for its values (V) and then, one element further, for none (Nn): the
//     call of S there starts where no call of S did, so no entry answers it, and its walk takes the
//     record of the first walk at that position. S is a merged rule, so both walks have values;
//   - scan walks the scan site [a]* at every position of the run of L, whose iterations each match one
//     character: after an insertion inside a walk longer than the span at which a walk looks for its
//     record, the first run resumed at the insertion records the walk again, and the runs resumed at the
//     positions before it look for that record once they have matched that span, before their reused
//     spans reach its end, and take the characters after it from the record (resumeScan); its text
//     fails to parse at "b", and scan ok is the same without it, whose parses succeed, so that the
//     backends compare their trees after the takes;
//   - runs past ends is runs with iterations that examine past their ends, as "x"? tests the
//     character after "abcde": after the parse that takes the records, an edit puts an "x" right after
//     a taken iteration, inside the range it examined and outside its characters, so that the iteration
//     matches "abcdex" and its walk "!" after it, which an iteration that examined only its characters
//     would not see;
//   - scan in place replaces a character that a run took from the record of the scan site, in the
//     parse right after the takes: the element of that character examined from its start, so the run
//     that reaches it evaluates it again and stops at "!";
//   - scan below the minimum shortens the text below the minimum of the repetition: the first run resumed
//     at the edit fails and records its walk without elements, and the runs resumed at the positions after
//     it take that record and fail too; the next edits give the repetition its minimum again and take it
//     away;
//   - growths resumes the repetition of L, whose iterations grow F and so read seeds: L calls a rule of
//     a left-recursion cycle, so it is no run site and keeps no walk records, and a Document run of it
//     is not recorded, as one that read seeds is not;
//   - keyed has a run site whose predicate reads a variable: its walks are keyed, so it is not resumed,
//     and elaboration fails if it were, as a Document run that takes the record of a keyed walk would
//     record what a run evaluating its iterations does not; keyed calls has a run site that calls a
//     rule reading a variable, with the same outcome;
//   - empty last ends its walks of E* with an iteration that matches the empty string, which is an
//     iteration of the walk with a value of its own, where a failed attempt is none; empty last
//     value-free walks E* without values, and its runs record that iteration too.
var SiteRecordCases = []SiteRecordCase{
	{"runs", "@start\nrule main = L \"y\"\nrule L = (\"abcde\"* \"!\" / \"abcde\")*", strings.Repeat("abcde", 40) + "y",
		[]DocumentEdit{{0, 0, "abcde"}, {100, 105, ""}, {50, 50, "abcde!"}, {50, 56, ""}, {0, 5, ""}, {150, 150, "abcdeabcde"}, {12, 13, "!"}, {12, 13, "c"}}, SiteRecordTakes{Walk: true, Run: true}},
	{"walks v1", siteRecordWalkGrammar(`rule R2 = &(l:L "x") / "ab" &(l:L "x") / "abab" &(L "x") / "ababab" &(L "x") / "abababab" &(l:L ";") M`),
		siteRecordWarmText(100), []DocumentEdit{{81, 82, "2"}, {10, 10, "ab"}, {92, 96, ""}, {100, 100, "ababab"}, {0, 2, ""}, {150, 151, "c"}, {150, 151, ""}, {81, 82, "1"}}, SiteRecordTakes{Walk: true, ValueFree: true}},
	{"walks c1", siteRecordWalkGrammar(`rule R2 = &(l:L "x") / "ab" &(l:L "x") / "abab" &(d:D) M
rule D = "ab" D "!" / L`),
		siteRecordWarmText(100), []DocumentEdit{{81, 82, "2"}, {10, 10, "ab"}, {92, 96, ""}, {100, 100, "ababab"}, {0, 2, ""}, {150, 151, "c"}, {150, 151, ""}}, SiteRecordTakes{Walk: true}},
	{"twins", "@start\nrule main = (V \"!\" / Nn \"?\" / lam)* \";\"\nrule V = x:S => \"v\"\nrule Nn = lam S => \"n\"\nrule S = lam*\nrule lam = \"abcdefghij\" e\nrule e = \"\"",
		DocumentTwinEntriesText(30),
		[]DocumentEdit{{100, 110, ""}, {50, 50, "abcdefghij"}, {0, 10, "abcdefghijabcdefghij"}, {205, 205, "abcde"}, {205, 210, ""}, {300, 300, "!"}}, SiteRecordTakes{Walk: true, ValueFree: true, Run: true}},
	{"scan", "@start\nrule main = L \"c\" !.\nrule L = ([a]* \"!\" / [a])*", strings.Repeat("a", 40) + "bc",
		[]DocumentEdit{{20, 20, strings.Repeat("a", 30)}, {60, 60, strings.Repeat("a", 25)}, {20, 20, "aa"}, {42, 43, "a"}, {10, 12, ""}, {0, 0, "aaa"}, {30, 31, "!"}, {30, 31, "a"}, {41, 41, "b"}}, SiteRecordTakes{Scan: true}},
	{"scan ok", "@start\nrule main = L \"c\" !.\nrule L = ([a]* \"!\" / [a])*", strings.Repeat("a", 40) + "c",
		[]DocumentEdit{{20, 20, strings.Repeat("a", 30)}, {60, 60, strings.Repeat("a", 25)}, {20, 20, "aa"}, {42, 43, "a"}, {10, 12, ""}, {0, 0, "aaa"}, {30, 31, "!"}, {30, 31, "a"}}, SiteRecordTakes{Scan: true}},
	{"runs past ends", "@start\nrule main = L \"y\"\nrule L = ((\"abcde\" \"x\"?)* \"!\" / \"abcde\" / \"x\")*", strings.Repeat("abcde", 40) + "y",
		[]DocumentEdit{{0, 0, "abcde"}, {100, 100, "x!"}, {100, 102, ""}, {150, 150, "x!"}}, SiteRecordTakes{Walk: true, Run: true}},
	{"scan in place", "@start\nrule main = L \"c\" !.\nrule L = ([a]* \"!\" / [a])*", strings.Repeat("a", 40) + "c",
		[]DocumentEdit{{20, 20, strings.Repeat("a", 30)}, {60, 60, strings.Repeat("a", 25)}, {90, 91, "!"}, {90, 91, "a"}, {75, 76, "!"}}, SiteRecordTakes{Scan: true}},
	{"scan below the minimum", "@start\nrule main = L \"c\" !.\nrule L = ([a] #repeat(60,) \"!\" / [a])*", strings.Repeat("a", 80) + "c",
		[]DocumentEdit{{20, 60, strings.Repeat("a", 19)}, {20, 39, strings.Repeat("a", 30)}, {20, 50, strings.Repeat("a", 18)}, {0, 0, "aaa"}}, SiteRecordTakes{Scan: true}},
	{"growths", "@start\nrule main = A / B\nrule A = L \"x\"\nrule B = l:L !. => $l\nrule L = (F \";\")*\nrule F = F \"+\" \"a\" / \"a\"",
		strings.Repeat("a+a;a;", 20),
		[]DocumentEdit{{6, 6, "a+a;"}, {30, 34, ""}, {0, 0, "a;"}, {50, 50, "+a"}, {119, 119, "x"}, {119, 120, ""}}, SiteRecordTakes{}},
	{"keyed", "var k int\n@start\nrule main = {k := 1} L \"y\"\nrule L = ((\"ab\" {k == 1})* \"!\" / [ab])*", strings.Repeat("ab", 100) + "y",
		[]DocumentEdit{{0, 0, "ab"}, {100, 102, ""}, {50, 50, "abab"}}, SiteRecordTakes{Walk: true}},
	{"keyed calls", "var k int\n@start\nrule main = {k := 1} L \"y\"\nrule L = (K* \"!\" / [ab])*\nrule K = \"ab\" {k == 1}", strings.Repeat("ab", 100) + "y",
		[]DocumentEdit{{0, 0, "ab"}, {100, 102, ""}, {50, 50, "abab"}}, SiteRecordTakes{Walk: true}},
	{"empty last", "@start\nrule main = L \"y\"\nrule L = (xs:E* \"!\" / E)*\nrule E = \"abcde\"?", strings.Repeat("abcde", 40) + "y",
		emptyLastEdits, SiteRecordTakes{Walk: true, Run: true}},
	{"empty last value-free", "@start\nrule main = L \"y\"\nrule L = (B / E)*\nrule B = E* \"!\" => 1\nrule E = \"abcde\"?", strings.Repeat("abcde", 40) + "y",
		emptyLastEdits, SiteRecordTakes{Walk: true, Run: true}},
}

// emptyLastEdits are the edits of the cases empty last of SiteRecordCases, whose text is forty "abcde"
// and "y".
var emptyLastEdits = []DocumentEdit{{0, 0, "abcde"}, {100, 105, ""}, {50, 50, "abcde!"}, {50, 56, ""}, {0, 5, ""}, {150, 150, "abcdeabcde"}, {12, 13, "!"}, {12, 13, "c"}}
