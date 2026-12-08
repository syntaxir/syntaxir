//go:build sxir_frame_poison

package print_test

// framesPoisoned reports that the tests run in the poisoning build sxir_frame_poison, which the
// generated programs they build inherit through GOFLAGS: the library then keeps every capture frame
// it hands out, so a check that the memory a parse retains stays bounded does not hold there.
const framesPoisoned = true
