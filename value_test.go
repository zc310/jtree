package jtree

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"math"
	"reflect"
	"strings"
	"testing"
)

func mustParse(t *testing.T, text string) *Value {
	t.Helper()
	v, err := Parse(text)
	if err != nil {
		t.Fatal(err)
	}
	return v
}

func mustGet(t *testing.T, v *Value, path string) *Value {
	t.Helper()
	item, found, err := v.Get(path)
	if err != nil || !found {
		t.Fatalf("Get(%q): found=%v err=%v", path, found, err)
	}
	return item
}

func mustJSON(t *testing.T, v *Value) string {
	t.Helper()
	data, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

func TestJSONTypesAndNumbers(t *testing.T) {
	v := mustParse(t, `{"large":123456789012345678901234567890,"decimal":1.20,"exp":1e+23,"bool":true,"str":"你好😀","null":null,"arr":[],"obj":{}}`)
	for path, want := range map[string]Kind{
		"large": KindNumber, "decimal": KindNumber, "exp": KindNumber,
		"bool": KindBool, "str": KindString, "null": KindNull,
		"arr": KindArray, "obj": KindObject,
	} {
		if got := mustGet(t, v, path).Kind(); got != want {
			t.Errorf("%s: got %s, want %s", path, got, want)
		}
	}
	for path, want := range map[string]json.Number{
		"large": "123456789012345678901234567890", "decimal": "1.20", "exp": "1e+23",
	} {
		got, err := mustGet(t, v, path).Number()
		if err != nil || got != want {
			t.Errorf("%s: got %q, err=%v; want %q", path, got, err, want)
		}
	}
	if _, err := mustGet(t, v, "large").Int64(); err == nil {
		t.Error("large integer conversion should fail")
	}
	if _, err := mustGet(t, v, "decimal").Int64(); err == nil {
		t.Error("fractional integer conversion should fail")
	}
	if _, err := mustGet(t, v, "exp").Int64(); err == nil {
		t.Error("exponent-form integer conversion should fail")
	}
	if got, err := mustGet(t, v, "exp").Float64(); err != nil || got != 1e23 {
		t.Errorf("Float64() = %v, %v", got, err)
	}
	if _, err := mustParse(t, `1e1000`).Float64(); err == nil {
		t.Error("float overflow should fail")
	}
	if got, err := mustParse(t, `1e-10000`).Float64(); err != nil || got != 0 {
		t.Errorf("float underflow = %v, %v", got, err)
	}
	if got, err := mustGet(t, v, "str").String(); err != nil || got != "你好😀" {
		t.Errorf("String() = %q, %v", got, err)
	}
	if got, err := mustGet(t, v, "bool").Bool(); err != nil || !got {
		t.Errorf("Bool() = %v, %v", got, err)
	}
	if _, err := mustGet(t, v, "str").Int64(); !errors.Is(err, ErrTypeMismatch) {
		t.Errorf("unexpected conversion error: %v", err)
	}
	encoded := mustJSON(t, v)
	for _, number := range []string{"123456789012345678901234567890", "1.20", "1e+23"} {
		if !strings.Contains(encoded, number) {
			t.Errorf("encoded JSON %q lost number %s", encoded, number)
		}
	}
	for _, text := range []string{`null`, `false`, `"hello"`, `0`, `[]`, `{}`} {
		roundTrip := mustJSON(t, mustParse(t, text))
		if roundTrip != text {
			t.Errorf("round trip: got %s, want %s", roundTrip, text)
		}
	}
}

func TestMarshalTo(t *testing.T) {
	v := mustParse(t, `{"z":true,"a":"中文<"}`)
	const want = `{"a":"中文\u003c","z":true}`
	buf := make([]byte, 0, 64)
	dst := append(buf, "prefix"...)
	got, err := v.MarshalTo(dst)
	if err != nil || string(got) != "prefix"+want || &got[0] != &dst[0] {
		t.Fatalf("append = %q, %v", got, err)
	}
	got, err = v.MarshalTo(got[:0])
	if err != nil || string(got) != want || &got[0] != &dst[0] {
		t.Fatalf("reuse = %q, %v", got, err)
	}
	got, err = (*Value)(nil).MarshalTo([]byte("keep"))
	if !errors.Is(err, ErrNilValue) || string(got) != "keep" {
		t.Fatalf("nil receiver = %q, %v", got, err)
	}
}

type shortWriter struct{}

func (shortWriter) Write(data []byte) (int, error) { return len(data) - 1, nil }

func TestDecodeAndEncode(t *testing.T) {
	if _, err := Decode(strings.NewReader("{} []")); err == nil {
		t.Fatal("Decode accepted multiple values")
	}
	for _, text := range []string{"", " ", "{", `{} []`, `true garbage`, `01`, `{"a":1,}`} {
		if _, err := Parse(text); err == nil {
			t.Errorf("Parse(%q) succeeded", text)
		}
	}
	v, err := Decode(strings.NewReader(" \n {\"a\":1} \t"))
	if err != nil {
		t.Fatal(err)
	}
	var buf bytes.Buffer
	if err := v.Encode(&buf); err != nil {
		t.Fatal(err)
	}
	if got := buf.String(); got != "{\"a\":1}\n" {
		t.Errorf("Encode = %q", got)
	}
	writeErr := errors.New("write failed")
	if err := v.Encode(shortWriter{}); !errors.Is(err, io.ErrShortWrite) {
		t.Errorf("Encode short write = %v", err)
	}
	if err := v.Encode(errorWriter{writeErr}); !errors.Is(err, writeErr) {
		t.Errorf("Encode error = %v", err)
	}
	if _, err := Decode(errorReader{writeErr}); !errors.Is(err, writeErr) {
		t.Errorf("Decode error = %v", err)
	}
	if _, err := Decode(nil); err == nil {
		t.Error("Decode(nil) succeeded")
	}
	if err := v.Encode(nil); err == nil {
		t.Error("Encode(nil) succeeded")
	}
}

type errorWriter struct{ err error }

func (w errorWriter) Write([]byte) (int, error) { return 0, w.err }

type errorReader struct{ err error }

func (r errorReader) Read([]byte) (int, error) { return 0, r.err }

func TestJSONInteroperabilityAndAtomicUnmarshal(t *testing.T) {
	type document struct {
		Data *Value `json:"data"`
	}
	var doc document
	if err := json.Unmarshal([]byte(`{"data":{"n":9007199254740993}}`), &doc); err != nil {
		t.Fatal(err)
	}
	n, err := mustGet(t, doc.Data, "n").Int64()
	if err != nil || n != 9007199254740993 {
		t.Fatalf("number = %d, err=%v", n, err)
	}
	data, err := json.Marshal(doc)
	if err != nil || string(data) != `{"data":{"n":9007199254740993}}` {
		t.Fatalf("Marshal = %s, %v", data, err)
	}
	before := mustJSON(t, doc.Data)
	if err := doc.Data.UnmarshalJSON([]byte(`{"broken":`)); err == nil {
		t.Fatal("invalid UnmarshalJSON succeeded")
	}
	if got := mustJSON(t, doc.Data); got != before {
		t.Fatalf("failed unmarshal changed value: %s", got)
	}

	type valueDocument struct {
		Data Value `json:"data"`
	}
	for _, text := range []string{`{"data":null}`, `{"data":{"n":9007199254740993}}`} {
		var doc valueDocument
		if err := json.Unmarshal([]byte(text), &doc); err != nil {
			t.Fatal(err)
		}
		encoded, err := json.Marshal(doc)
		if err != nil || string(encoded) != text {
			t.Fatalf("value field round trip = %s, %v; want %s", encoded, err, text)
		}
	}
	var nilValue *Value
	encoded, err := json.Marshal(nilValue)
	if err != nil || string(encoded) != "null" {
		t.Fatalf("marshal nil *Value = %s, %v", encoded, err)
	}
}

func TestContainerOperationsAndCopies(t *testing.T) {
	root := mustParse(t, `{"a.b":3,"items":[{"name":"old"}],"null":null}`)
	keys, err := root.Keys()
	if err != nil || !reflect.DeepEqual(keys, []string{"a.b", "items", "null"}) {
		t.Fatalf("Keys = %v, %v", keys, err)
	}
	field, found, err := root.Lookup("a.b")
	if err != nil || !found {
		t.Fatalf("Lookup = %v, %v", found, err)
	}
	if n, err := field.Int64(); err != nil || n != 3 {
		t.Fatalf("field = %d, %v", n, err)
	}
	items := mustGet(t, root, "items")
	child, found, err := items.At(0)
	if err != nil || !found {
		t.Fatalf("At = %v, %v", found, err)
	}
	if err := child.Set("name", "new"); err != nil {
		t.Fatal(err)
	}
	if name, _ := mustGet(t, root, "items[0].name").String(); name != "new" {
		t.Fatalf("child did not update original: %s", name)
	}
	if _, found, err := items.At(-1); err != nil || found {
		t.Fatalf("At(-1) = %v, %v", found, err)
	}
	if err := items.Append(child); err != nil {
		t.Fatal(err)
	}
	if err := child.Set("name", "again"); err != nil {
		t.Fatal(err)
	}
	if name, _ := mustGet(t, root, "items[1].name").String(); name != "new" {
		t.Fatalf("Append did not copy: %s", name)
	}
	cloned := root.Clone()
	if err := cloned.Set("items[0].name", "clone"); err != nil {
		t.Fatal(err)
	}
	if name, _ := mustGet(t, root, "items[0].name").String(); name != "again" {
		t.Fatalf("Clone shared data: %s", name)
	}
	raw, err := root.Interface()
	if err != nil {
		t.Fatal(err)
	}
	normal := raw.(map[string]any)
	normal["a.b"] = "changed"
	if got, _ := field.Int64(); got != 3 {
		t.Fatalf("Interface shared data: %d", got)
	}
	if _, ok := raw.(map[string]any)["a.b"].(string); !ok {
		t.Fatal("Interface result was not mutable independently")
	}
	n, err := items.Len()
	if err != nil || n != 2 {
		t.Fatalf("Len = %d, %v", n, err)
	}
}

func TestConversionFailuresAndNil(t *testing.T) {
	v := NewArray()
	for _, input := range []any{math.Inf(1), make(chan int)} {
		if err := v.Append(input); err == nil {
			t.Errorf("Append(%T) succeeded", input)
		}
	}
	if n, _ := v.Len(); n != 0 {
		t.Fatalf("failed Append changed array length: %d", n)
	}
	var empty Value
	if !empty.IsNull() || mustJSON(t, &empty) != "null" {
		t.Fatal("zero Value is not null")
	}
	var nilValue *Value
	if _, _, err := nilValue.Get("a"); !errors.Is(err, ErrNilValue) {
		t.Fatalf("nil Get error: %v", err)
	}
	if err := nilValue.Set("a", 1); !errors.Is(err, ErrNilValue) {
		t.Fatalf("nil Set error: %v", err)
	}
	if err := nilValue.Encode(io.Discard); !errors.Is(err, ErrNilValue) {
		t.Fatalf("nil Encode error: %v", err)
	}
	null, err := New(nilValue)
	if err != nil || !null.IsNull() {
		t.Fatalf("New(nil *Value) = %v, %v", null, err)
	}
}

func TestCyclicValuesFailSerialization(t *testing.T) {
	// Copying Value structs is unsupported, but it should not make encoding loop.
	root := mustParse(t, `{"self":{}}`)
	child := mustGet(t, root, "self")
	*child = *root
	dst := append(make([]byte, 0, 512), "keep"...)
	if got, err := root.MarshalTo(dst); !errors.Is(err, ErrCycle) || string(got) != "keep" {
		t.Fatalf("MarshalTo cycle = %q, %v", got, err)
	}
	var buf bytes.Buffer
	if err := root.Encode(&buf); !errors.Is(err, ErrCycle) || buf.Len() != 0 {
		t.Fatalf("Encode cycle = %q, %v", buf.String(), err)
	}
	if _, err := json.Marshal(root); !errors.Is(err, ErrCycle) {
		t.Fatalf("Marshal cycle error = %v", err)
	}
	if _, err := json.Marshal(root.Clone()); !errors.Is(err, ErrCycle) {
		t.Fatalf("Marshal cloned cycle error = %v", err)
	}
}
