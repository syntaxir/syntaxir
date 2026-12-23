package main

import (
	"strings"
	"testing"
	"time"
)

// The pressure rule decides from injected readouts alone, so its verdicts are the same on every host.
func TestPressureRule(t *testing.T) {
	const gb = uint64(1) << 30
	rule := pressureRule{availPct: 10, swapBytes: 1 * gb}
	t0 := time.Unix(1_800_000_000, 0)
	type readout struct {
		after time.Duration
		m     machineState
	}
	swap := func(usedGB float64) uint64 { return uint64(usedGB * float64(gb)) }
	cases := []struct {
		name     string
		readouts []readout
		stop     bool
		why      string
	}{
		{
			// The machine of the stopped golang/print runs: swap nearly full and grown by 4 GB since the
			// job started, the kernel at its warning level, but more than half of the memory available.
			name: "high swap, low pressure",
			readouts: []readout{
				{0, machineState{swapTotal: swap(25.6), swapUsed: swap(20.1), level: 2, availPct: 55}},
				{20 * time.Minute, machineState{swapTotal: swap(25.6), swapUsed: swap(22.3), level: 2, availPct: 54}},
				{40 * time.Minute, machineState{swapTotal: swap(25.6), swapUsed: swap(24.2), level: 2, availPct: 55}},
				{40*time.Minute + time.Second, machineState{swapTotal: swap(25.6), swapUsed: swap(24.5), level: 2, availPct: 55}},
			},
		},
		{
			name: "swap growing fast with memory available",
			readouts: []readout{
				{0, machineState{swapUsed: swap(1), level: 2, availPct: 40}},
				{time.Second, machineState{swapUsed: swap(4), level: 2, availPct: 40}},
				{2 * time.Second, machineState{swapUsed: swap(8), level: 2, availPct: 40}},
			},
		},
		{
			name: "critical twice in a row",
			readouts: []readout{
				{0, machineState{level: 4, availPct: 50}},
				{time.Second, machineState{level: 4, availPct: 50}},
			},
			stop: true, why: "the kernel reports critical memory pressure",
		},
		{
			name: "critical once, then warning",
			readouts: []readout{
				{0, machineState{level: 4, availPct: 50}},
				{time.Second, machineState{level: 2, availPct: 50}},
				{2 * time.Second, machineState{level: 4, availPct: 50}},
			},
		},
		{
			name: "low available memory while swap grows fast",
			readouts: []readout{
				{0, machineState{swapUsed: swap(10), level: 2, availPct: 6}},
				{30 * time.Second, machineState{swapUsed: swap(10.5), level: 2, availPct: 5}},
				{40 * time.Second, machineState{swapUsed: swap(11.25), level: 2, availPct: 4}},
			},
			stop: true, why: "available memory is below 10% and swap grew 1.25 GB in 40s",
		},
		{
			name: "low available memory once while swap grows fast",
			readouts: []readout{
				{0, machineState{swapUsed: swap(10), level: 2, availPct: 30}},
				{time.Second, machineState{swapUsed: swap(12), level: 2, availPct: 5}},
			},
		},
		{
			name: "low available memory without swapping",
			readouts: []readout{
				{0, machineState{swapUsed: swap(10), level: 2, availPct: 5}},
				{time.Second, machineState{swapUsed: swap(10), level: 2, availPct: 5}},
				{2 * time.Second, machineState{swapUsed: swap(10.2), level: 2, availPct: 4}},
			},
		},
		{
			// The growth counts within the last minute only: 2 GB over three minutes is a slow rate.
			name: "low available memory while swap grows slowly",
			readouts: []readout{
				{0, machineState{swapUsed: swap(10), availPct: 5}},
				{time.Minute, machineState{swapUsed: swap(10.6), availPct: 5}},
				{2 * time.Minute, machineState{swapUsed: swap(11.3), availPct: 5}},
				{3 * time.Minute, machineState{swapUsed: swap(12), availPct: 5}},
			},
		},
		{
			// A watch stalled for 90 s between polls keeps the readout before the gap as its baseline: 3 GB
			// in 90 s is twice the rate of 1 GB a minute.
			name: "a poll gap over a minute while swap grows fast",
			readouts: []readout{
				{0, machineState{swapUsed: swap(10), availPct: 5}},
				{90 * time.Second, machineState{swapUsed: swap(13), availPct: 5}},
			},
			stop: true, why: "available memory is below 10% and swap grew 3.00 GB in 1m30s",
		},
		{
			// Over a gap of five minutes, 3 GB is 0.6 GB a minute: slower than the rule's rate.
			name: "a poll gap of minutes while swap grows slowly",
			readouts: []readout{
				{0, machineState{swapUsed: swap(10), availPct: 5}},
				{5 * time.Minute, machineState{swapUsed: swap(13), availPct: 5}},
			},
		},
		{
			// The baseline is the last readout at least a minute old, so the rate stays measured over a
			// minute or more while the polls go on.
			name: "the baseline moves with the polls",
			readouts: []readout{
				{0, machineState{swapUsed: swap(10), availPct: 5}},
				{30 * time.Second, machineState{swapUsed: swap(10.2), availPct: 5}},
				{60 * time.Second, machineState{swapUsed: swap(10.4), availPct: 5}},
				{90 * time.Second, machineState{swapUsed: swap(10.6), availPct: 5}},
				{120 * time.Second, machineState{swapUsed: swap(11.5), availPct: 5}},
			},
			stop: true, why: "available memory is below 10% and swap grew 1.10 GB in 1m0s",
		},
		{
			// A readout with enough memory resets the count: the stop needs two fresh low readouts.
			name: "a reset between low readouts",
			readouts: []readout{
				{0, machineState{swapUsed: swap(10), availPct: 5}},
				{time.Second, machineState{swapUsed: swap(11), availPct: 30}},
				{2 * time.Second, machineState{swapUsed: swap(12), availPct: 5}},
				{3 * time.Second, machineState{swapUsed: swap(13), availPct: 5}},
			},
			stop: true, why: "available memory is below 10% and swap grew 3.00 GB in 3s",
		},
		{
			name: "low, enough, low",
			readouts: []readout{
				{0, machineState{swapUsed: swap(10), availPct: 5}},
				{time.Second, machineState{swapUsed: swap(11), availPct: 30}},
				{2 * time.Second, machineState{swapUsed: swap(12), availPct: 5}},
			},
		},
		{
			// Swap that the system frees counts as no growth.
			name: "low available memory while swap shrinks",
			readouts: []readout{
				{0, machineState{swapUsed: swap(12), availPct: 5}},
				{time.Second, machineState{swapUsed: swap(9), availPct: 5}},
			},
		},
	}
	for _, c := range cases {
		p := pressure{rule: rule}
		var r pressureReading
		for i, ro := range c.readouts {
			r = p.observe(t0.Add(ro.after), ro.m)
			if r.stop && i < len(c.readouts)-1 {
				t.Errorf("%s: stopped at readout %d of %d: %s (%s)", c.name, i+1, len(c.readouts), r.why, r.readouts())
				break
			}
		}
		if r.stop != c.stop || r.why != c.why {
			t.Errorf("%s: stop=%v why %q, want stop=%v why %q (%s)", c.name, r.stop, r.why, c.stop, c.why, r.readouts())
		}
	}
}

