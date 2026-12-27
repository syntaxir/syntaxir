package state

import (
	"context"
	"errors"
	"math"
	"unicode/utf8"

	"syntaxir.dev/sxir/internal/runtime/limits"
	"syntaxir.dev/sxir/pkg/runtime"
	"syntaxir.dev/sxir/pkg/runtime/input"
	"syntaxir.dev/sxir/pkg/runtime/instrument"
)

// BudgetCheckInterval is the number of compute units between two observations of cancellation.
const BudgetCheckInterval = uint64(256)

// BudgetControl is private state for a single parser invocation: the counter of its compute units,
// which it checks against the limit and between which it observes the context and the memory limit.
type BudgetControl struct {
	Ctx    context.Context
	Limits runtime.Limits

	// Used is the count of compute units so far; SinceCheck is the part of it since the last
	// observation of cancellation.
	Used       uint64
	SinceCheck uint64

	// Adaptive is set for a stream whose budget is the default: the budget follows the furthest
	// position the parser has demanded from the stream (Demand).
	Adaptive bool
	// Lazy, when not nil, counts the input of a parse whose default budget is that of a lower bound of
	// its length (LazyBound): the check that finds the units past the limit counts the input once, sets
	// the default budget of the count and compares again, so that the decision and the LimitError are
	// those of the exact budget (resolveLazy).
	Lazy func() uint64
	// PassDefault is set for a parse whose compute limit is the default, which caps each pass on its
	// own (spec/runtime/parsing.md#strict-first-recovery): the limit is PassBase, the units that
	// the passes before the current one spent, plus the default of the current pass, and Demand and
	// resolveLazy keep that base. An explicit limit caps the sum of the passes, with PassDefault
	// clear.
	PassDefault bool
	PassBase    uint64
	// PassDoc is the part of Doc that the passes before the current one reserved: the Document units
	// in PassBase, which raised the limit without leaving the current pass less room (AddPass).
	PassDoc uint64

	// Doc is the part of Used that only a Document parse reserves: its work on pending edits, entries,
	// reused values and runs is not an event, so it is no part of the count against any Compute
	// limit, the default or an explicit one (ChargeDoc, FreeBegin). Those units still advance
	// SinceCheck, so that the polls for cancellation and memory keep their cadence inside Document
	// work: a poll is a check, not a charge.
	Doc uint64
	// freeing is set between FreeBegin and FreeEnd; freed holds the limit that FreeBegin lifted.
	freeing  bool
	freed    uint64
	freeMark uint64 // Used when the open region began

	// memoryCounts are the memory the control counts itself; retained is the history a Document
	// retains outside its memo table when its parse starts (SetRetained). The memory check adds the
	// counters of the parser attached by AttachMemory (MemoryUsed).
	memoryCounts
	// shared is the memory of a strict pass that what the recovery pass takes from it keeps reachable,
	// besides the table of its memo entries and the checkpoint itself, which are counted by their own
	// sizes: in a batch parse and a stream the keys of the entries (Parser.TakeStrictEntries), and
	// sharedValues, the storage of the values of the strict pass, when an entry or the checkpoint holds
	// one (Parser.TakeCheckpoint); in a Document the keys and the values of its strict memo
	// (HoldPassStorage).
	shared, sharedValues uint64
	// memSeen is the memory count at the previous memory check (memoryCheck).
	memSeen uint64
	// release, when not nil, releases cached storage that the parse may drop before it reports a
	// memory stop (SetRelease): the recovery memo of a Document during its strict pass.
	release func()
	memP    *Parser
	// hotP is the parser whose profile names the hotspot of an exceeded compute limit.
	hotP *Parser

	// Pass is the pass of the parse that the control counts, which a LimitError of an exceeded
	// compute limit names. recovering is set once the recovery pass of the parse has started, and
	// strictUnits then holds the units of its strict pass (StartRecoveryPass).
	Pass        instrument.Pass
	recovering  bool
	strictUnits uint64
}

