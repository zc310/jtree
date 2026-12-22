package jtree

import (
	"encoding/json"
	"strconv"
	"testing"
)

var quickIntResult int64

func TestQuickNumberAllocations(t *testing.T) {
	doc := []byte(`{"n":null,"b":true,"big":9223372036854775808,"i":"-123"}`)
	if n := testing.AllocsPerRun(100, func() {
		if GetInt(doc, "missing") != 0 || GetInt64(doc, "n") != 0 ||
			GetInt64(doc, "big") != 0 || GetInt(doc, "i") != -123 ||
			GetInt64(doc, "b") != 1 || GetFloat(doc, "b") != 1 ||
			GetFloat(doc, "missing") != 0 {
			t.Fatal("unexpected conversion")
		}
	}); n != 0 {
		t.Fatalf("got %v allocations, want zero", n)
	}
}

func TestQuickNumberStrings(t *testing.T) {
	for _, raw := range []string{`""`, `"NaN"`, `"+Inf"`, `"-Inf"`, `1e9999`, `null`, `false`, `{}`, `[]`} {
		if got := GetFloat([]byte(raw)); got != 0 {
			t.Errorf("GetFloat(%s) = %v", raw, got)
		}
	}
	doc := []byte(`{"i":"\u002d42","f":"1\u002e25e2"}`)
	if GetInt(doc, "i") != -42 || GetFloat(doc, "f") != 125 {
		t.Fatal("escaped number conversion failed")
	}
}

func BenchmarkQuickInteger(b *testing.B) {
	for _, tc := range []struct{ name, raw string }{
		{"Small", `12345`}, {"Large", `-9223372036854775808`},
		{"String", `"1234567890"`}, {"Boolean", `true`}, {"Null", `null`},
		{"Overflow", `9223372036854775808`}, {"Missing", ``},
	} {
		doc := []byte(`{"id":` + tc.raw + `}`)
		if tc.raw == "" {
			doc = []byte(`{}`)
		}
		b.Run(tc.name, func(b *testing.B) {
			b.ReportAllocs()
			for i := 0; i < b.N; i++ {
				quickIntResult = GetInt64(doc, "id")
			}
		})
	}
}

func FuzzQuickInteger(f *testing.F) {
	for _, s := range []string{"", "+", "-", "-0", "+00123", "1.0", "1e2", "1_2", " 1",
		"9223372036854775807", "-9223372036854775808", "-9223372036854775809",
		"000000000000000000000000000001", "18446744073709551616"} {
		f.Add(s)
	}
	f.Fuzz(func(t *testing.T, s string) {
		doc, err := json.Marshal(s)
		if err != nil {
			t.Fatal(err)
		}
		want, err := strconv.ParseInt(s, 10, 64)
		if err != nil {
			want = 0
		}
		n, err := strconv.Atoi(s)
		if err != nil {
			n = 0
		}
		if GetInt64(doc) != want || GetInt(doc) != n {
			t.Fatalf("%q: got %d/%d, want %d/%d", s, GetInt64(doc), GetInt(doc), want, n)
		}
	})
}
