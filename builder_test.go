package jtree

import "testing"

func TestBuilderReuse(t *testing.T) {
	var b Builder
	first := b.String("first")
	a := b.Array(first)
	for i := 0; i < valueBlockSize; i++ {
		b.Append(a, b.Bool(true))
	}
	if got, ok, err := a.At(0); err != nil || !ok || got != first {
		t.Fatal("builder copied or lost a child")
	}
	b.Reset()
	if first.text != "" || a.data != nil || b.Bool(false) != first {
		t.Fatal("builder failed to clear and reuse storage")
	}
	for _, s := range []string{"", "01", " 1", "1 ", "1e", "true"} {
		if v, ok := b.Number(s); ok || v != nil {
			t.Fatalf("accepted %q", s)
		}
	}
	n, ok := b.Number("-1.20e+30")
	if !ok || mustJSON(t, n) != "-1.20e+30" {
		t.Fatal("lost number literal")
	}
}
