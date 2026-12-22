package pass

// Preserve preserves the analyses of the given names.
func Preserve(names ...string) PreservedSet {
	p := PreservedSet{keys: map[string]bool{}}
	for _, n := range names {
		p.keys[n] = true
	}
	return p
}
