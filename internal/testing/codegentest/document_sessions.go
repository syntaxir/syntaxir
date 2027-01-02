package codegentest

import (
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"

	"syntaxir.dev/sxir/internal/backend/codegen/common"
	"syntaxir.dev/sxir/internal/frontend/parser"
	"syntaxir.dev/sxir/internal/testing/childexec"
	"syntaxir.dev/sxir/internal/testing/viewcheck"
	"syntaxir.dev/sxir/pkg/grammar/ast"
)

// DocumentSession is a conformance case of Document reuse: a grammar whose start rule is main, a text
// and the steps that edit and parse it. Every target runs it through its own runner, which prints the
// transcript of the session (DocumentSessionLine for each parse), and the transcripts of the targets
// are compared. Each runner fails where the result of a parse is not that of a parse of the same text
// from scratch.
type DocumentSession struct {
	Name    string `json:"-"`
	Grammar string `json:"-"`
	// Text is the text the Document is made with; Bytes selects the Bytes unit for it and its edits,
	// which are in code points otherwise.
	Text  string         `json:"text"`
	Bytes bool           `json:"bytes"`
	Steps []DocumentStep `json:"steps"`
	// Last is the line of the transcript for the last parse (DocumentSessionLine) of a case that pins it.
	Last string `json:"-"`
	// Long marks a case of the long tier.
	Long bool `json:"-"`
}

// DocumentStep is a step of a DocumentSession: with Parse set, a parse; otherwise Times repetitions
// (at least one) of the edit that replaces [Start, End) with Text.
type DocumentStep struct {
	Start int    `json:"start"`
	End   int    `json:"end"`
	Text  string `json:"text"`
	Times int    `json:"times"`
	Parse bool   `json:"parse"`
}

// DocumentSessionLine is the format of a line of a transcript: for one parse, the evaluated and
// reused counts of the Document's statistics, the units of Compute the parse charges (the smallest
// explicit Compute limit it completes under, with the session replayed for each probe without
// limits), the end of the result (-1 without one) and whether the parse failed.
const DocumentSessionLine = "evaluated reused units end failed"

// edit returns the step that replaces [start, end) with text once.
func edit(start, end int, text string) DocumentStep {
	return DocumentStep{Start: start, End: end, Text: text, Times: 1}
}

// parse is the step that parses the text.
var parse = DocumentStep{Parse: true}

// documentListGrammar is a list of numbers and names whose items a Document reuses at moved
// positions.
const documentListGrammar = `@start
rule main = item ("," item)* $$
rule item = num / name
rule num = [0-9]+ #atomic
rule name = [a-z]+ #atomic`

// twoShiftsNamed is a grammar whose results k and s share the empty value of w between them.
const twoShiftsNamed = `type N = node[string]
@start
rule main = x* p:k x* q:s $$ => list($p, $q)
rule k N = "a" v:w => $v
rule s N = v:w "b" => $v
rule x = "x"
rule w N = t:"" => N{$t}`

