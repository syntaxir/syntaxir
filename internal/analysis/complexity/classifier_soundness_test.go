package complexity

import "testing"

// classifierSoundnessCases pins the class of the grammars that the soundness review of the cost
// classifier found: reads of variables that hold values of calls, growing units led by predicates
// and calls that match no input, growths that a unit throws away, and units that a lookahead
// decides. Degree -1 leaves the degree open; growing -1 leaves the growing-variable bindings open.
var classifierSoundnessCases = []struct {
	group, name, src string
	class            ComplexityClass
	degree, growing  int
}{
	{"variables", "copy of a read of a call value, doubling", `var x string = "q"
@start
rule s string = v:r $$ => $v
rule r string = ("(" c:r ")" {x := $c} => x + x) / ("a" => "a")
`, ClassExp, -1, -1}, // p1
	{"variables", "x + \"b\" over a call value", `var x string = "q"
@start
rule s string = v:r $$ => $v
rule r string = ("(" c:r ")" {x := $c} => x + "b") / ("a" => "a")
`, ClassPoly, 2, -1}, // p2
	{"variables", "$c + \"b\" control", `var x string = "q"
@start
rule s string = v:r $$ => $v
rule r string = ("(" c:r ")" {x := $c} => $c + "b") / ("a" => "a")
`, ClassPoly, 2, -1}, // p3
	{"variables", "copy in a rule called after the binding", `var x string = "q"
@start
rule s string = v:r $$ => $v
rule r string = ("(" c:r ")" {x := $c} v:t => $v) / ("a" => "a")
rule t string = "" => x + x
`, ClassExp, -1, -1}, // p4
	{"variables", "x + \"b\" in a rule called after the binding", `var x string = "q"
@start
rule s string = v:r $$ => $v
rule r string = ("(" c:r ")" {x := $c} v:t => $v) / ("a" => "a")
rule t string = "" => x + "b"
`, ClassPoly, 2, -1}, // p5
	{"variables", "read without a copy", `var x string = "q"
@start
rule s string = v:r $$ => $v
rule r string = ("(" c:r ")" {x := $c} => x) / ("a" => "a")
`, ClassLinearEnv, -1, -1}, // p6
	{"variables", "doubling in a positive lookahead", `var x string = "q"
@start
rule s string = v:r $$ => $v
rule r string = (&({x := x + x}) "y" v:r => $v) / ("z" => x)
`, ClassExp, -1, 1}, // p7
	{"variables", "extension in a positive lookahead", `var x string = "q"
@start
rule s string = v:r $$ => $v
rule r string = (&({x := x + "a"}) "y" v:r => $v) / ("z" => x)
`, ClassExp, -1, -1}, // p8
	{"variables", "extension before the call control", `var x string = "q"
@start
rule s string = v:r $$ => $v
rule r string = ({x := x + "a"} "y" v:r => $v) / ("z" => x)
`, ClassExp, -1, -1}, // p9
	{"variables", "doubling in a discard control", `var x string = "q"
@start
rule s string = v:r $$ => $v
rule r string = (-({x := x + x} "y") v:r => $v) / ("z" => x)
`, ClassExp, -1, -1}, // p10
	{"variables", "bounded chain without recursion", `var x string = "q"
@start
rule s = a:A {x := $a} A $$
rule A string = {x := x + x} => x
`, ClassLinearEnv, -1, -1}, // p11
	// The call r is under a negative lookahead, but it sees the binding before the lookahead and
	// evaluates the binding again: on "(" n times and "a" the value of x doubles n times, and the
	// parse of 24 "(" exceeds a compute limit of 2^20 that 16 stay within.
	{"variables", "doubling before a call in a negative lookahead", `var x string = "q"
@start
rule s = r $$
rule r = {x := x + x} "(" !(r "]") ")" / "a"
`, ClassExp, -1, -1}, // neg1
	// The step goes on past the lookahead to a left call that reads the seed: on "x" and n times "a"
	// each step reads R to the end of the input, fails at the "!", and takes E "a", so the cost
	// grows as n^2.
	{"growing", "later left call after a positive lookahead", `@start
rule main = E $$
rule E = E R "!" / &"x" (E "a" / "x")
rule R = R "a" / "a"
`, ClassUnknown, -1, -1},
	{"growing", "later left call after a negative lookahead", `@start
rule main = E $$
rule E = E R "!" / !"-" (E "a" / "x")
rule R = R "a" / "a"
`, ClassUnknown, -1, -1},
	{"growing", "later left call after a lookahead in a member rule", `@start
rule main = E $$
rule E = E R "!" / F
rule F = &"x" (E "a" / "x")
rule R = R "a" / "a"
`, ClassUnknown, -1, -1},
	{"growing", "later left call without a lookahead", `@start
rule main = E $$
rule E = E R "!" / (E "a" / "x")
rule R = R "a" / "a"
`, ClassUnknown, -1, -1},
	{"growing", "later left call after a lookahead, committing control", `@start
rule main = E $$
rule E = E "+" R "!" / &"x" (E "a" / "x")
rule R = R "a" / "a"
`, ClassLinear, 0, -1},
	// The last alternative of X enters the growth of L, which goes on past the "a" with [ab]: on n
	// times "ab" and "z" the first alternative of each X reads "ab" and the rest of the input in
	// the X after it and fails at the "!", and the growth of L then reads the rest again, one
	// character in each step, so the cost grows as n^2. Neither the word "ab" nor the shared "a"
	// tells the two apart.
	{"growing", "word that the steps of an entered growth match", `@start
rule main = X $$
rule L = L [ab] / "a" / X "y"
rule X = "ab" X "!" / L "z"
`, ClassUnknown, -1, -1},
	// The same rules with X first: X is then the leader of the cycle, and its growth is the one
	// that the check follows. The order of the rules must not make the grammar linear.
	{"growing", "word that the steps of an entered growth match, with the other leader", `@start
rule main = X $$
rule X = "ab" X "!" / L "z"
rule L = L [ab] / "a" / X "y"
`, ClassUnknown, -1, -1},
	{"growing", "literals that the steps of an entered growth match", `@start
rule main = X $$
rule L = L [ab] / "a" / X "y"
rule X = "a" "b" X "!" / L "z"
`, ClassUnknown, -1, -1},
	{"growing", "word that the steps of an entered growth match after a shared call", `@start
rule main = X $$
rule L = L [ab] / T "a" / X "y"
rule X = T "ab" X "!" / L "z"
rule T = "-"?
`, ClassUnknown, -1, -1},
	{"growing", "word that the steps of an entered growth match through a member", `@start
rule main = X $$
rule L = M / "a" / X "y"
rule M = L [ab]
rule X = "ab" X "!" / L "z"
`, ClassUnknown, -1, -1},
	// Quadratic on n times "a" and "z".
	{"growing", "literal and lookahead that the steps of an entered growth pass", `@start
rule main = X $$
rule L = L [ab] / "a" / X "y"
rule X = "a" !"c" X "!" / L "z"
`, ClassUnknown, -1, -1},
	// The path from the last alternative of X enters the growth of R, and at the end of the body
	// of X the growth of L around it goes on past the "a" with [ab]: on n times "ab" and "a" the
	// steps of L read again what the first alternative of X read.
	{"growing", "word that the steps of a growth around the entered one match", `@start
rule main = L $$
rule R = R "b" / "a" / X "y"
rule X = "ab" L "!" / R "a"
rule L = L [ab] / X
`, ClassUnknown, -1, -1},
	{"growing", "word that the steps of a growth around the entered one match, with the other rule first", `@start
rule main = L $$
rule X = "ab" L "!" / R "a"
rule R = R "b" / "a" / X "y"
rule L = L [ab] / X
`, ClassUnknown, -1, -1},
	{"growing", "word with another first character than the entered growth, control", `@start
rule main = L $$
rule R = R "b" / "a" / X "y"
rule X = "xb" L "!" / R "a"
rule L = L [ab] / X
`, ClassLinear, 0, -1},
	{"growing", "word that the steps of an entered growth do not match, control", `@start
rule main = X $$
rule L = L [ac] / "a" / X "y"
rule X = "ab" X "!" / L "z"
`, ClassLinear, 0, -1},
	{"growing", "entered growth with another first character, control", `@start
rule main = X $$
rule L = L "x" / "q" / X "y"
rule X = "x" X "!" / L "z"
`, ClassLinear, 0, -1},
	{"growing", "predicate before the left call (off-cycle empty call)", `@start
rule s = E $$
rule E = Z E R "!" / E "+" "x" / "x"
rule Z = ""
rule R = [ ]*
`, ClassLinear, 0, -1}, // p12
	{"growing", "predicate before the left call", `@start
rule s = E $$
rule E = {true} E R "!" / E "+" "x" / "x"
rule Z = ""
rule R = [ ]*
`, ClassLinear, 0, -1}, // p13
	{"growing", "growing unit without predicate control", `@start
rule s = E $$
rule E = E R "!" / E "+" "x" / "x"
rule Z = ""
rule R = [ ]*
`, ClassLinear, 0, -1}, // p14
	{"growing", "alternative dropped before a growing one, dropped result regrown", `@start
rule main = S $$
rule S = R "z" / S "q" / "y"
rule R = R "q" / S
`, ClassUnknown, 2, -1}, // p15
	{"growing", "dropped result behind a predicate", `@start
rule main = S $$
rule S = R "z" / {true} S "q" / "y"
rule R = R "q" / S
`, ClassUnknown, 2, -1}, // p16
	{"growing", "left call that fails after a path through a call", `@start
rule s = E $$
rule E = F "+" "x" / E [a-z] / "a"
rule F = E "z" / "a" [a-z]* "?"
`, ClassUnknown, -1, -1}, // p17
	{"growing", "left call that fails after a path through a group", `@start
rule s = E $$
rule E = (E "z" / "a" [a-z]* "?") "+" "x" / E [a-z] / "a"
`, ClassUnknown, -1, -1}, // p18
	{"growing", "dropped result, last alternative", `@start
rule main = S $$
rule S = R "z" / S "q"
rule R = R "q" / S / "y"
`, ClassUnknown, 2, -1}, // c5last
	{"growing", "dropped result behind an option", `@start
rule main = S $$
rule S = R "z" / "w"? S "q" / "y"
rule R = R "q" / S
`, ClassUnknown, 2, -1}, // c5w
	{"growing", "lookahead of the cycle itself", `@start
rule s = E $$
rule E = &E "A" [a-z]* "?" / E [a-z] / "A"
`, ClassUnknown, -1, -1}, // pla
	{"growing", "lookahead of the cycle itself in a group", `@start
rule s = E $$
rule E = &(E) "A" [a-z]* "?" / E [a-z] / "A"
`, ClassUnknown, -1, -1}, // pla2
	{"growing", "lookahead scan over the left call", `@start
rule s = E $$
rule E = &("A" [a-z]*) E [a-z] / "A"
`, ClassUnknown, 2, -1}, // la1
	{"growing", "empty call before a scan", `@start
rule s = E $$
rule E = Z "a" [a-z]* "?" / Z E [a-z] / "a"
rule Z = ""
`, ClassUnknown, 2, -1}, // zs1
	{"growing", "shared scan after the growing alternative", `@start
rule s = E $$
rule E = "A" W "!" [a-z]* "?" / E "y" / "A" W "x"
rule W = [ ]*
`, ClassPoly, 2, -1}, // dw1
	{"thrown", "growth thrown away in the step of another leader (main repeats S)", `@start
rule main = S* $$
rule S = R "z" / S "q" / "a"
rule R = R [ac] / S
`, ClassUnknown, 2, -1}, // n1
	{"thrown", "growth thrown away in the step of another leader", `@start
rule main = (S "b")* $$
rule S = R "z" / S "q" / "a"
rule R = R [ab] / S "b"
`, ClassUnknown, -1, -1}, // n2
	{"thrown", "growth thrown away by a rule that is not a leader", `@start
rule main = (S "b")* $$
rule S = R "z" / "a"
rule R = R [ab] / S "b"
`, ClassUnknown, -1, -1}, // n3
	{"thrown", "growth of a leader that the other leader reads", `@start
rule main = S $$
rule S = R "z" / S "q" / R
rule R = R "b" / S "y" / "c"
`, ClassUnknown, -1, -1}, // s4b
	{"thrown", "cut after a left call makes a later step take an alternative the first did not reach", `@start
rule main = S $$
rule S = S "w" / R "z" / "c" Bs
rule Bs = "b" Bs / ""
rule R = (R #cut "b" / S "y" / "c") / S "x"
`, ClassUnknown, -1, -1}, // s4d
	// Declaration-order leaders make x a leader of the cycle with r, which the classifier does not
	// analyze yet. The class falls back to Unknown (sound) instead of Polynomial 2. Restore ClassPoly
	// and the early restart detection with #314 (Classifier: keep ClassPoly and early restarts when
	// declaration-order leaders add a leader to a cycle).
	{"shared calls", "a shared call of a cycle rule lies in the growths of the unit, not of the continuation", `@start
rule top = item* $$
rule item = x "!" / r "?" / "."
rule x = r "a"
rule r = r "c" / x "d" / "e"
`, ClassUnknown, -1, -1}, // w2: the spec does not share r (it is reached through x); no super-linear input is known
	// The call S after "c" lies after leaving the body of S, outside the growth of S that the
	// unit sees, so it is not shared and the alternative is not committing. Without the record of
	// the bodies a path has left, the grammar is classified linear.
	{"shared calls", "a call of a cycle rule after leaving the body of a rule of the cycle is not shared", `@start
rule main = S $$
rule S = S "c" S / "x"
`, ClassUnknown, -1, -1}, // reduced from seed 1655
	{"thrown", "nested reads", `@start
rule main = S $$
rule S = S "q" / R "s" / "y"
rule R = R "r" / S "t"
`, ClassUnknown, -1, -1}, // t1
	{"thrown", "lookahead regrowth", `@start
rule main = S $$
rule S = &R S "q" / "y"
rule R = R ("q" / "r") / S "t" / "y"
`, ClassUnknown, -1, -1}, // t2
	{"thrown", "three leaders", `@start
rule main = S $$
rule S = &R S "q" / "y"
rule R = &T R "q" / "y"
rule T = T "q" / S "z" / "y"
`, ClassUnknown, -1, -1}, // t3
	{"thrown", "tree carried after the growing alternative", `@start
rule main = S $$
rule S = S "q" / R "!" / "y"
rule R = R "q" / S
`, ClassUnknown, -1, -1}, // t4
	{"decided", "deciding negative lookahead with a scan", `@start
rule main = ( !(a ([a-z] #cut)* "!" / a) a ";" / a )* $$
rule a = "a"
`, ClassPoly, 2, -1}, // k8
	{"decided", "deciding negative lookahead of a rule with a scan", `@start
rule main = ( !k a ";" / a )* $$
rule k = a ([a-z] #cut)* "!" / a
rule a = "a"
`, ClassPoly, 2, -1}, // m1
	{"decided", "deciding negative lookahead of a rule that calls a memoized scan", `@start
rule main = ( !k a ";" / a )* $$
rule k = a s "!" / a
rule s = ([a-z] #cut)*
rule a = "a"
`, ClassPoly, 2, -1}, // m2
	{"decided", "decisive call that expands to a deciding negative lookahead", `@start
rule main = ( c "x" / "q" )* $$
rule c = !("q" s) "b"
rule s = ([q] #cut)*
`, ClassPoly, 2, -1}, // c5
	{"decided", "passed positive lookahead starting with a scanning negative lookahead", `@start
rule main = ( &k "x" / "q" )* $$
rule k = !("q" s) "b"
rule s = ([q] #cut)*
`, ClassPoly, 2, -1}, // c6
	{"decided", "passed positive lookahead of a rule with a scan", `@start
rule main = ( &k "x" / "q" )* $$
rule k = "q" s "!" / "q"
rule s = ([q] #cut)*
`, ClassPoly, 2, -1}, // c10
	{"decided", "passed positive lookahead of a memoized scanning call", `@start
rule main = ( &(id "=") "Q" id "=" / [a-z] )* $$
rule id = [a-z] ([a-z] #cut)*
`, ClassPoly, 2, -1}, // c13
	// Each level of the recursion of E fails at "c" and evaluates the lookahead of its second
	// alternative at its own position, which walks the repetition of M over the rest of the run of
	// "(": the memo answers M only at one position. On "(" k times and "b" the units are
	// k^2/2+5.5k+5 (TestContinuationLookaheadScale).
	{"decided", "continuation positive lookahead of a memoized scanning rule", `@start
rule main = E $$
rule E = "(" E "c" / &M "[" / "b"
rule M = "(" [(b]* X
rule X = "d"
rule Z = M
`, ClassUnknown, -1, -1}, // d1
	{"decided", "continuation negative lookahead of a memoized scanning rule", `@start
rule main = E $$
rule E = "(" E "c" / !M "[" / "b"
rule M = "(" [(b]* X
rule X = "d"
rule Z = M
rule W = "(" [(b] W / "("
`, ClassUnknown, -1, -1}, // e1
	{"decided", "memoized scanning alternative before the match of a decisive negative lookahead", `@start
rule main = E $$
rule E = "(" E "c" / !(M / "(") "x" / "b"
rule M = "(" [(b]* X
rule X = "d"
rule Z = M
rule W = "(" [(b] W / "("
`, ClassUnknown, -1, -1}, // e3
	// Units nested through another rule: on "([" n times, "(x" and n times "z", each level of E
	// fails at "!" and its lookahead evaluates M at its own position, where N scans to the end.
	{"decided", "continuation lookahead of a recursive memoized rule, nesting through another rule", `@start
rule main = E $$
rule E = "(" F W "!" / &M "#"
rule M = "(" N / "[" M
rule F = "[" E "]" / "x"
rule W = [a-z]*
rule N = [^!]*
`, ClassUnknown, -1, -1}, // n1
	{"decided", "continuation lookahead of a rule called twice, nesting through another rule", `@start
rule main = E M? $$
rule E = "(" F W "!" / &M "#"
rule M = "(" N
rule F = "[" E "]" / "x"
rule W = [a-z]*
rule N = [^!]*
`, ClassUnknown, -1, -1}, // n2
	{"decided", "continuation negative lookahead of a recursive memoized rule, nesting through another rule", `@start
rule main = E $$
rule E = "(" F W "!" / !M "#"
rule M = "(" N / "[" M
rule F = "[" E "]" / "x"
rule W = [a-z]*
rule N = [^!]*
`, ClassUnknown, -1, -1}, // n3
	// The control of d1: the lookahead calls a recursion without a scanning source, which the
	// continuation evaluates at a constant cost per level.
	{"decided", "continuation positive lookahead without a scan, control", `@start
rule main = E $$
rule E = "(" E "c" / &W "[" / "b"
rule M = "(" [(b]* X
rule X = "d"
rule Z = M
rule W = "(" [(b] W / "("
`, ClassLinear, -1, -1}, // e4
	// The negative lookahead of the unit decides only where the rest of the later alternative
	// passes [x] [x]. A repetition there stands for no iteration and, when it has iterations, for
	// one, after which the path of a repetition that can repeat ends undecided: [x]? passes, [x]*
	// and [x]+ do not. The control [x] does not pass either, so the class rests on the lookahead.
	{"decided", "negative lookahead passed through an optional repetition", `@start
rule main = E $$
rule E = !([x] [x]) [x]? "(" E [a-z]* "!" / [x]? [x] [x] "(" E ")" / "n"
`, ClassLinear, -1, -1},
	{"decided", "negative lookahead not passed through a repetition that can repeat", `@start
rule main = E $$
rule E = !([x] [x]) [x]? "(" E [a-z]* "!" / [x]* [x] [x] "(" E ")" / "n"
`, ClassUnknown, -1, -1},
	{"decided", "negative lookahead not passed through a repetition of at least one", `@start
rule main = E $$
rule E = !([x] [x]) [x]? "(" E [a-z]* "!" / [x]+ [x] "(" E ")" / "n"
`, ClassUnknown, -1, -1},
	{"decided", "negative lookahead not passed, control", `@start
rule main = E $$
rule E = !([x] [x]) [x]? "(" E [a-z]* "!" / [x] "(" E ")" / "n"
`, ClassUnknown, -1, -1},
	{"decided", "deciding negative lookahead without a scan", `@start
rule main = ( !(a "!" / a) a ";" / a )* $$
rule a = "a"
`, ClassLinear, 0, -1}, // m3
	{"decided", "passed positive lookahead, continuation repeats the call", `@start
rule main = ( &(id "=") id "=" / id ":" )* $$
rule id = [a-z] ([a-z] #cut)*
`, ClassLinear, 0, -1}, // c12
	{"decided", "restart through another alternative", `@start
rule main = ( !(a ([a-z] #cut)* "!" / a) a ";" / a / "q" a )* $$
rule a = "a"
`, ClassPoly, 2, -1}, // k9
	{"decided", "restart through a choice", `@start
rule main = ( (k / a) ";" / a )* $$
rule k = a s "!"
rule s = ([a-z] #cut)*
rule a = "a"
`, ClassPoly, 2, -1}, // c8
	{"decided", "undecided restart", `@start
rule main = ( &(id "=") id "=" / [a-z] )* $$
rule id = [a-z] ([a-z] #cut)*
`, ClassPoly, 2, -1}, // c11
	{"decided", "pair of constant lookaheads", `@start
rule main = ( "x" &"a" [a-z] ([a-z] #cut)* "!" / "x" &"b" [a-z] )* $$
rule a = "a"
`, ClassLinear, 0, -1}, // p1
	{"decided", "pair of lookaheads with a class", `@start
rule main = ( "x" &"a" [a-z] ([a-z] #cut)* "!" / "x" &[ab] [a-z] )* $$
rule a = "a"
`, ClassPoly, 2, -1}, // p2
	{"decided", "continuation lookahead that scans, deciding against a unit lookahead", `@start
rule main = ( &"a" [a-z] ";" / &k [a-z] )* $$
rule k = "b" s "!" / "b"
rule s = ([b] #cut)*
`, ClassPoly, 2, -1}, // f2a
	{"decided", "unit lookahead against a continuation negative lookahead", `@start
rule main = ( &"a" [a-z] ";" / !k "b" )* $$
rule k = "b" s "!"
rule s = ([b] #cut)*
`, ClassPoly, 2, -1}, // f2b
	{"decided", "case-insensitive literal against a case-sensitive one", `@start
rule main = ( "ab"i s "!" / "AC" )* $$
rule s = ([a-zA-Z] #cut)*
`, ClassPoly, 2, -1}, // f3a
	{"decided", "case-insensitive literals that differ", `@start
rule main = ( "ab"i s "!" / "AX"i )* $$
rule s = ([a-zA-Z] #cut)*
`, ClassLinear, 0, -1}, // f3b
	{"decided", "alike bounded repetitions", `@start
rule main = ( "x" [a-z] #repeat(,3) "1" (!";" .)* "!" / "x" [a-z] #repeat(,3) "2" (!";" .)* ";" )* $$
`, ClassLinear, 0, -1}, // r1
	{"decided", "alike bounded repetitions with a predicate", `@start
rule main = ( "x" ([a-z] {1 == 1}) #repeat(,3) "1" (!";" .)* "!" / "x" ([a-z] {1 == 1}) #repeat(,3) "2" (!";" .)* ";" )* $$
`, ClassPoly, 2, -1}, // r2
	// The first alternative of E never succeeds, since [a-z]* consumes the c, yet the normal view
	// keeps it: its path is still its symbols. Each step of the growth of E scans W again before
	// the alternative fails at &"b": on a (ab)^k y x^k the minimum compute is 321795,
	// 1268545 and 5037045 for k = 250, 500 and 1000.
	{"decided", "unit that never succeeds without a dead symbol", `@start
rule s = E $$
rule E = "a" W &"b" [a-z]* "c" / E "x" / "a" W "y"
rule W = ("a" #cut "b")*
`, ClassPoly, 2, -1}, // g1
	// An operator part reads the value of an earlier application through $lhs, as a call on a
	// recursion would be read: joining it twice doubles the value at each operator. On "a" and k
	// times "+a" the minimum compute is 634, 8370 and 131306 for k = 8, 12 and 16.
	{"operators", "operand value joined twice", `@start
rule main = e:expr $$ => $e
rule expr string = #operators { operand a:"a" => text($a); level additive { infix left "+" => $lhs + $lhs } }
`, ClassExp, -1, -1},
	// The same value bound to a variable: the output is 259, 4099 and 65539 bytes for k = 8, 12
	// and 16.
	{"operators", "operand value joined twice into a variable", `var x string
@start
rule main = e:expr {x := $e} $$ => x
rule expr string = #operators { operand a:"a" => text($a); level additive { infix left "+" => $lhs + $lhs } }
`, ClassExp, -1, -1},
	// Joining both operands copies the left operand, which grows by one operand at each
	// operator: the minimum compute is 1987, 6462, 22912 and 85812 for 50, 100, 200 and 400
	// operators.
	{"operators", "operand values joined once", `@start
rule main = e:expr $$ => $e
rule expr string = #operators { operand a:"a" => text($a); level additive { infix left "+" => $lhs + $rhs } }
`, ClassPoly, 2, -1},
	// The same doubling of a list: on "a" and k times "+a" the minimum compute is 2216, 33016 and
	// 524616 for k = 8, 12 and 16.
	{"operators", "operand list joined twice", `@start
rule main = e:expr $$ => len($e)
rule expr []string = #operators { operand a:"a" => list(text($a)); level additive { infix left "+" => concat($lhs, $lhs) } }
`, ClassExp, -1, -1},
	// Joining both operand lists copies the left one at each operator: the minimum compute is
	// 6266, 22516, 85016 and 330016 for 50, 100, 200 and 400 operators.
	{"operators", "operand lists joined once", `@start
rule main = e:expr $$ => len($e)
rule expr []string = #operators { operand a:"a" => list(text($a)); level additive { infix left "+" => concat($lhs, $rhs) } }
`, ClassPoly, 2, -1},
	// The whole-rule action reads the folded value through $value, which holds the value of the
	// call of the parenthesized operand: joining it twice doubles the value at each level of
	// parentheses. On k parentheses around "a" the minimum compute is 141, 1165 and 16589 for
	// k = 4, 8 and 12.
	{"operators", "folded value joined twice", `@start
rule main = v:e $$ => $v
rule e string = #operators { operand a:"a" => text($a); operand "(" x:e ")" => $x; level additive { infix left "+" => "p" } } => $value + $value
`, ClassExp, -1, -1},
	// Joining it once copies it at each level: the minimum compute is 2141, 6766, 23516 and
	// 87016 for k = 50, 100, 200 and 400.
	{"operators", "folded value joined once", `@start
rule main = v:e $$ => $v
rule e string = #operators { operand a:"a" => text($a); operand "(" x:e ")" => $x; level additive { infix left "+" => "p" } } => $value + "x"
`, ClassPoly, 2, -1},
	// Passing it on copies nothing.
	{"operators", "folded value passed on", `@start
rule main = v:e $$ => $v
rule e string = #operators { operand a:"a" => text($a); operand "(" x:e ")" => $x; level additive { infix left "+" => "p" } } => $value
`, ClassLinear, -1, -1},
	// $lhs in the action of a part holds an earlier application in the same call, not a call on
	// a recursion, so the whole-rule action copies the folded value once per call: the minimum
	// compute is 1215, 2415 and 4815 for 100, 200 and 400 operators.
	{"operators", "folded value of earlier applications joined once", `@start
rule main = v:e $$ => $v
rule e string = #operators { operand a:"a" => text($a); level additive { infix left "+" => $lhs } } => $value + "x"
`, ClassLinear, -1, -1},
	// A parenthesized operand that drops the value of its call holds no call on a recursion:
	// the minimum compute is 1817, 3617 and 7217 for k = 100, 200 and 400.
	{"operators", "folded value without the call joined twice", `@start
rule main = v:e $$ => $v
rule e string = #operators { operand a:"a" => text($a); operand "(" x:e ")" => "b"; level additive { infix left "+" => $lhs } } => $value + $value
`, ClassLinear, -1, -1},
	// An operand that can match nothing lets the operator parts after an operand consume the first
	// character of the expression: `E ";"` fails after its postfix operators scanned the rest of
	// the input, and X starts again inside it. On n times "b" the minimum compute is 5353, 20703
	// and 81403 for n = 100, 200 and 400.
	{"operators", "postfix after an empty operand", `@start
rule main = (E ";" / X)* $$
rule X = [ab]
rule E = #operators { operand ""; level { postfix [ab] } }
`, ClassPoly, 2, -1},
	// The same with an infix operator part: 10303, 40603 and 161203.
	{"operators", "infix after an empty operand", `@start
rule main = (E ";" / X)* $$
rule X = [ab]
rule E = #operators { operand ""; level { infix left [ab] } }
`, ClassPoly, 2, -1},
	// And with an operand that can match nothing but does not here: 5353, 20703 and 81403.
	{"operators", "postfix after an optional operand", `@start
rule main = (E ";" / X)* $$
rule X = [ab]
rule E = #operators { operand "("?; level { postfix [ab] } }
`, ClassPoly, 2, -1},
	// Random search cases (the Operators Rule grammars that were classified Linear and grow as n^2).
	// Measured compute on the input "b" repeated n times and then "b": 3464, 50696 and 792584 for
	// n = 64, 256 and 1024.
	{"operators", "random search: infix after an optional operand, cut", `@start
rule main = (X E ";" / X)* $$
rule D = [ab]
rule X = [ab]
rule E = #operators {
    operand "-"?
    level {
        infix left [ab] ("-" / "a") #cut
        postfix [ab] ("b" / "-")
    }
}
`, ClassPoly, 2, -1},
	// Measured compute on "a" repeated n times and then "!" for n = 64, 256 and 1024: 4293, 66309
	// and 1049601.
	{"operators", "random search: infix after a repeated operand, two levels", `@start
rule main = (X E ";" / X)* $$
rule D = "+"
rule X = [ab]
rule E = #operators {
    operand ")"
    operand ")"*
    level {
        infix none ")"
    }
    level {
        infix left [ab]
    }
}
`, ClassPoly, 2, -1},
	// Measured compute on "a" repeated n times with no tail, for n = 64, 256 and 1024: 1219,
	// 17155 and 265219.
	{"operators", "random search: right-associative infix after a repeated dash operand", `@start
rule main = (D E ";" / D)* $$
rule D = [ab] ("-" / "a")
rule X = "+" "("*
rule E = #operators {
    operand "-"*
    operand "("? ("+" / "(") "+"
    level {
        infix right [ab]
        infix right "-"
    }
}
`, ClassPoly, 2, -1},
	// Measured compute on "aa" repeated n times and then "?" for n = 64, 256 and 1024: 1220, 17156
	// and 265220.
	{"operators", "random search: postfix after a repeated operand, nested", `@start
rule main = (D E ";" / D)* $$
rule D = [ab] [ab]
rule X = "b"*
rule E = #operators {
    operand "("*
    level {
        postfix [ab]
    }
}
`, ClassPoly, 2, -1},
	// Operators Rule grammars from the random search that the classifier answered Unknown, because
	// it checked every unit of an Operators Rule. Each has an operand that always succeeds and no
	// part that can fail after a cut, so the right operand of a part cannot fail and a unit cannot
	// fail after a source: it can only be refused by its binding level, before its right operand
	// is parsed (operatorFailure). On the probe families (a unit of one or two characters
	// repeated n times, then a tail, for n = 64, 256 and 1024) their units grow linearly, about 4.0
	// per 4x input.
	{"operators", "random search: right-associative infix of optional parts, then left infix", `@start
rule main = (E "!" / E "?" / ";")* $$
rule D = "-"?
rule X = "-"?
rule E = #operators {
    operand "-"?
    level {
        infix right ")"? ")"?
    }
    level {
        infix left [ab] "b"
    }
}
`, ClassLinear, -1, -1},
	{"operators", "random search: left infix before a right infix with a cut and optional parts", `@start
rule main = (X E ";" / X)* $$
rule D = "a" "-"
rule X = ")"
rule E = #operators {
    operand "b" "-"?
    operand "a"*
    level {
        infix left "("
        infix right "+"? #cut
    }
}
`, ClassLinear, -1, -1},
	{"operators", "random search: none infix with optional parts and a cut, two levels", `@start
rule main = E $$
rule D = "b"
rule X = "b"
rule E = #operators {
    operand ")"
    operand "a"*
    level {
        infix none ")"? "-"* #cut
    }
    level {
        infix none "(" "b"
    }
}
`, ClassLinear, -1, -1},
	{"operators", "random search: none infix with a repeated operator after an optional operand", `@start
rule main = E $$
rule D = "a"?
rule X = "(" "b"
rule E = #operators {
    operand "("*
    level {
        infix none "-"* "("?
        infix left ("a" / ")")
    }
}
`, ClassLinear, -1, -1},
	{"operators", "random search: right infix, then left infix with a cut and an optional operand", `@start
rule main = (E / ";")* $$
rule D = "+"? [ab]
rule X = ")"
rule E = #operators {
    operand "+"
    operand "-"?
    level {
        infix right "("
        infix left ")" "-"? #cut
    }
}
`, ClassLinear, -1, -1},
	{"operators", "random search: right infix, then none infix and postfix after repeated operands", `@start
rule main = (E / ";")* $$
rule D = ("b" / "+")
rule X = ("a" / "a") "-"
rule E = #operators {
    operand "+"
    operand "+"
    operand "-"*
    level {
        infix right "("
    }
    level {
        infix none [ab]
        postfix [ab]
    }
}
`, ClassLinear, -1, -1},
	{"operators", "random search: right infix, then postfix with a cut after an optional operand", `@start
rule main = (E / ";")* $$
rule D = (")" / "-") "("
rule X = ("a" / "-") "b"
rule E = #operators {
    operand [ab] [ab] "-"
    operand ")"*
    level {
        infix right "-"
        postfix [ab] #cut
    }
}
`, ClassLinear, -1, -1},
	{"operators", "random search: right infix, then postfix with an optional part", `@start
rule main = (E / ";")* $$
rule D = "+"
rule X = "+"
rule E = #operators {
    operand "("*
    level {
        infix right "-"
        postfix ")"? "+"
    }
}
`, ClassLinear, -1, -1},
	// Operator parts that do not overlap what follows the empty operand keep the grammar Linear.
	{"operators", "postfix after an empty operand, disjoint from the continuation", `@start
rule main = (E ";" / X)* $$
rule X = [ab]
rule E = #operators { operand ""; level { postfix [cd] } }
`, ClassLinear, -1, -1},
	{"operators", "infix after an empty operand, disjoint from the continuation", `@start
rule main = (E ";" / X)* $$
rule X = [ab]
rule E = #operators { operand ""; level { infix left [cd] } }
`, ClassLinear, -1, -1},
	// A lambda over a list that is not bounded copies, for each element, a value from outside it
	// that is not bounded: here the parameter of the lambda around it. On n "a"s the parse costs
	// about n^2 units (1003004 for n = 1000, 4006004 for n = 2000 on the closure backend and the
	// bytecode VM), as the control that copies the capture itself does.
	{"copies", "list parameter of an outer lambda copied in an inner lambda", `@start
rule main = x:"a"+ => len(map(list($x), (e) => len(map(e, (f) => concat(e)))))
`, ClassUnknown, -1, -1},
	{"copies", "string parameter of an outer lambda joined in an inner lambda", `@start
rule main = x:"a"+ => len(map(list(text($x)), (e) => len(map($x, (f) => e + "!"))))
`, ClassUnknown, -1, -1},
	{"copies", "element of an own list copied in a lambda over its member", `@start
rule main = xs:(x:"a"+ ";")* => len(map($xs, (e) => len(map(e.$x, (f) => concat(e.$x)))))
`, ClassUnknown, -1, -1},
	{"copies", "capture copied in a lambda over itself, control", `@start
rule main = x:"a"+ => len(map($x, (f) => concat($x)))
`, ClassUnknown, -1, -1},
	// A lambda over a bounded list between the two lambdas does not hide the copy; one that
	// copies the member once for each element of its own lambda, or once for each element of a
	// bounded list, copies each element a constant number of times.
	{"copies", "member of an outer parameter copied across a lambda over a bounded list", `@start
rule main = xs:(x:"a"+ ";")* => len(map($xs, (e) => len(map(list(1, 2), (g) => len(map(e.$x, (f) => concat(e.$x)))))))
`, ClassUnknown, -1, -1},
	{"copies", "member of the own parameter copied, control", `@start
rule main = xs:(x:"a"+ ";")* => len(map($xs, (e) => concat(e.$x)))
`, ClassLinear, 0, -1},
	{"copies", "member of an outer parameter copied in a lambda over a bounded list, control", `@start
rule main = xs:(x:"a"+ ";")* => len(map($xs, (e) => len(map(list(1, 2), (g) => concat(e.$x)))))
`, ClassLinear, 0, -1},
	// The elements of a list of constants are bounded wherever they are copied.
	{"copies", "element of a bounded list of constants joined in an inner lambda, control", `@start
rule main = x:"a"+ => len(map(list("p", "q"), (e) => len(map($x, (f) => e + "!"))))
`, ClassLinear, 0, -1},
	// An element of a bounded list of captures that are not bounded, copied once for each element
	// of a lambda over the input inside: 1006005 units for 1000 "x"s and 1000 "y"s.
	{"copies", "element of a bounded list copied in an inner lambda over the input", `@start
rule main = a:"x"* ";" b:(y:"y"+ ",") #repeat(,2) => len(map($b, (z) => len(map($a, (e) => text(e) + text(z)))))
`, ClassUnknown, -1, -1},
	// The same copy inside a fold over the bounded list, here over the elements of the
	// accumulator: 1008004 units for 1000 "x"s and 1000 "y"s. Its precise class is Polynomial of
	// degree 2, but a copy from outside a lambda over a list that is not bounded has no degree, as
	// for a capture, so it is Unknown with the witnessed degree of the copies of the elements.
	{"copies", "element of a bounded fold's list joined to each element of its accumulator", `@start
rule main = a:"x"* ";" b:(y:"y"+ ",") #repeat(,2) => len(foldl(map($a, (q) => text(q)), $b, (acc, z) => map(acc, (e) => e + text(z))))
`, ClassUnknown, 2, -1},
	// A #cut in the element of a repetition commits the repetition: an iteration that fails after
	// it fails the whole repetition, after the earlier iterations scanned. On (ab)^n a, the minimal
	// units of the first grammar are 40803, 161603 and 643203 for n = 200, 400 and 800, on the
	// closure backend and the bytecode VM alike; the others grow alike (z5 on a(ba)^n b).
	{"cuts", "cut that commits a repetition", `@start
rule main = (("a" #cut "b")+ / [ab])* $$
`, ClassPoly, 2, -1},
	{"cuts", "cut that commits a repetition without a minimum", `@start
rule main = (([ab] #cut "b")* / [ab])* $$
`, ClassPoly, 2, -1},
	{"cuts", "cut that commits a repetition in a called rule", `@start
rule main = (R / [ab])* $$
rule R = ("a" #cut "b")+
`, ClassPoly, 2, -1},
	{"cuts", "cut that commits a repetition after a literal", `@start
rule main = (R / [ab])* $$
rule R = "a" (("b" #cut "a")+ / "c")
`, ClassPoly, 2, -1},
	// Controls: a cut after a scan in the element, and a loose cut in an option after a scan, were
	// flagged before; a repetition without a cut, and one whose cut is in an option of its element,
	// which commits only that option, stay Linear.
	{"cuts", "cut after a scan in the element of a repetition, control", `@start
rule main = (("a" "b"* #cut "c")+ / [ab])* $$
`, ClassPoly, 3, -1},
	// Its cost grows as n^2 (minimal units 20301, 80601 and 321201 on (ab)^n for n = 100, 200 and
	// 400), but the classifier answers n^3 since the option that the cut commits counts as able
	// to fail after its scan (cutOptionOn). Without that rule the unit of the option alone flags
	// it, with degree 2. The rule adds a second event, not a second count of the first: the
	// choice as a whole can fail after the option's scan when its later alternative [ab] fails
	// there too, and the outer repetition then ends and what follows it restarts inside that
	// scan. Here what follows is $$, which examines nothing more, so that event costs nothing in
	// fact; the extra degree is the classifier's loss, since it cannot see locally what follows
	// the failure (that takes the decided and dead paths of condition 2). The degree 3 pinned here
	// is that known loss; TestCutOptionDegree pins the degree 2 without the rule.
	{"cuts", "loose cut in an option after a scan, control", `@start
rule main = (([a-z]* #cut "!")? / [ab])* $$
`, ClassPoly, 3, -1},
	// An optional expression that a cut commits fails as such a repetition does; these grammars
	// are flagged with or without the rule of failsAfterSource for options (cutOptionOn).
	{"cuts", "cut that commits an option after a literal, control", `@start
rule main = (("x" ([abx]* #cut "c")?) / [abx])* $$
`, ClassPoly, -1, -1},
	{"cuts", "cut that commits an option in a called rule, control", `@start
rule main = ("x" R / [abx])* $$
rule R = ([abx]* #cut "c")?
`, ClassPoly, -1, -1},
	{"cuts", "repetition without a cut, control", `@start
rule main = (("a" "b")+ / [ab])* $$
`, ClassLinear, -1, -1},
	{"cuts", "cut in an option of the element, control", `@start
rule main = ((("a" #cut "b")? "c")+ / [abc])* $$
`, ClassLinear, -1, -1},
	// A fold runs its steps once for each evaluation of the lambdas around it, and each step costs
	// at least a constant, whatever its accumulator: a fold over the input inside a lambda over
	// another list that is not bounded takes about n^2 steps. A fold does not copy its list, so
	// the copies of outside values do not report it.
	{"folds", "fold over a capture inside a map", `@start
rule main = l:"b"* ";" x:"a"* => len(map($l, (q) => foldl(0, $x, (a, e) => a + 1)))
`, ClassPoly, 2, -1},
	{"folds", "fold over a capture inside a fold", `@start
rule main = l:"b"* ";" x:"a"* => foldl(0, $l, (s, q) => s + foldl(0, $x, (a, e) => a + 1))
`, ClassPoly, 2, -1},
	// A fold over a fold accumulator takes its steps from the shape of the accumulator, which
	// keeps n elements here: n steps of the outer fold copy it and fold it n times each.
	{"folds", "fold over a fold accumulator inside a map in a fold", `@start
rule main = x:"a"* ";" l:"b"* => foldl(map($x, (z) => 0), $l, (acc, q) => map(acc, (f) => foldl(0, acc, (a, g) => a + 1)))
`, ClassPoly, 3, -1},
	{"folds", "fold over an element of a reshaped capture inside a map", `@start
rule main = l:"b"* ";" x:("a"* "a"*) => len(map($l, (q) => foldl(0, $x[0], (a, e) => a + 1)))
`, ClassPoly, 2, -1},
	{"folds", "fold over an element of a reshaped capture inside a fold", `@start
rule main = l:"b"* ";" x:("a"* "a"*) => foldl(0, $l, (s, q) => s + foldl(0, $x[0], (a, e) => a + 1))
`, ClassPoly, 2, -1},
	// Controls: a fold over a bounded list runs a constant number of steps in each evaluation of
	// the lambda around it, and a fold over the own elements of the list of that lambda takes as
	// many steps in all as the elements have parts.
	{"folds", "fold over a bounded list inside a map, control", `@start
rule main = l:"b"* => len(map($l, (q) => foldl(0, list(1, 2), (a, e) => a + 1)))
`, ClassLinear, 0, -1},
	{"folds", "fold over the own element of a map, control", `@start
rule main = xs:(x:"a"+ ";")* => len(map($xs, (e) => foldl(0, e.$x, (a, f) => a + 1)))
`, ClassLinear, 0, -1},
	{"folds", "fold over a capture at the top, control", `@start
rule main = x:"a"* => foldl(0, $x, (a, e) => a + 1)
`, ClassLinear, 0, -1},
	// An index takes a member of the node that a match builds: $x[0] of x:(R #cut) is the whole
	// value of R, here n lists of n characters each, and the maps take about n^2 steps (20603,
	// 81203 and 322403 units for 100, 200 and 400 of each character on the reference parser).
	{"indexes", "map over a member of a node taken by an index", `@start
rule main = x:(R #cut) => len(map($x[0], (e) => len(map(e, (f) => 1))))
rule R = l:"b"* ";" y:"a"* => map($l, (q) => $y)
`, ClassPoly, 2, -1},
	// The view drops the cuts that end the alternatives, so that x is the value of R or R2 there
	// and a one-member node in the grammar as written: an index takes an element of the value of R
	// in the view and the whole value in the grammar, with the same units as above.
	{"indexes", "map over a member of a node that the view reshapes", `@start
rule main = x:(R #cut / R2 #cut) => len(map($x[0], (e) => len(map(e, (f) => 1))))
rule R = l:"b"* ";" y:"a"* => map($l, (q) => $y)
rule R2 = l:"c"* ";" y:"a"* => map($l, (q) => $y)
`, ClassPoly, 2, -1},
	{"indexes", "map over the value of a rule, control", `@start
rule main = x:R => len(map($x, (e) => len(map(e, (f) => 1))))
rule R = l:"b"* ";" y:"a"* => map($l, (q) => $y)
`, ClassPoly, 2, -1},
	// The same control with the sequence of R written in groups, which the view does not reshape.
	{"indexes", "map over the value of a rule written in groups, control", `@start
rule main = x:R => len(map($x, (e) => len(map(e, (f) => 1))))
rule R = (l:"b"*) (";") y:"a"* => map($l, (q) => $y)
`, ClassPoly, 2, -1},
	// A rule without an action whose body is a capture, and a repetition element that is a
	// capture, wrap the value in a tuple of one element: an index takes the whole value of R, a
	// list of n lists of n elements, and not one of its elements.
	{"indexes", "map over a member of a rule value wrapped in a tuple", `@start
rule main = y:S => len(map($y[0], (e) => len(map(e, (f) => 1))))
rule S = x:R
rule R = l:"b"* ";" y:"a"* => map($l, (q) => $y)
`, ClassPoly, 2, -1},
	{"indexes", "map over a member of an iteration wrapped in a tuple", `@start
rule main = xs:(x:R)* => len(map($xs[0][0], (e) => len(map(e, (f) => 1))))
rule R = l:"b"* ";" y:"a"* => map($l, (q) => $y)
`, ClassPoly, 2, -1},
	// A choice with captures gives the tuple of a sequence as it is, so an index takes an element of
	// that tuple, here the value of R, and a second index the list of B, which has about n^2
	// elements, taken n^2 times. Taking the tuple for one that wraps the value loses a level, and
	// with it a degree: the value of R has one element, and building the list of B costs n^3.
	{"indexes", "fold over a member of the tuple of an alternative", `@start
rule main = y:S "/" k:"c"* "/" j:"d"* => foldl(0, $k, (s, p) => s + foldl(0, $j, (u, q) => u + foldl(0, $y[1][0], (a, e) => a + 1)))
rule S = "(" x:R / "[" x:R
rule R = b:B => list($b)
rule B = l:"b"* ";" m:"a"* => foldl(list(), map($l, (q) => $m), (a, e) => concat(a, e))
`, ClassPoly, 4, -1},
	{"indexes", "fold over a member of the tuple of an alternative of an iteration", `@start
rule main = ys:("(" x:R / "[" x:R)* "/" k:"c"* "/" j:"d"* => foldl(0, $k, (s, p) => s + foldl(0, $j, (u, q) => u + foldl(0, $ys[0][1][0], (a, e) => a + 1)))
rule R = b:B => list($b)
rule B = l:"b"* ";" m:"a"* => foldl(list(), map($l, (q) => $m), (a, e) => concat(a, e))
`, ClassPoly, 4, -1},
	{"indexes", "fold over a member of the tuple of an alternative of an operand", `@start
rule main = y:S "/" k:"c"* "/" j:"d"* => foldl(0, $k, (s, p) => s + foldl(0, $j, (u, q) => u + foldl(0, $y[1][0], (a, e) => a + 1)))
rule S = #operators {
    operand "(" x:R / "[" x:R
}
rule R = b:B => list($b)
rule B = l:"b"* ";" m:"a"* => foldl(list(), map($l, (q) => $m), (a, e) => concat(a, e))
`, ClassPoly, 4, -1},
	// An index into a value that the view does not reshape takes an element of it, whose parts
	// are own and add up to at most the input.
	{"indexes", "map over an element of the value of a rule, control", `@start
rule main = x:R => len(map($x[0], (e) => len(map(e.$as, (f) => 1))))
rule R = l:"b"* ";" ys:(as:"a"+ ",")* => map($l, (q) => $ys)
`, ClassLinear, 0, -1},
	// The same control with the sequence of R written in groups, which the view does not reshape.
	{"indexes", "map over an element of the value of a rule written in groups, control", `@start
rule main = x:R => len(map($x[0], (e) => len(map(e.$as, (f) => 1))))
rule R = (l:"b"*) (";") ys:(as:"a"+ ",")* => map($l, (q) => $ys)
`, ClassLinear, 0, -1},
	// An index into a value that the view reshapes, as above, whose whole value is still linear:
	// in the grammar as written $x[0] is the list ys, whose elements add up to at most the input.
	{"indexes", "map over a member of a node that the view reshapes, control", `@start
rule main = x:(R #cut / R2 #cut) => len(map($x[0], (e) => len(map(e.$as, (f) => 1))))
rule R = "b" ys:(as:"a"+ ",")* => $ys
rule R2 = "c" ys:(as:"a"+ ",")* => $ys
`, ClassLinear, 0, -1},
}

