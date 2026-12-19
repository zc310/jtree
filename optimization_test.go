package jtree

import (
	"encoding/json"
	"errors"
	"math"
	"reflect"
	"testing"
)

func TestScalarConversionCompatibility(t *testing.T) {
	for _, input := range []any{
		nil, true, "text\n<>&", "\xff", int8(-128), int64(math.MinInt64),
		uint64(math.MaxUint64), float32(1e-6), float32(1e21), float32(1e-7),
		1e-6, 1e21, 1e-7, math.Copysign(0, -1), math.SmallestNonzeroFloat64,
		json.Number(""), json.Number("-0.120E+10"), json.Number("01"),
		json.Number("1 "), json.Number("1 2"), math.NaN(), float32(math.Inf(1)),
	} {
		raw, wantErr := json.Marshal(input)
		v, err := New(input)
		if (err != nil) != (wantErr != nil) {
			t.Fatalf("New(%T(%v)): %v, stdlib: %v", input, input, err, wantErr)
		}
		if wantErr != nil {
			var unsupported *json.UnsupportedValueError
			if errors.As(wantErr, &unsupported) && !errors.As(err, &unsupported) {
				t.Fatalf("New(%v): missing UnsupportedValueError: %v", input, err)
			}
			continue
		}
		want, err := ParseBytes(raw)
		if err != nil {
			t.Fatal(err)
		}
		got, err := v.Interface()
		expected, _ := want.Interface()
		if err != nil || !reflect.DeepEqual(got, expected) {
			t.Fatalf("New(%v): got %v (%v), want %v", input, got, err, expected)
		}
	}
}

func TestInterfaceCycleAndNilAccessors(t *testing.T) {
	cycle := NewObject()
	cycle.mutableObject()["self"] = cycle
	if _, err := cycle.Interface(); !errors.Is(err, ErrCycle) {
		t.Fatalf("Interface on cycle: %v", err)
	}
	var v *Value
	_, lenErr := v.Len()
	_, keysErr := v.Keys()
	_, boolErr := v.Bool()
	_, interfaceErr := v.Interface()
	for method, err := range map[string]error{"Len": lenErr, "Keys": keysErr, "Bool": boolErr, "Interface": interfaceErr} {
		if !errors.Is(err, ErrNilValue) {
			t.Errorf("%s on nil: %v", method, err)
		}
	}
}

func TestParserLayoutKeyNormalization(t *testing.T) {
	var p Parser
	for _, text := range []string{
		`{"z":0,"a":1,"�":2}`, `{"z":0,"a":1,"�":2}`,
		`{"z":0,"\u0061":1,"` + "\xff" + `":2,"�":3}`,
		`{"z":0,"` + "\xff" + `":4,"a":2}`, `{"z":0,"�":4,"a":2}`,
		`{"z":0,"�":4,"a":2}`, `{"z":0,"a":1,"�":2}`,
	} {
		v, err := p.Parse(text)
		if err != nil {
			t.Fatal(err)
		}
		keys, err := v.Keys()
		if err != nil || !reflect.DeepEqual(keys, []string{"a", "z", "�"}) {
			t.Fatalf("%q: Keys = %v, %v", text, keys, err)
		}
		got, err := v.Interface()
		want, _ := standardDecode([]byte(text))
		if err != nil || !reflect.DeepEqual(got, want) {
			t.Fatalf("%q: Interface = %v, %v; want %v", text, got, err, want)
		}
	}
}
