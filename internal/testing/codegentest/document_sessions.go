package codegentest

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"syntaxir.dev/sxir/internal/backend/codegen/common"
	"syntaxir.dev/sxir/internal/frontend/parser"
	"syntaxir.dev/sxir/internal/testing/childexec"
	"syntaxir.dev/sxir/pkg/grammar/ast"
)

// DocumentSession is a conformance case of Document reuse: a grammar whose start rule is main, a text
// and the steps that edit and parse it. Every target runs it through its own runner, which prints the
// transcript of the session (DocumentSessionLine for each parse), and the transcripts of the targets
// are compared.
type DocumentSession struct {
	Name    string `json:"-"`
	Grammar string `json:"-"`
	// Text is the text the Document is made with; Bytes selects the Bytes unit for it and its edits,
	// which are in code points otherwise.
	Text  string         `json:"text"`
	Bytes bool           `json:"bytes"`
	Steps []DocumentStep `json:"steps"`
	// Long marks a case of the long tier.
	Long bool `json:"-"`
}

// DocumentStep is a step of a DocumentSession: with Parse set, a parse; with Stop set, a parse under
// a Compute limit of one unit, which the limit stops and which the transcript has no line for;
// otherwise Times repetitions (at least one) of the edit that replaces [Start, End) with Text.
type DocumentStep struct {
	Start int    `json:"start"`
	End   int    `json:"end"`
	Text  string `json:"text"`
	Times int    `json:"times"`
	Parse bool   `json:"parse"`
	Stop  bool   `json:"stop"`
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

// stop is the step of a parse that its Compute limit stops.
var stop = DocumentStep{Stop: true}

// documentListGrammar is a list of numbers and names whose items a Document reuses at moved
// positions.
const documentListGrammar = `@start
rule main = item ("," item)* $$
rule item = num / name
rule num = [0-9]+ #atomic
rule name = [a-z]+ #atomic`

// DocumentSessions are the shared conformance cases of Document reuse. Each exercises a part of the
// contract of memo entries (spec/runtime/documents.md, Reuse): entries before an edit stay, entries
// after it move with their values, entries that examined the unit before their position are evaluated
// again after an edit that ends there, pinned entries after an edit before them that changes the length
// of the text and entries with recovered errors after any edit before them, an entry at an insertion
// that examined nothing answers at both ends of the inserted text, an entry
// however many edits behind is reused when no edit replaced the input it examined, a long repetition
// resumes its run (Reuse Model), and a log of 65,536 edits drops the memo. Others reuse values that an
// edit moved where their nodes are shared: a node reached at two distances, a capture held twice and
// a growth over moved results.
var DocumentSessions = []DocumentSession{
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
		Steps: []DocumentStep{parse, edit(0, 0, "x"), parse, edit(13, 13, "i"), parse, edit(1, 2, "z"), parse}},
	{Name: "recovered", Grammar: `@start
rule main = (stmt)* $$
rule stmt = (name "=" num ";") #recover(skip=[^;]+ ";")
rule name = [a-z]+ #atomic
rule num = [0-9]+ #atomic`, Text: "a=1;b=?;c=3;",
		Steps: []DocumentStep{parse, edit(0, 0, "x"), parse, edit(6, 7, "2"), parse, edit(0, 1, ""), parse, edit(6, 7, "?"), parse, edit(0, 1, "\n"), parse}},
	// The edits at the end replace a unit with itself: they leave every entry before them valid, with
	// 128, 129 or 1000 edits to apply, which the lookup applies at once through the index of the log.
	{Name: "lag 128", Grammar: documentListGrammar, Text: "a,12,bc,3,d",
		Steps: []DocumentStep{parse, {Start: 10, End: 11, Text: "d", Times: 128}, parse, parse}},
	{Name: "lag 129", Grammar: documentListGrammar, Text: "a,12,bc,3,d",
		Steps: []DocumentStep{parse, {Start: 10, End: 11, Text: "d", Times: 129}, parse, parse}},
	{Name: "lag 1000", Grammar: documentListGrammar, Text: "a,12,bc,3,d",
		Steps: []DocumentStep{parse, {Start: 10, End: 11, Text: "d", Times: 1000}, parse, parse}},
	{Name: "lag moved", Grammar: documentListGrammar, Text: "a,12,bc,3,d",
		Steps: []DocumentStep{parse, {Start: 0, End: 0, Text: "x", Times: 60}, parse, {Start: 0, End: 1, Text: "", Times: 60}, edit(10, 11, "e"), parse}},
	// More than 128 edits that insert, delete and replace input before, between and after the items
	// keep the entries of the items between them, which the parse after them reuses, moved.
	{Name: "lag mixed", Grammar: documentListGrammar, Text: "a,12,bc,3,d,ef,45",
		Steps: []DocumentStep{parse, {Start: 0, End: 0, Text: "x", Times: 100}, {Start: 0, End: 50, Text: "", Times: 1},
			{Start: 58, End: 59, Text: "7", Times: 100}, {Start: 67, End: 67, Text: "6", Times: 100}, parse, parse}},
	// The same in code points of more than one byte, whose values move by positions while the entries
	// move by bytes.
	{Name: "lag mixed unicode", Grammar: strings.ReplaceAll(documentListGrammar, "[a-z]", "[a-zé]"), Text: "é,12,bé,3,d,eé,45",
		Steps: []DocumentStep{parse, {Start: 0, End: 0, Text: "é", Times: 100}, {Start: 0, End: 50, Text: "", Times: 1},
			{Start: 58, End: 59, Text: "7", Times: 100}, {Start: 67, End: 67, Text: "6", Times: 100}, parse, parse}},
	LagWitness("lag carried", LagCarriedGrammar),
	LagWitness("lag predicate", LagPredicateGrammar),
	InsertionPointWitness(3),
	// The edits bring entries of lam, which examined nothing, onto others under the same key: an insertion
	// copies those at its point after the inserted digit, and deleting the digit brings the copies back;
	// a deletion brings the entries at its end, computed in and out of a lookahead, onto those at its
	// start. One of each pair stays, as a store joins them.
	joinsWitness(),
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
	{Name: "log full", Grammar: documentListGrammar, Text: "a,12,bc,3,d", Long: true,
		Steps: []DocumentStep{parse, {Start: 10, End: 11, Text: "d", Times: 1<<16 - 1}, parse, edit(10, 11, "d"), parse, parse}},
	// A parse that its limit stops drops the memo and the runs: the parse after it reuses nothing.
	{Name: "stopped parse", Grammar: documentListGrammar, Text: "a,12,bc,3,d",
		Steps: []DocumentStep{parse, edit(10, 11, "e"), stop, parse, edit(0, 1, "f"), parse}},
	// A parse that its limit stops drops the memo, the runs and the edit log: the edits before it
	// count toward no later fill of the log, so the parse after 65,536 more edits still reuses.
	{Name: "stopped parse empties the log", Grammar: documentListGrammar, Text: "a,12,bc,3,d", Long: true,
		Steps: []DocumentStep{parse, edit(10, 11, "d"), stop, parse, {Start: 10, End: 11, Text: "d", Times: 1 << 16}, parse}},
}