// Units returns the compute units that the control has counted, what a Compute limit counts (as
// LimitError.Used does): Used without the Document work Doc.
func (c *BudgetControl) Units() uint64 { return c.Used - c.Doc }

// StartRecoveryPass marks the start of the recovery pass of the parse whose units c counts, which
// the pass p labels (instrument.PassRecovery, unless a test swaps the passes): the units so far are
// those of the strict pass, and those that follow are the recovery pass's. The count goes on, as one
// Compute limit covers both passes. It is safe on a nil receiver.
func (c *BudgetControl) StartRecoveryPass(p instrument.Pass) {
	if c == nil {
		return
	}
	c.strictUnits, c.Pass, c.recovering = c.Units(), p, true
}

// LabelPass returns the pass that the observation of a parse names for the pass p: p itself, unless
// a test swaps the passes (mut is PassSwapped).
func LabelPass(mut int, p instrument.Pass) instrument.Pass {
	if mut == PassSwapped {
		return instrument.PassRecovery - p
	}
	return p
}

// ReportPasses is Report, as the driver of the passes calls it: under the setting mut of the tests
// (Tuning.PassMut) it swaps the units of the passes or reports all of them as strict.
func (c *BudgetControl) ReportPasses(out *runtime.ComputeReport, mut int) {
	c.Report(out)
	switch mut {
	case PassSwapped:
		out.StrictUnits, out.RecoveryUnits = out.RecoveryUnits, out.StrictUnits
	case PassReportAllStrict:
		out.StrictUnits, out.RecoveryUnits = out.Units, 0
	}
}

// Report stores in out the units that c has counted, in total and by pass: before the start of the
// recovery pass every unit is the strict pass's (StartRecoveryPass). A nil control, which a parse
// rejected before it starts has, reports zeros.
func (c *BudgetControl) Report(out *runtime.ComputeReport) {
	if c == nil {
		*out = runtime.ComputeReport{}
		return
	}
	units := c.Units()
	if !c.recovering {
		*out = runtime.ComputeReport{Units: units, StrictUnits: units}
		return
	}
	*out = runtime.ComputeReport{Units: units, StrictUnits: c.strictUnits, RecoveryUnits: units - c.strictUnits}
}

// ResolveLimits returns the limits a parse runs under for an input of n units of its position
// unit: a zero Compute selects the default (limits.DefaultBudget), and Unlimited disables the
// budget, which the result leaves zero. An Input of zero, Unlimited or above limits.MaxInput is
// limits.MaxInput. A stream does not know n: its default starts at the floor
// and grows with the furthest position the parser demands (BudgetControl.Demand), which adaptive reports. The reference
// build has no controls to charge, so no default applies there.
func ResolveLimits(l runtime.Limits, n uint64, stream bool) (resolved runtime.Limits, adaptive bool) {
	l.Input = ResolveInput(l.Input)
	if l.Memory == runtime.Unlimited {
		l.Memory = 0 // the default of Memory is Unlimited
	}
	switch l.Compute {
	case runtime.Unlimited:
		l.Compute = 0
	case 0:
		switch {
		case !BudgetControlsEnabled:
		case stream:
			l.Compute, adaptive = limits.DefaultBudgetFloor, true
		default:
			l.Compute = limits.DefaultBudget(n)
		}
	}
	return l, adaptive
}

// ResolveInput returns the Input limit a parse runs under for an Input option of n: limits.MaxInput,
// the default and the longest input of any parse, for zero, Unlimited and any n above it.
func ResolveInput(n uint64) uint64 {
	if n == 0 || n > limits.MaxInput {
		return limits.MaxInput
	}
	return n
}

// Demand raises the default budget of a stream to that of n units, where n is the number of
// units up to the furthest position the parser has asked the stream for. The number depends on the
// input and the grammar only, not on how the reader chunks the input. It does nothing for any
// other budget, and on a nil receiver; the budget never shrinks.
func (c *BudgetControl) Demand(n int) {
	if c == nil || !c.Adaptive || n <= 0 {
		return
	}
	if b := c.passesBudget(limits.DefaultBudget(uint64(n))); b > c.Limits.Compute {
		c.Limits.Compute = b
	}
}

