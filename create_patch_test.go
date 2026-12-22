package jtree

import (
	"errors"
	"strings"
	"testing"
)

func TestCreateMergePatch(t *testing.T) {
	for _, tc := range []struct{ before, after, want string }{
		{`{"x":1,"a":null}`, `{"a":null,"x":1}`, `{}`},
		{`{"a":null}`, `{}`, `{"a":null}`},
		{`{"a":{"x":1,"y":2},"z":1}`, `{"a":{"y":2,"k":true},"z":1}`, `{"a":{"k":true,"x":null}}`},
		{`{"a":{"x":1}}`, `{"a":{}}`, `{"a":{"x":null}}`},
		{`{"a":[1]}`, `{"a":{},"b":{}}`, `{"a":{},"b":{}}`},
		{`{"a":1}`, `{"a":1.0}`, `{"a":1.0}`},
		{`{"a.b":1}`, `{"":false}`, `{"":false,"a.b":null}`},
		{`{"a":[{"x":1,"b":2}]}`, `{"a":[{"b":2,"x":1}]}`, `{}`},
		{`{"a":[1]}`, `{"a":[1,null,{"k":null}]}`, `{"a":[1,null,{"k":null}]}`},
		{`null`, `{}`, `{}`},
		{`[1]`, `[1]`, `[1]`},
		{`true`, `true`, `true`},
		{`{}`, `null`, `null`},
		{`"a"`, `"b"`, `"b"`},
	} {
		patch, err := CreateMergePatch(tc.before, tc.after)
		if err != nil || patch != tc.want {
			t.Fatalf("%s -> %s: got %s, %v; want %s", tc.before, tc.after, patch, err, tc.want)
		}
		a, b := []byte(tc.before), []byte(tc.after)
		out, err := CreateMergePatchBytes(a, b)
		if err != nil || string(a) != tc.before || string(b) != tc.after {
			t.Fatalf("byte inputs: %s %s, %v", a, b, err)
		}
		a[0], b[0] = '!', '!'
		if string(out) != tc.want {
			t.Fatalf("unexpected or aliased patch %s", out)
		}
		left, right := mustParse(t, tc.before), mustParse(t, tc.after)
		tree, err := left.CreateMergePatch(right)
		if err != nil || mustJSON(t, tree) != tc.want {
			t.Fatalf("tree patch: %v, %v", tree, err)
		}
		if err := left.MergePatch(tree); err != nil || mustJSON(t, left) != mustJSON(t, right) {
			t.Fatalf("round trip: %s, %v", mustJSON(t, left), err)
		}
	}
}

func TestCreateMergePatchErrors(t *testing.T) {
	for _, tc := range []struct{ before, after, path string }{
		{`{}`, `{"x":null}`, "x"},
		{`{"a":true}`, `{"a":null}`, "a"},
		{`{"a":1}`, `{"a":{"x.y":null}}`, `a["x.y"]`},
		{`[]`, `{"":{"k":null}}`, `[""].k`},
	} {
		text, err := CreateMergePatch(tc.before, tc.after)
		if text != "" || !errors.Is(err, ErrUnrepresentablePatch) || !strings.Contains(err.Error(), tc.path) {
			t.Fatalf("expected error at %s: %q, %v", tc.path, text, err)
		}
		out, err := CreateMergePatchBytes([]byte(tc.before), []byte(tc.after))
		if out != nil || !errors.Is(err, ErrUnrepresentablePatch) {
			t.Fatalf("unexpected bytes: %s, %v", out, err)
		}
	}
	for _, pair := range [][2]string{{`{`, `null`}, {`null`, `{} []`}} {
		if patch, err := CreateMergePatch(pair[0], pair[1]); patch != "" || err == nil {
			t.Fatalf("accepted invalid JSON: %s, %v", patch, err)
		}
	}
	v := NewArray()
	if _, err := v.CreateMergePatch(nil); !errors.Is(err, ErrNilValue) {
		t.Fatal(err)
	}
	v.data = []*Value{v}
	if _, err := NewObject().CreateMergePatch(v); !errors.Is(err, ErrCycle) {
		t.Fatal(err)
	}
}

func TestMergePatchBorrowedKeys(t *testing.T) {
	const before = `{"gone":1,"same":{"x":2},"keep":0}`
	const after = `{"added":3,"same":{"x":4},"keep":0}`
	for mask := 0; mask < 4; mask++ {
		var a, b Parser
		left, err := a.ParseBytes([]byte(before))
		if err != nil {
			t.Fatal(err)
		}
		right, err := b.ParseBytes([]byte(after))
		if err != nil {
			t.Fatal(err)
		}
		if mask&1 != 0 {
			left.mutableObject()
		}
		if mask&2 != 0 {
			right.mutableObject()
		}
		patch, err := left.CreateMergePatch(right)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := a.ParseBytes([]byte(after)); err != nil {
			t.Fatal(err)
		}
		if _, err := b.ParseBytes([]byte(before)); err != nil {
			t.Fatal(err)
		}
		if got := mustJSON(t, patch); got != `{"added":3,"gone":null,"same":{"x":4}}` {
			t.Fatalf("storage %d: %s", mask, got)
		}
	}
}

func TestCreateMergePatchSnapshot(t *testing.T) {
	var p Parser
	target, err := p.ParseBytes([]byte(`{"list":[{"a":"one"}]}`))
	if err != nil {
		t.Fatal(err)
	}
	patch, err := NewObject().CreateMergePatch(target)
	if err != nil {
		t.Fatal(err)
	}
	if err := target.Set("list[0].a", "two"); err != nil {
		t.Fatal(err)
	}
	if _, err := p.ParseBytes([]byte(`{"next":[{"b":"new"}]}`)); err != nil {
		t.Fatal(err)
	}
	if got := mustJSON(t, patch); got != `{"list":[{"a":"one"}]}` {
		t.Fatal(got)
	}
}

func FuzzCreateMergePatch(f *testing.F) {
	f.Add(`{"a":1,"b":null}`, `{"a":null,"c":{"x":true}}`)
	f.Add(`[{}]`, `[{"a":null}]`)
	f.Add(`false`, `{"a":{"x":null}}`)
	f.Fuzz(func(t *testing.T, before, original string) {
		// Applying a valid patch guarantees the target is representable.
		after, err := MergePatch(before, original)
		if err != nil {
			return
		}
		patch, err := CreateMergePatch(before, after)
		if err != nil {
			t.Fatal(err)
		}
		var p Parser
		buffered, err := p.CreateMergePatchBytesInto(nil, []byte(before), []byte(after))
		if err != nil || string(buffered) != patch {
			t.Fatalf("buffered: %s, %v; want %s", buffered, err, patch)
		}
		got, err := MergePatch(before, patch)
		if err != nil || got != after {
			t.Fatalf("generated %s: got %s, %v; want %s", patch, got, err, after)
		}
	})
}
