package jtree

import (
	"errors"
	"testing"
)

func TestGetMany(t *testing.T) {
	data := []byte(` {"a":[1,2,3,{"b.c":null}],"a":[],"\u0078":"yes"} `)
	got, err := GetMany(data, "", "a", "a[1]", "a[-2]", `a[-1]["b.c"]`, "x", "x", "a[-5]", "x.y", "missing")
	if err != nil {
		t.Fatal(err)
	}
	want := []string{string(data[1 : len(data)-1]), `[1,2,3,{"b.c":null}]`, "2", "3", "null", `"yes"`, `"yes"`, "", "", ""}
	if len(got) != len(want) {
		t.Fatal(len(got))
	}
	for i, raw := range got {
		if string(raw) != want[i] || (raw == nil) != (want[i] == "") || cap(raw) != len(raw) {
			t.Errorf("result %d: %q, want %q", i, raw, want[i])
		}
	}
	if &got[0][0] != &data[1] {
		t.Fatal("expected view of original data")
	}
	if result, err := GetMany(data, "x", "a["); result != nil || !errors.Is(err, ErrInvalidPath) {
		t.Fatalf("bad path: %q, %v", result, err)
	}
	if result, err := GetMany([]byte(`{"a":1} []`), "a"); result != nil || err == nil {
		t.Fatalf("bad input: %q, %v", result, err)
	}
}

func FuzzGetMany(f *testing.F) {
	f.Add(`{"a":[1,2]}`, "a[-1]")
	f.Add(`[[1,2],[3]]`, "[-2][0]")
	f.Add(`{"a":[],"a":[1]}`, "a")
	f.Fuzz(func(t *testing.T, input, path string) {
		data := []byte(input)
		got, err := GetMany(data, "", path, path)
		if err != nil {
			return
		}
		if len(got) != 3 || !ValidBytes(got[0]) || string(got[1]) != string(got[2]) ||
			got[1] != nil && !ValidBytes(got[1]) {
			t.Fatalf("invalid selections: %q", got)
		}
	})
}