// lagWitnessLiteral is the literal of the items of the lag witnesses (LagWitness).
const lagWitnessLiteral = "abcdefghijklmnopqrstuvwxyzABCD"

// LagCarriedGrammar and LagPredicateGrammar are the grammars of the lag witnesses (LagWitness). In the
// first, the predicates of C read L ahead under the variable v, whose entries the edits of the digits
// leave behind while the entry of Item that carries them is evaluated again; in the second, K is
// evaluated under two values of v, one of which a predicate refuses.
const (
	LagCarriedGrammar = `var v int = 0

@start
rule main = Warm ";" Item* !.
rule Warm = (&(L "x") "q" / "LIT")*
rule L = { v != 3 } ("LIT" X)+
rule X = ""
rule C = { v := 3 } !L { v := 1 } &(L ";") { v := 2 } &(L ";")
rule Item = "x" "LIT" C "LIT" ";" "." [0-9] "!" / "x" &(L "z") / "x" "LIT" { v := 1 } &(L ";") { v := 2 } &(L ";") "LIT" ";" "." [0-9] "?"`
	LagPredicateGrammar = `var v int = 0

@start
rule main = Warm ";" Item* !.
rule Warm = "LIT"*
rule K = { v != 3 } "LIT" "LIT" X
rule X = ""
rule C = { v := 3 } (K / "") { v := 1 } K
rule Item = "x" C ";" "." [0-9] "!" / "x" { v := 1 } &(k:K) K ";" "." [0-9] "?"`
)