// DocumentSessions are the shared conformance cases of Document reuse. Each exercises a part of the
// contract of memo entries (spec/runtime/documents.md, Reuse): entries before an edit stay, entries
// after it move with their values, entries that examined the unit before their position, pinned
// entries and entries with recovered errors are evaluated again after an edit before them, an entry
// more than 128 edits behind is evaluated again without the edits being applied, a long repetition
// resumes its run (Reuse Model), and a log of 65,536 edits drops the memo. Others reuse values that an
// edit moved where their nodes are shared: a node reached at two distances, a capture held twice and
// a growth over moved results. The last are those of ScanExaminedForms.
var DocumentSessions = append([]DocumentSession{
	{Name: "moves", Grammar: documentListGrammar, Text: "a,12,bc,3,d",
		Steps: []DocumentStep{parse, edit(0, 0, "x"), parse, edit(3, 4, "45"), parse, edit(0, 1, ""), parse, edit(6, 6, "zz,"), parse}},
	{Name: "moves bytes", Grammar: strings.ReplaceAll(documentListGrammar, "[a-z]", "[a-zé]"), Text: "é,12,bc,3,d", Bytes: true,
		Steps: []DocumentStep{parse, edit(0, 2, "x"), parse, edit(0, 0, "éé"), parse}},
	{Name: "same length", Grammar: documentListGrammar, Text: "a,12,bc,3,d",
		Steps: []DocumentStep{parse, edit(2, 3, "7"), parse, edit(0, 1, "q"), parse}},
	// line examines the unit before its position (^), so an edit that ends there invalidates it.
	{Name: "unit before", Grammar: `@start
rule main = (line / blank)* $$
rule blank = "\n"
rule line = ^ word ("," word)* "\n"
rule word = [a-z]+ #atomic`, Text: "ab,cd\nef\n\ngh,ij\n",
		Steps: []DocumentStep{parse, edit(5, 5, "x"), parse, edit(6, 6, "\n"), parse, edit(0, 0, "k"), parse}},
	// at reads the position of its result, so it is pinned.
	{Name: "pinned", Grammar: `type At = { At int }
@start
rule main = (at / word)* $$
rule at At = "@" n:word => At{At: $n.Start}
rule word = [a-z]+ ","? #atomic`, Text: "ab,@cd,ef,@gh",
		Steps: []DocumentStep{parse, edit(0, 0, "x"), parse, edit(13, 13, "i"), parse}},
	{Name: "recovered", Grammar: `@start
rule main = (stmt)* $$
rule stmt = (name "=" num ";") #recover(skip=[^;]+ ";")
rule name = [a-z]+ #atomic
rule num = [0-9]+ #atomic`, Text: "a=1;b=?;c=3;",
		Steps: []DocumentStep{parse, edit(0, 0, "x"), parse, edit(6, 7, "2"), parse, edit(0, 1, ""), parse}},
	// The edits at the end replace a unit with itself: 128 of them leave every entry before them
	// valid, with 128 edits to apply; one more makes each of them lag.
	{Name: "lag 128", Grammar: documentListGrammar, Text: "a,12,bc,3,d",
		Steps: []DocumentStep{parse, {Start: 10, End: 11, Text: "d", Times: 128}, parse, parse}},
	{Name: "lag 129", Grammar: documentListGrammar, Text: "a,12,bc,3,d",
		Steps: []DocumentStep{parse, {Start: 10, End: 11, Text: "d", Times: 129}, parse, parse}},
	// The last edit ends where tail starts, so it decides on the entry of tail at once. The lag of the entry
	// counts that edit with those before it: an entry 128 edits behind moves with the edit, and one further
	// behind goes.
	lagAtEdit(127), lagAtEdit(128), lagAtEdit(129),
	{Name: "lag moved", Grammar: documentListGrammar, Text: "a,12,bc,3,d",
		Steps: []DocumentStep{parse, {Start: 0, End: 0, Text: "x", Times: 60}, parse, {Start: 0, End: 1, Text: "", Times: 60}, edit(10, 11, "e"), parse}},
	// The repetition has more elements than a Document records a run with (exec.MinRecordedRun): the
	// parses after the edits resume its run, reusing the elements before each edit and, back in step
	// after it, the elements after it, moved; a parse of the same text takes the run over.
	{Name: "runs", Grammar: documentListGrammar, Text: strings.Repeat("ab,12,", 15) + "c",
		Steps: []DocumentStep{parse, edit(6, 6, "x,"), parse, edit(0, 0, "q,"), parse, edit(19, 21, "7"), parse, parse}},
	// The captures k and v of pair are text captures (spec/runtime/parsing.md, Evaluations of Rules),
	// whose calls evaluate the twin of name, which a Document memoizes with entries of its own beside
	// those of name; tag reads e as a node, so its call evaluates name. The last edit makes a
	// predicate fail.
	{Name: "text captures", Grammar: `@start
rule main = (pair / tag)* $$
rule pair = k:name "=" v:name ";" {text($k) != text($v)} => text($k) + "=" + text($v)
rule tag = "<" t:name ">" e:name "." => $e
rule name = ([a-z]+) #atomic`, Text: "a=b;cd=ef;<x>y.g=h;",
		Steps: []DocumentStep{parse, edit(0, 0, "q"), parse, edit(5, 6, "zz"), parse, edit(0, 1, ""), parse, edit(2, 3, "a"), parse}},
	// An insertion at the end of k keeps k, whose examined input ends there, and moves s, whose
	// examined input starts there: the node of w that both held at that position is reached at two
	// distances, the two nodes that a parse from scratch builds there (relative positions).
	{Name: "insertion point", Grammar: `type W = { N int }
@start
rule main = k x* s $$
rule k = "a" w
rule s = w "b"
rule x = "x"
rule w W = "" => W{N: 0}`, Text: "ab",
		Steps: []DocumentStep{parse, edit(1, 1, "x"), parse, edit(1, 1, "xx"), parse, edit(1, 2, ""), parse}},
	// A struct that holds one capture twice holds one node twice, also when an edit moved it.
	{Name: "shared captures", Grammar: `type Pair = { A node[string]; B node[string] }
@start
rule main = x* item* $$
rule x = "x"
rule item Pair = v:name ";" => Pair{A: $v, B: $v}
rule name = [a-z]+ #atomic`, Text: "ab;cd;",
		Steps: []DocumentStep{parse, edit(0, 0, "x"), parse, edit(0, 0, "x"), parse, edit(0, 1, ""), parse, edit(4, 4, "e"), parse}},
	// A left-recursive growth after an edit before it reuses its moved result, and one that an edit
	// at its end extends grows again over results that hold moved values.
	{Name: "moved growth", Grammar: `@start
rule main = x* e $$
rule x = "x"
rule e = e "+" n / n
rule n = [0-9]+ #atomic`, Text: "1+2+3",
		Steps: []DocumentStep{parse, edit(0, 0, "x"), parse, edit(6, 6, "+4"), parse, edit(0, 1, ""), parse}},
	// The result of r at the start of the second run of x depends on the character after the run of y,
	// though the last walk that r makes there, which falls short of its minimum at a hot scan site,
	// ends before the y. The edit of that character makes the first alternative match the whole run.
	{Name: "scan below its minimum", Grammar: ScanBelowMinimum, Text: strings.Repeat("x", 22) + "z" + strings.Repeat("x", 18) + strings.Repeat("y", 6) + "z",
		Steps: []DocumentStep{parse, edit(47, 48, "!"), parse, edit(47, 48, "z"), parse}},
	// The edits leave the first 12 x and replace the others, so the runs of the walks from the first x go
	// on from the 13th, where the walks of the lookaheads fell short of the minimum before.
	{Name: "a walk past the record of one below the minimum", Grammar: "@start\n" + ScanPastBelowMinimum, Text: strings.Repeat("x", 30) + "w",
		Steps: []DocumentStep{parse, edit(12, 30, strings.Repeat("x", 18)), parse, edit(12, 30, strings.Repeat("x", 19)), parse, edit(12, 31, strings.Repeat("x", 7)), parse}},
	// The empty value of w at the point of an insertion belongs to the result of k before it and to that
	// of s after it. The edit at the start shifts both, so w is reached at two shifts, neither 0.
	{Name: "two shifts", Grammar: `@start
rule main = x* k x* s $$
rule k = "a" w
rule s = w "b"
rule x = "x"
rule w = ""`, Text: "ab",
		Steps: []DocumentStep{parse, edit(0, 0, "x"), edit(2, 2, "x"), parse, edit(0, 1, ""), edit(1, 2, ""), parse}},
	{Name: "two shifts of a named node", Grammar: twoShiftsNamed, Text: "ab",
		Steps: []DocumentStep{parse, edit(0, 0, "x"), edit(2, 2, "x"), parse, edit(0, 1, ""), edit(1, 2, ""), parse}},
	{Name: "two shifts of a struct", Grammar: `type W = { N node[string] }
type P = { A W; B W }
@start
rule main P = x* p:k x* q:s $$ => P{A: $p, B: $q}
rule k W = "a" v:w => $v
rule s W = v:w "b" => $v
rule x = "x"
rule w W = t:"" => W{N: $t}`, Text: "ab",
		Steps: []DocumentStep{parse, edit(0, 0, "x"), edit(2, 2, "x"), parse, edit(0, 1, ""), edit(1, 2, ""), parse}},
	// One insertion shifts k and s, and the w that they share, by the same distance.
	{Name: "one shift twice", Grammar: twoShiftsNamed, Text: "ab",
		Steps: []DocumentStep{parse, edit(0, 0, "x"), parse, edit(0, 0, "x"), parse}},
	// The edit of the last character keeps the result of w, whose last level takes the recorded failure
	// of an operator that consumed no input (EmptyRecordPair), and v, which examines that character, is
	// evaluated again without an evaluation of w before it.
	{Name: "an operator without input after a kept result", Grammar: `@start
rule main = w v "z" [a-z] $$
rule o = "b"
rule w = #operators { operand o; level { prefix "-" }; level { infix left _ } }
rule v = #operators { operand "a"* &("z" [a-z]); level { infix right "^"* } }`, Text: "b-bzx",
		Steps: []DocumentStep{parse, edit(4, 5, "y"), parse, edit(0, 0, "b"), parse, edit(5, 6, "x"), parse}},
	// The deletion brings two entries of r to one position, one that &r stored inside a lookahead and one
	// outside. The one outside stays, whichever stood there first, and answers both calls of r.
	{Name: "joined, first in a lookahead", Grammar: joinedInLookahead(`(&r "x")? r "."`), Text: "x.",
		Steps: []DocumentStep{parse, edit(0, 1, ""), parse}, Last: "1 2 4 1 false"},
	{Name: "joined, last in a lookahead", Grammar: joinedInLookahead(`r ("x" &r)? "."`), Text: "x.",
		Steps: []DocumentStep{parse, edit(0, 1, ""), parse}, Last: "1 1 3 1 false"},
	// Each parse after an insertion or a deletion finds one entry of r where the deletion joined two.
	{Name: "joined again", Grammar: joinedInLookahead(`(r "x")* r "."`), Text: "xx.",
		Steps: append([]DocumentStep{parse}, repeatSteps(12, edit(1, 1, "x"), parse, edit(1, 2, ""), parse)...)},
	// After the join, the lookups of r leave the entries of the rules it calls as they are, which lag behind
	// the edits, and s calls them when the last edit takes the first alternative away.
	{Name: "joined, then lagging", Grammar: joinedThenLagging(`r ("x" &r)? "a"* "1" $$ / s "a"* "2" $$`, `t`), Text: "xaaa1",
		Steps: laggingSteps(), Last: "3 1 11 4 false"},
	{Name: "joined, then lagging calls", Grammar: joinedThenLagging(`r ("x" &r s)? "a"* "1" $$ / s "a"* "2" $$`, strings.Repeat("t ", 20)), Text: "xaaa1",
		Steps: laggingSteps(), Last: "3 20 30 4 false"},
	// The evaluations of the value-less lexical twins that go far (spec/runtime/documents.md, Results that
	// are stored) answer the calls of the parses after an edit beside them; the others are made again.
	{Name: "long comment", Grammar: lexicalListGrammar, Text: "a /* " + strings.Repeat("c", 80) + " */ ;b ;",
		Steps: lexicalSteps(), Last: "3 5 10 93 false"},
	{Name: "comment without an end", Grammar: lexicalListGrammar, Text: "a /* " + strings.Repeat("c", 80),
		Steps: []DocumentStep{parse, edit(0, 1, "x"), parse, edit(0, 0, "y"), parse, edit(50, 51, "d"), parse}},
	{Name: "matches of 15, 16 and 17 units", Grammar: lexicalListGrammar,
		Text: "a" + strings.Repeat(" ", 15) + ";b" + strings.Repeat(" ", 16) + ";c" + strings.Repeat(" ", 17) + ";",
		Steps: []DocumentStep{parse, edit(0, 1, "x"), edit(17, 18, "y"), edit(35, 36, "z"), parse, edit(1, 1, " "), parse, edit(1, 3, ""), parse, edit(1, 1, " "), parse,
			edit(0, 1, "a"), edit(17, 18, "b"), edit(35, 36, "c"), parse}, Last: "9 8 53 54 false"},
	// The distance counts characters, here of two bytes each.
	{Name: "comments of 15, 16 and 17 characters", Grammar: lexicalListGrammar,
		Text:  "a/*" + strings.Repeat("é", 11) + "*/;b/*" + strings.Repeat("é", 12) + "*/;c/*" + strings.Repeat("é", 13) + "*/;",
		Steps: []DocumentStep{parse, edit(0, 1, "x"), edit(17, 18, "y"), edit(35, 36, "z"), parse}, Last: "9 8 53 54 false"},
	// sp is a threshold rule, whose long failures are stored too: the run has no end, and two edits
	// give it one and take it away. The last edit leaves the failure and the match of the run as they are.
	{Name: "threshold twin", Grammar: lexicalThresholdGrammar, Text: "a" + strings.Repeat("--", 20) + ";b--;",
		Steps: []DocumentStep{parse, edit(0, 1, "x"), parse, edit(41, 41, "."), parse, edit(41, 42, ""), parse, edit(0, 0, "y"), parse}, Last: "3 7 13 47 false"},
	{Name: "long comment, lag 128", Grammar: lexicalListGrammar, Text: "a /* " + strings.Repeat("c", 80) + " */ ;",
		Steps: []DocumentStep{parse, {Start: 0, End: 1, Text: "a", Times: 128}, parse, parse}},
	{Name: "long comment, lag 129", Grammar: lexicalListGrammar, Text: "a /* " + strings.Repeat("c", 80) + " */ ;",
		Steps: []DocumentStep{parse, {Start: 0, End: 1, Text: "a", Times: 129}, parse, edit(0, 1, "b"), parse}, Last: "3 4 9 90 false"},
	{Name: "log full", Grammar: documentListGrammar, Text: "a,12,bc,3,d", Long: true,
		Steps: []DocumentStep{parse, {Start: 10, End: 11, Text: "d", Times: 1<<16 - 1}, parse, edit(10, 11, "d"), parse, parse}},
}, scanExaminedSessions()...)