// TestClassifierSoundness checks the class of each grammar in classifierSoundnessCases.
func TestClassifierSoundness(t *testing.T) {
	t.Parallel()
	for _, tc := range classifierSoundnessCases {
		t.Run(tc.group+"/"+tc.name, func(t *testing.T) {
			t.Parallel()
			c := classifySource(t, tc.src)
			if c.Class != tc.class {
				t.Fatalf("class %v, want %v\ncauses %v\nreasons %v", c.Class, tc.class, c.Causes, c.Reasons)
			}
			if tc.degree >= 0 && classDegree(c) != tc.degree {
				t.Errorf("degree %d, want %d\ncauses %v\nreasons %v", classDegree(c), tc.degree, c.Causes, c.Reasons)
			}
			if tc.growing >= 0 && len(c.Growing) != tc.growing {
				t.Errorf("growing %v, want %d", c.Growing, tc.growing)
			}
		})
	}
}

// TestContinuationLookaheadTags pins where the strict comparison refuses to decide the unit of the
// "decided" cases whose continuation evaluates a lookahead of a memoized rule with a scanning
// source (d1, e1, e3, n1-n3): at the lookahead of the continuation, which contains a scanning
// source though the memo answers M, and, for e3, at the alternative of the lookahead before the
// one that the unit's match implies. The control e4 parts.
func TestContinuationLookaheadTags(t *testing.T) {
	const cx = "rule E = \"(\" E \"c\" / q / \"b\"\nrule M = \"(\" [(b]* X\nrule X = \"d\"\nrule Z = M\n"
	const nest = "rule E = \"(\" F W \"!\" / q\nrule F = \"[\" E \"]\" / \"x\"\nrule W = [a-z]*\nrule N = [^!]*\n"
	for _, c := range []struct {
		name, p, q, rules string
		decided           bool
		tag               string
	}{
		{"d1", `"(" E "c"`, `&M "["`, cx, false, "qand-notcheap"},
		{"e1", `"(" E "c"`, `!M "["`, cx, false, "qnot-notcheap"},
		{"e3", `"(" E "c"`, `!(M / "(") "x"`, cx, false, "qnot-notcheap"},
		{"e4", `"(" E "c"`, `&W "["`, cx + "rule W = \"(\" [(b] W / \"(\"\n", true, ""},
		{"n1", `"(" F W "!"`, `&M "#"`, nest + "rule M = \"(\" N / \"[\" M\n", false, "qand-notcheap"},
		{"n2", `"(" F W "!"`, `&M "#"`, nest + "rule M = \"(\" N\nrule Y = M\n", false, "qand-notcheap"},
		{"n3", `"(" F W "!"`, `!M "#"`, nest + "rule M = \"(\" N / \"[\" M\n", false, "qnot-notcheap"},
	} {
		t.Run(c.name, func(t *testing.T) {
			got, tag := comparePaths(t, "rule p = "+c.p+"\nrule q = "+c.q+"\n"+c.rules, true, 3)
			if got != c.decided || tag != c.tag {
				t.Errorf("decided %v at %q, want %v at %q", got, tag, c.decided, c.tag)
			}
		})
	}
}

