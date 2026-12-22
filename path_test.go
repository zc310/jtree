package jtree

import (
	"encoding/json"
	"errors"
	"math"
	"testing"
	"unicode/utf8"
)

func BenchmarkQuotedPath(b *testing.B) {
	v, err := Parse(`{"a.b":1,"a\"b":2,"中文":3}`)
	if err != nil {
		b.Fatal(err)
	}
	for _, tc := range []struct{ name, path string }{
		{"Plain", `["a.b"]`}, {"Quote", `["a\"b"]`}, {"Chinese", `["中文"]`},
		{"Unicode", `["\u4e2d\u6587"]`},
	} {
		b.Run(tc.name, func(b *testing.B) {
			b.ReportAllocs()
			for i := 0; i < b.N; i++ {
				if _, ok, err := v.Get(tc.path); err != nil || !ok {
					b.Fatal(tc.path, err)
				}
			}
		})
	}
}

func FuzzQuotedPath(f *testing.F) {
	for _, s := range []string{"", `a.b`, `a\"b`, `\\`, `中][文`, `\uD83D\uDE00`, `\udfff`, `\q`, "\xff", "\n"} {
		f.Add(s)
	}
	f.Fuzz(func(t *testing.T, s string) {
		raw := `"` + s + `"`
		var want string
		valid := utf8.ValidString(raw) && json.Unmarshal([]byte(raw), &want) == nil
		parts, err := parsePath("["+raw+"]", nil)
		if !valid {
			// A closing quote can introduce further valid path segments.
			if err == nil && len(parts) > 1 {
				return
			}
			if !errors.Is(err, ErrInvalidPath) {
				t.Fatalf("invalid key %q: %v", raw, err)
			}
			return
		}
		if err != nil || len(parts) != 1 || parts[0].isIndex || parts[0].key != want {
			t.Fatalf("%q: got %v, %v; want %q", raw, parts, err, want)
		}
	})
}

func TestNegativePathIndexes(t *testing.T) {
	v, err := Parse(`[[1],[2,3]]`)
	if err != nil {
		t.Fatal(err)
	}
	if got := v.GetInt("[-1][-2]"); got != 2 {
		t.Fatalf("got %d, want 2", got)
	}
	if err := v.Set("[-1][-1]", 4); err != nil || v.GetInt("[1][1]") != 4 {
		t.Fatalf("set last: %v", err)
	}
	if ok, err := v.Delete("[-1][-2]"); !ok || err != nil || v.GetInt("[1][0]") != 4 {
		t.Fatalf("delete penultimate: %v, %v", ok, err)
	}
	if _, ok, err := v.Get("[-3]"); ok || err != nil {
		t.Fatalf("out-of-range get: %v, %v", ok, err)
	}
	if ok, err := v.Delete("[-3][0]"); ok || err != nil {
		t.Fatalf("out-of-range delete: %v, %v", ok, err)
	}
	if err := v.Set("[-1][-2]", 5); !errors.Is(err, ErrIndexOutOfRange) || v.GetInt("[1][0]") != 4 {
		t.Fatalf("out-of-range set: %v", err)
	}
}

func TestPathReadWrite(t *testing.T) {
	root := NewObject()
	entries := []struct {
		path  string
		value any
	}{
		{"user.name", "Alice"},
		{"user.age", int64(18)},
		{"items[0].name", "first"},
		{"items[1].name", "second"},
		{`["a.b"]`, "dot"},
		{`["a[0]"]`, "brackets"},
		{`[""]`, "empty key"},
		{`["quote\"slash\\"]`, "escaped"},
		{`["\u4f60\u597d"]`, "unicode"},
		{"missingIsNull", nil},
	}
	for _, entry := range entries {
		if err := root.Set(entry.path, entry.value); err != nil {
			t.Fatalf("Set(%q): %v", entry.path, err)
		}
		got := mustGet(t, root, entry.path)
		want, err := New(entry.value)
		if err != nil {
			t.Fatal(err)
		}
		if mustJSON(t, got) != mustJSON(t, want) {
			t.Errorf("Get(%q) = %s, want %s", entry.path, mustJSON(t, got), mustJSON(t, want))
		}
	}
	if !mustGet(t, root, "missingIsNull").IsNull() {
		t.Fatal("expected null")
	}
	for _, path := range []string{"missing", "unknown.nested", "items[2]"} {
		if value, found, err := root.Get(path); err != nil || found || value != nil {
			t.Errorf("Get(%q) = %v, %v, %v", path, value, found, err)
		}
	}
	if _, _, err := root.Get("user.name.child"); !errors.Is(err, ErrTypeMismatch) {
		t.Fatalf("Get through scalar error = %v", err)
	}
	if item := mustGet(t, root, ""); item != root {
		t.Fatal("empty path did not return root")
	}
	array := NewArray()
	if err := array.Set(`[0][0]["x"]`, 7); err != nil {
		t.Fatal(err)
	}
	if got := mustJSON(t, array); got != `[[{"x":7}]]` {
		t.Fatalf("nested root array = %s", got)
	}
}

func TestInvalidPaths(t *testing.T) {
	root := NewObject()
	paths := []string{
		".a", "a.", "a..b", "a.[0]", "a[]", "a[", "a]", "a[0]tail",
		"a[-0]", "a[-]", "a[--1]", "a[+1]", "a[1.2]", `a['x']`, `a["unterminated]`,
		`a["bad\q"]`, `a["x"`, "a[9999999999999999999999999999999999]",
		string([]byte{0xff}),
	}
	for _, path := range paths {
		t.Run(path, func(t *testing.T) {
			if _, _, err := root.Get(path); !errors.Is(err, ErrInvalidPath) {
				t.Errorf("Get(%q): %v", path, err)
			}
			if err := root.Set(path, 1); !errors.Is(err, ErrInvalidPath) {
				t.Errorf("Set(%q): %v", path, err)
			}
			if _, err := root.Delete(path); !errors.Is(err, ErrInvalidPath) {
				t.Errorf("Delete(%q): %v", path, err)
			}
		})
	}
	if got := mustJSON(t, root); got != `{}` {
		t.Fatalf("invalid paths changed root: %s", got)
	}
}