// LexicalMissingGrammar is lexicalListGrammar with a semicolon that a parse inserts where it is missing.
var LexicalMissingGrammar = strings.Replace(lexicalListGrammar, `";"`, `";" #missing`, 1)

// lexicalListGrammar is a list of names that end with a semicolon, with blanks and comments before it,
// which two alternatives read from the same position. Their value is discarded, so the calls evaluate
// value-less lexical twins: ws calls no rule, so only a Document memoizes it.
const lexicalListGrammar = `@start
rule main = item* $$
rule item = name -ws "!" / name -ws ";"
rule name = [a-z]+ #atomic
rule ws = ([ ]+ / "/*" (!"*/" .)* "*/")*`

// lexicalThresholdGrammar is lexicalListGrammar with pairs of dashes for the blanks: their rule is a
// threshold rule, and each item asks first for a run with an end, which long runs without one fail.
const lexicalThresholdGrammar = `@start
rule main = item* $$
rule item = name -end ";" / name -end "!" / name -sp "."? ";"
rule name = [a-z]+ #atomic
rule end = ("--" @error("pair"))* "."
rule sp = ("--" @error("pair"))*`

// lexicalSteps edits the names beside the comment of a text of lexicalListGrammar, and then the comment.
func lexicalSteps() []DocumentStep {
	return []DocumentStep{parse, edit(0, 1, "x"), parse, edit(0, 0, "yy"), parse, edit(0, 2, ""), parse, edit(40, 41, "d"), parse, edit(0, 1, "z"), parse}
}