// classifierSoundnessMutants are the mutation controls of classifierSoundnessCases: each turns off
// one rule of the classifier through its test hook and gives the class that a case then receives,
// which differs from its class with the rule. The cases are named as in classifierSoundnessCases.
var classifierSoundnessMutants = []struct {
	hook  string
	names []string
	class ComplexityClass
}{
	// The check of a growing unit skips the later alternatives that examine the input before
	// their left call.
	{"laterLeftCalls", []string{
		"growing/later left call after a positive lookahead",
		"growing/later left call after a negative lookahead",
		"growing/later left call after a lookahead in a member rule",
	}, ClassLinear},
	// A path that entered the body of a leader goes on after the call when the first step ends.
	{"grownEnd", []string{
		"growing/word that the steps of an entered growth match",
		"growing/literals that the steps of an entered growth match",
		"growing/word that the steps of an entered growth match after a shared call",
		"growing/word that the steps of an entered growth match through a member",
		"growing/literal and lookahead that the steps of an entered growth pass",
		"growing/word that the steps of a growth around the entered one match",
	}, ClassLinear},
	// A read of a variable that holds only the variable's own value hides the call value that the
	// binding binds.
	{"varReads", []string{
		"variables/copy of a read of a call value, doubling",
		"variables/x + \"b\" over a call value",
		"variables/copy in a rule called after the binding",
		"variables/x + \"b\" in a rule called after the binding",
	}, ClassLinearEnv},
	// A positive lookahead that hides its bindings from the calls after it.
	{"lookaheadBinds", []string{
		"variables/doubling in a positive lookahead",
		"variables/extension in a positive lookahead",
	}, ClassLinearEnv},
	// A growing unit that stops at a predicate or at a call that examines no input is checked as
	// an alternative that is not growing, which rejects these linear grammars.
	{"leadingPass", []string{
		"growing/predicate before the left call (off-cycle empty call)",
		"growing/predicate before the left call",
	}, ClassUnknown},
	// A growth that starts at a left call of a leader from another rule is no scanning source, so
	// the unit that throws it away is not checked.
	{"leaderSource", []string{
		"thrown/growth thrown away in the step of another leader",
		"thrown/growth thrown away by a rule that is not a leader",
		"thrown/growth of a leader that the other leader reads",
	}, ClassLinear},
	// A negative lookahead of the unit that reaches a scanning source, directly or in a call, is
	// taken as cheap, so the unit that it decides is accepted as committing.
	{"pnotSource", []string{
		"decided/deciding negative lookahead with a scan",
		"decided/deciding negative lookahead of a rule with a scan",
		"decided/deciding negative lookahead of a rule that calls a memoized scan",
	}, ClassLinear},
	// A positive lookahead that the unit only passes and that reaches a scanning source, directly,
	// in a call, or in a negative lookahead at its start, is taken as cheap.
	{"pandSource", []string{
		"decided/passed positive lookahead starting with a scanning negative lookahead",
		"decided/passed positive lookahead of a rule with a scan",
		"decided/passed positive lookahead of a memoized scanning call",
	}, ClassLinear},
	// $lhs and $rhs of an operator part, and $value of the whole-rule action, counted as values of
	// unknown size only.
	{"operandValues", []string{
		"operators/operand value joined twice",
		"operators/operand values joined once",
		"operators/folded value joined twice",
		"operators/folded value joined once",
		"operators/operand list joined twice",
		"operators/operand lists joined once",
	}, ClassLinear},
	{"operandValues", []string{"operators/operand value joined twice into a variable"}, ClassLinearEnv},
	// The requirements that a lookahead only the continuation evaluates contains no scanning source
	// are controlled in TestStrictLookaheadMutants: a class does not show them, as the scan is a
	// lookahead-scan cause.
	// Either rule alone rejects the dropped result behind a predicate: without both, condition 5
	// misses the alternative that drops the result and no source is around the call of R.
	{"leadingPass+leaderSource", []string{"growing/dropped result behind a predicate"}, ClassLinear},
	// A repetition that a cut in its element commits, counted as one that only ends.
	{"cutRepeat", []string{
		"cuts/cut that commits a repetition",
		"cuts/cut that commits a repetition without a minimum",
		"cuts/cut that commits a repetition in a called rule",
		"cuts/cut that commits a repetition after a literal",
	}, ClassLinear},
	// An element of a node taken as an element of its members.
	{"tupleElem", []string{"indexes/map over a member of a node taken by an index"}, ClassLinear},
	// The value of a scope that the language wraps in a tuple of one element taken as the value it
	// wraps.
	{"wrappedTuple", []string{
		"indexes/map over a member of a rule value wrapped in a tuple",
		"indexes/map over a member of an iteration wrapped in a tuple",
	}, ClassLinear},
	// An element taken by an index from a value that the view reshapes, taken as an element of the
	// value of the view.
	{"reshapedIndex", []string{"indexes/map over a member of a node that the view reshapes"}, ClassLinear},
	// A fold whose steps cost less than degree 3 counted without the lambdas around it.
	{"foldRuns", []string{
		"folds/fold over a capture inside a map",
		"folds/fold over a capture inside a fold",
		"folds/fold over an element of a reshaped capture inside a map",
		"folds/fold over an element of a reshaped capture inside a fold",
	}, ClassLinear},
}

