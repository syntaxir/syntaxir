// Package listreads holds the cases and the verdict of the tests that count what the reads of a list cost in
// the parse of a Document after an edit.
//
// An action that reads one list once for each element of another takes what each read asks for and not the
// list, so the work of the reads is a constant times their number. The tests count that work: the elements placed, which a list under a distance makes a node for, and the
// bytes allocated, in which a copy of a list of n elements shows with the 8n bytes of its slots. The parses of
// two lengths of the other list differ by the work of the reads, and the quotient is the work of one read.
package listreads

import (
	"fmt"
	"strings"
)

// Read is an action that reads the list xs once for each element of ys.
type Read struct {
	Name, Src string
	// Visits returns the elements of a list of n that a read visits, each of which it counts and may place. It is nil
	// for a read that takes at most one, whatever the length of the list.
	Visits func(n int) int
}

// Reads returns the reads that take at most one element: an index, a cast to []_, which examines none, and a
// cast that the first element ends, which fails the predicate that holds it. An error in an action ends the parse, so
// the last has one predicate for each letter of ys.
func Reads() []Read {
	var reads []Read
	// The list is a repetition of the rule that reads it, or the value of another rule, which a Document can
	// reuse whole under one distance.
	for _, list := range []struct{ name, expr string }{{"own list", "x*"}, {"list of a rule", "items"}} {
		reads = append(reads,
			Read{Name: "index/" + list.name, Src: `@start
rule main = "-"* xs:` + list.expr + ` ";" ys:y* $$ => filter($ys, (y) => text($xs[0]) == "a")
rule items = x*
rule x = [a-z]
rule y = [a-z]`},
			Read{Name: "cast to []_/" + list.name, Src: `@start
rule main = "-"* xs:` + list.expr + ` ";" ys:y* $$ => filter($ys, (y) => len($xs.(node[[]_])) > 0)
rule items = x*
rule x = [a-z]
rule y = [a-z]`},
			Read{Name: "cast ended by the first/" + list.name, Src: `type Low = { Text string }
type High = { Text string }
@start
rule main = "-"* xs:` + list.expr + ` ";"` + strings.Repeat(` ("m" ({ len($xs.(node[[]High])) > 0 } / "") / "")`, counts[1]) + ` $$ => len($xs)
rule items = x*
rule x = low / high
rule low Low = t:[a-m] => Low{Text: text($t)}
rule high High = t:[n-z] => High{Text: text($t)}`})
	}
	return reads
}

// Failures returns the calls of map, filter, foldl and foldr whose function fails at the first, the middle or the last
// element that it visits, and the calls of concat whose last argument is no list. An error in an action ends the parse,
// so each stands in a predicate, which fails, and there is one predicate for each letter of ys. Before its failure a
// call counts the elements that it visited, so it may place those and no others: one that wrote the list out first would
// do work that nothing counts, once for each predicate. The default tier takes the failures at the first element and one
// in the middle, and the long tier all of them.
func Failures() []Read {
	var reads []Read
	for _, list := range []struct{ name, expr string }{{"own list", "x*"}, {"list of a rule", "items"}} {
		read := func(name, call string, visits func(n int) int) {
			selected := list.name == "own list" && (!strings.HasSuffix(name, "middle") && !strings.HasSuffix(name, "last") || name == "foldr failed by the middle")
			if !allFailures && !selected {
				return
			}
			reads = append(reads, Read{Name: name + "/" + list.name, Visits: visits, Src: `@start
rule main = "-"* xs:` + list.expr + ` ";"` + strings.Repeat(` (z:z ({ `+call+` } / "") / "")`, counts[1]) + ` $$ => len($xs)
rule items = x*
rule z = t:"m" ("M" u:z)? => list(concat(list(text($t)), $u))
rule x = [a-z]`})
		}
		// The division by zero fails. The letters before the list are at most two, so the failure is at most two
		// elements before the one that the name says.
		for _, at := range []struct {
			name, forward, backward string
			visits                  func(n int) int
		}{
			{"first", "true", "true", func(int) int { return 1 }},
			{"middle", "x.Start >= len($xs) / 2", "x.Start <= len($xs) / 2", func(n int) int { return n/2 + 3 }},
			{"last", "x.Start >= len($xs) - 1", "x.Start <= 1", func(n int) int { return n + 1 }},
		} {
			read("map failed by the "+at.name, "len(map($xs, (x) => "+at.forward+" && 1 / (x.Start - x.Start) == 0)) > 0", at.visits)
			read("filter failed by the "+at.name, "len(filter($xs, (x) => "+at.forward+" && 1 / (x.Start - x.Start) == 0)) > 0", at.visits)
			read("foldl failed by the "+at.name, "foldl(false, $xs, (r, x) => "+at.forward+" && 1 / (x.Start - x.Start) == 0)", at.visits)
			read("foldr failed by the "+at.name, "foldr(false, $xs, (r, x) => "+at.backward+" && 1 / (x.Start - x.Start) == 0)", at.visits)
		}
		// The type of an element of z is not known, and $z[0][0] is a string.
		read("concat with an argument that is no list", "len(concat($xs, $xs, $z[0][0])) > 0", func(int) int { return 0 })
	}
	return reads
}