// NewBudgetControl returns nil when neither cancellation nor a finite compute budget or memory
// limit is active. A nil context is equivalent to context.Background. A context that can never be
// canceled (Done is nil) is never polled.
func NewBudgetControl(ctx context.Context, limits runtime.Limits) *BudgetControl {
	if ctx != nil && ctx.Done() == nil {
		ctx = nil
	}
	if ctx == nil && limits.Compute == 0 && limits.Memory == 0 {
		return nil
	}
	return &BudgetControl{Ctx: ctx, Limits: limits}
}

// NewReportControl returns a control with no context and the limits limits, which hold no compute or
// memory bound: the control of a parse that only counts its units (ParseOptions.ComputeReport).
func NewReportControl(limits runtime.Limits) *BudgetControl { return &BudgetControl{Limits: limits} }

// ContextPanic attributes a panic to caller-owned context code rather than VM
// execution. Parse boundaries re-raise its original value after cleanup.
type ContextPanic struct{ Value any }

// BuildCancelled is the error of a build, made for a parse on first use, that the parse's
// context ended: Err is the context's error, which the parse reports.
type BuildCancelled struct{ Err error }

func (e BuildCancelled) Error() string { return e.Err.Error() }

func contextErr(ctx context.Context) error {
	defer func() {
		if x := recover(); x != nil {
			switch x.(type) {
			case Fatal, ContextPanic:
				panic(x) // preserve engine interruption and an already attributed panic
			default:
				panic(ContextPanic{Value: x})
			}
		}
	}()
	return ctx.Err()
}

// Check observes cancellation, then the memory limit, whatever the units counted since they were
// last observed, as the check at the end of a parse and the engine's explicit checkpoints do. An
// observation that finds neither starts the interval of Charge's polls again. It is safe on a nil
// receiver.
func (c *BudgetControl) Check() {
	if c == nil {
		return
	}
	if c.Ctx != nil {
		if err := contextErr(c.Ctx); err != nil {
			panic(Fatal{Err: err})
		}
	}
	if c.Limits.Memory != 0 {
		c.checkMemory()
	}
	c.SinceCheck = 0
}

// Charge counts n compute units: the units of logical events that have happened, or of a sized
// event whose size is known and whose work follows (spec/runtime/parsing.md#compute-units). It is a
// check (spec/runtime/parsing.md#checks-and-interruptions): it then compares the counter with the
// limit, and observes the context once BudgetCheckInterval units have been counted since it was
// last observed. A counter above the limit stops the parse with a LimitError whose Used is the
// counter, which may exceed the limit by the units of this charge; the units are never taken back.
// It is safe on a nil receiver.
func (c *BudgetControl) Charge(n uint64) {
	if c == nil {
		return
	}
	logCharge(c, n)
	c.Used = limits.SaturatingAdd(c.Used, n)
	c.SinceCheck = limits.SaturatingAdd(c.SinceCheck, n)
	if c.SinceCheck >= BudgetCheckInterval || c.Limits.Compute != 0 && c.Used > c.Limits.Compute {
		c.chargeSlow()
	}
}

// noFree is the mark that FreeBegin returns when it opens no region.
const noFree = ^uint64(0)

// ChargeDoc reserves n units of work that only a Document parse does, as Charge does, and leaves
// them out of the count against the limit, whichever limit it is: the limit rises by n first, so the
// units leave the room that counted work has. An unlimited control has no limit to raise. The units
// are in Used and advance SinceCheck, so cancellation and memory are polled as for any work, and are
// in Doc, which LimitError leaves out. It is safe on a nil receiver.
func (c *BudgetControl) ChargeDoc(n uint64) {
	if c == nil {
		return
	}
	if !c.freeing {
		c.Doc += n
		if c.Limits.Compute != 0 {
			c.Limits.Compute = limits.SaturatingAdd(c.Limits.Compute, n)
		}
	}
	c.Charge(n)
}

