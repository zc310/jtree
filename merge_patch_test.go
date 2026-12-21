package jtree

import (
	"encoding/json"
	"errors"
	"testing"
)

func TestMergePatchRFC7396(t *testing.T) {
	// RFC 7396, Appendix A.
	for _, tc := range []struct{ target, patch, want string }{
		{`{"a":"b"}`, `{"a":"c"}`, `{"a":"c"}`},
		{`{"a":"b"}`, `{"b":"c"}`, `{"a":"b","b":"c"}`},
		{`{"a":"b"}`, `{"a":null}`, `{}`},
		{`{"a":"b","b":"c"}`, `{"a":null}`, `{"b":"c"}`},
		{`{"a":["b"]}`, `{"a":"c"}`, `{"a":"c"}`},
		{`{"a":"c"}`, `{"a":["b"]}`, `{"a":["b"]}`},
		{`{"a":{"b":"c"}}`, `{"a":{"b":"d","c":null}}`, `{"a":{"b":"d"}}`},
		{`{"a":[{"b":"c"}]}`, `{"a":[1]}`, `{"a":[1]}`},
		{`["a","b"]`, `["c","d"]`, `["c","d"]`},
		{`{"a":"b"}`, `["c"]`, `["c"]`},
		{`{"a":"foo"}`, `null`, `null`},
		{`{"a":"foo"}`, `"bar"`, `"bar"`},
		{`{"e":null}`, `{"a":1}`, `{"a":1,"e":null}`},
		{`[1,2]`, `{"a":"b","c":null}`, `{"a":"b"}`},
		{`{}`, `{"a":{"bb":{"ccc":null}}}`, `{"a":{"bb":{}}}`},
	} {
		text, err := MergePatch(tc.target, tc.patch)
		if err != nil || text != tc.want {
			t.Errorf("MergePatch(%s, %s): %s, %v; want %s", tc.target, tc.patch, text, err, tc.want)
		}
		data, patch := []byte(tc.target), []byte(tc.patch)
		out, err := MergePatchBytes(data, patch)
		if err != nil || string(data) != tc.target || string(patch) != tc.patch {
			t.Fatalf("MergePatchBytes: %s, %s, %v", data, patch, err)
		}
		data[0], patch[0] = '!', '!'
		if string(out) != tc.want {
			t.Errorf("MergePatchBytes: %s, want %s", out, tc.want)
		}
		v := mustParse(t, tc.target)
		if err := v.MergePatch(json.RawMessage(tc.patch)); err != nil || mustJSON(t, v) != tc.want {
			t.Errorf("Value.MergePatch(%s): %s, %v", tc.patch, mustJSON(t, v), err)
		}
	}
}

func TestMergePatchOwnership(t *testing.T) {
	v := mustParse(t, `{"parent":{"old":1,"keep":2},"a.b":3}`)
	child := mustGet(t, v, "parent")
	patch := mustParse(t, `{"parent":{"old":null,"list":[null,{"k":null}]},"a.b":null}`)
	if err := v.MergePatch(patch); err != nil {
		t.Fatal(err)
	}
	if err := patch.Set("parent.list[0]", 42); err != nil {
		t.Fatal(err)
	}
	if child != mustGet(t, v, "parent") || mustJSON(t, v) != `{"parent":{"keep":2,"list":[null,{"k":null}]}}` {
		t.Fatal(mustJSON(t, v))
	}
	if err := v.MergePatch(`{"x":1}`); err != nil || mustJSON(t, v) != `"{\"x\":1}"` {
		t.Fatal("Go string must remain a string")
	}
}

func TestMergePatchErrors(t *testing.T) {
	for _, pair := range [][2]string{{`{`, `null`}, {`{} []`, `1`}, {`{}`, `true false`}, {`[]`, ``}} {
		text, err := MergePatch(pair[0], pair[1])
		out, byteErr := MergePatchBytes([]byte(pair[0]), []byte(pair[1]))
		if err == nil || byteErr == nil || text != "" || out != nil {
			t.Errorf("invalid input %q: %q, %v; %q, %v", pair, text, err, out, byteErr)
		}
	}
	if err := (*Value)(nil).MergePatch(nil); !errors.Is(err, ErrNilValue) {
		t.Fatal(err)
	}
	v := mustParse(t, `{"keep":1}`)
	cycle := NewArray()
	cycle.data = []*Value{cycle}
	if err := v.MergePatch(cycle); !errors.Is(err, ErrCycle) {
		t.Fatal(err)
	}
	if err := v.MergePatch(json.RawMessage(`{`)); err == nil || mustJSON(t, v) != `{"keep":1}` {
		t.Fatal("failed patch changed target")
	}
}

func FuzzMergePatch(f *testing.F) {
	f.Add(`{"a":2}`, `{"a":{"b":null}}`)
	f.Add(`[1,null]`, `{"a":null}`)
	f.Add(`null`, `[{"a":null}]`)
	f.Fuzz(func(t *testing.T, data, patch string) {
		result, err := MergePatch(data, patch)
		if !Valid(data) || !Valid(patch) {
			if err == nil || result != "" {
				t.Fatal("accepted invalid input")
			}
			return
		}
		if err != nil {
			t.Fatal(err)
		}
		again, err := MergePatch(result, patch)
		if err != nil || result != again {
			t.Fatalf("patch was not idempotent: %q then %q, %v", result, again, err)
		}
	})
}
