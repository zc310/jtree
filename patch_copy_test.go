package jtree

import (
	"errors"
	"strings"
	"testing"
)

func checkCopySize(t *testing.T, item *Value) {
	t.Helper()
	encoded, err := item.MarshalTo(nil)
	if err != nil {
		t.Fatal(err)
	}
	n := len(encoded)
	for _, spare := range []int{0, 1, 100} {
		if got := chargeCopy(item, n+spare); got != spare {
			t.Fatalf("encoded length %d, expected %d bytes left, got %d", n, spare, got)
		}
	}
	if chargeCopy(item, n-1) >= 0 {
		t.Fatalf("accepted %d bytes with budget %d", n, n-1)
	}
}

func TestCopySize(t *testing.T) {
	for _, input := range []string{
		`null`, `false`, `true`, `-0.12300e+123`, `""`, `[]`, `{}`,
		`{"a":[null,false,true,{},[],1e9999],"z":{"a":"中文😀"}}`,
		`{"<a>":"&","\"":"\u2028\u2029","\\":"\b\f\n\r\t\u0000\u001f"}`,
	} {
		checkCopySize(t, mustParse(t, input))
	}
	v := NewObject()
	if err := v.Set(`["x&y"]`, []any{1, "hello", true}); err != nil {
		t.Fatal(err)
	}
	if err := v.Set(`[""]`, nil); err != nil {
		t.Fatal(err)
	}
	checkCopySize(t, v)
}

func TestCumulativeCopyBudget(t *testing.T) {
	v := mustParse(t, `{"src":"<"}`)
	op := patchOperation{op: "copy", from: "/src", path: "/dst"}
	if err := op.compile(); err != nil {
		t.Fatal(err)
	}
	budget := 16 // two copies of "\u003c" including quotes
	for i := 0; i < 2; i++ {
		if err := op.apply(v, &budget); err != nil {
			t.Fatal(err)
		}
	}
	if err := op.apply(v, &budget); !errors.Is(err, ErrPatchLimit) || budget != 0 {
		t.Fatalf("budget=%d, error=%v", budget, err)
	}
}

func TestCopyLimitRollback(t *testing.T) {
	// Each '<' occupies six bytes when serialized. One copy fits, two do not.
	root := NewObject()
	if err := root.Set("src", strings.Repeat("<", patchCopyBudget/12+1)); err != nil {
		t.Fatal(err)
	}
	old := mustGet(t, root, "src")
	p, err := CompilePatch(`[
		{"op":"copy","from":"/src","path":"/first"},
		{"op":"copy","from":"/src","path":"/second"}
	]`)
	if err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 2; i++ {
		err := p.ApplyTo(root)
		if !errors.Is(err, ErrPatchLimit) || !strings.Contains(err.Error(), "operation 2") {
			t.Fatalf("run %d: %v", i, err)
		}
		if n, _ := root.Len(); n != 1 || mustGet(t, root, "src") != old {
			t.Fatal("failed copy changed the original object")
		}
	}
}

func FuzzCopySize(f *testing.F) {
	f.Add("\x00\b\f\n\r\t<&>\\\"")
	f.Add("中文\u2028\u2029😀")
	f.Add("\xff\xfe")
	f.Fuzz(func(t *testing.T, text string) {
		checkCopySize(t, &Value{kind: KindString, text: text})
		if v, err := Parse(text); err == nil {
			checkCopySize(t, v)
		}
	})
}

func BenchmarkPatchCopy(b *testing.B) {
	for _, tc := range []struct {
		name, text string
		budget     int
	}{
		{"Plain", strings.Repeat("a", 64<<10), patchCopyBudget},
		{"Escaped", strings.Repeat("<a>\n", 16<<10), patchCopyBudget},
		{"OverBudget", strings.Repeat("<a>\n", 16<<10), 1024},
	} {
		b.Run(tc.name, func(b *testing.B) {
			root := NewObject()
			if err := root.Set("src", tc.text); err != nil {
				b.Fatal(err)
			}
			op := patchOperation{op: "copy", from: "/src", path: "/dst"}
			if err := op.compile(); err != nil {
				b.Fatal(err)
			}
			b.ReportAllocs()
			b.ResetTimer()
			for i := 0; i < b.N; i++ {
				budget := tc.budget
				err := op.apply(root, &budget)
				if tc.name == "OverBudget" {
					if !errors.Is(err, ErrPatchLimit) {
						b.Fatal(err)
					}
				} else if err != nil {
					b.Fatal(err)
				}
			}
		})
	}
}
