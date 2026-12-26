package core

import (
	"strings"
	"testing"
)

// TestPrintNodeNames checks that PrintNodeNames leaves out the slot numbers of captures and of the
// capture references of predicates, bindings and actions, and that PrintNode keeps them: the same
// expression in two scopes, with its captures numbered differently, prints the same by name and
// differently by slot.
func TestPrintNodeNames(t *testing.T) {
	expr := func(slot int) Node {
		ref := &SlotRef{Slot: slot, Name: "c"}
		return &Seq{Items: []Node{
			&Capture{Slot: slot, Name: "c", Body: &Lit{Text: "a"}},
			&Pred{Action: &Binary{Op: "==", L: ref, R: &Const{Value: "a"}}},
			&BindNode{Var: "v", Action: &SlotRef{Slot: slot, Name: "c"}},
		}}
	}
	m := &Module{}
	x, y := expr(0), expr(1)
	if a, b := PrintNodeNames(m, x), PrintNodeNames(m, y); a != b {
		t.Errorf("PrintNodeNames differs by slot:\n%s\n%s", a, b)
	}
	got := PrintNodeNames(m, y)
	for _, want := range []string{"capture c\n", `pred ($c == "a")`, "bind v = $c"} {
		if !strings.Contains(got, want) {
			t.Errorf("PrintNodeNames lacks %q:\n%s", want, got)
		}
	}
	if strings.Contains(got, "$1:") || strings.Contains(got, "capture 1") {
		t.Errorf("PrintNodeNames shows a slot number:\n%s", got)
	}
	if a, b := PrintNode(m, x, false), PrintNode(m, y, false); a == b || !strings.Contains(b, "$1:c") || !strings.Contains(b, "capture 1 c") {
		t.Errorf("PrintNode does not show the slots:\n%s\n%s", a, b)
	}
}
