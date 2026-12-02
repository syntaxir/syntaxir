package corepass

import (
	"strings"
	"testing"

	"syntaxir.dev/sxir/internal/ir/core"
)

// unknownNode is a Core form that the commit-site analysis does not know, as a later pass could add.
type unknownNode struct{ attrs core.Attrs }

func (n *unknownNode) Attrs() *core.Attrs { return &n.attrs }

// TestCommitsRefuseUnknownForms checks that a form the analysis does not know can only refuse a
// commit site: it is no safe rest, no first terminal and counts as every character, while the same
// module with a known form in its place has the site. It also checks that a scan is a commit site,
// and a safe rest when its minimum is 0.
func TestCommitsRefuseUnknownForms(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name string
		// body makes the body of the start rule from the form x, and returns the repetition or
		// scan whose verdict is checked.
		body func(x core.Node) (core.Node, core.Node)
		// known is the known form that makes the repetition a site.
		known core.Node
		want  string
	}{
		{"rest under an optional", func(x core.Node) (core.Node, core.Node) {
			r := &core.Repeat{Min: 0, Max: -1, Body: lit("a")}
			return seq(&core.Opt{Body: seq(r, x)}, lit("!")), r
		}, &core.Repeat{Min: 0, Max: -1, Body: lit("b")}, "condition 2: an item after it can fail"},
		{"scan as the rest", func(x core.Node) (core.Node, core.Node) {
			r := &core.Repeat{Min: 0, Max: -1, Body: lit("a")}
			return seq(&core.Opt{Body: seq(r, x)}, lit("!")), r
		}, &core.Scan{Class: class('b', 'b').Class, Min: 0, Max: -1}, "condition 2: an item after it can fail"},
		{"later alternative", func(x core.Node) (core.Node, core.Node) {
			r := &core.Repeat{Min: 0, Max: -1, Body: lit("a")}
			return choice(seq(lit("x"), r), x), r
		}, lit("y"), "condition 3: alternative 2 of a choice above it is not first-terminal"},
		{"start of the taken alternative", func(x core.Node) (core.Node, core.Node) {
			r := &core.Repeat{Min: 0, Max: -1, Body: lit("a")}
			return choice(seq(x, r), lit("y")), r
		}, lit("x"), "condition 3: alternative 1 of a choice above it can begin with"},
		{"scan site", func(x core.Node) (core.Node, core.Node) {
			s := &core.Scan{Min: 0, Max: -1}
			return seq(x, s), s
		}, lit("x"), ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			for _, unknown := range []bool{false, true} {
				// core.Analyze knows every form of Core IR, so the module is numbered and the facts are
				// computed with the known form, which the unknown one then takes the place of, with its
				// attributes (its ID among them, so that the facts answer for it).
				body, r := tc.body(tc.known)
				m := module(rule(0, "main", body))
				m.Starts = []int{0}
				core.Number(m)
				f := Compute(m, nil)
				var x core.Node = tc.known
				if unknown {
					x = &unknownNode{attrs: *tc.known.Attrs()}
					if !replaceNode(m.Rules[0].Body, tc.known, x) {
						t.Fatalf("the known form is not in the body")
					}
				}
				c := ComputeCommits(m, f, nil)
				_, site := c.Sites[r]
				why, refused := c.Refused[r]
				if site == refused {
					t.Fatalf("with %T: site %v, refused %v", x, site, refused)
				}
				switch {
				case !unknown && !site:
					t.Errorf("with %T: refused (%s), want a site", x, why)
				case unknown && tc.want == "" && !site:
					t.Errorf("with %T: refused (%s), want a site", x, why)
				case unknown && tc.want != "" && !strings.HasPrefix(why, tc.want):
					t.Errorf("with %T: %q, want a refusal that starts with %q", x, why, tc.want)
				}
			}
		})
	}
}

// replaceNode puts n in the place of old in the sequences, optionals and choices of root, and reports
// whether it found old.
func replaceNode(root, old, n core.Node) bool {
	switch x := root.(type) {
	case *core.Seq:
		for i, it := range x.Items {
			if it == old {
				x.Items[i] = n
				return true
			}
			if replaceNode(it, old, n) {
				return true
			}
		}
	case *core.Opt:
		if x.Body == old {
			x.Body = n
			return true
		}
		return replaceNode(x.Body, old, n)
	case *core.Choice:
		for _, a := range x.Alts {
			if a.Body == old {
				a.Body = n
				return true
			}
			if replaceNode(a.Body, old, n) {
				return true
			}
		}
	}
	return false
}

// TestCommitsAnchors checks that only the calls whose frames reach a commit site, in their own
// bodies or through committed calls, commit their frames, and that the anchors are the nodes on the
// paths to the sites and to those calls, the sites included.
func TestCommitsAnchors(t *testing.T) {
	t.Parallel()
	site := &core.Repeat{Min: 0, Max: -1, Body: lit("c")}
	deep := &core.Repeat{Min: 0, Max: -1, Body: lit("f")}
	toSub, toMid, toDeep, toLeaf := &core.Call{Rule: 1}, &core.Call{Rule: 2}, &core.Call{Rule: 3}, &core.Call{Rule: 4}
	mainBody := seq(lit("a"), toSub, toMid, toLeaf)
	subBody := seq(lit("b"), site)
	midBody := seq(lit("d"), toDeep)
	leafBody := seq(lit("e"))
	m := module(rule(0, "main", mainBody), rule(1, "sub", subBody), rule(2, "mid", midBody),
		rule(3, "deep", deep), rule(4, "leaf", leafBody))
	m.Starts = []int{0}
	c := ComputeCommits(m, Compute(m, nil), nil)
	for _, tc := range []struct {
		name string
		call *core.Call
		want bool
	}{{"call of a frame with a site", toSub, true}, {"call that reaches a site through a call", toMid, true},
		{"call of the frame with the site through a call", toDeep, true}, {"call of a frame without a site", toLeaf, false}} {
		if _, ok := c.Calls[tc.call]; ok != tc.want {
			t.Errorf("%s: committed %v, want %v", tc.name, ok, tc.want)
		}
	}
	want := map[core.Node]string{mainBody: "main's body", subBody: "sub's body", site: "the site in sub",
		midBody: "mid's body", deep: "the site that is deep's body"}
	for n, name := range want {
		if !c.Anchors[n] {
			t.Errorf("%s is no anchor", name)
		}
	}
	for n := range c.Anchors {
		if _, ok := want[n]; !ok {
			t.Errorf("unexpected anchor %T %p", n, n)
		}
	}
}
