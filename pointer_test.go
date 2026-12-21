package jtree

import (
	"errors"
	"strings"
	"testing"
)

func TestPointerRFC6901(t *testing.T) {
	root := mustParse(t, `{
		"foo":["bar","baz"],"":0,"a/b":1,"c%d":2,"e^f":3,"g|h":4,
		"i\\j":5,"k\"l":6," ":7,"m~n":8,"~1":9,"a.b":[{"":null}]
	}`)
	for _, tc := range []struct{ pointer, path string }{
		{"", ""}, {"/foo", "foo"}, {"/foo/0", "foo[0]"}, {"/", `[""]`},
		{"/a~1b", "a/b"}, {"/c%d", "c%d"}, {"/e^f", "e^f"}, {"/g|h", "g|h"},
		{`/i\j`, `i\j`}, {`/k"l`, `k"l`}, {"/ ", " "}, {"/m~0n", "m~n"},
		{"/~01", "~1"}, {"/a.b/0/", `["a.b"][0][""]`},
	} {
		want := mustGet(t, root, tc.path)
		got, found, err := root.GetPointer(tc.pointer)
		if err != nil || !found || got != want {
			t.Errorf("GetPointer(%q): found=%v err=%v", tc.pointer, found, err)
		}
		p := MustCompilePointer(tc.pointer)
		if got, ok, err := p.Get(root); err != nil || !ok || got != want {
			t.Errorf("compiled %q: found=%v err=%v", tc.pointer, ok, err)
		}
		if text, err := MustCompilePath(tc.path).JSONPointer(); err != nil || text != tc.pointer {
			t.Errorf("JSONPointer(%q) = %q, %v", tc.path, text, err)
		}
	}
}

func TestPointerTokens(t *testing.T) {
	array := mustParse(t, `[1]`)
	obj := mustParse(t, `{"0":2,"01":3,"-":4,"-1":5,"":{"":6}}`)
	p := MustCompilePointer("/0")
	for _, v := range []*Value{array, obj} {
		got, ok, err := p.Get(v)
		if err != nil || !ok || got == nil {
			t.Fatal(ok, err)
		}
	}
	for _, text := range []string{"/01", "/-", "/-1", "//"} {
		if _, ok, err := obj.GetPointer(text); !ok || err != nil {
			t.Errorf("literal key %q: %v, %v", text, ok, err)
		}
	}
	for _, text := range []string{"/1", "/-", "/" + strings.Repeat("9", 100)} {
		if got, ok, err := array.GetPointer(text); got != nil || ok || err != nil {
			t.Errorf("missing %q: %v, %v", text, ok, err)
		}
	}
	for _, text := range []string{"/", "/-1", "/01", "/+1", "/ 0", "/1.0", "/０"} {
		if _, _, err := array.GetPointer(text); !errors.Is(err, ErrInvalidPath) {
			t.Errorf("index %q: %v", text, err)
		}
	}
	for _, text := range []string{"foo", "#/foo", "/a~", "/~2", "/missing/~x", "/\xff"} {
		if _, err := CompilePointer(text); !errors.Is(err, ErrInvalidPath) {
			t.Errorf("CompilePointer(%q): %v", text, err)
		}
		if _, _, err := obj.GetPointer(text); !errors.Is(err, ErrInvalidPath) {
			t.Errorf("GetPointer(%q): %v", text, err)
		}
	}
	if _, _, err := obj.GetPointer("/0/x"); !errors.Is(err, ErrTypeMismatch) {
		t.Fatal(err)
	}
	if _, _, err := p.Get(nil); !errors.Is(err, ErrNilValue) {
		t.Fatal(err)
	}
	if got, err := MustCompilePath("a[-1]").JSONPointer(); got != "" || !errors.Is(err, ErrInvalidPath) {
		t.Fatal(got, err)
	}
}

func BenchmarkPointerLookup(b *testing.B) {
	root, err := Parse(`{"users":[{"profile":{"name":"Alice"}}]}`)
	if err != nil {
		b.Fatal(err)
	}
	const text = "/users/0/profile/name"
	p := MustCompilePointer(text)
	b.Run("String", func(b *testing.B) {
		b.ReportAllocs()
		for i := 0; i < b.N; i++ {
			_, _, _ = root.GetPointer(text)
		}
	})
	b.Run("Compiled", func(b *testing.B) {
		b.ReportAllocs()
		for i := 0; i < b.N; i++ {
			_, _, _ = p.Get(root)
		}
	})
}

func FuzzPointerRoundTrip(f *testing.F) {
	f.Add("a/b~c")
	f.Add(`["x"]`)
	f.Add("")
	f.Add("~01//~1")
	f.Fuzz(func(t *testing.T, key string) {
		v, err := New(map[string]any{key: []any{1, nil}})
		if err != nil {
			t.Fatal(err)
		}
		err = v.Walk(func(path string, node *Value) error {
			text, err := MustCompilePath(path).JSONPointer()
			if err != nil {
				return err
			}
			got, ok, err := v.GetPointer(text)
			if !ok || err != nil || got != node {
				t.Fatalf("path %q pointer %q: %v, %v", path, text, ok, err)
			}
			return nil
		})
		if err != nil {
			t.Fatal(err)
		}
	})
}