// joinedInLookahead is a grammar of the expression main over r, whose result is an empty match that a
// Document memoizes.
func joinedInLookahead(main string) string {
	return "@start\nrule main = " + main + "\nrule r = s => \"r\"\nrule s = \"\" => \"s\""
}

// joinedThenLagging is a grammar of the expression main over r and s, which calls t in its body.
func joinedThenLagging(main, body string) string {
	return "@start\nrule main = " + main + "\nrule r = s => \"r\"\nrule s = " + body + " => \"s\"\nrule t = \"\" => \"t\""
}

// laggingSteps are the steps of a session of joinedThenLagging: the first unit goes without a parse, 128
// parses follow an edit each that changes nothing, and the last edit makes the second alternative match.
func laggingSteps() []DocumentStep {
	steps := append([]DocumentStep{parse, edit(0, 1, "")}, repeatSteps(128, edit(1, 2, "a"), parse)...)
	return append(steps, edit(3, 4, "2"), parse)
}

// repeatSteps returns n repetitions of the steps.
func repeatSteps(n int, steps ...DocumentStep) []DocumentStep { return slices.Repeat(steps, n) }

// lagAtEdit is a session whose last edit, after before others, ends where the entry of tail starts.
func lagAtEdit(before int) DocumentSession {
	return DocumentSession{Name: "lag " + strconv.Itoa(before+1) + " at the edit", Grammar: `@start
rule main = head tail
rule head = "a"*
rule tail = [b-z]+`, Text: "aabcdefgh",
		Steps: []DocumentStep{parse, {Start: 0, End: 1, Text: "a", Times: before}, edit(1, 2, "a"), parse, parse}}
}

