package archtest

import (
	"fmt"
	"testing"
)

// TestMemguardPlanTimeLimit pins the time limit of a job in the plan (tlim, seconds): SXIR_TIME_LIMIT when it is
// set (seconds, or with the unit s, m or h), else twice the 90th percentile (nearest rank) of the wall times of the
// command's last runs (the history's wall line), at least SXIR_TIME_FLOOR_S (default 300), within the ceiling of
// its kind and class: a gate or gate step 7200, light 600, heavy 3600, alone 7200; a command without runs takes
// its ceiling.
func TestMemguardPlanTimeLimit(t *testing.T) {
	const key = "go test ./internal/x"
	walls := func(w string) map[string]string {
		return map[string]string{historyName(key): fmt.Sprintf("1000 %s\nclass heavy\nwall %s\n", key, w)}
	}
	cases := []struct {
		name, key, class string
		history          map[string]string
		env              []string
		want             string
	}{
		{"light without runs", key, "light", nil, nil, "600"},
		{"heavy without runs", key, "heavy", nil, nil, "3600"},
		{"alone", key, "alone", nil, nil, "7200"},
		{"gate step", "gate:vet", "light", nil, nil, "7200"},
		{"whole gate", "hack/gate.sh code", "heavy", nil, nil, "7200"},
		{"declared seconds", key, "light", nil, []string{"SXIR_TIME_LIMIT=5"}, "5"},
		{"declared minutes past the ceiling", key, "light", nil, []string{"SXIR_TIME_LIMIT=30m"}, "1800"},
		{"declared hours", key, "heavy", nil, []string{"SXIR_TIME_LIMIT=2h"}, "7200"},
		{"runs under the floor", key, "heavy", walls("10 20 30"), nil, "300"},
		{"runs with a small floor", key, "heavy", walls("10 20 30"), []string{"SXIR_TIME_FLOOR_S=1"}, "60"},
		{"the 90th percentile", key, "heavy", walls("1 1 1 1 1 1 1 1 100 1000"), []string{"SXIR_TIME_FLOOR_S=1"}, "200"},
		{"runs past the ceiling", key, "heavy", walls("4000"), nil, "3600"},
	}
	for _, c := range cases {
		h := c.history
		if h != nil && c.key != key {
			t.Fatalf("%s: a history needs the test's key", c.name)
		}
		got := reservePlanWith(t, c.key, c.class, h, c.env...)
		if got["tlim"] != c.want {
			t.Errorf("%s: tlim=%q, want %s", c.name, got["tlim"], c.want)
		}
	}
	for _, bad := range []string{"0", "05", "5d", "m", "-1"} {
		if out, err := reservePlanErr(t, key, "heavy", "SXIR_TIME_LIMIT="+bad); err == nil {
			t.Errorf("SXIR_TIME_LIMIT=%s was accepted: %s", bad, out)
		}
	}
}
