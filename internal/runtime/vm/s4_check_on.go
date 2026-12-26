//go:build sxir_vm_save_check

package vm

import (
	"fmt"

	"syntaxir.dev/sxir/internal/runtime/state"
)

// s4SaveCheck reports the checker build of the engine's save sets: each frame saves every state
// that a call of the reference restores, restores only those of its save set, and checks at its
// return that each of the others is what the reference would restore it to, and that a failed call
// leaves the position where it began.
const s4SaveCheck = true

// s4Saved is every state that InvokePlain saves, and the position at which the call began.
type s4Saved struct {
	pos, rec, trail, miss, depth int
	env                          *state.Env
	frame                        *state.Frame
	ftop                         state.FrameMark
	cut                          bool
}

func s4SaveAll(p *state.Parser, start int) s4Saved {
	return s4Saved{pos: start, rec: len(p.Recovered), trail: len(p.Trail), miss: p.MissingLen, depth: p.Depth, env: p.Env, frame: p.Frame, ftop: p.FrameTop(), cut: p.Cut}
}

// s4CheckSaved checks at the return of a frame of the rule r with the save set sv, whose body ended
// with ok and whose call saved the states c, that the states outside its save set are those that
// the reference restores.
func s4CheckSaved(p *state.Parser, r *state.Rule, sv saveSet, c *s4Saved, ok bool) {
	bad := func(row string, got, want any) {
		panic(fmt.Sprintf("internal error: vm: s4 save set of %s misses %s: %v, want %v", r.Name, row, got, want))
	}
	if p.Depth != c.depth {
		bad("depth", p.Depth, c.depth)
	}
	if sv&svCut == 0 && p.Cut != c.cut {
		bad("cut", p.Cut, c.cut)
	}
	if sv&svTrail == 0 && len(p.Trail) > c.trail {
		bad("trail", len(p.Trail), c.trail)
	}
	if sv&svFrameTop == 0 && p.FrameTop() != c.ftop {
		bad("frametop", p.FrameTop(), c.ftop)
	}
	if p.Frame != c.frame {
		bad("frame", p.Frame, c.frame)
	}
	if sv&svEnv == 0 && p.Env != c.env {
		bad("env", p.Env, c.env)
	}
	if !ok {
		// A failed call leaves the position where it began, whatever its save set.
		if p.Pos != c.pos {
			panic(fmt.Sprintf("internal error: vm: s4 call of %s fails at %d, not at its start %d", r.Name, p.Pos, c.pos))
		}
		if sv&svRec == 0 && len(p.Recovered) != c.rec {
			bad("rec", len(p.Recovered), c.rec)
		}
		if sv&svMissing == 0 && p.MissingLen != c.miss {
			bad("missing", p.MissingLen, c.miss)
		}
	}
}