// scanExaminedSessions are the sessions of ScanExaminedForms: the edits make the first alternative of
// r match the whole text, and fail again.
func scanExaminedSessions() []DocumentSession {
	var out []DocumentSession
	last := len(ScanExaminedText) - 1
	for _, f := range ScanExaminedForms {
		out = append(out, DocumentSession{Name: "scan examined, " + f.Name, Grammar: f.Grammar(), Text: ScanExaminedText,
			Steps: []DocumentStep{parse, edit(last, last+1, "!"), parse, edit(last, last+1, "z"), parse}})
	}
	return out
}

// Script returns the session as the JSON that the runners read.
func (s DocumentSession) Script() string {
	data, err := json.Marshal(s)
	if err != nil {
		panic(err)
	}
	return string(data)
}

// Parse returns the grammar of the session.
func (s DocumentSession) Parse(t testing.TB) *ast.Grammar {
	t.Helper()
	g, err := parser.Parse(s.Grammar)
	if err != nil {
		t.Fatalf("%s: %v", s.Name, err)
	}
	return g
}

// documentSessionOptions are the options of the generated parsers of the sessions.
var documentSessionOptions = common.GenOptions{Start: "main", Document: true}

// RunDocumentSessionTS returns the transcript of the session on the Document of the generated
// TypeScript parser.
func RunDocumentSessionTS(t *testing.T, s DocumentSession) string {
	t.Helper()
	return RunTSGrammarScriptWith(t, s.Parse(t), strings.Replace(documentSessionTS, "SCRIPT", s.Script(), 1), documentSessionOptions)
}

// documentSessionTS is the program that runs a session on the Document of a generated TypeScript
// parser.
const documentSessionTS = `import * as p from "./parser.ts";
const c: { text: string; bytes: boolean; steps: { start: number; end: number; text: string; times: number; parse: boolean }[] } = SCRIPT;
const unlimited = { limits: { compute: Number.MAX_SAFE_INTEGER } };
// replay makes the Document and runs the steps up to the parse k, which it parses with options; the
// parses before it have no limit.
const replay = (k: number, options: p.ParseOptions) => {
  const made = p.createDocument(c.text, { unit: c.bytes ? p.Bytes : p.CodePoints });
  if (made.error !== null) throw made.error;
  const d = made.document!;
  let n = 0;
  for (const s of c.steps) {
    if (!s.parse) {
      for (let i = 0; i < s.times; i++) {
        const err = d.edit(s.start, s.end, s.text);
        if (err !== null) throw err;
      }
      continue;
    }
    if (n++ === k) return { d, r: d.parse(options) };
    d.parse(unlimited);
  }
  throw new Error("no parse " + k);
};
// fits reports whether the parse k fits the Compute limit; a parse that fits must end as the
// unlimited parse, whose error is want.
const fits = (k: number, limit: number, want: string) => {
  const e = replay(k, { limits: { compute: limit } }).r.error;
  if (e instanceof p.ParseInterruptionError && e.kind === "compute-limit") return false;
  if (String(e) !== want) throw new Error("parse " + k + " under the limit " + limit + ": " + String(e) + ", want " + want);
  return true;
};
const parses = c.steps.filter(s => s.parse).length;
for (let k = 0; k < parses; k++) {
  const { d, r } = replay(k, unlimited);
  const want = String(r.error);
  const scratch = p.parseWithOptions(d.bytes(), { unit: c.bytes ? p.Bytes : p.CodePoints, ...unlimited });
  if (p.marshal(r.node) !== p.marshal(scratch.node) || String(scratch.error) !== want) {
    throw new Error("parse " + k + ": " + p.marshal(r.node) + " " + want + ", from scratch " + p.marshal(scratch.node) + " " + String(scratch.error));
  }
  let hi = 16;
  while (!fits(k, hi, want)) hi *= 2;
  let lo = 0;
  while (hi - lo > 1) {
    const mid = lo + Math.floor((hi - lo) / 2);
    if (fits(k, mid, want)) hi = mid; else lo = mid;
  }
  const s = d.stats();
  console.log(s.evaluated, s.reused, hi, r.node === null ? -1 : r.node.end, r.error !== null);
}
`