// LagWitness returns a session of 50 items of the grammar, whose literal LIT stands for
// lagWitnessLiteral: after a first parse, 100 edits of the digits of the items leave the entries of
// the predicates far behind the log, and after a second parse, an edit of the end of each item makes
// every item take its other option. The last parse reuses the entries that no edit reached, however
// many edits behind, and counts at most the units of a parse of its text from scratch
// (spec/runtime/documents.md, Bound).
func LagWitness(name, grammar string) DocumentSession {
	const items, fill = 50, 100
	warm := strings.Repeat(lagWitnessLiteral, 4)
	item := "x" + lagWitnessLiteral + lagWitnessLiteral + ";.0!"
	text := []byte(warm + ";" + strings.Repeat(item, items))
	base, il := len(warm)+1, len(item)
	steps := []DocumentStep{parse}
	for k := range fill {
		at := base + (k%items)*il + il - 2
		rep := "1"
		if text[at] == '1' {
			rep = "0"
		}
		text[at] = rep[0]
		steps = append(steps, edit(at, at+1, rep))
	}
	steps = append(steps, parse)
	for i := range items {
		at := base + i*il + il - 1
		steps = append(steps, edit(at, at+1, "?"))
	}
	steps = append(steps, parse)
	return DocumentSession{Name: name, Grammar: strings.ReplaceAll(grammar, "LIT", lagWitnessLiteral),
		Text: warm + ";" + strings.Repeat(item, items), Steps: steps}
}

// InsertionPointWitness returns a session of the given number of groups d (a "!" / &lam lam "x") on
// the text of as many copies of "0x", which inserts "5" before each x, from the last, and parses. The
// call of lam at each x evaluates sixty calls of eps, which examine nothing, and after the insertion
// at its position the entry of lam moves with the input while the entries of eps stay at the insertion
// point: the parse after the edits reuses the moved entry of lam in the lookahead and evaluates lam in
// the other state, whose calls of eps a parse from scratch answers from the entries the lookahead left
// at their position. An insertion keeps an entry that examined nothing at the insertion point, as
// usable at the position after the inserted input as at its own (spec/runtime/documents.md, "Entries
// under edits"), so that the parse counts at most the units of a parse of its text from scratch.
func InsertionPointWitness(groups int) DocumentSession {
	group := ` d (a "!" / &lam lam "x")`
	grammar := "@start\nrule main = &lam &lam" + strings.Repeat(group, groups) + " $$\n" +
		"rule a = lam \"x\"\nrule lam =" + strings.Repeat(" eps", 60) + " => \"s\"\nrule eps = \"\"\nrule d = [0-9]*"
	steps := []DocumentStep{parse}
	for i := groups - 1; i >= 0; i-- {
		steps = append(steps, edit(2*i+1, 2*i+1, "5"))
	}
	steps = append(steps, parse)
	return DocumentSession{Name: "insertion point " + strconv.Itoa(groups), Grammar: grammar,
		Text: strings.Repeat("0x", groups), Steps: steps}
}

