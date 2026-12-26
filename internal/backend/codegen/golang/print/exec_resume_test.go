package print

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	ir "syntaxir.dev/sxir/internal/ir/code"
	"syntaxir.dev/sxir/internal/testing/childexec"
	"syntaxir.dev/sxir/internal/testing/exectest"
)

// resumePrelude is the driver of the resumable test program: a stack of frames that it steps until
// the frame it started with ends, and slots for the results of the frame that ended last.
const resumePrelude = `
type frame interface{ Step(p *P) bool }

type cleaner interface{ Cleanup(p *P) }

type stack struct {
	frames []frame
	ret    [16]any
	steps  int
}

func (p *P) push(f frame) { p.st.frames = append(p.st.frames, f) }

// as returns the result x, which is nil for a null handle, as a T.
func as[T any](x any) T {
	v, _ := x.(T)
	return v
}

// drive steps the frames from f until f ends. A panic runs the cleanups of the frames it leaves.
func (p *P) drive(f frame) {
	base := len(p.st.frames)
	p.push(f)
	done := false
	defer func() {
		if !done {
			for i := len(p.st.frames) - 1; i >= base; i-- {
				if c, ok := p.st.frames[i].(cleaner); ok {
					c.Cleanup(p)
				}
			}
			p.st.frames = p.st.frames[:base]
		}
	}()
	for len(p.st.frames) > base {
		p.st.steps++
		top := p.st.frames[len(p.st.frames)-1]
		if top.Step(p) {
			p.st.frames = p.st.frames[:len(p.st.frames)-1]
		}
	}
	done = true
}
`

func resumeFrame(name string) string { return "F_" + name }

// resumeProgram returns the Go test program of the resumable forms of the module m: every call of a
// function of the module suspends, and main runs each entry under the driver and prints its results
// as exectest.Want does. addressed, if not nil, is Resumable.Addressed.
func resumeProgram(t *testing.T, m *ir.Module, addressed func(ir.Type) bool) string {
	var b strings.Builder
	b.WriteString(strings.Replace(testPrelude, "type P struct {", "type P struct {\n\tst stack", 1))
	b.WriteString(resumePrelude)
	typ := func(x ir.Type) string {
		return (&execPrinter{t: testTarget}).typ(x)
	}
	r := &Resumable{
		Suspends: func(c *ir.Call) bool { return c.Fn == nil && m.Func(c.Callee) != nil },
		Push: func(c *ir.Call, args []string) string {
			callee := m.Func(c.Callee)
			fs := make([]string, len(args))
			for i, a := range args {
				fs[i] = callee.Params[i].Name + ": " + a
			}
			return fmt.Sprintf("p.push(&%s{%s})", resumeFrame(c.Callee), strings.Join(fs, ", "))
		},
		Results: func(c *ir.Call, _ []ir.Type) []string {
			callee := m.Func(c.Callee)
			out := make([]string, len(callee.Results))
			for i, rt := range callee.Results {
				out[i] = fmt.Sprintf("as[%s](p.st.ret[%d])", typ(rt), i)
			}
			return out
		},
		Addressed: addressed,
	}
	for _, f := range m.Funcs {
		r.Frame = resumeFrame(f.Name)
		r.Return = nil
		for i := range f.Results {
			r.Return = append(r.Return, fmt.Sprintf("p.st.ret[%d]", i))
		}
		src, err := ResumableFunc(m, f, testTarget, r)
		if err != nil {
			t.Fatal(err)
		}
		b.WriteString(src + "\n")
	}
	b.WriteString("func main() {\n\tvar out strings.Builder\n")
	for _, f := range exectest.Entries(m) {
		fmt.Fprintf(&b, "\t{\n\t\tp := &P{out: &out}\n\t\tp.drive(&%s{})\n\t\tout.WriteString(%q)\n", resumeFrame(f.Name), f.Name)
		for i := range f.Results {
			fmt.Fprintf(&b, "\t\tfmt.Fprintf(&out, \" %%v\", p.st.ret[%d])\n", i)
		}
		b.WriteString("\t\tout.WriteString(\"\\n\")\n\t}\n")
	}
	b.WriteString("\tos.Stdout.WriteString(out.String())\n}\n")
	return b.String()
}

