package codegentest

// ShiftedReadsGrammar reads the list that ws makes, which a Document reuses under a shift after an
// insertion before it, in every way an action reads the elements of a value: an element and a
// member of it, the length, the iterations of map (a projection, which copies the list, and a body),
// filter, foldl and foldr, concat, and a cast that checks every element.
const ShiftedReadsGrammar = `type R = {
  First node[string]
  Second int
  Count int
  Starts []int
  Kept []node[string]
  Ends int
  Backs int
  Cat []node[string]
  Cast node[[]node[string]]
  Same []node[string]
}
@start
rule main = "b"* w:ws $$ => R{First: $w[0], Second: $w[1].Start, Count: len($w), Starts: map($w, (x) => x.Start), Kept: filter($w, (x) => x.Start % 2 == 0), Ends: foldl(0, $w, (s, x) => s * 3 + x.End), Backs: foldr(0, $w, (s, x) => s * 3 + x.Start), Cat: concat($w, $w), Cast: $w.(node[[]node[string]]), Same: map($w, (x) => x)}
rule ws = e*
rule e = "x"`

// ShiftedBoundGrammar reads the list that ws makes, under a shift after an insertion before it, only
// in the ways whose work does not depend on its length: an element and a member of an element, the
// length, and a cast whose element type takes every element.
const ShiftedBoundGrammar = `type B = {
  First node[string]
  Last int
  Count int
  Cast node[[]_]
}
@start
rule main = "b"* w:ws $$ => B{First: $w[0], Last: $w[len($w) - 1].End, Count: len($w), Cast: $w.(node[[]_])}
rule ws = e*
rule e = "x"`