// setSoundnessHooks sets the test hooks that classifierSoundnessMutants name; the hooks are
// package variables, so the test that sets them does not run in parallel.
func setSoundnessHooks(hook string, on bool) {
	switch hook {
	case "varReads":
		varReadsOn = on
	case "lookaheadBinds":
		lookaheadBindsOn = on
	case "leadingPass":
		leadingPassOn = on
	case "leaderSource":
		leaderSourceOn = on
	case "pnotSource":
		pnotSourceOn = on
	case "pandSource":
		pandSourceOn = on
	case "operandValues":
		operandValuesOn = on
	case "cutRepeat":
		cutRepeatOn = on
	case "cutOption":
		cutOptionOn = on
	case "foldRuns":
		foldRunsOn = on
	case "tupleElem":
		tupleElemOn = on
	case "reshapedIndex":
		reshapedIndexOn = on
	case "wrappedTuple":
		wrappedTupleOn = on
	case "laterLeftCalls":
		laterLeftCallsOn = on
	case "grownEnd":
		grownEndOn = on
	case "leadingPass+leaderSource":
		leadingPassOn, leaderSourceOn = on, on
	default:
		panic("unknown hook " + hook)
	}
}

// classifyWithout classifies src with the rule of hook turned off, and turns it on again even if
// the classification stops the test, so that the parallel tests that follow see every rule on.
func classifyWithout(t *testing.T, hook, src string) *Complexity {
	t.Helper()
	setSoundnessHooks(hook, false)
	defer setSoundnessHooks(hook, true)
	return classifySource(t, src)
}

