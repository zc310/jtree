package jtree

import (
	"errors"
	"strings"
	"testing"
)

func TestApplyPatch(t *testing.T) {
	for _, tc := range []struct{ input, patch, want string }{
		{` {"a":1} `, `[]`, `{"a":1}`},
		{`{}`, `[{"op":"add","path":"/a","value":null,"ignore":1}]`, `{"a":null}`},
		{`{"a":1}`, `[{"op":"add","path":"/a","value":2}]`, `{"a":2}`},
		{`[1,3]`, `[{"op":"add","path":"/1","value":2},{"op":"add","path":"/-","value":4}]`, `[1,2,3,4]`},
		{`[0,1,2]`, `[{"op":"remove","path":"/1"}]`, `[0,2]`},
		{`{"a/b":{"~":0}}`, `[{"op":"replace","path":"/a~1b/~0","value":true}]`, `{"a/b":{"~":true}}`},
		{`[1,2,3,4]`, `[{"op":"move","from":"/1","path":"/3"}]`, `[1,3,4,2]`},
		{`{"a":1}`, `[{"op":"move","from":"/a","path":"/a"}]`, `{"a":1}`},
		{`{"a":{"b":1}}`, `[{"op":"move","from":"/a/b","path":""}]`, `1`},
		{`{"a":1}`, `[{"op":"copy","from":"","path":"/b"},{"op":"replace","path":"/a","value":2}]`, `{"a":2,"b":{"a":1}}`},
		{`{"a":[0]}`, `[{"op":"copy","from":"/a","path":"/b"},{"op":"remove","path":"/b/0"}]`, `{"a":[0],"b":[]}`},
		{`null`, `[{"op":"add","path":"","value":{"":1}},{"op":"remove","path":"/"}]`, `{}`},
		{`[]`, `[{"op":"replace","path":"","value":null}]`, `null`},
		{`{"a":1,"b":[-0,1.20,1e1000]}`, `[{"op":"test","path":"","value":{"b":[0.0,12e-1,10e999],"a":1.0}}]`, `{"a":1,"b":[-0,1.20,1e1000]}`},
		{`1e99999999999999999999`, `[{"op":"test","path":"","value":10e99999999999999999998}]`, `1e99999999999999999999`},
	} {
		got, err := ApplyPatch(tc.input, tc.patch)
		if err != nil || got != tc.want {
			t.Errorf("%s on %s: %s, %v; want %s", tc.patch, tc.input, got, err, tc.want)
		}
		compiled, err := CompilePatch(tc.patch)
		if err != nil {
			t.Fatal(err)
		}
		if result, err := compiled.Apply(tc.input); err != nil || result != tc.want {
			t.Errorf("compiled %s: %s, %v; want %s", tc.patch, result, err, tc.want)
		}
		data, patch := []byte(tc.input), []byte(tc.patch)
		out, err := ApplyPatchBytes(data, patch)
		if err != nil || string(data) != tc.input || string(patch) != tc.patch {
			t.Fatalf("byte inputs: %s, %s, %v", data, patch, err)
		}
		data[0], patch[0] = '!', '!'
		if string(out) != tc.want {
			t.Fatalf("unexpected or aliased output: %s", out)
		}
		v := mustParse(t, tc.input)
		if err := v.ApplyPatch(tc.patch); err != nil || mustJSON(t, v) != tc.want {
			t.Fatalf("tree: %s, %v", mustJSON(t, v), err)
		}
	}
}

func TestPatchRollback(t *testing.T) {
	const input = `{"a":[1,2],"n":9007199254740993}`
	for _, tc := range []struct {
		op   string
		want error
	}{
		{`{"op":"add","path":"/missing/x","value":1}`, ErrPatchMissing},
		{`{"op":"remove","path":"/absent"}`, ErrPatchMissing},
		{`{"op":"replace","path":"/missing","value":0}`, ErrPatchMissing},
		{`{"op":"test","path":"/n","value":9007199254740992}`, ErrPatchTest},
		{`{"op":"test","path":"/absent","value":null}`, ErrPatchTest},
		{`{"op":"copy","from":"/absent","path":"/x"}`, ErrPatchMissing},
		{`{"op":"move","from":"/a","path":"/a/0"}`, ErrInvalidPath},
		{`{"op":"move","from":"/a/0","path":"/a/2"}`, ErrIndexOutOfRange},
		{`{"op":"remove","path":""}`, ErrInvalidPath},
		{`{"op":"add","path":"/a/01","value":1}`, ErrInvalidPath},
		{`{"op":"add","path":"/n/x","value":1}`, ErrTypeMismatch},
		{`{"op":"replace","path":"/a/-","value":1}`, ErrIndexOutOfRange},
	} {
		patch := `[{"op":"add","path":"/new","value":true},` + tc.op + `]`
		v := mustParse(t, input)
		old := mustGet(t, v, "a")
		err := v.ApplyPatch(patch)
		if !errors.Is(err, tc.want) || !strings.Contains(err.Error(), "operation 2") ||
			mustJSON(t, v) != input || mustGet(t, v, "a") != old {
			t.Errorf("%s: %v, %s", tc.op, err, mustJSON(t, v))
		}
	}
}

func TestInvalidPatch(t *testing.T) {
	for _, patch := range []string{
		``, `{}`, `null`, `[] []`, `[1]`, `[{}]`, `[`, `[{},]`, `[{"op":"remove","path":"/x"}`,
		`[{"op":"add","path":""}]`, `[{"op":"remove","path":null}]`,
		`[{"op":"test","path":"","value":1,"op":"add"}]`,
		`[{"op":"copy","path":"/x"}]`, `[{"op":"bad","path":""}]`,
		`[{"OP":"add","path":"","value":0}]`,
	} {
		got, err := ApplyPatch(`{"x":1}`, patch)
		out, byteErr := ApplyPatchBytes([]byte(`{"x":1}`), []byte(patch))
		if got != "" || err == nil || out != nil || byteErr == nil {
			t.Errorf("accepted patch %q", patch)
		}
	}
	if got, err := ApplyPatch(`{} []`, `[]`); got != "" || err == nil {
		t.Fatal("accepted invalid document")
	}
	budget := 1
	op := patchOperation{op: "copy", from: "", path: "/x"}
	if err := op.compile(); err != nil {
		t.Fatal(err)
	}
	if err := op.apply(NewObject(), &budget); !errors.Is(err, ErrPatchLimit) {
		t.Fatal(err)
	}
}

func TestPatchDepth(t *testing.T) {
	array := strings.Repeat("[", jsonMaxNestingDepth-1) + "0" + strings.Repeat("]", jsonMaxNestingDepth-1)
	text := `{"a":` + array + `,"b":[]}`
	got, err := ApplyPatch(text, `[{"op":"move","from":"/a","path":"/b/0"}]`)
	if got != "" || err == nil {
		t.Fatal("accepted excessively deep result")
	}
}

func FuzzApplyPatch(f *testing.F) {
	f.Add(`[{"op":"replace","path":"/a/0","value":2}]`)
	f.Add(`[{"op":"copy","path":"/x","from":"/a"}]`)
	f.Add(`[{"op":"move","path":"/a/-","from":"/a/0"}]`)
	f.Fuzz(func(t *testing.T, patch string) {
		const input = `{"a":[1,2],"x":null}`
		v := mustParse(t, input)
		err := v.ApplyPatch(patch)
		if err != nil {
			if mustJSON(t, v) != input {
				t.Fatal("partial result")
			}
			return
		}
		if !Valid(patch) || !Valid(mustJSON(t, v)) {
			t.Fatal("invalid patch or output")
		}
	})
}
