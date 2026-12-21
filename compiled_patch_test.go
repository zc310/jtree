package jtree

import (
	"errors"
	"strings"
	"testing"
)

const reusablePatch = `[
	{"op":"test","path":"/version","value":1},
	{"op":"add","path":"/items","value":[{"id":1}]},
	{"op":"copy","from":"/items/0","path":"/items/-"},
	{"op":"replace","path":"/items/1/id","value":2},
	{"op":"move","from":"/items/0","path":"/first"},
	{"op":"remove","path":"/version"}
]`

func TestCompiledPatchIsolation(t *testing.T) {
	data := []byte(reusablePatch)
	p, err := CompilePatchBytes(data)
	if err != nil || string(data) != reusablePatch {
		t.Fatal(err)
	}
	for i := range data {
		data[i] = '!'
	}
	const input = `{"version":1}`
	const want = `{"first":{"id":1},"items":[{"id":2}]}`
	v := mustParse(t, input)
	if err := p.ApplyTo(v); err != nil || mustJSON(t, v) != want {
		t.Fatalf("tree: %s, %v", mustJSON(t, v), err)
	}
	if err := v.Set("first.id", 42); err != nil {
		t.Fatal(err)
	}
	b := []byte(input)
	out, err := p.ApplyBytes(b)
	if err != nil || string(b) != input {
		t.Fatalf("ApplyBytes: %q, %v", b, err)
	}
	b[0] = '!'
	if string(out) != want {
		t.Fatalf("unexpected or aliased output: %s", out)
	}
	for i := 0; i < 4; i++ {
		t.Run("shared", func(t *testing.T) {
			t.Parallel()
			for j := 0; j < 50; j++ {
				if got, err := p.Apply(input); err != nil || got != want {
					t.Fatalf("Apply: %q, %v", got, err)
				}
			}
		})
	}
}

func TestCompiledPatchRollback(t *testing.T) {
	p, err := CompilePatch(`[
		{"op":"replace","path":"/obj","value":{"list":[1]}},
		{"op":"add","path":"/obj/list/-","value":2},
		{"op":"test","path":"/ok","value":true}
	]`)
	if err != nil {
		t.Fatal(err)
	}
	const input = `{"obj":{},"ok":false}`
	v := mustParse(t, input)
	child := mustGet(t, v, "obj")
	err = p.ApplyTo(v)
	if !errors.Is(err, ErrPatchTest) || !strings.Contains(err.Error(), "operation 3") ||
		mustJSON(t, v) != input || mustGet(t, v, "obj") != child {
		t.Fatalf("rollback: %s, %v", mustJSON(t, v), err)
	}
	if got, err := p.Apply(input); got != "" || !errors.Is(err, ErrPatchTest) {
		t.Fatal(got, err)
	}
	if got, err := p.ApplyBytes([]byte(input)); got != nil || !errors.Is(err, ErrPatchTest) {
		t.Fatal(got, err)
	}
	if got, err := p.Apply(`{"obj":null,"ok":true}`); got != `{"obj":{"list":[1,2]},"ok":true}` || err != nil {
		t.Fatalf("reuse after failure: %s, %v", got, err)
	}
}

func TestCompilePatchValidation(t *testing.T) {
	for _, invalid := range []string{
		`[] []`, `[{"op":"unknown","path":""}]`,
		`[{"op":"remove","path":""}]`,
		`[{"op":"add","path":"/x"}]`,
		`[{"op":"remove","path":"bad"}]`,
		`[{"op":"copy","from":"/~2","path":"/x"}]`,
		`[{"op":"move","from":"/a","path":"/a/b"}]`,
		`[{"op":"add","path":"/a","value":1},{}]`,
	} {
		if p, err := CompilePatch(invalid); err == nil || len(p.ops) != 0 {
			t.Errorf("accepted %s", invalid)
		}
	}
	p, err := CompilePatch(`[{"op":"remove","path":"/01"}]`)
	if err != nil {
		t.Fatal(err)
	}
	if got, err := p.Apply(`{"01":1}`); got != "{}" || err != nil {
		t.Fatal(got, err)
	}
	if _, err := p.Apply(`[1,2]`); !errors.Is(err, ErrInvalidPath) {
		t.Fatal(err)
	}
	var empty Patch
	if got, err := empty.Apply(` [ 1 ] `); got != "[1]" || err != nil {
		t.Fatal(got, err)
	}
	if _, err := empty.Apply(`{} []`); err == nil {
		t.Fatal("accepted invalid JSON")
	}
	if err := empty.ApplyTo(nil); !errors.Is(err, ErrNilValue) {
		t.Fatal(err)
	}
}

func BenchmarkPatchReuse(b *testing.B) {
	p, err := CompilePatch(reusablePatch)
	if err != nil {
		b.Fatal(err)
	}
	const input = `{"version":1}`
	for _, mode := range []string{"OneShot", "Compiled"} {
		b.Run(mode, func(b *testing.B) {
			b.ReportAllocs()
			for i := 0; i < b.N; i++ {
				var err error
				if mode == "Compiled" {
					_, err = p.Apply(input)
				} else {
					_, err = ApplyPatch(input, reusablePatch)
				}
				if err != nil {
					b.Fatal(err)
				}
			}
		})
	}
}

func BenchmarkCompilePatch(b *testing.B) {
	b.ReportAllocs()
	for i := 0; i < b.N; i++ {
		if _, err := CompilePatch(reusablePatch); err != nil {
			b.Fatal(err)
		}
	}
}

func FuzzCompilePatchMembers(f *testing.F) {
	f.Add(`{"a":[1,true,null]}`)
	f.Add(`[1,]`)
	f.Add(`"\u0061"`)
	f.Add(`1e9999`)
	f.Fuzz(func(t *testing.T, raw string) {
		// The operation wrapper leaves two fewer levels for the value.
		// A top-level comma could inject another member into this wrapper.
		if !Valid(raw) {
			return
		}
		for _, key := range []string{"value", "extension"} {
			prefix := `[{"op":"add","path":"/x",`
			if key == "extension" {
				prefix += `"value":null,`
			}
			patch := prefix + `"` + key + `":` + raw + `}]`
			p, err := CompilePatch(patch)
			if !Valid(patch) {
				if err == nil {
					t.Fatal("accepted invalid patch")
				}
				continue
			}
			if err != nil {
				t.Fatal(err)
			}
			got, err := p.Apply(`{}`)
			want := `{"x":null}`
			if key == "value" {
				want, _ = Edit(`{"x":` + raw + `}`)
			}
			if err != nil || got != want {
				t.Fatalf("got %s, %v; want %s", got, err, want)
			}
		}
	})
}