// resumeModule returns the module of the printer tests with functions of its own for the resumable
// form: suspending calls in the right operand of && and ||, after an operand that reads a register
// that the call changes, in a loop's condition and clauses, and in the body of a Protect.
func resumeModule(t *testing.T) *ir.Module {
	m := exectest.Build()
	note := func(b *ir.Builder, x ir.Expr) { b.Do("log.note", x) }
	// pos notes x, sets the register pos to x and returns x > 0.
	m.AddFunc("pos", []ir.Param{ir.P("x", ir.TInt)}, []ir.Type{ir.TBool}, nil, func(b *ir.Builder) {
		note(b, ir.L("x"))
		b.SetReg("pos", ir.L("x"))
		b.Return(ir.Lt(ir.Int(0), ir.L("x")))
	})
	// bump adds 10 to the register pos and returns it.
	m.AddFunc("bump", nil, []ir.Type{ir.TInt}, nil, func(b *ir.Builder) {
		b.SetReg("pos", ir.Add(ir.R("pos"), ir.Int(10)))
		b.Return(ir.R("pos"))
	})
	m.AddFunc("logic", nil, []ir.Type{ir.TBool, ir.TBool, ir.TBool, ir.TBool}, nil, func(b *ir.Builder) {
		b.Let("a", ir.And(ir.C("log.flag", ir.BoolC(false)), ir.C("pos", ir.Int(1))))
		b.Let("o", ir.Bin("||", ir.C("log.flag", ir.BoolC(true)), ir.C("pos", ir.Int(2))))
		b.Let("c", ir.And(ir.C("log.flag", ir.BoolC(true)), ir.C("pos", ir.Int(-3))))
		b.Let("d", ir.Bin("||", ir.C("pos", ir.Int(0)), ir.Not(ir.C("pos", ir.Int(4)))))
		b.Return(ir.L("a"), ir.L("o"), ir.L("c"), ir.L("d"))
	})
	m.AddFunc("order", nil, []ir.Type{ir.TInt, ir.TInt, ir.TInt}, nil, func(b *ir.Builder) {
		b.SetReg("pos", ir.Int(1))
		// The register is read before the call that changes it, and after it on the right.
		b.Let("x", ir.Add(ir.R("pos"), ir.C("bump")))
		b.Let("y", ir.Add(ir.C("bump"), ir.R("pos")))
		b.Return(ir.L("x"), ir.L("y"), ir.Add(ir.C("box.get", ir.C("box.new", ir.R("pos"))), ir.C("bump")))
	})
	m.AddFunc("loops", nil, []ir.Type{ir.TInt}, nil, func(b *ir.Builder) {
		i := b.Var("i", ir.TInt)
		b.Let("s", ir.Int(0))
		b.For("l", ir.Assign("i", ir.Int(-2)), ir.C("pos", i), ir.Assign("i", ir.Add(i, ir.Int(1))), func(b *ir.Builder) {
			b.Set("s", ir.Add(ir.L("s"), i))
		})
		b.For("m", ir.Assign("i", ir.Int(1)), nil, &ir.Set{Dst: []ir.Place{{Name: "i"}}, Values: []ir.Expr{ir.Add(i, ir.C("bump"))}}, func(b *ir.Builder) {
			b.If(ir.Lt(ir.Int(30), i), func(b *ir.Builder) { b.Break("m") })
			b.Set("s", ir.Add(ir.L("s"), i))
		})
		b.Return(ir.Add(ir.L("s"), i))
	})
	m.AddFunc("protected", []ir.Param{ir.P("x", ir.TInt)}, []ir.Type{ir.TInt}, nil, func(b *ir.Builder) {
		b.Let("n", ir.Add(ir.L("x"), ir.Int(1)))
		b.Protect(func(b *ir.Builder) {
			b.Let("k", ir.C("bump"))
			b.If(ir.C("pos", ir.L("x")), func(b *ir.Builder) { b.Return(ir.Add(ir.L("k"), ir.L("n"))) })
			b.Return(ir.L("n"))
		}, func(b *ir.Builder) {
			b.Let("c", ir.Add(ir.L("n"), ir.Int(100)))
			note(b, ir.L("c"))
		})
	})
	m.AddFunc("protections", nil, []ir.Type{ir.TInt, ir.TInt}, nil, func(b *ir.Builder) {
		b.Return(ir.C("protected", ir.Int(5)), ir.C("protected", ir.Int(-5)))
	})
	if err := ir.Verify(m); err != nil {
		t.Fatal(err)
	}
	return m
}

