//go:build sxir_frame_poison

package state

import (
	"strings"
	"testing"

	"syntaxir.dev/sxir/internal/runtime/program"
	valueimpl "syntaxir.dev/sxir/pkg/runtime/value/impl"
)

// TestFramePoisonCatchesUseAfterRewind holds the poisoning build to what it is for: every use of a
// capture frame given back, and every value read out of one, fails the parse.
func TestFramePoisonCatchesUseAfterRewind(t *testing.T) {
	t.Parallel()
	expect := func(t *testing.T, want string, f func()) {
		t.Helper()
		defer func() {
			t.Helper()
			r := recover()
			if s, _ := r.(string); !strings.Contains(s, want) {
				t.Fatalf("got %v, want a panic with %q", r, want)
			}
		}()
		f()
	}
	given := func() (*Parser, *Frame) {
		p := &Parser{}
		p.Frame = p.slotFrame(1)
		m := p.FrameTop()
		f := p.slotFrame(2)
		f.Vals[0] = new(valueimpl.Node)
		p.RewindFrames(m)
		return p, f
	}
	t.Run("the slots are poisoned", func(t *testing.T) {
		_, f := given()
		if f.Vals[0] != PoisonNode || f.Vals[1] != PoisonNode {
			t.Fatal("the slots of a frame given back are not poisoned")
		}
	})
	const dead = "used after it was given back"
	t.Run("a capture", func(t *testing.T) {
		p, f := given()
		p.Frame = f
		expect(t, dead, func() { p.SetCapture(0, nil) })
	})
	t.Run("an undo", func(t *testing.T) {
		p, f := given()
		p.Trail = append(p.Trail, Undo{F: f})
		expect(t, dead, func() { p.UndoCaptures(0) })
	})
	t.Run("an attachment", func(t *testing.T) {
		p, f := given()
		expect(t, dead, func() { p.AttachCaptures(nil, program.ScopeOf([]string{"a", "b"}), f, 0, 0, false) })
	})
	t.Run("an action", func(t *testing.T) {
		p, f := given()
		expect(t, dead, func() { p.ActionResult(&EvalCtx{P: p, Frame: f}, nil, "") })
	})
	t.Run("a carried outcome", func(t *testing.T) {
		p, f := given()
		p.KeepCarry(p.Mark(), OperatorsRuleAttempt{Frame: f}, p.NewestMissing())
		if CarryShadow {
			return // the reference build takes no carry
		}
		expect(t, dead, func() { p.TakeCarry(p.NewestMissing()) })
	})
	t.Run("a value read out of a frame given back", func(t *testing.T) {
		p, f := given()
		p.Frame.Vals[0] = f.Vals[0]
		expect(t, "holds a value of a frame given back", func() { LiveFrame(p.Frame) })
	})
	t.Run("a rewind above the top", func(t *testing.T) {
		p := &Parser{}
		p.slotFrame(1)
		m := p.FrameTop()
		p.RewindFrames(FrameMark{})
		expect(t, "above the top", func() { p.RewindFrames(m) })
	})
}
