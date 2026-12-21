package jtree

import (
	"encoding/json"
	"errors"
	"testing"
)

func TestInsert(t *testing.T) {
	for _, tc := range []struct {
		input, path string
		values      []any
		want        string
	}{
		{`[]`, "[0]", []any{1, 2}, `[1,2]`},
		{`[3]`, "[0]", []any{1, 2}, `[1,2,3]`},
		{`[1, 4]`, "[1]", []any{2, 3}, `[1,2,3,4]`},
		{`[1,2]`, "[2]", []any{3}, `[1,2,3]`},
		{`[1,2]`, "[-2]", []any{false}, `[false,1,2]`},
		{`{"a":[1,3]}`, "a[-1]", []any{2}, `{"a":[1,2,3]}`},
		{`{"a":[[2]]}`, "a[-1][0]", []any{1}, `{"a":[[1,2]]}`},
		{`{}`, "a[0].b[0]", []any{nil}, `{"a":[{"b":[null]}]}`},
		{` [ 2 ] `, "[0]", []any{`[1]`, json.RawMessage(`[1]`)}, `["[1]",[1],2]`},
		{`[1, 2]`, "[1]", nil, `[1,2]`},
		{`{}`, "a[0]", nil, `{"a":[]}`},
	} {
		got, err := Insert(tc.input, tc.path, tc.values...)
		if err != nil || got != tc.want {
			t.Errorf("Insert(%s,%q) = %s, %v; want %s", tc.input, tc.path, got, err, tc.want)
		}
		data := []byte(tc.input)
		out, err := InsertBytes(data, tc.path, tc.values...)
		if err != nil || string(data) != tc.input || string(out) != tc.want {
			t.Fatalf("InsertBytes(%s,%q) = %s, %v", tc.input, tc.path, out, err)
		}
		data[0] = '!'
		if string(out) != tc.want {
			t.Fatal("output aliases input")
		}
		v := mustParse(t, tc.input)
		if err := v.Insert(tc.path, tc.values...); err != nil {
			t.Fatal(err)
		}
		if b, err := v.MarshalJSON(); err != nil || string(b) != tc.want {
			t.Errorf("tree: %s, %v; want %s", b, err, tc.want)
		}
	}
}

func TestInsertErrors(t *testing.T) {
	for _, tc := range []struct {
		input, path string
		want        error
	}{
		{`[]`, "", ErrInvalidPath},
		{`{}`, "x", ErrInvalidPath},
		{`[]`, "[", ErrInvalidPath},
		{`[1]`, "[2]", ErrIndexOutOfRange},
		{`[]`, "[-1]", ErrIndexOutOfRange},
		{`{}`, "missing[1]", ErrIndexOutOfRange},
		{`{"a":null}`, "a[0]", ErrTypeMismatch},
	} {
		got, err := Insert(tc.input, tc.path, 1)
		out, byteErr := InsertBytes([]byte(tc.input), tc.path, 1)
		if got != "" || out != nil || !errors.Is(err, tc.want) || !errors.Is(byteErr, tc.want) {
			t.Errorf("%s %q: %q, %v; %q, %v", tc.input, tc.path, got, err, out, byteErr)
		}
	}
	if got, err := Insert(`[1] true`, "[0]", 0); got != "" || err == nil {
		t.Fatal("accepted invalid suffix")
	}
	v := mustParse(t, `[1,2]`)
	if err := v.Insert("[1]", 3, make(chan int)); err == nil {
		t.Fatal("accepted invalid value")
	}
	if got, _ := v.MarshalJSON(); string(got) != `[1,2]` {
		t.Fatal("partial insertion")
	}
}

func TestInsertReuse(t *testing.T) {
	v := mustParse(t, `[1,4]`)
	p := MustCompilePath("[-1]")
	for _, n := range []int{2, 3} {
		if err := p.Insert(v, n); err != nil {
			t.Fatal(err)
		}
	}
	got, err := Edit(`[1,4]`, WithInsert("[-1]", 2), WithInsert("[-1]", 3))
	b, treeErr := v.MarshalJSON()
	if err != nil || treeErr != nil || got != `[1,2,3,4]` || got != string(b) {
		t.Fatalf("batch %s %v, tree %s %v", got, err, b, treeErr)
	}
}

func FuzzInsert(f *testing.F) {
	f.Add(`[1,2,3]`, "[-2]")
	f.Add(`{"a":[1,2]}`, "a[0]")
	f.Add(`{"a":[[1]]}`, "a[-1][1]")
	f.Fuzz(func(t *testing.T, text, path string) {
		got, err := Insert(text, path, 1, 2)
		want, treeErr := Edit(text, WithInsert(path, 1, 2))
		if treeErr != nil {
			if err == nil || got != "" {
				t.Fatalf("expected failure, got %q", got)
			}
			return
		}
		if err != nil {
			t.Fatal(err)
		}
		canonical, err := Edit(got)
		if err != nil || canonical != want {
			t.Fatalf("got %s, %v; want %s", got, err, want)
		}
	})
}
