package jtree

import (
	"errors"
	"io"
	"strings"
	"testing"
	"testing/iotest"
)

func TestParserDecode(t *testing.T) {
	var p Parser
	const doc = `{"id":9007199254740993,"name":"你好","tags":[1,2]}`
	v, err := p.Decode(iotest.OneByteReader(strings.NewReader(doc)))
	if err != nil || mustJSON(t, v) != doc {
		t.Fatalf("chunked decode: %v", err)
	}
	saved := v.Clone()
	for _, r := range []io.Reader{nil, strings.NewReader(""), strings.NewReader("[1"),
		strings.NewReader(doc + " null"), strings.NewReader(doc + "!")} {
		if got, err := p.Decode(r); err == nil || got != nil {
			t.Fatalf("invalid input: %v, %v", got, err)
		}
	}
	failure := errors.New("read failed")
	r := io.MultiReader(strings.NewReader(doc), iotest.ErrReader(failure))
	if got, err := p.Decode(r); got != nil || !errors.Is(err, failure) {
		t.Fatalf("read error: %v, %v", got, err)
	}
	v, err = p.Decode(strings.NewReader(` [true] `))
	if err != nil || mustJSON(t, v) != `[true]` || mustJSON(t, saved) != doc {
		t.Fatalf("reuse after failure: %v", err)
	}
}