// joinsWitness returns the session of the joins of entries that edits bring to one key, on the grammar
// of the insertion point witnesses.
func joinsWitness() DocumentSession {
	s := InsertionPointWitness(3)
	s.Name = "joins"
	s.Steps = []DocumentStep{parse, edit(1, 1, "5"), parse, edit(1, 2, ""), parse, edit(3, 3, "7"), edit(3, 4, ""), parse,
		edit(0, 2, ""), parse, edit(2, 2, "5"), edit(0, 1, ""), parse}
	return s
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
const c: { text: string; bytes: boolean; steps: { start: number; end: number; text: string; times: number; parse: boolean; stop: boolean }[] } = SCRIPT;
const unlimited = { limits: { compute: Number.MAX_SAFE_INTEGER } };
// replay makes the Document and runs the steps up to the parse k, which it parses with options; the
// parses before it have no limit.
const replay = (k: number, options: p.ParseOptions) => {
  const made = p.createDocument(c.text, { unit: c.bytes ? p.Bytes : p.CodePoints });
  if (made.error !== null) throw made.error;
  const d = made.document!;
  let n = 0;
  for (const s of c.steps) {
    if (s.stop) {
      const e = d.parse({ limits: { compute: 1 } }).error;
      if (!(e instanceof p.ParseInterruptionError && e.kind === "compute-limit")) throw new Error("a parse under one unit: " + String(e));
      continue;
    }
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
	Parse, Stop       bool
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
		if s.Stop {
			_, err := d.Parse(p.WithLimits(p.Limits{Compute: 1}))
			stopped(err)
			continue
		}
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

// stopped panics unless err is that of a parse that its Compute limit stopped.
func stopped(err error) {
	var le *p.LimitError
	if !errors.As(err, &le) || le.Kind != p.LimitCompute {
		panic(fmt.Sprint("a parse under one unit: ", err))
	}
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
		// The entry of m, which examines nothing, stays at an insertion at its position and a copy of it
		// moves past the inserted input, where the second call finds it: the node of the copy is at the
		// position after the insertion, as that of a parse from scratch is.
		DocumentSession{Name: "moved copy at an insertion", Grammar: "type Two = { A node[string]; B node[string] }\n@start\nrule main Two = a:m \"x\"* b:m $$ => Two{A: $a, B: $b}\nrule m = \"\"\n",
			Text: "", Steps: []DocumentStep{parse, edit(0, 0, "x"), parse, edit(0, 0, "xx"), parse, edit(3, 3, "x"), parse}},
	)
	return out
}

// RunTypedDocumentSessionGo returns the transcript of the session on the typed Document of the
// generated Go parser (Document.ParseValue): for each parse, the evaluated and reused counts of the
// Document's statistics, the compute units that the parse reports (WithComputeReport) and whether it
// failed, the columns of DocumentSessionLine but the end. With convert, the parser converts the
// Node results of the Document (ConvertIf). The program fails where a value
// or an error differs from those of ParseValue on the Document's text, which a parse from scratch
// returns.
func RunTypedDocumentSessionGo(t *testing.T, s DocumentSession, convert bool) string {
	t.Helper()
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "go.mod"), []byte(GoMod("fixture")), 0o644); err != nil {
		t.Fatal(err)
	}
	code := GeneratePackageIn(t, dir, "fixture", "p", s.Parse(t), common.GenOptions{Start: "main", Document: true, Types: true, NoOpt: ConvertIf(convert)})
	if direct := strings.Contains(code, "TypedDocumentParse("); direct == convert {
		t.Fatalf("%s: the typed Document parses directly: %v, want %v", s.Name, direct, !convert)
	}
	if err := os.MkdirAll(filepath.Join(dir, "main"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "main", "main.go"), []byte(strings.Replace(typedDocumentSessionGo, "SCRIPT", strconv.Quote(s.Script()), 1)), 0o644); err != nil {
		t.Fatal(err)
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
	"errors"
	"fmt"
	"reflect"

	p "fixture/p"
	sxirruntime "syntaxir.dev/sxir/pkg/runtime"
)

const data = SCRIPT

type step struct {
	Start, End, Times int
	Text              string
	Parse, Stop       bool
}

var c struct {
	Text  string
	Bytes bool
	Steps []step
}

// stopped panics unless err is that of a parse that its Compute limit stopped.
func stopped(err error) {
	var le *p.LimitError
	if !errors.As(err, &le) || le.Kind != p.LimitCompute {
		panic(fmt.Sprint("a parse under one unit: ", err))
	}
}

func main() {
	if err := json.Unmarshal([]byte(data), &c); err != nil {
		panic(err)
	}
	unit := p.CodePoints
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
	k := 0
	for _, s := range c.Steps {
		if s.Stop {
			_, err := d.ParseValue(p.WithLimits(p.Limits{Compute: 1}))
			stopped(err)
			_, err = nd.Parse(p.WithLimits(p.Limits{Compute: 1}))
			stopped(err)
			continue
		}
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
		want, wantErr := p.ParseValue(d.Text(), p.WithUnit(unit))
		if !reflect.DeepEqual(v, want) || fmt.Sprint(err) != fmt.Sprint(wantErr) {
			panic(fmt.Sprintf("parse %d of %q: %#v, %v; from scratch %#v, %v", k, d.Text(), v, err, want, wantErr))
		}
		st := d.Stats()
		nd.Parse()
		if cs, ns := d.CacheStats(), nd.CacheStats(); cs.LiveMemoEntries != ns.LiveMemoEntries || cs.RepetitionElements != ns.RepetitionElements {
			panic(fmt.Sprintf("parse %d of %q: cache %+v; after Parse %+v", k, d.Text(), cs, ns))
		}
		fmt.Println(st.Evaluated, st.Reused, units, err != nil)
		k++
	}
}
`
