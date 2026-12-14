package print

import (
	"strings"
	"testing"

	"syntaxir.dev/sxir/internal/ir/code"
	"syntaxir.dev/sxir/internal/ir/code/exec/prim"
)

// TestFastTierFrames checks that the fast tier finds the frame current at each capture and
// predicate by the control flow of a function, not by the order of its statements: a frame that a
// branch sets reaches the statements after the branch only on its own path, and a capture or a
// predicate reached in different frames keeps the function out of the fast tier.
func TestFastTierFrames(t *testing.T) {
	setFrame := func(name string) code.Stmt {
		return &code.Do{Call: code.C(prim.OpSetFrame, code.L(name))}
	}
	newFrame := &code.Set{Dst: []code.Place{{Name: "fr"}}, Values: []code.Expr{code.C(prim.OpNewFrame)}}
	saved := &code.Set{Dst: []code.Place{{Name: "prev"}}, Values: []code.Expr{code.C(prim.OpFrame)}}
	cases := []struct {
		name string
		body func(capture *code.Call) []code.Stmt
		want string // the frame of the capture, or a part of the reason the function is out
	}{
		{"bracketed", func(c *code.Call) []code.Stmt {
			return []code.Stmt{newFrame, saved, setFrame("fr"), &code.Do{Call: c}, setFrame("prev")}
		}, "fr"},
		{"after the bracket", func(c *code.Call) []code.Stmt {
			return []code.Stmt{newFrame, saved, setFrame("fr"), setFrame("prev"), &code.Do{Call: c}}
		}, ""},
		{"restored on one path of a block", func(c *code.Call) []code.Stmt {
			// The exit leaves the block in the new frame and the end of the block in the caller's:
			// the capture after it is reached in both.
			return []code.Stmt{newFrame, saved, setFrame("fr"),
				&code.Block{Label: "b", Stmts: []code.Stmt{
					&code.If{Cond: code.BoolC(true), Then: &code.Block{Stmts: []code.Stmt{&code.Exit{Label: "b"}}}},
					setFrame("prev"),
				}},
				&code.Do{Call: c}}
		}, "reached in different frames"},
		{"set in one branch", func(c *code.Call) []code.Stmt {
			// Statement order would take the frame that the branch sets.
			return []code.Stmt{newFrame, &code.If{Cond: code.BoolC(true), Then: &code.Block{Stmts: []code.Stmt{setFrame("fr")}}},
				&code.Do{Call: c}}
		}, "reached in different frames"},
		{"restored on both paths of a block", func(c *code.Call) []code.Stmt {
			return []code.Stmt{newFrame, saved, setFrame("fr"),
				&code.Block{Label: "b", Stmts: []code.Stmt{
					&code.If{Cond: code.BoolC(true), Then: &code.Block{Stmts: []code.Stmt{setFrame("prev"), &code.Exit{Label: "b"}}}},
					setFrame("prev"),
				}},
				&code.Do{Call: c}}
		}, ""},
		{"loop entered in another frame on its next iteration", func(c *code.Call) []code.Stmt {
			// The first iteration captures in the caller's frame, the next ones in the new frame.
			return []code.Stmt{newFrame, &code.Loop{Label: "l", Body: &code.Block{Stmts: []code.Stmt{
				&code.Do{Call: c},
				setFrame("fr"),
				&code.If{Cond: code.BoolC(true), Then: &code.Block{Stmts: []code.Stmt{&code.Break{Label: "l"}}}},
				&code.Continue{Label: "l"},
			}}}}
		}, "reached in different frames"},
		{"loop bracketed in each iteration", func(c *code.Call) []code.Stmt {
			return []code.Stmt{newFrame, &code.Loop{Label: "l", Body: &code.Block{Stmts: []code.Stmt{
				saved, setFrame("fr"), &code.Do{Call: c}, setFrame("prev"),
				&code.If{Cond: code.BoolC(true), Then: &code.Block{Stmts: []code.Stmt{&code.Break{Label: "l"}}}},
				&code.Continue{Label: "l"},
			}}}}
		}, "fr"},
		{"saved at two points", func(c *code.Call) []code.Stmt {
			again := &code.Set{Dst: []code.Place{{Name: "prev"}}, Values: []code.Expr{code.C(prim.OpFrame)}}
			return []code.Stmt{newFrame, saved, setFrame("fr"), again, setFrame("prev"), &code.Do{Call: c}}
		}, "two points"},
		{"frame operation in a cleanup", func(c *code.Call) []code.Stmt {
			return []code.Stmt{newFrame, saved, &code.Protect{Body: &code.Block{Stmts: []code.Stmt{&code.Do{Call: c}}},
				Finally: &code.Block{Stmts: []code.Stmt{setFrame("prev")}}}}
		}, "in a cleanup"},
		{"a frame that is not saved", func(c *code.Call) []code.Stmt {
			return []code.Stmt{setFrame("other"), &code.Do{Call: c}}
		}, "did not save"},
	}
	for _, c := range cases {
		capture := &code.Call{Callee: prim.OpSetCapture, Imm: prim.Captured{Slot: 0}}
		v := &fastValuer{f: &code.Func{Body: &code.Block{Stmts: c.body(capture)}}, frameOf: map[*code.Call]string{}}
		v.frames()
		switch {
		case c.want == "" || c.want == "fr":
			if v.why != "" || v.frameOf[capture] != c.want {
				t.Errorf("%s: frame %q (%s), want %q", c.name, v.frameOf[capture], v.why, c.want)
			}
		case !strings.Contains(v.why, c.want):
			t.Errorf("%s: reason %q, want one with %q (frame %q)", c.name, v.why, c.want, v.frameOf[capture])
		}
	}
}
