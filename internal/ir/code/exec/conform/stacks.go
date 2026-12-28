package conform

import (
	"fmt"
	"math/rand/v2"
	"slices"
	"strings"

	"syntaxir.dev/sxir/internal/ir/code/exec/ref"
)

// The cases of the scratch stacks, on which the typed table of a parser gathers the elements of lists
// (ref.Stacks). Two operations name the list type of their stack in an immediate, which the interpreter of
// Code IR does not hand to a machine, so a case is a function that calls the operations through a StackRun,
// which runs each on the model and on the implementation and compares them.

// StackOps are the operations that the cases cover.
var StackOps = []string{"tval.mark", "tval.push", "tval.range", "tval.len", "tval.end", "tval.cut", "tval.join", "tval.take", "tval.check"}

// StackImpl is the scratch stacks of a target at the start of a parse. An element is a conformance identifier
// to the harness; the implementation makes a value of each and gives its identifier back.
type StackImpl interface {
	// Mark, Push, Range, Len, Cut, Take and Check are the operations (ref.Stacks), where Take makes the list and
	// Check reports whether the parse goes on.
	Mark(list string) int
	Push(list string, id int64)
	Range(list string, mark int) (start, end int)
	Len(start, end int) int
	Cut(list string, mark int)
	Take(list string, start, end int) StackList
	Check(n int) bool
	// Elems returns the elements of the stack of list from the bottom.
	Elems(list string) []int64
}

// StackList is a list that an implementation made.
type StackList interface {
	// IDs returns the elements of the list as it is now.
	IDs() []int64
	// Exact reports whether the list is not null and has no room for more elements.
	Exact() bool
}

// StackLists are the list types of the stacks of the cases.
var StackLists = []string{"[]A", "[]B"}

// StackCase is a conformance case of the scratch stacks.
type StackCase struct {
	Name string
	Run  func(r *StackRun)
}

// StackRun runs the operations of a case. It stops the case at the first difference.
type StackRun struct {
	model *ref.Stacks
	impl  StackImpl
	next  int64
	taken []takenList
	trace []string
}

// takenList is a list that the case made, whose elements no later operation changes.
type takenList struct {
	want []int64
	got  StackList
}

// StackRange is a range of elements of a stack.
type StackRange struct{ Start, End int }

// do compares the results of an operation and then the stacks and the lists taken before.
func (r *StackRun) do(call string, want, got any) {
	r.trace = append(r.trace, call)
	if want != got {
		panic(mismatch(fmt.Sprintf("model %v, implementation %v", want, got)))
	}
	for _, list := range StackLists {
		if w, g := r.model.Elems(list), r.impl.Elems(list); !slices.Equal(w, g) {
			panic(mismatch(fmt.Sprintf("the stack of %s: model %v, implementation %v", list, w, g)))
		}
	}
	for i, t := range r.taken {
		if g := t.got.IDs(); !slices.Equal(t.want, g) {
			panic(mismatch(fmt.Sprintf("the list taken by call %d of take: model %v, implementation %v", i+1, t.want, g)))
		}
	}
}

func (r *StackRun) need(ok bool, call string) {
	if !ok {
		panic("conform: the case breaks the precondition of " + call)
	}
}

// Mark returns the height of the stack of list.
func (r *StackRun) Mark(list string) int {
	m := r.model.Mark(list)
	r.do(fmt.Sprintf("mark(%s)", list), m, r.impl.Mark(list))
	return m
}

// Push pushes n new elements on the stack of list.
func (r *StackRun) Push(list string, n int) {
	for range n {
		r.next++
		r.model.Push(list, r.next)
		r.impl.Push(list, r.next)
		r.do(fmt.Sprintf("push(%s, %d)", list, r.next), nil, nil)
	}
}

