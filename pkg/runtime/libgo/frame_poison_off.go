//go:build !sxir_frame_poison

package libgo

// framePoison is set in the test build sxir_frame_poison, which poisons the capture frames given back
// (frame_poison_on.go).
const framePoison = false

// framePoisonState is empty outside the poisoning build.
type framePoisonState struct{}

func (a *frameScratch) poisonAlloc(int, int) *CaptureFrame { return nil }
func (a *frameScratch) poisonRewind(int)                   {}
func frameMisnested(int, int)                              {}

// poisonHeld poisons, in the poisoning build, the held list l, which was dropped.
func poisonHeld(*heldList) {}

// liveFrame checks, in the poisoning build, that the frame f has not been given back.
func (p *Parser) liveFrame(*CaptureFrame) {}

func (a *tframeStack) poisonOpen(int) *TCaptureFrame { return nil }
func (a *tframeStack) poisonPop()                    {}
