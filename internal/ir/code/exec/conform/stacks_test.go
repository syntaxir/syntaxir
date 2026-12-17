package conform

import (
	"math/rand/v2"
	"testing"

	"syntaxir.dev/sxir/internal/ir/code/exec/ref"
)

// modelStacks is the model as an implementation.
type modelStacks struct{ *ref.Stacks }

type modelList []int64

func (l modelList) IDs() []int64 { return l }
func (l modelList) Exact() bool  { return true }

func (s modelStacks) Take(list string, start, end int) StackList {
	return modelList(s.Stacks.Take(list, start, end))
}

const stackSeeds, stackSteps = 100, 60

func TestModelPassesStackCases(t *testing.T) {
	for _, c := range StackCases() {
		if err := RunStacks("model", modelStacks{ref.NewStacks()}, c); err != nil {
			t.Error(err)
		}
	}
	for seed := uint64(0); seed < stackSeeds; seed++ {
		if err := RunStacks("model", modelStacks{ref.NewStacks()}, RandomStacks("random", rand.New(rand.NewPCG(seed, 17)), stackSteps)); err != nil {
			t.Fatal(err)
		}
	}
}

// TestStackMutantsFail is the negative control of the cases of the scratch stacks: each broken model fails a
// handwritten and a randomized case.
func TestStackMutantsFail(t *testing.T) {
	for _, br := range StackBrokenOps() {
		handwritten, random := false, false
		for _, c := range StackCases() {
			handwritten = handwritten || RunStacks(br.Name, br.Wrap(modelStacks{ref.NewStacks()}), c) != nil
		}
		for seed := uint64(0); seed < stackSeeds && !random; seed++ {
			random = RunStacks(br.Name, br.Wrap(modelStacks{ref.NewStacks()}), RandomStacks("random", rand.New(rand.NewPCG(seed, 17)), stackSteps)) != nil
		}
		if !handwritten || !random {
			t.Errorf("%s: a handwritten case detects it: %v, a randomized one: %v", br.Name, handwritten, random)
		}
	}
}
