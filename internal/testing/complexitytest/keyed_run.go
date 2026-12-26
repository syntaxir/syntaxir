package complexitytest

import (
	"fmt"

	"syntaxir.dev/sxir/internal/runtime/engine"
)

// keyedRunSource is a keyed run (#397): each record of the run binds a variable, and its walk is the
// rest of the input. A fresh parse evaluates the elements linearly, and its records share the walk's
// list, so its compute units stay linear too.
const keyedRunSource = "var v string\nvar w string\nvar k string\n" +
	"rule main = h:head { k := text($h) } \";\" s* $$\n" +
	"rule head = [a-z]* #atomic\n" +
	"rule s = { w := \"1\" } c \"!\" / { w := \"2\" } c \"?\" / [xy][xy]\n" +
	"rule c = { w != \"\" } { v := k } ({ v != \"\" } [xy] { v := \"\" } / { v == \"\" } [xy][xy])*\n"

// KeyedRunSizes are the n of the keyed run's series: the run has 2n elements.
var KeyedRunSizes = []int{50, 100, 200, 400}

// KeyedRunSource is the grammar of the keyed run.
func KeyedRunSource() string { return keyedRunSource }

// KeyedRunInput builds the input of size n of the keyed run.
func KeyedRunInput(n int) string { return rep("a", 64) + ";" + rep("xy", n) }

// MeasureDocument is Measure for the first parse of a new Document of each input (DocumentStepsLenient).
func MeasureDocument(p *engine.Parser, build func(n int) string, sizes []int, b engine.Backend, cap uint64) (Series, error) {
	s := Series{Sizes: sizes}
	for _, n := range sizes {
		c, err := DocumentStepsLenient(p, build(n), b, cap)
		if err != nil {
			return s, fmt.Errorf("size %d: %w", n, err)
		}
		s.Costs = append(s.Costs, c)
	}
	return s, nil
}
