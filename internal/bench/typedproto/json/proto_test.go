package json

import (
	"errors"
	"fmt"
	"reflect"
	"testing"

	"syntaxir.dev/sxir/internal/bench/inputs"
	types "syntaxir.dev/sxir/internal/bench/typedproto/json/types"
	sxirruntime "syntaxir.dev/sxir/pkg/runtime"
	sxirinput "syntaxir.dev/sxir/pkg/runtime/input"
)

// protoInputs are the inputs of the parity tests: the benchmark input, and small ones for each rule,
// multi-byte text before ranges, and rejected inputs.
var protoInputs = []string{
	`{}`,
	`[]`,
	` { "a" : 1 , "b" : [ true , false , null ] , "c" : { } } `,
	`{"k1":1,"k2":2,"k3":3,"k4":4,"k5":5,"k6":6}`,
	`[1,"two",[3,[4,[]]],{"five":{"six":-6.5e+7}}]`,
	`{"é":"ü","日本":["語",{"xé\n":"\"q\""}]}`,
	`"just a string"`,
	`-0.25E-3`,
	`{"a":1,}`,
	`[1 2]`,
	`{"a" 1}`,
	`{"a":[1,{"b":}]}`,
	"[\"\x01\"]",
	``,
}

// protoUnits are the position units that the parity tests run in.
var protoUnits = []struct {
	name string
	opts []sxirruntime.ParseOption
}{
	{"codepoints", nil},
	{"bytes", []sxirruntime.ParseOption{WithUnit(Bytes)}},
}

type parseFunc func(string, ...sxirruntime.ParseOption) (types.Value, error)

// run parses in with f and the options opts, and returns the value, the error and the compute units
// that the parse reports.
func run(f parseFunc, in string, opts ...sxirruntime.ParseOption) (types.Value, error, uint64) {
	var units sxirruntime.ComputeReport
	v, err := f(in, append(opts, sxirruntime.WithComputeReport(&units))...)
	return v, err, units.Units
}

// sameError reports whether two errors of a parse agree: both nil, or equal messages and, for limit
// errors, equal kinds, limits, use and requests.
func sameError(a, b error) error {
	if (a == nil) != (b == nil) {
		return fmt.Errorf("error %v, want %v", a, b)
	}
	if a == nil {
		return nil
	}
	if a.Error() != b.Error() {
		return fmt.Errorf("error %q, want %q", a, b)
	}
	var la, lb *sxirruntime.LimitError
	if errors.As(a, &la) != errors.As(b, &lb) {
		return fmt.Errorf("limit error %v, want %v", a, b)
	}
	if la != nil && *la != *lb {
		return fmt.Errorf("limit error %+v, want %+v", *la, *lb)
	}
	return nil
}

// TestLoweredParity checks that the lowered prototype returns what ParseValue returns, value, error
// and compute units, on every input in both position units.
func TestLoweredParity(t *testing.T) {
	all := append([]string{inputs.JSONInput(64 << 10)}, protoInputs...)
	for _, u := range protoUnits {
		for i, in := range all {
			want, wantErr, wantUnits := run(ParseValue, in, u.opts...)
			got, gotErr, gotUnits := run(ParseValueLowered, in, u.opts...)
			if err := sameError(gotErr, wantErr); err != nil {
				t.Errorf("%s, input %d: %v", u.name, i, err)
			}
			if !reflect.DeepEqual(got, want) {
				t.Errorf("%s, input %d: the lowered value differs from ParseValue's", u.name, i)
			}
			if gotUnits != wantUnits {
				t.Errorf("%s, input %d: %d units, want %d", u.name, i, gotUnits, wantUnits)
			}
		}
	}
}

// TestLoweredComputeStops checks that the lowered prototype stops where ParseValue stops: with every
// Compute limit from 1 to the units of the whole parse, the error, its use and the reported units
// agree. The inputs hold objects and arrays of several elements, so that the stops fall inside the
// loops of members and elements and at each of the three sized events that follow them.
func TestLoweredComputeStops(t *testing.T) {
	for _, u := range protoUnits {
		for i, in := range protoInputs[:6] {
			_, _, total := run(ParseValue, in, u.opts...)
			if total == 0 {
				t.Fatalf("%s, input %d: ParseValue reports no units", u.name, i)
			}
			for c := uint64(1); c <= total; c++ {
				opts := append([]sxirruntime.ParseOption{WithLimits(Limits{Compute: c})}, u.opts...)
				want, wantErr, wantUnits := run(ParseValue, in, opts...)
				got, gotErr, gotUnits := run(ParseValueLowered, in, opts...)
				if err := sameError(gotErr, wantErr); err != nil {
					t.Errorf("%s, input %d, Compute %d: %v", u.name, i, c, err)
				}
				if gotUnits != wantUnits {
					t.Errorf("%s, input %d, Compute %d: %d units, want %d", u.name, i, c, gotUnits, wantUnits)
				}
				if !reflect.DeepEqual(got, want) {
					t.Errorf("%s, input %d, Compute %d: the lowered value differs from ParseValue's", u.name, i, c)
				}
			}
			// The last limit stops nothing: the sweep reached the end of the parse.
			if _, err, _ := run(ParseValueLowered, in, append([]sxirruntime.ParseOption{WithLimits(Limits{Compute: total})}, u.opts...)...); err != nil {
				var le *sxirruntime.LimitError
				if errors.As(err, &le) {
					t.Errorf("%s, input %d: a Compute limit of the whole parse's %d units stops it: %v", u.name, i, total, err)
				}
			}
		}
	}
}

// TestSkeletonAccepts checks that the skeleton accepts and rejects what ParseValue does, with the same
// errors, and builds nothing.
func TestSkeletonAccepts(t *testing.T) {
	all := append([]string{inputs.JSONInput(64 << 10)}, protoInputs...)
	for _, u := range protoUnits {
		for i, in := range all {
			_, wantErr := ParseValue(in, u.opts...)
			got, gotErr := ParseValueSkeleton(in, u.opts...)
			if err := sameError(gotErr, wantErr); err != nil {
				t.Errorf("%s, input %d: %v", u.name, i, err)
			}
			if got != nil {
				t.Errorf("%s, input %d: the skeleton returned %v", u.name, i, got)
			}
		}
	}
}

// TestLoweredMultiByteRanges checks a range after multi-byte text in both units, so that an offset
// used as a position would differ.
func TestLoweredMultiByteRanges(t *testing.T) {
	in := `{"日本":"語"}`
	for _, u := range protoUnits {
		v, err := ParseValueLowered(in, u.opts...)
		if err != nil {
			t.Fatal(err)
		}
		o := v.(*types.Object)
		key := o.Members[0].Key
		want := sxirinput.Span{Start: 2, End: 4}
		if u.name == "bytes" {
			want = sxirinput.Span{Start: 2, End: 8}
		}
		if key.Span != want {
			t.Errorf("%s: key span %v, want %v", u.name, key.Span, want)
		}
	}
}
