package actionlower

import (
	"strings"
	"testing"

	"syntaxir.dev/sxir/internal/ir/code"
	"syntaxir.dev/sxir/internal/ir/code/action"
	"syntaxir.dev/sxir/internal/ir/code/exec"
)

// roomFunc is the parts of a function that makes the list of a constant, the elements of the capture x
// and an element for each of those of the capture y. A case of TestRooms replaces one of them.
type roomFunc struct {
	size  code.Expr
	start func(b *code.Builder)
	put   func(b *code.Builder)
	items func(b *code.Builder)
	cond  code.Expr
	step  func(b *code.Builder)
	taken func(b *code.Builder)
	hull  func(b *code.Builder)
}

// newRoomFunc returns the parts of a function whose room is right.
func newRoomFunc() *roomFunc {
	return &roomFunc{
		size:  code.Add(code.Add(code.Int(1), code.C("seq.len", code.L("xs"))), code.C(action.OpActionCount, code.L("y"))),
		start: func(b *code.Builder) { b.Let("i", code.Int(0)) },
		put:   func(b *code.Builder) { b.Do(action.OpActionPut, code.L("r"), code.L("e")) },
		items: func(b *code.Builder) { b.Do(action.OpActionPutItems, code.L("r"), code.L("xs")) },
		cond:  code.Lt(code.L("i"), code.C("seq.len", code.L("ys"))),
		step:  func(b *code.Builder) { b.Do(action.OpActionPut, code.L("r"), code.L("e")) },
		taken: func(b *code.Builder) { b.Let("k", code.C(action.OpActionFilled, code.L("r"))) },
		hull: func(b *code.Builder) {
			b.Let("n", code.C("hull", code.L(CtxParam), code.BoolC(false), code.L("k")))
		},
	}
}

// verify verifies the Action module whose one site has the function of the parts.
func (f *roomFunc) verify(t *testing.T) error {
	t.Helper()
	m, err := actionModule()
	if err != nil {
		t.Fatal(err)
	}
	m.Dialects = dialects(m)
	datum, failT := code.THandle(exec.Datum), code.THandle(action.Fail)
	capture := func(name string) code.Expr {
		return imm(action.OpActionRead, action.Read{Kind: action.ReadCapture, Name: name})
	}
	fn := m.AddFunc(SiteFunc(0), []code.Param{code.P(CtxParam, code.THandle(action.Act))}, []code.Type{datum, failT}, nil, func(b *code.Builder) {
		elements := func(list, items, fail string) {
			b.LetN([]string{items, fail}, code.C("items", imm(action.OpActionName, "concat"), code.L(list)))
			b.If(code.Bin("!=", code.L(fail), code.Null(failT)), func(b *code.Builder) { b.Return(code.Null(datum), code.L(fail)) })
		}
		b.Let("x", capture("x"))
		b.Let("y", capture("y"))
		elements("x", "xs", "xf")
		b.Let("e", code.Null(code.THandle(action.Elem)))
		b.Let("r", code.C(action.OpActionRoom, f.size))
		f.put(b)
		f.items(b)
		elements("y", "ys", "yf")
		f.start(b)
		b.For("each", nil, f.cond, code.Assign("i", code.Add(code.L("i"), code.Int(1))), f.step)
		f.taken(b)
		f.hull(b)
		b.Return(code.C(action.OpActionFromObj, code.L("n")), code.Null(failT))
	})
	fn.Attrs = &action.Site{Kind: action.SiteRule}
	return code.ActionStage.Verify(code.EnterAction(m))
}