// Range returns the range of the elements of the stack of list above mark, whose number it checks.
func (r *StackRun) Range(list string, mark int) StackRange {
	call := fmt.Sprintf("range(%s, %d)", list, mark)
	r.need(mark <= r.model.Mark(list), call)
	var w, g StackRange
	w.Start, w.End = r.model.Range(list, mark)
	g.Start, g.End = r.impl.Range(list, mark)
	r.do(call, w, g)
	r.do(fmt.Sprintf("len(%v)", w), r.model.Len(w.Start, w.End), r.impl.Len(g.Start, g.End))
	return w
}

// Cut drops the elements of the stack of list above mark: the result of Mark, or the end of a range.
func (r *StackRun) Cut(list string, mark int) {
	call := fmt.Sprintf("cut(%s, %d)", list, mark)
	r.need(mark <= r.model.Mark(list), call)
	r.model.Cut(list, mark)
	r.impl.Cut(list, mark)
	r.do(call, nil, nil)
}

// Take makes a list of the elements of the ranges of the stack of list, which follow each other.
func (r *StackRun) Take(list string, ranges ...StackRange) {
	call := fmt.Sprintf("take(%s, %v)", list, ranges)
	at := ranges[0].Start
	for _, x := range ranges {
		r.need(x.Start == at && x.End >= at && x.End <= r.model.Mark(list), call)
		at = x.End
	}
	start, end := ranges[0].Start, at
	t := takenList{r.model.Take(list, start, end), r.impl.Take(list, start, end)}
	r.taken = append(r.taken, t)
	r.do(call, true, t.got.Exact())
}

// Check checks a list of n elements so far, which the stacks need not hold.
func (r *StackRun) Check(n int) {
	r.do(fmt.Sprintf("check(%d)", n), r.model.Check(n), r.impl.Check(n))
}

// checkNear checks lengths around the maximum list length, and the length n.
func (r *StackRun) checkNear(n int) {
	for _, n := range []int{n, ref.MaxListLen - 1, ref.MaxListLen, ref.MaxListLen + 1, 2 * ref.MaxListLen} {
		r.Check(n)
	}
}

// RunStacks runs c on impl, the stacks of target at the start of a parse, in lock-step with the model. It returns
// the first difference with the calls up to it.
func RunStacks(target string, impl StackImpl, c StackCase) (err error) {
	r := &StackRun{model: ref.NewStacks(), impl: impl}
	defer func() {
		if x := recover(); x != nil {
			m, ok := x.(mismatch)
			if !ok {
				panic(x)
			}
			err = fmt.Errorf("%s: case %s, call %d: %s\ncalls:\n  %s", target, c.Name, len(r.trace), string(m), strings.Join(r.trace, "\n  "))
		}
	}()
	c.Run(r)
	return nil
}

