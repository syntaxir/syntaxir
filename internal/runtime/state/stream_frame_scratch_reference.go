//go:build sxir_reference_stream_frames

package state

// The reference build gives back no capture frame at a commit: the frames of the delivered elements
// stay taken until the start rule's call ends.
const StreamFrameScratch = false
