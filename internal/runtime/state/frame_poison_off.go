//go:build !sxir_frame_poison

package state

// FramePoison is set in the test build sxir_frame_poison, which poisons the capture frames given back
// (frame_poison_on.go).
const FramePoison = false

// frameState is empty outside the poisoning build.
type frameState struct{}

func (s *frameStack) poisonPush(int, int) *Frame { return nil }
func (s *frameStack) poisonRewind(int)           {}
func frameMisnested(int, int)                    {}

// poisonHeld poisons, in the poisoning build, the held list l, which was dropped.
func poisonHeld(*heldList) {}

// LiveFrame checks, in the poisoning build, that the frame f has not been given back.
func LiveFrame(*Frame) {}
