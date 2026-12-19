package codegentest

import "strings"

// DocumentEdit replaces the text from Start to End of a Document with Text.
type DocumentEdit struct {
	Start, End int
	Text       string
}

// SiteRecordCase is a Document whose parses take the records of run sites and scan sites, and edits
// after each of which it is parsed again.
type SiteRecordCase struct {
	Name, Grammar, Text string
	Edits               []DocumentEdit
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
//   - twins walks the run site of S with values (V) and then without (Nn), which takes the record of
//     the first walk;
//   - scan walks the scan site [a]* at every position of the run of L, whose iterations each match one
//     character: after an insertion inside a walk longer than the span at which a walk looks for its
//     record, the first run resumed at the insertion records the walk again, and the runs resumed at the
//     positions before it look for that record once they have matched that span, before their reused
//     spans reach its end, and take the characters after it from the record (resumeScan);
//   - growths resumes the repetition of L, whose iterations grow F and so read seeds: L calls a rule of
//     a left-recursion cycle, so it is no run site and keeps no walk records, and a Document run of it
//     is not recorded, as one that read seeds is not;
//   - keyed has a run site whose predicate reads a variable: its walks are keyed, so it is not resumed,
//     and elaboration fails if it were, as a Document run that takes the record of a keyed walk would
//     record what a run evaluating its iterations does not.
var SiteRecordCases = []SiteRecordCase{
	{"runs", "@start\nrule main = L \"y\"\nrule L = (\"abcde\"* \"!\" / \"abcde\")*", strings.Repeat("abcde", 40) + "y",
		[]DocumentEdit{{0, 0, "abcde"}, {100, 105, ""}, {50, 50, "abcde!"}, {50, 56, ""}, {0, 5, ""}, {150, 150, "abcdeabcde"}, {12, 13, "!"}, {12, 13, "c"}}},
	{"walks v1", siteRecordWalkGrammar(`rule R2 = &(l:L "x") / "ab" &(l:L "x") / "abab" &(L "x") / "ababab" &(L "x") / "abababab" &(l:L ";") M`),
		siteRecordWarmText(100), []DocumentEdit{{81, 82, "2"}, {10, 10, "ab"}, {92, 96, ""}, {100, 100, "ababab"}, {0, 2, ""}, {150, 151, "c"}, {150, 151, ""}, {81, 82, "1"}}},
	{"walks c1", siteRecordWalkGrammar(`rule R2 = &(l:L "x") / "ab" &(l:L "x") / "abab" &(d:D) M
rule D = "ab" D "!" / L`),
		siteRecordWarmText(100), []DocumentEdit{{81, 82, "2"}, {10, 10, "ab"}, {92, 96, ""}, {100, 100, "ababab"}, {0, 2, ""}, {150, 151, "c"}, {150, 151, ""}}},
	{"twins", DocumentTwinEntriesGrammar, DocumentTwinEntriesText(30),
		[]DocumentEdit{{100, 110, ""}, {50, 50, "abcdefghij"}, {0, 10, "abcdefghijabcdefghij"}, {205, 205, "abcde"}, {205, 210, ""}, {300, 300, "!"}}},
	{"scan", "@start\nrule main = L \"c\" !.\nrule L = ([a]* \"!\" / [a])*", strings.Repeat("a", 40) + "bc",
		[]DocumentEdit{{20, 20, strings.Repeat("a", 30)}, {75, 75, strings.Repeat("a", 25)}, {20, 20, "aa"}, {42, 43, "a"}, {10, 12, ""}, {0, 0, "aaa"}, {30, 31, "!"}, {30, 31, "a"}, {41, 41, "b"}}},
	{"growths", "@start\nrule main = A / B\nrule A = L \"x\"\nrule B = l:L !. => $l\nrule L = (F \";\")*\nrule F = F \"+\" \"a\" / \"a\"",
		strings.Repeat("a+a;a;", 20),
		[]DocumentEdit{{6, 6, "a+a;"}, {30, 34, ""}, {0, 0, "a;"}, {50, 50, "+a"}, {119, 119, "x"}, {119, 120, ""}}},
	{"keyed", "var k int\n@start\nrule main = {k := 1} L \"y\"\nrule L = ((\"ab\" {k == 1})* \"!\" / [ab])*", strings.Repeat("ab", 100) + "y",
		[]DocumentEdit{{0, 0, "ab"}, {100, 102, ""}, {50, 50, "abab"}}},
}
