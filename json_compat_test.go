package jtree

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"reflect"
	"strings"
	"testing"
	"testing/iotest"
)

func standardDecode(data []byte) (any, error) {
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.UseNumber()
	var value any
	if err := decoder.Decode(&value); err != nil {
		return nil, err
	}
	var extra any
	if err := decoder.Decode(&extra); err != io.EOF {
		if err == nil {
			return nil, errors.New("extra JSON value")
		}
		return nil, err
	}
	return value, nil
}

func checkStandardCompatibility(t *testing.T, data []byte) {
	t.Helper()
	want, standardErr := standardDecode(data)
	value, err := ParseBytes(data)
	if (standardErr == nil) != (err == nil) {
		t.Fatalf("input %q: standard error %v, ParseBytes error %v", data, standardErr, err)
	}
	if err != nil {
		return
	}
	got, err := value.Interface()
	if err != nil {
		t.Fatalf("input %q: Interface error %v", data, err)
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("input %q: got %#v, want %#v", data, got, want)
	}
}

func TestStandardJSONCompatibility(t *testing.T) {
	cases := [][]byte{
		[]byte(`null`), []byte(`true`), []byte(`false`), []byte(`123456789012345678901234567890`),
		[]byte(`-0`), []byte(`1e1000`), []byte(`1.0`), []byte(`"你好 \uD83D\uDE00"`),
		[]byte(`"\uD800"`), []byte(`"\uDC00"`), []byte(`"\uD800\u0041"`),
		[]byte(`"\uD800\uD800"`), []byte(`"\uDC00\uD800"`), []byte(`{"a":1,"a":2}`),
		[]byte(`{"a":[1,true,null,{"b":"x"}]}`), []byte(`{} []`),
		[]byte(``), []byte(`[`), []byte(`[1,]`), []byte(`{"a":1,}`),
		[]byte(`01`), []byte(`1.`), []byte(`+1`), []byte(`.1`),
		[]byte(`"\x41"`), []byte(`"\u12"`), []byte{'"', 0x01, '"'},
		{'"', 0xff, '"'}, {'{', '"', 0xff, '"', ':', '1', '}'},
	}
	for _, data := range cases {
		t.Run(string(data), func(t *testing.T) {
			checkStandardCompatibility(t, data)
		})
	}
}

func TestMarshalStandardCompatibility(t *testing.T) {
	cases := []string{
		`{"b":0,"a":1,"d":2,"\u0062":3,"c":4}`,
		`{"h":0,"g":1,"f":2,"e":3,"d":4,"c":5,"b":6,"a":7,"i":8,"a":9}`,
		`{"你好":"中文😀","html":"中文<>&","line":"中文\u2028\u2029"}`,
		`null`,
		`{"z":1,"a":[-0,1.20,1e1000,true,false,null]}`,
		`{"s":"<>&\u2028\u2029\n\t\"\\","中文":"😀"}`,
		`{"\u0000":"\ufffd","b":1,"a":2}`,
	}
	for _, input := range cases {
		t.Run(input, func(t *testing.T) {
			standard, err := standardDecode([]byte(input))
			if err != nil {
				t.Fatal(err)
			}
			want, err := json.Marshal(standard)
			if err != nil {
				t.Fatal(err)
			}
			value, err := Parse(input)
			if err != nil {
				t.Fatal(err)
			}
			got, err := value.MarshalJSON()
			if err != nil {
				t.Fatal(err)
			}
			if !bytes.Equal(got, want) {
				t.Fatalf("got %s, want %s", got, want)
			}
		})
	}
}