// The readouts that a stop reports name the level, the available memory and the swap rate, so that a stop
// in events.log explains itself.
func TestPressureReadouts(t *testing.T) {
	const gb = uint64(1) << 30
	p := pressure{rule: pressureRule{availPct: 10, swapBytes: gb}}
	t0 := time.Unix(1_800_000_000, 0)
	p.observe(t0, machineState{swapTotal: 8 * gb, swapUsed: 2 * gb, level: 4, availPct: 3})
	r := p.observe(t0.Add(30*time.Second), machineState{swapTotal: 8 * gb, swapUsed: 3 * gb, level: 4, availPct: 3})
	want := "kernel level critical (2 readouts critical in a row), available 3% (2 readouts low in a row), swap grew 1.00 GB in the last 30s, swap used 3.00 of 8.00 GB"
	if got := r.readouts(); got != want {
		t.Errorf("readouts %q, want %q", got, want)
	}
	for _, c := range []struct {
		level uint32
		name  string
	}{{0, "kernel level none"}, {1, "kernel level normal"}, {2, "kernel level warning"}} {
		r := (&pressure{rule: p.rule}).observe(t0, machineState{level: c.level, availPct: 50})
		if !strings.HasPrefix(r.readouts(), c.name+" ") {
			t.Errorf("level %d: readouts %q, want them to start with %q", c.level, r.readouts(), c.name)
		}
	}
}
