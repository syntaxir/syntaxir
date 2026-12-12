package main

import "testing"

// A measurement counts the objects of a cold parse, fewer of them outside the chunks, and a warm parse
// that allocates fewer objects than a cold one, whose pooled parser keeps its scratch.
func TestMeasure(t *testing.T) {
	for _, w := range workloads {
		if w.name != "Outline" {
			continue
		}
		rows, err := measure(w, []int{1})
		if err != nil {
			t.Fatal(err)
		}
		r := rows[0]
		if r.cold == 0 || r.other == 0 || r.other >= r.cold || r.warm >= r.cold {
			t.Errorf("cold %d objects, %d of them outside chunks, warm %d", r.cold, r.other, r.warm)
		}
		return
	}
	t.Fatal("no Outline workload")
}