func TestParsedObjectMutation(t *testing.T) {
	v, err := Parse(`{"z":true,"a":{"b":1,"a":2},"x":null}`)
	if err != nil {
		t.Fatal(err)
	}
	clone := v.Clone()
	child, ok, err := v.Lookup("a")
	if err != nil || !ok {
		t.Fatalf("Lookup: %v, %v", ok, err)
	}
	if err := v.Set("a.c", 3); err != nil {
		t.Fatal(err)
	}
	if ok, err := v.Delete("x"); !ok || err != nil {
		t.Fatalf("Delete: %v, %v", ok, err)
	}
	for node, want := range map[*Value]string{
		clone: `{"a":{"a":2,"b":1},"x":null,"z":true}`,
		child: `{"a":2,"b":1,"c":3}`,
		v:     `{"a":{"a":2,"b":1,"c":3},"z":true}`,
	} {
		got, err := node.MarshalJSON()
		if err != nil || string(got) != want {
			t.Fatalf("got %s, %v, want %s", got, err, want)
		}
	}
}

func TestDecodeChunkedReader(t *testing.T) {
	input := `{"name":"你好😀","number":9007199254740993,"list":[1,2,3]}`
	reader := iotest.OneByteReader(strings.NewReader(input))
	value, err := Decode(reader)
	if err != nil {
		t.Fatal(err)
	}
	if got, err := mustGet(t, value, "name").String(); err != nil || got != "你好😀" {
		t.Fatalf("name = %q, %v", got, err)
	}
	if got, err := mustGet(t, value, "number").Int64(); err != nil || got != 9007199254740993 {
		t.Fatalf("number = %d, %v", got, err)
	}
}

func TestMarshalAllSingleByteStrings(t *testing.T) {
	for i := 0; i < 256; i++ {
		text := string([]byte{byte(i)})
		data, err := json.Marshal(map[string]string{text: text})
		if err != nil {
			t.Fatal(err)
		}
		standard, err := standardDecode(data)
		if err != nil {
			t.Fatal(err)
		}
		want, err := json.Marshal(standard)
		if err != nil {
			t.Fatal(err)
		}
		value, err := ParseBytes(data)
		if err != nil {
			t.Fatal(err)
		}
		got, err := value.MarshalJSON()
		if err != nil || !bytes.Equal(got, want) {
			t.Fatalf("byte %d: got %q, want %q; err=%v", i, got, want, err)
		}
	}
}

func TestMaxNestingDepth(t *testing.T) {
	cases := []struct {
		depth int
		ok    bool
	}{
		{9999, true},
		{10000, true},
		{10001, false},
		{10002, false},
	}
	for _, tc := range cases {
		data := strings.Repeat("[", tc.depth) + "1" + strings.Repeat("]", tc.depth)
		_, err := ParseBytes([]byte(data))
		if (err == nil) != tc.ok {
			t.Errorf("array depth %d: error = %v, want ok=%v", tc.depth, err, tc.ok)
		}
		object := strings.Repeat(`{"a":`, tc.depth) + "1" + strings.Repeat("}", tc.depth)
		_, err = ParseBytes([]byte(object))
		if (err == nil) != tc.ok {
			t.Errorf("object depth %d: error = %v, want ok=%v", tc.depth, err, tc.ok)
		}
	}
}

func TestParserReuse(t *testing.T) {
	var p Parser
	data := []byte(`{"name":"first","a":[1,true]}`)
	v, err := p.ParseBytes(data)
	if err != nil {
		t.Fatal(err)
	}
	for i := range data {
		data[i] = 0
	}
	saved := v.Clone()
	if err := v.Set("a[0]", "edited"); err != nil {
		t.Fatal(err)
	}
	large := `[` + strings.Repeat(`{"a":[true,1],"b":"text"},`, 600) + `null]`
	for _, text := range []string{
		large, large, `[false,null]`, `[1,[2,3],`, `[null,[false]]`,
		`{"x":1} trailing`, `false`, `true`, `null`, `[]`, `{}`,
		`[{"a":1,"b":2,"c":3,"d":4,"e":5,"f":6,"g":7,"h":8,"i":9}]`,
		`{"k":true,"k":false}`, large,
	} {
		want, wantErr := standardDecode([]byte(text))
		got, err := p.Parse(text)
		if (err != nil) != (wantErr != nil) {
			t.Fatalf("Parse error = %v, standard error = %v", err, wantErr)
		}
		if err != nil {
			continue
		}
		actual, err := got.Interface()
		if err != nil || !reflect.DeepEqual(actual, want) {
			t.Fatalf("reused parser mismatch for %.80s, error = %v", text, err)
		}
	}
	if got, err := saved.MarshalJSON(); err != nil || string(got) != `{"a":[1,true],"name":"first"}` {
		t.Fatalf("saved clone = %s, error = %v", got, err)
	}
}

