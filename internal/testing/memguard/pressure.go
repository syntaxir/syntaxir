package main

import (
	"fmt"
	"time"
)

// machineState is one readout of the machine's memory (machine, per system).
type machineState struct {
	swapTotal, swapUsed uint64
	// level is the kernel's memory pressure level on macOS (kern.memorystatus_vm_pressure_level: 1
	// normal, 2 warning, 4 critical); 0 where the system reports none (Linux).
	level uint32
	// availPct is the memory that the kernel counts available, in percent of the machine's: free memory
	// and memory it can reclaim without paging out (kern.memorystatus_level on macOS, MemAvailable over
	// MemTotal on Linux).
	availPct int
}

// levelCritical is the critical memory pressure level of macOS.
const levelCritical = 4

// swapWindow is the span over which the pressure rule measures the rate at which swap grows.
const swapWindow = time.Minute

// pressureRule is when the machine is under memory pressure: the kernel reports the critical level at
// two readouts in a row, or the available memory is below availPct at two readouts in a row while swap
// grows by swapBytes or more within swapWindow, so that the machine is paging memory out because it
// lacks room. Used swap alone is no pressure: macOS keeps swap allocated long after the pressure that
// grew it has ended, and swaps idle pages out slowly on a machine with room to spare.
type pressureRule struct {
	availPct  int
	swapBytes uint64
}

type swapSample struct {
	at   time.Time
	used uint64
}

// pressure applies the rule to the readouts of one watch, in order. It reads nothing from the host: the
// watch passes each readout with its time.
type pressure struct {
	rule          pressureRule
	critical, low int
	// The swap use of the readouts within swapWindow of the last one, oldest first.
	window []swapSample
}

// pressureReading is the outcome of one readout: whether the machine is under pressure, why, and the
// readouts behind the decision.
type pressureReading struct {
	stop        bool
	why         string
	m           machineState
	swapGrowth  uint64
	windowSpan  time.Duration
	critical    int
	lowReadings int
}

func (p *pressure) observe(at time.Time, m machineState) pressureReading {
	if m.level >= levelCritical {
		p.critical++
	} else {
		p.critical = 0
	}
	if m.availPct < p.rule.availPct {
		p.low++
	} else {
		p.low = 0
	}
	p.window = append(p.window, swapSample{at, m.swapUsed})
	i := 0
	for i < len(p.window)-1 && at.Sub(p.window[i].at) > swapWindow {
		i++
	}
	p.window = p.window[i:]
	first := p.window[0]
	var growth uint64
	if m.swapUsed > first.used {
		growth = m.swapUsed - first.used
	}
	r := pressureReading{m: m, swapGrowth: growth, windowSpan: at.Sub(first.at), critical: p.critical, lowReadings: p.low}
	switch {
	case p.critical >= 2:
		r.stop, r.why = true, "the kernel reports critical memory pressure"
	case p.low >= 2 && growth >= p.rule.swapBytes:
		r.stop, r.why = true, fmt.Sprintf("available memory is below %d%% and swap grew %s GB in %s", p.rule.availPct, gb(growth), r.windowSpan.Round(time.Second))
	}
	return r
}

// readouts describes the readouts behind the decision, for the stop's report and events.log.
func (r pressureReading) readouts() string {
	level := "none"
	switch {
	case r.m.level >= levelCritical:
		level = "critical"
	case r.m.level >= 2:
		level = "warning"
	case r.m.level >= 1:
		level = "normal"
	}
	return fmt.Sprintf("kernel level %s (%d readouts critical in a row), available %d%% (%d readouts low in a row), swap grew %s GB in the last %s, swap used %s of %s GB",
		level, r.critical, r.m.availPct, r.lowReadings, gb(r.swapGrowth), r.windowSpan.Round(time.Second), gb(r.m.swapUsed), gb(r.m.swapTotal))
}
