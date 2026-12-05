package codegentest

// TextCaptures is a grammar whose rules read captures only as their text, where the captures call
// rules whose values are string nodes of exactly their match (text captures): the start and
// end tags of el, a case-insensitive keyword, a quoted string of a declared string node type, a capture
// inside a positive lookahead, one in an alternative, and the two captures of d in dual, which share a
// slot that an alternative without d restores. Its other captures keep their nodes: r is a field of a
// struct, w calls a rule with an action, s calls a rule that calls another, and the captures of m in
// mixed share a slot with one that calls a rule with an action.
const TextCaptures = `package tc

type Tag = node[string]
type Pair = { L string; R node[string] }
type El = { Name string; Kids []El; Attrs []string; Pairs []Pair }

@start
rule main El = ws e:el ws $$ => $e
rule el El = (
    "<" n:name as:(-ws a:attr)* ws ("/>" / ">" ks:(-ws k:el)* ps:(-ws p:pair)* ws "</" c:name {text($c) == text($n)} @error(message="mismatched end tag") ">")
) => El{Name: text($n), Kids: map($ks, (x) => x.$k), Attrs: map($as, (x) => x.$a), Pairs: map($ps, (x) => x.$p)}
rule attr string = k:kw "=" (q:quoted / u:name) &(t:tail) => text($k) + "=" + text($q) + text($u) + text($t)
rule pair Pair = "(" l:name ":" r:name ("@" w:act / "#" s:named / "!" d:dual / "~" m:mixed)? ")" => Pair{L: text($l) + text($w) + text($s) + text($d) + text($m), R: $r}
rule dual = (d:name "," / [a-z]+ "." / d:kw) => text($d)
rule mixed = (m:name "," / m:act) => text($m)
rule act = a:name => $a
rule named = name
rule kw = "on"i / "off"i / [a-z]
rule quoted Tag = ("\"" [^"]* "\"") #atomic
rule tail = [ />]
rule name = ([a-zA-Z_] [a-zA-Z0-9_\-]*) #atomic
rule ws = [ \t\n]*
`

// TextCaptureInputs are inputs of TextCaptures: well-formed elements, mismatched end tags, keywords in
// either case, and inputs that end early.
var TextCaptureInputs = []string{
	"", "<a/>", "<a></a>", "<a ></a>", "<a on=\"x\"/>", "<a ON=\"1\" b=c/>", "<a off=\"\" x=y></a>", "<a><b/></a>",
	"<a></b>", "<a><b></a></b>", "<a>(x:y) (z:w)</a>", "<a>(x:y)</A>", "<a", "<a on=", "<a on=\"x", "<é/>", "<a\xff/>",
	"<a><b><c/></b><d e=\"f\"></d></a>", "<abc-1 Off=k></abc-1>", "<a>(x:)</a>", "<a>(x:y@z)(p:q#r)</a>", "<a>(x:y@)</a>",
	"<a>(x:y!ab,)</a>", "<a>(x:y!ab.)</a>", "<a>(x:y!on)</a>", "<a>(x:y!)</a>", "<a>(x:y~ab,)</a>", "<a>(x:y~ab)</a>",
}

// TextCaptureCases are the cases on which the backends are compared on text captures: TextCaptures
// and grammars at the edges of the construct (spec/runtime/parsing.md, Evaluations of Rules).
//
//   - "text captures": TextCaptures.
//   - "memoized span-valued callee": captures read only as text of span-valued rules that are
//     memoized, since they call a rule and are called from several places, so that they are no text
//     captures and their calls evaluate the rules.
//   - "missing-token insertion": text captures in a grammar with #missing outside the rules they call,
//     which a parse with missing-token insertion runs on the tables with insertion.
//   - "stream": a grammar with #stream, whose captures read only as text are no text captures.
func TextCaptureCases() []Case {
	return []Case{
		{Name: "text captures", Src: TextCaptures, Inputs: TextCaptureInputs},
		{Name: "memoized span-valued callee", Src: `package tm
type KV = { K string; V string }
@start
rule main []KV = xs:(-ws p:pair)* ws $$ => map($xs, (x) => x.$p)
rule pair KV = k:word ws "=" ws (v:word / v:num) ";" => KV{K: text($k), V: text($v)}
rule word = (letter [a-z0-9]*) #atomic
rule num = (digit+) #atomic
rule letter = [a-z]
rule digit = [0-9]
rule ws = [ \n]*
`, Inputs: []string{"", "a=b;", "a = 12; bc=d1;", "a=;", "a=b", "1=b;", "ab=cd;ef=gh;", " a=b; ", "é=b;"}},
		{Name: "missing-token insertion", Src: `package ti
type KV = { K string; V string }
@start
rule main []KV = xs:(-ws p:pair)* ws $$ => map($xs, (x) => x.$p)
rule pair KV = k:name ws "=" ws v:value semi => KV{K: text($k), V: text($v)}
rule semi = ";" #missing
rule name = ([a-z]+) #atomic
rule value = ([0-9]+ / "\"" [^"]* "\"") #atomic
rule ws = [ \n]*
`, Inputs: []string{"", "a=1;", "a=1", "a = 1 b=2;", "a=\"x\";c=2", "a=;", "=1;", "a=1;;", "é=1"}},
		{Name: "stream", Src: `package ts
@start
rule main = item* #stream $$
rule item = k:name "=" v:name ";" {text($k) != text($v)} => text($k) + text($v)
rule name = ([a-z]+) #atomic
`, Inputs: []string{"", "a=b;", "a=a;", "a=b;c=d;", "a=b", "a=;", "ab=cd;e=f;"}},
	}
}