func TestParserReuseParseBytes(t *testing.T) {
	var p Parser
	input := []byte(`{"name":"first","count":12,"values":[1,2,3],"nested":{"text":"value"}}`)
	v, err := p.ParseBytes(input)
	if err != nil {
		t.Fatal(err)
	}
	clone := v.Clone()
	name := v.GetString("name")
	if name != "first" {
		t.Fatalf("GetString(name) = %q", name)
	}
	text, err := mustGet(t, v, "name").String()
	if err != nil || text != "first" {
		t.Fatalf("String(name) = %q, %v", text, err)
	}
	count, err := mustGet(t, v, "count").Number()
	if err != nil || count != "12" {
		t.Fatalf("Number(count) = %q, %v", count, err)
	}
	keys, err := v.Keys()
	if err != nil {
		t.Fatal(err)
	}
	iface, err := v.Interface()
	if err != nil {
		t.Fatal(err)
	}
	for i := range input {
		input[i] = 'x'
	}
	if got := v.GetString("name"); got != "first" {
		t.Fatalf("caller buffer changed tree: %q", got)
	}
	// Overwrite the entire existing buffer, even though parsing fails.
	if _, err := p.ParseBytes(input); err == nil {
		t.Fatal("expected invalid JSON")
	}

	small, err := p.ParseBytes([]byte(`[true,null]`))
	if err != nil {
		t.Fatal(err)
	}
	if got, err := small.MarshalJSON(); err != nil || string(got) != `[true,null]` {
		t.Fatalf("small parse = %s, %v", got, err)
	}

	large := []byte(`[` + strings.Repeat(`{"a":1,"b":"text"},`, 600) + `null]`)
	if _, err := p.ParseBytes(large); err != nil {
		t.Fatal(err)
	}
	const wantJSON = `{"count":12,"name":"first","nested":{"text":"value"},"values":[1,2,3]}`
	if got, err := clone.MarshalJSON(); err != nil || string(got) != wantJSON {
		t.Fatalf("clone after ParseBytes reuse = %s, %v", got, err)
	}
	if name != "first" || text != "first" || count != "12" {
		t.Fatalf("extracted scalars changed: name %q, text %q, count %q", name, text, count)
	}
	if !reflect.DeepEqual(keys, []string{"count", "name", "nested", "values"}) {
		t.Fatalf("keys changed: %v", keys)
	}
	gotIface, err := json.Marshal(iface)
	if err != nil || string(gotIface) != wantJSON {
		t.Fatalf("Interface changed = %s, %v", gotIface, err)
	}
}

func TestParserCloneBorrowedStrings(t *testing.T) {
	var p Parser
	data := []byte(`{"a":"","b":"` + strings.Repeat("x", 1025) + `","c":[` +
		strings.Repeat(`"界",12345,`, 1500) + `null],"d":1,"e":2,"f":3,"g":4,"h":5,"i":6}`)
	v, err := p.ParseBytes(data)
	if err != nil {
		t.Fatal(err)
	}
	copyTree := v.Clone()
	if _, err := p.ParseBytes(bytes.Repeat([]byte(" "), len(data))); err == nil {
		t.Fatal("expected invalid JSON")
	}
	if got, err := copyTree.MarshalJSON(); err != nil || !bytes.Equal(got, data) {
		t.Fatalf("clone changed after buffer reuse: %v", err)
	}
}

