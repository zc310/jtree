package jtree

import (
	"errors"
	"testing"
)

const getterDoc = `{"id":1,"user":{"profile":{"id":2},"items":[{"id":3},{"id":4}]},"中文":{"a.b":5},"a":{"b":{"c":{"d":{"e":{"f":{"g":{"h":{"id":6}}}}}}}}}`

func BenchmarkValueGetPath(b *testing.B) {
	v, err := Parse(getterDoc)
	if err != nil {
		b.Fatal(err)
	}
	for _, path := range []string{"id", "user.profile.id", "user.items[-1].id", "a.b.c.d.e.f.g.h.id", "missing.b.c.d.e.f.g.h.id"} {
		want := path != "missing.b.c.d.e.f.g.h.id"
		b.Run(path, func(b *testing.B) {
			b.ReportAllocs()
			for i := 0; i < b.N; i++ {
				if _, ok, err := v.Get(path); err != nil || ok != want {
					b.Fatal(path, err)
				}
			}
		})
	}
}

func TestGetInvalidSuffix(t *testing.T) {
	v := mustParse(t, getterDoc)
	for _, prefix := range []string{"missing", "id.x", "user.items[20]", "user.items[0].id[0]"} {
		for _, suffix := range []string{".", "[-0]", `["\q"]`, ".\xff", ".x..y"} {
			path := prefix + suffix
			if got, ok, err := v.Get(path); got != nil || ok || !errors.Is(err, ErrInvalidPath) {
				t.Errorf("%q: got %v, %v, %v", path, got, ok, err)
			}
		}
	}
}

func BenchmarkTypedPath(b *testing.B) {
	v, err := Parse(getterDoc)
	if err != nil {
		b.Fatal(err)
	}
	for _, tc := range []struct {
		name, path string
		want       int
	}{
		{"Single", "id", 1},
		{"Nested", "user.profile.id", 2},
		{"Index", "user.items[0].id", 3},
		{"Negative", "user.items[-1].id", 4},
		{"Deep", "a.b.c.d.e.f.g.h.id", 6},
		{"Missing", "missing.items[0].id", 0},
		{"Mismatch", "id.profile.id", 0},
	} {
		b.Run(tc.name, func(b *testing.B) {
			b.ReportAllocs()
			for i := 0; i < b.N; i++ {
				if got := v.GetInt(tc.path); got != tc.want {
					b.Fatalf("%s: got %d", tc.path, got)
				}
			}
		})
	}
}

func TestTypedPathBoundaries(t *testing.T) {
	v := mustParse(t, `{"�":9,"a":[{"":1},{"":2}]}`)
	for _, path := range []string{"\xff", "[\"\xff\"]", "a[-0]", "a[-3]", `a.[0]`, `a[-1].[""]`, `a[-1][""].`} {
		if got := Get[*Value](v, path); got != nil {
			t.Errorf("unexpected match for %q", path)
		}
	}
	if v.GetInt(`a[-2][""]`) != 1 || v.GetInt(`a[-1][""]`) != 2 || v.GetInt(`["\ud800"]`) != 9 {
		t.Fatal("negative index or quoted key mismatch")
	}
}

func FuzzTypedPath(f *testing.F) {
	for _, path := range []string{"", "id", "user.items[-1].id", "user.items[01]", "user.items[-0]",
		`中文["a.b"]`, `["\u4e2d文"]["a.b"]`, `user.["items"]`, `user.items[0]id`,
		"user.items[1].", "user..items", "user.items[0][", "\xff", "id.x", "[0].id"} {
		f.Add(path)
	}
	root, err := Parse(getterDoc)
	if err != nil {
		f.Fatal(err)
	}
	items, _, _ := root.Get("user.items")
	f.Fuzz(func(t *testing.T, path string) {
		for _, v := range []*Value{root, items} {
			want, found, err := v.Get(path)
			p, compileErr := CompilePath(path)
			if compileErr != nil {
				if !errors.Is(err, ErrInvalidPath) || found || want != nil {
					t.Fatalf("invalid path %q: found=%v err=%v", path, found, err)
				}
			} else {
				node, ok, compiledErr := p.Get(v)
				if node != want || ok != found || (err == nil) != (compiledErr == nil) ||
					(err != nil && err.Error() != compiledErr.Error()) {
					t.Fatalf("compiled lookup differs for %q: %v vs %v", path, err, compiledErr)
				}
			}
			if got := v.getNode(path); got != want {
				t.Fatalf("path %q: got %p, want %p", path, got, want)
			}
		}
	})
}
