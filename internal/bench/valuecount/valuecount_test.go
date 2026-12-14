package valuecount

import "testing"

type node[T any] struct {
	Value      T
	Start, End int
}

type str struct{ node[string] }

type member struct {
	Key   *str
	Value any
}

type object struct {
	Members []*member
}

type missing struct {
	Expected []string
}

type hidden struct {
	inner *str
}

func TestCount(t *testing.T) {
	k := &str{node[string]{Value: "k"}}
	shared := &str{node[string]{Value: "s"}}
	list := &node[[]any]{Value: []any{shared, shared, "text", 3}}
	tests := []struct {
		name string
		v    any
		want int
	}{
		{"nil", nil, 0},
		{"a scalar", 7, 0},
		{"a typed nil pointer", (*object)(nil), 0},
		{"a string node", k, 1},
		{"a node as its embedded node is one object", []any{k, &k.node}, 1},
		{"an object of two members", &object{Members: []*member{{Key: k, Value: list}, {Key: k, Value: &missing{}}}}, 7},
		{"a list node holds a shared node once", list, 2},
		{"a list of strings", []string{"a", "b"}, 0},
		{"unexported fields are followed", &hidden{inner: shared}, 2},
		{"a cycle ends", cyclic(), 2},
	}
	for _, tt := range tests {
		if got := Count(tt.v); got != tt.want {
			t.Errorf("%s: Count = %d, want %d", tt.name, got, tt.want)
		}
	}
}

type ring struct{ next *ring }

func cyclic() *ring {
	a, b := &ring{}, &ring{}
	a.next, b.next = b, a
	return a
}