// TestRooms checks that the verifier of an Action module accepts a room that is filled as its size says and
// rejects every other use of one: a room with a place that is not filled, or filled twice, or read, would
// give a value with an element that the action expression did not make.
func TestRooms(t *testing.T) {
	put := func(b *code.Builder) { b.Do(action.OpActionPut, code.L("r"), code.L("e")) }
	count := func(list string) code.Expr { return code.C(action.OpActionCount, code.L(list)) }
	cond := code.Eq(code.C("seq.len", code.L("xs")), code.Int(0))
	for _, tc := range []struct {
		name string
		edit func(f *roomFunc)
		want string // a part of the error, or empty for a room that is right
	}{
		{"filled", func(f *roomFunc) {}, ""},
		{"a size of the same lists in another order", func(f *roomFunc) {
			f.size = code.Add(count("y"), code.Add(count("x"), code.Int(1)))
		}, ""},
		{"a constant too large", func(f *roomFunc) {
			f.size = code.Add(code.Int(2), code.Add(count("x"), count("y")))
		}, "not every place"},
		{"a list that is not counted", func(f *roomFunc) { f.size = code.Add(code.Int(1), count("y")) }, "not every place"},
		{"one list counted for another", func(f *roomFunc) {
			f.size = code.Add(code.Int(1), code.Add(count("x"), count("x")))
		}, "not every place"},
		{"a size that is not a sum", func(f *roomFunc) { f.size = code.C("action.kids") }, "not a sum"},
		{"a put less", func(f *roomFunc) { f.put = func(b *code.Builder) {} }, "not every place"},
		{"a put more", func(f *roomFunc) { f.put = func(b *code.Builder) { put(b); put(b) } }, "not every place"},
		{"a put on a branch", func(f *roomFunc) { f.put = func(b *code.Builder) { b.If(cond, put) } }, "not every place"},
		{"a put on a branch beside its own", func(f *roomFunc) {
			f.put = func(b *code.Builder) { put(b); b.If(cond, put) }
		}, "another statement reads it"},
		{"elements given twice", func(f *roomFunc) {
			items := f.items
			f.items = func(b *code.Builder) { items(b); items(b) }
		}, "not every place"},
		{"a step without a put", func(f *roomFunc) { f.step = func(b *code.Builder) {} }, "not every place"},
		{"a step with two puts", func(f *roomFunc) { f.step = func(b *code.Builder) { put(b); put(b) } }, "other than one put"},
		{"a step that puts on a branch", func(f *roomFunc) { f.step = func(b *code.Builder) { b.If(cond, put) } }, "other than one put"},
		{"a step that a continue ends", func(f *roomFunc) {
			f.step = func(b *code.Builder) {
				b.If(cond, func(b *code.Builder) { b.Continue("each") })
				put(b)
			}
		}, "end before its put"},
		{"a loop that a break ends", func(f *roomFunc) {
			f.step = func(b *code.Builder) {
				b.If(cond, func(b *code.Builder) { b.Break("each") })
				put(b)
			}
		}, "end before its put"},
		{"a loop over another list", func(f *roomFunc) { f.cond = code.Lt(code.L("i"), code.C("seq.len", code.L("xs"))) }, "not every place"},
		{"a loop to a constant", func(f *roomFunc) { f.cond = code.Lt(code.L("i"), code.Int(3)) }, "not over the elements"},
		{"a loop that starts at 1", func(f *roomFunc) {
			f.start = func(b *code.Builder) { b.Let("i", code.Int(1)) }
		}, "not over the elements"},
		{"a loop whose body moves the index", func(f *roomFunc) {
			f.step = func(b *code.Builder) { put(b); b.Set("i", code.Add(code.L("i"), code.Int(1))) }
		}, "not over the elements"},
		{"taken twice", func(f *roomFunc) {
			taken := f.taken
			f.taken = func(b *code.Builder) { taken(b); b.Let("k2", code.C(action.OpActionFilled, code.L("r"))) }
		}, "another statement reads it"},
		{"a put after it is taken", func(f *roomFunc) {
			taken := f.taken
			f.taken = func(b *code.Builder) { taken(b); put(b) }
		}, "another statement reads it"},
		{"not taken", func(f *roomFunc) {
			f.taken = func(b *code.Builder) { b.Let("k", code.C("action.elemsAbove", code.Int(0))) }
		}, "not taken"},
		{"taken through another local", func(f *roomFunc) {
			f.taken = func(b *code.Builder) {
				b.Let("q", code.L("r"))
				b.Let("k", code.C(action.OpActionFilled, code.L("q")))
			}
		}, "not taken"},
		{"two hulls of the elements", func(f *roomFunc) {
			hull := f.hull
			f.hull = func(b *code.Builder) {
				hull(b)
				b.Let("n2", code.C("hull", code.L(CtxParam), code.BoolC(false), code.L("k")))
			}
		}, "one hull alone"},
		{"the elements copied too", func(f *roomFunc) {
			hull := f.hull
			f.hull = func(b *code.Builder) { b.Let("s", code.C(action.OpActionCopyList, code.L("k"))); hull(b) }
		}, "one hull alone"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := newRoomFunc()
			tc.edit(f)
			err := f.verify(t)
			switch {
			case tc.want == "" && err != nil:
				t.Errorf("verify = %v, want none", err)
			case tc.want != "" && (err == nil || !strings.Contains(err.Error(), tc.want)):
				t.Errorf("verify = %v, want an error with %q", err, tc.want)
			}
		})
	}
}