func TestParserLayoutChanges(t *testing.T) {
	var p Parser
	for _, text := range []string{
		`{"z":1,"a":2,"c":3}`, `{"z":0,"a":false}`, `{"z":4,"b":5}`,
		`{"z":6,"b":7,"z":8}`, `{"z":1, "b" : 2, "c":3}`,
		`{"z":-3.1e+2,"b":null}`, `{"z":01}`, `{"z":1.}`, `{"z":1e-}`,
		`{"z":1,}`, `{"z":1 "b":2}`, `{"z":`, `{"z":"\u1234","b":"é"}`,
		`{"a":1,"a":2,"b":1,"c":2,"d":3,"e":4,"f":5,"g":6,"h":7}`,
		`{"a":1,"a":2,"b":1,"c":2,"d":3,"e":4,"f":5,"g":6}`,
		`[{"x":0,"y":1},{"x":1},{"x":2,"q":3},{"y":4,"x":5}]`,
		`{"\u0061":1,"a":2}`, `{"a":1,"b":2}`, `{"a":1,"\u0061":2}`,
	} {
		want, wantErr := standardDecode([]byte(text))
		got, err := p.Parse(text)
		if (err != nil) != (wantErr != nil) {
			t.Fatalf("%s: got %v, standard error %v", text, err, wantErr)
		}
		if err == nil {
			raw, err := got.MarshalJSON()
			expected, _ := json.Marshal(want)
			if err != nil || !bytes.Equal(raw, expected) {
				t.Fatalf("%s: got %s (%v), want %s", text, raw, err, expected)
			}
		}
	}
}

func TestParseBytesDoesNotRetainInput(t *testing.T) {
	input := []byte(`{"name":"Alice","number":12345,"nested":["value"]}`)
	value, err := ParseBytes(input)
	if err != nil {
		t.Fatal(err)
	}
	for i := range input {
		input[i] = 'x'
	}
	if got, err := mustGet(t, value, "name").String(); err != nil || got != "Alice" {
		t.Errorf("name = %q, %v", got, err)
	}
	if got, err := mustGet(t, value, "number").Int64(); err != nil || got != 12345 {
		t.Errorf("number = %d, %v", got, err)
	}
	if got, err := mustGet(t, value, "nested[0]").String(); err != nil || got != "value" {
		t.Errorf("nested = %q, %v", got, err)
	}
}

func TestParseStringEscapes(t *testing.T) {
	input := `{"plain":"text","escaped":"line\nquote\"slash\\unicode\u4f60\u597d","pair":"\uD83D\uDE00","unpaired":"\uD800","invalid":"` + string([]byte{0xff}) + `"}`
	value, err := Parse(input)
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]string{
		"plain":    "text",
		"escaped":  "line\nquote\"slash\\unicode你好",
		"pair":     "😀",
		"unpaired": "\uFFFD",
		"invalid":  "\uFFFD",
	}
	for key, expected := range want {
		got, err := mustGet(t, value, key).String()
		if err != nil || got != expected {
			t.Errorf("%s = %q, %v; want %q", key, got, err, expected)
		}
	}
}

func BenchmarkSimpleEscapes(b *testing.B) {
	doc := `[` + strings.Repeat(`"line\n\"quoted\"\\path\tend",`, 500) + `null]`
	var p Parser
	if _, err := p.Parse(doc); err != nil {
		b.Fatal(err)
	}
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		if _, err := p.Parse(doc); err != nil {
			b.Fatal(err)
		}
	}
}

