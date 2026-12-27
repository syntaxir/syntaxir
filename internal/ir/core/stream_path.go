package core

// StreamPath returns the path from the rule body n to its #stream repetition: the nodes that
// stand on the way, outermost first, ending with the Stream node. Placement
// (spec/runtime/streaming.md#grammar) allows only sequences (groups), captures and the attributes
// @error and @diagnostic on the way; #ignorecase leaves no node. It returns nil when n has no
// streaming repetition on such a path.
//
// A stream parse resumes the start rule from a checkpoint along this path
// (spec/runtime/streaming.md#recovery-in-a-stream): a sequence on it replays the items before
// the item on the path, and every other node on it reads no input before its child, so the
// resume re-enters it at the position where it began.
func StreamPath(n Node) []Node {
	switch n := n.(type) {
	case *Stream:
		return []Node{n}
	case *Seq:
		for _, it := range n.Items {
			if p := StreamPath(it); p != nil {
				return append([]Node{n}, p...)
			}
		}
	case *Capture:
		if n.Project == "" && !n.Text {
			if p := StreamPath(n.Body); p != nil {
				return append([]Node{n}, p...)
			}
		}
	case *Label:
		if p := StreamPath(n.Body); p != nil {
			return append([]Node{n}, p...)
		}
	}
	return nil
}

// PathItem returns the index of the item of the sequence s that holds the next node of path, the
// result of StreamPath, or -1 when s is not on it.
func PathItem(s *Seq, path []Node) int {
	for i, n := range path {
		if n != s || i+1 == len(path) {
			continue
		}
		for j, it := range s.Items {
			if it == path[i+1] {
				return j
			}
		}
	}
	return -1
}
