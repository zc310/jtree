package jtree

import (
	"errors"
	"reflect"
	"strings"
	"testing"
)

func TestWalkPaths(t *testing.T) {
	root := mustParse(t, `{"z":{},"a.b":[{"":null},{"x[y]":{"q\"r":true}}],"a":[1,2]}`)
	if err := root.Set("z.末尾", false); err != nil {
		t.Fatal(err)
	}
	want := []string{"", "a", "a[0]", "a[1]", `["a.b"]`, `["a.b"][0]`,
		`["a.b"][0][""]`, `["a.b"][1]`, `["a.b"][1]["x[y]"]`,
		`["a.b"][1]["x[y]"]["q\"r"]`, "z", "z.末尾"}
	var paths []string
	err := root.Walk(func(path string, node *Value) error {
		paths = append(paths, path)
		if got, found, err := root.Get(path); err != nil || !found || got != node {
			t.Fatalf("Get(%q): found=%v err=%v", path, found, err)
		}
		return nil
	})
	if err != nil || !reflect.DeepEqual(paths, want) {
		t.Fatalf("Walk: %q, %v; want %q", paths, err, want)
	}
}

func TestWalkControl(t *testing.T) {
	v := mustParse(t, `{"z":3,"b":[1,2,3],"a":{"hidden":true}}`)
	var paths []string
	err := v.Walk(func(path string, _ *Value) error {
		paths = append(paths, path)
		switch path {
		case "a", "b[0]":
			return SkipChildren
		case "b[1]":
			return StopWalk
		}
		return nil
	})
	if err != nil || !reflect.DeepEqual(paths, []string{"", "a", "b", "b[0]", "b[1]"}) {
		t.Fatalf("Walk: %q, %v", paths, err)
	}
	failure := errors.New("failure")
	if err := v.Walk(func(string, *Value) error { return failure }); err != failure {
		t.Fatalf("callback error: %v", err)
	}
	if err := v.Walk(nil); err == nil {
		t.Fatal("accepted nil visitor")
	}
	if err := (*Value)(nil).Walk(nil); err != ErrNilValue {
		t.Fatal(err)
	}
}

func TestWalkDeepAndCyclic(t *testing.T) {
	v := mustParse(t, strings.Repeat("[", 128)+"null"+strings.Repeat("]", 128))
	count := 0
	err := v.Walk(func(path string, _ *Value) error {
		if path != strings.Repeat("[0]", count) {
			t.Fatalf("unexpected path %q", path)
		}
		count++
		return nil
	})
	if err != nil || count != 129 {
		t.Fatalf("visited %d nodes, err=%v", count, err)
	}
	v = NewArray()
	v.data = []*Value{v}
	if err := v.Walk(func(string, *Value) error { return nil }); err != ErrCycle {
		t.Fatalf("cycle: %v", err)
	}
}

func FuzzWalkPath(f *testing.F) {
	f.Add(`a.b["key"]`)
	f.Add("")
	f.Add("a\nb")
	f.Fuzz(func(t *testing.T, key string) {
		v, err := New(map[string]any{key: []any{1, 2}})
		if err != nil {
			t.Fatal(err)
		}
		err = v.Walk(func(path string, node *Value) error {
			got, ok, err := v.Get(path)
			if err != nil || !ok || got != node {
				t.Fatalf("Get(%q): found=%v err=%v", path, ok, err)
			}
			return nil
		})
		if err != nil {
			t.Fatal(err)
		}
	})
}
