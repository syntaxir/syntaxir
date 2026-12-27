package state

import (
	"syntaxir.dev/sxir/pkg/runtime"
	"syntaxir.dev/sxir/pkg/runtime/input"
)

// The passes of a parse with recovery enabled (spec/runtime/parsing.md#recovery-passes): the
// strict pass, the parse with recovery off, and, when it fails with a syntax error, the recovery
// pass, the parse with recovery on, from fresh state over the same input and under the same budget
// control. The engine's driver runs them; these are the pieces of the run-time state that it moves
// from one pass to the other.

// RecoveryEnabled reports whether a parse of prog from the start rule start with the options o has
// recovery enabled, which is when its strict pass can differ from its recovery pass: its options do
// not turn recovery off, and the start rule reaches a #recover whose expression can fail by the
// analysis of the recovery program that the parse runs. Without insertion (a zero MissingTokens
// limit) that is the program without insertion (program.Rule.Recovers); with a positive limit it is
// the insertion program (program.Rule.RecoversIns), and a #missing that the rule reaches enables
// recovery too (program.Rule.Missing).
// A program loaded from a compiled grammar lists no rules; there it holds for the whole module,
// with a #recover that can recover (program.Program.HasRecover) or a #missing anywhere. A parse with
// recovery enabled runs a strict pass first and the recovery pass only after a failed strict pass.
// Any other parse is its own pass.
func RecoveryEnabled(o ParseOptions, prog *SharedProgram, start string) bool {
	if o.NoRecovery {
		return false
	}
	if r := prog.ByName[start]; r != nil {
		if o.MissingTokens > 0 {
			return r.RecoversIns || r.Missing
		}
		if o.Tune.PassMut == PassRecoveryBitsJoined {
			return r.Recovers || r.RecoversIns
		}
		return r.Recovers
	}
	return prog.HasRecover || o.MissingTokens > 0 && prog.HasMissing
}

// KeepForReread makes the strict pass of a reader parse keep the units that its watermark drops
// (Input.reread), for a recovery pass that reads the input again from its start. The window of the
// strict pass stays that of the parse with recovery off; its memory count holds the kept units
// too, as long as they keep it within the limit.
func (p *Parser) KeepForReread() { p.reread, p.rereadStop = &rereadUnits{}, nil }

// rereadBytes returns the bytes of the units kept for the recovery pass (KeepForReread), which
// the memory count of the parse holds.
func (p *Parser) rereadBytes() uint64 {
	r := p.reread
	if r == nil || p.tune.PassMut == PassRereadUncounted {
		return 0
	}
	return uint64(len(r.bs)) + 4*uint64(len(r.rs))
}

// dropReread drops the units kept for the recovery pass, if the parse keeps any, when keeping them
// passes the memory limit, the limit of the parse, with used the memory count with them: the
// strict pass goes on alone, and the recovery pass that would read them again stops for memory
// before it starts (RereadStop). The stop has the limit, the count with the units and, as its
// request, the bytes of the units: the charge that takes the count over the limit, since the
// count without them is within it when the stop is returned. Dropping them lowers the count. It
// reports whether it dropped them. It is safe on a nil receiver.
func (p *Parser) dropReread(limit, used uint64) bool {
	if p == nil || p.reread == nil || p.tune.PassMut == PassRereadUncounted {
		return false
	}
	kept := p.rereadBytes()
	p.reread = nil
	p.rereadStop = &runtime.LimitError{Kind: runtime.LimitMemory, Limit: limit, Used: used, Requested: kept}
	return true
}

// RereadStop returns, for a parse that dropped the units that it kept for its recovery pass, the
// memory stop of that pass, which a strict pass that fails with a syntax error returns in place of
// its error, labeled with the recovery pass (LimitError.Pass) by the driver of the passes; it
// returns nil for any other parse.
func (p *Parser) RereadStop() *runtime.LimitError { return p.rereadStop }

// MoveInput moves the input of p, a parser whose strict pass has ended, to q, the parser of the
// recovery pass, which reads it from its start: the input that p has decoded or read stays decoded
// and read, so a reader is not read again. The units that the strict pass of a reader parse let go
// below its floor (KeepForReread) join the window again, which then starts at the start of the
// input. The buffers of the input then belong to q, whose
// scratch keeps them for later parses when it is released (ReleaseScratch), and p keeps no input.
func (p *Parser) MoveInput(q *Parser) {
	if r := p.reread; r != nil {
		in := &p.Input
		if in.Unit == input.Bytes {
			in.Bs = append(r.bs, in.Bs[r.end-in.Base:]...)
		} else {
			in.In = append(r.rs, in.In[r.end-in.Base:]...)
		}
		in.Base, in.Floor, in.BaseLine, in.BaseCol = 0, 0, 1, 1
		in.reread, in.anchored, in.streamLines, in.TextFloor = nil, nil, nil, 0
	}
	q.Input = p.Input
	if sc := p.Scratch; sc != nil {
		sc.runes, sc.offs, sc.bytes = nil, nil, nil
	}
	p.Input = Input{}
}

// ReleasePass returns the memory that the counters of c hold for a pass that has ended, before the
// next pass starts on a parser that AttachMemory attaches: the values, errors and memo records that
// the pass built are no longer reachable. What a Document retains (SetRetained) stays counted. It
// changes no compute count: the units of the passes add up. It is safe on a nil receiver.
func (c *BudgetControl) ReleasePass() {
	if c == nil {
		return
	}
	c.memoryCounts = memoryCounts{retained: c.retained}
	c.memP = nil
}