// RunDocumentSessionGo returns the transcript of the session on the Document of the generated Go
// parser.
func RunDocumentSessionGo(t *testing.T, s DocumentSession) string {
	t.Helper()
	opts := documentSessionOptions
	opts.Package = "fixture"
	code, err := GenerateCode(t, s.Parse(t), opts)
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	for name, src := range map[string]string{
		"go.mod":       GoMod("fixture"),
		"parser.go":    string(code),
		"main/main.go": strings.Replace(documentSessionGo, "SCRIPT", strconv.Quote(s.Script()), 1),
	} {
		path := filepath.Join(dir, name)
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(src), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	cmd := childexec.Command("go", "run", "./main")
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), "GOTOOLCHAIN=local")
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("go run: %v\n%s", err, out)
	}
	return string(out)
}

// documentSessionGo is the program that runs a session on the Document of a generated Go parser.
const documentSessionGo = `package main

import (
	"encoding/json"
	"errors"
	"fmt"

	p "fixture"
)

const data = SCRIPT

type step struct {
	Start, End, Times int
	Text              string
	Parse             bool
}

var c struct {
	Text  string
	Bytes bool
	Steps []step
}

// replay makes the Document and runs the steps up to the parse k, which it parses with the
// Compute limit compute; the parses before it have no limit.
func replay(k int, compute uint64) (p.Document, p.Node, error) {
	unit := p.CodePoints
	if c.Bytes {
		unit = p.Bytes
	}
	d, err := p.NewDocument(c.Text, p.WithUnit(unit))
	if err != nil {
		panic(err)
	}
	n := 0
	for _, s := range c.Steps {
		if !s.Parse {
			for range s.Times {
				if err := d.Edit(s.Start, s.End, s.Text); err != nil {
					panic(err)
				}
			}
			continue
		}
		if n == k {
			node, err := d.Parse(p.WithLimits(p.Limits{Compute: compute}))
			return d, node, err
		}
		n++
		d.Parse(p.WithLimits(p.Limits{Compute: p.Unlimited}))
	}
	panic(fmt.Sprint("no parse ", k))
}

// fits reports whether the parse k fits the Compute limit; a parse that fits must end as the
// unlimited parse, whose error is want.
func fits(k int, limit uint64, want string) bool {
	_, _, err := replay(k, limit)
	var le *p.LimitError
	if errors.As(err, &le) && le.Kind == p.LimitCompute {
		return false
	}
	if fmt.Sprint(err) != want {
		panic(fmt.Sprintf("parse %d under the limit %d: %v, want %s", k, limit, err, want))
	}
	return true
}

func main() {
	if err := json.Unmarshal([]byte(data), &c); err != nil {
		panic(err)
	}
	parses := 0
	for _, s := range c.Steps {
		if s.Parse {
			parses++
		}
	}
	for k := range parses {
		d, node, err := replay(k, p.Unlimited)
		want := fmt.Sprint(err)
		unit := p.CodePoints
		if c.Bytes {
			unit = p.Bytes
		}
		scratch, scratchErr := p.Parse(d.Text(), p.WithUnit(unit), p.WithLimits(p.Limits{Compute: p.Unlimited}))
		got, _ := json.Marshal(node)
		fresh, _ := json.Marshal(scratch)
		if string(got) != string(fresh) || fmt.Sprint(scratchErr) != want {
			panic(fmt.Sprintf("parse %d: %s %s, from scratch %s %v", k, got, want, fresh, scratchErr))
		}
		hi := uint64(16)
		for !fits(k, hi, want) {
			hi *= 2
		}
		lo := uint64(0)
		for hi-lo > 1 {
			if mid := lo + (hi-lo)/2; fits(k, mid, want) {
				hi = mid
			} else {
				lo = mid
			}
		}
		end := -1
		if node.IsValid() {
			end = node.End()
		}
		s := d.Stats()
		fmt.Println(s.Evaluated, s.Reused, hi, end, err != nil)
	}
}
`

