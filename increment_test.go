package jtree

import (
	"errors"
	"strconv"
	"testing"
)

func TestIncrement(t *testing.T) {
	v := NewObject()
	if n, err := v.Increment("counts[0]", 5); err != nil || n != 5 {
		t.Fatal(n, err)
	}
	if n, err := v.Increment("counts[-1]", -7); err != nil || n != -2 || v.GetInt("counts[0]") != -2 {
		t.Fatal(n, err)
	}
	for _, tc := range []struct {
		input string
		delta int64
		want  error
	}{
		{"9223372036854775807", 1, strconv.ErrRange},
		{"-9223372036854775808", -1, strconv.ErrRange},
		{"1.5", 1, strconv.ErrSyntax},
		{"null", 1, ErrTypeMismatch},
	} {
		node, err := Parse(tc.input)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := node.Increment("", tc.delta); !errors.Is(err, tc.want) || mustJSON(t, node) != tc.input {
			t.Fatalf("%s: %v", tc.input, err)
		}
	}
}
