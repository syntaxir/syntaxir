package bytecode

// CallGraph returns the graph of validateRec by rule, for the test that checks that it agrees with
// the copy of its walk in internal/runtime/program (ModuleCalls).
func CallGraph(m *Module) [][]int32 {
	g := newCallGraph(m, new(recScratch))
	out := make([][]int32, len(m.Rules))
	for i := range m.Rules {
		out[i] = append([]int32(nil), g.succ(int32(i))...)
	}
	return out
}