// TestCutOptionDegree pins the rule of failsAfterSource for options (cutOptionOn) through the
// degree, since no known grammar changes class with it: the control of a loose cut in an option
// after a scan is n^2 without the rule and n^3 with it, the known loss of precision described at
// the control.
func TestCutOptionDegree(t *testing.T) {
	const src = `@start
rule main = (([a-z]* #cut "!")? / [ab])* $$
`
	if c := classifySource(t, src); c.Class != ClassPoly || classDegree(c) != 3 {
		t.Errorf("with the rule: class %v degree %d, want polynomial degree 3", c.Class, classDegree(c))
	}
	if c := classifyWithout(t, "cutOption", src); c.Class != ClassPoly || classDegree(c) != 2 {
		t.Errorf("without the rule: class %v degree %d, want polynomial degree 2", c.Class, classDegree(c))
	}
}

// TestClassifierSoundnessMutants checks that each case of classifierSoundnessMutants depends on
// the rule that its hook turns off: with the rule off, the case receives the class of the
// mutant instead of its pinned class.
func TestClassifierSoundnessMutants(t *testing.T) {
	src := map[string]string{}
	pinned := map[string]ComplexityClass{}
	for _, tc := range classifierSoundnessCases {
		src[tc.group+"/"+tc.name] = tc.src
		pinned[tc.group+"/"+tc.name] = tc.class
	}
	for _, m := range classifierSoundnessMutants {
		for _, name := range m.names {
			s, ok := src[name]
			if !ok {
				t.Fatalf("%s: no case %q", m.hook, name)
			}
			if pinned[name] == m.class {
				t.Fatalf("%s: case %q is pinned to the class of the mutant %v", m.hook, name, m.class)
			}
			c := classifyWithout(t, m.hook, s)
			if c.Class != m.class {
				t.Errorf("%s without %s: class %v, want %v\ncauses %v", name, m.hook, c.Class, m.class, c.Causes)
			}
		}
	}
}
