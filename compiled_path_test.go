package jtree

import (
	"errors"
	"testing"
)

func TestCompiledPath(t *testing.T) {
	p := MustCompilePath(`items[-1]["a.b"]`)
	items := MustCompilePath("items")
	v := NewObject()
	for i := 1; i <= 3; i++ {
		if err := items.Append(v, NewObject()); err != nil {
			t.Fatal(err)
		}
		if err := p.Set(v, i); err != nil {
			t.Fatal(err)
		}
		if _, ok, err := p.Get(v); err != nil || !ok {
			t.Fatalf("Get: %v, %v", ok, err)
		}
	}
	if ok, err := p.Delete(v); !ok || err != nil {
		t.Fatalf("Delete: %v, %v", ok, err)
	}
	if err := items.Append(v, 4, make(chan int)); err == nil {
		t.Fatal("accepted unsupported value")
	}
	data, err := v.MarshalJSON()
	if err != nil || string(data) != `{"items":[{"a.b":1},{"a.b":2},{}]}` {
		t.Fatalf("got %s, %v", data, err)
	}
}

func TestCompiledAppendMarshaler(t *testing.T) {
	p := MustCompilePath("items")
	v := mustParse(t, `{"items":1}`)
	if err := p.Append(v, mutatingMarshaler{root: v}); !errors.Is(err, ErrTypeMismatch) || v.IsNull() {
		t.Fatal("invalid target should fail before invoking the marshaler")
	}
	v = mustParse(t, `{"items":[]}`)
	if err := p.Append(v, mutatingMarshaler{root: v}); !errors.Is(err, ErrTypeMismatch) || !v.IsNull() {
		t.Fatal("append should recheck the target after conversion")
	}
}

func TestCompiledRoot(t *testing.T) {
	var p Path
	v := NewObject()
	if err := p.Set(v, 1); err != nil {
		t.Fatal(err)
	}
	if got, ok, err := p.Get(v); got != v || !ok || err != nil {
		t.Fatal("zero path must select root")
	}
	if _, err := p.Delete(v); !errors.Is(err, ErrInvalidPath) {
		t.Fatal(err)
	}
	if err := p.Append(v, 2); !errors.Is(err, ErrTypeMismatch) {
		t.Fatal(err)
	}
	if _, _, err := p.Get(nil); !errors.Is(err, ErrNilValue) {
		t.Fatal(err)
	}
	if _, err := CompilePath("a["); !errors.Is(err, ErrInvalidPath) {
		t.Fatal(err)
	}
	defer func() {
		if recover() == nil {
			t.Error("MustCompilePath did not panic")
		}
	}()
	MustCompilePath("a[")
}

func TestSharedPath(t *testing.T) {
	p := MustCompilePath("[-1]")
	for _, input := range []string{`[0]`, `[0,0]`, `[0,0,0]`} {
		input := input
		t.Run(input, func(t *testing.T) {
			t.Parallel()
			v := mustParse(t, input)
			for i := 1; i <= 100; i++ {
				if err := p.Set(v, i); err != nil || v.GetInt("[-1]") != i {
					t.Fatalf("Set: %v", err)
				}
			}
		})
	}
}

func BenchmarkPathLookup(b *testing.B) {
	v, err := Parse(`{"users":[{"profile":{"name":"Alice"}}]}`)
	if err != nil {
		b.Fatal(err)
	}
	const path = "users[-1].profile.name"
	p := MustCompilePath(path)
	b.Run("String", func(b *testing.B) {
		b.ReportAllocs()
		for i := 0; i < b.N; i++ {
			_, _, _ = v.Get(path)
		}
	})
	b.Run("Compiled", func(b *testing.B) {
		b.ReportAllocs()
		for i := 0; i < b.N; i++ {
			_, _, _ = p.Get(v)
		}
	})
}
