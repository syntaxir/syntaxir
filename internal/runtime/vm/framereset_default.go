//go:build !sxir_reference_vm_frame_reset

package vm

// frameResetByUse reports that a frame of the iterative model that runs a Flow body is returned to
// zero by clearing what a run of its body sets only (flowFrame.release), and that a new run of a
// frame from the pool sets only what it starts with. The selection happens at build time.
const frameResetByUse = true

// release returns the frame to zero, so that it keeps neither the registers nor the result of its
// run, by clearing what the run of its body set (resetByUse).
func (f *flowFrame) release() { f.resetByUse() }