// FreeBegin opens a region in which every reservation is work that only a Document parse does, as
// ChargeDoc reserves it, and returns the mark for FreeEnd. The region ends the work it covers before
// any counted work starts. It lifts the limit until FreeEnd; in a region it opens none and returns
// noFree. It is safe on a nil receiver.
func (c *BudgetControl) FreeBegin() uint64 {
	if c == nil || c.freeing {
		return noFree
	}
	c.freeing, c.freed, c.Limits.Compute = true, c.Limits.Compute, 0
	c.freeMark = c.Used
	return c.Used
}

// FreeEnd ends the region that FreeBegin opened (mark is what it returned, noFree if it opened none):
// the units reserved since the region began, or resumed after FreeHold, are Document units, and the
// limit is what it was plus them, or none if it was none.
func (c *BudgetControl) FreeEnd(mark uint64) {
	if mark == noFree || !c.freeing {
		return
	}
	n := c.Used - c.freeMark
	c.Doc += n
	c.Limits.Compute, c.freeing = c.freed, false
	if c.freed != 0 {
		c.Limits.Compute = limits.SaturatingAdd(c.freed, n)
	}
}

// FreeHold ends the open region for work that counts, and reports whether there was one; FreeResume
// opens it again. The FreeEnd of the region that was held takes the work from the resume on.
func (c *BudgetControl) FreeHold() bool {
	if c == nil || !c.freeing {
		return false
	}
	c.FreeEnd(c.freeMark)
	return true
}

// FreeResume opens again the region that FreeHold ended, if it ended one.
func (c *BudgetControl) FreeResume(held bool) {
	if held {
		c.FreeBegin()
	}
}

// chargeSlow is the check of Charge when the counter has reached a poll or exceeds the limit, kept
// out of line so that the counting every event makes stays small. At a poll, once
// BudgetCheckInterval units have been counted since the last observation, it observes the context
// and then the memory limit; it compares the compute limit last, so that a canceled invocation or an
// exceeded memory limit that the check observes wins over an exceeded compute limit
// (spec/runtime/parsing.md#checks-and-interruptions).
func (c *BudgetControl) chargeSlow() {
	if c.SinceCheck >= BudgetCheckInterval {
		c.Check()
	}
	if c.Limits.Compute != 0 && c.Used > c.Limits.Compute && c.Lazy != nil {
		c.resolveLazy()
	}
	if c.Limits.Compute != 0 && c.Used > c.Limits.Compute {
		panic(Fatal{Err: &runtime.LimitError{
			Kind: runtime.LimitCompute, Limit: c.Limits.Compute - c.unreported(),
			Used: c.Used - c.unreported(), Hotspot: c.hotspot(), Pass: c.Pass,
		}})
	}
}

// unreported returns the units of Used and Limits.Compute that a LimitError leaves out: the Document
// units, and under the default limit, which is that of the pass, what the passes before it spent
// (PassBase, which includes their Document units PassDoc). An explicit limit caps the sum of the
// passes, and PassBase is 0.
func (c *BudgetControl) unreported() uint64 { return c.Doc + (c.PassBase - c.PassDoc) }

// resolveLazy counts the input of a parse whose default budget is that of a lower bound of its length
// and sets the default budget of the count. The budget does not decrease with the length, so the
// budget of the bound is at most the exact one: a parse within it is within the exact one. Counting is
// no event: it counts no unit.
func (c *BudgetControl) resolveLazy() {
	count := c.Lazy
	c.Lazy = nil
	c.Limits.Compute = max(c.Limits.Compute, c.passesBudget(limits.DefaultBudget(count())))
}

// passesBudget returns the default compute limit of the current pass when it has the default b: the
// units of the passes before it (PassBase) plus b.
func (c *BudgetControl) passesBudget(b uint64) uint64 {
	if b > math.MaxUint64-1-c.PassBase {
		return math.MaxUint64 - 1
	}
	return c.PassBase + b
}

