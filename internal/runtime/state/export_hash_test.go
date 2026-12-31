package state

import "sync"

// SetHashSecret makes the hashes of keys depend on a secret with these numbers instead of that of the
// process, and returns a function that takes it back.
func SetHashSecret(point, a, b, c uint64) (restore func()) {
	old := processSecret
	processSecret = sync.OnceValue(func() *hashSecret { return &hashSecret{point, a, b, c} })
	return func() { processSecret = old }
}
