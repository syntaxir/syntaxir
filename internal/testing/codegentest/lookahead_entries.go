package codegentest

import (
	"fmt"
	"strings"
)

// ReparseUnitsCase is a Document whose every parse, the first and the one after each edit, must count
// at most the compute units of a parse of its text from scratch (spec/runtime/documents.md, Bound,
// item 1).
type ReparseUnitsCase struct {
	Name, Grammar, Text string
	Edits               []DocumentEdit
}

// lagGrammar is a grammar in which the rule k, one long literal, is called by r at the position q
// after "#", and, where the text ends in "?", called at q again by alt before rest2. The parses of a
// Document reuse r at q, so the entry of k at q is never looked up and lags behind the edits.
func lagGrammar(alt, k string) string {
	return "rule main = pre \"#\" (r rest1 / " + alt + " rest2 / r \"%\") $$\n" +
		"rule pre = (k \";\" / k \",\" / \",\")*\n" +
		"rule r = k\n" + k +
		"rule rest1 = xs \"!\"\nrule rest2 = xs \"?\"\nrule xs = \"x\"*"
}

// lagText is the text of lagGrammar: twenty commas, which call k at as many positions so that a parse
// from scratch memoizes k on its first call at q, then "#", the literal of k and "x!".
var lagText = strings.Repeat(",", 20) + "#" + strings.Repeat("b", 1000) + "x!"

// lagEdits are the edits of a lagText of length n: inserts of "x" before its last character, more
// than the entries of a Document may lag behind, then the change of the last character to "?", which
// makes the parse reach alt at q.
func lagEdits(n int) []DocumentEdit {
	const inserts = 140
	edits := make([]DocumentEdit, 0, inserts+1)
	for i := 0; i < inserts; i++ {
		edits = append(edits, DocumentEdit{n - 1 + i, n - 1 + i, "x"})
	}
	return append(edits, DocumentEdit{n - 1 + inserts, n + inserts, "?"})
}

// LookaheadEntryCases are the ReparseUnitsCases of results computed inside lookaheads. In each the
// entry of k at q lags and is dropped, and the parse after the last edit evaluates k at q first
// inside a lookahead and then outside it, where a parse from scratch evaluates it once outside, when
// r calls it, and answers both later calls from that entry. Where the lookahead calls k itself, the
// Document's evaluation inside the lookahead must store an entry that answers the call outside it:
//   - lookahead: `&k k`, k with an action, which has no value-free twin;
//   - two lookaheads: `&k &k k`;
//   - negative lookahead: `!(k "z") k`;
//   - value-free twin: `&k k`, k without an action, so that the lookahead calls the twin of k, whose
//     entry answers no call of k, and the parse from scratch evaluates the twin there too;
//   - hidden call: the entry of the rule a, which calls k, is brought up to date by an edit after it
//     while that of k, which a's entry hides, goes on lagging (hiddenCallEdits).
var LookaheadEntryCases = []ReparseUnitsCase{
	{"lookahead", lagGrammar("&k k", lagValued), lagText, lagEdits(len(lagText))},
	{"two lookaheads", lagGrammar("&k &k k", lagValued), lagText, lagEdits(len(lagText))},
	{"negative lookahead", lagGrammar(`!(k "z") k`, lagValued), lagText, lagEdits(len(lagText))},
	{"value-free twin", lagGrammar("&k k", fmt.Sprintf("rule k = kb\nrule kb = %q\n", strings.Repeat("b", 1000))), lagText, lagEdits(len(lagText))},
	{"hidden call", hiddenCallGrammar, hiddenCallText, hiddenCallEdits()},
}

// hiddenCallGrammar is a grammar in which item first tries the rule a, which calls k after "+", and
// then, where neither "!" nor "?" follows, calls k at the same position inside a lookahead and outside
// it. pre calls k twice, so that a parse from scratch memoizes it.
const hiddenCallGrammar = `rule main = (pre / item)* $$
rule pre = "@" &k k ";" => 1
rule item = (a "!" ";" / a "?" ";" / "+" &k k "%" ";" / [yz] ";") => 1
rule a = ("+" k / "-") => 1
rule k = w "_"?
rule w = [a-z]+`

// hiddenCallText is the text of hiddenCallGrammar: the statement of pre, one of item that takes a with
// 1,000 characters of k, and two short ones.
var hiddenCallText = "@zz_;+" + strings.Repeat("b", 1000) + "_!;z;z;"

// hiddenCallEdits are the edits of hiddenCallText: 100 of the last statement, one that writes the "!"
// again, whose parse finds the entry of a and does not look up that of k, 100 more of the last
// statement, and the change of "!" to "%". Before the last parse the entry of a lags behind 101 edits,
// which it takes, and that of k behind 202, more than an entry may, so it is dropped.
func hiddenCallEdits() []DocumentEdit {
	mark, last := strings.Index(hiddenCallText, "!"), len(hiddenCallText)-2
	var edits []DocumentEdit
	for _, text := range []string{"!", "%"} {
		for i := range 100 {
			edits = append(edits, DocumentEdit{last, last + 1, "yz"[i%2 : i%2+1]})
		}
		edits = append(edits, DocumentEdit{mark, mark + 1, text})
	}
	return edits
}

// lagValued is the rule k of lagGrammar with an action, which has no value-free twin.
var lagValued = fmt.Sprintf("rule k = x:kb => $x\nrule kb = %q\n", strings.Repeat("b", 1000))

// lookaheadRecovered is the rule item of LookaheadFirstParseCases: it recovers an error at each "b".
const lookaheadRecovered = "rule item = (\"a\" @error(\"need a\") #recover(skip=[b])) z\nrule z = \"\""