// TestResumableFunctionsRun prints the resumable form of every function of the printer tests, with
// every call of a function suspending, builds them into a program, vets it and runs it, and compares
// its output with the interpreter's.
func TestResumableFunctionsRun(t *testing.T) {
	if testing.Short() {
		t.Skip("builds a Go program")
	}
	t.Run("saved", func(t *testing.T) { runResumable(t, nil) })
	// Every handle local kept in the frame, as the library keeps those whose address its operations take.
	t.Run("addressed", func(t *testing.T) { runResumable(t, func(x ir.Type) bool { return x.Kind == ir.KHandle }) })
}

// TestResumableAddressedLocalsStayInTheFrame checks that a local whose address the printed code takes
// (Resumable.Addressed) lives in the frame for the whole function, so that it keeps one address across a
// suspension: no Step declares a Go local of its type, and the frames have fields of it.
func TestResumableAddressedLocalsStayInTheFrame(t *testing.T) {
	m := resumeModule(t)
	src := resumeProgram(t, m, func(x ir.Type) bool { return x.Kind == ir.KHandle })
	fields := 0
	for _, line := range strings.Split(src, "\n") {
		trimmed := strings.TrimSpace(line)
		switch {
		case strings.HasPrefix(trimmed, "var ") && strings.HasSuffix(trimmed, " *box"):
			t.Errorf("a Step declares a local of an addressed type: %s", trimmed)
		case strings.HasPrefix(line, "\t") && !strings.HasPrefix(line, "\t\t") && strings.HasSuffix(trimmed, " *box") && !strings.Contains(trimmed, "("):
			fields++
		}
	}
	if fields == 0 {
		t.Fatalf("no frame has a field of an addressed type: the check proves nothing\n%s", numbered(src))
	}
}

func runResumable(t *testing.T, addressed func(ir.Type) bool) {
	m := resumeModule(t)
	src := resumeProgram(t, m, addressed)
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "main.go"), []byte(src), 0o644); err != nil {
		t.Fatal(err)
	}
	goBin := filepath.Join(runtime.GOROOT(), "bin", "go")
	env := append(os.Environ(), "GOTOOLCHAIN=local", "GOFLAGS=-trimpath", "GO111MODULE=on")
	vet := childexec.Command(goBin, "vet", "main.go")
	vet.Dir, vet.Env = dir, env
	if out, err := vet.CombinedOutput(); err != nil {
		t.Fatalf("go vet: %v\n%s\n%s", err, out, numbered(src))
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	run := childexec.CommandContext(ctx, goBin, "run", "main.go")
	run.Dir, run.Env = dir, env
	out, err := run.Output()
	if err != nil {
		t.Fatalf("go run: %v\n%s", err, out)
	}
	if want := exectest.Want(m); string(out) != want {
		t.Errorf("resumable functions print\n%s\nthe interpreter\n%s", out, want)
	}
}

// TestResumableProtectPlacement checks that the resumable form refuses a function whose Protect is not
// the last statement of its body, or that has more than one, and takes one whose Protect ends it.
func TestResumableProtectPlacement(t *testing.T) {
	m := exectest.Build()
	protect := func(b *ir.Builder) {
		b.Protect(func(b *ir.Builder) { b.Do("log.note", ir.Int(1)) }, func(b *ir.Builder) { b.Do("log.note", ir.Int(2)) })
	}
	m.AddFunc("last", nil, nil, nil, protect)
	m.AddFunc("before", nil, nil, nil, func(b *ir.Builder) {
		protect(b)
		b.Do("log.note", ir.Int(3))
	})
	m.AddFunc("nested", nil, nil, nil, func(b *ir.Builder) {
		b.If(ir.BoolC(true), protect)
	})
	m.AddFunc("twice", nil, nil, nil, func(b *ir.Builder) {
		b.Protect(protect, func(b *ir.Builder) { b.Do("log.note", ir.Int(4)) })
	})
	r := &Resumable{Frame: "frame", Suspends: func(*ir.Call) bool { return false }}
	for _, c := range []struct {
		name string
		ok   bool
	}{{"last", true}, {"before", false}, {"nested", false}, {"twice", false}} {
		_, err := ResumableFunc(m, m.Func(c.name), testTarget, r)
		if c.ok && err != nil {
			t.Errorf("%s: %v", c.name, err)
		}
		if !c.ok && (err == nil || !strings.Contains(err.Error(), "a Protect must be the last statement")) {
			t.Errorf("%s: error %v, want the refusal of the Protect", c.name, err)
		}
	}
}