// StackCases returns the handwritten cases: lists gathered and taken, nested lists of one type, elements that a
// failed alternative drops, lists of parts that follow each other, empty lists, two stacks side by side, lengths
// around the maximum list length, and lists that stay as they were made while later elements take the places of theirs.
func StackCases() []StackCase {
	const a, b = "[]A", "[]B"
	return []StackCase{
		{"stack_gather", func(r *StackRun) {
			r.Push(a, 1)
			m := r.Mark(a)
			r.Push(a, 3)
			r.Take(a, r.Range(a, m))
			r.Cut(a, m)
			r.Push(a, 4)
		}},
		{"stack_nested", func(r *StackRun) {
			outer := r.Mark(a)
			r.Push(a, 2)
			inner := r.Mark(a)
			r.Push(a, 2)
			r.Take(a, r.Range(a, inner))
			r.Cut(a, inner)
			r.Push(a, 1)
			r.Take(a, r.Range(a, outer))
			r.Cut(a, outer)
		}},
		{"stack_failed_alternative", func(r *StackRun) {
			m := r.Mark(a)
			r.Push(a, 2)
			before := r.Range(a, m)
			r.Push(a, 3)
			r.Cut(a, before.End)
			r.Push(a, 1)
			r.Take(a, r.Range(a, m))
			r.Cut(a, m)
		}},
		{"stack_parts", func(r *StackRun) {
			m := r.Mark(a)
			r.Push(a, 1)
			first := r.Range(a, m)
			empty := r.Range(a, r.Mark(a))
			m2 := r.Mark(a)
			r.Push(a, 2)
			rest := r.Range(a, m2)
			r.Push(a, 1)
			r.Take(a, first, empty, rest)
			r.Take(a, rest)
			r.Take(a, empty)
			r.Cut(a, m)
		}},
		{"stack_empty", func(r *StackRun) {
			m := r.Mark(a)
			r.Take(a, r.Range(a, m))
			r.Cut(a, m)
			r.Push(a, 1)
			r.Take(a, r.Range(a, r.Mark(a)))
		}},
		{"stack_two_lists", func(r *StackRun) {
			r.Push(b, 1)
			m, n := r.Mark(a), r.Mark(b)
			r.Push(a, 2)
			r.Push(b, 3)
			r.Push(a, 1)
			r.Take(b, r.Range(b, n))
			r.Cut(b, n)
			r.Take(a, r.Range(a, m))
			r.Cut(a, m)
			r.Push(b, 1)
		}},
		{"stack_length", func(r *StackRun) {
			r.checkNear(0)
		}},
		{"stack_growth", func(r *StackRun) {
			r.Push(a, 5)
			m := r.Mark(a)
			for range 3 {
				r.Push(a, 70)
				r.Take(a, r.Range(a, m))
				r.Cut(a, m)
			}
		}},
	}
}

// RandomStacks returns a randomized case of n steps, drawn with rng. A step pushes elements, opens a list, or
// closes the innermost open list of a stack: it takes the elements or drops them, as a success or a failure does.
func RandomStacks(name string, rng *rand.Rand, n int) StackCase {
	return StackCase{name, func(r *StackRun) {
		open := map[string][]int{}
		for range n {
			list := StackLists[rng.IntN(len(StackLists))]
			marks := open[list]
			switch k := rng.IntN(8); {
			case k < 3:
				r.Push(list, 1+rng.IntN(3))
			case k < 5 || len(marks) == 0:
				open[list] = append(marks, r.Mark(list))
			case k < 6: // a list of two parts
				m := marks[len(marks)-1]
				x := r.Range(list, m)
				r.Push(list, rng.IntN(3))
				r.Take(list, x, r.Range(list, x.End))
				r.checkNear(m)
			default:
				m := marks[len(marks)-1]
				if x := r.Range(list, m); k == 6 {
					r.Take(list, x)
				}
				r.Cut(list, m)
				open[list] = marks[:len(marks)-1]
			}
		}
	}}
}

// StackBroken is a wrong version of one operation of the scratch stacks, the negative control of the cases: an
// implementation that Wrap changes fails a case.
type StackBroken struct {
	Name, Op string
	Wrap     func(StackImpl) StackImpl
}

// brokenStacks is an implementation whose operations that are set replace the correct ones.
type brokenStacks struct {
	StackImpl
	mark func(list string) int
	push func(list string, id int64)
	rng  func(list string, mark int) (int, int)
	size func(start, end int) int
	cut  func(list string, mark int)
	take func(list string, start, end int) StackList
	chk  func(n int) bool
}

func (b brokenStacks) Mark(list string) int {
	if b.mark != nil {
		return b.mark(list)
	}
	return b.StackImpl.Mark(list)
}

func (b brokenStacks) Push(list string, id int64) {
	if b.push != nil {
		b.push(list, id)
		return
	}
	b.StackImpl.Push(list, id)
}

func (b brokenStacks) Range(list string, mark int) (int, int) {
	if b.rng != nil {
		return b.rng(list, mark)
	}
	return b.StackImpl.Range(list, mark)
}

func (b brokenStacks) Len(start, end int) int {
	if b.size != nil {
		return b.size(start, end)
	}
	return b.StackImpl.Len(start, end)
}

