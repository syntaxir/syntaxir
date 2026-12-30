//go:build sxir_frame_poison

package libgo

import (
	"strings"
	"testing"

	"syntaxir.dev/sxir/pkg/runtime/value/impl"
)

// TestFramePoisonCatchesUseAfterRewind holds the poisoning build to what it is for: every use of a
// capture frame given back, every value read out of one and every mark above the top of the stack
// fails the parse. A slot that a generated parser reads directly is caught only through the value it
// returns (framePoison).
func TestFramePoisonCatchesUseAfterRewind(t *testing.T) {
	needsFrameScratch(t)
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
	given := func() (*Parser, *CaptureFrame) {
		p := &Parser{}
		p.Frame = p.NewFrame(1)
		m := p.FrameTop()
		f := p.NewFrame(2)
		f.Vals[0] = nodeOfData(new(valueimpl.NewString(nil, 0, 0, "dead", 0)))
		p.RewindFrames(m)
		return p, f
	}
	t.Run("the slots are poisoned", func(t *testing.T) {
		_, f := given()
		if f.Vals[0] != poisonNode || f.Vals[1] != poisonNode {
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
		p.Trail = append(p.Trail, undo{f: f})
		expect(t, dead, func() { p.undoCaptures(0) })
	})
	t.Run("an attachment", func(t *testing.T) {
		p, f := given()
		expect(t, dead, func() { p.AttachCaptures(nil, []string{"a", "b"}, f, 0, 0, false) })
	})
	t.Run("an action", func(t *testing.T) {
		p, f := given()
		expect(t, dead, func() { p.useCtx(ActCtx{P: p, f: f}) })
	})
	t.Run("a value read out of a frame given back", func(t *testing.T) {
		p, f := given()
		p.Frame.Vals[0] = f.Vals[0]
		expect(t, "holds a value of a frame given back", func() { p.SetCapture(0, nil) })
	})
	t.Run("a rewind above the top", func(t *testing.T) {
		p := &Parser{}
		p.NewFrame(1)
		m := p.FrameTop()
		p.RewindFrames(FrameMark{})
		expect(t, "above the top", func() { p.RewindFrames(m) })
	})
	t.Run("the live frames are untouched", func(t *testing.T) {
		p, _ := given()
		if p.Frame.Vals[0] != nil {
			t.Fatal("a rewind poisoned a frame taken before the mark")
		}
		p.SetCapture(0, nodeOfData(new(valueimpl.NewString(nil, 0, 0, "live", 0))))
		if D(p.Frame.Vals[0]).Text() != "live" {
			t.Fatal("a live frame lost its capture")
		}
	})
}
