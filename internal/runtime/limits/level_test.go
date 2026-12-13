package limits

import "testing"

func TestLevelBytes(t *testing.T) {
	for _, tc := range []struct {
		name   string
		calls  [][]int
		starts []bool
		own    []uint64
		want   uint64
		ok     bool
	}{
		{name: "no level", calls: [][]int{{1}, nil}, starts: []bool{false, false}, own: []uint64{5, 7}, want: 0, ok: true},
		// 0 calls itself: a level holds its own call only.
		{name: "self", calls: [][]int{{0}}, starts: []bool{true}, own: []uint64{10}, want: 10, ok: true},
		// 0 -> 1 -> 2 -> 0, 0 -> 3: the path 0, 1, 2 holds 10+3+4; the call of 0 starts the next level.
		{name: "chain", calls: [][]int{{1, 3}, {2}, {0}, nil}, starts: []bool{true, false, false, false}, own: []uint64{10, 3, 4, 1}, want: 17, ok: true},
		// The level of 4 holds the longer path through the shared rule 1 (4, 1, 2).
		{name: "shared", calls: [][]int{{1}, {2}, nil, {0}, {1, 3}}, starts: []bool{true, false, false, false, true}, own: []uint64{1, 2, 3, 0, 20}, want: 25, ok: true},
		// A cycle of rules that start no level has no bound.
		{name: "cycle", calls: [][]int{{1}, {2}, {1}}, starts: []bool{true, false, false}, own: []uint64{1, 1, 1}, ok: false},
	} {
		got, ok := LevelBytes(len(tc.calls), func(i int) []int { return tc.calls[i] }, func(i int) bool { return tc.starts[i] }, func(i int) uint64 { return tc.own[i] })
		if got != tc.want || ok != tc.ok {
			t.Errorf("%s: LevelBytes = %d, %v; want %d, %v", tc.name, got, ok, tc.want, tc.ok)
		}
	}
}
