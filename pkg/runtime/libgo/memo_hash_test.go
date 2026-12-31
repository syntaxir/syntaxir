package libgo

import (
	"strings"
	"testing"
)

// fixedSecret returns a secret with the point at which the chosen keys of TestKeysCannotBeChosenToCollide
// collide, and the same coefficients in every run.
func fixedSecret(point uint64) *hashSecret {
	return &hashSecret{point, 0x9e3779b97f4a7c1 % hashPrime, 0xc2b2ae3d27d4eb4 % hashPrime, 0x165667b19e3779f % hashPrime}
}

// passed returns how many entries of other keys the searches pass that place the keys in an index.
func passed(s *hashSecret, keys [][]any) (n int) {
	ix := make(memoIndex[int])
	for _, k := range keys {
		slot, _ := ix.probe(s.key(1, 0, false, k), func(*int) bool { n++; return false })
		ix[slot] = new(int)
	}
	return n
}

// chosenKeys returns q keys of each kind whose words are the coefficients of polynomials with one value
// at the point, which a text can hold once the point is known: a hash whose secret were not the point
// but its first value or its last step would give the keys of each kind one hash.
func chosenKeys(point, q int) map[string][][]any {
	keys := map[string][][]any{}
	word := func(x int) string { // the seven bytes of a word of a string
		b := make([]byte, 7)
		for i := range b {
			b[i] = byte(x >> (8 * i))
		}
		return string(b)
	}
	for i := range q {
		last := (q - i) * point
		keys["one int"] = append(keys["one int"], []any{i<<32 | last})
		keys["two ints"] = append(keys["two ints"], []any{i, last * point})
		keys["strings"] = append(keys["strings"], []any{word(i) + word(last)})
	}
	return keys
}

// TestKeysCannotBeChosenToCollide checks that searches among keys chosen to collide at one point pass
// hardly an entry under other secrets, as among keys that count up, and pass every entry before them under
// the secret with that point (the negative control).
func TestKeysCannotBeChosenToCollide(t *testing.T) {
	const point, q = 5, 1000
	chosen := chosenKeys(point, q)
	for name, keys := range chosen {
		if n := passed(fixedSecret(point), keys); n != q*(q-1)/2 {
			t.Errorf("%s: the searches pass %d entries at the point for which the keys are chosen, want %d", name, n, q*(q-1)/2)
		}
	}
	for i := range q {
		chosen["counting ints"] = append(chosen["counting ints"], []any{i})
		chosen["counting pairs"] = append(chosen["counting pairs"], []any{i / 32, i % 32})
		chosen["assignments"] = append(chosen["assignments"], []any{assigned{s: "x", stamp: uint64(i) << 28}})
	}
	for name, keys := range chosen {
		for _, s := range []*hashSecret{fixedSecret(1<<40 + 7), fixedSecret(1<<60 + 12345), drawHashSecret()} {
			// Two keys are equal or neighbors with a probability of about 2^-31.
			if n := passed(s, keys); n > q/10 {
				t.Errorf("%s: the searches of %d keys pass %d entries under the secret %v", name, q, n, *s)
			}
		}
	}
}

// TestKeyWordsTellKeysApart checks that keys that differ hash differently before the last step: where
// one string ends and the next begins, by their lengths, and between values and none.
func TestKeyWordsTellKeysApart(t *testing.T) {
	keys := [][]any{
		{nil, nil}, {"", ""}, {"ab", "c"}, {"a", "bc"}, {"abc", ""}, {"", "abc"}, {"a", nil}, {nil, "a"},
		{"", nil}, {nil, ""}, {0, 1}, {1, 0}, {-1, 0}, {1 << 32, 0}, {0, 1 << 32}, {false, nil}, {nil, false},
	}
	for n := 1; n <= 24; n++ { // the ends of the words of a string
		keys = append(keys, []any{strings.Repeat("x", n), "y"}, []any{strings.Repeat("\x00", n), "y"}, []any{"y", strings.Repeat("\x00", n)})
	}
	for _, s := range []*hashSecret{fixedSecret(1<<40 + 7), drawHashSecret()} {
		seen := map[uint64][]any{}
		for _, k := range keys {
			h := s.memoKeyHash(1, 0, false, k)
			if other, ok := seen[h]; ok {
				t.Errorf("the keys %q and %q have one hash", other, k)
			}
			seen[h] = k
		}
	}
}