// WholeCasts returns the casts that examine every element of xs, so that each takes a time in proportion to its
// length, but goes to the elements from the root of the list only once.
func WholeCasts() []Read {
	var reads []Read
	for _, list := range []struct{ name, expr string }{{"own list", "x*"}, {"list of a rule", "items"}} {
		reads = append(reads, Read{Name: "cast of every element/" + list.name, Src: `type Low = { Text string }
@start
rule main = "-"* xs:` + list.expr + ` ";" ys:y* $$ => filter($ys, (y) => len($xs.(node[[]Low])) > 0)
rule items = x*
rule x = low / high
rule low Low = t:[a-m] => Low{Text: text($t)}
rule high = [n-z]
rule y = [a-z]`})
	}
	return reads
}

// The lengths of the two lists. A copy of the shortest list is some times the bound of the bytes of a read.
var (
	lengths = []int{1000, 4000}
	counts  = [2]int{5, 45}
)

const (
	// maxPlacedPerRead bounds the elements that a read places: the one it takes, and the element of ys.
	maxPlacedPerRead = 3
	// maxBytesPerRead bounds the bytes that a read allocates, the evaluation of the action for an element of ys
	// included. A copy of the shortest list takes 8,000.
	maxBytesPerRead = 4000
	// maxPlacedPerVisit bounds the nodes that a read makes for each element that it visits: the element at its distance,
	// and the value that map pushes.
	maxPlacedPerVisit = 2
	// maxBytesPerVisit bounds the bytes that a read allocates for each element that it visits: the node of the element
	// at its distance, and what the function makes.
	maxBytesPerVisit = 200
)

// Edit is an edit of a text that holds the list xs of n elements from an offset on.
type Edit struct{ Name, Text string }

// Edits are an edit that keeps the length of xs, one that moves its second half, and one before the list,
// which moves all of it.
var Edits = []Edit{{"same length", "b"}, {"longer list", "bb"}, {"moved list", "-"}}

// Span returns the range that e replaces in a text whose first before bytes precede the list.
func (e Edit) Span(before, n int) (int, int) {
	if e.Name == "moved list" {
		return 0, 0
	}
	return before + n/2, before + n/2 + 1
}

// Row is the work of a parse after an edit.
type Row struct {
	Placed, Bytes int // elements placed, bytes allocated
	Chunked       int // descents from the root of a list built as chunks
	Result        string
}

// Problems returns what is wrong with the work of the read c, called name, and a report of it. run returns the rows of the two
// parses that follow two edits e, for a list of n elements that is read reads times.
func (c Read) Problems(name string, run func(e Edit, n, reads int) [2]Row) (problems, report []string) {
	for _, e := range Edits {
		var first [2]int
		for i, n := range lengths {
			few, many := run(e, n, counts[0]), run(e, n, counts[1])
			for k := range few {
				what := fmt.Sprintf("%s, %s, %d elements, parse %d", name, e.Name, n, k+2)
				reads := counts[1] - counts[0]
				placed, size := many[k].Placed-few[k].Placed, (many[k].Bytes-few[k].Bytes)/reads
				report = append(report, fmt.Sprintf("%s: %d elements placed by %d reads, %d bytes a read, %d descents into chunks", what, placed, reads, size, many[k].Chunked))
				if i == 0 {
					first[k] = placed
				}
				visits := 0
				if c.Visits != nil {
					visits = c.Visits(n)
				}
				if placed > (maxPlacedPerRead+maxPlacedPerVisit*visits)*reads || c.Visits == nil && placed != first[k] {
					problems = append(problems, fmt.Sprintf("%s: %d reads place %d elements, and %d in the shortest list", what, reads, placed, first[k]))
				}
				if size > maxBytesPerRead+maxBytesPerVisit*visits {
					problems = append(problems, fmt.Sprintf("%s: a read allocates %d bytes", what, size))
				}
				// A walk over the elements of a list built as chunks goes to them from the root once, in either direction.
				if descents := many[k].Chunked - few[k].Chunked; c.Visits != nil && descents > reads {
					problems = append(problems, fmt.Sprintf("%s: %d reads descend %d times from the root of the list", what, reads, descents))
				}
			}
		}
	}
	return problems, report
}

