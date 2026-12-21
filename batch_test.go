package jtree

import (
	"errors"
	"testing"
)

func TestBatchEdit(t *testing.T) {
	changes := []Change{
		WithSet("", map[string]any{}),
		WithAppend("a", 1, 2),
		WithSet("a[-1]", 3),
		WithDelete("a[0]"),
		WithDelete("missing"),
	}
	data := []byte(`null`)
	got, err := EditBytes(data, changes...)
	if err != nil || string(got) != `{"a":[3]}` || string(data) != "null" {
		t.Fatalf("EditBytes: %q, %v", got, err)
	}
	data[0] = '!'
	text, err := Edit(`{}`, changes...)
	if err != nil || text != string(got) {
		t.Fatalf("Edit: %q, %v", text, err)
	}
	text, err = Edit(` [ 1 ] `)
	if err != nil || text != "[1]" {
		t.Fatalf("empty batch: %q, %v", text, err)
	}
	changes = append(changes, WithAppend("a[0]", 4))
	text, err = Edit(`{}`, changes...)
	got, byteErr := EditBytes([]byte(`{}`), changes...)
	if text != "" || got != nil || !errors.Is(err, ErrTypeMismatch) || !errors.Is(byteErr, ErrTypeMismatch) {
		t.Fatalf("failed change: %q %v, %q %v", text, err, got, byteErr)
	}
	if _, err := Edit(`{}`, Change{}); err == nil {
		t.Fatal("accepted zero Change")
	}
	if _, err := Edit(`[] {}`, WithSet("", 1)); err == nil {
		t.Fatal("accepted invalid JSON")
	}
}
