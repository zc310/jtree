package jtree

import (
	"encoding/json"
	"math"
	"reflect"
	"strings"
	"testing"
)

func TestBorrowedTextBlocks(t *testing.T) {
	want := []string{"", "a\nb", "中文", strings.Repeat("x", packedTextLimit+1)}
	for i := 0; i < 20; i++ {
		want = append(want, strings.Repeat(string(rune('a'+i)), 513))
	}
	doc, err := json.Marshal(want)
	if err != nil {
		t.Fatal(err)
	}
	var p Parser
	v, err := p.ParseBytes(doc)
	if err != nil {
		t.Fatal(err)
	}
	if err := v.Append("owned"); err != nil {
		t.Fatal(err)
	}
	want = append(want, "owned")
	got := Get[[]string](v, "")
	if _, err := p.Decode(strings.NewReader(strings.Repeat(" ", len(doc)-1) + "0")); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatal("text changed after reusing the input buffer")
	}
	for _, s := range []string{`["a",null]`, `["a",1]`, `["a",{}]`} {
		if Get[[]string](mustParse(t, s), "") != nil {
			t.Fatalf("accepted %s as []string", s)
		}
	}
}

func BenchmarkBorrowedTextSlice(b *testing.B) {
	var p Parser
	doc := `{"names":[` + strings.Repeat(`"alpha",`, 99) + `""],"ids":[` +
		strings.Repeat(`1.2500e+10,`, 99) + `-0]}`
	v, err := p.ParseBytes([]byte(doc))
	if err != nil {
		b.Fatal(err)
	}
	b.Run("Strings", func(b *testing.B) {
		for i := 0; i < b.N; i++ {
			if len(Get[[]string](v, "names")) != 100 {
				b.Fatal("bad names")
			}
		}
	})
	b.Run("Numbers", func(b *testing.B) {
		for i := 0; i < b.N; i++ {
			if len(Get[[]json.Number](v, "ids")) != 100 {
				b.Fatal("bad ids")
			}
		}
	})
}

func BenchmarkGetNumber(b *testing.B) {
	v, err := Parse(`{"id":18446744073709551616,"xs":[` + strings.Repeat("1.2500e+10,", 99) + `-0]}`)
	if err != nil {
		b.Fatal(err)
	}
	b.Run("Scalar", func(b *testing.B) {
		for i := 0; i < b.N; i++ {
			if Get[json.Number](v, "id") != "18446744073709551616" {
				b.Fatal("bad number")
			}
		}
	})
	b.Run("Slice", func(b *testing.B) {
		for i := 0; i < b.N; i++ {
			if len(Get[[]json.Number](v, "xs")) != 100 {
				b.Fatal("bad slice")
			}
		}
	})
}

func TestNumberSliceGetter(t *testing.T) {
	v := mustParse(t, `{"a":[1,"-0.00E+1","\u0032"],"empty":[]}`)
	if got := Get[[]json.Number](v, "a"); !reflect.DeepEqual(got, []json.Number{"1", "-0.00E+1", "2"}) {
		t.Fatalf("mixed array: %q", got)
	}
	if Get[[]json.Number](v, "empty") == nil {
		t.Fatal("empty array returned nil")
	}
	for _, s := range []string{`[1,null]`, `[1," 2"]`, `[1,"2 "]`, `[1,"01"]`, `[1,"+2"]`, `[1,true]`} {
		def := []json.Number{"77"}
		if got := Get(mustParse(t, s), "", def); !reflect.DeepEqual(got, def) {
			t.Errorf("%s: got %q, want default", s, got)
		}
	}
}

func TestNumberGetterReuse(t *testing.T) {
	var p Parser
	doc := []byte(`{"id":18446744073709551616,"xs":[-0,1.2500e+10,1e9999]}`)
	v, err := p.ParseBytes(doc)
	if err != nil {
		t.Fatal(err)
	}
	id := Get[json.Number](v, "id")
	xs := Get[[]json.Number](v, "xs")
	if _, err := p.ParseBytes([]byte(strings.Repeat(" ", len(doc)-1) + "0")); err != nil {
		t.Fatal(err)
	}
	if id != "18446744073709551616" || !reflect.DeepEqual(xs, []json.Number{"-0", "1.2500e+10", "1e9999"}) {
		t.Fatalf("retained numbers: %q, %q", id, xs)
	}
}

func FuzzNumberGetter(f *testing.F) {
	for _, s := range []string{`-0`, `1.2500e+10`, `1e9999`, `"42"`, `"01"`, `"\u0031"`, `""`, `true`, `{}`, `[]`} {
		f.Add(s)
	}
	f.Fuzz(func(t *testing.T, text string) {
		v, err := Parse(text)
		if err != nil || v.IsNull() {
			return
		}
		var want json.Number
		if json.Unmarshal([]byte(text), &want) != nil {
			want = "77"
		}
		if got := Get[json.Number](v, "", "77"); got != want {
			t.Fatalf("%q: got %q, want %q", text, got, want)
		}
	})
}