// LookaheadFirstParseCases are FirstParseUnitsCases whose memoized rules are called inside lookaheads,
// where the first parse of a Document evaluates them as outside the lookaheads and stores entries that
// answer every call:
//   - growth lookahead: a growth step calls t inside a lookahead and then outside it;
//   - growth lookahead before the step: the lookahead `&(t "+")` holds for all but the last step;
//   - growth negative lookahead: each step tests `!("+" e "!")`, which calls the leader e;
//   - item lookahead: s calls item, which recovers an error, inside `&item` and then outside it;
//   - item negative lookahead: s calls item inside `!(item "!")`, which fails, and then outside it;
//   - list lookahead: a growth of lists tests `&(r "-")` before it takes r;
//   - cycle through lookaheads: a left-recursive cycle whose calls pass through lookaheads (R0 calls
//     R1 inside `!R1`, and R3 calls R0 inside `&R0`), so that leaders and calls in the context of a
//     growth are evaluated inside lookaheads, where calls that set lookaheads aside reuse their results;
//   - scan site and scan site n: the first statement walks its letters twice in a parse from scratch,
//     which does not memoize w, so that the scan site of w keeps records and answers half of the walks
//     of the statements after it, where a Document answers the second call of w from the memo. An entry
//     that answered only calls inside the lookahead would leave the Document two walks of each.
var LookaheadFirstParseCases = []FirstParseUnitsCase{
	{"growth lookahead", "rule main = e $$\nrule e = e \"+\" &t t / t\nrule t = \"x\"", "x" + strings.Repeat("+x", 200)},
	{"growth lookahead before the step", "rule main = e $$\nrule e = e \"+\" &(t \"+\") t / e \"+\" t / t\nrule t = \"x\"", "x" + strings.Repeat("+x", 200)},
	{"growth negative lookahead", "rule main = e $$\nrule e = e \"+\" t !(\"+\" e \"!\") / t\nrule t = \"x\"", "x" + strings.Repeat("+x", 100)},
	{"item lookahead", "rule main = s* $$\nrule s = &item item \".\"\n" + lookaheadRecovered, strings.Repeat("b.", 200)},
	{"item negative lookahead", "rule main = s* $$\nrule s = !(item \"!\") item \".\"\n" + lookaheadRecovered, strings.Repeat("b.", 200)},
	{"list lookahead", "rule main = e $$\n" +
		"rule e []_ = (a:r \"+\" b:\"x\" => concat($a, list($b))) / (&(r \"-\") a:r \"-\" b:\"x\" => concat($a, list($b))) / (b:\"x\" => list($b))\n" +
		"rule r []_ = x:e => concat($x)", "x" + strings.Repeat("-x", 200)},
	{"cycle through lookaheads", "rule main = R0 !.\nrule R0 = !R1 / \"a\"\nrule R1 = R3 \"b\" / \"a\"\n" +
		"rule R2 = !R0 \"b\" / \"a\" / (\"c\")+ R0 / \"b\"\nrule R3 = &R0 / R2 !R3 / ((R2)?)* R2 \"c\" / \"a\"", "acbcab"},
	{"scan site", scanSiteGrammar, strings.Repeat("a", 24) + ".;" + strings.Repeat("b", 1000) + "?;"},
	{"scan site 100", scanSiteGrammar, strings.Repeat("a", 24) + ".;" + strings.Repeat(strings.Repeat("b", 100)+"?;", 100)},
}

// scanSiteGrammar is the grammar of the cases scan site of LookaheadFirstParseCases.
const scanSiteGrammar = `rule main = item* $$
rule item = &(w "?" / w ".") (w "?" / w ".") ";" => 1
rule w = [a-z]+`

// LookaheadReplayCase is a grammar Grammar whose start rule calls the memoized rule k inside a
// lookahead and then outside it at the same position, the grammar Outside that makes only the call
// outside, and texts on which k recovers errors and records expectations at the farthest position: one
// that the parse fails on, after k, and one that it parses with the recovered errors. A Document's call
// outside the lookahead in Grammar reuses the entry stored inside it, which must replay the recovered
// errors and the expectations that the evaluation outside it in Outside records.
type LookaheadReplayCase struct {
	Name, Grammar, Outside string
	Texts                  []string
}

// lookaheadReplayRules are the rules of LookaheadReplayCases: k has an action, so a lookahead calls k
// itself; an item "b" not followed by "c" recovers an error by skipping a "d", and k expects "a" or "b"
// where its items end.
const lookaheadReplayRules = "rule k = x:items => $x\nrule items = item*\n" +
	"rule item = \"a\" / \"b\" (\"c\" @error(\"need c\") #recover(skip=[d]))\n"

// LookaheadReplayCases are the cases of LookaheadReplayCase: k under a lookahead and under a negative
// lookahead, followed by a negative lookahead, whose failure records no expectation once the call has
// restored the lookaheads it set aside, and "!".
var LookaheadReplayCases = []LookaheadReplayCase{
	{"lookahead", "rule main = &k k !\"q\" \"!\" $$\n" + lookaheadReplayRules, "rule main = k !\"q\" \"!\" $$\n" + lookaheadReplayRules,
		[]string{"abda?", "abda!"}},
	{"negative lookahead", "rule main = !(k \"z\") k !\"q\" \"!\" $$\n" + lookaheadReplayRules, "rule main = k !\"q\" \"!\" $$\n" + lookaheadReplayRules,
		[]string{"abdabda?", "abdabda!"}},
}