// TypedDocumentSessions are the cases of typed Document reuse: the shared sessions
// (DocumentSessions), which a typed Document parses with the grammar's default types, and sessions
// of grammars whose typed values hold positions in structs, named node types, lists, tuples and the
// ranges that structs keep, so that the parses after an edit reuse entries whose values move, and
// long repetitions resume their runs. Document.ParseValue reuses the results and the runs that Parse
// reuses (spec/runtime/documents.md, Reuse Model), so a typed Document's transcript is the engine's.
func TypedDocumentSessions() []DocumentSession {
	var out []DocumentSession
	for _, s := range DocumentSessions {
		s.Name = "shared " + s.Name
		out = append(out, s)
	}
	const typedList = `type Item = { Name string }
type Pair = { Key Item; At node[string] }
@start
rule main = first:pair rest:(-"," p:pair)* $$ => concat(list($first), map($rest, (e) => e.$p))
rule pair Pair = k:item "=" v:value => Pair{Key: $k, At: $v}
rule item Item = n:[a-z]+ #atomic => Item{Name: text($n)}
rule value = [0-9]+ #atomic`
	const namedNodes = `type Name = node[string]
type Num = node[string]
type Expr ~ Name | Num
@start
rule main []Expr = xs:(e:expr ";")* $$ => map($xs, (x) => x.$e)
rule expr Expr = name / num
rule name Name = t:[a-z]+ #atomic => Name{$t}
rule num Num = t:[0-9]+ #atomic => Num{$t}`
	// A struct keeps the range of a list that an action reads from a field of it (Row.Cells), which moves
	// with the struct and gives the struct that the action makes its range.
	const ranges = `type Cell = { V string }
type Row = { Cells []Cell }
type Wrap = { Cells []Cell; N int }
@start
rule main []Wrap = ws:wrap* $$ => $ws.Value
rule wrap Wrap = "<" " "* r:row ";" => Wrap{Cells: $r.Cells, N: len($r.Cells)}
rule row Row = cs:cell+ => Row{Cells: $cs.Value}
rule cell Cell = c:[a-z] #atomic => Cell{V: text($c)}`
	out = append(out,
		// The value of c is a node, which moves where the entry of c moves.
		DocumentSession{Name: "moved node", Grammar: "@start\nrule main = x:c? y:c? $$ => ($x.(_) == nil) && ($y.(_) == nil) && nil == nil && !(nil != $x.(_))\nrule c = [a-z]\n",
			Text: "a", Steps: []DocumentStep{parse, edit(0, 0, "a"), parse, edit(1, 1, "b"), parse}},
		DocumentSession{Name: "moved structs", Grammar: typedList, Text: "a=1,bc=22,d=3",
			Steps: []DocumentStep{parse, edit(0, 0, "x"), parse, edit(5, 5, "9"), parse, edit(0, 1, ""), parse, edit(13, 13, ",zz=4"), parse}},
		DocumentSession{Name: "moved structs bytes", Grammar: strings.ReplaceAll(typedList, "[a-z]", "[a-zé]"), Text: "é=1,bc=22,d=3", Bytes: true,
			Steps: []DocumentStep{parse, edit(0, 2, "x"), parse, edit(0, 0, "éé"), parse}},
		DocumentSession{Name: "moved named nodes", Grammar: namedNodes, Text: "ab;12;c;3;",
			Steps: []DocumentStep{parse, edit(0, 0, "x"), parse, edit(3, 3, "4"), parse, edit(10, 10, "q;"), parse}},
		DocumentSession{Name: "moved ranges", Grammar: ranges, Text: "<ab;< cd;<efg;",
			Steps: []DocumentStep{parse, edit(1, 1, " "), parse, edit(0, 0, "<x;"), parse, edit(5, 6, ""), parse}},
		// The runs of at least 16 elements resume across one edit, reusing the elements before it and,
		// back in step after it, the moved elements after it.
		DocumentSession{Name: "runs of structs", Grammar: typedList, Text: strings.Repeat("ab=12,", 20) + "c=3",
			Steps: []DocumentStep{parse, edit(6, 6, "x=1,"), parse, edit(0, 0, "q=2,"), parse, edit(30, 32, "7"), parse, parse}},
		DocumentSession{Name: "runs of named nodes", Grammar: namedNodes, Text: strings.Repeat("ab;12;", 12),
			Steps: []DocumentStep{parse, edit(6, 6, "x;"), parse, edit(0, 0, "7;"), parse, edit(40, 42, "zz"), parse, parse}},
	)
	return out
}

// RunTypedDocumentSessionGo returns the transcript of the session on the typed Document of the
// generated Go parser (Document.ParseValue): for each parse, the evaluated and reused counts of the
// Document's statistics, the compute units that the parse reports (WithComputeReport) and whether it
// failed, the columns of DocumentSessionLine but the end. With convert, the parser converts the
// Node results outside Documents (ConvertIf), which ParseValue on the text then returns. The program
// fails where a view differs from the value of ParseValue on the Document's text, which a parse from
// scratch returns (viewcheck), or MaterializeValue from that value; where a view of an earlier
// result changes after later edits and parses; and so after seeded random edits that follow the
// session's steps, which print nothing.
func RunTypedDocumentSessionGo(t *testing.T, s DocumentSession, convert bool) string {
	t.Helper()
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "go.mod"), []byte(GoMod("fixture")), 0o644); err != nil {
		t.Fatal(err)
	}
	code := GeneratePackageIn(t, dir, "fixture", "p", s.Parse(t), common.GenOptions{Start: "main", Document: true, Types: true, NoOpt: ConvertIf(convert)})
	if !strings.Contains(code, "func MaterializeValue(") {
		t.Fatalf("%s: the typed Document has no views", s.Name)
	}
	for name, text := range map[string]string{
		"main/main.go":           strings.Replace(typedDocumentSessionGo, "SCRIPT", strconv.Quote(s.Script()), 1),
		"viewcheck/viewcheck.go": viewcheck.Source("viewcheck"),
	} {
		path := filepath.Join(dir, name)
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	cmd := childexec.Command("go", "run", "./main")
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), "GOTOOLCHAIN=local")
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("go run: %v\n%s", err, out)
	}
	return string(out)
}

