package jtree

import (
	"errors"
	"testing"
)

func TestGetOrSet(t *testing.T) {
	v := NewObject()
	node, err := v.GetOrSet("rows[0].name", "default")
	if err != nil || node.GetString("") != "default" {
		t.Fatal(err)
	}
	if again, err := v.GetOrSet("rows[-1].name", make(chan int)); err != nil || again != node {
		t.Fatalf("existing node: %v", err)
	}
	if err := node.Set("", nil); err != nil {
		t.Fatal(err)
	}
	if got, err := v.GetOrSet("rows[0].name", "other"); err != nil || !got.IsNull() {
		t.Fatalf("null: %v", err)
	}
	if _, err := v.GetOrSet("other[2]", 1); !errors.Is(err, ErrIndexOutOfRange) || mustJSON(t, v) != `{"rows":[{"name":null}]}` {
		t.Fatalf("gap: %v", err)
	}
}