func (b brokenStacks) Cut(list string, mark int) {
	if b.cut != nil {
		b.cut(list, mark)
		return
	}
	b.StackImpl.Cut(list, mark)
}

func (b brokenStacks) Take(list string, start, end int) StackList {
	if b.take != nil {
		return b.take(list, start, end)
	}
	return b.StackImpl.Take(list, start, end)
}

func (b brokenStacks) Check(n int) bool {
	if b.chk != nil {
		return b.chk(n)
	}
	return b.StackImpl.Check(n)
}

// sharedList is a list that shares its elements with the stack, and roomyList one with room for more.
type (
	sharedList struct {
		s          StackImpl
		list       string
		start, end int
	}
	roomyList struct{ StackList }
)

func (l sharedList) IDs() []int64 {
	e := l.s.Elems(l.list)
	return e[min(l.start, len(e)):min(l.end, len(e))]
}
func (l sharedList) Exact() bool { return true }
func (roomyList) Exact() bool    { return false }

// StackBrokenOps returns the wrong versions that the cases must tell from the correct operations.
func StackBrokenOps() []StackBroken {
	other := func(list string) string {
		if list == StackLists[0] {
			return StackLists[1]
		}
		return StackLists[0]
	}
	return []StackBroken{
		{"mark is of the other stack", "tval.mark", func(s StackImpl) StackImpl {
			return brokenStacks{StackImpl: s, mark: func(list string) int { return s.Mark(other(list)) }}
		}},
		{"push is ignored", "tval.push", func(s StackImpl) StackImpl {
			return brokenStacks{StackImpl: s, push: func(string, int64) {}}
		}},
		{"push is on the other stack", "tval.push", func(s StackImpl) StackImpl {
			return brokenStacks{StackImpl: s, push: func(list string, id int64) { s.Push(other(list), id) }}
		}},
		{"range starts at the bottom", "tval.range", func(s StackImpl) StackImpl {
			return brokenStacks{StackImpl: s, rng: func(list string, mark int) (int, int) {
				_, end := s.Range(list, mark)
				return 0, end
			}}
		}},
		{"range is empty", "tval.range", func(s StackImpl) StackImpl {
			return brokenStacks{StackImpl: s, rng: func(_ string, mark int) (int, int) { return mark, mark }}
		}},
		{"len is the end", "tval.len", func(s StackImpl) StackImpl {
			return brokenStacks{StackImpl: s, size: func(_, end int) int { return end }}
		}},
		{"cut is ignored", "tval.cut", func(s StackImpl) StackImpl {
			return brokenStacks{StackImpl: s, cut: func(string, int) {}}
		}},
		{"cut drops everything", "tval.cut", func(s StackImpl) StackImpl {
			return brokenStacks{StackImpl: s, cut: func(list string, _ int) { s.Cut(list, 0) }}
		}},
		{"take leaves out the last element", "tval.take", func(s StackImpl) StackImpl {
			return brokenStacks{StackImpl: s, take: func(list string, start, end int) StackList { return s.Take(list, start, max(start, end-1)) }}
		}},
		{"take shares the elements with the stack", "tval.take", func(s StackImpl) StackImpl {
			return brokenStacks{StackImpl: s, take: func(list string, start, end int) StackList { return sharedList{s, list, start, end} }}
		}},
		{"take leaves room in the list", "tval.take", func(s StackImpl) StackImpl {
			return brokenStacks{StackImpl: s, take: func(list string, start, end int) StackList { return roomyList{s.Take(list, start, end)} }}
		}},
		{"check is ignored", "tval.check", func(s StackImpl) StackImpl {
			return brokenStacks{StackImpl: s, chk: func(int) bool { return true }}
		}},
		{"check fails at the maximum", "tval.check", func(s StackImpl) StackImpl {
			return brokenStacks{StackImpl: s, chk: func(n int) bool { return s.Check(n + 1) }}
		}},
	}
}
