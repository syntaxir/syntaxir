package codegentest

import "strings"

// MergedRuleCase is a Document whose calls evaluate rules with and without their values
// (spec/runtime/parsing.md, "Evaluations of Rules"), parsed first and after each round of edits.
// FirstUnits, if not 0, bounds the units of the first parse: with one advance over the literal of each
// segment the parse stays below it, and with two it does not.
type MergedRuleCase struct {
	Name, Grammar, Text string
	Rounds              [][]DocumentEdit
	FirstUnits          uint64
}

// MergedRecordsGrammar has a run site, the repetition of r, that s walks with values and v without. In a
// segment "B." the parse from scratch meets the walks with values first, whose record the walk of v
// takes. A Document whose entry of o hides those walks meets the walk of v first, whose record no walk
// with values takes, so the twins of r and e would be evaluated there and then the rules. LIT stands for
// the literal of e.
const MergedRecordsGrammar = `@start
rule main = s* $$
rule s = "A" "." o ";" / "B" "." (o "!" / v / e e r) ";"
rule o = r "!" / e r "!" / e e r
rule v = e e r "?" => 1
rule r = e*
rule e = "LIT" c
rule c = "q"?`

// MergedCaptureGrammar calls t as a text capture in u, without its value in v and, through g, whose site
// e* walks with values and without, in w. The entry of t that the first of the calls leaves answers the
// others. LIT stands for the literal of t.
const MergedCaptureGrammar = `@start
rule main = s* $$
rule s = (u / v / w / g "$") ";"
rule u = x:t "!" => text($x)
rule v = t "?" => 1
rule w = g "#" => 1
rule g = t e*
rule t = ("LIT" [0-9]*) #atomic
rule e = "ab" c
rule c = "q"?`

// UnmergedTwinGrammar evaluates r with its value and then, in v, without, and has no repetition in r, so
// that no rule is merged: the call of the twin of r is answered by the entry of r all the same
// (spec/runtime/documents.md, "Entries of twins"). LIT stands for the literal of r.
const UnmergedTwinGrammar = `@start
rule main = s* $$
rule s = (r "!" / v) ";"
rule v = r "?" => 1
rule r = "LIT" c
rule c = "q"?`

// mergedPlacesGrammar calls the merged rule r without its value from a negative lookahead, an #atomic, a
// discard, a value-free lookahead and the skip of a #recover, beside calls that use its value.
const mergedPlacesGrammar = `@start
rule main = s* $$
rule s = (r "!" / !(r "?") r "." / r #atomic "," / -r "#" / &(-r "%") r "%" / k) ";"
rule k = ("z" #recover(skip=([x] r))) "y"
rule r = e*
rule e = "ab" c
rule c = "q"?`

// MergedRuleCases are the cases of MergedRuleCase:
//   - records edits every segment of MergedRecordsGrammar from "B." to "A." and back, so that in the last
//     parse the entries that only the segments with "B" look up lag too far behind, and those of o do not.
//     Without merged rules its parse advances over the literal 34 times in a segment, where the parse from
//     scratch does so 19 times;
//   - text capture ends the segments of MergedCaptureGrammar with "?" and then "#", and the edits change
//     the end of one segment to each of the four;
//   - places calls a merged rule from each construct that uses no value;
//   - unmerged twin is UnmergedTwinGrammar.
func MergedRuleCases() []MergedRuleCase {
	const segments, iterations = 100, 17
	lit := strings.Repeat("t", 40)
	segment := "B." + strings.Repeat(lit, iterations) + ";"
	marks := func(to string) []DocumentEdit {
		var edits []DocumentEdit
		for i := range segments {
			at := i * len(segment)
			edits = append(edits, DocumentEdit{at, at + 1, to})
		}
		return edits
	}
	cases := []MergedRuleCase{{Name: "records", Grammar: strings.ReplaceAll(MergedRecordsGrammar, "LIT", lit),
		Text: strings.Repeat(segment, segments), Rounds: [][]DocumentEdit{marks("A"), marks("B")}}}
	long := strings.Repeat("t", 200)
	for _, end := range []string{"?", "#"} {
		c := MergedRuleCase{Name: "text capture " + end, Grammar: strings.ReplaceAll(MergedCaptureGrammar, "LIT", long),
			Text: strings.Repeat(long+end+";", 20), FirstUnits: 20 * 300}
		at := 3*(len(long)+2) + len(long)
		for _, to := range []string{"!", "$", "?", "#"} {
			c.Rounds = append(c.Rounds, []DocumentEdit{{at, at + 1, to}})
		}
		cases = append(cases, c)
	}
	places := MergedRuleCase{Name: "places", Grammar: mergedPlacesGrammar, Text: strings.Repeat("ababab!;", 6) + "xababy;"}
	for i, to := range []string{".", ",", "#", "%", "?"} {
		at := 8*i + 6
		places.Rounds = append(places.Rounds, []DocumentEdit{{at, at + 1, to}})
	}
	return append(cases, places,
		MergedRuleCase{Name: "unmerged twin", Grammar: strings.ReplaceAll(UnmergedTwinGrammar, "LIT", long),
			Text: strings.Repeat(long+"?;", 20), FirstUnits: 20 * 300, Rounds: [][]DocumentEdit{{{0, 1, ""}}, {{0, 0, "t"}}}})
}
