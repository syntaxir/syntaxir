package codegentest

import "strings"

// ShortWalkCase is a Document with a repetition of a scan site that resumes a run after an edit and then
// falls short of its minimum, and MaxUnits, a bound on the units of the parse after the edit that a parse
// passes when it leaves no record at the start of that repetition.
type ShortWalkCase struct {
	Name, Grammar, Text string
	Edit                DocumentEdit
	MaxUnits            uint64
}

// ShortWalkCases are the cases with a repetition of at least 200 characters in the rule f, which the
// alternatives of item call from one start with one value of v each. In the first parse the run of f in
// the second item has 200 characters and is recorded; the edit leaves it 199. The first f of item then
// resumes the characters before the edit and falls short, and the next one walks from the start, where a
// parse from scratch, whose site the first item made hot, takes the record of the first
// (spec/runtime/parsing.md, "Scan Sites"):
//   - resumed resumes 20 characters and evaluates 179;
//   - few evaluated resumes 195 and evaluates 4, fewer than the 16 after which a walk looks for a record;
//   - after a record calls f first from the position where the resumed characters will end, so that the
//     walk after them takes the record of that call;
//   - in a twin calls the value-free twin of f, whose repetition builds its list for the capture that the
//     predicate reads. A repetition of one character that builds no list is a plain scan, which no
//     Document resumes, so there is no case of one.
func ShortWalkCases() []ShortWalkCase {
	const calls = `{v := "a"} f "!"ACT / {v := "b"} f "!"ACT / [xy]*ACT`
	const list = `[xy] #repeat(200,) {v != ""}`
	grammar := func(item, act, f string) string {
		return "var v string\n@start\nrule main = (item \";\")* $$\nrule item = " + strings.ReplaceAll(item, "ACT", act) +
			"\nrule f = " + f + "\n"
	}
	first := strings.Repeat("x", 20)
	text := first + ";" + strings.Repeat("x", 200) + ";"
	at := func(resumed int) DocumentEdit {
		return DocumentEdit{Start: 21 + resumed, End: 221, Text: strings.Repeat("y", 199-resumed)}
	}
	return []ShortWalkCase{
		{"resumed", grammar(calls, "", list), text, at(20), 450},
		{"few evaluated", grammar(calls, "", list), text, at(195), 100},
		{"after a record", grammar(`{v := "c"} "`+first+`" f "!" / `+calls, "", list), text, at(20), 500},
		{"in a twin", grammar(calls, " => 1", `x:([xy] #repeat(200,)) {v != "" && len($x) > 0}`), text, at(20), 450},
	}
}

func init() {
	for _, c := range ShortWalkCases() {
		SiteRecordCases = append(SiteRecordCases, SiteRecordCase{"short walk, " + c.Name, c.Grammar, c.Text, []DocumentEdit{c.Edit}, SiteRecordTakes{Scan: true}})
	}
}
