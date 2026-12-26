package codegentest

import "strings"

// StackPeakGrammar is the grammar of the memory tests that hold a working stack at its peak: the child
// stack gathers the elements of each list l and gives them to the list, so it grows and shrinks
// between two checks of the count.
const StackPeakGrammar = "rule main = l \",\" l \";\" !.\nrule l = (\"a\")*\n"

// stackPeakElems is the number of the elements of the two lists of each input of StackPeakInputs.
const stackPeakElems = 200

// StackPeakExtra is how many more elements the child stack holds at once in the first input of
// StackPeakInputs than in the second.
const StackPeakExtra = stackPeakElems/2 - 1

// StackPeakInputs returns two inputs of StackPeakGrammar whose parses build the same nodes and two
// non-empty lists of the same number of elements in all: the first input puts all but one of them in
// its first list, so that its child stack holds StackPeakExtra more elements at once than that of the
// second, which splits them evenly.
func StackPeakInputs() [2]string {
	half := stackPeakElems / 2
	return [2]string{
		strings.Repeat("a", stackPeakElems-1) + ",a;",
		strings.Repeat("a", half) + "," + strings.Repeat("a", half) + ";",
	}
}
