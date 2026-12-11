package main

import (
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"strings"
	"testing"

	"syntaxir.dev/sxir/internal/runtime/nodes"
	"syntaxir.dev/sxir/internal/testing/enginetest"
	"syntaxir.dev/sxir/pkg/runtime/value"
	valueimpl "syntaxir.dev/sxir/pkg/runtime/value/impl"
)

func TestFingerprintTerminalFlag(t *testing.T) {
	p, err := enginetest.CompileSource("@start\nrule main = v1:\"x\" => $v1\n", "main")
	if err != nil {
		t.Fatal(err)
	}
	terminal, err := p.Parse("x")
	if err != nil {
		t.Fatal(err)
	}
	if !terminal.IsTerminal() {
		t.Fatal("fixture is not terminal")
	}
	// These explicit records specify the encoding contract independently of
	// fingerprint's node-header construction. Only Terminal differs.
	record := `{"ID":0,"Kind":"string","Type":"string","Rule":"","Start":0,"End":1,"Text":"x","Elems":0,"Fields":0,"Terminal":true}`
	reference := func(header string) string {
		h := sha256.New()
		for _, item := range []string{fingerprintFormat, "node", header} {
			var size [binary.MaxVarintLen64]byte
			n := binary.PutUvarint(size[:], uint64(len(item)))
			h.Write(size[:n])
			h.Write([]byte(item))
		}
		return hex.EncodeToString(h.Sum(nil))
	}
	got, err := fingerprint(terminal)
	if err != nil {
		t.Fatal(err)
	}
	if got != reference(record) {
		t.Fatalf("terminal encoding: got %s, want %s", got, reference(record))
	}
	nonterminalRecord := strings.Replace(record, `"Terminal":true`, `"Terminal":false`, 1)
	if got == reference(nonterminalRecord) {
		t.Fatal("fingerprint ignores terminal state")
	}
}

func TestFingerprintSharingAndNodeCycles(t *testing.T) {
	hash := func(n *valueimpl.Node) string {
		t.Helper()
		h, err := fingerprint(value.NodeOf(n, nil))
		if err != nil {
			t.Fatal(err)
		}
		return h
	}
	leaf := stringNode("x")
	shared := tupleNode(leaf, leaf)
	separate := tupleNode(stringNode("x"), stringNode("x"))
	if hash(shared) == hash(separate) {
		t.Fatal("fingerprint loses node sharing")
	}
	cycle := tupleNode()
	nodes.SetNodeElems(cycle, []*valueimpl.Node{cycle})
	copyCycle := tupleNode()
	nodes.SetNodeElems(copyCycle, []*valueimpl.Node{copyCycle})
	if hash(cycle) != hash(copyCycle) {
		t.Fatal("fingerprint depends on pointer addresses")
	}
}

func TestFingerprintDeepValuesAndCanonicalFields(t *testing.T) {
	leaf := stringNode("x")
	root := leaf
	for range 20000 {
		root = tupleNode(root)
	}
	before, err := fingerprint(value.NodeOf(root, nil))
	if err != nil {
		t.Fatal(err)
	}
	nodes.SetNodeText(leaf, "changed")
	after, err := fingerprint(value.NodeOf(root, nil))
	if err != nil {
		t.Fatal(err)
	}
	if before == after {
		t.Fatal("fingerprint omits deep descendants")
	}
	a, b := structNode(), structNode()
	add := nodes.SetNodeField
	add(a, "a", []any{1, "x", nil})
	add(a, "b", map[string]any{"x": 1, "y": true})
	add(b, "b", map[string]any{"y": true, "x": 1})
	add(b, "a", []any{1, "x", nil})
	x, err := fingerprint(value.NodeOf(a, nil))
	if err != nil {
		t.Fatal(err)
	}
	y, err := fingerprint(value.NodeOf(b, nil))
	if err != nil {
		t.Fatal(err)
	}
	if x != y {
		t.Fatal("field or map order changes fingerprint")
	}
	nodes.SetNodeField(a, "a", []any{1, "different", nil})
	z, err := fingerprint(value.NodeOf(a, nil))
	if err != nil {
		t.Fatal(err)
	}
	if x == z {
		t.Fatal("fingerprint omits field values")
	}
}

func stringNode(text string) *valueimpl.Node {
	return nodes.NewNode(value.KindString, 0, len(text), text, nil, "", nil, nil)
}

func tupleNode(elems ...*valueimpl.Node) *valueimpl.Node {
	return nodes.NewNode(value.KindTuple, 0, 0, "", elems, "", nil, nil)
}

func structNode() *valueimpl.Node {
	return nodes.NewNode(value.KindStruct, 0, 0, "", nil, "S", nil, nil)
}
