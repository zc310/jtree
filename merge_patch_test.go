package jtree

import (
	"encoding/json"
	"errors"
	"strings"
	"testing"
)

func TestMergePatchRFC7396(t *testing.T) {
	var p Parser
	var buf []byte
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
		buf, err = p.MergePatchBytesInto(buf, data, patch)
		if err != nil || string(buf) != tc.want {
			t.Fatalf("MergePatchBytesInto: %s, %v; want %s", buf, err, tc.want)
		}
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

func TestMergePatchBuffers(t *testing.T) {
	var p Parser
	for _, overlapPatch := range []bool{false, true} {
		data := append(make([]byte, 0, 256), `{"a":[1,2],"old":1,"b":{"c":3}}`...)
		patch := append(make([]byte, 0, 256), `{"old":null,"b":{"d":[4,5]}}`...)
		dst := data
		if overlapPatch {
			dst = patch
		}
		out, err := p.MergePatchBytesInto(dst, data, patch)
		p.Release()
		if err != nil || string(out) != `{"a":[1,2],"b":{"c":3,"d":[4,5]}}` || &out[0] != &dst[0] {
			t.Fatalf("overlapPatch=%v: %s, %v", overlapPatch, out, err)
		}
	}
	if err := p.SetMaxDepth(1); err != nil {
		t.Fatal(err)
	}
	dst := []byte("keep")
	for _, tc := range []struct{ data, patch, where string }{
		{`[[]]`, `null`, "merge target"}, {`{}`, `{"x":[]}`, "merge patch"},
	} {
		out, err := p.MergePatchBytesInto(dst, []byte(tc.data), []byte(tc.patch))
		if out != nil || !errors.Is(err, ErrDepthLimit) || !strings.Contains(err.Error(), tc.where) || string(dst) != "keep" {
			t.Fatalf("%s: %s, %v", tc.where, out, err)
		}
	}
	out, err := p.MergePatchBytesInto(dst, []byte(`{"a":1}`), []byte(`{"b":2}`))
	if err != nil || string(out) != `{"a":1,"b":2}` {
		t.Fatalf("growth after error: %s, %v", out, err)
	}
}

func BenchmarkMergePatchBuffers(b *testing.B) {
	data := []byte(`{"old":1,"rows":[` + strings.Repeat(`{"id":123,"name":"Alice"},`, 500) + `null]}`)
	patch := []byte(`{"old":null,"tags":["go","json"],"active":true}`)
	for _, mode := range []string{"MergePatchBytes", "MergePatchBytesInto"} {
		b.Run(mode, func(b *testing.B) {
			var p Parser
			dst, err := p.MergePatchBytesInto(make([]byte, 0, len(data)+128), data, patch)
			if err != nil {
				b.Fatal(err)
			}
			b.ReportAllocs()
			b.ResetTimer()
			for i := 0; i < b.N; i++ {
				if mode == "MergePatchBytes" {
					dst, err = MergePatchBytes(data, patch)
				} else {
					dst, err = p.MergePatchBytesInto(dst, data, patch)
				}
				if err != nil {
					b.Fatal(err)
				}
			}
		})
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
		var p Parser
		got, gotErr := p.MergePatchBytesInto(nil, []byte(data), []byte(patch))
		if (err == nil) != (gotErr == nil) || string(got) != result {
			t.Fatalf("buffered: %q, %v; want %q, %v", got, gotErr, result, err)
		}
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
		reused, reuseErr := p.MergePatchBytesInto(got, got, []byte(patch))
		if reuseErr != nil || string(reused) != result {
			t.Fatalf("overlap: %q, %v; want %q", reused, reuseErr, result)
		}
		if err != nil || result != again {
			t.Fatalf("patch was not idempotent: %q then %q, %v", result, again, err)
		}
	})
}
