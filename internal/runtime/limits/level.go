package limits

// The memory limit counts the call stack of a parse by its levels: the deepest nesting of the parse
// (the depth that the nesting limit counts) times the bytes of a level, a bound of what one level of
// the nesting holds whether the backend runs it on the host stack or on a stack of frames, so that the
// count does not depend on where the levels run (design record 094).
//
// A level starts at an entry that counts toward the depth (a call of a rule on a cycle of calls, or a
// level of an Operators Rule) and holds the frames of that entry and of the calls it makes until the
// next such entry. Those calls go only through rules that start no level, which are off every cycle,
// so a path of them is finite and the bytes of a level are bounded by a function of the grammar.

// LevelBytes returns the bytes of a level of the call stack of a grammar of n rules: the most that a
// rule that starts a level and a path of calls from it through rules that start none hold, where succ
// returns the rules that rule i may call, starts reports whether a call of rule i starts a level, and
// own returns what a call of rule i holds. It returns 0 for a grammar in which no rule starts a level.
// ok is false if the rules that start no level call each other in a cycle, which the grammar facts
// exclude: such a path has no bound.
func LevelBytes[E ~int | ~int32](n int, succ func(i int) []E, starts func(i int) bool, own func(i int) uint64) (bytes uint64, ok bool) {
	// path[i] is the most that a call of rule i and a path of calls from it through rules that start
	// no level hold, its own frames included; state[i] is 0 before it is computed, 1 while it is, and 2
	// after. The visits keep their own stack, so that a long path of calls does not deepen the host
	// stack: each frame is a rule and the next of its callees to visit.
	path := make([]uint64, n)
	state := make([]uint8, n)
	type frame struct{ rule, next int }
	var stack []frame
	for root := range n {
		if !starts(root) {
			continue
		}
		state[root] = 1
		stack = append(stack[:0], frame{root, 0})
		for len(stack) > 0 {
			f := &stack[len(stack)-1]
			callees := succ(f.rule)
			if f.next < len(callees) {
				j := int(callees[f.next])
				f.next++
				if starts(j) {
					continue
				}
				switch state[j] {
				case 1:
					return 0, false
				case 0:
					state[j] = 1
					stack = append(stack, frame{j, 0})
				}
				continue
			}
			var most uint64
			for _, e := range callees {
				if j := int(e); !starts(j) {
					most = max(most, path[j])
				}
			}
			path[f.rule], state[f.rule] = SaturatingAdd(own(f.rule), most), 2
			stack = stack[:len(stack)-1]
		}
		bytes = max(bytes, path[root])
	}
	return bytes, true
}
