//go:build sxir_reference_vm_frame_reset

package vm

import (
	"fmt"
	"reflect"
)

// The reference build clears the whole frame that runs a Flow body when the frame is released and
// when a run takes it, and checks at each release that clearing what the run of its body set
// (resetByUse) would have left the frame zero.
const frameResetByUse = false

// release returns the frame to zero, so that it keeps neither the registers nor the result of its
// run, after checking that resetByUse would.
func (f *flowFrame) release() {
	g := *f
	g.resetByUse()
	if !reflect.ValueOf(g).IsZero() {
		panic(fmt.Sprintf("internal error: vm: a frame of a body using banks %010b is not zero after its reset by use", f.run.xf.mask))
	}
	*f = flowFrame{}
}