// typedDocumentSessionGo is the program that runs a session on the typed Document of a generated Go
// parser.
const typedDocumentSessionGo = `package main

import (
	"encoding/json"
	"fmt"
	"math/rand"
	"reflect"
	"unicode/utf8"

	p "fixture/p"
	"fixture/viewcheck"
	sxirruntime "syntaxir.dev/sxir/pkg/runtime"
)

const data = SCRIPT

type step struct {
	Start, End, Times int
	Text              string
	Parse             bool
}

var c struct {
	Text  string
	Bytes bool
	Steps []step
}

// result is a typed result of the Document and the value of a parse of its text from scratch.
type result struct {
	text string
	view any
	err  error
	want any
}

var unit p.PositionUnit

// check compares the view v of the Document's parse of text with a parse of text from scratch.
func check(what, text string, v any, err error) result {
	want, wantErr := p.ParseValue(text, p.WithUnit(unit))
	if fmt.Sprint(err) != fmt.Sprint(wantErr) {
		panic(fmt.Sprintf("%s of %q: error %v; from scratch %v", what, text, err, wantErr))
	}
	if e := viewcheck.Check(v, want); e != nil {
		panic(fmt.Sprintf("%s of %q: %v", what, text, e))
	}
	return result{text, v, err, want}
}

// materialize compares got, MaterializeValue of the view of r, with the value from scratch.
func materialize(what string, got any, r result) {
	if !reflect.DeepEqual(got, r.want) {
		panic(fmt.Sprintf("%s of %q: MaterializeValue %#v; from scratch %#v", what, r.text, got, r.want))
	}
}

// recheck compares the views of the earlier results with their values: later edits and parses do
// not change them.
func recheck(what string, earlier []result) {
	for i, r := range earlier {
		if e := viewcheck.Check(r.view, r.want); e != nil {
			panic(fmt.Sprintf("%s: earlier result %d of %q: %v", what, i, r.text, e))
		}
	}
}

func main() {
	if err := json.Unmarshal([]byte(data), &c); err != nil {
		panic(err)
	}
	unit = p.CodePoints
	if c.Bytes {
		unit = p.Bytes
	}
	d, err := p.NewDocument(c.Text, p.WithUnit(unit))
	if err != nil {
		panic(err)
	}
	// nd takes the same edits and parses with Parse, whose history CacheStats counts as that of the
	// typed parses.
	nd, err := p.NewDocument(c.Text, p.WithUnit(unit))
	if err != nil {
		panic(err)
	}
	var earlier []result
	k := 0
	for _, s := range c.Steps {
		if !s.Parse {
			for range s.Times {
				if err := d.Edit(s.Start, s.End, s.Text); err != nil {
					panic(err)
				}
				if err := nd.Edit(s.Start, s.End, s.Text); err != nil {
					panic(err)
				}
			}
			continue
		}
		var units uint64
		v, err := d.ParseValue(sxirruntime.WithComputeReport(&units))
		r := check(fmt.Sprintf("parse %d", k), d.Text(), v, err)
		materialize(fmt.Sprintf("parse %d", k), p.MaterializeValue(v), r)
		recheck(fmt.Sprintf("parse %d", k), earlier)
		earlier = append(earlier, r)
		st := d.Stats()
		nd.Parse()
		if cs, ns := d.CacheStats(), nd.CacheStats(); cs.LiveMemoEntries != ns.LiveMemoEntries || cs.RepetitionElements != ns.RepetitionElements {
			panic(fmt.Sprintf("parse %d of %q: cache %+v; after Parse %+v", k, d.Text(), cs, ns))
		}
		fmt.Println(st.Evaluated, st.Reused, units, err != nil)
		k++
	}
	// Seeded random edits: a span of whole characters replaced by a piece of the session's text.
	rng := rand.New(rand.NewSource(int64(len(c.Text))*7919 + int64(len(c.Steps))))
	pieces := []string{"", c.Text}
	for i := range c.Text {
		_, n := utf8.DecodeRuneInString(c.Text[i:])
		pieces = append(pieces, c.Text[i:i+n])
	}
	for i := 0; i < 40; i++ {
		text := d.Text()
		bounds := []int{0}
		for off := range text {
			if off > 0 {
				bounds = append(bounds, off)
			}
		}
		if len(text) > 0 {
			bounds = append(bounds, len(text))
		}
		lo := rng.Intn(len(bounds))
		hi := lo + rng.Intn(min(len(bounds)-lo, 4))
		start, end := bounds[lo], bounds[hi]
		if unit == p.CodePoints {
			start, end = utf8.RuneCountInString(text[:start]), utf8.RuneCountInString(text[:end])
		}
		insert := pieces[rng.Intn(len(pieces))]
		if len(insert) > 8 {
			j := rng.Intn(len(c.Text))
			for j > 0 && !utf8.RuneStart(c.Text[j]) {
				j--
			}
			insert = c.Text[j:]
			insert = insert[:min(len(insert), 6)]
			for len(insert) > 0 && !utf8.ValidString(insert) {
				insert = insert[:len(insert)-1]
			}
		}
		if err := d.Edit(start, end, insert); err != nil {
			panic(err)
		}
		if i%3 == 2 {
			continue // edits that pile up before a parse
		}
		v, err := d.ParseValue()
		r := check(fmt.Sprintf("random edit %d", i), d.Text(), v, err)
		materialize(fmt.Sprintf("random edit %d", i), p.MaterializeValue(v), r)
		recheck(fmt.Sprintf("random edit %d", i), earlier)
		earlier = append(earlier, r)
	}
}
`
