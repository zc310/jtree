package jtree

import (
	"errors"
	"testing"
)

func TestDiff(t *testing.T) {
	for _, tc := range []struct {
		before, after string
		ops           []string
	}{
		{` {"b":"\u0061","a":true}`, `{"a":true,"b":"a"}`, nil},
		{`{"x":1,"x":2}`, `{"x":2}`, nil},
		{`1`, `1.0`, []string{"set:"}},
		{`null`, `[false,1e1000]`, []string{"set:"}},
		{`[0,false,true,3]`, `[0,true]`, []string{"set:[1]", "delete:[3]", "delete:[2]"}},
		{`[]`, `[1,2,null]`, []string{"append:"}},
		{`{"z":1,"a.b":[{"":true}]}`, `{"a.b":[{"":null},2],"new":{}}`,
			[]string{`set:["a.b"][0][""]`, `append:["a.b"]`, "set:new", "delete:z"}},
		{`{"old":null}`, `{"new":null}`, []string{"set:new", "delete:old"}},
	} {
		changes, err := Diff(tc.before, tc.after)
		if err != nil || len(changes) != len(tc.ops) {
			t.Fatalf("%s -> %s: %v, %v", tc.before, tc.after, changes, err)
		}
		for i, change := range changes {
			if got := change.Operation() + ":" + change.Path(); got != tc.ops[i] {
				t.Fatalf("change %d: %s, want %s", i, got, tc.ops[i])
			}
		}
		checkDiff(t, tc.before, tc.after, changes)
	}
}

func checkDiff(t *testing.T, before, after string, changes []Change) {
	t.Helper()
	want, err := Edit(after)
	if err != nil {
		t.Fatal(err)
	}
	got, err := Edit(before, changes...)
	if err != nil || got != want {
		t.Fatalf("Edit(%s): %s, %v; want %s", before, got, err, want)
	}
}

func TestDiffSnapshots(t *testing.T) {
	const before = `{"a":[]}`
	const after = `{"a":[{"id":"one"}],"x":{"y":2}}`
	a, b := []byte(before), []byte(after)
	changes, err := DiffBytes(a, b)
	if err != nil || string(a) != before || string(b) != after {
		t.Fatal(err)
	}
	for _, data := range [][]byte{a, b} {
		for i := range data {
			data[i] = '!'
		}
	}
	checkDiff(t, before, after, changes)
	var parser Parser
	target, err := parser.ParseBytes([]byte(after))
	if err != nil {
		t.Fatal(err)
	}
	changes, err = mustParse(t, before).Diff(target)
	if err != nil {
		t.Fatal(err)
	}
	if err := target.Set("x.y", 4); err != nil {
		t.Fatal(err)
	}
	if _, err := parser.ParseBytes([]byte(`{"a":[{"id":"two"}],"x":{"y":3}}`)); err != nil {
		t.Fatal(err)
	}
	checkDiff(t, before, after, changes)
	checkDiff(t, before, after, changes)
}

func TestDiffErrors(t *testing.T) {
	for _, pair := range [][2]string{{`{`, `null`}, {`[]`, `[] []`}} {
		if changes, err := Diff(pair[0], pair[1]); changes != nil || err == nil {
			t.Fatalf("invalid input: %v, %v", changes, err)
		}
	}
	v := NewArray()
	if _, err := v.Diff(nil); !errors.Is(err, ErrNilValue) {
		t.Fatal(err)
	}
	v.data = []*Value{v}
	for _, pair := range [][2]*Value{{v, NewObject()}, {NewObject(), v}} {
		if changes, err := pair[0].Diff(pair[1]); changes != nil || !errors.Is(err, ErrCycle) {
			t.Fatal(changes, err)
		}
	}
}

func FuzzDiffRoundTrip(f *testing.F) {
	f.Add(`{"a":[1,2],"x":null}`, `{"a":[0],"b":true}`)
	f.Add(`[{}]`, `[{"a.b":null},2,3]`)
	f.Add(`false`, `{"":42}`)
	f.Fuzz(func(t *testing.T, before, after string) {
		changes, err := Diff(before, after)
		if !Valid(before) || !Valid(after) {
			if err == nil || changes != nil {
				t.Fatal("accepted invalid input")
			}
			return
		}
		if err != nil {
			t.Fatal(err)
		}
		checkDiff(t, before, after, changes)
	})
}
