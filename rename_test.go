package jtree

import (
	"errors"
	"strings"
	"testing"
)

func TestRename(t *testing.T) {
	for _, tc := range []struct {
		input, path, key, want string
		changed                bool
	}{
		{` {"old" : [1, 2]} `, "old", "new", `{"new":[1,2]}`, true},
		{`{"a":[{},{"id":null}]}`, "a[-1].id", "user.id", `{"a":[{},{"user.id":null}]}`, true},
		{`{"a.b":1}`, `["a.b"]`, "", `{"":1}`, true},
		{`{"":1}`, `[""]`, `a"b`, `{"a\"b":1}`, true},
		{`{"\u0061":1}`, "a", "名字", `{"名字":1}`, true},
		{`{"x":1,"x":2}`, "x", "y", `{"y":2}`, true},
		{`{"a":1}`, "a", "a", `{"a":1}`, false},
		{`{ "b": 1 }`, "a", "b", `{"b":1}`, false},
		{`{"a":[]}`, "a[-2].x", "y", `{"a":[]}`, false},
		{`{}`, "missing.x", "y", `{}`, false},
	} {
		got, err := Rename(tc.input, tc.path, tc.key)
		if err != nil || got != tc.want {
			t.Errorf("Rename(%q, %q, %q): %s, %v; want %s", tc.input, tc.path, tc.key, got, err, tc.want)
		}
		data := []byte(tc.input)
		out, err := RenameBytes(data, tc.path, tc.key)
		if err != nil || string(data) != tc.input || string(out) != tc.want {
			t.Fatalf("RenameBytes: %q, %v", out, err)
		}
		data[0] = '!'
		if string(out) != tc.want {
			t.Fatal("output aliases input")
		}
		v := mustParse(t, tc.input)
		changed, err := v.Rename(tc.path, tc.key)
		b, marshalErr := v.MarshalJSON()
		if err != nil || changed != tc.changed || marshalErr != nil || string(b) != tc.want {
			t.Errorf("tree: %s, %v, %v, %v", b, changed, err, marshalErr)
		}
	}
}

func TestRenameErrors(t *testing.T) {
	for _, tc := range []struct {
		input, path, key string
		want             error
	}{
		{`{"a":1,"b":null}`, "a", "b", ErrKeyExists},
		{`{"\u0062":1,"a":2}`, "a", "b", ErrKeyExists},
		{`{}`, "", "x", ErrInvalidPath},
		{`[1]`, "[0]", "x", ErrInvalidPath},
		{`{}`, "a[", "x", ErrInvalidPath},
		{`{"a":1}`, "a", "\xff", ErrInvalidPath},
		{`{"a":null}`, "a.x", "y", ErrTypeMismatch},
	} {
		got, err := Rename(tc.input, tc.path, tc.key)
		out, byteErr := RenameBytes([]byte(tc.input), tc.path, tc.key)
		if got != "" || out != nil || !errors.Is(err, tc.want) || !errors.Is(byteErr, tc.want) {
			t.Errorf("%s: %q %v, %q %v", tc.input, got, err, out, byteErr)
		}
		v := mustParse(t, tc.input)
		before, _ := v.MarshalJSON()
		changed, err := v.Rename(tc.path, tc.key)
		after, _ := v.MarshalJSON()
		if changed || !errors.Is(err, tc.want) || string(after) != string(before) {
			t.Errorf("failed rename: %s, %v, %v", after, changed, err)
		}
	}
	if got, err := Rename(`{"x":1} []`, "x", "y"); err == nil || got != "" {
		t.Fatal("accepted invalid suffix")
	}
}

func TestRenameReuse(t *testing.T) {
	const input = `{"a":{"id":1}}`
	v := mustParse(t, input)
	old := mustGet(t, v, "a")
	if changed, err := MustCompilePath("a").Rename(v, "x.y"); !changed || err != nil {
		t.Fatal(changed, err)
	}
	if old != mustGet(t, v, `["x.y"]`) {
		t.Fatal("rename copied child")
	}
	got, err := Edit(input, WithRename("a", "x.y"), WithSet(`["x.y"].id`, 2))
	if err != nil || got != `{"x.y":{"id":2}}` {
		t.Fatal(got, err)
	}
}

func FuzzRename(f *testing.F) {
	f.Add(`{"a":1,"b":2}`, "a", "b")
	f.Add(`{"items":[{"x":1}]}`, "items[-1].x", `a.b`)
	f.Add(`{"a":1}`, "a", "")
	f.Fuzz(func(t *testing.T, input, path, key string) {
		got, err := Rename(input, path, key)
		want, treeErr := Edit(input, WithRename(path, key))
		if treeErr != nil {
			if err == nil || got != "" {
				t.Fatalf("expected error, got %q", got)
			}
			return
		}
		if err != nil {
			t.Fatal(err)
		}
		if canonical, err := Edit(got); err != nil || canonical != want {
			t.Fatalf("got %s, %v; want %s", got, err, want)
		}
	})
}

func BenchmarkRename(b *testing.B) {
	data := []byte(`{"old":[` + strings.Repeat("123,", 3000) + `456]}`)
	for _, mode := range []string{"RenameBytes", "Tree"} {
		b.Run(mode, func(b *testing.B) {
			b.ReportAllocs()
			for i := 0; i < b.N; i++ {
				var err error
				if mode == "RenameBytes" {
					_, err = RenameBytes(data, "old", "new")
				} else {
					v, e := ParseBytes(data)
					if e != nil {
						b.Fatal(e)
					}
					if _, err = v.Rename("old", "new"); err == nil {
						_, err = v.MarshalTo(nil)
					}
				}
				if err != nil {
					b.Fatal(err)
				}
			}
		})
	}
}
