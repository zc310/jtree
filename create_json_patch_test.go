package jtree

import (
	"errors"
	"strings"
	"testing"
)

func TestCreatePatch(t *testing.T) {
	for _, tc := range []struct{ before, after, want string }{
		{`{"a":1,"b":"\u0061"}`, `{"b":"a","a":1}`, `[]`},
		{`false`, `null`, `[{"op":"replace","path":"","value":null}]`},
		{`null`, `[1]`, `[{"op":"replace","path":"","value":[1]}]`},
		{`{"x":1}`, `{"x":1.0}`, `[{"op":"replace","path":"/x","value":1.0}]`},
		{`{"a":null}`, `{"b":null}`, `[{"op":"remove","path":"/a"},{"op":"add","path":"/b","value":null}]`},
		{`{"":{}}`, `{"":{"a/b~":42}}`, `[{"op":"add","path":"//a~1b~0","value":42}]`},
		{`{"0":1}`, `{"0":2}`, `[{"op":"replace","path":"/0","value":2}]`},
		{`[1,4,5]`, `[1,2,3,4,5]`, `[{"op":"add","path":"/1","value":2},{"op":"add","path":"/2","value":3}]`},
		{`[0,1,2,3]`, `[0,3]`, `[{"op":"remove","path":"/2"},{"op":"remove","path":"/1"}]`},
		{`[1]`, `[1,2,null]`, `[{"op":"add","path":"/-","value":2},{"op":"add","path":"/-","value":null}]`},
		{`[1,1]`, `[1,1,1]`, `[{"op":"add","path":"/-","value":1}]`},
		{`[1,1,1]`, `[1,1]`, `[{"op":"remove","path":"/2"}]`},
		{`{"a":[{"b":1},2]}`, `{"a":[{"b":3},4,2]}`, `[{"op":"replace","path":"/a/0/b","value":3},{"op":"add","path":"/a/1","value":4}]`},
	} {
		patch, err := CreatePatch(tc.before, tc.after)
		if err != nil || patch != tc.want {
			t.Fatalf("%s -> %s: %s, %v; want %s", tc.before, tc.after, patch, err, tc.want)
		}
		a, b := []byte(tc.before), []byte(tc.after)
		out, err := CreatePatchBytes(a, b)
		if err != nil || string(a) != tc.before || string(b) != tc.after {
			t.Fatal("byte inputs changed or failed:", err)
		}
		a[0], b[0] = '!', '!'
		if string(out) != tc.want {
			t.Fatalf("unexpected or aliased output %s", out)
		}
		left, right := mustParse(t, tc.before), mustParse(t, tc.after)
		text, err := left.CreatePatch(right)
		if err != nil || text != patch {
			t.Fatalf("tree: %s, %v", text, err)
		}
		if err := left.ApplyPatch(text); err != nil || mustJSON(t, left) != mustJSON(t, right) {
			t.Fatalf("apply %s: %s, %v", text, mustJSON(t, left), err)
		}
	}
}

func TestCreatePatchErrors(t *testing.T) {
	for _, pair := range [][2]string{{`{`, `null`}, {`0`, `[] []`}} {
		if out, err := CreatePatch(pair[0], pair[1]); err == nil || out != "" {
			t.Fatal(out, err)
		}
		if out, err := CreatePatchBytes([]byte(pair[0]), []byte(pair[1])); err == nil || out != nil {
			t.Fatal(out, err)
		}
	}
	v := NewArray()
	if _, err := v.CreatePatch(nil); !errors.Is(err, ErrNilValue) {
		t.Fatal(err)
	}
	v.data = []*Value{v}
	if _, err := NewObject().CreatePatch(v); !errors.Is(err, ErrCycle) {
		t.Fatal(err)
	}
	deep := strings.Repeat("[", jsonMaxNestingDepth) + strings.Repeat("]", jsonMaxNestingDepth)
	if out, err := CreatePatch("null", deep); err == nil || out != "" {
		t.Fatal("operation wrapper exceeded JSON depth")
	}
}

func FuzzCreatePatch(f *testing.F) {
	f.Add(`{"a":[1,2]}`, `{"a":[0,1,2],"x":null}`)
	f.Add(`[1,2,3,4]`, `[2,4]`)
	f.Add(`{"x":"old"}`, `{"a/b~0":"new"}`)
	f.Add(`true`, `null`)
	f.Fuzz(func(t *testing.T, before, after string) {
		// Allow room for the operation wrapper even if every pair of bytes
		// in the target opens and closes a nested array.
		if len(after) > 2*(jsonMaxNestingDepth-2) {
			t.Skip()
		}
		patch, err := CreatePatch(before, after)
		if !Valid(before) || !Valid(after) {
			if err == nil || patch != "" {
				t.Fatal("accepted invalid input")
			}
			return
		}
		if err != nil {
			t.Fatal(err)
		}
		want, err := Edit(after)
		if err != nil {
			t.Fatal(err)
		}
		got, err := ApplyPatch(before, patch)
		if err != nil || got != want {
			t.Fatalf("patch %s produced %s, %v; want %s", patch, got, err, want)
		}
		compiled, err := CompilePatch(patch)
		if err != nil {
			t.Fatal(err)
		}
		var parser Parser
		buffered, err := parser.CreatePatchBytesInto(nil, []byte(before), []byte(after))
		if err != nil || string(buffered) != patch {
			t.Fatalf("buffered: %s, %v; want %s", buffered, err, patch)
		}
		var dst []byte
		data := []byte(before)
		for i := 0; i < 2; i++ {
			if got, err := compiled.Apply(before); err != nil || got != want {
				t.Fatalf("compiled patch %s (run %d): %s, %v; want %s", patch, i, got, err, want)
			}
			dst, err = parser.ApplyPatchBytesInto(dst, data, compiled)
			if err != nil || string(dst) != want || string(data) != before {
				t.Fatalf("buffered patch %s (run %d): %s, %v; want %s", patch, i, dst, err, want)
			}
		}
	})
}