// AddPass starts the compute limit of a further pass, the recovery pass, which reads the same input:
// an explicit limit caps the sum of the passes and stays as it is, and under the default the new
// pass has a cap of its own, the default of the input past the units spent so far. The Document
// units of the earlier passes (Doc) raised their limit by what they reserved, so they are no part
// of the default of a pass. With cumulative, the mutant of the tests, the new pass has instead what
// the earlier passes left of their defaults as well. It is safe on a nil receiver.
func (c *BudgetControl) AddPass(cumulative bool) {
	if c == nil || !c.PassDefault {
		return
	}
	one := c.Limits.Compute - c.PassBase - (c.Doc - c.PassDoc)
	if cumulative {
		c.PassBase = c.Limits.Compute
	} else {
		c.PassBase = c.Used
	}
	c.PassDoc = c.Doc
	c.Limits.Compute = c.passesBudget(one)
}

// LazyBound returns a lower bound of the code points of an input of n bytes of UTF-8, ⌈n/4⌉ since a
// character has at most four bytes, and reports whether its default budget can be smaller than that
// of the count: an input of at most 1,024 bytes, or one whose bound and byte length give the same
// budget, has the budget of its count whatever it is, and needs no count.
func LazyBound(n uint64) (uint64, bool) {
	if n <= limits.DefaultBudgetFloor/limits.DefaultBudgetPerUnit {
		return n, false
	}
	lower := (n + utf8.UTFMax - 1) / utf8.UTFMax
	return lower, limits.DefaultBudget(lower) != limits.DefaultBudget(n)
}

// hotspot returns the hotspot of the profile that records the parse the control belongs to, or the
// empty string without one (Parser.Hotspot). It runs only when a limit is exceeded.
func (c *BudgetControl) hotspot() string {
	if c.hotP == nil {
		return ""
	}
	return c.hotP.Hotspot()
}

// InputUnits returns the length of s in units of the position unit. Below the size at which the
// default budget leaves its floor the byte length stands in for the count of code points, which it
// bounds from above.
func InputUnits(s string, unit input.PositionUnit) uint64 {
	if unit == input.Bytes || len(s) <= limits.DefaultBudgetFloor/limits.DefaultBudgetPerUnit {
		return uint64(len(s))
	}
	return uint64(utf8.RuneCountInString(s))
}

// ErrNoControls is returned in the reference build when a context or a finite limit is requested.
var ErrNoControls = errors.New("budget controls are unavailable in the reference build")

// CheckInput rejects an input of s that is longer than the resolved Input limit of l, in the position
// unit. The check is O(1) unless the byte length passes the limit in CodePoints, where the exact
// count decides: the byte length bounds the count from above. An input in CodePoints whose UTF-8 is
// longer than the longest input of any parse (limits.MaxInput) is rejected before it is counted, with
// an error that names the encoding: offsets into the input are int32, as positions are.
func CheckInput(l runtime.Limits, s string, unit input.PositionUnit) error {
	n := uint64(len(s))
	if n > limits.MaxInput && unit == input.CodePoints {
		return &runtime.LimitError{Kind: runtime.LimitInput, Limit: limits.MaxInput, Requested: n, Encoding: "UTF-8"}
	}
	if n > l.Input && unit == input.CodePoints {
		n = uint64(utf8.RuneCountInString(s))
	}
	return CheckInputUnits(l, n)
}

// CheckInputUnits rejects an input of n units that is longer than the resolved Input limit of l
// (ResolveLimits), which is at most limits.MaxInput.
func CheckInputUnits(l runtime.Limits, n uint64) error {
	if l.Input < limits.MaxInput && !BudgetControlsEnabled {
		// The reference build exists only for measurement, so it refuses any Input limit below
		// the longest input, which it still checks.
		return ErrNoControls
	}
	if n > l.Input {
		return &runtime.LimitError{Kind: runtime.LimitInput, Limit: l.Input, Requested: n}
	}
	return nil
}