// DescentProblems returns what is wrong with the descents from the root of a list built as chunks (Row.Chunked)
// that a cast of every element makes, and a report of them: one, whatever the length of the list. The filter that holds
// the casts makes one more if the longer list ys is built as chunks. run is that of Problems.
func (c Read) DescentProblems(name string, run func(e Edit, n, reads int) [2]Row) (problems, report []string) {
	for _, e := range Edits {
		for _, n := range lengths {
			few, many := run(e, n, counts[0]), run(e, n, counts[1])
			for k := range few {
				casts, descents := counts[1]-counts[0], many[k].Chunked-few[k].Chunked
				what := fmt.Sprintf("%s, %s, %d elements, parse %d: %d casts descend %d times from the root of the list", name, e.Name, n, k+2, casts, descents)
				report = append(report, what)
				if descents != casts && descents != casts+1 {
					problems = append(problems, what)
				}
			}
		}
	}
	return problems, report
}

// Text returns the text of a list of n elements and a list of reads elements.
func Text(n, reads int) string {
	return strings.Repeat("a", n) + ";" + strings.Repeat("m", reads)
}

// RepeatSrc is a grammar in which one parse evaluates an action that fails once for each of n results of a left-recursive
// rule, each time with the same list of n elements. The function fails at the first element, so the units of the parse
// grow with n.
const RepeatSrc = `@start
rule main = "-"* xs:e ";" "."* $$ => len($xs)
rule e = (l:e "z" { len(map($l, (x) => $l[0 - 1])) > 0 } "!" => $l) / (l:e "z" => $l) / (xs:x* => $xs)
rule x = [a-y]`

// RepeatLengths are the lengths n of the list for RepeatProblems.
var RepeatLengths = [2]int{500, 1000}

// RepeatText returns the text of a list of n elements and n results of the left-recursive rule.
func RepeatText(n int) string { return strings.Repeat("a", n) + strings.Repeat("z", n) + ";" }

// Replace is an edit of a text.
type Replace struct {
	Start, End int
	Text       string
}

// RepeatEdits are edits of RepeatText(n), with a parse after each: one in the list, one behind it, one that moves the
// list, and one behind the list again.
func RepeatEdits(n int) []Replace {
	return []Replace{{n / 2, n/2 + 1, "b"}, {n + n/2, n + n/2, "z"}, {0, 0, "-"}, {n + n/2 + 1, n + n/2 + 1, "z"}}
}

// RepeatProblems returns what is wrong with the work of the parses of RepeatSrc after RepeatEdits, and a report of it.
// The elements placed and the bytes allocated have to grow as the units of the parse do, with n: a parse that wrote the
// list out for each failure would place n elements n times. run returns the work of each parse for a list of n elements.
func RepeatProblems(name string, run func(n int) []Row) (problems, report []string) {
	half, whole := run(RepeatLengths[0]), run(RepeatLengths[1])
	for k := range whole {
		n := RepeatLengths[1]
		what := fmt.Sprintf("%s, parse %d: %d and %d elements placed, %d and %d bytes, for lists of %d and %d", name, k+2,
			half[k].Placed, whole[k].Placed, half[k].Bytes, whole[k].Bytes, RepeatLengths[0], n)
		report = append(report, what)
		// Each result of the rule places the element that fails and makes a few nodes of its own.
		if whole[k].Placed > 8*n || whole[k].Bytes > 3*half[k].Bytes+1<<16 {
			problems = append(problems, what)
		}
	}
	return problems, report
}
