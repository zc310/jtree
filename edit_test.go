package jtree

import (
	"bytes"
	"encoding/json"
	"errors"
	"testing"
)

func TestAppendJSON(t *testing.T) {
	for _, tc := range []struct {
		input, path string
		values      []any
		want        string
	}{
		{`[]`, "", []any{1, true, nil}, `[1,true,null]`},
		{` [ 1 ] `, "", []any{`[2]`, json.RawMessage(`[3]`)}, `[1,"[2]",[3]]`},
		{`{"a":[1]}`, "a", []any{2, 3}, `{"a":[1,2,3]}`},
		{`{}`, "a[0].b", []any{"x"}, `{"a":[{"b":["x"]}]}`},
		{`[[],[1]]`, "[-1]", []any{2}, `[[],[1,2]]`},
		{`{"a":[],"a":[1]}`, "a", []any{2}, `{"a":[1,2]}`},
		{`[1]`, "", nil, `[1]`},
		{`{}`, "a", nil, `{"a":[]}`},
	} {
		text, err := Append(tc.input, tc.path, tc.values...)
		if err != nil || text != tc.want {
			t.Errorf("Append(%s, %q) = %q, %v; want %s", tc.input, tc.path, text, err, tc.want)
		}
		input := []byte(tc.input)
		out, err := AppendBytes(input, tc.path, tc.values...)
		if err != nil || string(out) != tc.want || string(input) != tc.input {
			t.Fatalf("AppendBytes(%s, %q) = %q, %v; want %s", tc.input, tc.path, out, err, tc.want)
		}
		input[0] = '!'
		if string(out) != tc.want {
			t.Fatal("output aliases input")
		}
	}
}

func TestAppendErrors(t *testing.T) {
	for _, tc := range []struct {
		input, path string
		value       any
		want        error
	}{
		{`[] true`, "", 1, nil},
		{`[]`, "", json.RawMessage(`[`), nil},
		{`[]`, "[", 1, ErrInvalidPath},
		{`[]`, "[2]", 1, ErrIndexOutOfRange},
		{`{"a":null}`, "a", 1, ErrTypeMismatch},
		{`{}`, "", 1, ErrTypeMismatch},
	} {
		text, err := Append(tc.input, tc.path, 0, tc.value)
		out, byteErr := AppendBytes([]byte(tc.input), tc.path, 0, tc.value)
		if text != "" || out != nil || err == nil || byteErr == nil ||
			tc.want != nil && (!errors.Is(err, tc.want) || !errors.Is(byteErr, tc.want)) {
			t.Errorf("Append(%s, %q): got (%q, %v), (%q, %v)", tc.input, tc.path, text, err, out, byteErr)
		}
	}
}

type overwriteInput []byte

func (input overwriteInput) MarshalJSON() ([]byte, error) {
	for i := range input {
		input[i] = '!'
	}
	return []byte("9"), nil
}

func TestEditInputSnapshot(t *testing.T) {
	input := []byte(`[1,2]`)
	out, err := SetBytes(input, "[0]", overwriteInput(input))
	if err != nil || string(out) != `[9,2]` {
		t.Fatalf("SetBytes: %s, %v", out, err)
	}
	input = []byte(`[1,2]`)
	out, err = AppendBytes(input, "", 3, overwriteInput(input))
	if err != nil || string(out) != `[1,2,3,9]` {
		t.Fatalf("AppendBytes: %s, %v", out, err)
	}
}

func TestValid(t *testing.T) {
	for _, input := range []string{``, `[] true`, `null`, ` [1, 2] `, `1e+`, `{"a":1,}`, `"x"`, `"\q"`} {
		_, err := Parse(input)
		want := err == nil
		if Valid(input) != want || ValidBytes([]byte(input)) != want {
			t.Errorf("validity of %q: want %v", input, want)
		}
	}
}

func FuzzEditAgainstTree(f *testing.F) {
	f.Add(`{"a":[1,2],"b":true}`, "a[0]")
	f.Add(`{"a":[1,2],"b":true}`, "a[-1]")
	f.Add(`[ 1 , 2 ]`, "[-2]")
	f.Add(`[{"a":[1,2]}]`, "[-1].a[-2]")
	f.Add(` { "a" : "x y", "a": [] } `, "a")
	f.Add(`[1,2,]`, "[1]")
	f.Add(`{"a":1,"b":"\u0061"}`, "a")
	f.Fuzz(func(t *testing.T, input, path string) {
		for _, remove := range []bool{false, true} {
			var got []byte
			var err error
			if remove {
				got, err = DeleteBytes([]byte(input), path)
			} else {
				got, err = SetBytes([]byte(input), path, 42)
			}
			tree, wantErr := Parse(input)
			if wantErr == nil {
				if remove {
					_, wantErr = tree.Delete(path)
				} else {
					wantErr = tree.Set(path, 42)
				}
			}
			if wantErr != nil {
				if err == nil || got != nil {
					t.Fatalf("got %q, %v; expected error %v", got, err, wantErr)
				}
				continue
			}
			var compact bytes.Buffer
			if err != nil || json.Compact(&compact, got) != nil || !bytes.Equal(compact.Bytes(), got) {
				t.Fatalf("expected compact JSON, got %q, %v", got, err)
			}
			parsed, err := ParseBytes(got)
			if err != nil {
				t.Fatal(err)
			}
			actual, err := parsed.MarshalTo(nil)
			want, wantErr := tree.MarshalTo(nil)
			if err != nil || wantErr != nil || !bytes.Equal(actual, want) {
				t.Fatalf("got %q (%v), want %q (%v)", actual, err, want, wantErr)
			}
		}
	})
}