func TestParserMixedInputs(t *testing.T) {
	var p Parser
	const doc = `{"key":"original"}`
	v, err := p.Decode(strings.NewReader(doc))
	if err != nil {
		t.Fatal(err)
	}
	saved := v.Clone()
	data := []byte(`["short"]`)
	v, err = p.ParseBytes(data)
	data[2] = '!'
	if err != nil || mustJSON(t, v) != `["short"]` {
		t.Fatalf("ParseBytes: %v", err)
	}
	var last *Value
	err = p.DecodeEach(strings.NewReader(`1 "last"`), func(_ int, item *Value) error {
		last = item.Clone()
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	v, err = p.Decode(iotest.DataErrReader(strings.NewReader("true")))
	if err != nil || mustJSON(t, v) != "true" || mustJSON(t, last) != `"last"` || mustJSON(t, saved) != doc {
		t.Fatalf("mixed input reuse: %v", err)
	}
}

func BenchmarkDecodeReader(b *testing.B) {
	doc := `[` + strings.Repeat(`{"id":123,"name":"sample"},`, 500) + `null]`
	var p Parser
	for _, tc := range []struct {
		name   string
		decode func(io.Reader) (*Value, error)
	}{{"Decode", Decode}, {"Parser", p.Decode}, {"ParserReadOnly", p.Decode}} {
		b.Run(tc.name, func(b *testing.B) {
			r := strings.NewReader(doc)
			var src io.Reader = r
			if tc.name == "ParserReadOnly" {
				src = struct{ io.Reader }{r}
			}
			if _, err := tc.decode(src); err != nil {
				b.Fatal(err)
			}
			b.ReportAllocs()
			b.ResetTimer()
			for i := 0; i < b.N; i++ {
				r.Reset(doc)
				if _, err := tc.decode(src); err != nil {
					b.Fatal(err)
				}
			}
		})
	}
}

func TestDecodeStream(t *testing.T) {
	const items = `{"id":"one"},null,1e1000,["a,b"],true`
	for _, tc := range []struct {
		array bool
		input string
	}{
		{true, " \n[" + items + "] \t"},
		{false, "{\n\"id\":\"one\"}\r\nnull 1e1000\n[\"a,b\"] true"},
	} {
		for _, reuse := range []bool{false, true} {
			var p Parser
			decode := DecodeEach
			if tc.array {
				decode = DecodeArray
			}
			if reuse {
				decode = p.DecodeEach
				if tc.array {
					decode = p.DecodeArray
				}
			}
			var saved []*Value
			err := decode(iotest.OneByteReader(strings.NewReader(tc.input)), func(i int, v *Value) error {
				if i != len(saved) {
					t.Fatalf("unexpected index %d", i)
				}
				if reuse {
					v = v.Clone()
				}
				saved = append(saved, v)
				return nil
			})
			if err != nil {
				t.Fatal(err)
			}
			var got []string
			for _, v := range saved {
				b, err := v.MarshalJSON()
				if err != nil {
					t.Fatal(err)
				}
				got = append(got, string(b))
			}
			if strings.Join(got, ",") != items {
				t.Fatalf("array=%v reuse=%v: %q", tc.array, reuse, got)
			}
		}
	}
}

func TestStreamErrors(t *testing.T) {
	noop := func(int, *Value) error { return nil }
	for _, input := range []string{"", "[", "[1", "[1,", "[1,]", "[1 2]", "[] []", "[] garbage", "[}", "[1, bad]"} {
		if err := DecodeArray(strings.NewReader(input), noop); err == nil {
			t.Errorf("accepted %q", input)
		}
	}
	if err := DecodeArray(strings.NewReader(`{}`), noop); !errors.Is(err, ErrTypeMismatch) {
		t.Fatal(err)
	}
	if DecodeEach(nil, noop) == nil || DecodeArray(strings.NewReader("[]"), nil) == nil {
		t.Fatal("accepted nil argument")
	}
	stop := errors.New("stop")
	fail := func(int, *Value) error { return stop }
	if DecodeEach(strings.NewReader(" \n"), fail) != nil || DecodeArray(strings.NewReader("[]"), fail) != nil {
		t.Fatal("empty stream should not visit any values")
	}
	if err := DecodeArray(strings.NewReader(`[1,broken`), fail); err != stop {
		t.Fatalf("callback error: %v", err)
	}
	for _, decode := range []func(io.Reader, func(int, *Value) error) error{DecodeEach, DecodeArray} {
		if err := decode(iotest.ErrReader(stop), noop); !errors.Is(err, stop) {
			t.Fatalf("read error: %v", err)
		}
	}
	count := 0
	err := DecodeEach(strings.NewReader("{}\n[]\n{"), func(int, *Value) error {
		count++
		return nil
	})
	if count != 2 || err == nil {
		t.Fatalf("visited %d values, error %v", count, err)
	}
}

func TestStreamLargeElement(t *testing.T) {
	text := strings.Repeat("x", 128<<10)
	err := DecodeArray(strings.NewReader(`["`+text+`"]`), func(_ int, v *Value) error {
		got, err := v.String()
		if err != nil || got != text {
			t.Fatalf("string length %d, error %v", len(got), err)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}

func TestStreamBorrowedElement(t *testing.T) {
	var p Parser
	text := strings.Repeat("x", 128<<10)
	var saved *Value
	err := p.DecodeArray(strings.NewReader(`[{"k":"`+text+`"},{"k":"`+strings.Repeat("y", len(text))+`"}]`), func(i int, v *Value) error {
		if i == 0 {
			saved = v.Clone()
		}
		if p.input.Cap() != 0 {
			t.Fatal("allocated a second input buffer")
		}
		return nil
	})
	if err != nil || saved.GetString("k") != text {
		t.Fatalf("borrowed element: %v", err)
	}
	err = p.DecodeEach(strings.NewReader(`1 2`), func(int, *Value) error { return io.EOF })
	if err != io.EOF || p.values.used != 0 {
		t.Fatalf("visitor error or cleanup: %v", err)
	}
}

func BenchmarkStreamLargeElement(b *testing.B) {
	input := `["` + strings.Repeat("x", 1<<20) + `",0]`
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		var p Parser
		if err := p.DecodeArray(strings.NewReader(input), func(int, *Value) error { return nil }); err != nil {
			b.Fatal(err)
		}
	}
}

func BenchmarkDecodeArray(b *testing.B) {
	const row = `{"id":123,"name":"Alice","active":true}`
	input := "[" + strings.Repeat(row+",", 999) + row + "]"
	for _, mode := range []string{"Independent", "Reuse"} {
		b.Run(mode, func(b *testing.B) {
			var p Parser
			decode := DecodeArray
			if mode == "Reuse" {
				decode = p.DecodeArray
			}
			total := 0
			visit := func(_ int, row *Value) error {
				total += row.GetInt("id")
				return nil
			}
			b.ReportAllocs()
			b.SetBytes(int64(len(input)))
			for i := 0; i < b.N; i++ {
				total = 0
				if err := decode(strings.NewReader(input), visit); err != nil || total != 123000 {
					b.Fatalf("sum=%d, error=%v", total, err)
				}
			}
		})
	}
}

func FuzzDecodeArray(f *testing.F) {
	f.Add(`[1,null,{"a":"b"},[2]]`)
	f.Add(`[] {}`)
	f.Add(`[1,]`)
	f.Fuzz(func(t *testing.T, input string) {
		tree, err := Parse(input)
		valid := err == nil && tree.Kind() == KindArray
		count := 0
		err = DecodeArray(strings.NewReader(input), func(i int, v *Value) error {
			if valid {
				want, ok, e := tree.At(i)
				if !ok || e != nil {
					t.Fatal(i, e)
				}
				a, _ := want.MarshalJSON()
				b, _ := v.MarshalJSON()
				if string(a) != string(b) {
					t.Fatalf("element %d: %s vs %s", i, a, b)
				}
			}
			count++
			return nil
		})
		if valid != (err == nil) {
			t.Fatalf("valid=%v, error %v", valid, err)
		}
		if valid {
			if n, _ := tree.Len(); n != count {
				t.Fatalf("got %d elements, want %d", count, n)
			}
		}
	})
}
