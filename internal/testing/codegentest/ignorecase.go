package codegentest

// IgnoreCaseGenGrammar has case-insensitive literals in a choice, whose alternatives the generated
// parsers dispatch on their first character, and in a sequence.
const IgnoreCaseGenGrammar = `rule main = ("select"i / "from"i / "Sel"i "ect"i) " " "xy"i`

// IgnoreCaseGenInputs are parsed by every backend. They include a non-ASCII letter and the Kelvin
// sign, which the folding must not match.
var IgnoreCaseGenInputs = []string{
	"SELECT xY", "from XY", "selEct xy", "SEL ect xy", "select", "fRoM xy", "SELECT xz",
	"SELECX xy", "selecté xy", "SeLeCt xy", "KEL", "", "Sel ect XY", "FROM xy",
}

// FoldFailureGrammar has case-insensitive literals that fail after matching a part of their text, where an
// alternative, an optional, a predicate or a repetition (also one of the literal alone) continues from the
// literal's start, and where the parse fails at or past the literal. A failed literal ends at its start on
// every backend (the contract of flow.matchLit), so the backends agree on the accepted spans, the farthest
// position and the expected sets.
const FoldFailureGrammar = `rule main = (item ";")* $$
rule item = "éz"i / "é" "q" / "abc"i? "abx" / !"xyz"i [a-z]+ "!" / ("Q"i "r"i "s"i)+ "t" / "kl"i* "km"
`

// FoldFailureStreamGrammar is FoldFailureGrammar whose start rule streams its items.
const FoldFailureStreamGrammar = `rule main = (item ";")* #stream $$
rule item = "éz"i / "é" "q" / "abc"i? "abx" / !"xyz"i [a-z]+ "!" / ("Q"i "r"i "s"i)+ "t" / "kl"i* "km"
`

// FoldFailureInputs are parsed by every backend: each item fails a case-insensitive literal after a part of
// it, and the failing inputs end the parse inside or after one.
var FoldFailureInputs = []string{
	"éq;", "éZ;éq;", "abx;ABx;", "abX;", "xyq!;", "xyzq!;", "XYZQ!;", "qrsqrSt;", "QRqx;", "éq;abd;", "é", "ab",
	"qrsq", "klKLkm;", "kLkx;", "kmklkm;",
}