func TestOneShotEdits(t *testing.T) {
	for _, tc := range []struct {
		name, input, path string
		remove            bool
		value             any
		want              string
		wantErr           error
	}{
		{"create", `{}`, "a[0].b", false, 1, `{"a":[{"b":1}]}`, nil},
		{"replace", `{"a.b":1}`, `["a.b"]`, false, nil, `{"a.b":null}`, nil},
		{"append", `[1]`, "[1]", false, true, `[1,true]`, nil},
		{"root string", `null`, "", false, `{"x":1}`, `"{\"x\":1}"`, nil},
		{"root raw", `42`, "", false, json.RawMessage(`{"x": 1}`), `{"x":1}`, nil},
		{"field", `{"a":1}`, "a", true, nil, `{}`, nil},
		{"first field", ` { "a" : 1 , "b": "a \" b" } `, "a", true, nil, `{"b":"a \" b"}`, nil},
		{"last field", `{"a":1, "b":2 }`, "b", true, nil, `{"a":1}`, nil},
		{"escaped key", `{"\u0061":1}`, "a", true, nil, `{}`, nil},
		{"duplicate key", `{"a":1,"\u0061":2}`, "a", true, nil, `{}`, nil},
		{"add key", ` { "a":1 } `, "b", false, `a " b`, `{"a":1,"b":"a \" b"}`, nil},
		{"first element", ` [ 1 , 2 ] `, "[0]", true, nil, `[2]`, nil},
		{"last element", ` [ 1 , 2 ] `, "[1]", true, nil, `[1]`, nil},
		{"pop", ` { "a": [1, 2, {"b":3}] } `, "a[-1]", true, nil, `{"a":[1,2]}`, nil},
		{"pop only", `[1]`, "[-1]", true, nil, `[]`, nil},
		{"pop empty", `[]`, "[-1]", true, nil, `[]`, nil},
		{"penultimate", `[1,2,3]`, "[-2]", true, nil, `[1,3]`, nil},
		{"relative first", `[ 1 , 2 ]`, "[-2]", true, nil, `[2]`, nil},
		{"relative wrapped", `[1,2,3,4,5]`, "[-2]", false, 9, `[1,2,3,9,5]`, nil},
		{"relative outside", `[1]`, "[-2]", true, nil, `[1]`, nil},
		{"relative child", `[{"a":1},{"a":2}]`, "[-2].a", true, nil, `[{},{"a":2}]`, nil},
		{"set last", `[1,2,3]`, "[-1]", false, 4, `[1,2,4]`, nil},
		{"nested negative", `[{"a":1}]`, "[-1].a", false, 2, `[{"a":2}]`, nil},
		{"negative empty", `[]`, "[-1]", false, 1, "", ErrIndexOutOfRange},
		{"negative missing", `{}`, "a[-1]", false, 1, "", ErrIndexOutOfRange},
		{"element", `[1,2,3]`, "[1]", true, nil, `[1,3]`, nil},
		{"missing parent", ` { "a": 1 } `, "b.c", true, nil, `{"a":1}`, nil},
		{"missing index", `[1]`, "[2]", true, nil, `[1]`, nil},
		{"extra JSON", `{} []`, "", false, 1, "", nil},
		{"invalid suffix", `{"a":1,"b":}`, "a", true, nil, "", nil},
		{"invalid number", `{"a":1,"b":1e+}`, "a", false, true, "", nil},
		{"invalid string", `{"a":1,"b":"\q"}`, "a", true, nil, "", nil},
		{"trailing comma", `[1,]`, "[0]", true, nil, "", nil},
		{"invalid raw", `{}`, "a", false, json.RawMessage(`{`), "", nil},
		{"set path", `{}`, "a[", false, 1, "", ErrInvalidPath},
		{"delete path", `{}`, "a[", true, nil, "", ErrInvalidPath},
		{"delete root", `{}`, "", true, nil, "", ErrInvalidPath},
		{"gap", `[]`, "[1]", false, 1, "", ErrIndexOutOfRange},
		{"set type", `{"a":null}`, "a.b", false, 1, "", ErrTypeMismatch},
		{"delete type", `{"a":1}`, "a.b", true, nil, "", ErrTypeMismatch},
	} {
		t.Run(tc.name, func(t *testing.T) {
			input := []byte(tc.input)
			var text string
			var data []byte
			var textErr, dataErr error
			if tc.remove {
				text, textErr = Delete(tc.input, tc.path)
				data, dataErr = DeleteBytes(input, tc.path)
			} else {
				text, textErr = Set(tc.input, tc.path, tc.value)
				data, dataErr = SetBytes(input, tc.path, tc.value)
			}
			if string(input) != tc.input {
				t.Fatal("input modified")
			}
			if tc.want == "" { // No valid JSON document is empty.
				if text != "" || data != nil || textErr == nil || dataErr == nil {
					t.Fatalf("expected empty results and errors, got (%q, %v), (%q, %v)", text, textErr, data, dataErr)
				}
				if tc.wantErr != nil && (!errors.Is(textErr, tc.wantErr) || !errors.Is(dataErr, tc.wantErr)) {
					t.Fatalf("want %v, got %v and %v", tc.wantErr, textErr, dataErr)
				}
				return
			}
			if textErr != nil || dataErr != nil || text != tc.want || string(data) != tc.want {
				t.Fatalf("want %q, got (%q, %v), (%q, %v)", tc.want, text, textErr, data, dataErr)
			}
			input[0] = '!'
			if string(data) != tc.want {
				t.Fatal("output aliases input")
			}
		})
	}
}