func BenchmarkGetFloat(b *testing.B) {
	v, err := Parse(`{"x":1.25,"big":1e999,"xs":[` + strings.Repeat("1.25,", 99) + `1.25]}`)
	if err != nil {
		b.Fatal(err)
	}
	b.Run("Float32", func(b *testing.B) {
		for i := 0; i < b.N; i++ {
			if Get[float32](v, "x") != 1.25 {
				b.Fatal("bad float")
			}
		}
	})
	b.Run("Float32Slice", func(b *testing.B) {
		for i := 0; i < b.N; i++ {
			if len(Get[[]float32](v, "xs")) != 100 {
				b.Fatal("bad slice")
			}
		}
	})
	b.Run("Float64Overflow", func(b *testing.B) {
		for i := 0; i < b.N; i++ {
			if v.GetFloat("big", -1) != -1 {
				b.Fatal("bad fallback")
			}
		}
	})
}

func TestFloatSliceGetters(t *testing.T) {
	v := mustParse(t, `{"a":[-0,1.0000000596046447753906250001,1e-45],"empty":[],"wide":[1,1e39]}`)
	a := Get[[]float32](v, "a")
	if len(a) != 3 || math.Float32bits(a[0]) != 1<<31 ||
		a[1] != math.Nextafter32(1, 2) || a[2] != math.SmallestNonzeroFloat32 {
		t.Fatalf("unexpected rounding: %v", a)
	}
	if Get[[]float32](v, "empty") == nil || Get[[]float32](v, "wide") != nil ||
		len(Get[[]float64](v, "wide")) != 2 {
		t.Fatal("unexpected empty slice or overflow behavior")
	}
	for _, s := range []string{`[1,null]`, `[1,"2"]`, `[1,true]`, `[1,1e999]`} {
		if got := Get(mustParse(t, s), "", []float32{7}); !reflect.DeepEqual(got, []float32{7}) {
			t.Errorf("%s: got %v instead of default", s, got)
		}
	}
}

func FuzzFloatGetters(f *testing.F) {
	for _, s := range []string{"-0", "0", "1.25", "1.0000000596046447753906250001",
		"3.4028235e38", "3.4028236e38", "1e-45", "-1e-999", "1e999", "1.7976931348623157e308"} {
		f.Add(s)
	}
	f.Fuzz(func(t *testing.T, text string) {
		v, err := Parse(text)
		if err != nil || v.Kind() != KindNumber {
			return
		}
		var a float32
		var b float64
		if json.Unmarshal([]byte(text), &a) != nil {
			a = 7
		}
		if json.Unmarshal([]byte(text), &b) != nil {
			b = 7
		}
		if x := Get[float32](v, "", 7); math.Float32bits(x) != math.Float32bits(a) {
			t.Fatalf("float32 %s: got %v, want %v", text, x, a)
		}
		if x := v.GetFloat("", 7); math.Float64bits(x) != math.Float64bits(b) {
			t.Fatalf("float64 %s: got %v, want %v", text, x, b)
		}
	})
}

func checkIntegerGetter[T comparable](t *testing.T, v *Value, text string, fallback T) {
	t.Helper()
	var want T
	if json.Unmarshal([]byte(text), &want) != nil {
		want = fallback
	}
	if got := Get(v, "", fallback); got != want {
		t.Fatalf("%T(%s): got %v, want %v", want, text, got, want)
	}
}

func FuzzIntegerGetters(f *testing.F) {
	for _, s := range []string{"-0", "0", "1.0", "1e2", `"1"`, "true", "-129", "127", "128",
		"255", "256", "-32768", "32768", "65535", "65536", "-2147483648", "2147483648",
		"4294967296", "-9223372036854775808", "9223372036854775808", "18446744073709551615",
		"18446744073709551616"} {
		f.Add(s)
	}
	f.Fuzz(func(t *testing.T, text string) {
		v, err := Parse(text)
		if err != nil || v.IsNull() {
			return
		}
		checkIntegerGetter(t, v, text, int8(7))
		checkIntegerGetter(t, v, text, int16(7))
		checkIntegerGetter(t, v, text, int32(7))
		checkIntegerGetter(t, v, text, int64(7))
		checkIntegerGetter(t, v, text, uint(7))
		checkIntegerGetter(t, v, text, uint8(7))
		checkIntegerGetter(t, v, text, uint16(7))
		checkIntegerGetter(t, v, text, uint32(7))
		checkIntegerGetter(t, v, text, uint64(7))
	})
}