func TestSetFailureDoesNotMutate(t *testing.T) {
	root := mustParse(t, `{"user":{"age":18},"items":[],"nil":null}`)
	before := mustJSON(t, root)
	for _, tc := range []struct {
		path string
		item any
		want error
	}{
		{"user.age.name", "x", ErrTypeMismatch},
		{"nil.name", "x", ErrTypeMismatch},
		{"items[1]", "x", ErrIndexOutOfRange},
		{"missing[1].x", "x", ErrIndexOutOfRange},
		{"new.deep[0].items[2].x", "x", ErrIndexOutOfRange},
		{"valid", math.NaN(), nil},
	} {
		err := root.Set(tc.path, tc.item)
		if err == nil || tc.want != nil && !errors.Is(err, tc.want) {
			t.Errorf("Set(%q) error = %v, want %v", tc.path, err, tc.want)
		}
		if got := mustJSON(t, root); got != before {
			t.Fatalf("Set(%q) changed root: %s", tc.path, got)
		}
	}
}

func TestSetCopiesAndReplacesRoot(t *testing.T) {
	root := NewObject()
	external := mustParse(t, `{"x":1}`)
	if err := root.Set("obj", external); err != nil {
		t.Fatal(err)
	}
	if err := external.Set("x", 2); err != nil {
		t.Fatal(err)
	}
	if got, _ := mustGet(t, root, "obj.x").Int64(); got != 1 {
		t.Fatalf("Set shared a value: %d", got)
	}
	if err := root.Set("", []int{1, 2}); err != nil {
		t.Fatal(err)
	}
	if got := mustJSON(t, root); got != `[1,2]` {
		t.Fatalf("root replacement = %s", got)
	}
}

func TestDeepPath(t *testing.T) {
	root := NewObject()
	path := "a.b.c.d.e.f.g.h.i.j[0].value"
	if err := root.Set(path, "deep"); err != nil {
		t.Fatal(err)
	}
	if got, err := mustGet(t, root, path).String(); err != nil || got != "deep" {
		t.Fatalf("deep path = %q, %v", got, err)
	}
	if deleted, err := root.Delete(path); err != nil || !deleted {
		t.Fatalf("Delete deep path = %v, %v", deleted, err)
	}
}

type mutatingMarshaler struct{ root *Value }

func (m mutatingMarshaler) MarshalJSON() ([]byte, error) {
	if err := m.root.Set("", nil); err != nil {
		return nil, err
	}
	return []byte("1"), nil
}

func TestAppendValidatesAfterCustomMarshaler(t *testing.T) {
	root := NewArray()
	err := root.Append(mutatingMarshaler{root: root})
	if !errors.Is(err, ErrTypeMismatch) || !root.IsNull() {
		t.Fatalf("Append after marshaler changed root: kind=%v err=%v", root.Kind(), err)
	}
}

func TestSetValidatesAfterCustomMarshaler(t *testing.T) {
	root := NewObject()
	err := root.Set("field", mutatingMarshaler{root: root})
	if !errors.Is(err, ErrTypeMismatch) {
		t.Fatalf("Set after marshaler changed root = %v", err)
	}
	if !root.IsNull() {
		t.Fatal("expected the marshaler's own mutation")
	}
}

func TestDelete(t *testing.T) {
	root := mustParse(t, `{"items":[1,2,3],"null":null}`)
	if deleted, err := root.Delete("null"); err != nil || !deleted {
		t.Fatalf("Delete null = %v, %v", deleted, err)
	}
	if deleted, err := root.Delete("items[1]"); err != nil || !deleted {
		t.Fatalf("Delete index = %v, %v", deleted, err)
	}
	if got := mustJSON(t, root); got != `{"items":[1,3]}` {
		t.Fatalf("after Delete = %s", got)
	}
	for _, path := range []string{"null", "absent.child", "items[9]"} {
		if deleted, err := root.Delete(path); err != nil || deleted {
			t.Errorf("Delete(%q) = %v, %v", path, deleted, err)
		}
	}
	if _, err := root.Delete("items[0].child"); !errors.Is(err, ErrTypeMismatch) {
		t.Fatalf("Delete through scalar = %v", err)
	}
	if _, err := root.Delete(""); !errors.Is(err, ErrInvalidPath) {
		t.Fatalf("Delete root = %v", err)
	}
}

func FuzzPathOperations(f *testing.F) {
	for _, path := range []string{"", "a.b", `[0]["a.b"]`, `a["x\"y"]`, "a[2]", "a..b", "[]", "\xff"} {
		f.Add(path)
	}
	f.Fuzz(func(t *testing.T, path string) {
		root := NewObject()
		before := mustJSON(t, root)
		err := root.Set(path, "value")
		if err != nil && mustJSON(t, root) != before {
			t.Fatalf("failed Set(%q) changed root", path)
		}
		if err == nil {
			if _, found, err := root.Get(path); err != nil || !found {
				t.Fatalf("Get(%q) after Set: found=%v err=%v", path, found, err)
			}
		}
		_, _, _ = root.Get(path)
		_, _ = root.Delete(path)
	})
}
