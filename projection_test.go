package jtree

import (
	"errors"
	"testing"
)

func TestObjectProjection(t *testing.T) {
	for _, wide := range []bool{false, true} {
		var p Parser
		v, err := p.ParseBytes([]byte(`{"a.b":{"k":"value"},"id":null,"password":"secret"}`))
		if err != nil {
			t.Fatal(err)
		}
		if wide {
			v.mutableObject()
		}
		picked, err := v.Pick("id", "a.b", "id", "missing")
		if err != nil {
			t.Fatal(err)
		}
		omitted, err := v.Omit("password", "missing")
		if err != nil {
			t.Fatal(err)
		}
		if empty, err := v.Pick(); err != nil || mustJSON(t, empty) != "{}" {
			t.Fatalf("empty pick: %v", err)
		}
		child, _, _ := v.Lookup("a.b")
		if err := child.Set("k", "changed"); err != nil {
			t.Fatal(err)
		}
		if _, err := p.ParseBytes([]byte(`{"x.y":{"z":"other"},"kk":null,"xxxxxxxx":"xxxxxx"}`)); err != nil {
			t.Fatal(err)
		}
		for _, result := range []*Value{picked, omitted} {
			if got := mustJSON(t, result); got != `{"a.b":{"k":"value"},"id":null}` {
				t.Fatal(got)
			}
		}
	}
	if _, err := NewArray().Pick("x"); !errors.Is(err, ErrTypeMismatch) {
		t.Fatal(err)
	}
	if _, err := (*Value)(nil).Omit(); !errors.Is(err, ErrNilValue) {
		t.Fatal(err)
	}
}