func TestIntegerSliceGetters(t *testing.T) {
	v := mustParse(t, `{"ids":[0,18446744073709551615],"bytes":[0,255],"empty":[],"signed":[-128,127]}`)
	if !reflect.DeepEqual(Get[[]uint64](v, "ids"), []uint64{0, ^uint64(0)}) ||
		!reflect.DeepEqual(Get[[]byte](v, "bytes"), []byte{0, 255}) ||
		!reflect.DeepEqual(Get[[]int8](v, "signed"), []int8{-128, 127}) ||
		Get[[]uint32](v, "empty") == nil {
		t.Fatal("incorrect integer slice")
	}
	for _, s := range []string{`[1,256,2]`, `[1,-0]`, `[1,null]`, `[1,"2"]`, `[1,2.0]`, `"AQI="`} {
		if got := Get(mustParse(t, s), "", []byte{42}); !reflect.DeepEqual(got, []byte{42}) {
			t.Errorf("%s: got %v instead of default", s, got)
		}
	}
}

func BenchmarkGetInteger(b *testing.B) {
	v, err := Parse(`{"id":18446744073709551615,"code":-123,"ids":[` +
		strings.Repeat("9007199254740993,", 99) + `1]}`)
	if err != nil {
		b.Fatal(err)
	}
	b.Run("Uint64", func(b *testing.B) {
		for i := 0; i < b.N; i++ {
			if Get[uint64](v, "id") != ^uint64(0) {
				b.Fatal("bad id")
			}
		}
	})
	b.Run("Int32", func(b *testing.B) {
		for i := 0; i < b.N; i++ {
			if Get[int32](v, "code") != -123 {
				b.Fatal("bad code")
			}
		}
	})
	b.Run("Uint64Slice", func(b *testing.B) {
		for i := 0; i < b.N; i++ {
			if len(Get[[]uint64](v, "ids")) != 100 {
				b.Fatal("bad ids")
			}
		}
	})
}

func TestConvenienceGetters(t *testing.T) {
	v, err := Parse(`{"n":42,"s":"42","b":false,"f":1.5,"null":null,
		"big":9223372036854775808,"huge":1e999,"a":[{"n":0},null],"empty":[]}`)
	if err != nil {
		t.Fatal(err)
	}
	if v.GetInt("n") != 42 || v.GetInt64("n") != 42 || v.GetString("s") != "42" ||
		v.GetFloat("f") != 1.5 || v.GetBool("b", true) || Get(v, "a[0].n", 7) != 0 {
		t.Fatal("unexpected scalar result")
	}
	for _, path := range []string{"missing", "a[", "n.x", "null", "big", "s", "f", "b"} {
		if got := v.GetInt(path, 7); got != 7 {
			t.Errorf("GetInt(%q) = %d, want 7", path, got)
		}
	}
	if v.GetInt64("big", -1) != -1 || v.GetFloat("huge", -1) != -1 ||
		(*Value)(nil).GetString("", "fallback") != "fallback" || v.GetString("n") != "" {
		t.Fatal("unexpected fallback")
	}
	a := v.GetArray("a")
	if len(a) != 2 || a[1].kind != KindNull || v.GetArray("empty") == nil || v.GetArray("n") != nil {
		t.Fatal("unexpected array result")
	}
	first := a[0]
	a[0] = nil
	if v.GetArray("a")[0] != first || Get[*Value](first, "") != first {
		t.Fatal("expected independent slice with shared nodes")
	}
}

func TestGenericGet(t *testing.T) {
	type user struct{ Name string }
	v, err := Parse(`{"users":[{"name":"Ada"}],"ids":[1,2],"bad":[1,"2"],"nulls":[1,null],
		"tags":["go"],"numbers":[1.5],"flags":[true],"config":{"x":"y"}}`)
	if err != nil {
		t.Fatal(err)
	}
	check := func(got, want any) {
		t.Helper()
		if !reflect.DeepEqual(got, want) {
			t.Errorf("got %#v, want %#v", got, want)
		}
	}
	check(Get[[]user](v, "users"), []user{{"Ada"}})
	check(Get[map[string]string](v, "config"), map[string]string{"x": "y"})
	check(Get[[]int](v, "ids"), []int{1, 2})
	check(Get[[]int64](v, "ids"), []int64{1, 2})
	check(Get[[]float64](v, "numbers"), []float64{1.5})
	check(Get[[]string](v, "tags"), []string{"go"})
	check(Get[[]bool](v, "flags"), []bool{true})
	check(Get(v, "bad", []int{9}), []int{9})
	check(Get[[]int](v, "nulls"), []int(nil))
	check(Get[[]uint](v, "nulls"), []uint(nil))
	check(Get[[]int32](v, "bad"), []int32(nil))
	check(Get(v, "ids", [1]int{9}), [1]int{9})
}
