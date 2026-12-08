package codegentest

// ListFieldsCases are grammars whose final struct literals take lists made in their actions: by concat of a
// list and a map, by a fused concat, by filter and by concat of a rule's list, in the order declared and in
// another, with fields whose ranges an action reads and fields whose ranges nobody reads, beside a struct
// literal that is not its rule's result and a projected map, which keep their list values, and an empty list whose
// range an action reads, made after arguments that evaluate under other build ranges, and a struct made from elements
// after multibyte text. The typed Go parser converts the elements of a list that only a final struct reads, and
// keeps the rest (go-list-fields); its values and units are those of the engine either way.
var ListFieldsCases = []Case{
	{Name: "typed list fields", Src: `type Word = node[string]
type Doc = { Items []Word; Tags []Word }
type Wrap = { Items []Word }
type Out = { W Wrap; D Doc }
@start
rule main Out = d:doc $$ => Out{W: Wrap{Items: $d.Items}, D: $d}
rule doc Doc = "[" f:word rest:(-"," w:word)* "]" t:tags => Doc{Items: concat(list($f), map($rest, (r) => r.$w)), Tags: concat($t)}
rule tags = ts:(-"#" w:word)* => map($ts, (x) => x.$w)
rule word Word = ([a-z]+) #atomic`, Inputs: []string{"[ab,cd]#x#y", "[a]", "[a,b,c]#z", "[]", "[a,]", "[a]#", "[a]#b#", ""}},
	{Name: "typed list fields in another order", Src: `type N = node[string]
type Pair = { Ks []N; Vs []N; Odd []N }
type Box = { P Pair }
@start
rule main Box = p:pair $$ => Box{P: $p}
rule pair Pair = "{" es:entry* "}" => Pair{Vs: map($es, (e) => e.$v), Odd: filter(map($es, (e) => e.$v), (v) => text(v) != "0"), Ks: concat(map($es, (e) => e.$k))}
rule entry = k:key "=" v:val ";"
rule key N = ([a-z]+) #atomic
rule val N = ([0-9]+) #atomic`, Inputs: []string{"{a=1;b=0;c=22;}", "{}", "{a=0;}", "{a=1;b=}", "{a=1;", ""}},
	{Name: "typed list fields of an inner struct", Src: `type N = node[string]
type In = { Xs []N }
type Out = { I In; Ys []N }
@start
rule main Out = "(" xs:(x:n -" "*)* ")" $$ => Out{I: In{Xs: concat(map($xs, (e) => e.$x))}, Ys: concat(list(), map($xs, (e) => e.$x))}
rule n N = ([a-z]+) #atomic`, Inputs: []string{"(ab cd)", "()", "(a)", "(a b", ""}},
	// The range of an empty list is the build range of its action. Items is read by member access, so it keeps the
	// list value of its elements, made at the constructor, after the arguments beside it that map lambdas and a struct
	// literal evaluate under their own build ranges: before the list in the declaration and after it in the literal.
	{Name: "typed list fields with an empty ranged list", Src: `type W = node[string]
type In = { Vs []W }
type Doc = { Ns []W; Items []W; I In; Ms []W }
type Wrap = { Items []W }
type Out = { W Wrap; D Doc }
@start
rule main Out = d:doc $$ => Out{W: Wrap{Items: $d.Items}, D: $d}
rule doc Doc = "[" xs:(x:word -","?)* "]" ns:(-"#" n:word)* ms:(-"@" m:word)* => Doc{Items: concat(map($xs, (e) => e.$x)), Ns: map($ns, (k) => k.$n), I: In{Vs: concat(map($ms, (k) => k.$m))}, Ms: map(filter($ms, (k) => text(k.$m) != "z"), (k) => k.$m)}
rule word W = ([a-z]+) #atomic`, Inputs: []string{"[]", "[]#a#bc", "[]@a@z", "[]#a@b", "[a]#b", "[a,b]@c", "[ab]", "[]#", "[", ""}},
	// After multibyte text a range in code points is not one in bytes: the struct made from the elements takes the
	// range of its rule in the unit of the parse.
	{Name: "typed list fields after multibyte text", Src: `type W = node[string]
type Doc = { Items []W }
type Out = { Lead W; D Doc }
@start
rule main Out = l:word d:doc $$ => Out{Lead: $l, D: $d}
rule doc Doc = "[" xs:(x:word -","?)* "]" => Doc{Items: concat(map($xs, (e) => e.$x))}
rule word W = ([a-zé😁]+) #atomic`, Inputs: []string{"é[a,😁]", "😁😁[]", "a[é]", "é[", ""}},
}