func FuzzStringEscapes(f *testing.F) {
	for _, s := range []string{`\"\\\/\b\f\n\r\t`, `中\n文`, `\uD83D\uDE00\t`, `\x40`, "\xff\\n", "\\\xff"} {
		f.Add(s)
	}
	f.Fuzz(func(t *testing.T, s string) {
		doc := `"` + s + `"`
		var want string
		err := json.Unmarshal([]byte(doc), &want)
		v, gotErr := Parse(doc)
		if (err == nil) != (gotErr == nil) {
			t.Fatalf("%q: standard=%v parse=%v", doc, err, gotErr)
		}
		if err == nil {
			if got := GetString([]byte(doc)); got != want {
				t.Fatalf("GetString(%q) = %q, want %q", doc, got, want)
			}
			if got, e := v.String(); e != nil || got != want {
				t.Fatalf("%q: got %q, %v; want %q", doc, got, e, want)
			}
		}
	})
}

func FuzzParseStandardCompatibility(f *testing.F) {
	for _, seed := range [][]byte{
		[]byte(`{"x":[1,2.0,1e2,null,true,"test"]}`), []byte(`{} []`),
		[]byte(`"\ud800"`), []byte(`"\uD83D\uDE00"`), []byte(`"bad\q"`),
		[]byte(`{"k":1,"k":2}`), []byte(`1e-10000`), {'"', 0xff, '"'},
	} {
		f.Add(seed)
	}
	f.Fuzz(func(t *testing.T, data []byte) {
		checkStandardCompatibility(t, data)
	})
}

func BenchmarkMarshalStrings(b *testing.B) {
	for _, tc := range []struct{ name, raw string }{
		{"Plain", `"line of plain text"`},
		{"Escaped", `"line\n\"quoted\"\\path\tend"`},
		{"HTML", `"<div>中文 & 😀</div>\u2028"`},
	} {
		b.Run(tc.name, func(b *testing.B) {
			v, err := Parse(`[` + strings.Repeat(tc.raw+",", 500) + `null]`)
			if err != nil {
				b.Fatal(err)
			}
			buf, err := v.MarshalTo(nil)
			if err != nil {
				b.Fatal(err)
			}
			b.ReportAllocs()
			b.ResetTimer()
			for i := 0; i < b.N; i++ {
				buf, err = v.MarshalTo(buf[:0])
				if err != nil {
					b.Fatal(err)
				}
			}
		})
	}
}

func FuzzAppendJSONString(f *testing.F) {
	f.Add("\x00\b\f\n\r\t\"\\<>&\u2028\u2029中文😀")
	f.Add("\xff\xfe\uFFFD")
	f.Fuzz(func(t *testing.T, text string) {
		want, err := json.Marshal(text)
		got := appendJSONString([]byte("prefix"), text)
		if err != nil || string(got) != "prefix"+string(want) {
			t.Fatalf("%q: got %q, want prefix + %q, %v", text, got, want, err)
		}
		if chargeString(text, len(want)) != 0 {
			t.Fatalf("incorrect copy size for %q", text)
		}
	})
}

func FuzzMarshalStandardCompatibility(f *testing.F) {
	for _, seed := range [][]byte{
		[]byte(`{"x":"<>&\\\n","中文":[1,1.20,null]}`),
		[]byte(`"\ud800"`), []byte(`"hello"`),
		[]byte(`{"z":-0,"a":123456789012345678901234567890}`),
	} {
		f.Add(seed)
	}
	f.Fuzz(func(t *testing.T, data []byte) {
		standard, err := standardDecode(data)
		if err != nil {
			return
		}
		want, err := json.Marshal(standard)
		if err != nil {
			t.Fatal(err)
		}
		value, err := ParseBytes(data)
		if err != nil {
			t.Fatalf("standard accepts %q but ParseBytes fails: %v", data, err)
		}
		got, err := value.MarshalJSON()
		if err != nil {
			t.Fatalf("MarshalJSON: %v", err)
		}
		if !bytes.Equal(got, want) {
			t.Fatalf("input %q: got %s, want %s", data, got, want)
		}
	})
}
