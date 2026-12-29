package libgo

import (
	"errors"
	"math/rand/v2"
	"testing"

	"syntaxir.dev/sxir/internal/ir/code/exec/conform"
	sxirruntime "syntaxir.dev/sxir/pkg/runtime"
)

// The scratch stacks of the library under conformance. A generated parser prints each operation as the call or
// the literal in the method of stackMachine that has its name.

type stackElem struct{ id int64 }

type stackMachine struct {
	stacks map[string]*Stack[*stackElem]
	chunk  Chunk[*stackElem]
}

func newStackMachine() *stackMachine {
	m := &stackMachine{stacks: map[string]*Stack[*stackElem]{}}
	for _, list := range conform.StackLists {
		m.stacks[list] = new(Stack[*stackElem])
	}
	return m
}

func (m *stackMachine) Mark(list string) int { return m.stacks[list].Len() }

func (m *stackMachine) Push(list string, id int64) { m.stacks[list].Push(&stackElem{id}) }

func (m *stackMachine) Range(list string, mark int) (int, int) {
	r := StackRange{Start: mark, End: m.stacks[list].Len()}
	return r.Start, r.End
}

func (m *stackMachine) Len(start, end int) int { return StackRange{Start: start, End: end}.Len() }

func (m *stackMachine) Cut(list string, mark int) { m.stacks[list].Cut(mark) }

func (m *stackMachine) Take(list string, start, end int) conform.StackList {
	return stackList(m.stacks[list].Take(AllocSlice(&m.chunk, end-start), start))
}

func (m *stackMachine) Check(n int) (ok bool) {
	defer func() {
		if x := recover(); x != nil {
			f, is := x.(fatal)
			var limit *sxirruntime.LimitError
			if !is || !errors.As(f.err, &limit) || limit.Kind != sxirruntime.LimitLength || limit.Requested != uint64(n) {
				panic(x)
			}
		}
	}()
	new(Parser).CheckGathered(n)
	return true
}

func (m *stackMachine) Elems(list string) []int64 { return stackList(m.stacks[list].vals).IDs() }

type stackList []*stackElem

func (l stackList) IDs() []int64 {
	ids := []int64{}
	for _, e := range l {
		if e == nil {
			ids = append(ids, 0)
			continue
		}
		ids = append(ids, e.id)
	}
	return ids
}

func (l stackList) Exact() bool { return l != nil && cap(l) == len(l) }

// stackFailures returns the failures of the handwritten cases and of randomized ones on the stacks that new makes.
func stackFailures(target string, new func() conform.StackImpl) (fails []error) {
	cases := conform.StackCases()
	for seed := uint64(0); seed < 200; seed++ {
		cases = append(cases, conform.RandomStacks("random", rand.New(rand.NewPCG(seed, 19)), 80))
	}
	for _, c := range cases {
		if err := conform.RunStacks(target, new(), c); err != nil {
			fails = append(fails, err)
		}
	}
	return fails
}

func TestExecConformanceStacks(t *testing.T) {
	if fails := stackFailures("library", func() conform.StackImpl { return newStackMachine() }); len(fails) > 0 {
		t.Errorf("%d cases fail, the first: %v", len(fails), fails[0])
	}
}

func TestExecConformanceStacksDetectsBrokenLib(t *testing.T) {
	for _, br := range conform.StackBrokenOps() {
		if len(stackFailures(br.Name, func() conform.StackImpl { return br.Wrap(newStackMachine()) })) == 0 {
			t.Errorf("no case detects: %s", br.Name)
		}
	}
}
