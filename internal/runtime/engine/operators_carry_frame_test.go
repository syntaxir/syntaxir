package engine

import (
	"fmt"
	"testing"

	sxirinput "syntaxir.dev/sxir/pkg/runtime/input"
)

// TestOperatorsCarryKeepsItsFrame holds the capture frame of a carried operator part live until the
// level that takes the carry applies it: the operand of each prefix "-" is a level that ends before
// the "+" and keeps its match as the carry, and the level around it takes the carry and reads the
// capture $o of the part. A level that gave back the frames of its operator parts when it returned
// would lose the capture, and the build sxir_frame_poison fails the parse at the use of the frame.
func TestOperatorsCarryKeepsItsFrame(t *testing.T) {
	t.Parallel()
	prog := mustCompile(t, `type B = { L _; Op _; R _ }
@start
rule main = e $$
rule e = #operators {
    operand "n"
    level add { infix left o:"+" => B{L: $lhs, Op: $o, R: $rhs} }
    level neg { prefix "-" }
}
`)
	const want = `(B{L: B{L: (op:"-" rhs:"n"@e)@e, Op: "+", R: (op:"-" rhs:"n"@e)@e}, Op: "+", R: "n"@e})@main`
	for _, b := range []Backend{Closure, Bytecode, BytecodeIterative} {
		for _, unit := range []sxirinput.PositionUnit{sxirinput.CodePoints, sxirinput.Bytes} {
			t.Run(fmt.Sprintf("%s/%s", b, unit), func(t *testing.T) {
				n, err := prog.ParseWith("", "-n+-n+n", ParseOptions{Backend: b, Unit: unit})
				if err != nil || n.String() != want {
					t.Fatalf("got %v, %v; want %s", n, err, want)
				}
			})
		}
	}
}
