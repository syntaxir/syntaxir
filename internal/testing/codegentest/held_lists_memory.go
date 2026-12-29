package codegentest

import "strings"

// HeldMemoryCase compares the memory of two parses, without and with direct-lists, of a grammar whose list
// rule holds one list: the input More has HeldMemoryLists lists of HeldMemoryElems elements more than Less,
// and for each of them the memory count of More exceeds that of Less by Saved bytes less with the setting on.
type HeldMemoryCase struct {
	Name, Src  string
	Less, More string
	Saved      int
}

const (
	// HeldMemoryElems is the number of elements of each list of the inputs of HeldMemoryCases.
	HeldMemoryElems = 8
	// HeldMemoryLists is the number of lists by which the inputs of a case differ. Nodes and child slices
	// count by the chunk, of 256 nodes and of 1024 pointers, and these lists fill whole chunks of both
	// whatever number of nodes the parse makes for each of them.
	HeldMemoryLists = 512
)

// HeldMemoryCases returns the cases of the memory count of held lists
// (spec/runtime/parsing.md#memory-limit). A list that is made counts for good, at its node (32 bytes)
// and 8 bytes for each element. Held lists are a working stack, which counts at its peak: one more
// list after the others adds nothing, and one inside the others adds its node, the place of its
// elements and the pointer to both (48 bytes), and its elements.
func HeldMemoryCases() []HeldMemoryCase {
	elems := strings.Repeat("a", HeldMemoryElems)
	flat := func(n int) string { return strings.Repeat("("+elems+")", n) }
	nested := func(n int) string { return strings.Repeat("("+elems, n) + strings.Repeat(")", n) }
	return []HeldMemoryCase{
		{"one after another", `rule main = ls:list* $$ => len($ls)
rule list = "(" xs:item* ")" => concat(map($xs, (x) => x))
rule item = [a-z]
`, flat(HeldMemoryLists), flat(2 * HeldMemoryLists), 32 + 8*HeldMemoryElems},
		{"inside each other", `rule main = l:list $$ => $l
rule list = "(" xs:item* list? ")" => concat(map($xs, (x) => x))
rule item = [a-z]
`, nested(HeldMemoryLists), nested(2 * HeldMemoryLists), 32 - 48},
	}
}
